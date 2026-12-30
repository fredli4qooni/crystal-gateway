package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"crystal-gateway/internal/auth"
	"crystal-gateway/internal/storage"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "Format JSON permintaan login tidak valid.")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		WriteError(w, http.StatusBadRequest, "Email dan kata sandi wajib diisi.")
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil || !user.IsActive || !auth.CheckPassword(user.PasswordHash, req.Password) {
		WriteError(w, http.StatusUnauthorized, "Email atau kata sandi tidak sesuai.")
		return
	}

	token, exp, err := s.auth.GenerateToken(user)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "Gagal menerbitkan token autentikasi.")
		return
	}

	s.audit.Record(storage.AuditLog{
		TraceID:      TraceIDFromContext(r.Context()),
		ActorID:      user.ID,
		ActorEmail:   user.Email,
		ActorRole:    user.Role,
		Action:       "AUTH_LOGIN",
		ResourceType: "user",
		ResourceID:   user.ID,
		DetailsJSON:  json.RawMessage(`{"method":"password"}`),
	})

	WriteJSON(w, http.StatusOK, map[string]any{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_at":   exp.UTC().Format(time.RFC3339),
		"user": map[string]any{
			"id":        user.ID,
			"email":     user.Email,
			"full_name": user.FullName,
			"role":      user.Role,
		},
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		WriteError(w, http.StatusUnauthorized, "Pengguna belum terautentikasi.")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"id":        claims.UserID,
		"email":     claims.Email,
		"full_name": claims.FullName,
		"role":      claims.Role,
	})
}
