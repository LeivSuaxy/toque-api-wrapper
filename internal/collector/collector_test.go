package collector

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/eltoque"
	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

type fakeClient struct {
	rates eltoque.Rates
	err   error
}

func (f fakeClient) Fetch(_ context.Context) (eltoque.Rates, error) {
	return f.rates, f.err
}

type fakeStore struct {
	records           []store.RateRecord
	platformRecords   []store.PlatformRateRecord
	pruned            bool
	prunedPlatform    string
	syncError         string
	syncPlatform      string
	upsertPlatformErr error
}

func (f *fakeStore) UpsertRates(_ context.Context, records []store.RateRecord) error {
	f.records = records
	return nil
}

func (f *fakeStore) UpsertPlatformRates(_ context.Context, records []store.PlatformRateRecord) error {
	if f.upsertPlatformErr != nil {
		return f.upsertPlatformErr
	}
	f.platformRecords = records
	return nil
}

func (f *fakeStore) PruneRates(_ context.Context, _ int64) (int64, error) {
	f.pruned = true
	return 0, nil
}

func (f *fakeStore) PrunePlatformRates(_ context.Context, platform string, _ int64) (int64, error) {
	f.prunedPlatform = platform
	return 0, nil
}

func (f *fakeStore) InsertSyncErrorForPlatform(_ context.Context, platform, message, _ string) error {
	f.syncPlatform = platform
	f.syncError = message
	return nil
}

func TestRunOncePersistsSortedRecords(t *testing.T) {
	store := &fakeStore{}
	runner := New(fakeClient{
		rates: eltoque.Rates{
			SourceDate: "2026-11-08 08:45:00",
			SourceTS:   100,
			Tasas:      map[string]float64{"USD": 930, "ECU": 1020},
		},
	}, store, time.Minute, 24*time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := runner.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(store.records) != 2 {
		t.Fatalf("records = %d, want 2", len(store.records))
	}
	if store.records[0].CurrencyCode != "ECU" || store.records[1].CurrencyCode != "USD" {
		t.Fatalf("records not sorted: %+v", store.records)
	}
	if len(store.platformRecords) != 2 {
		t.Fatalf("platform records = %d, want 2", len(store.platformRecords))
	}
	if store.platformRecords[0].CurrencyCode != "ECU" || store.platformRecords[1].CurrencyCode != "USD" {
		t.Fatalf("platform records not sorted: %+v", store.platformRecords)
	}
	if store.platformRecords[0].Platform != "eltoque" {
		t.Fatalf("platform = %q, want eltoque", store.platformRecords[0].Platform)
	}
	if !store.pruned {
		t.Fatal("prune not called")
	}
	if store.prunedPlatform != "eltoque" {
		t.Fatalf("pruned platform = %q, want eltoque", store.prunedPlatform)
	}
}

func TestRunOnceRecordsSyncError(t *testing.T) {
	store := &fakeStore{}
	runner := New(fakeClient{err: errors.New("boom")}, store, time.Minute, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := runner.RunOnce(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if store.syncError != "fetch eltoque rates" {
		t.Fatalf("sync error = %q", store.syncError)
	}
	if store.syncPlatform != "eltoque" {
		t.Fatalf("sync platform = %q", store.syncPlatform)
	}
}

func TestRunOnceRecordsPlatformWriteError(t *testing.T) {
	store := &fakeStore{upsertPlatformErr: errors.New("v2 write failed")}
	runner := New(fakeClient{
		rates: eltoque.Rates{
			SourceDate: "2026-11-08 08:45:00",
			SourceTS:   100,
			Tasas:      map[string]float64{"USD": 930},
		},
	}, store, time.Minute, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := runner.RunOnce(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if store.syncError != "persist eltoque platform rates" {
		t.Fatalf("sync error = %q", store.syncError)
	}
	if store.syncPlatform != "eltoque" {
		t.Fatalf("sync platform = %q", store.syncPlatform)
	}
}
