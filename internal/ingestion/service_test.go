package ingestion

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLicenseRejectionIsTerminalWithoutDownloadOrObjectKeys(t *testing.T) {
	repository := &recordingRepository{}
	downloader := &recordingDownloader{t: t}
	service := newTestService(t, downloader, &recordingInspector{}, &recordingDeduplicator{}, &recordingStore{}, repository, nil)
	job := claimedJob()
	job.Source.LicenseName = "all rights reserved"

	err := service.Process(context.Background(), job)

	if !errors.Is(err, ErrLicenseRejected) {
		t.Fatalf("Process() error = %v, want ErrLicenseRejected", err)
	}
	if downloader.called {
		t.Fatal("downloader called for rejected license")
	}
	if repository.rejection == nil {
		t.Fatal("repository did not receive terminal rejection")
	}
	if repository.rejection.ReasonCode != RejectionLicense {
		t.Errorf("ReasonCode = %q, want %q", repository.rejection.ReasonCode, RejectionLicense)
	}
	// Rejection deliberately has no field capable of persisting a media object key.
	if repository.rejection.SourceID != job.Source.ID || repository.rejection.JobID != job.ID {
		t.Errorf("rejection identity = %+v, want job/source identity", *repository.rejection)
	}
	for index := 0; index < reflect.TypeFor[Rejection]().NumField(); index++ {
		field := strings.ToLower(reflect.TypeFor[Rejection]().Field(index).Name)
		if strings.Contains(field, "object") || strings.Contains(field, "path") {
			t.Errorf("Rejection contains binary persistence field %q", field)
		}
	}
}

func TestRetryableFailureQueuesTwiceThenFails(t *testing.T) {
	for attempt, wantState := range map[int]JobState{1: Queued, 2: Queued, 3: Failed} {
		t.Run(string(wantState)+"-attempt", func(t *testing.T) {
			repository := &recordingRepository{}
			downloader := &recordingDownloader{t: t, err: &HTTPError{StatusCode: 503}}
			service := newTestService(t, downloader, &recordingInspector{}, &recordingDeduplicator{}, &recordingStore{}, repository, nil)
			job := claimedJob()
			job.AttemptCount = attempt

			err := service.Process(context.Background(), job)

			if err == nil {
				t.Fatal("Process() error = nil, want downloader error")
			}
			if repository.retry == nil {
				t.Fatal("repository did not receive retry/failure state")
			}
			if repository.retry.State != wantState {
				t.Errorf("retry state = %q, want %q", repository.retry.State, wantState)
			}
			if repository.rejection != nil {
				t.Fatal("transient failure was recorded as content rejection")
			}
		})
	}
}

func TestProcessDefersTemporaryCleanupBeforeDownloaderCall(t *testing.T) {
	base := t.TempDir()
	repository := &recordingRepository{}
	downloader := &recordingDownloader{t: t}
	inspector := &recordingInspector{media: InspectedMedia{SHA256: "sha", PerceptualHash: "phash", Width: 1200, Height: 800, ByteSize: 12}}
	service := newTestServiceWithTempDir(t, base, downloader, inspector, &recordingDeduplicator{}, &recordingStore{}, repository, nil)

	if err := service.Process(context.Background(), claimedJob()); err != nil {
		t.Fatalf("Process() error = %v", err)
	}

	if downloader.destinationDir == "" {
		t.Fatal("downloader did not receive a temporary directory")
	}
	if _, err := os.Stat(downloader.destinationDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary directory after Process() stat error = %v, want not exist", err)
	}
	if repository.completed == nil {
		t.Fatal("repository did not receive completed result")
	}
}

func TestProcessCleansTemporaryDirectoryAfterDownloaderFailure(t *testing.T) {
	repository := &recordingRepository{}
	downloader := &recordingDownloader{t: t, err: &HTTPError{StatusCode: 503}}
	service := newTestService(t, downloader, &recordingInspector{}, &recordingDeduplicator{}, &recordingStore{}, repository, nil)

	_ = service.Process(context.Background(), claimedJob())

	if _, err := os.Stat(downloader.destinationDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary directory after failed Process() stat error = %v, want not exist", err)
	}
}

func TestProcessRejectsDuplicateBeforeStore(t *testing.T) {
	repository := &recordingRepository{}
	store := &recordingStore{}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{media: InspectedMedia{SHA256: "duplicate"}}, &recordingDeduplicator{err: ErrExactDuplicate}, store, repository, nil)

	err := service.Process(context.Background(), claimedJob())

	if !errors.Is(err, ErrExactDuplicate) {
		t.Fatalf("Process() error = %v, want ErrExactDuplicate", err)
	}
	if store.called {
		t.Fatal("store called for an exact duplicate")
	}
	if repository.rejection == nil || repository.rejection.ReasonCode != RejectionExactDuplicate {
		t.Fatalf("rejection = %+v, want exact duplicate rejection", repository.rejection)
	}
}

func TestProcessRejectsCurationFailureBeforeStore(t *testing.T) {
	repository := &recordingRepository{}
	store := &recordingStore{}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{media: InspectedMedia{SHA256: "unique", ContentType: "image/jpeg"}}, &recordingDeduplicator{}, store, repository, nil)
	gate := &recordingGate{decision: CurationDecision{Accepted: false, Reason: "普通摆拍肖像，缺少环境和叙事"}}
	service.gate = gate

	err := service.Process(context.Background(), claimedJob())

	if !errors.Is(err, ErrCurationRejected) {
		t.Fatalf("Process() error = %v, want curation rejection", err)
	}
	if !gate.called {
		t.Fatal("exhibition gate was not called")
	}
	if gate.contentType != "image/webp" {
		t.Fatalf("curation content type = %q, want image/webp preview", gate.contentType)
	}
	if store.called || repository.completed != nil {
		t.Fatal("rejected image reached object storage or work completion")
	}
	if repository.rejection == nil || repository.rejection.ReasonCode != RejectionCurationRejected {
		t.Fatalf("rejection = %+v, want curation rejection", repository.rejection)
	}
}

func TestProcessRetriesTemporaryCurationFailureBeforeStore(t *testing.T) {
	repository := &recordingRepository{}
	store := &recordingStore{}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{media: InspectedMedia{SHA256: "unique", ContentType: "image/jpeg"}}, &recordingDeduplicator{}, store, repository, nil)
	service.gate = &recordingGate{err: &HTTPError{StatusCode: 503}}

	err := service.Process(context.Background(), claimedJob())

	if err == nil || repository.retry == nil || repository.retry.State != Queued {
		t.Fatalf("Process = %v, retry = %+v; want queued retry", err, repository.retry)
	}
	if store.called || repository.rejection != nil {
		t.Fatal("temporary curation failure reached storage or terminal rejection")
	}
}

func TestProcessPersistsCombinedAdmissionScoreWithoutSecondAnalysis(t *testing.T) {
	repository := &recordingRepository{}
	store := &recordingStore{result: StoreResult{Media: ProcessedMedia{Objects: []MediaObject{
		{Kind: "original", ObjectKey: "original/work/image.jpg", ContentType: "image/jpeg"},
		{Kind: "thumbnail", ObjectKey: "thumbnail/work/image.webp", ContentType: "image/webp"},
		{Kind: "display", ObjectKey: "display/work/image.webp", ContentType: "image/webp"},
	}}}}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{media: InspectedMedia{SHA256: "unique", ContentType: "image/jpeg"}}, &recordingDeduplicator{}, store, repository, nil)
	gate := &recordingCombinedGate{decision: CurationDecision{Accepted: true, ReviewToken: "admission-score"}}
	state := &recordingAdmissionScoreState{}
	service.gate = gate
	service.admissionScoreState = state

	if err := service.Process(context.Background(), claimedJob()); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if repository.completed == nil || !repository.completed.AdmissionScoringPending {
		t.Fatalf("completion = %+v, want pending admission scoring", repository.completed)
	}
	if gate.persistedWorkID == "" || gate.discarded {
		t.Fatalf("gate state = %+v, want persisted one-pass result", gate)
	}
	if state.succeededWorkID != gate.persistedWorkID || state.retriedWorkID != "" {
		t.Fatalf("admission score state = %+v, want completed admission score", state)
	}
}

func TestProcessQueuesRegularScoringIfCombinedAdmissionPersistenceFails(t *testing.T) {
	repository := &recordingRepository{}
	store := &recordingStore{result: StoreResult{Media: ProcessedMedia{Objects: []MediaObject{
		{Kind: "original", ObjectKey: "original/work/image.jpg", ContentType: "image/jpeg"},
		{Kind: "thumbnail", ObjectKey: "thumbnail/work/image.webp", ContentType: "image/webp"},
		{Kind: "display", ObjectKey: "display/work/image.webp", ContentType: "image/webp"},
	}}}}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{media: InspectedMedia{SHA256: "unique", ContentType: "image/jpeg"}}, &recordingDeduplicator{}, store, repository, nil)
	gate := &recordingCombinedGate{decision: CurationDecision{Accepted: true, ReviewToken: "admission-score"}, persistErr: errors.New("analysis unavailable")}
	state := &recordingAdmissionScoreState{}
	service.gate = gate
	service.admissionScoreState = state

	if err := service.Process(context.Background(), claimedJob()); err != nil {
		t.Fatalf("Process() error = %v, want durable ingestion", err)
	}
	if state.retriedWorkID == "" || state.succeededWorkID != "" {
		t.Fatalf("admission score state = %+v, want regular-score fallback", state)
	}
}

func TestProcessRejectsInvalidJobTransition(t *testing.T) {
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{}, &recordingDeduplicator{}, &recordingStore{}, &recordingRepository{}, nil)
	job := claimedJob()
	job.State = Completed

	err := service.Process(context.Background(), job)

	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("Process() error = %v, want ErrInvalidTransition", err)
	}
}

func TestProcessRejectsAttemptZeroBeforeExternalCalls(t *testing.T) {
	repository := &recordingRepository{}
	downloader := &recordingDownloader{t: t}
	service := newTestService(t, downloader, &recordingInspector{}, &recordingDeduplicator{}, &recordingStore{}, repository, nil)
	job := claimedJob()
	job.AttemptCount = 0

	err := service.Process(context.Background(), job)

	if !errors.Is(err, ErrInvalidAttempt) {
		t.Fatalf("Process() error = %v, want ErrInvalidAttempt", err)
	}
	if downloader.called || repository.completed != nil || repository.rejection != nil || repository.retry != nil {
		t.Fatal("invalid claimed attempt crossed an external boundary")
	}
}

func TestProcessSurfacesCleanupErrorOnSuccess(t *testing.T) {
	cleanupErr := errors.New("cleanup denied")
	workspace := &recordingWorkspace{removeErr: cleanupErr}
	t.Cleanup(workspace.forceCleanup)
	repository := &recordingRepository{}
	store := &recordingStore{result: StoreResult{Media: ProcessedMedia{Objects: []MediaObject{{ObjectKey: "original/key"}}}}}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{}, &recordingDeduplicator{}, store, repository, workspace)

	err := service.Process(context.Background(), claimedJob())

	if !errors.Is(err, cleanupErr) {
		t.Fatalf("Process() error = %v, want cleanup error", err)
	}
	if repository.completed == nil {
		t.Fatal("successful processing was not completed before cleanup result")
	}
}

func TestProcessDoesNotPersistRejectionWhenCleanupFails(t *testing.T) {
	cleanupErr := errors.New("cleanup denied")
	workspace := &recordingWorkspace{removeErr: cleanupErr}
	t.Cleanup(workspace.forceCleanup)
	repository := &recordingRepository{}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{err: ErrInvalidMedia}, &recordingDeduplicator{}, &recordingStore{}, repository, workspace)

	err := service.Process(context.Background(), claimedJob())

	if !errors.Is(err, ErrInvalidMedia) || !errors.Is(err, cleanupErr) {
		t.Fatalf("Process() error = %v, want joined media and cleanup errors", err)
	}
	if repository.rejection != nil {
		t.Fatal("terminal rejection persisted while downloaded binary cleanup failed")
	}
}

func TestProcessStoreFailureDeletesOnlyObjectsCreatedByThisAttempt(t *testing.T) {
	created := []MediaObject{{ObjectKey: "original/work/sha.jpg"}}
	storeErr := &HTTPError{StatusCode: 503, Err: errors.New("second upload failed")}
	store := &recordingStore{result: StoreResult{CreatedObjects: created}, err: storeErr}
	repository := &recordingRepository{}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{}, &recordingDeduplicator{}, store, repository, nil)

	err := service.Process(context.Background(), claimedJob())

	if !errors.Is(err, storeErr) {
		t.Fatalf("Process() error = %v, want store error", err)
	}
	if repository.retry == nil || repository.retry.State != Queued {
		t.Fatalf("retry state = %+v, want queued retry", repository.retry)
	}
	if len(store.deleted) != 1 || store.deleted[0].ObjectKey != "original/work/sha.jpg" {
		t.Fatalf("deleted objects = %+v, want the partially uploaded object", store.deleted)
	}
}

func TestProcessCompletionIsPersistableImmutableSnapshot(t *testing.T) {
	objects := []MediaObject{{ObjectKey: "original/work/sha.jpg"}}
	store := &recordingStore{result: StoreResult{Media: ProcessedMedia{Objects: objects}, CreatedObjects: objects}}
	repository := &recordingRepository{}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{}, &recordingDeduplicator{}, store, repository, nil)

	if err := service.Process(context.Background(), claimedJob()); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	objects[0].ObjectKey = "mutated-after-completion"
	if got := repository.completed.Media.Objects[0].ObjectKey; got != "original/work/sha.jpg" {
		t.Fatalf("completed object key = %q, want immutable snapshot", got)
	}
	for index := 0; index < reflect.TypeFor[ProcessedMedia]().NumField(); index++ {
		field := strings.ToLower(reflect.TypeFor[ProcessedMedia]().Field(index).Name)
		if strings.Contains(field, "temp") || strings.Contains(field, "path") {
			t.Errorf("ProcessedMedia contains transient field %q", field)
		}
	}
}

func TestProcessStartsAnalysisAfterSuccessfulIngestionAndKeepsWorkOnFailure(t *testing.T) {
	analyzer := &recordingAnalyzer{err: errors.New("qwen unavailable")}
	store := &recordingStore{result: StoreResult{Media: ProcessedMedia{Objects: []MediaObject{
		{Kind: "original", ObjectKey: "originals/work/image.jpg", ContentType: "image/jpeg"},
		{Kind: "thumbnail", ObjectKey: "thumb.webp"}, {Kind: "display", ObjectKey: "display.webp"},
	}}}}
	service := newTestService(t, &recordingDownloader{t: t}, &recordingInspector{}, &recordingDeduplicator{}, store, &recordingRepository{}, nil)
	service.analyzer = analyzer

	if err := service.Process(context.Background(), claimedJob()); err != nil {
		t.Fatalf("Process() error = %v, want completed ingestion", err)
	}
	if analyzer.workID == "" || analyzer.objectKey != "originals/work/image.jpg" {
		t.Fatalf("analysis call = %+v", analyzer)
	}
}

type recordingAnalyzer struct {
	workID, objectKey, contentType string
	err                            error
}

func (a *recordingAnalyzer) AnalyzeStored(_ context.Context, workID, objectKey, contentType string) error {
	a.workID, a.objectKey, a.contentType = workID, objectKey, contentType
	return a.err
}

func claimedJob() Job {
	return Job{ID: "job-1", SourceID: "source-1", Source: validSource(), State: Claimed, AttemptCount: 1}
}

type recordingRepository struct {
	rejection *Rejection
	retry     *Job
	completed *JobResult
}

func (r *recordingRepository) Claim(context.Context, string, time.Duration) (Job, error) {
	return Job{}, ErrNoJob
}

func (r *recordingRepository) Complete(_ context.Context, result JobResult) error {
	r.completed = &result
	return nil
}

func (r *recordingRepository) Reject(_ context.Context, rejection Rejection) error {
	r.rejection = &rejection
	return nil
}

func (r *recordingRepository) Retry(_ context.Context, job Job, _ error) error {
	r.retry = &job
	return nil
}

type recordingDownloader struct {
	t              *testing.T
	err            error
	called         bool
	destinationDir string
}

func (d *recordingDownloader) Download(_ context.Context, _ SourceRecord, destinationDir string) (string, error) {
	d.called = true
	d.destinationDir = destinationDir
	if _, err := os.Stat(destinationDir); err != nil {
		d.t.Fatalf("temporary directory did not exist before downloader call: %v", err)
	}
	if d.err != nil {
		return "", d.err
	}
	path := filepath.Join(destinationDir, "original.jpg")
	file, err := os.Create(path)
	if err != nil {
		d.t.Fatalf("create fake image: %v", err)
	}
	imageData := image.NewRGBA(image.Rect(0, 0, 2, 2))
	imageData.Set(0, 0, color.RGBA{R: 20, G: 40, B: 60, A: 255})
	if err := png.Encode(file, imageData); err != nil {
		_ = file.Close()
		d.t.Fatalf("encode fake image: %v", err)
	}
	if err := file.Close(); err != nil {
		d.t.Fatalf("close fake image: %v", err)
	}
	return path, nil
}

type recordingInspector struct {
	media InspectedMedia
	err   error
}

func (i *recordingInspector) Inspect(_ context.Context, path string) (InspectedMedia, error) {
	media := i.media
	media.TempPath = path
	return media, i.err
}

type recordingDeduplicator struct{ err error }

func (d *recordingDeduplicator) Check(context.Context, InspectedMedia) error { return d.err }

type recordingGate struct {
	decision    CurationDecision
	err         error
	called      bool
	contentType string
}

type recordingCombinedGate struct {
	decision        CurationDecision
	err, persistErr error
	persistedWorkID string
	discarded       bool
}

func (g *recordingCombinedGate) Review(_ context.Context, path, contentType string) (CurationDecision, error) {
	if path == "" || contentType == "" {
		return CurationDecision{}, errors.New("missing inspected image")
	}
	return g.decision, g.err
}

func (g *recordingCombinedGate) Persist(_ context.Context, workID string, _ CurationDecision) error {
	g.persistedWorkID = workID
	return g.persistErr
}

func (g *recordingCombinedGate) Discard(CurationDecision) { g.discarded = true }

type recordingAdmissionScoreState struct{ succeededWorkID, retriedWorkID string }

func (s *recordingAdmissionScoreState) SucceedAdmissionScore(_ context.Context, workID string) error {
	s.succeededWorkID = workID
	return nil
}

func (s *recordingAdmissionScoreState) RetryAdmissionScore(_ context.Context, workID string) error {
	s.retriedWorkID = workID
	return nil
}

func (g *recordingGate) Review(_ context.Context, path, contentType string) (CurationDecision, error) {
	g.called = true
	g.contentType = contentType
	if path == "" || contentType == "" {
		return CurationDecision{}, errors.New("missing inspected image")
	}
	return g.decision, g.err
}

type recordingStore struct {
	called  bool
	err     error
	result  StoreResult
	deleted []MediaObject
}

func (s *recordingStore) Store(_ context.Context, _ string, _ InspectedMedia) (StoreResult, error) {
	s.called = true
	return s.result, s.err
}

func (s *recordingStore) Delete(_ context.Context, objects []MediaObject) error {
	s.deleted = cloneObjects(objects)
	return nil
}

type recordingWorkspace struct {
	path      string
	removeErr error
}

func (w *recordingWorkspace) CreateTemp(root, pattern string) (string, error) {
	path, err := os.MkdirTemp(root, pattern)
	w.path = path
	return path, err
}

func (w *recordingWorkspace) RemoveAll(path string) error {
	if w.removeErr != nil {
		return w.removeErr
	}
	return os.RemoveAll(path)
}

func (w *recordingWorkspace) forceCleanup() {
	if w.path != "" {
		_ = os.RemoveAll(w.path)
	}
}

func newTestService(t *testing.T, downloader Downloader, inspector Inspector, deduplicator Deduplicator, store Store, repository JobRepository, workspace WorkspaceManager) *Service {
	t.Helper()
	return newTestServiceWithTempDir(t, t.TempDir(), downloader, inspector, deduplicator, store, repository, workspace)
}

func newTestServiceWithTempDir(t *testing.T, tempDir string, downloader Downloader, inspector Inspector, deduplicator Deduplicator, store Store, repository JobRepository, workspace WorkspaceManager) *Service {
	t.Helper()
	service, err := NewService(ServiceConfig{TempDir: tempDir, RetryPolicy: mustRetryPolicy(t, 3), Workspace: workspace}, downloader, inspector, deduplicator, store, repository)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}
