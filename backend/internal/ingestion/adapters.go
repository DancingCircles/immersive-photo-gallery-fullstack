package ingestion

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/media"
)

const DefaultPerceptualDistance = 5

// HTTPDownloader stores a single media response inside the caller's temporary
// workspace. Workspace cleanup remains owned by Service.
type HTTPDownloader struct {
	client    *http.Client
	userAgent string
	pacer     *AdaptivePacer
}

func NewHTTPDownloader(client *http.Client) *HTTPDownloader {
	return NewHTTPDownloaderWithUserAgent(client, "immersive-photo-gallery-ingestion/1.0")
}

// NewHTTPDownloaderWithUserAgent keeps download requests identifiable to
// Wikimedia, matching the contactable identity used for metadata collection.
func NewHTTPDownloaderWithUserAgent(client *http.Client, userAgent string) *HTTPDownloader {
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = "immersive-photo-gallery-ingestion/1.0"
	}
	return &HTTPDownloader{client: client, userAgent: strings.TrimSpace(userAgent), pacer: NewAdaptivePacer()}
}

func (d *HTTPDownloader) Download(ctx context.Context, source SourceRecord, destinationDir string) (string, error) {
	parsed, err := url.Parse(source.MediaURL)
	if err != nil {
		return "", fmt.Errorf("ingestion: invalid media URL")
	}
	if parsed.Scheme == "file" {
		return copyOwnerFile(parsed, destinationDir)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("ingestion: invalid media URL")
	}
	if err := d.pacer.Wait(ctx); err != nil {
		return "", fmt.Errorf("ingestion: wait for source pacing: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", fmt.Errorf("ingestion: create media request: %w", err)
	}
	request.Header.Set("User-Agent", d.userAgent)
	response, err := d.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("ingestion: download media: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		retryAfter := parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
		if response.StatusCode == http.StatusTooManyRequests {
			d.pacer.RateLimited(retryAfter)
		}
		return "", &HTTPError{StatusCode: response.StatusCode, RetryAfter: retryAfter, Err: fmt.Errorf("media response status %s", response.Status)}
	}
	d.pacer.Succeeded()

	extension := filepath.Ext(parsed.Path)
	if extension == "" || len(extension) > 10 {
		extension = ".download"
	}
	file, err := os.CreateTemp(destinationDir, "media-*"+extension)
	if err != nil {
		return "", fmt.Errorf("ingestion: create temporary media: %w", err)
	}
	path := file.Name()
	defer func() {
		_ = file.Close()
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("ingestion: protect temporary media: %w", err)
	}
	if _, err := io.Copy(file, response.Body); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("ingestion: write downloaded media: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("ingestion: close downloaded media: %w", err)
	}
	return path, nil
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if retryAt, err := http.ParseTime(value); err == nil && retryAt.After(now) {
		return retryAt.Sub(now)
	}
	return 0
}

func copyOwnerFile(parsed *url.URL, destinationDir string) (string, error) {
	path := filepath.FromSlash(parsed.Path)
	if len(path) >= 3 && path[0] == filepath.Separator && path[2] == ':' {
		path = path[1:]
	}
	source, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("ingestion: open owner media: %w", err)
	}
	defer source.Close()
	extension := filepath.Ext(path)
	if extension == "" || len(extension) > 10 {
		extension = ".download"
	}
	destination, err := os.CreateTemp(destinationDir, "media-*"+extension)
	if err != nil {
		return "", fmt.Errorf("ingestion: create temporary media: %w", err)
	}
	destinationPath := destination.Name()
	if err := destination.Chmod(0o600); err != nil {
		_ = destination.Close()
		_ = os.Remove(destinationPath)
		return "", fmt.Errorf("ingestion: protect temporary media: %w", err)
	}
	if _, err := io.Copy(destination, source); err != nil {
		_ = destination.Close()
		_ = os.Remove(destinationPath)
		return "", fmt.Errorf("ingestion: copy owner media: %w", err)
	}
	if err := destination.Close(); err != nil {
		_ = os.Remove(destinationPath)
		return "", fmt.Errorf("ingestion: close owner media: %w", err)
	}
	return destinationPath, nil
}

// MediaInspector adapts the deterministic media package to the pipeline.
type MediaInspector struct{}

func (MediaInspector) Inspect(ctx context.Context, path string) (InspectedMedia, error) {
	if err := ctx.Err(); err != nil {
		return InspectedMedia{}, err
	}
	inspection, err := media.Inspect(path)
	if err != nil {
		return InspectedMedia{}, err
	}
	return InspectedMedia{TempPath: path, ContentType: inspection.ContentType, Extension: inspection.Extension, SHA256: inspection.SHA256, PerceptualHash: inspection.PerceptualHash, Width: inspection.Width, Height: inspection.Height, ByteSize: inspection.ByteSize, ProcessingVersion: "v1"}, nil
}

type hashRepository interface {
	HasExactSHA256(context.Context, string) (bool, error)
	PerceptualHashes(context.Context) ([]string, error)
}

// DatabaseDeduplicator applies exact matching before perceptual matching so
// a binary duplicate is always reported with the more specific reason.
type DatabaseDeduplicator struct {
	repository hashRepository
	threshold  int
}

func NewDatabaseDeduplicator(repository hashRepository, threshold int) (*DatabaseDeduplicator, error) {
	if repository == nil || threshold < 0 || threshold > 64 {
		return nil, fmt.Errorf("ingestion: invalid duplicate checker")
	}
	return &DatabaseDeduplicator{repository: repository, threshold: threshold}, nil
}

func (d *DatabaseDeduplicator) Check(ctx context.Context, inspected InspectedMedia) error {
	found, err := d.repository.HasExactSHA256(ctx, inspected.SHA256)
	if err != nil {
		return fmt.Errorf("ingestion: exact duplicate lookup: %w", err)
	}
	if found {
		return ErrExactDuplicate
	}
	candidate, err := parsePerceptualHash(inspected.PerceptualHash)
	if err != nil {
		return fmt.Errorf("ingestion: parse perceptual hash: %w", err)
	}
	existing, err := d.repository.PerceptualHashes(ctx)
	if err != nil {
		return fmt.Errorf("ingestion: perceptual duplicate lookup: %w", err)
	}
	for _, hash := range existing {
		other, err := parsePerceptualHash(hash)
		if err != nil {
			return fmt.Errorf("ingestion: parse stored perceptual hash: %w", err)
		}
		if bitsOnesCount64(candidate^other) <= d.threshold {
			return ErrPerceptualDuplicate
		}
	}
	return nil
}

func parsePerceptualHash(value string) (uint64, error) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "p:")
	return strconv.ParseUint(value, 16, 64)
}

func bitsOnesCount64(value uint64) int {
	count := 0
	for value != 0 {
		value &= value - 1
		count++
	}
	return count
}
