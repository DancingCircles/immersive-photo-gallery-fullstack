// Command owner provides the private ingestion administration interface.
package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/source"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "owner error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		printUsage(output)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	repository := postgres.NewIngestionRepository(pool)

	switch args[0] {
	case "source":
		adapter, err := source.NewWikimediaAdapter("", nil)
		if err != nil {
			return err
		}
		return sourceSync(ctx, repository, adapter, args[1:], output)
	case "import":
		return manualImport(ctx, repository, args[1:], output)
	case "jobs":
		return retryJob(ctx, repository, args[1:], output)
	case "rejections":
		return inspectRejections(ctx, repository, args[1:], output)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

type queueRepository interface {
	UpsertSource(context.Context, ingestion.SourceRecord) (ingestion.SourceRecord, error)
	Enqueue(context.Context, string) (ingestion.Job, error)
}

func sourceSync(ctx context.Context, repository queueRepository, adapter source.Adapter, args []string, output io.Writer) error {
	if len(args) == 0 || args[0] != "sync" {
		return fmt.Errorf("usage: owner source sync --query <term>")
	}
	flags := flag.NewFlagSet("source sync", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	query := flags.String("query", "", "Wikimedia search query")
	limit := flags.Int("limit", 10, "results per page (1-50)")
	continuation := flags.String("continue", "", "Wikimedia continuation token")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	page, err := adapter.List(ctx, source.Query{Term: *query, Limit: *limit, Continue: *continuation})
	if err != nil {
		return err
	}
	for _, record := range page.Records {
		stored, err := repository.UpsertSource(ctx, record)
		if err != nil {
			return err
		}
		if _, err := repository.Enqueue(ctx, stored.ID); err != nil {
			return err
		}
	}
	fmt.Fprintf(output, "queued=%d", len(page.Records))
	if page.Continue != "" {
		fmt.Fprintf(output, " continue=%s", page.Continue)
	}
	fprintln(output)
	return nil
}

func manualImport(ctx context.Context, repository queueRepository, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("import", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	filePath := flags.String("file", "", "local image file")
	sourceURL := flags.String("source-url", "", "canonical source page URL")
	license := flags.String("license", "", "license name")
	creator := flags.String("creator", "", "creator name")
	licenseURL := flags.String("license-url", "", "license URL")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" || strings.TrimSpace(*sourceURL) == "" || strings.TrimSpace(*license) == "" || strings.TrimSpace(*creator) == "" || strings.TrimSpace(*licenseURL) == "" {
		return fmt.Errorf("usage: owner import --file <path> --source-url <url> --license <name> --license-url <url> --creator <name>")
	}
	absolute, err := filepath.Abs(*filePath)
	if err != nil {
		return fmt.Errorf("resolve import file: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil || info.IsDir() {
		return fmt.Errorf("import file is not a readable file")
	}
	hash, err := hashFile(absolute)
	if err != nil {
		return err
	}
	mediaURL := "file:///" + strings.ReplaceAll(filepath.ToSlash(absolute), " ", "%20")
	record := ingestion.SourceRecord{Provider: "owner", ExternalID: hash, SourceURL: *sourceURL, MediaURL: mediaURL, CreatorName: *creator, LicenseName: *license, LicenseURL: *licenseURL, LicenseSnapshot: `{"kind":"owner-import"}`}
	stored, err := repository.UpsertSource(ctx, record)
	if err != nil {
		return err
	}
	job, err := repository.Enqueue(ctx, stored.ID)
	if err != nil {
		return err
	}
	fprintf(output, "queued job=%s source=%s\n", job.ID, stored.ID)
	return nil
}

func retryJob(ctx context.Context, repository *postgres.IngestionRepository, args []string, output io.Writer) error {
	if len(args) == 0 || args[0] != "retry" {
		return fmt.Errorf("usage: owner jobs retry --id <uuid>")
	}
	flags := flag.NewFlagSet("jobs retry", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("id", "", "failed job ID")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return fmt.Errorf("usage: owner jobs retry --id <uuid>")
	}
	if err := repository.RetryJob(ctx, *id); err != nil {
		return err
	}
	fprintf(output, "requeued job=%s\n", *id)
	return nil
}

func inspectRejections(ctx context.Context, repository *postgres.IngestionRepository, args []string, output io.Writer) error {
	if len(args) == 0 || args[0] != "inspect" {
		return fmt.Errorf("usage: owner rejections inspect --limit <n>")
	}
	flags := flag.NewFlagSet("rejections inspect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	limit := flags.Int("limit", 20, "number of rejections (1-100)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	items, err := repository.ListRejections(ctx, *limit)
	if err != nil {
		return err
	}
	for _, item := range items {
		fmt.Fprintf(output, "%s reason=%s attempts=%d at=%s\n", item.SourceID, item.ReasonCode, item.AttemptCount, item.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))
	}
	return nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open import file: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("hash import file: %w", err)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func printUsage(output io.Writer) {
	fprintln(output, "owner source sync --query <term> [--limit 10] [--continue <token>]")
	fprintln(output, "owner import --file <path> --source-url <url> --license <name> --license-url <url> --creator <name>")
	fprintln(output, "owner jobs retry --id <uuid>")
	fprintln(output, "owner rejections inspect [--limit 20]")
}

func fprintf(output io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(output, format, args...)
}
func fprintln(output io.Writer, args ...any) { _, _ = fmt.Fprintln(output, args...) }
