package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	pb "crystal-gateway/gen/creditriskpb"
	"crystal-gateway/internal/auth"
	"crystal-gateway/internal/storage"

	"github.com/go-chi/chi/v5"
)

func evalMetricsToMap(m *pb.EvaluationMetrics) map[string]any {
	if m == nil {
		return nil
	}
	cm := map[string]int64{"tn": 0, "fp": 0, "fn": 0, "tp": 0}
	if m.ConfusionMatrix != nil {
		cm["tn"] = m.ConfusionMatrix.Tn
		cm["fp"] = m.ConfusionMatrix.Fp
		cm["fn"] = m.ConfusionMatrix.Fn
		cm["tp"] = m.ConfusionMatrix.Tp
	}
	return map[string]any{
		"recall":            m.Recall,
		"precision":         m.Precision,
		"f1":                m.F1,
		"roc_auc":           m.RocAuc,
		"pr_auc":            m.PrAuc,
		"accuracy":          m.Accuracy,
		"confusion_matrix":  cm,
		"approve_threshold": m.ApproveThreshold,
		"reject_threshold":  m.RejectThreshold,
	}
}

func benchmarkToMap(b *pb.ModelBenchmark) map[string]any {
	if b == nil {
		return nil
	}
	return map[string]any{
		"native_p50_ms":           b.NativeP50Ms,
		"native_p95_ms":           b.NativeP95Ms,
		"native_p99_ms":           b.NativeP99Ms,
		"onnx_p50_ms":             b.OnnxP50Ms,
		"onnx_p95_ms":             b.OnnxP95Ms,
		"onnx_p99_ms":             b.OnnxP99Ms,
		"native_batch500_ms":      b.NativeBatch500Ms,
		"onnx_batch500_ms":        b.OnnxBatch500Ms,
		"onnx_throughput_per_sec": b.OnnxThroughputPerSec,
		"onnx_max_abs_diff":       b.OnnxMaxAbsDiff,
	}
}

func driftStatusToString(s pb.DriftStatus) string {
	switch s {
	case pb.DriftStatus_CRITICAL:
		return "CRITICAL"
	case pb.DriftStatus_WARNING:
		return "WARNING"
	default:
		return "NORMAL"
	}
}

func retrainStateToString(s pb.RetrainState) string {
	switch s {
	case pb.RetrainState_QUEUED:
		return "QUEUED"
	case pb.RetrainState_RUNNING:
		return "RUNNING"
	case pb.RetrainState_COMPLETED:
		return "COMPLETED"
	case pb.RetrainState_FAILED:
		return "FAILED"
	default:
		return "QUEUED"
	}
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tele := s.metrics.Snapshot(s.audit.DroppedCount())
	canaryCfg, _ := s.canary.SyncFromML(ctx)
	mlHealth, mlErr := s.mlClient.Health(ctx)
	pendingAppeals, _ := s.store.ListAppeals(ctx, "", "PENDING", 100)
	drifts, _ := s.store.ListDriftSnapshots(ctx, 1)
	recentLogs, _ := s.store.ListAuditLogs(ctx, 10)

	mlStatus := "UNAVAILABLE"
	loadedModels := []string{}
	if mlErr == nil && mlHealth != nil {
		mlStatus = mlHealth.Status
		loadedModels = mlHealth.LoadedModels
	}

	var latestDrift any = nil
	if len(drifts) > 0 {
		latestDrift = drifts[0]
	}

	WriteJSON(w, http.StatusOK, map[string]any{
		"telemetry":       tele,
		"circuit_state":   s.mlClient.CircuitState(),
		"ml_status":       mlStatus,
		"loaded_models":   loadedModels,
		"canary_config":   canaryCfg,
		"pending_appeals": len(pendingAppeals),
		"latest_drift":    latestDrift,
		"recent_audits":   recentLogs,
	})
}

func (s *Server) handleModelCard(w http.ResponseWriter, r *http.Request) {
	version := strings.TrimSpace(r.URL.Query().Get("model_version"))
	resp, err := s.mlClient.GetModelCard(r.Context(), &pb.ModelCardRequest{ModelVersion: version})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}
	models := make([]map[string]any, 0, len(resp.AllModels))
	for _, m := range resp.AllModels {
		models = append(models, map[string]any{
			"model_version": m.ModelVersion,
			"model_name":    m.ModelName,
			"architecture":  m.Architecture,
			"role":          m.Role,
			"test_metrics":  evalMetricsToMap(m.TestMetrics),
			"benchmark":     benchmarkToMap(m.Benchmark),
		})
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"model_version":             resp.ModelVersion,
		"model_name":                resp.ModelName,
		"dataset_name":              resp.DatasetName,
		"total_rows":                resp.TotalRows,
		"train_rows":                resp.TrainRows,
		"val_rows":                  resp.ValRows,
		"test_rows":                 resp.TestRows,
		"positive_rate":             resp.PositiveRate,
		"intended_use_id":           resp.IntendedUseId,
		"limitations_id":            resp.LimitationsId,
		"ethical_considerations_id": resp.EthicalConsiderationsId,
		"test_metrics":              evalMetricsToMap(resp.TestMetrics),
		"benchmark":                 benchmarkToMap(resp.Benchmark),
		"all_models":                models,
		"generated_at":              resp.GeneratedAt,
	})
}

func (s *Server) handleFairness(w http.ResponseWriter, r *http.Request) {
	modelVer := strings.TrimSpace(r.URL.Query().Get("model_version"))
	compareWith := strings.TrimSpace(r.URL.Query().Get("compare_with"))
	resp, err := s.mlClient.GetFairnessAudit(r.Context(), &pb.FairnessAuditRequest{
		ModelVersion:       modelVer,
		CompareWithVersion: compareWith,
	})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}
	groups := make([]map[string]any, 0, len(resp.GroupMetrics))
	for _, g := range resp.GroupMetrics {
		groups = append(groups, map[string]any{
			"attribute":             g.Attribute,
			"group_label":           g.GroupLabel,
			"sample_count":          g.SampleCount,
			"positive_label_rate":   g.PositiveLabelRate,
			"selection_rate":        g.SelectionRate,
			"true_positive_rate":    g.TruePositiveRate,
			"false_positive_rate":   g.FalsePositiveRate,
			"equal_opportunity_gap": g.EqualOpportunityGap,
			"meets_threshold":       g.MeetsThreshold,
		})
	}
	proxies := make([]map[string]any, 0, len(resp.ProxyCorrelations))
	for _, p := range resp.ProxyCorrelations {
		proxies = append(proxies, map[string]any{
			"sensitive_attribute": p.SensitiveAttribute,
			"feature_name":        p.FeatureName,
			"feature_label_id":    p.FeatureLabelId,
			"correlation":         p.Correlation,
			"risk_level":          p.RiskLevel,
		})
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"model_version":             resp.ModelVersion,
		"overall_recall":            resp.OverallRecall,
		"max_equal_opportunity_gap": resp.MaxEqualOpportunityGap,
		"max_subgroup_recall_drop":  resp.MaxSubgroupRecallDrop,
		"fairness_gate_passed":      resp.FairnessGatePassed,
		"gate_reason_id":            resp.GateReasonId,
		"group_metrics":             groups,
		"proxy_correlations":        proxies,
		"evaluated_at":              resp.EvaluatedAt,
	})
}

func (s *Server) handleListDrift(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListDriftSnapshots(r.Context(), 20)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal memuat riwayat snapshot drift.")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type simulateDriftRequest struct {
	Scenario                string  `json:"scenario"`
	DelayedLabelDefaultRate float64 `json:"delayed_label_default_rate"`
}

func (s *Server) handleSimulateDrift(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req simulateDriftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.Scenario = "normal"
	}
	if req.Scenario == "" {
		req.Scenario = "normal"
	}

	resp, err := s.mlClient.AnalyzeDrift(r.Context(), &pb.DriftRequest{
		Scenario:                req.Scenario,
		DelayedLabelDefaultRate: req.DelayedLabelDefaultRate,
	})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}

	features := make([]map[string]any, 0, len(resp.FeatureDrifts))
	for _, f := range resp.FeatureDrifts {
		features = append(features, map[string]any{
			"feature_name":  f.FeatureName,
			"label_id":      f.LabelId,
			"psi":           f.Psi,
			"baseline_mean": f.BaselineMean,
			"current_mean":  f.CurrentMean,
			"status":        driftStatusToString(f.Status),
		})
	}
	statusStr := driftStatusToString(resp.Status)
	payload := map[string]any{
		"snapshot_id":           resp.SnapshotId,
		"scenario":              resp.Scenario,
		"model_version":         resp.ModelVersion,
		"overall_psi":           resp.OverallPsi,
		"score_drift_psi":       resp.ScoreDriftPsi,
		"status":                statusStr,
		"diagnosis_id":          resp.DiagnosisId,
		"recommended_action_id": resp.RecommendedActionId,
		"retrain_recommended":   resp.RetrainRecommended,
		"sample_count":          resp.SampleCount,
		"feature_drifts":        features,
		"evaluated_at":          resp.EvaluatedAt,
	}
	rawPayload, _ := json.Marshal(payload)
	_ = s.store.SaveDriftSnapshot(r.Context(), storage.DriftSnapshot{
		ID:                 resp.SnapshotId,
		Scenario:           resp.Scenario,
		ModelVersion:       resp.ModelVersion,
		OverallPSI:         resp.OverallPsi,
		ScoreDriftPSI:      resp.ScoreDriftPsi,
		Status:             statusStr,
		RetrainRecommended: resp.RetrainRecommended,
		PayloadJSON:        rawPayload,
		CreatedAt:          time.Now().UTC(),
	})

	details, _ := json.Marshal(map[string]any{
		"scenario":    resp.Scenario,
		"overall_psi": resp.OverallPsi,
		"status":      statusStr,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "DRIFT_ANALYZED",
		ResourceType: "drift_snapshot",
		ResourceID:   resp.SnapshotId,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusOK, payload)
}

type triggerRetrainRequest struct {
	Reason       string `json:"reason"`
	Scenario     string `json:"scenario"`
	Architecture string `json:"architecture"`
}

func (s *Server) handleTriggerRetrain(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req triggerRetrainRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON permintaan retraining tidak valid.")
		return
	}
	if req.Architecture == "" {
		req.Architecture = "lightgbm"
	}

	resp, err := s.mlClient.TriggerRetrain(r.Context(), &pb.RetrainRequest{
		TriggeredBy:  claims.Email,
		Reason:       req.Reason,
		Scenario:     req.Scenario,
		Architecture: req.Architecture,
	})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}

	details, _ := json.Marshal(map[string]any{
		"architecture": req.Architecture,
		"scenario":     req.Scenario,
		"reason":       req.Reason,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "RETRAIN_TRIGGERED",
		ResourceType: "retrain_job",
		ResourceID:   resp.JobId,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusAccepted, map[string]any{
		"job_id":  resp.JobId,
		"state":   retrainStateToString(resp.State),
		"message": resp.Message,
	})
}

func (s *Server) handleRetrainStatus(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(chi.URLParam(r, "jobId"))
	resp, err := s.mlClient.GetRetrainStatus(r.Context(), &pb.RetrainStatusRequest{JobId: jobID})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"job_id":               resp.JobId,
		"state":                retrainStateToString(resp.State),
		"progress_percent":     resp.ProgressPercent,
		"stage_message":        resp.StageMessage,
		"candidate_version":    resp.CandidateVersion,
		"candidate_metrics":    evalMetricsToMap(resp.CandidateMetrics),
		"champion_metrics":     evalMetricsToMap(resp.ChampionMetrics),
		"fairness_gate_passed": resp.FairnessGatePassed,
		"error_message":        resp.ErrorMessage,
		"updated_at":           resp.UpdatedAt,
	})
}

type updateCanaryRequest struct {
	CanaryPercent int `json:"canary_percent"`
}

func (s *Server) handleUpdateCanary(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req updateCanaryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON pengaturan canary tidak valid.")
		return
	}
	cfg, err := s.canary.UpdateCanary(r.Context(), req.CanaryPercent, claims.Email)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	details, _ := json.Marshal(map[string]any{
		"canary_percent": cfg.CanaryPercent,
		"champion":       cfg.ChampionVersion,
		"challenger":     cfg.ChallengerVersion,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "CANARY_UPDATED",
		ResourceType: "canary_config",
		ResourceID:   "singleton",
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusOK, cfg)
}

type promoteModelRequest struct {
	TargetVersion  string `json:"target_version"`
	ForceOverride  bool   `json:"force_override"`
	OverrideReason string `json:"override_reason"`
}

func (s *Server) handlePromoteModel(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req promoteModelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON promosi model tidak valid.")
		return
	}
	req.TargetVersion = strings.TrimSpace(req.TargetVersion)
	if req.TargetVersion == "" {
		WriteError(w, http.StatusBadRequest, "target_version wajib diisi.")
		return
	}

	resp, err := s.canary.Promote(r.Context(), &pb.PromoteRequest{
		TargetVersion:  req.TargetVersion,
		RequestedBy:    claims.Email,
		ForceOverride:  req.ForceOverride,
		OverrideReason: req.OverrideReason,
	})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}

	action := "MODEL_PROMOTED"
	statusCode := http.StatusOK
	if !resp.Promoted {
		action = "MODEL_PROMOTE_BLOCKED"
		statusCode = http.StatusConflict
	}

	details, _ := json.Marshal(map[string]any{
		"previous_champion":    resp.PreviousChampion,
		"new_champion":         resp.NewChampion,
		"fairness_gate_passed": resp.FairnessGatePassed,
		"force_override":       req.ForceOverride,
		"override_reason":      req.OverrideReason,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       action,
		ResourceType: "model_registry",
		ResourceID:   req.TargetVersion,
		DetailsJSON:  details,
	})

	WriteJSON(w, statusCode, map[string]any{
		"promoted":             resp.Promoted,
		"previous_champion":    resp.PreviousChampion,
		"new_champion":         resp.NewChampion,
		"fairness_gate_passed": resp.FairnessGatePassed,
		"message":              resp.Message,
	})
}

type rollbackModelRequest struct {
	TargetVersion string `json:"target_version"`
	Reason        string `json:"reason"`
}

func (s *Server) handleRollbackModel(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req rollbackModelRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	resp, err := s.canary.Rollback(r.Context(), &pb.RollbackRequest{
		TargetVersion: strings.TrimSpace(req.TargetVersion),
		RequestedBy:   claims.Email,
		Reason:        strings.TrimSpace(req.Reason),
	})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}

	details, _ := json.Marshal(map[string]any{
		"previous_champion": resp.PreviousChampion,
		"active_champion":   resp.ActiveChampion,
		"reason":            req.Reason,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "MODEL_ROLLED_BACK",
		ResourceType: "model_registry",
		ResourceID:   resp.ActiveChampion,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusOK, map[string]any{
		"rolled_back":       resp.RolledBack,
		"previous_champion": resp.PreviousChampion,
		"active_champion":   resp.ActiveChampion,
		"message":           resp.Message,
	})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	logs, err := s.store.ListAuditLogs(r.Context(), limit)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal memuat jejak audit.")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": logs})
}
