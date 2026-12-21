// Command owner provides the private ingestion administration interface.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/daily"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/source"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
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
	case "catalog":
		return exportCatalog(ctx, cfg, pool, args[1:], output)
	case "source":
		if len(args) > 1 && args[1] == "daily" {
			return runDailySource(ctx, cfg, repository, args[2:], output)
		}
		adapter, err := source.NewWikimediaAdapter("", nil)
		if err != nil {
			return err
		}
		return sourceSync(ctx, repository, adapter, args[1:], output)
	case "jobs":
		return retryJob(ctx, repository, args[1:], output)
	case "works":
		if len(args) > 1 && args[1] == "curate" {
			return curateWorks(ctx, cfg, repository, args[2:], output)
		}
		return setWorkStatus(ctx, repository, args[1:], output)
	case "rejections":
		return inspectRejections(ctx, repository, args[1:], output)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func curateWorks(ctx context.Context, cfg config.Config, repository *postgres.IngestionRepository, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("works curate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	limit := flags.Int("limit", 100, "published works to review (1-1000)")
	apply := flags.Bool("apply", false, "delete AI-rejected works and their media")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !cfg.Enrichment.Enabled {
		return fmt.Errorf("ENRICHMENT_ENABLED must be true for works curate")
	}
	if cfg.Ingestion.MinIOEndpoint == "" {
		return fmt.Errorf("MINIO_ENDPOINT and MINIO_BUCKET are required for works curate")
	}
	client, err := analysis.NewDeepSeekVisionClient(cfg.Enrichment.DeepSeekBaseURL, cfg.Enrichment.DeepSeekAPIKey, cfg.Enrichment.DeepSeekVisionModel, nil)
	if err != nil {
		return err
	}
	objects, err := storage.NewMinIO(cfg.Ingestion.MinIOEndpoint, cfg.Ingestion.MinIOBucket, cfg.Ingestion.MinIOAccessKey, cfg.Ingestion.MinIOSecretKey, cfg.Ingestion.MinIOUseSSL)
	if err != nil {
		return err
	}
	candidates, err := repository.ListPublishedCurationCandidates(ctx, *limit)
	if err != nil {
		return err
	}
	kept, rejected := 0, 0
	for _, candidate := range candidates {
		body, object, err := objects.Open(ctx, candidate.ObjectKey)
		if err != nil {
			return fmt.Errorf("open %s: %w", candidate.PublicID, err)
		}
		bytes, readErr := io.ReadAll(body)
		closeErr := body.Close()
		if readErr != nil {
			return fmt.Errorf("read %s: %w", candidate.PublicID, readErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close %s: %w", candidate.PublicID, closeErr)
		}
		contentType := candidate.ContentType
		if object.ContentType != "" {
			contentType = object.ContentType
		}
		decision, err := client.Curate(ctx, analysis.Image{Bytes: bytes, ContentType: contentType})
		if err != nil {
			return fmt.Errorf("curate %s: %w", candidate.PublicID, err)
		}
		if decision.Accepted {
			kept++
			fprintf(output, "keep work=%s reason=%s\n", candidate.PublicID, decision.Reason)
			continue
		}
		rejected++
		fprintf(output, "reject work=%s reason=%s\n", candidate.PublicID, decision.Reason)
		if !*apply {
			continue
		}
		keys, err := repository.PurgeCurationRejectedWork(ctx, candidate.PublicID)
		if err != nil {
			return err
		}
		for _, key := range keys {
			if err := objects.Delete(ctx, key); err != nil {
				return fmt.Errorf("deleted work=%s from database but could not delete object %s: %w", candidate.PublicID, key, err)
			}
		}
		fprintf(output, "deleted work=%s objects=%d\n", candidate.PublicID, len(keys))
	}
	fprintf(output, "reviewed=%d kept=%d rejected=%d applied=%t\n", len(candidates), kept, rejected, *apply)
	return nil
}

func runDailySource(ctx context.Context, cfg config.Config, repository *postgres.IngestionRepository, args []string, output io.Writer) error {
	if len(args) == 0 || args[0] != "run" {
		return fmt.Errorf("usage: owner source daily run [--date YYYY-MM-DD]")
	}
	flags := flag.NewFlagSet("source daily run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	date := flags.String("date", time.Now().In(time.FixedZone("CST", 8*60*60)).Format("2006-01-02"), "Shanghai batch date")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	parsed, err := time.Parse("2006-01-02", *date)
	if err != nil {
		return fmt.Errorf("date must be YYYY-MM-DD")
	}
	userAgent := cfg.Daily.WikimediaUserAgent
	if userAgent == "" || (!strings.Contains(userAgent, "@") && !strings.Contains(userAgent, "http")) {
		return fmt.Errorf("WIKIMEDIA_USER_AGENT must include contact information for daily source runs")
	}
	adapter, err := source.NewWikimediaAdapterWithUserAgent("", userAgent, nil)
	if err != nil {
		return err
	}
	curator, err := daily.NewCurator(adapter, postgres.NewDailyRepository(repository.Pool()), repository, 20, 120)
	if err != nil {
		return err
	}
	batch, err := curator.Collect(ctx, parsed)
	if err != nil {
		return err
	}
	fprintf(output, "batch=%s date=%s theme=%s\n", batch.ID, batch.Date, batch.Theme)
	return nil
}

type queueRepository interface {
	UpsertSource(context.Context, ingestion.SourceRecord) (ingestion.SourceRecord, error)
	Enqueue(context.Context, string) (ingestion.Job, error)
}

type workRepository interface {
	SetWorkStatus(context.Context, string, string) error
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

func setWorkStatus(ctx context.Context, repository workRepository, args []string, output io.Writer) error {
	if len(args) == 0 || (args[0] != "publish" && args[0] != "unpublish") {
		return fmt.Errorf("usage: owner works publish|unpublish --id <public-id>")
	}
	flags := flag.NewFlagSet("works "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("id", "", "public work ID")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return fmt.Errorf("usage: owner works publish|unpublish --id <public-id>")
	}
	status, verb := "published", "published"
	if args[0] == "unpublish" {
		status, verb = "draft", "unpublished"
	}
	if err := repository.SetWorkStatus(ctx, *id, status); err != nil {
		return err
	}
	fprintf(output, "%s work=%s\n", verb, *id)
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

func printUsage(output io.Writer) {
	fprintln(output, "owner source sync --query <term> [--limit 10] [--continue <token>]")
	fprintln(output, "owner source daily run [--date YYYY-MM-DD]")
	fprintln(output, "owner jobs retry --id <uuid>")
	fprintln(output, "owner catalog export --output <new-directory>")
	fprintln(output, "owner works publish|unpublish --id <public-id>")
	fprintln(output, "owner works curate [--limit 100] [--apply]")
	fprintln(output, "owner rejections inspect [--limit 20]")
}

func fprintf(output io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(output, format, args...)
}
func fprintln(output io.Writer, args ...any) { _, _ = fmt.Fprintln(output, args...) }
