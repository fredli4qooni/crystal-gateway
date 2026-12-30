package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"crystal-gateway/internal/storage"
)

func TestPasswordAndTokenLifecycle(t *testing.T) {
	hash, err := HashPassword("SecretPass!123")
	if err != nil {
		t.Fatalf("hash failed: %v", err)
	}
	if !CheckPassword(hash, "SecretPass!123") {
		t.Fatalf("expected valid password match")
	}
	if CheckPassword(hash, "WrongPass") {
		t.Fatalf("expected wrong password rejected")
	}

	mgr := NewManager("unit-test-secret", time.Hour)
	u := &storage.User{ID: "u-1", Email: "admin@crystal.ai", FullName: "Admin Uji", Role: RoleAdmin}
	tok, _, err := mgr.GenerateToken(u)
	if err != nil {
		t.Fatalf("generate token failed: %v", err)
	}
	claims, err := mgr.ParseToken(tok)
	if err != nil {
		t.Fatalf("parse token failed: %v", err)
	}
	if claims.Role != RoleAdmin || claims.Email != u.Email {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	expiredMgr := NewManager("unit-test-secret", -1*time.Minute)
	expiredTok, _, _ := expiredMgr.GenerateToken(u)
	if _, err := mgr.ParseToken(expiredTok); err == nil {
		t.Fatalf("expected expired token error")
	}
}

func TestRBACMiddleware(t *testing.T) {
	mgr := NewManager("unit-test-secret", time.Hour)
	frontUser := &storage.User{ID: "u-f", Email: "f@crystal.ai", Role: RoleFrontliner}
	adminUser := &storage.User{ID: "u-a", Email: "a@crystal.ai", Role: RoleAdmin}

	frontTok, _, _ := mgr.GenerateToken(frontUser)
	adminTok, _, _ := mgr.GenerateToken(adminUser)

	handler := mgr.Authenticate(RequireRoles(RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// 1. No token -> 401
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. Wrong role -> 403
	reqF := httptest.NewRequest(http.MethodPost, "/admin", nil)
	reqF.Header.Set("Authorization", "Bearer "+frontTok)
	recF := httptest.NewRecorder()
	handler.ServeHTTP(recF, reqF)
	if recF.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", recF.Code)
	}

	// 3. Valid role -> 200
	reqA := httptest.NewRequest(http.MethodPost, "/admin", nil)
	reqA.Header.Set("Authorization", "Bearer "+adminTok)
	recA := httptest.NewRecorder()
	handler.ServeHTTP(recA, reqA)
	if recA.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recA.Code)
	}
}
