package service_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/worker"
)

type finalizationBarrier struct {
	service.QualityStore
	sampleID  string
	snapshot  service.QualitySample
	total     int64
	failed    int64
	enabled   atomic.Bool
	seen      atomic.Int32
	readCalls atomic.Int32
	ready     chan struct{}
	release   chan struct{}
	readDone  chan struct{}
	updateMu  sync.Mutex
}

func (b *finalizationBarrier) WithinTransaction(ctx context.Context, fn func(repository.Tx) error) error {
	<-b.readDone
	b.updateMu.Lock()
	defer b.updateMu.Unlock()
	return b.QualityStore.WithinTransaction(ctx, fn)
}

func (b *finalizationBarrier) ReadOnly(ctx context.Context, fn func(repository.Tx) error) error {
	call := b.readCalls.Load() + 1
	var err error
	if call <= 2 {
		err = fn(nil)
	} else {
		err = b.QualityStore.ReadOnly(ctx, fn)
	}
	if b.readCalls.Add(1) == 2 {
		close(b.readDone)
	}
	return err
}

func (b *finalizationBarrier) ResultSummary(ctx context.Context, tx repository.Tx, sampleID string) (int64, int64, error) {
	if sampleID == b.sampleID && b.enabled.Load() {
		if b.seen.Add(1) == 2 {
			close(b.ready)
		}
		select {
		case <-b.release:
			return b.total, b.failed, nil
		case <-ctx.Done():
			return 0, 0, ctx.Err()
		}
	}
	return b.QualityStore.ResultSummary(ctx, tx, sampleID)
}

func (b *finalizationBarrier) GetSample(ctx context.Context, tx repository.Tx, id string) (service.QualitySample, error) {
	if id == b.sampleID && b.enabled.Load() {
		return b.snapshot, nil
	}
	return b.QualityStore.GetSample(ctx, tx, id)
}

func TestConcurrentQualityFinalizationCreatesOneReleaseJob(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "quality-finalization-test")
	store, lots, quality, principal, current, ids := qualityFixture(t)
	lot, sample := collectPassingSample(t, ctx, store, lots, quality, principal, "CONCURRENT")
	snapshot := readSample(t, ctx, store, sample.ID)
	total, failed := readResultSummary(t, ctx, store, sample.ID)

	barrier := &finalizationBarrier{
		QualityStore: store,
		sampleID:     sample.ID,
		snapshot:     snapshot,
		total:        total,
		failed:       failed,
		ready:        make(chan struct{}),
		release:      make(chan struct{}),
		readDone:     make(chan struct{}),
	}
	concurrentQuality, err := service.NewQuality(barrier, ids, current, 3)
	if err != nil {
		t.Fatal(err)
	}
	barrier.enabled.Store(true)

	requests := make(chan error, 2)
	go func() { requests <- concurrentQuality.Finalize(ctx, principal, sample.ID) }()
	go func() { requests <- concurrentQuality.Finalize(ctx, principal, sample.ID) }()
	select {
	case <-barrier.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("finalization requests did not observe the same sample state")
	}
	close(barrier.release)

	errorsSeen := []error{<-requests, <-requests}
	successes := 0
	for _, requestErr := range errorsSeen {
		if requestErr == nil {
			successes++
			continue
		}
		if !errors.Is(requestErr, domain.ErrConflict) {
			t.Errorf("losing finalization returned %v, want conflict", requestErr)
		}
	}
	if successes != 1 {
		t.Errorf("concurrent finalizations succeeded=%d, want exactly one", successes)
	}

	finalSample := readSample(t, ctx, store, sample.ID)
	if finalSample.Status != "passed" {
		t.Errorf("sample status=%q, want passed", finalSample.Status)
	}
	if jobs := countReleaseJobs(t, ctx, store, lot.ID); jobs != 1 {
		t.Errorf("release jobs for %s=%d, want exactly one", lot.ID, jobs)
	}

	job, err := store.Claim(ctx, "quality-test", []string{"quality.release"}, current.Now().Add(time.Minute), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.QualityReleaseHandler(store)(ctx, job); err != nil {
		t.Fatal(err)
	}
	releasedLot := readLot(t, ctx, store, lot.ID)
	if releasedLot.Status != "released" {
		t.Errorf("released lot status=%q, want released", releasedLot.Status)
	}
	if _, err := store.Claim(ctx, "quality-test-2", []string{"quality.release"}, current.Now().Add(time.Minute), time.Minute); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second release claim err=%v, want no remaining job", err)
	}

	singleLot, singleSample := collectPassingSample(t, ctx, store, lots, quality, principal, "SINGLE")
	if err := quality.Finalize(ctx, principal, singleSample.ID); err != nil {
		t.Fatal(err)
	}
	singleJob, err := store.Claim(ctx, "quality-single", []string{"quality.release"}, current.Now().Add(time.Minute), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.QualityReleaseHandler(store)(ctx, singleJob); err != nil {
		t.Fatal(err)
	}
	if got := readLot(t, ctx, store, singleLot.ID).Status; got != "released" {
		t.Errorf("single finalization left lot status=%q, want released", got)
	}
}

func qualityFixture(t *testing.T) (*sqlite.Store, *service.LotService, *service.QualityService, domain.Principal, *clock.Fixed, *idgen.Sequence) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir()+"/quality.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := clock.NewFixed(time.Now().UTC().Add(-time.Hour))
	if err := store.EnsureFacility(ctx, "facility-quality", "SX-QA-01", "Quality Works", "integrated_metallurgy", "Asia/Shanghai", now.Now()); err != nil {
		t.Fatal(err)
	}
	ids := &idgen.Sequence{}
	auth, err := service.NewAuth(store, ids, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, "quality", "QualityPass!2026", "Quality Engineer", domain.RoleQualityEngineer); err != nil {
		t.Fatal(err)
	}
	principal := domain.Principal{UserID: "usr_00000001", Username: "quality", Role: domain.RoleQualityEngineer}
	lots, err := service.NewLots(store, ids, now)
	if err != nil {
		t.Fatal(err)
	}
	quality, err := service.NewQuality(store, ids, now, 3)
	if err != nil {
		t.Fatal(err)
	}
	return store, lots, quality, principal, now, ids
}

func collectPassingSample(t *testing.T, ctx context.Context, store *sqlite.Store, lots *service.LotService, quality *service.QualityService, principal domain.Principal, code string) (domain.MaterialLot, service.QualitySample) {
	t.Helper()
	lot, err := lots.Register(ctx, principal, service.RegisterLotInput{FacilityID: "facility-quality", Code: code, MaterialType: "magnesium", QuantityMicrounits: 100, PurityPPM: 980000})
	if err != nil {
		t.Fatal(err)
	}
	sample, err := quality.Collect(ctx, principal, lot.ID, code+"-SAMPLE", "MG-980")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quality.RecordResult(ctx, principal, sample.ID, "purity", 980000, nil, nil); err != nil {
		t.Fatal(err)
	}
	return lot, sample
}

func readSample(t *testing.T, ctx context.Context, store *sqlite.Store, id string) service.QualitySample {
	t.Helper()
	var sample service.QualitySample
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		sample, err = store.GetSample(ctx, tx, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return sample
}

func readResultSummary(t *testing.T, ctx context.Context, store *sqlite.Store, id string) (int64, int64) {
	t.Helper()
	var total, failed int64
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		total, failed, err = store.ResultSummary(ctx, tx, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return total, failed
}

func readLot(t *testing.T, ctx context.Context, store *sqlite.Store, id string) domain.MaterialLot {
	t.Helper()
	var lot domain.MaterialLot
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		lot, err = store.GetLot(ctx, tx, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return lot
}

func countReleaseJobs(t *testing.T, ctx context.Context, store *sqlite.Store, lotID string) int64 {
	t.Helper()
	var count int64
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_jobs WHERE kind='quality.release' AND aggregate_id=?`, lotID).Scan(&count)
	}); err != nil {
		t.Fatal(err)
	}
	return count
}
