package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	pb "crystal-gateway/gen/creditriskpb"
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
	"google.golang.org/grpc"
)

type mockMLServer struct {
	pb.UnimplementedCreditRiskServiceServer
	mu                sync.Mutex
	champion          string
	challenger        string
	prevChampion      string
	scoreCalls        int
	lastScorePayload  string
	fairnessBlockNext bool
}

func (m *mockMLServer) Health(context.Context, *pb.HealthRequest) (*pb.HealthResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return &pb.HealthResponse{
		Status:            "SERVING",
		ChampionVersion:   m.champion,
		ChallengerVersion: m.challenger,
		LoadedModels:      []string{m.champion, m.challenger, "lr-v1.0.0"},
		UptimeStartedAt:   time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (m *mockMLServer) Score(_ context.Context, req *pb.ScoreRequest) (*pb.ScoreResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scoreCalls++
	raw, _ := json.Marshal(req)
	m.lastScorePayload = string(raw)

	ver := m.champion
	if req.ModelLane == "challenger" {
		ver = m.challenger
	}
	return &pb.ScoreResponse{
		RequestId:          req.RequestId,
		ModelVersion:       ver,
		ModelLane:          req.ModelLane,
		DefaultProbability: 0.62,
		RiskTier:           pb.RiskTier_REJECT,
		InferenceLatencyMs: 0.08,
		ApproveThreshold:   0.24,
		RejectThreshold:    0.42,
		Explanations: []*pb.FeatureContribution{
			{
				FeatureName:   "PAY_0",
				LabelId:       "Status Bayar Bulan ke-1 (Terbaru)",
				ImpactValue:   0.21,
				Direction:     pb.ContributionDirection_INCREASE_RISK,
				ExplanationId: "Status bayar bulan terbaru terlambat 2 bulan sehingga meningkatkan risiko gagal bayar.",
			},
		},
	}, nil
}

func (m *mockMLServer) BatchScore(_ context.Context, req *pb.BatchScoreRequest) (*pb.BatchScoreResponse, error) {
	results := make([]*pb.ScoreResponse, 0, len(req.Items))
	for _, it := range req.Items {
		results = append(results, &pb.ScoreResponse{
			RequestId:          it.RequestId,
			DefaultProbability: 0.28,
			RiskTier:           pb.RiskTier_MANUAL_REVIEW,
		})
	}
	return &pb.BatchScoreResponse{
		BatchId:          req.BatchId,
		ModelVersion:     m.champion,
		ModelLane:        req.ModelLane,
		Results:          results,
		TotalLatencyMs:   1.5,
		ThroughputPerSec: 6666.0,
	}, nil
}

func (m *mockMLServer) GetModelCard(context.Context, *pb.ModelCardRequest) (*pb.ModelCardResponse, error) {
	return &pb.ModelCardResponse{
		ModelVersion:  m.champion,
		ModelName:     "PyTorch MLP Neural Network",
		DatasetName:   "UCI Default of Credit Card Clients (OpenML ID 42477)",
		TotalRows:     30000,
		TrainRows:     21000,
		ValRows:       4500,
		TestRows:      4500,
		PositiveRate:  0.2212,
		IntendedUseId: "Pendukung keputusan awal risiko kredit.",
		TestMetrics:   &pb.EvaluationMetrics{Recall: 0.7179, Precision: 0.3935, F1: 0.5084, PrAuc: 0.5537},
	}, nil
}

func (m *mockMLServer) GetFairnessAudit(context.Context, *pb.FairnessAuditRequest) (*pb.FairnessAuditResponse, error) {
	return &pb.FairnessAuditResponse{
		ModelVersion:           m.champion,
		OverallRecall:          0.7179,
		MaxEqualOpportunityGap: 0.123,
		FairnessGatePassed:     true,
		GateReasonId:           "Lulus Fairness Gate.",
	}, nil
}

func (m *mockMLServer) AnalyzeDrift(_ context.Context, req *pb.DriftRequest) (*pb.DriftResponse, error) {
	return &pb.DriftResponse{
		SnapshotId:          "drift-test-1",
		Scenario:            req.Scenario,
		ModelVersion:        m.champion,
		OverallPsi:          0.45,
		ScoreDriftPsi:       0.32,
		Status:              pb.DriftStatus_CRITICAL,
		DiagnosisId:         "Terdeteksi data drift kritis.",
		RecommendedActionId: "Diagnosis sumber data sebelum retraining.",
		RetrainRecommended:  true,
		SampleCount:         500,
	}, nil
}

func (m *mockMLServer) TriggerRetrain(context.Context, *pb.RetrainRequest) (*pb.RetrainResponse, error) {
	return &pb.RetrainResponse{JobId: "job-123", State: pb.RetrainState_QUEUED, Message: "Dijadwalkan."}, nil
}

func (m *mockMLServer) GetRetrainStatus(_ context.Context, req *pb.RetrainStatusRequest) (*pb.RetrainStatusResponse, error) {
	return &pb.RetrainStatusResponse{
		JobId:              req.JobId,
		State:              pb.RetrainState_COMPLETED,
		ProgressPercent:    100,
		CandidateVersion:   "lgbm-v1.1.0",
		FairnessGatePassed: true,
	}, nil
}

func (m *mockMLServer) PromoteModel(_ context.Context, req *pb.PromoteRequest) (*pb.PromoteResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fairnessBlockNext && !req.ForceOverride {
		return &pb.PromoteResponse{
			Promoted:           false,
			PreviousChampion:   m.champion,
			NewChampion:        m.champion,
			FairnessGatePassed: false,
			Message:            "Diblokir oleh Fairness Gate.",
		}, nil
	}
	prev := m.champion
	m.prevChampion = prev
	m.champion = req.TargetVersion
	m.challenger = prev
	return &pb.PromoteResponse{
		Promoted:           true,
		PreviousChampion:   prev,
		NewChampion:        req.TargetVersion,
		FairnessGatePassed: !m.fairnessBlockNext,
		Message:            "Promosi berhasil.",
	}, nil
}

func (m *mockMLServer) RollbackModel(context.Context, *pb.RollbackRequest) (*pb.RollbackResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.champion
	m.champion = m.prevChampion
	m.challenger = prev
	return &pb.RollbackResponse{
		RolledBack:       true,
		PreviousChampion: prev,
		ActiveChampion:   m.champion,
		Message:          "Rollback berhasil.",
	}, nil
}

func doJSON(t *testing.T, client *http.Client, method, url, token string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body failed: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request failed: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("http call failed: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func TestGatewayEndToEnd(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	mockML := &mockMLServer{champion: "mlp-v1.0.0", challenger: "lgbm-v1.0.0"}
	gs := grpc.NewServer()
	pb.RegisterCreditRiskServiceServer(gs, mockML)
	go func() { _ = gs.Serve(lis) }()
	defer gs.Stop()

	store := storage.NewMemoryStore()
	c := cache.NewMemoryCache()
	cfg := config.Load()
	cfg.JWTSecret = "integration-test-secret"
	cfg.RateLimitRPM = 500

	fHash, _ := auth.HashPassword("front-pass")
	rHash, _ := auth.HashPassword("review-pass")
	aHash, _ := auth.HashPassword("admin-pass")
	_ = store.UpsertSeedUsers(context.Background(), []storage.User{
		{ID: uuid.NewString(), Email: "frontliner@crystal.ai", FullName: "Front", PasswordHash: fHash, Role: auth.RoleFrontliner, IsActive: true},
		{ID: uuid.NewString(), Email: "reviewer@crystal.ai", FullName: "Review", PasswordHash: rHash, Role: auth.RoleReviewer, IsActive: true},
		{ID: uuid.NewString(), Email: "admin@crystal.ai", FullName: "Admin", PasswordHash: aHash, Role: auth.RoleAdmin, IsActive: true},
	})

	mlClient, err := mlclient.NewGRPCClient(lis.Addr().String())
	if err != nil {
		t.Fatalf("grpc client failed: %v", err)
	}
	defer func() { _ = mlClient.Close() }()

	authMgr := auth.NewManager(cfg.JWTSecret, time.Hour)
	auditWriter := audit.NewWriter(store, 256, 2)
	defer auditWriter.Close()
	canaryRouter := canary.NewRouter(store, c, mlClient)
	tele := metrics.NewTelemetry()

	srv := httpapi.NewServer(cfg, store, c, authMgr, mlClient, canaryRouter, auditWriter, tele)
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()
	client := ts.Client()

	// 1. Login validation
	code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]string{
		"email": "admin@crystal.ai", "password": "wrong",
	})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad password, got %d", code)
	}

	login := func(email, pass string) string {
		st, data := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]string{
			"email": email, "password": pass,
		})
		if st != http.StatusOK {
			t.Fatalf("login failed for %s: %d %s", email, st, string(data))
		}
		var out map[string]any
		_ = json.Unmarshal(data, &out)
		return out["access_token"].(string)
	}
	frontTok := login("frontliner@crystal.ai", "front-pass")
	reviewTok := login("reviewer@crystal.ai", "review-pass")
	adminTok := login("admin@crystal.ai", "admin-pass")

	// 2. RBAC matrix enforcement
	if st, _ := doJSON(t, client, http.MethodPut, ts.URL+"/api/v1/mlops/canary", frontTok, map[string]int{"canary_percent": 20}); st != http.StatusForbidden {
		t.Fatalf("expected frontliner 403 on canary, got %d", st)
	}
	if st, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/mlops/promote", reviewTok, map[string]string{"target_version": "lgbm-v1.0.0"}); st != http.StatusForbidden {
		t.Fatalf("expected reviewer 403 on promote, got %d", st)
	}

	// 3. Score with raw PII -> must mask everywhere & cache 2nd identical request
	scoreBody := map[string]any{
		"full_name":      "Budi Santoso",
		"nik":            "3201123456788901",
		"account_number": "123456789012",
		"features": map[string]any{
			"limit_bal": 150000, "sex": 1, "education": 2, "marriage": 1, "age": 34,
			"pay_0": 2, "pay_2": 1, "bill_amt1": 90000, "pay_amt1": 5000,
		},
	}
	st1, d1 := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/score", frontTok, scoreBody)
	if st1 != http.StatusOK {
		t.Fatalf("score 1 failed: %d %s", st1, string(d1))
	}
	var out1 map[string]any
	_ = json.Unmarshal(d1, &out1)
	if out1["cache_hit"].(bool) != false {
		t.Fatalf("expected cache miss on first request")
	}
	for _, rawSecret := range []string{"Budi Santoso", "3201123456788901", "123456789012"} {
		if strings.Contains(mockML.lastScorePayload, rawSecret) {
			t.Fatalf("raw PII leaked to gRPC payload: %s", rawSecret)
		}
		if strings.Contains(string(d1), rawSecret) {
			t.Fatalf("raw PII leaked in HTTP response: %s", rawSecret)
		}
	}
	appID := out1["application_id"].(string)

	st2, d2 := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/score", frontTok, scoreBody)
	if st2 != http.StatusOK {
		t.Fatalf("score 2 failed: %d %s", st2, string(d2))
	}
	var out2 map[string]any
	_ = json.Unmarshal(d2, &out2)
	if out2["cache_hit"].(bool) != true {
		t.Fatalf("expected cache hit on second identical request")
	}

	// 4. BatchScore
	batchItems := make([]map[string]any, 10)
	for i := range batchItems {
		batchItems[i] = scoreBody["features"].(map[string]any)
	}
	stB, dB := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/score/batch", frontTok, map[string]any{"items": batchItems})
	if stB != http.StatusOK || !strings.Contains(string(dB), `"item_count":10`) {
		t.Fatalf("batch score failed: %d %s", stB, string(dB))
	}

	// 5. Appeals (UU PDP Pasal 10)
	stA, dA := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/appeals", frontTok, map[string]string{
		"application_id":   appID,
		"applicant_reason": "Keterlambatan terjadi karena kendala teknis transfer bank.",
	})
	if stA != http.StatusCreated {
		t.Fatalf("create appeal failed: %d %s", stA, string(dA))
	}
	var appealOut map[string]any
	_ = json.Unmarshal(dA, &appealOut)
	appealID := appealOut["id"].(string)

	if stD, dD := doJSON(t, client, http.MethodPatch, ts.URL+"/api/v1/appeals/"+appealID+"/decide", reviewTok, map[string]string{
		"decision":      "APPROVED",
		"reviewer_note": "Bukti transfer diverifikasi valid oleh analis.",
	}); stD != http.StatusOK || !strings.Contains(string(dD), `"APPROVED"`) {
		t.Fatalf("decide appeal failed: %d %s", stD, string(dD))
	}

	// 6. MLOps flow: drift, canary, retrain, promote (blocked then ok), rollback, overview, metrics
	if st, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/mlops/drift/simulate", adminTok, map[string]string{"scenario": "data_drift"}); st != http.StatusOK {
		t.Fatalf("simulate drift failed: %d", st)
	}
	if st, _ := doJSON(t, client, http.MethodPut, ts.URL+"/api/v1/mlops/canary", adminTok, map[string]int{"canary_percent": 50}); st != http.StatusOK {
		t.Fatalf("update canary failed: %d", st)
	}
	if st, dR := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/mlops/retrain", adminTok, map[string]string{"architecture": "lightgbm", "reason": "Drift kritis"}); st != http.StatusAccepted || !strings.Contains(string(dR), "job-123") {
		t.Fatalf("trigger retrain failed: %d %s", st, string(dR))
	}

	mockML.fairnessBlockNext = true
	if st, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/mlops/promote", adminTok, map[string]any{"target_version": "lgbm-v1.0.0", "force_override": false}); st != http.StatusConflict {
		t.Fatalf("expected 409 blocked by fairness gate, got %d", st)
	}
	mockML.fairnessBlockNext = false
	if st, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/mlops/promote", adminTok, map[string]any{"target_version": "lgbm-v1.0.0"}); st != http.StatusOK {
		t.Fatalf("expected promote 200, got %d", st)
	}
	if st, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/mlops/rollback", adminTok, map[string]string{"reason": "Uji rollback"}); st != http.StatusOK {
		t.Fatalf("expected rollback 200, got %d", st)
	}

	// Probes & metrics
	if st, _ := doJSON(t, client, http.MethodGet, ts.URL+"/healthz", "", nil); st != http.StatusOK {
		t.Fatalf("healthz failed: %d", st)
	}
	if st, bodyM := doJSON(t, client, http.MethodGet, ts.URL+"/metrics", "", nil); st != http.StatusOK || !strings.Contains(string(bodyM), "crystal_scoring_requests_total 2") {
		t.Fatalf("metrics check failed: %d %s", st, string(bodyM))
	}
	if st, _ := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/overview", adminTok, nil); st != http.StatusOK {
		t.Fatalf("overview failed: %d", st)
	}

	// Ensure async audit writer flushed logs
	auditWriter.Close()
	if st, dL := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/audit-logs", adminTok, nil); st != http.StatusOK || !strings.Contains(string(dL), "MODEL_ROLLED_BACK") {
		t.Fatalf("audit logs missing expected events: %d %s", st, string(dL))
	}
}
