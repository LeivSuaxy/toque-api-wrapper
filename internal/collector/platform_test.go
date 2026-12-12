package collector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/qvapay"
	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

type fakeSource struct {
	name    string
	records []store.PlatformRateRecord
	err     error
}

func (f fakeSource) Name() string { return f.name }

func (f fakeSource) Fetch(_ context.Context) ([]store.PlatformRateRecord, error) {
	return f.records, f.err
}

type fakeAveragesClient struct {
	averages map[string]qvapay.Average
	err      error
}

func (f fakeAveragesClient) FetchAverages(_ context.Context) (map[string]qvapay.Average, error) {
	return f.averages, f.err
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestPlatformCollectorPersistsSortedRecords(t *testing.T) {
	source := fakeSource{
		name: "qvapay",
		records: []store.PlatformRateRecord{
			{CurrencyCode: "ZELLE", Rate: 1, SourceDate: "2026-12-12T00:15:31Z", SourceTS: 100},
			{CurrencyCode: "BANK_CUP", Rate: 1115, SourceDate: "2026-12-12T00:15:31Z", SourceTS: 100},
		},
	}
	store := &fakeStore{}
	runner := NewPlatform(source, store, time.Minute, time.Hour, testLogger())

	if err := runner.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(store.platformRecords) != 2 {
		t.Fatalf("records = %d, want 2", len(store.platformRecords))
	}
	if store.platformRecords[0].CurrencyCode != "BANK_CUP" || store.platformRecords[1].CurrencyCode != "ZELLE" {
		t.Fatalf("records not sorted: %+v", store.platformRecords)
	}
	if store.platformRecords[0].Platform != "qvapay" {
		t.Fatalf("platform = %q, want qvapay", store.platformRecords[0].Platform)
	}
	if store.prunedPlatform != "qvapay" {
		t.Fatalf("pruned platform = %q, want qvapay", store.prunedPlatform)
	}
}

func TestPlatformCollectorRecordsSyncError(t *testing.T) {
	source := fakeSource{name: "qvapay", err: errors.New("boom")}
	store := &fakeStore{}
	runner := NewPlatform(source, store, time.Minute, time.Hour, testLogger())

	if err := runner.RunOnce(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if store.syncPlatform != "qvapay" {
		t.Fatalf("sync platform = %q", store.syncPlatform)
	}
	if store.syncError != "fetch qvapay rates" {
		t.Fatalf("sync error = %q", store.syncError)
	}
}

func TestQvaPaySourceBuildsRecords(t *testing.T) {
	updatedAt := time.Date(2026, 12, 12, 0, 15, 31, 0, time.UTC)
	source := NewQvaPaySource(fakeAveragesClient{
		averages: map[string]qvapay.Average{
			"BANK_CUP": {
				Name:         "CUP",
				Average:      1116.1261,
				Median:       1115,
				Count:        548,
				WindowHours:  24,
				UpdatedAt:    updatedAt,
				UpdatedAtRaw: "2026-12-12T00:15:31.367Z",
			},
			"ZELLE": {
				Name:      "Zelle",
				Count:     0,
				UpdatedAt: updatedAt,
			},
		},
	})

	records, err := source.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}

	record := records[0]
	if record.Platform != "qvapay" || record.CurrencyCode != "BANK_CUP" {
		t.Fatalf("record = %+v", record)
	}
	if record.Rate != 1115 {
		t.Fatalf("rate = %v, want 1115", record.Rate)
	}
	if record.SourceDate != "2026-12-12T00:15:31Z" || record.SourceTS != updatedAt.Unix() {
		t.Fatalf("source = %q / %d", record.SourceDate, record.SourceTS)
	}

	var metadata qvapay.Metadata
	if err := json.Unmarshal([]byte(record.Metadata), &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if metadata.Name != "CUP" || metadata.Count != 548 || metadata.WindowHours != 24 {
		t.Fatalf("metadata = %+v", metadata)
	}
}

func TestQvaPaySourceNoData(t *testing.T) {
	source := NewQvaPaySource(fakeAveragesClient{
		averages: map[string]qvapay.Average{
			"ZELLE": {Name: "Zelle", Count: 0, UpdatedAt: time.Now()},
		},
	})
	if _, err := source.Fetch(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}
