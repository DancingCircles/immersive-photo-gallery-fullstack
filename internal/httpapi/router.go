// Package httpapi provides the public HTTP boundary.
package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

type ImageSource interface {
	OpenPublishedDisplay(context.Context, string) (io.ReadCloser, storage.Object, error)
	OpenPublishedThumbnail(context.Context, string) (io.ReadCloser, storage.Object, error)
}

// NewRouter creates the public API router.
func NewRouter(service *content.Service, readiness func(context.Context) error, logger *slog.Logger) http.Handler {
	return newRouter(service, nil, readiness, logger)
}

// NewRouterWithImages includes safe public display delivery for published works.
func NewRouterWithImages(service *content.Service, images ImageSource, readiness func(context.Context) error, logger *slog.Logger) http.Handler {
	return newRouter(service, images, readiness, logger)
}

func newRouter(service *content.Service, images ImageSource, readiness func(context.Context) error, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler)
	mux.Handle("GET /readyz", readyHandler(readiness))
	var summaryImageURL, detailImageURL imageURLFunc
	if images != nil {
		summaryImageURL = publicThumbnailURL
		detailImageURL = publicImageURL
		mux.Handle("GET /v1/works/{id}/image", workImageHandler(images))
		mux.Handle("GET /v1/works/{id}/thumbnail", workThumbnailHandler(images))
	}
	mux.Handle("GET /v1/works", worksHandler(service, summaryImageURL))
	mux.Handle("GET /v1/works/{id}", workDetailHandler(service, detailImageURL))
	mux.Handle("GET /v1/recommendations/current", currentRecommendationHandler(service, summaryImageURL))
	mux.Handle("GET /v1/recommendations/{date}", recommendationHandler(service, summaryImageURL))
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
