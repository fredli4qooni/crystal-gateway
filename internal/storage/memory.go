package storage

import (
	"context"
	"strings"
	"sync"
	"time"
)

type MemoryStore struct {
	mu           sync.RWMutex
	usersByID    map[string]User
	usersByEmail map[string]User
	applications map[string]CreditApplication
	appOrder     []string
	appeals      map[string]Appeal
	appealOrder  []string
	auditLogs    []AuditLog
	drifts       []DriftSnapshot
	canary       CanaryConfig
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		usersByID:    make(map[string]User),
		usersByEmail: make(map[string]User),
		applications: make(map[string]CreditApplication),
		appeals:      make(map[string]Appeal),
		canary: CanaryConfig{
			ChampionVersion:   "mlp-v1.0.0",
			ChallengerVersion: "lgbm-v1.0.0",
			CanaryPercent:     0,
			UpdatedBy:         "system",
			UpdatedAt:         time.Now().UTC(),
		},
	}
}

func (m *MemoryStore) Ping(_ context.Context) error { return nil }
func (m *MemoryStore) Close()                       {}

func (m *MemoryStore) GetUserByEmail(_ context.Context, email string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.usersByEmail[strings.ToLower(strings.TrimSpace(email))]
	if !ok {
		return nil, ErrNotFound
	}
	copyU := u
	return &copyU, nil
}

func (m *MemoryStore) GetUserByID(_ context.Context, id string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.usersByID[id]
	if !ok {
		return nil, ErrNotFound
	}
	copyU := u
	return &copyU, nil
}

func (m *MemoryStore) UpsertSeedUsers(_ context.Context, users []User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range users {
		key := strings.ToLower(strings.TrimSpace(u.Email))
		if _, exists := m.usersByEmail[key]; exists {
			continue
		}
		m.usersByEmail[key] = u
		m.usersByID[u.ID] = u
	}
	return nil
}

func (m *MemoryStore) SaveApplication(_ context.Context, app CreditApplication) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if app.CreatedAt.IsZero() {
		app.CreatedAt = time.Now().UTC()
	}
	m.applications[app.ID] = app
	m.appOrder = append([]string{app.ID}, m.appOrder...)
	return nil
}

func (m *MemoryStore) GetApplicationByID(_ context.Context, id string) (*CreditApplication, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	app, ok := m.applications[id]
	if !ok {
		return nil, ErrNotFound
	}
	copyApp := app
	return &copyApp, nil
}

func (m *MemoryStore) ListApplications(_ context.Context, createdByFilter string, limit int) ([]CreditApplication, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]CreditApplication, 0)
	for _, id := range m.appOrder {
		app := m.applications[id]
		if createdByFilter != "" && app.CreatedBy != createdByFilter {
			continue
		}
		out = append(out, app)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) CreateAppeal(_ context.Context, appeal Appeal) (*Appeal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if appeal.CreatedAt.IsZero() {
		appeal.CreatedAt = now
	}
	appeal.UpdatedAt = now
	if appeal.Status == "" {
		appeal.Status = "PENDING"
	}
	if app, ok := m.applications[appeal.ApplicationID]; ok {
		appeal.RiskTier = app.RiskTier
		appeal.DefaultProbability = app.DefaultProbability
		appeal.ModelVersion = app.ModelVersion
		appeal.NIKMasked = app.NIKMasked
	}
	m.appeals[appeal.ID] = appeal
	m.appealOrder = append([]string{appeal.ID}, m.appealOrder...)
	copyA := appeal
	return &copyA, nil
}

func (m *MemoryStore) ListAppeals(_ context.Context, submittedByFilter string, statusFilter string, limit int) ([]Appeal, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]Appeal, 0)
	for _, id := range m.appealOrder {
		a := m.appeals[id]
		if submittedByFilter != "" && a.SubmittedBy != submittedByFilter {
			continue
		}
		if statusFilter != "" && a.Status != statusFilter {
			continue
		}
		out = append(out, a)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) DecideAppeal(_ context.Context, id, reviewerID, decision, note string) (*Appeal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.appeals[id]
	if !ok {
		return nil, ErrNotFound
	}
	now := time.Now().UTC()
	a.Status = decision
	a.Decision = decision
	a.ReviewerID = reviewerID
	a.ReviewerNote = note
	a.UpdatedAt = now
	a.DecidedAt = &now
	m.appeals[id] = a
	copyA := a
	return &copyA, nil
}

func (m *MemoryStore) InsertAuditLogs(_ context.Context, entries []AuditLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range entries {
		if e.CreatedAt.IsZero() {
			e.CreatedAt = time.Now().UTC()
		}
		m.auditLogs = append([]AuditLog{e}, m.auditLogs...)
	}
	return nil
}

func (m *MemoryStore) ListAuditLogs(_ context.Context, limit int) ([]AuditLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if len(m.auditLogs) < limit {
		limit = len(m.auditLogs)
	}
	out := make([]AuditLog, limit)
	copy(out, m.auditLogs[:limit])
	return out, nil
}

func (m *MemoryStore) SaveDriftSnapshot(_ context.Context, snap DriftSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if snap.CreatedAt.IsZero() {
		snap.CreatedAt = time.Now().UTC()
	}
	m.drifts = append([]DriftSnapshot{snap}, m.drifts...)
	return nil
}

func (m *MemoryStore) ListDriftSnapshots(_ context.Context, limit int) ([]DriftSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if len(m.drifts) < limit {
		limit = len(m.drifts)
	}
	out := make([]DriftSnapshot, limit)
	copy(out, m.drifts[:limit])
	return out, nil
}

func (m *MemoryStore) GetCanaryConfig(_ context.Context) (*CanaryConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	copyC := m.canary
	return &copyC, nil
}

func (m *MemoryStore) UpdateCanaryConfig(_ context.Context, cfg CanaryConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}
	m.canary = cfg
	return nil
}
