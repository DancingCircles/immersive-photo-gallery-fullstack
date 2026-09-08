package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

func TestHealthAndReadiness(t *testing.T) {
	service := content.NewService(&routerRepository{})
	router := NewRouter(service, func(context.Context) error { return nil }, slog.Default())

	for _, path := range []string{"/healthz", "/readyz"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"data"`) {
			t.Fatalf("%s status/body = %d/%s, want success envelope", path, response.Code, response.Body.String())
		}
		if response.Header().Get("X-Request-ID") == "" {
			t.Fatalf("%s did not include request ID", path)
		}
	}
}

func TestReadinessFailureIsSafe(t *testing.T) {
	service := content.NewService(&routerRepository{})
	router := NewRouter(service, func(context.Context) error { return context.DeadlineExceeded }, slog.Default())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"error"`) {
		t.Fatalf("readyz status/body = %d/%s, want 503 error envelope", response.Code, response.Body.String())
	}
}

func TestWorksRouteReturnsEnvelope(t *testing.T) {
	service := content.NewService(&routerRepository{})
	router := NewRouter(service, func(context.Context) error { return nil }, slog.Default())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/works?limit=99", nil))

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"items"`) {
		t.Fatalf("works status/body = %d/%s, want page envelope", response.Code, response.Body.String())
	}
}

type routerRepository struct{}

func (routerRepository) ListWorks(context.Context, content.WorkFilters) (content.CursorPage[content.WorkSummary], error) {
	return content.CursorPage[content.WorkSummary]{}, nil
}
func (routerRepository) GetWork(context.Context, string) (content.WorkDetail, error) {
	return content.WorkDetail{}, content.ErrNotFound
}
func (routerRepository) GetRecommendation(context.Context, string) (content.Recommendation, error) {
	return content.Recommendation{}, content.ErrRecommendationUnavailable
}
func (routerRepository) GetCurrentRecommendation(context.Context) (content.Recommendation, error) {
	return content.Recommendation{}, content.ErrRecommendationUnavailable
}
