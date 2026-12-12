package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestPlatformRatesUpsertAndQueries(t *testing.T) {
	database := newTestStore(t)
	ctx := context.Background()

	first := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC).Unix()
	second := first + 300
	records := []PlatformRateRecord{
		{Platform: "eltoque", CurrencyCode: "USD", Rate: 10, SourceDate: "2026-12-12T00:00:00Z", SourceTS: first, Metadata: "{}"},
		{Platform: "eltoque", CurrencyCode: "USD", Rate: 20, SourceDate: "2026-12-12T00:05:00Z", SourceTS: second, Metadata: "{}"},
		{Platform: "qvapay", CurrencyCode: "BANK_CUP", Rate: 1115, SourceDate: "2026-12-12T00:05:00Z", SourceTS: second, Metadata: `{"name":"CUP"}`},
	}
	if err := database.UpsertPlatformRates(ctx, records); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// Same natural key updates the rate instead of duplicating it.
	if err := database.UpsertPlatformRates(ctx, []PlatformRateRecord{
		{Platform: "eltoque", CurrencyCode: "USD", Rate: 15, SourceDate: "2026-12-12T00:05:00Z", SourceTS: second, Metadata: "{}"},
	}); err != nil {
		t.Fatalf("upsert update: %v", err)
	}

	latest, err := database.LatestPlatformRate(ctx, "eltoque", "USD")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if latest.Rate != 15 || latest.SourceTS != second {
		t.Fatalf("latest = %+v", latest)
	}

	recent, err := database.RecentPlatformRates(ctx, "eltoque", "USD", 10)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	if len(recent) != 2 || recent[0].Rate != 15 || recent[1].Rate != 10 {
		t.Fatalf("recent = %+v", recent)
	}

	from := first
	to := second
	ranged, err := database.PlatformRatesBetween(ctx, "eltoque", "USD", &from, &to, 10)
	if err != nil {
		t.Fatalf("between: %v", err)
	}
	if len(ranged) != 1 || ranged[0].Rate != 10 {
		t.Fatalf("ranged = %+v", ranged)
	}

	codes, err := database.PlatformCurrencyCodes(ctx, "qvapay")
	if err != nil {
		t.Fatalf("codes: %v", err)
	}
	if len(codes) != 1 || codes[0] != "BANK_CUP" {
		t.Fatalf("codes = %v", codes)
	}

	platforms, err := database.Platforms(ctx)
	if err != nil {
		t.Fatalf("platforms: %v", err)
	}
	if len(platforms) != 2 || platforms[0] != "eltoque" || platforms[1] != "qvapay" {
		t.Fatalf("platforms = %v", platforms)
	}

	lastTS, err := database.PlatformLastSourceTS(ctx, "eltoque")
	if err != nil {
		t.Fatalf("last ts: %v", err)
	}
	if lastTS != second {
		t.Fatalf("last ts = %d", lastTS)
	}

	count, err := database.CountPlatformRates(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 3 {
		t.Fatalf("count = %d, want 3", count)
	}

	latestAll, err := database.LatestPlatformRates(ctx)
	if err != nil {
		t.Fatalf("latest all: %v", err)
	}
	if len(latestAll) != 2 {
		t.Fatalf("latest all = %+v", latestAll)
	}

	filtered, err := database.RecentPlatformRatesFiltered(ctx, "qvapay", "", 10)
	if err != nil {
		t.Fatalf("filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].CurrencyCode != "BANK_CUP" {
		t.Fatalf("filtered = %+v", filtered)
	}

	filteredCurrency, err := database.RecentPlatformRatesFiltered(ctx, "", "USD", 10)
	if err != nil {
		t.Fatalf("filtered currency: %v", err)
	}
	if len(filteredCurrency) != 2 {
		t.Fatalf("filtered currency = %+v", filteredCurrency)
	}

	filteredBoth, err := database.RecentPlatformRatesFiltered(ctx, "eltoque", "USD", 10)
	if err != nil {
		t.Fatalf("filtered both: %v", err)
	}
	if len(filteredBoth) != 2 {
		t.Fatalf("filtered both = %+v", filteredBoth)
	}

	lastCollected, err := database.PlatformLastCollectedAt(ctx, "eltoque")
	if err != nil {
		t.Fatalf("last collected: %v", err)
	}
	if lastCollected == "" {
		t.Fatal("last collected is empty")
	}

	deleted, err := database.PrunePlatformRates(ctx, "eltoque", second)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
}

func TestMigrateBackfillsElToqueAndAddsPlatformColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	database, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	ctx := context.Background()
	if _, err := database.db.ExecContext(ctx, `
		CREATE TABLE rates (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			currency_code TEXT    NOT NULL,
			rate          REAL    NOT NULL,
			source_date   TEXT    NOT NULL,
			source_ts     INTEGER NOT NULL,
			collected_at  TEXT    NOT NULL DEFAULT (datetime('now')),
			source        TEXT    NOT NULL DEFAULT 'eltoque',
			UNIQUE (currency_code, source_date)
		)
	`); err != nil {
		t.Fatalf("create rates: %v", err)
	}
	if _, err := database.db.ExecContext(ctx, `
		CREATE TABLE sync_errors (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TEXT NOT NULL DEFAULT (datetime('now')),
			message    TEXT NOT NULL,
			detail     TEXT
		)
	`); err != nil {
		t.Fatalf("create sync_errors: %v", err)
	}

	sourceTS := time.Date(2026, 11, 8, 13, 0, 0, 0, time.UTC).Unix()
	if _, err := database.db.ExecContext(ctx, `
		INSERT INTO rates (currency_code, rate, source_date, source_ts)
		VALUES (?, ?, ?, ?), (?, ?, ?, ?)
	`,
		"USD", 10.5, "2026-11-08 08:00:00", sourceTS,
		"ECU", 20.5, "2026-11-08 08:00:00", sourceTS,
	); err != nil {
		t.Fatalf("seed rates: %v", err)
	}

	if err := database.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := database.Migrate(ctx); err != nil {
		t.Fatalf("migrate again: %v", err)
	}

	count, err := database.CountPlatformRates(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("platform rates = %d, want 2", count)
	}

	latest, err := database.LatestPlatformRate(ctx, "eltoque", "USD")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if latest.SourceDate != "2026-11-08T13:00:00Z" || latest.Rate != 10.5 {
		t.Fatalf("latest = %+v", latest)
	}

	if err := database.InsertSyncError(ctx, "legacy error", "detail"); err != nil {
		t.Fatalf("insert sync error: %v", err)
	}
	syncErrors, err := database.RecentSyncErrors(ctx, 10)
	if err != nil {
		t.Fatalf("recent sync errors: %v", err)
	}
	if len(syncErrors) != 1 || syncErrors[0].Platform != "eltoque" {
		t.Fatalf("sync errors = %+v", syncErrors)
	}

	if err := database.InsertSyncErrorForPlatform(ctx, "qvapay", "qvapay error", "detail"); err != nil {
		t.Fatalf("insert platform sync error: %v", err)
	}
	syncErrors, err = database.RecentSyncErrors(ctx, 10)
	if err != nil {
		t.Fatalf("recent sync errors 2: %v", err)
	}
	if len(syncErrors) != 2 || syncErrors[0].Platform != "qvapay" {
		t.Fatalf("sync errors 2 = %+v", syncErrors)
	}
}
