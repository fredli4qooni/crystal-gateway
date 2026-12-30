package audit

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"crystal-gateway/internal/storage"

	"github.com/google/uuid"
)

type Writer struct {
	store   storage.Store
	ch      chan storage.AuditLog
	wg      sync.WaitGroup
	dropped atomic.Uint64
	closed  atomic.Bool
	mu      sync.RWMutex
}

func NewWriter(store storage.Store, bufferSize int, workers int) *Writer {
	if bufferSize <= 0 {
		bufferSize = 1024
	}
	if workers <= 0 {
		workers = 2
	}
	w := &Writer{
		store: store,
		ch:    make(chan storage.AuditLog, bufferSize),
	}
	for i := 0; i < workers; i++ {
		w.wg.Add(1)
		go w.worker()
	}
	return w
}

func (w *Writer) DroppedCount() uint64 {
	return w.dropped.Load()
}

func (w *Writer) Record(entry storage.AuditLog) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed.Load() {
		w.dropped.Add(1)
		return
	}
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if len(entry.DetailsJSON) == 0 {
		entry.DetailsJSON = json.RawMessage("{}")
	}
	select {
	case w.ch <- entry:
	default:
		w.dropped.Add(1)
	}
}

func (w *Writer) worker() {
	defer w.wg.Done()
	batch := make([]storage.AuditLog, 0, 32)
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = w.store.InsertAuditLogs(ctx, batch)
		cancel()
		batch = batch[:0]
	}

	for {
		select {
		case entry, ok := <-w.ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, entry)
			if len(batch) >= 32 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (w *Writer) Close() {
	w.mu.Lock()
	if w.closed.CompareAndSwap(false, true) {
		close(w.ch)
	}
	w.mu.Unlock()
	w.wg.Wait()
}
