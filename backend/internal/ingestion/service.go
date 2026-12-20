package ingestion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	medialib "github.com/DancingCircles/immersive-photo-gallery-api/internal/media"
	"github.com/google/uuid"
)

const (
	RejectionLicense             = "LICENSE_REJECTED"
	RejectionInvalidMedia        = "INVALID_MEDIA"
	RejectionExactDuplicate      = "EXACT_DUPLICATE"
	RejectionPerceptualDuplicate = "PERCEPTUAL_DUPLICATE"
	RejectionCurationRejected    = "CURATION_REJECTED"
	RejectionDailyTargetReached  = "DAILY_TARGET_REACHED"
)

type Downloader interface {
	Download(context.Context, SourceRecord, string) (string, error)
}
type Inspector interface {
	Inspect(context.Context, string) (InspectedMedia, error)
}
type Deduplicator interface {
	Check(context.Context, InspectedMedia) error
}
type Store interface {
	Store(context.Context, string, InspectedMedia) (StoreResult, error)
	Delete(context.Context, []MediaObject) error
}

// ExhibitionGate reviews a validated local image before it is stored or made
// into a work. A rejected image never reaches object storage or the works
// table. Model outages are returned as errors so the normal retry policy can
// decide what to do; an unavailable gate must not silently lower quality.
type ExhibitionGate interface {
	Review(context.Context, string, string) (CurationDecision, error)
}

type CurationDecision struct {
	Accepted bool
	Reason   string
	// ReviewToken is opaque to ingestion. A combined gate uses it to retain
	// the scoring response only until this accepted image receives a work ID.
	ReviewToken string
}

// CombinedAdmissionGate performs one vision request that both selects the
// image and prepares its scoring result. Persist is intentionally after the
// immutable work exists; Discard ensures rejected and failed candidates leave
// no in-memory result behind.
type CombinedAdmissionGate interface {
	ExhibitionGate
	Persist(context.Context, string, CurationDecision) error
	Discard(CurationDecision)
}

// AdmissionScoreState holds the aesthetic-scoring enrichment job while a
// combined gate persists its already computed result. A persistence failure
// returns the job to the regular scoring queue as a safe fallback.
type AdmissionScoreState interface {
	SucceedAdmissionScore(context.Context, string) error
	RetryAdmissionScore(context.Context, string) error
}

// CompletionAnalyzer observes a completed ingestion. It must persist its own
// failure state; an unavailable model must never undo a safely stored image.
type CompletionAnalyzer interface {
	AnalyzeStored(context.Context, string, string, string) error
}

type WorkspaceManager interface {
	CreateTemp(root, pattern string) (string, error)
	RemoveAll(path string) error
}

type osWorkspace struct{}

func (osWorkspace) CreateTemp(root, pattern string) (string, error) {
	return os.MkdirTemp(root, pattern)
}
func (osWorkspace) RemoveAll(path string) error { return os.RemoveAll(path) }

type ServiceConfig struct {
	TempDir             string
	RetryPolicy         RetryPolicy
	Workspace           WorkspaceManager
	NewWorkID           func() string
	Analyzer            CompletionAnalyzer
	Gate                ExhibitionGate
	AdmissionScoreState AdmissionScoreState
}

type Service struct {
	tempDir             string
	policy              RetryPolicy
	workspace           WorkspaceManager
	downloader          Downloader
	inspector           Inspector
	deduplicator        Deduplicator
	store               Store
	repository          JobRepository
	newWorkID           func() string
	analyzer            CompletionAnalyzer
	gate                ExhibitionGate
	admissionScoreState AdmissionScoreState
}

func NewService(config ServiceConfig, downloader Downloader, inspector Inspector, deduplicator Deduplicator, store Store, repository JobRepository) (*Service, error) {
	if !config.RetryPolicy.valid() {
		return nil, ErrInvalidRetryPolicy
	}
	if config.TempDir == "" {
		return nil, fmt.Errorf("ingestion: temp dir is required")
	}
	if downloader == nil || inspector == nil || deduplicator == nil || store == nil || repository == nil {
		return nil, fmt.Errorf("ingestion: service dependencies are required")
	}
	if config.Workspace == nil {
		config.Workspace = osWorkspace{}
	}
	if config.NewWorkID == nil {
		config.NewWorkID = uuid.NewString
	}
	return &Service{tempDir: config.TempDir, policy: config.RetryPolicy, workspace: config.Workspace, downloader: downloader, inspector: inspector, deduplicator: deduplicator, store: store, repository: repository, newWorkID: config.NewWorkID, analyzer: config.Analyzer, gate: config.Gate, admissionScoreState: config.AdmissionScoreState}, nil
}

// StoreFailure preserves the objects uploaded by a failed store attempt for
// Task 5 compensation. Returned slices are defensive copies.
type StoreFailure struct {
	err     error
	created []MediaObject
}

func (e *StoreFailure) Error() string                 { return e.err.Error() }
func (e *StoreFailure) Unwrap() error                 { return e.err }
func (e *StoreFailure) CreatedObjects() []MediaObject { return cloneObjects(e.created) }

func cloneObjects(items []MediaObject) []MediaObject { return append([]MediaObject(nil), items...) }
func cloneMedia(media ProcessedMedia) ProcessedMedia {
	media.Objects = cloneObjects(media.Objects)
	return media
}

func (s *Service) Process(ctx context.Context, job Job) (returnedErr error) {
	if job.State != Claimed {
		return ErrInvalidTransition
	}
	if job.AttemptCount < 1 || job.AttemptCount > s.policy.MaxAttempts() {
		return ErrInvalidAttempt
	}
	dir, err := s.workspace.CreateTemp(s.tempDir, "ingestion-*")
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := s.workspace.RemoveAll(dir); cleanupErr != nil {
			returnedErr = errors.Join(returnedErr, cleanupErr)
		}
	}()
	rejectSafely := func(code string, cause error) error {
		// A rejection must never be recorded while its downloaded binary is
		// known to remain on disk. The defer still protects every other exit.
		if cleanupErr := s.workspace.RemoveAll(dir); cleanupErr != nil {
			return errors.Join(cause, cleanupErr)
		}
		return s.reject(ctx, job, code, cause)
	}
	if err := ValidateLicense(job.Source); err != nil {
		return rejectSafely(RejectionLicense, err)
	}
	path, err := s.downloader.Download(ctx, job.Source, dir)
	if err != nil {
		return s.handleFailure(ctx, job, err)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	media, err := s.inspector.Inspect(ctx, path)
	if err != nil {
		return rejectSafely(RejectionInvalidMedia, errors.Join(ErrInvalidMedia, err))
	}
	media.TempPath = path
	if err := s.deduplicator.Check(ctx, media); err != nil {
		if errors.Is(err, ErrExactDuplicate) {
			return rejectSafely(RejectionExactDuplicate, err)
		}
		if errors.Is(err, ErrPerceptualDuplicate) {
			return rejectSafely(RejectionPerceptualDuplicate, err)
		}
		return s.handleFailure(ctx, job, err)
	}
	var combinedGate CombinedAdmissionGate
	var curation CurationDecision
	if s.gate != nil {
		previewPath, err := medialib.CreateCurationPreview(media.TempPath, filepath.Join(dir, "curation-preview"))
		if err != nil {
			return rejectSafely(RejectionInvalidMedia, errors.Join(ErrInvalidMedia, err))
		}
		decision, err := s.gate.Review(ctx, previewPath, "image/webp")
		if err != nil {
			return s.handleFailure(ctx, job, err)
		}
		if !decision.Accepted {
			if gate, ok := s.gate.(CombinedAdmissionGate); ok {
				gate.Discard(decision)
			}
			reason := strings.TrimSpace(decision.Reason)
			if reason == "" {
				reason = "not selected for exhibition"
			}
			return rejectSafely(RejectionCurationRejected, fmt.Errorf("%w: %s", ErrCurationRejected, reason))
		}
		curation = decision
		combinedGate, _ = s.gate.(CombinedAdmissionGate)
	}
	defer func() {
		if combinedGate != nil && curation.ReviewToken != "" {
			combinedGate.Discard(curation)
		}
	}()
	workID := s.newWorkID()
	stored, err := s.store.Store(ctx, workID, media)
	if err != nil {
		return s.handleFailure(ctx, job, errors.Join(err, s.compensate(ctx, stored.CreatedObjects)))
	}
	result := JobResult{Job: job, Source: job.Source, WorkID: workID, Media: cloneMedia(stored.Media), AdmissionScoringPending: combinedGate != nil && curation.ReviewToken != "", CompletedAt: time.Now().UTC()}
	if err := s.repository.Complete(ctx, result); err != nil {
		return s.handleFailure(ctx, job, errors.Join(err, s.compensate(ctx, stored.CreatedObjects)))
	}
	if combinedGate != nil && curation.ReviewToken != "" {
		if err := combinedGate.Persist(ctx, workID, curation); err == nil {
			if s.admissionScoreState != nil {
				_ = s.admissionScoreState.SucceedAdmissionScore(ctx, workID)
			}
		} else if s.admissionScoreState != nil {
			_ = s.admissionScoreState.RetryAdmissionScore(ctx, workID)
		}
		curation.ReviewToken = ""
	}
	// Completion is durable before analysis starts. Analysis failures are saved
	// by the analyzer for a later retry and cannot turn the image into a failed
	// ingestion job.
	if s.analyzer != nil {
		for _, object := range stored.Media.Objects {
			if object.Kind == "original" {
				_ = s.analyzer.AnalyzeStored(ctx, workID, object.ObjectKey, object.ContentType)
				break
			}
		}
	}
	return nil
}

func (s *Service) compensate(ctx context.Context, objects []MediaObject) error {
	if len(objects) == 0 {
		return nil
	}
	return s.store.Delete(ctx, cloneObjects(objects))
}

func (s *Service) reject(ctx context.Context, job Job, code string, cause error) error {
	rejection := Rejection{JobID: job.ID, SourceID: job.SourceID, State: Rejected, ReasonCode: code, AttemptCount: job.AttemptCount}
	if err := s.repository.Reject(ctx, rejection); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func (s *Service) handleFailure(ctx context.Context, job Job, cause error) error {
	if !IsRetryable(cause) {
		job.State = Failed
		job.NextAttemptAt = time.Time{}
		return errors.Join(cause, s.repository.Retry(ctx, job, cause))
	}
	next, retryErr := ScheduleRetry(job, time.Now().UTC(), s.policy)
	if retryErr != nil && !errors.Is(retryErr, ErrRetryExhausted) {
		return errors.Join(cause, retryErr)
	}
	if delay := RetryDelay(cause); next.State == Queued && delay > 0 {
		serverRetryAt := time.Now().UTC().Add(delay)
		if next.NextAttemptAt.Before(serverRetryAt) {
			next.NextAttemptAt = serverRetryAt
		}
	}
	if err := s.repository.Retry(ctx, next, cause); err != nil {
		return errors.Join(cause, retryErr, err)
	}
	return errors.Join(cause, retryErr)
}
