// Package httpapi provides the public HTTP boundary.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

// NewRouter creates the public API router.
func NewRouter(service *content.Service, readiness func(context.Context) error, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler)
	mux.Handle("GET /readyz", readyHandler(readiness))
	mux.Handle("GET /v1/works", worksHandler(service))
	mux.Handle("GET /v1/works/{id}", workDetailHandler(service))
	mux.Handle("GET /v1/recommendations/current", currentRecommendationHandler(service))
	mux.Handle("GET /v1/recommendations/{date}", recommendationHandler(service))
	return withMiddleware(mux, logger)
}

func writeData(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": value})
}

func writeError(w http.ResponseWriter, status int, code, message, requestID string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
		"code": code, "message": message, "requestId": requestID,
	}})
}
