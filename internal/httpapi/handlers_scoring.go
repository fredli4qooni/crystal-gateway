package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	pb "crystal-gateway/gen/creditriskpb"
	"crystal-gateway/internal/auth"
	"crystal-gateway/internal/cache"
	"crystal-gateway/internal/canary"
	"crystal-gateway/internal/privacy"
	"crystal-gateway/internal/storage"

	"github.com/google/uuid"
)

const scoreCacheTTL = 5 * time.Minute

type creditFeaturesDTO struct {
	LimitBal  float64 `json:"limit_bal"`
	Sex       int32   `json:"sex"`
	Education int32   `json:"education"`
	Marriage  int32   `json:"marriage"`
	Age       int32   `json:"age"`
	Pay0      int32   `json:"pay_0"`
	Pay2      int32   `json:"pay_2"`
	Pay3      int32   `json:"pay_3"`
	Pay4      int32   `json:"pay_4"`
	Pay5      int32   `json:"pay_5"`
	Pay6      int32   `json:"pay_6"`
	BillAmt1  float64 `json:"bill_amt1"`
	BillAmt2  float64 `json:"bill_amt2"`
	BillAmt3  float64 `json:"bill_amt3"`
	BillAmt4  float64 `json:"bill_amt4"`
	BillAmt5  float64 `json:"bill_amt5"`
	BillAmt6  float64 `json:"bill_amt6"`
	PayAmt1   float64 `json:"pay_amt1"`
	PayAmt2   float64 `json:"pay_amt2"`
	PayAmt3   float64 `json:"pay_amt3"`
	PayAmt4   float64 `json:"pay_amt4"`
	PayAmt5   float64 `json:"pay_amt5"`
	PayAmt6   float64 `json:"pay_amt6"`
}

func (d creditFeaturesDTO) toProto() *pb.CreditFeatures {
	return &pb.CreditFeatures{
		LimitBal:  d.LimitBal,
		Sex:       d.Sex,
		Education: d.Education,
		Marriage:  d.Marriage,
		Age:       d.Age,
		Pay_0:     d.Pay0,
		Pay_2:     d.Pay2,
		Pay_3:     d.Pay3,
		Pay_4:     d.Pay4,
		Pay_5:     d.Pay5,
		Pay_6:     d.Pay6,
		BillAmt1:  d.BillAmt1,
		BillAmt2:  d.BillAmt2,
		BillAmt3:  d.BillAmt3,
		BillAmt4:  d.BillAmt4,
		BillAmt5:  d.BillAmt5,
		BillAmt6:  d.BillAmt6,
		PayAmt1:   d.PayAmt1,
		PayAmt2:   d.PayAmt2,
		PayAmt3:   d.PayAmt3,
		PayAmt4:   d.PayAmt4,
		PayAmt5:   d.PayAmt5,
		PayAmt6:   d.PayAmt6,
	}
}

func (d creditFeaturesDTO) validate() string {
	if d.LimitBal <= 0 {
		return "limit_bal harus lebih besar dari 0."
	}
	if d.Age < 18 || d.Age > 100 {
		return "age harus berada pada rentang 18 sampai 100 tahun."
	}
	if d.Sex != 1 && d.Sex != 2 {
		return "sex harus bernilai 1 (Laki-laki) atau 2 (Perempuan)."
	}
	if d.Education < 1 || d.Education > 4 {
		return "education harus bernilai 1 sampai 4."
	}
	if d.Marriage < 1 || d.Marriage > 3 {
		return "marriage harus bernilai 1 sampai 3."
	}
	return ""
}

type scoreRequestDTO struct {
	ApplicantName      string            `json:"full_name"`
	NIK                string            `json:"nik"`
	AccountNumber      string            `json:"account_number"`
	IncludeExplanation *bool             `json:"include_explanation"`
	Features           creditFeaturesDTO `json:"features"`
}

type explanationDTO struct {
	FeatureName   string  `json:"feature_name"`
	LabelID       string  `json:"label_id"`
	ImpactValue   float64 `json:"impact_value"`
	Direction     string  `json:"direction"`
	ExplanationID string  `json:"explanation_id"`
}

type cachedScorePayload struct {
	ModelVersion       string           `json:"model_version"`
	ModelLane          string           `json:"model_lane"`
	DefaultProbability float64          `json:"default_probability"`
	RiskTier           string           `json:"risk_tier"`
	InferenceLatencyMs float64          `json:"inference_latency_ms"`
	ApproveThreshold   float64          `json:"approve_threshold"`
	RejectThreshold    float64          `json:"reject_threshold"`
	Explanations       []explanationDTO `json:"explanations"`
}

func mapRiskTier(t pb.RiskTier) string {
	switch t {
	case pb.RiskTier_APPROVE:
		return "APPROVE"
	case pb.RiskTier_MANUAL_REVIEW:
		return "MANUAL_REVIEW"
	case pb.RiskTier_REJECT:
		return "REJECT"
	default:
		return "MANUAL_REVIEW"
	}
}

func mapDirection(d pb.ContributionDirection) string {
	if d == pb.ContributionDirection_INCREASE_RISK {
		return "INCREASE_RISK"
	}
	return "DECREASE_RISK"
}

func (s *Server) handleScore(w http.ResponseWriter, r *http.Request) {
	tStart := time.Now()
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req scoreRequestDTO
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON permintaan penilaian kredit tidak valid.")
		return
	}
	if msg := req.Features.validate(); msg != "" {
		WriteError(w, http.StatusBadRequest, msg)
		return
	}

	includeExp := true
	if req.IncludeExplanation != nil {
		includeExp = *req.IncludeExplanation
	}

	// UU PDP: mask all optional PII fields immediately before any gRPC, cache, DB, or log operation
	masked := privacy.MaskApplicantPII(privacy.ApplicantPII{
		FullName:      req.ApplicantName,
		NIK:           req.NIK,
		AccountNumber: req.AccountNumber,
	})
	protoFeatures := req.Features.toProto()

	canaryCfg, err := s.canary.GetConfig(r.Context())
	if err != nil {
		canaryCfg = &storage.CanaryConfig{ChampionVersion: "mlp-v1.0.0", ChallengerVersion: "lgbm-v1.0.0", CanaryPercent: 0}
	}
	lane := s.canary.ChooseLane(canaryCfg.CanaryPercent)
	targetModelVersion := canaryCfg.ChampionVersion
	if lane == "challenger" && canaryCfg.ChallengerVersion != "" {
		targetModelVersion = canaryCfg.ChallengerVersion
	}

	cacheKey := canary.ScoreCachePrefix + targetModelVersion + ":" + privacy.FeatureHash(targetModelVersion, includeExp, protoFeatures)

	var result cachedScorePayload
	cacheHit := false
	if cachedBytes, err := s.cache.Get(r.Context(), cacheKey); err == nil {
		if unErr := json.Unmarshal(cachedBytes, &result); unErr == nil {
			cacheHit = true
			result.ModelLane = lane
		}
	} else if !errors.Is(err, cache.ErrCacheMiss) {
		// Cache errors degrade gracefully to direct ML gRPC call
		cacheHit = false
	}

	if !cacheHit {
		grpcResp, gErr := s.mlClient.Score(r.Context(), &pb.ScoreRequest{
			RequestId:          traceID,
			ModelLane:          lane,
			Features:           protoFeatures,
			IncludeExplanation: includeExp,
		})
		if gErr != nil {
			WriteGRPCError(w, gErr)
			return
		}
		exps := make([]explanationDTO, 0, len(grpcResp.Explanations))
		for _, e := range grpcResp.Explanations {
			exps = append(exps, explanationDTO{
				FeatureName:   e.FeatureName,
				LabelID:       e.LabelId,
				ImpactValue:   e.ImpactValue,
				Direction:     mapDirection(e.Direction),
				ExplanationID: e.ExplanationId,
			})
		}
		result = cachedScorePayload{
			ModelVersion:       grpcResp.ModelVersion,
			ModelLane:          grpcResp.ModelLane,
			DefaultProbability: grpcResp.DefaultProbability,
			RiskTier:           mapRiskTier(grpcResp.RiskTier),
			InferenceLatencyMs: grpcResp.InferenceLatencyMs,
			ApproveThreshold:   grpcResp.ApproveThreshold,
			RejectThreshold:    grpcResp.RejectThreshold,
			Explanations:       exps,
		}
		if payloadBytes, mErr := json.Marshal(result); mErr == nil {
			_ = s.cache.Set(r.Context(), cacheKey, payloadBytes, scoreCacheTTL)
		}
	}

	appID := uuid.NewString()
	featJSON, _ := json.Marshal(req.Features)
	expJSON, _ := json.Marshal(result.Explanations)
	appRecord := storage.CreditApplication{
		ID:                  appID,
		TraceID:             traceID,
		ApplicantNameMasked: masked.FullNameMasked,
		NIKMasked:           masked.NIKMasked,
		AccountMasked:       masked.AccountMasked,
		FeaturesJSON:        featJSON,
		ModelVersion:        result.ModelVersion,
		ModelLane:           result.ModelLane,
		DefaultProbability:  result.DefaultProbability,
		RiskTier:            result.RiskTier,
		ApproveThreshold:    result.ApproveThreshold,
		RejectThreshold:     result.RejectThreshold,
		ExplanationsJSON:    expJSON,
		InferenceLatencyMs:  result.InferenceLatencyMs,
		CacheHit:            cacheHit,
		CreatedBy:           claims.UserID,
		CreatedAt:           time.Now().UTC(),
	}
	if err := s.store.SaveApplication(r.Context(), appRecord); err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal menyimpan hasil penilaian kredit.")
		return
	}

	gatewayMs := float64(time.Since(tStart).Microseconds()) / 1000.0
	s.metrics.RecordScoring(result.ModelLane, cacheHit, gatewayMs)

	details, _ := json.Marshal(map[string]any{
		"model_version": result.ModelVersion,
		"model_lane":    result.ModelLane,
		"risk_tier":     result.RiskTier,
		"cache_hit":     cacheHit,
		"nik_masked":    masked.NIKMasked,
		"latency_ms":    gatewayMs,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "CREDIT_SCORED",
		ResourceType: "credit_application",
		ResourceID:   appID,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusOK, map[string]any{
		"application_id":       appID,
		"trace_id":             traceID,
		"masked_pii":           masked,
		"model_version":        result.ModelVersion,
		"model_lane":           result.ModelLane,
		"default_probability":  result.DefaultProbability,
		"risk_tier":            result.RiskTier,
		"approve_threshold":    result.ApproveThreshold,
		"reject_threshold":     result.RejectThreshold,
		"explanations":         result.Explanations,
		"inference_latency_ms": result.InferenceLatencyMs,
		"gateway_latency_ms":   gatewayMs,
		"cache_hit":            cacheHit,
	})
}

type batchScoreRequestDTO struct {
	ModelLane string              `json:"model_lane"`
	Items     []creditFeaturesDTO `json:"items"`
}

func (s *Server) handleBatchScore(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req batchScoreRequestDTO
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON permintaan batch tidak valid.")
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 500 {
		WriteError(w, http.StatusBadRequest, "Jumlah item batch harus berada pada rentang 1 sampai 500.")
		return
	}

	protoItems := make([]*pb.ScoreRequest, 0, len(req.Items))
	for i, item := range req.Items {
		if msg := item.validate(); msg != "" {
			WriteError(w, http.StatusBadRequest, "Item batch ke-"+strconv.Itoa(i+1)+": "+msg)
			return
		}
		protoItems = append(protoItems, &pb.ScoreRequest{
			RequestId: traceID + "-" + strconv.Itoa(i),
			ModelLane: req.ModelLane,
			Features:  item.toProto(),
		})
	}

	lane := req.ModelLane
	if lane == "" {
		lane = "champion"
	}

	resp, err := s.mlClient.BatchScore(r.Context(), &pb.BatchScoreRequest{
		BatchId:   "batch-" + uuid.NewString()[:8],
		ModelLane: lane,
		Items:     protoItems,
	})
	if err != nil {
		WriteGRPCError(w, err)
		return
	}

	results := make([]map[string]any, 0, len(resp.Results))
	counts := map[string]int{"APPROVE": 0, "MANUAL_REVIEW": 0, "REJECT": 0}
	for _, res := range resp.Results {
		tier := mapRiskTier(res.RiskTier)
		counts[tier]++
		results = append(results, map[string]any{
			"request_id":          res.RequestId,
			"default_probability": res.DefaultProbability,
			"risk_tier":           tier,
		})
	}

	details, _ := json.Marshal(map[string]any{
		"batch_id":           resp.BatchId,
		"model_version":      resp.ModelVersion,
		"item_count":         len(results),
		"total_latency_ms":   resp.TotalLatencyMs,
		"throughput_per_sec": resp.ThroughputPerSec,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "CREDIT_BATCH_SCORED",
		ResourceType: "batch_score",
		ResourceID:   resp.BatchId,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusOK, map[string]any{
		"batch_id":           resp.BatchId,
		"model_version":      resp.ModelVersion,
		"model_lane":         resp.ModelLane,
		"item_count":         len(results),
		"tier_summary":       counts,
		"total_latency_ms":   resp.TotalLatencyMs,
		"throughput_per_sec": resp.ThroughputPerSec,
		"results":            results,
	})
}

func (s *Server) handleListApplications(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	filterUser := ""
	if claims.Role == auth.RoleFrontliner {
		filterUser = claims.UserID
	}
	items, err := s.store.ListApplications(r.Context(), filterUser, limit)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal memuat riwayat pengajuan kredit.")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
