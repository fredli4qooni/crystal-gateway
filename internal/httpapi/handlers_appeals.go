package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"crystal-gateway/internal/auth"
	"crystal-gateway/internal/storage"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type createAppealRequest struct {
	ApplicationID   string `json:"application_id"`
	ApplicantReason string `json:"applicant_reason"`
}

type decideAppealRequest struct {
	Decision     string `json:"decision"`
	ReviewerNote string `json:"reviewer_note"`
}

func (s *Server) handleCreateAppeal(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())

	var req createAppealRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON pengajuan keberatan tidak valid.")
		return
	}
	req.ApplicationID = strings.TrimSpace(req.ApplicationID)
	req.ApplicantReason = strings.TrimSpace(req.ApplicantReason)
	if req.ApplicationID == "" || req.ApplicantReason == "" {
		WriteError(w, http.StatusBadRequest, "application_id dan applicant_reason wajib diisi.")
		return
	}

	app, err := s.store.GetApplicationByID(r.Context(), req.ApplicationID)
	if errors.Is(err, storage.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "Pengajuan kredit tidak ditemukan.")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal memeriksa pengajuan kredit.")
		return
	}
	if claims.Role == auth.RoleFrontliner && app.CreatedBy != claims.UserID {
		WriteError(w, http.StatusForbidden, "Anda hanya dapat mengajukan keberatan untuk pengajuan milik Anda.")
		return
	}

	created, err := s.store.CreateAppeal(r.Context(), storage.Appeal{
		ID:              uuid.NewString(),
		ApplicationID:   req.ApplicationID,
		SubmittedBy:     claims.UserID,
		ApplicantReason: req.ApplicantReason,
		Status:          "PENDING",
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal menyimpan pengajuan keberatan.")
		return
	}

	details, _ := json.Marshal(map[string]any{
		"application_id": req.ApplicationID,
		"risk_tier":      app.RiskTier,
		"model_version":  app.ModelVersion,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "APPEAL_SUBMITTED",
		ResourceType: "appeal",
		ResourceID:   created.ID,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListAppeals(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	submittedFilter := ""
	if claims.Role == auth.RoleFrontliner {
		submittedFilter = claims.UserID
	}

	items, err := s.store.ListAppeals(r.Context(), submittedFilter, statusFilter, limit)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal memuat antrean keberatan.")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDecideAppeal(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	traceID := TraceIDFromContext(r.Context())
	id := strings.TrimSpace(chi.URLParam(r, "id"))

	var req decideAppealRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON keputusan keberatan tidak valid.")
		return
	}
	decision := strings.ToUpper(strings.TrimSpace(req.Decision))
	note := strings.TrimSpace(req.ReviewerNote)
	if decision != "APPROVED" && decision != "REJECTED" {
		WriteError(w, http.StatusBadRequest, "decision harus bernilai APPROVED atau REJECTED.")
		return
	}
	if note == "" {
		WriteError(w, http.StatusBadRequest, "reviewer_note wajib diisi sebagai dasar jejak audit.")
		return
	}

	updated, err := s.store.DecideAppeal(r.Context(), id, claims.UserID, decision, note)
	if errors.Is(err, storage.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "Data keberatan tidak ditemukan.")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal memperbarui keputusan keberatan.")
		return
	}

	details, _ := json.Marshal(map[string]any{
		"decision":      decision,
		"reviewer_note": note,
	})
	s.audit.Record(storage.AuditLog{
		TraceID:      traceID,
		ActorID:      claims.UserID,
		ActorEmail:   claims.Email,
		ActorRole:    claims.Role,
		Action:       "APPEAL_DECIDED",
		ResourceType: "appeal",
		ResourceID:   id,
		DetailsJSON:  details,
	})

	WriteJSON(w, http.StatusOK, updated)
}
