package audit

import (
	"context"
	"sync"
	"testing"

	"crystal-gateway/internal/storage"
)

func TestAsyncWriterFlushesAllConcurrentWrites(t *testing.T) {
	store := storage.NewMemoryStore()
	writer := NewWriter(store, 512, 2)

	const total = 200
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			writer.Record(storage.AuditLog{
				TraceID:      "trace-test",
				Action:       "UNIT_TEST",
				ResourceType: "test",
				ResourceID:   "item",
			})
		}(i)
	}
	wg.Wait()
	writer.Close()

	if writer.DroppedCount() != 0 {
		t.Fatalf("expected 0 dropped events, got %d", writer.DroppedCount())
	}
	logs, err := store.ListAuditLogs(context.Background(), 200)
	if err != nil {
		t.Fatalf("list audit failed: %v", err)
	}
	if len(logs) != total {
		t.Fatalf("expected %d flushed audit logs, got %d", total, len(logs))
	}
}
