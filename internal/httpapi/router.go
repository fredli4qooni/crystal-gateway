package httpapi

import (
	"net/http"
	"strings"
	"time"

	"crystal-gateway/internal/audit"
	"crystal-gateway/internal/auth"
	"crystal-gateway/internal/cache"
	"crystal-gateway/internal/canary"
	"crystal-gateway/internal/config"
	"crystal-gateway/internal/metrics"
	"crystal-gateway/internal/mlclient"
	"crystal-gateway/internal/storage"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

type Server struct {
	cfg      config.Config
	store    storage.Store
	cache    cache.Cache
	auth     *auth.Manager
	mlClient mlclient.Client
	canary   *canary.Router
	audit    *audit.Writer
	metrics  *metrics.Telemetry
}

func NewServer(
	cfg config.Config,
	store storage.Store,
	c cache.Cache,
	authMgr *auth.Manager,
	ml mlclient.Client,
	canaryRouter *canary.Router,
	auditWriter *audit.Writer,
	tele *metrics.Telemetry,
) *Server {
	return &Server{
		cfg:      cfg,
		store:    store,
		cache:    c,
		auth:     authMgr,
		mlClient: ml,
		canary:   canaryRouter,
		audit:    auditWriter,
		metrics:  tele,
	}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(TraceIDMiddleware)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			s.metrics.RecordHTTPRequest()
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			next.ServeHTTP(w, req)
		})
	})

	origins := s.cfg.CORSOrigins
	if len(origins) == 0 {
		origins = []string{"http://localhost:5173"}
	}
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   origins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Trace-Id"},
		ExposedHeaders:   []string{"X-Trace-Id"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Infrastructure probes & metrics
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		dbOK := s.store.Ping(ctx) == nil
		cacheOK := s.cache.Ping(ctx) == nil
		_, mlErr := s.mlClient.Health(ctx)
		mlOK := mlErr == nil
		statusCode := http.StatusOK
		if !dbOK || !cacheOK || !mlOK {
			statusCode = http.StatusServiceUnavailable
		}
		WriteJSON(w, statusCode, map[string]any{
			"status":   http.StatusText(statusCode),
			"database": dbOK,
			"cache":    cacheOK,
			"ml_grpc":  mlOK,
		})
	})
	r.Get("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(s.metrics.RenderPrometheus(s.audit.DroppedCount(), s.mlClient.CircuitState())))
	})

	r.Route("/api/v1", func(api chi.Router) {
		api.Use(s.rateLimitMiddleware)

		// Public authentication endpoint (no quick login endpoint)
		api.Post("/auth/login", s.handleLogin)

		// Authenticated routes
		api.Group(func(pr chi.Router) {
			pr.Use(s.auth.Authenticate)

			pr.Get("/auth/me", s.handleMe)
			pr.Get("/overview", s.handleOverview)
			pr.Get("/models/card", s.handleModelCard)
			pr.Get("/fairness", s.handleFairness)

			pr.Post("/score", s.handleScore)
			pr.Post("/score/batch", s.handleBatchScore)
			pr.Get("/applications", s.handleListApplications)

			pr.Get("/appeals", s.handleListAppeals)
			pr.With(auth.RequireRoles(auth.RoleFrontliner, auth.RoleAdmin)).
				Post("/appeals", s.handleCreateAppeal)
			pr.With(auth.RequireRoles(auth.RoleReviewer, auth.RoleAdmin)).
				Patch("/appeals/{id}/decide", s.handleDecideAppeal)

			pr.With(auth.RequireRoles(auth.RoleReviewer, auth.RoleAdmin)).
				Get("/mlops/drift", s.handleListDrift)
			pr.With(auth.RequireRoles(auth.RoleReviewer, auth.RoleAdmin)).
				Get("/mlops/retrain/{jobId}", s.handleRetrainStatus)
			pr.With(auth.RequireRoles(auth.RoleReviewer, auth.RoleAdmin)).
				Get("/audit-logs", s.handleListAuditLogs)

			pr.With(auth.RequireRoles(auth.RoleAdmin)).
				Post("/mlops/drift/simulate", s.handleSimulateDrift)
			pr.With(auth.RequireRoles(auth.RoleAdmin)).
				Post("/mlops/retrain", s.handleTriggerRetrain)
			pr.With(auth.RequireRoles(auth.RoleAdmin)).
				Put("/mlops/canary", s.handleUpdateCanary)
			pr.With(auth.RequireRoles(auth.RoleAdmin)).
				Post("/mlops/promote", s.handlePromoteModel)
			pr.With(auth.RequireRoles(auth.RoleAdmin)).
				Post("/mlops/rollback", s.handleRollbackModel)
		})
	})

	return r
}

func (s *Server) rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.RateLimitRPM <= 0 {
			next.ServeHTTP(w, r)
			return
		}
		clientKey := strings.Split(r.RemoteAddr, ":")[0]
		if clientKey == "" {
			clientKey = "unknown"
		}
		allowed, err := s.cache.AllowRateLimit(
			r.Context(),
			"crystal:ratelimit:"+clientKey,
			s.cfg.RateLimitRPM,
			time.Minute,
		)
		if err == nil && !allowed {
			WriteError(w, http.StatusTooManyRequests, "Batas permintaan per menit terlampaui. Coba kembali beberapa saat lagi.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
