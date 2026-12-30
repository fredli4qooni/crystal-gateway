package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"crystal-gateway/internal/mlclient"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type traceKey string

const traceContextKey traceKey = "crystal_trace_id"

func TraceIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID := r.Header.Get("X-Trace-Id")
		if traceID == "" {
			traceID = uuid.NewString()
		}
		w.Header().Set("X-Trace-Id", traceID)
		ctx := context.WithValue(r.Context(), traceContextKey, traceID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func TraceIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(traceContextKey).(string); ok && v != "" {
		return v
	}
	return uuid.NewString()
}

func WriteJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func WriteError(w http.ResponseWriter, statusCode int, msg string) {
	WriteJSON(w, statusCode, map[string]any{
		"error":   http.StatusText(statusCode),
		"message": msg,
	})
}

func DecodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func WriteGRPCError(w http.ResponseWriter, err error) {
	if errors.Is(err, mlclient.ErrCircuitOpen) {
		WriteError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	st, ok := status.FromError(err)
	if !ok {
		WriteError(w, http.StatusInternalServerError, "Terjadi gangguan internal saat memproses permintaan.")
		return
	}
	switch st.Code() {
	case codes.InvalidArgument:
		WriteError(w, http.StatusBadRequest, st.Message())
	case codes.NotFound:
		WriteError(w, http.StatusNotFound, st.Message())
	case codes.FailedPrecondition:
		WriteError(w, http.StatusConflict, st.Message())
	case codes.DeadlineExceeded:
		WriteError(w, http.StatusGatewayTimeout, "Batas waktu pemanggilan layanan ML terlampaui.")
	case codes.Unavailable:
		WriteError(w, http.StatusServiceUnavailable, "Layanan ML sementara tidak dapat dihubungi.")
	default:
		WriteError(w, http.StatusBadGateway, st.Message())
	}
}
