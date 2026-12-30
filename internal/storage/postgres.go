package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"crystal-gateway/migrations"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("gagal membuka pool postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("gagal ping postgres: %w", err)
	}
	store := &PostgresStore{pool: pool}
	if err := store.RunMigrations(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return store, nil
}

func (s *PostgresStore) RunMigrations(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, migrations.InitSchemaSQL); err != nil {
		return fmt.Errorf("gagal menjalankan migrasi skema postgres: %w", err)
	}
	return nil
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

func (s *PostgresStore) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, full_name, password_hash, role, is_active, created_at
		FROM users
		WHERE LOWER(email) = LOWER($1)
	`, email).Scan(&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.Role, &u.IsActive, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *PostgresStore) GetUserByID(ctx context.Context, id string) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, full_name, password_hash, role, is_active, created_at
		FROM users
		WHERE id = $1
	`, id).Scan(&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.Role, &u.IsActive, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *PostgresStore) UpsertSeedUsers(ctx context.Context, users []User) error {
	for _, u := range users {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO users (id, email, full_name, password_hash, role, is_active, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (email) DO NOTHING
		`, u.ID, u.Email, u.FullName, u.PasswordHash, u.Role, u.IsActive, u.CreatedAt)
		if err != nil {
			return fmt.Errorf("gagal melakukan seed pengguna %s: %w", u.Email, err)
		}
	}
	return nil
}

func (s *PostgresStore) SaveApplication(ctx context.Context, app CreditApplication) error {
	if app.CreatedAt.IsZero() {
		app.CreatedAt = time.Now().UTC()
	}
	exps := app.ExplanationsJSON
	if len(exps) == 0 {
		exps = json.RawMessage("[]")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO credit_applications (
			id, trace_id, applicant_name_masked, nik_masked, account_masked,
			features_json, model_version, model_lane, default_probability, risk_tier,
			approve_threshold, reject_threshold, explanations_json, inference_latency_ms,
			cache_hit, created_by, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
	`,
		app.ID, app.TraceID, app.ApplicantNameMasked, app.NIKMasked, app.AccountMasked,
		app.FeaturesJSON, app.ModelVersion, app.ModelLane, app.DefaultProbability, app.RiskTier,
		app.ApproveThreshold, app.RejectThreshold, exps, app.InferenceLatencyMs,
		app.CacheHit, app.CreatedBy, app.CreatedAt,
	)
	return err
}

func (s *PostgresStore) GetApplicationByID(ctx context.Context, id string) (*CreditApplication, error) {
	var app CreditApplication
	var createdBy *string
	err := s.pool.QueryRow(ctx, `
		SELECT id, trace_id, applicant_name_masked, nik_masked, account_masked,
			   features_json, model_version, model_lane, default_probability, risk_tier,
			   approve_threshold, reject_threshold, explanations_json, inference_latency_ms,
			   cache_hit, created_by, created_at
		FROM credit_applications
		WHERE id = $1
	`, id).Scan(
		&app.ID, &app.TraceID, &app.ApplicantNameMasked, &app.NIKMasked, &app.AccountMasked,
		&app.FeaturesJSON, &app.ModelVersion, &app.ModelLane, &app.DefaultProbability, &app.RiskTier,
		&app.ApproveThreshold, &app.RejectThreshold, &app.ExplanationsJSON, &app.InferenceLatencyMs,
		&app.CacheHit, &createdBy, &app.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if createdBy != nil {
		app.CreatedBy = *createdBy
	}
	return &app, nil
}

func (s *PostgresStore) ListApplications(ctx context.Context, createdByFilter string, limit int) ([]CreditApplication, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows pgx.Rows
	var err error
	if createdByFilter != "" {
		rows, err = s.pool.Query(ctx, `
			SELECT id, trace_id, applicant_name_masked, nik_masked, account_masked,
				   features_json, model_version, model_lane, default_probability, risk_tier,
				   approve_threshold, reject_threshold, explanations_json, inference_latency_ms,
				   cache_hit, created_by, created_at
			FROM credit_applications
			WHERE created_by = $1
			ORDER BY created_at DESC
			LIMIT $2
		`, createdByFilter, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, trace_id, applicant_name_masked, nik_masked, account_masked,
				   features_json, model_version, model_lane, default_probability, risk_tier,
				   approve_threshold, reject_threshold, explanations_json, inference_latency_ms,
				   cache_hit, created_by, created_at
			FROM credit_applications
			ORDER BY created_at DESC
			LIMIT $1
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CreditApplication, 0)
	for rows.Next() {
		var app CreditApplication
		var createdBy *string
		if err := rows.Scan(
			&app.ID, &app.TraceID, &app.ApplicantNameMasked, &app.NIKMasked, &app.AccountMasked,
			&app.FeaturesJSON, &app.ModelVersion, &app.ModelLane, &app.DefaultProbability, &app.RiskTier,
			&app.ApproveThreshold, &app.RejectThreshold, &app.ExplanationsJSON, &app.InferenceLatencyMs,
			&app.CacheHit, &createdBy, &app.CreatedAt,
		); err != nil {
			return nil, err
		}
		if createdBy != nil {
			app.CreatedBy = *createdBy
		}
		out = append(out, app)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateAppeal(ctx context.Context, appeal Appeal) (*Appeal, error) {
	now := time.Now().UTC()
	if appeal.CreatedAt.IsZero() {
		appeal.CreatedAt = now
	}
	appeal.UpdatedAt = now
	if appeal.Status == "" {
		appeal.Status = "PENDING"
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO appeals (id, application_id, submitted_by, applicant_reason, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, appeal.ID, appeal.ApplicationID, appeal.SubmittedBy, appeal.ApplicantReason, appeal.Status, appeal.CreatedAt, appeal.UpdatedAt)
	if err != nil {
		return nil, err
	}
	app, _ := s.GetApplicationByID(ctx, appeal.ApplicationID)
	if app != nil {
		appeal.RiskTier = app.RiskTier
		appeal.DefaultProbability = app.DefaultProbability
		appeal.ModelVersion = app.ModelVersion
		appeal.NIKMasked = app.NIKMasked
	}
	return &appeal, nil
}

func (s *PostgresStore) ListAppeals(ctx context.Context, submittedByFilter string, statusFilter string, limit int) ([]Appeal, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `
		SELECT a.id, a.application_id, a.submitted_by, a.applicant_reason, a.status,
			   a.reviewer_id, a.decision, a.reviewer_note, a.created_at, a.updated_at,
			   c.risk_tier, c.default_probability, c.model_version, c.nik_masked
		FROM appeals a
		JOIN credit_applications c ON c.id = a.application_id
		WHERE ($1 = '' OR a.submitted_by::text = $1)
		  AND ($2 = '' OR a.status = $2)
		ORDER BY a.created_at DESC
		LIMIT $3
	`
	rows, err := s.pool.Query(ctx, query, submittedByFilter, statusFilter, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Appeal, 0)
	for rows.Next() {
		var a Appeal
		var revID, dec, note *string
		if err := rows.Scan(
			&a.ID, &a.ApplicationID, &a.SubmittedBy, &a.ApplicantReason, &a.Status,
			&revID, &dec, &note, &a.CreatedAt, &a.UpdatedAt,
			&a.RiskTier, &a.DefaultProbability, &a.ModelVersion, &a.NIKMasked,
		); err != nil {
			return nil, err
		}
		if revID != nil {
			a.ReviewerID = *revID
		}
		if dec != nil {
			a.Decision = *dec
		}
		if note != nil {
			a.ReviewerNote = *note
		}
		if a.Status == "APPROVED" || a.Status == "REJECTED" {
			t := a.UpdatedAt
			a.DecidedAt = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *PostgresStore) DecideAppeal(ctx context.Context, id, reviewerID, decision, note string) (*Appeal, error) {
	now := time.Now().UTC()
	var a Appeal
	var revID, dec, rNote *string
	err := s.pool.QueryRow(ctx, `
		UPDATE appeals
		SET status = $2, reviewer_id = $3, decision = $2, reviewer_note = $4, updated_at = $5
		WHERE id = $1
		RETURNING id, application_id, submitted_by, applicant_reason, status, reviewer_id, decision, reviewer_note, created_at, updated_at
	`, id, decision, reviewerID, note, now).Scan(
		&a.ID, &a.ApplicationID, &a.SubmittedBy, &a.ApplicantReason, &a.Status,
		&revID, &dec, &rNote, &a.CreatedAt, &a.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if revID != nil {
		a.ReviewerID = *revID
	}
	if dec != nil {
		a.Decision = *dec
	}
	if rNote != nil {
		a.ReviewerNote = *rNote
	}
	a.DecidedAt = &now
	return &a, nil
}

func (s *PostgresStore) InsertAuditLogs(ctx context.Context, entries []AuditLog) error {
	if len(entries) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, e := range entries {
		details := e.DetailsJSON
		if len(details) == 0 {
			details = json.RawMessage("{}")
		}
		createdAt := e.CreatedAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		batch.Queue(`
			INSERT INTO audit_logs (id, trace_id, actor_id, actor_email, actor_role, action, resource_type, resource_id, details_json, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		`, e.ID, e.TraceID, e.ActorID, e.ActorEmail, e.ActorRole, e.Action, e.ResourceType, e.ResourceID, details, createdAt)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range entries {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, trace_id, actor_id, actor_email, actor_role, action, resource_type, resource_id, details_json, created_at
		FROM audit_logs
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AuditLog, 0)
	for rows.Next() {
		var e AuditLog
		if err := rows.Scan(&e.ID, &e.TraceID, &e.ActorID, &e.ActorEmail, &e.ActorRole, &e.Action, &e.ResourceType, &e.ResourceID, &e.DetailsJSON, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) SaveDriftSnapshot(ctx context.Context, snap DriftSnapshot) error {
	if snap.CreatedAt.IsZero() {
		snap.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO drift_snapshots (id, scenario, model_version, overall_psi, score_drift_psi, status, retrain_recommended, payload_json, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO NOTHING
	`, snap.ID, snap.Scenario, snap.ModelVersion, snap.OverallPSI, snap.ScoreDriftPSI, snap.Status, snap.RetrainRecommended, snap.PayloadJSON, snap.CreatedAt)
	return err
}

func (s *PostgresStore) ListDriftSnapshots(ctx context.Context, limit int) ([]DriftSnapshot, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, scenario, model_version, overall_psi, score_drift_psi, status, retrain_recommended, payload_json, created_at
		FROM drift_snapshots
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DriftSnapshot, 0)
	for rows.Next() {
		var snap DriftSnapshot
		if err := rows.Scan(&snap.ID, &snap.Scenario, &snap.ModelVersion, &snap.OverallPSI, &snap.ScoreDriftPSI, &snap.Status, &snap.RetrainRecommended, &snap.PayloadJSON, &snap.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetCanaryConfig(ctx context.Context) (*CanaryConfig, error) {
	var cfg CanaryConfig
	err := s.pool.QueryRow(ctx, `
		SELECT champion_version, challenger_version, canary_percent, updated_by, updated_at
		FROM canary_config
		WHERE id = 1
	`).Scan(&cfg.ChampionVersion, &cfg.ChallengerVersion, &cfg.CanaryPercent, &cfg.UpdatedBy, &cfg.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &CanaryConfig{
			ChampionVersion:   "mlp-v1.0.0",
			ChallengerVersion: "lgbm-v1.0.0",
			CanaryPercent:     0,
			UpdatedBy:         "system",
			UpdatedAt:         time.Now().UTC(),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *PostgresStore) UpdateCanaryConfig(ctx context.Context, cfg CanaryConfig) error {
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO canary_config (id, champion_version, challenger_version, canary_percent, updated_by, updated_at)
		VALUES (1, $1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET
			champion_version = EXCLUDED.champion_version,
			challenger_version = EXCLUDED.challenger_version,
			canary_percent = EXCLUDED.canary_percent,
			updated_by = EXCLUDED.updated_by,
			updated_at = EXCLUDED.updated_at
	`, cfg.ChampionVersion, cfg.ChallengerVersion, cfg.CanaryPercent, cfg.UpdatedBy, cfg.UpdatedAt)
	return err
}
