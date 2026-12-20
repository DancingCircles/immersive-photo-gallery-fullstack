package ingestion

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHTTPDownloaderUsesPracticalDefaultTimeout(t *testing.T) {
	downloader := NewHTTPDownloader(nil)
	if downloader.client.Timeout != 2*time.Minute {
		t.Fatalf("default timeout = %s, want %s", downloader.client.Timeout, 2*time.Minute)
	}
}

func TestHTTPDownloaderWritesResponseToWorkspace(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("downloader omitted User-Agent")
		}
		_, _ = w.Write([]byte("image-bytes"))
	}))
	defer server.Close()

	downloader := NewHTTPDownloader(server.Client())
	path, err := downloader.Download(context.Background(), SourceRecord{MediaURL: server.URL + "/image.jpg"}, t.TempDir())
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "image-bytes" {
		t.Fatalf("downloaded contents = %q, error = %v", contents, err)
	}
}

func TestHTTPDownloaderPreservesRetryableHTTPStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	_, err := NewHTTPDownloader(server.Client()).Download(context.Background(), SourceRecord{MediaURL: server.URL}, t.TempDir())
	var status *HTTPError
	if !errors.As(err, &status) || status.StatusCode != http.StatusServiceUnavailable || !IsRetryable(err) {
		t.Fatalf("Download() error = %v, want retryable HTTP 503", err)
	}
}

func TestHTTPDownloaderPreservesRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "120")
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer server.Close()
	_, err := NewHTTPDownloader(server.Client()).Download(context.Background(), SourceRecord{MediaURL: server.URL}, t.TempDir())
	var status *HTTPError
	if !errors.As(err, &status) || status.RetryAfter != 120*time.Second {
		t.Fatalf("Download() error = %v, retry after = %s", err, status.RetryAfter)
	}
}

func TestParseRetryAfterAcceptsHTTPDate(t *testing.T) {
	now := time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
	if got := parseRetryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now); got != 90*time.Second {
		t.Fatalf("parseRetryAfter date = %s, want 90s", got)
	}
}

func TestHTTPDownloaderCopiesOwnerFileURL(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "owner-image.jpg")
	if err := os.WriteFile(sourcePath, []byte("owner bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	mediaURL := "file:///" + filepath.ToSlash(sourcePath)
	path, err := NewHTTPDownloader(nil).Download(context.Background(), SourceRecord{MediaURL: mediaURL}, t.TempDir())
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "owner bytes" {
		t.Fatalf("copied contents = %q, error = %v", contents, err)
	}
}

func TestDatabaseDeduplicatorRejectsExactAndPerceptualDuplicates(t *testing.T) {
	for name, repository := range map[string]hashLookup{
		"exact":      {exact: true},
		"perceptual": {perceptual: []string{"0000000000000001"}},
	} {
		t.Run(name, func(t *testing.T) {
			deduplicator, err := NewDatabaseDeduplicator(&repository, 4)
			if err != nil {
				t.Fatal(err)
			}
			err = deduplicator.Check(context.Background(), InspectedMedia{SHA256: "sha", PerceptualHash: "0000000000000000"})
			if name == "exact" && !errors.Is(err, ErrExactDuplicate) {
				t.Fatalf("Check() error = %v, want exact duplicate", err)
			}
			if name == "perceptual" && !errors.Is(err, ErrPerceptualDuplicate) {
				t.Fatalf("Check() error = %v, want perceptual duplicate", err)
			}
		})
	}
}

func TestDatabaseDeduplicatorAllowsDistinctMedia(t *testing.T) {
	repository := hashLookup{perceptual: []string{"ffffffffffffffff"}}
	deduplicator, err := NewDatabaseDeduplicator(&repository, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := deduplicator.Check(context.Background(), InspectedMedia{SHA256: "new", PerceptualHash: "0000000000000000"}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
}

func TestDatabaseDeduplicatorSupportsLegacyPrefixedPerceptualHashes(t *testing.T) {
	repository := hashLookup{perceptual: []string{"p:0000000000000001"}}
	deduplicator, err := NewDatabaseDeduplicator(&repository, 4)
	if err != nil {
		t.Fatal(err)
	}
	err = deduplicator.Check(context.Background(), InspectedMedia{SHA256: "new", PerceptualHash: "p:0000000000000000"})
	if !errors.Is(err, ErrPerceptualDuplicate) {
		t.Fatalf("Check() error = %v, want perceptual duplicate", err)
	}
}

type hashLookup struct {
	exact      bool
	perceptual []string
}

func (r *hashLookup) HasExactSHA256(context.Context, string) (bool, error) { return r.exact, nil }
func (r *hashLookup) PerceptualHashes(context.Context) ([]string, error)   { return r.perceptual, nil }
