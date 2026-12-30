package storage

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var ErrNotFound = errors.New("data tidak ditemukan")

type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	FullName     string    `json:"full_name"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
}

type CreditApplication struct {
	ID                  string          `json:"id"`
	TraceID             string          `json:"trace_id"`
	ApplicantNameMasked string          `json:"applicant_name_masked"`
	NIKMasked           string          `json:"nik_masked"`
	AccountMasked       string          `json:"account_masked"`
	FeaturesJSON        json.RawMessage `json:"features"`
	ModelVersion        string          `json:"model_version"`
	ModelLane           string          `json:"model_lane"`
	DefaultProbability  float64         `json:"default_probability"`
	RiskTier            string          `json:"risk_tier"`
	ApproveThreshold    float64         `json:"approve_threshold"`
	RejectThreshold     float64         `json:"reject_threshold"`
	ExplanationsJSON    json.RawMessage `json:"explanations,omitempty"`
	InferenceLatencyMs  float64         `json:"inference_latency_ms"`
	CacheHit            bool            `json:"cache_hit"`
	CreatedBy           string          `json:"created_by"`
	CreatedAt           time.Time       `json:"created_at"`
}

type Appeal struct {
	ID                 string     `json:"id"`
	ApplicationID      string     `json:"application_id"`
	SubmittedBy        string     `json:"submitted_by"`
	ApplicantReason    string     `json:"applicant_reason"`
	Status             string     `json:"status"`
	ReviewerID         string     `json:"reviewer_id,omitempty"`
	Decision           string     `json:"decision,omitempty"`
	ReviewerNote       string     `json:"reviewer_note,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	RiskTier           string     `json:"risk_tier,omitempty"`
	DefaultProbability float64    `json:"default_probability,omitempty"`
	ModelVersion       string     `json:"model_version,omitempty"`
	NIKMasked          string     `json:"nik_masked,omitempty"`
	DecidedAt          *time.Time `json:"decided_at,omitempty"`
}

type AuditLog struct {
	ID           string          `json:"id"`
	TraceID      string          `json:"trace_id"`
	ActorID      string          `json:"actor_id"`
	ActorEmail   string          `json:"actor_email"`
	ActorRole    string          `json:"actor_role"`
	Action       string          `json:"action"`
	ResourceType string          `json:"resource_type"`
	ResourceID   string          `json:"resource_id"`
	DetailsJSON  json.RawMessage `json:"details,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
}

type DriftSnapshot struct {
	ID                 string          `json:"id"`
	Scenario           string          `json:"scenario"`
	ModelVersion       string          `json:"model_version"`
	OverallPSI         float64         `json:"overall_psi"`
	ScoreDriftPSI      float64         `json:"score_drift_psi"`
	Status             string          `json:"status"`
	RetrainRecommended bool            `json:"retrain_recommended"`
	PayloadJSON        json.RawMessage `json:"payload"`
	CreatedAt          time.Time       `json:"created_at"`
}

type CanaryConfig struct {
	ChampionVersion   string    `json:"champion_version"`
	ChallengerVersion string    `json:"challenger_version"`
	CanaryPercent     int       `json:"canary_percent"`
	UpdatedBy         string    `json:"updated_by"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type Store interface {
	Ping(ctx context.Context) error
	Close()
	GetUserByEmail(ctx context.Context, email string) (*User, error)
	GetUserByID(ctx context.Context, id string) (*User, error)
	UpsertSeedUsers(ctx context.Context, users []User) error
	SaveApplication(ctx context.Context, app CreditApplication) error
	GetApplicationByID(ctx context.Context, id string) (*CreditApplication, error)
	ListApplications(ctx context.Context, createdByFilter string, limit int) ([]CreditApplication, error)
	CreateAppeal(ctx context.Context, appeal Appeal) (*Appeal, error)
	ListAppeals(ctx context.Context, submittedByFilter string, statusFilter string, limit int) ([]Appeal, error)
	DecideAppeal(ctx context.Context, id, reviewerID, decision, note string) (*Appeal, error)
	InsertAuditLogs(ctx context.Context, entries []AuditLog) error
	ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error)
	SaveDriftSnapshot(ctx context.Context, snap DriftSnapshot) error
	ListDriftSnapshots(ctx context.Context, limit int) ([]DriftSnapshot, error)
	GetCanaryConfig(ctx context.Context) (*CanaryConfig, error)
	UpdateCanaryConfig(ctx context.Context, cfg CanaryConfig) error
}
