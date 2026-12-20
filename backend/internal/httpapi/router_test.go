package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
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

func TestRouterServesPublishedRenditionsForSummariesAndDetails(t *testing.T) {
	service := content.NewService(&imageRepository{})
	router := NewRouterWithImages(service, fakeImageSource{}, func(context.Context) error { return nil }, slog.Default())

	works := httptest.NewRecorder()
	router.ServeHTTP(works, httptest.NewRequest(http.MethodGet, "/v1/works", nil))
	if works.Code != http.StatusOK || !strings.Contains(works.Body.String(), `"url":"/v1/works/work-1/thumbnail"`) {
		t.Fatalf("works = %d/%s", works.Code, works.Body.String())
	}
	image := httptest.NewRecorder()
	router.ServeHTTP(image, httptest.NewRequest(http.MethodGet, "/v1/works/work-1/image", nil))
	if image.Code != http.StatusOK || image.Header().Get("Content-Type") != "image/webp" || image.Header().Get("Access-Control-Allow-Origin") != "*" || image.Body.String() != "display-bytes" {
		t.Fatalf("image = %d/%q/%q", image.Code, image.Header().Get("Content-Type"), image.Body.String())
	}
	thumbnail := httptest.NewRecorder()
	router.ServeHTTP(thumbnail, httptest.NewRequest(http.MethodGet, "/v1/works/work-1/thumbnail", nil))
	if thumbnail.Code != http.StatusOK || thumbnail.Body.String() != "thumbnail-bytes" {
		t.Fatalf("thumbnail = %d/%q", thumbnail.Code, thumbnail.Body.String())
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

type imageRepository struct{ routerRepository }

func (imageRepository) ListWorks(context.Context, content.WorkFilters) (content.CursorPage[content.WorkSummary], error) {
	return content.CursorPage[content.WorkSummary]{Items: []content.WorkSummary{{ID: "work-1", Image: content.ImageAsset{URL: "derivatives/private.webp"}}}}, nil
}

type fakeImageSource struct{}

func (fakeImageSource) OpenPublishedDisplay(context.Context, string) (io.ReadCloser, storage.Object, error) {
	return io.NopCloser(strings.NewReader("display-bytes")), storage.Object{ContentType: "image/webp", Size: 13}, nil
}

func (fakeImageSource) OpenPublishedThumbnail(context.Context, string) (io.ReadCloser, storage.Object, error) {
	return io.NopCloser(strings.NewReader("thumbnail-bytes")), storage.Object{ContentType: "image/webp", Size: 15}, nil
}
