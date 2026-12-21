package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

type catalogWorks interface {
	ListWorks(context.Context, content.WorkFilters) (content.CursorPage[content.WorkSummary], error)
	GetWork(context.Context, string) (content.WorkDetail, error)
}

type openDerivative func(context.Context, string) (io.ReadCloser, storage.Object, error)

type catalogAsset struct {
	Src    string `json:"src"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Alt    string `json:"alt"`
}

type catalogWork struct {
	ID             string       `json:"id"`
	Title          string       `json:"title"`
	Photographer   string       `json:"photographerName"`
	PublishedAt    time.Time    `json:"publishedAt"`
	Category       string       `json:"category"`
	Thumbnail      catalogAsset `json:"thumbnail"`
	Image          catalogAsset `json:"image"`
	LocalizedTitle string       `json:"localizedTitle,omitempty"`
	Tags           []string     `json:"tags"`
}

var catalogID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,149}$")

func exportCatalog(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("catalog export", flag.ContinueOnError)
	destination := flags.String("output", "", "new directory for the published snapshot")
	if len(args) == 0 || args[0] != "export" {
		return fmt.Errorf("usage: owner catalog export --output <new-directory>")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *destination == "" || flags.NArg() != 0 {
		return fmt.Errorf("usage: owner catalog export --output <new-directory>")
	}
	objects, err := storage.NewMinIO(cfg.Ingestion.MinIOEndpoint, cfg.Ingestion.MinIOBucket, cfg.Ingestion.MinIOAccessKey, cfg.Ingestion.MinIOSecretKey, cfg.Ingestion.MinIOUseSSL)
	if err != nil {
		return err
	}
	images := postgres.NewPublicImageStore(pool, objects)
	count, err := writeCatalog(ctx, *destination, postgres.NewContentRepository(pool), images.OpenPublishedThumbnail, images.OpenPublishedDisplay)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "Exported %d published works to %s\n", count, *destination)
	return err
}

func writeCatalog(ctx context.Context, destination string, works catalogWorks, thumbnail, display openDerivative) (int, error) {
	destination = filepath.Clean(destination)
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		return 0, fmt.Errorf("catalog export needs a new destination directory: %s", destination)
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".catalog-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(stage)
	if err = os.MkdirAll(filepath.Join(stage, "frontend", "public", "art", "exported"), 0755); err != nil {
		return 0, err
	}
	catalogDir := filepath.Join(stage, "shared", "catalog")
	if err = os.MkdirAll(catalogDir, 0755); err != nil {
		return 0, err
	}

	index := []catalogWork{}
	details := map[string]map[string]any{}
	featured := []string{}
	cursor := ""
	for {
		page, err := works.ListWorks(ctx, content.WorkFilters{Limit: 48, Cursor: cursor})
		if err != nil {
			return 0, err
		}
		for _, summary := range page.Items {
			id := summary.ID
			if !catalogID.MatchString(id) || details[id] != nil {
				return 0, fmt.Errorf("invalid or repeated public work ID %q", id)
			}
			detail, err := works.GetWork(ctx, id)
			if err != nil {
				return 0, fmt.Errorf("load %s: %w", id, err)
			}
			a := detail.Attribution
			if !publicHTTPS(a.SourceURL) || !publicHTTPS(a.LicenseURL) || strings.TrimSpace(a.LicenseName) == "" ||
				strings.TrimSpace(a.CreatorName) == "" || strings.TrimSpace(detail.Analysis.Summary) == "" ||
				strings.TrimSpace(detail.Title) == "" || strings.TrimSpace(detail.Photographer) == "" || detail.PublishedAt.IsZero() {
				return 0, fmt.Errorf("work %s lacks required catalogue metadata, attribution or image analysis", id)
			}
			alt := detail.Title + " by " + detail.Photographer
			thumb, err := exportImage(ctx, stage, id, "-thumb", alt, summary.Image, thumbnail)
			if err != nil {
				return 0, err
			}
			image, err := exportImage(ctx, stage, id, "", alt, detail.Image, display)
			if err != nil {
				return 0, err
			}
			tags := detail.Analysis.Tags
			category := "摄影"
			if len(tags) == 0 {
				tags = []string{category}
			} else {
				category = tags[0]
			}
			index = append(index, catalogWork{id, detail.Title, detail.Photographer, detail.PublishedAt,
				category, thumb, image, detail.LocalizedTitle, tags})
			details[id] = map[string]any{
				"artistStatement": detail.Description, "localizedDescription": detail.LocalizedDescription,
				"imageAnalysis": detail.Analysis.Summary, "promptZh": detail.PromptZH,
				"promptEn": detail.PromptEN, "negativePrompt": detail.NegativePrompt,
				"attribution": map[string]string{"sourceUrl": a.SourceURL, "licenseName": a.LicenseName,
					"licenseUrl": a.LicenseURL, "creditLine": a.CreatorName + " · 已缩放与转换为 WebP"},
			}
			if len(featured) < 12 {
				featured = append(featured, id)
			}
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor || len(page.Items) == 0 {
			return 0, fmt.Errorf("invalid catalogue pagination")
		}
		cursor = page.NextCursor
	}
	if len(index) == 0 {
		return 0, fmt.Errorf("there are no eligible published works to export")
	}
	for name, value := range map[string]any{"index": index, "details": details, "featured": featured} {
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(filepath.Join(catalogDir, name+".json"), append(data, '\n'), 0644); err != nil {
			return 0, err
		}
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		return 0, fmt.Errorf("catalogue destination already exists: %s", destination)
	}
	return len(index), os.Rename(stage, destination)
}

func publicHTTPS(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func exportImage(ctx context.Context, stage, id, suffix, alt string, asset content.ImageAsset, open openDerivative) (catalogAsset, error) {
	const maxSize = 16 << 20
	if asset.Format != "webp" || asset.Width <= 0 || asset.Height <= 0 {
		return catalogAsset{}, fmt.Errorf("invalid WebP metadata for %s%s", id, suffix)
	}
	body, _, err := open(ctx, id)
	if err != nil {
		return catalogAsset{}, fmt.Errorf("open %s%s: %w", id, suffix, err)
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxSize+1))
	if err != nil {
		return catalogAsset{}, fmt.Errorf("read %s%s: %w", id, suffix, err)
	}
	if len(data) < 12 || len(data) > maxSize || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return catalogAsset{}, fmt.Errorf("invalid or oversized WebP for %s%s", id, suffix)
	}
	name := "display.webp"
	if suffix == "-thumb" {
		name = "thumbnail.webp"
	}
	folder := filepath.Join(stage, "frontend", "public", "art", "exported", id)
	if err := os.MkdirAll(folder, 0755); err != nil {
		return catalogAsset{}, err
	}
	if err := os.WriteFile(filepath.Join(folder, name), data, 0644); err != nil {
		return catalogAsset{}, err
	}
	return catalogAsset{"/art/exported/" + id + "/" + name, asset.Width, asset.Height, alt}, nil
}
