package canary

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	pb "crystal-gateway/gen/creditriskpb"
	"crystal-gateway/internal/cache"
	"crystal-gateway/internal/mlclient"
	"crystal-gateway/internal/storage"
)

const ScoreCachePrefix = "crystal:cache:score:"

type Router struct {
	store    storage.Store
	cache    cache.Cache
	mlClient mlclient.Client
	counter  atomic.Uint64
}

func NewRouter(store storage.Store, c cache.Cache, ml mlclient.Client) *Router {
	return &Router{
		store:    store,
		cache:    c,
		mlClient: ml,
	}
}

func (r *Router) ChooseLane(canaryPercent int) string {
	if canaryPercent <= 0 {
		return "champion"
	}
	if canaryPercent >= 100 {
		return "challenger"
	}
	idx := r.counter.Add(1) - 1
	if (idx % 100) < uint64(canaryPercent) {
		return "challenger"
	}
	return "champion"
}

func (r *Router) GetConfig(ctx context.Context) (*storage.CanaryConfig, error) {
	return r.store.GetCanaryConfig(ctx)
}

func (r *Router) SyncFromML(ctx context.Context) (*storage.CanaryConfig, error) {
	cfg, err := r.store.GetCanaryConfig(ctx)
	if err != nil {
		return nil, err
	}
	health, err := r.mlClient.Health(ctx)
	if err == nil && health != nil {
		cfg.ChampionVersion = health.ChampionVersion
		cfg.ChallengerVersion = health.ChallengerVersion
		_ = r.store.UpdateCanaryConfig(ctx, *cfg)
	}
	return cfg, nil
}

func (r *Router) UpdateCanary(ctx context.Context, percent int, updatedBy string) (*storage.CanaryConfig, error) {
	if percent < 0 || percent > 100 {
		return nil, fmt.Errorf("canary_percent harus berada pada rentang 0 sampai 100")
	}
	cfg, err := r.store.GetCanaryConfig(ctx)
	if err != nil {
		return nil, err
	}
	cfg.CanaryPercent = percent
	cfg.UpdatedBy = updatedBy
	cfg.UpdatedAt = time.Now().UTC()
	if err := r.store.UpdateCanaryConfig(ctx, *cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (r *Router) Promote(ctx context.Context, req *pb.PromoteRequest) (*pb.PromoteResponse, error) {
	resp, err := r.mlClient.PromoteModel(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Promoted {
		_ = r.store.UpdateCanaryConfig(ctx, storage.CanaryConfig{
			ChampionVersion:   resp.NewChampion,
			ChallengerVersion: resp.PreviousChampion,
			CanaryPercent:     0,
			UpdatedBy:         req.RequestedBy,
			UpdatedAt:         time.Now().UTC(),
		})
		_ = r.cache.InvalidatePrefix(ctx, ScoreCachePrefix)
	}
	return resp, nil
}

func (r *Router) Rollback(ctx context.Context, req *pb.RollbackRequest) (*pb.RollbackResponse, error) {
	resp, err := r.mlClient.RollbackModel(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.RolledBack {
		_ = r.store.UpdateCanaryConfig(ctx, storage.CanaryConfig{
			ChampionVersion:   resp.ActiveChampion,
			ChallengerVersion: resp.PreviousChampion,
			CanaryPercent:     0,
			UpdatedBy:         req.RequestedBy,
			UpdatedAt:         time.Now().UTC(),
		})
		_ = r.cache.InvalidatePrefix(ctx, ScoreCachePrefix)
	}
	return resp, nil
}
