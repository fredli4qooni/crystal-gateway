package canary

import (
	"context"
	"testing"
	"time"

	pb "crystal-gateway/gen/creditriskpb"
	"crystal-gateway/internal/cache"
	"crystal-gateway/internal/storage"
)

type stubMLClient struct {
	promoteResp  *pb.PromoteResponse
	rollbackResp *pb.RollbackResponse
}

func (s *stubMLClient) Health(context.Context) (*pb.HealthResponse, error) {
	return &pb.HealthResponse{ChampionVersion: "mlp-v1.0.0", ChallengerVersion: "lgbm-v1.0.0"}, nil
}
func (s *stubMLClient) Score(context.Context, *pb.ScoreRequest) (*pb.ScoreResponse, error) {
	return nil, nil
}
func (s *stubMLClient) BatchScore(context.Context, *pb.BatchScoreRequest) (*pb.BatchScoreResponse, error) {
	return nil, nil
}
func (s *stubMLClient) GetModelCard(context.Context, *pb.ModelCardRequest) (*pb.ModelCardResponse, error) {
	return nil, nil
}
func (s *stubMLClient) GetFairnessAudit(context.Context, *pb.FairnessAuditRequest) (*pb.FairnessAuditResponse, error) {
	return nil, nil
}
func (s *stubMLClient) AnalyzeDrift(context.Context, *pb.DriftRequest) (*pb.DriftResponse, error) {
	return nil, nil
}
func (s *stubMLClient) TriggerRetrain(context.Context, *pb.RetrainRequest) (*pb.RetrainResponse, error) {
	return nil, nil
}
func (s *stubMLClient) GetRetrainStatus(context.Context, *pb.RetrainStatusRequest) (*pb.RetrainStatusResponse, error) {
	return nil, nil
}
func (s *stubMLClient) PromoteModel(context.Context, *pb.PromoteRequest) (*pb.PromoteResponse, error) {
	return s.promoteResp, nil
}
func (s *stubMLClient) RollbackModel(context.Context, *pb.RollbackRequest) (*pb.RollbackResponse, error) {
	return s.rollbackResp, nil
}
func (s *stubMLClient) CircuitState() string { return "CLOSED" }
func (s *stubMLClient) Close() error         { return nil }

func TestChooseLaneDistribution(t *testing.T) {
	r := NewRouter(storage.NewMemoryStore(), cache.NewMemoryCache(), &stubMLClient{})

	for i := 0; i < 20; i++ {
		if got := r.ChooseLane(0); got != "champion" {
			t.Fatalf("expected champion at 0%%, got %s", got)
		}
		if got := r.ChooseLane(100); got != "challenger" {
			t.Fatalf("expected challenger at 100%%, got %s", got)
		}
	}

	r2 := NewRouter(storage.NewMemoryStore(), cache.NewMemoryCache(), &stubMLClient{})
	challCount := 0
	for i := 0; i < 100; i++ {
		if r2.ChooseLane(20) == "challenger" {
			challCount++
		}
	}
	if challCount != 20 {
		t.Fatalf("expected exactly 20 challenger hits at 20%%, got %d", challCount)
	}
}

func TestPromoteAndRollbackInvalidateCache(t *testing.T) {
	ctx := context.Background()
	st := storage.NewMemoryStore()
	c := cache.NewMemoryCache()
	ml := &stubMLClient{
		promoteResp: &pb.PromoteResponse{
			Promoted: true, PreviousChampion: "mlp-v1.0.0", NewChampion: "lgbm-v1.0.0", FairnessGatePassed: true,
		},
		rollbackResp: &pb.RollbackResponse{
			RolledBack: true, PreviousChampion: "lgbm-v1.0.0", ActiveChampion: "mlp-v1.0.0",
		},
	}
	r := NewRouter(st, c, ml)

	_ = c.Set(ctx, ScoreCachePrefix+"abc", []byte("cached"), time.Minute)
	if _, err := r.Promote(ctx, &pb.PromoteRequest{TargetVersion: "lgbm-v1.0.0", RequestedBy: "admin"}); err != nil {
		t.Fatalf("promote failed: %v", err)
	}
	if _, err := c.Get(ctx, ScoreCachePrefix+"abc"); err == nil {
		t.Fatalf("expected cache invalidated after promote")
	}
	cfg, _ := st.GetCanaryConfig(ctx)
	if cfg.ChampionVersion != "lgbm-v1.0.0" || cfg.CanaryPercent != 0 {
		t.Fatalf("unexpected canary config after promote: %+v", cfg)
	}

	_ = c.Set(ctx, ScoreCachePrefix+"def", []byte("cached2"), time.Minute)
	if _, err := r.Rollback(ctx, &pb.RollbackRequest{RequestedBy: "admin"}); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if _, err := c.Get(ctx, ScoreCachePrefix+"def"); err == nil {
		t.Fatalf("expected cache invalidated after rollback")
	}
	cfg, _ = st.GetCanaryConfig(ctx)
	if cfg.ChampionVersion != "mlp-v1.0.0" {
		t.Fatalf("unexpected champion after rollback: %+v", cfg)
	}
}
