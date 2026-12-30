package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"crystal-gateway/internal/audit"
	"crystal-gateway/internal/auth"
	"crystal-gateway/internal/cache"
	"crystal-gateway/internal/canary"
	"crystal-gateway/internal/config"
	"crystal-gateway/internal/httpapi"
	"crystal-gateway/internal/metrics"
	"crystal-gateway/internal/mlclient"
	"crystal-gateway/internal/storage"

	"github.com/google/uuid"
)

func seedDefaultUsers(ctx context.Context, store storage.Store, cfg config.Config) error {
	now := time.Now().UTC()
	specs := []struct {
		id       string
		email    string
		fullName string
		password string
		role     string
	}{
		{
			id:       uuid.NewSHA1(uuid.NameSpaceDNS, []byte("frontliner@crystal.ai")).String(),
			email:    "frontliner@crystal.ai",
			fullName: "Petugas Lini Depan",
			password: cfg.SeedFrontlinerPassword,
			role:     auth.RoleFrontliner,
		},
		{
			id:       uuid.NewSHA1(uuid.NameSpaceDNS, []byte("reviewer@crystal.ai")).String(),
			email:    "reviewer@crystal.ai",
			fullName: "Analis Peninjauan Kredit",
			password: cfg.SeedReviewerPassword,
			role:     auth.RoleReviewer,
		},
		{
			id:       uuid.NewSHA1(uuid.NameSpaceDNS, []byte("admin@crystal.ai")).String(),
			email:    "admin@crystal.ai",
			fullName: "Administrator MLOps & Risiko",
			password: cfg.SeedAdminPassword,
			role:     auth.RoleAdmin,
		},
	}

	users := make([]storage.User, 0, len(specs))
	for _, s := range specs {
		hash, err := auth.HashPassword(s.password)
		if err != nil {
			return err
		}
		users = append(users, storage.User{
			ID:           s.id,
			Email:        s.email,
			FullName:     s.fullName,
			PasswordHash: hash,
			Role:         s.role,
			IsActive:     true,
			CreatedAt:    now,
		})
	}
	return store.UpsertSeedUsers(ctx, users)
}

func main() {
	cfg := config.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var store storage.Store
	if cfg.StorageMode == "memory" {
		log.Println("Menggunakan penyimpanan in-memory (STORAGE_MODE=memory)")
		store = storage.NewMemoryStore()
	} else {
		pgStore, err := storage.NewPostgresStore(ctx, cfg.PostgresDSN)
		if err != nil {
			log.Fatalf("gagal terhubung ke PostgreSQL: %v", err)
		}
		store = pgStore
		log.Println("Terhubung ke PostgreSQL dan migrasi skema selesai")
	}
	defer store.Close()

	if err := seedDefaultUsers(ctx, store, cfg); err != nil {
		log.Fatalf("gagal melakukan seed akun RBAC default: %v", err)
	}

	var c cache.Cache
	if cfg.CacheMode == "memory" {
		log.Println("Menggunakan cache in-memory (CACHE_MODE=memory)")
		c = cache.NewMemoryCache()
	} else {
		rc, err := cache.NewRedisCache(ctx, cfg.RedisAddr, cfg.RedisPassword)
		if err != nil {
			log.Fatalf("gagal terhubung ke Redis: %v", err)
		}
		c = rc
		log.Println("Terhubung ke Redis")
	}
	defer func() { _ = c.Close() }()

	mlClient, err := mlclient.NewGRPCClient(cfg.MLGRPCAddr)
	if err != nil {
		log.Fatalf("gagal membuat klien gRPC ke %s: %v", cfg.MLGRPCAddr, err)
	}
	defer func() { _ = mlClient.Close() }()

	authMgr := auth.NewManager(cfg.JWTSecret, time.Duration(cfg.JWTTTLHours)*time.Hour)
	auditWriter := audit.NewWriter(store, 1024, 2)
	canaryRouter := canary.NewRouter(store, c, mlClient)
	tele := metrics.NewTelemetry()

	_, _ = canaryRouter.SyncFromML(ctx)

	apiServer := httpapi.NewServer(cfg, store, c, authMgr, mlClient, canaryRouter, auditWriter, tele)
	httpSrv := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           apiServer.Router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("CRYSTAL.AI Go Gateway aktif pada port %s (ML gRPC: %s)", cfg.HTTPPort, cfg.MLGRPCAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server HTTP berhenti dengan galat: %v", err)
		}
	}()

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)
	<-stopCh

	log.Println("Menghentikan CRYSTAL.AI Go Gateway secara graceful...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	auditWriter.Close()
}
