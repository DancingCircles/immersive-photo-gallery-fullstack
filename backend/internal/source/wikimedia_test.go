package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

func TestWikimediaAdapterConvertsFileMetadataAndContinuation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("generator"); got != "search" {
			t.Fatalf("generator = %q", got)
		}
		if got := r.URL.Query().Get("iiprop"); got != "url|extmetadata" {
			t.Fatalf("iiprop = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"continue":{"gsroffset":10},"query":{"pages":{"123":{"pageid":123,"title":"File:Example.jpg","imageinfo":[{"url":"https://upload.example/Example.jpg","descriptionurl":"https://commons.example/File:Example.jpg","extmetadata":{"Artist":{"value":"<a>Jane Doe</a>"},"ImageDescription":{"value":"<p>A <b>complete</b> mountain description.</p><p>Second paragraph.</p>"},"LicenseShortName":{"value":"CC BY-SA 4.0"},"LicenseUrl":{"value":"https://creativecommons.org/licenses/by-sa/4.0/"},"Credit":{"value":"Jane Doe"}}}]}}}}`))
	}))
	defer server.Close()

	adapter, err := NewWikimediaAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	page, err := adapter.List(context.Background(), Query{Term: "example", Limit: 5})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if page.Continue != "10" || len(page.Records) != 1 {
		t.Fatalf("page = %+v", page)
	}
	record := page.Records[0]
	if record.Provider != "wikimedia" || record.ExternalID != "123" || record.Title != "Example" || record.Description != "A complete mountain description.\nSecond paragraph." || record.LicenseName != "CC BY-SA" || record.CreatorName != "Jane Doe" || record.MediaURL == "" || record.SourceURL == "" {
		t.Fatalf("record = %+v", record)
	}
	if record.LicenseSnapshot == "" {
		t.Fatal("license snapshot was not retained")
	}
}

func TestWikimediaAdapterRetainsMissingLicenseForRejection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"query":{"pages":{"1":{"pageid":1,"imageinfo":[{"url":"https://upload.example/a.jpg","descriptionurl":"https://commons.example/a","extmetadata":{"Artist":{"value":"A"}}}]}}}}`))
	}))
	defer server.Close()
	adapter, err := NewWikimediaAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	page, err := adapter.List(context.Background(), Query{Term: "missing"})
	if err != nil || len(page.Records) != 1 {
		t.Fatalf("List = %+v, %v", page, err)
	}
	if !errors.Is(ingestion.ValidateLicense(page.Records[0]), ingestion.ErrLicenseRejected) {
		t.Fatalf("missing license record was not rejected by policy: %+v", page.Records[0])
	}
	if page.Records[0].LicenseURL != "https://commons.example/a" {
		t.Fatalf("license URL fallback = %q, want Commons file page", page.Records[0].LicenseURL)
	}
}

func TestWikimediaAdapterAcceptsNumericExtensionMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"query":{"pages":{"1":{"pageid":1,"imageinfo":[{"url":"https://upload.example/a.jpg","descriptionurl":"https://commons.example/a","extmetadata":{"Artist":{"value":"A"},"LicenseShortName":{"value":"CC BY"},"LicenseUrl":{"value":"https://creativecommons.org/licenses/by/4.0/"},"CommonsMetadataExtension":{"value":1}}}]}}}}`))
	}))
	defer server.Close()
	adapter, err := NewWikimediaAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	page, err := adapter.List(context.Background(), Query{Term: "numeric"})
	if err != nil || len(page.Records) != 1 {
		t.Fatalf("List = %+v, %v", page, err)
	}
}

func TestWikimediaAdapterClassifiesRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer server.Close()
	adapter, err := NewWikimediaAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.List(context.Background(), Query{Term: "rate"})
	if !ingestion.IsRetryable(err) {
		t.Fatalf("List error = %v, want retryable 429", err)
	}
}
