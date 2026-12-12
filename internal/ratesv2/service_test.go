package ratesv2

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

type fakeStore struct {
	rates         map[string][]store.PlatformRate
	currencies    map[string][]string
	lastCollected map[string]string
}

func key(platform, currency string) string {
	return platform + "/" + currency
}

func (f *fakeStore) RecentPlatformRates(_ context.Context, platform, currencyCode string, limit int) ([]store.PlatformRate, error) {
	rows := f.rates[key(platform, currencyCode)]
	if limit < len(rows) {
		rows = rows[:limit]
	}
	return rows, nil
}

func (f *fakeStore) PlatformRatesBetween(_ context.Context, platform, currencyCode string, fromTS, toTS *int64, limit int) ([]store.PlatformRate, error) {
	rows := f.rates[key(platform, currencyCode)]
	filtered := make([]store.PlatformRate, 0, len(rows))
	for _, row := range rows {
		if fromTS != nil && row.SourceTS < *fromTS {
			continue
		}
		if toTS != nil && row.SourceTS >= *toTS {
			continue
		}
		filtered = append(filtered, row)
	}
	if limit < len(filtered) {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

func (f *fakeStore) LatestPlatformRate(_ context.Context, platform, currencyCode string) (store.PlatformRate, error) {
	rows := f.rates[key(platform, currencyCode)]
	if len(rows) == 0 {
		return store.PlatformRate{}, store.ErrNotFound
	}
	return rows[0], nil
}

func (f *fakeStore) PlatformCurrencyCodes(_ context.Context, platform string) ([]string, error) {
	return f.currencies[platform], nil
}

func (f *fakeStore) PlatformLastCollectedAt(_ context.Context, platform string) (string, error) {
	return f.lastCollected[platform], nil
}

func newTestStore() *fakeStore {
	ts := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC).Unix()
	return &fakeStore{
		rates: map[string][]store.PlatformRate{
			key("eltoque", "USD"): {
				{Platform: "eltoque", CurrencyCode: "USD", Rate: 30, SourceDate: "2026-12-12T00:10:00Z", SourceTS: ts + 10, Metadata: "{}"},
				{Platform: "eltoque", CurrencyCode: "USD", Rate: 20, SourceDate: "2026-12-12T00:05:00Z", SourceTS: ts + 5, Metadata: "{}"},
				{Platform: "eltoque", CurrencyCode: "USD", Rate: 10, SourceDate: "2026-12-12T00:00:00Z", SourceTS: ts, Metadata: "{}"},
			},
			key("qvapay", "BANK_CUP"): {
				{Platform: "qvapay", CurrencyCode: "BANK_CUP", Rate: 1115, SourceDate: "2026-12-12T00:15:31Z", SourceTS: ts + 31, Metadata: `{"name":"CUP","count":548,"window_hours":24}`},
			},
		},
		currencies: map[string][]string{
			"eltoque": {"USD"},
			"qvapay":  {"BANK_CUP"},
		},
		lastCollected: map[string]string{
			"eltoque": "2026-12-12 00:10:00",
			"qvapay":  "2026-12-12 00:15:31",
		},
	}
}

func TestGetFixedMedian(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	result, err := service.Get(context.Background(), "eltoque", "USD", true)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if result.Rate != 20 || result.RecordsUsed != 3 {
		t.Fatalf("result = %+v", result)
	}
	if result.Min != 10 || result.Max != 30 || result.LatestRate != 30 {
		t.Fatalf("result = %+v", result)
	}
	if result.Metadata != nil {
		t.Fatalf("metadata = %s", result.Metadata)
	}
}

func TestGetLatest(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	result, err := service.Get(context.Background(), "eltoque", "USD", false)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if result.Rate != 30 || result.RecordsUsed != 1 || result.LatestRate != 30 {
		t.Fatalf("result = %+v", result)
	}
}

func TestGetQvaPayMetadata(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	result, err := service.Get(context.Background(), "qvapay", "BANK_CUP", true)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if result.Rate != 1115 {
		t.Fatalf("rate = %v", result.Rate)
	}
	var metadata map[string]any
	if err := json.Unmarshal(result.Metadata, &metadata); err != nil {
		t.Fatalf("metadata: %v", err)
	}
	if metadata["name"] != "CUP" || metadata["count"].(float64) != 548 {
		t.Fatalf("metadata = %v", metadata)
	}
}

func TestGetPlatformNotFound(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque"})
	if _, err := service.Get(context.Background(), "qvapay", "BANK_CUP", true); !errors.Is(err, ErrPlatformNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetAllFilters(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})

	all, err := service.GetAll(context.Background(), []string{"eltoque", "qvapay"}, nil, true)
	if err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	if len(all) != 2 || len(all["eltoque"].Rates) != 1 || len(all["qvapay"].Rates) != 1 {
		t.Fatalf("all = %+v", all)
	}
	if all["eltoque"].LastCollectedAt != "2026-12-12T00:10:00Z" {
		t.Fatalf("last collected = %q", all["eltoque"].LastCollectedAt)
	}

	usd, err := service.GetAll(context.Background(), []string{"eltoque", "qvapay"}, []string{"USD"}, true)
	if err != nil {
		t.Fatalf("GetAll USD: %v", err)
	}
	if len(usd) != 1 || usd["eltoque"].Rates["USD"].Rate != 20 {
		t.Fatalf("usd = %+v", usd)
	}

	bank, err := service.GetAll(context.Background(), []string{"eltoque", "qvapay"}, []string{"BANK_CUP"}, true)
	if err != nil {
		t.Fatalf("GetAll BANK_CUP: %v", err)
	}
	if len(bank) != 1 || bank["qvapay"].Rates["BANK_CUP"].Rate != 1115 {
		t.Fatalf("bank = %+v", bank)
	}
}

func TestGetAllUnknownCurrency(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	if _, err := service.GetAll(context.Background(), []string{"eltoque", "qvapay"}, []string{"XXX"}, true); !errors.Is(err, ErrCurrencyNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetAllNoData(t *testing.T) {
	service := NewService(&fakeStore{
		rates:         map[string][]store.PlatformRate{},
		currencies:    map[string][]string{},
		lastCollected: map[string]string{},
	}, 25, []string{"eltoque"})
	if _, err := service.GetAll(context.Background(), []string{"eltoque"}, nil, true); !errors.Is(err, ErrNoData) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetSeries(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	series, err := service.GetSeries(context.Background(), "eltoque", "USD", SeriesOptions{Limit: 2})
	if err != nil {
		t.Fatalf("GetSeries: %v", err)
	}
	if len(series.Points) != 2 || !series.Truncated {
		t.Fatalf("series = %+v", series)
	}
	if series.Points[0].Rate != 30 || series.Points[1].Rate != 20 {
		t.Fatalf("points = %+v", series.Points)
	}
}

func TestGetSeriesDateRange(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	rows := newTestStore().rates[key("eltoque", "USD")]
	from := time.Unix(rows[2].SourceTS, 0).UTC()
	to := time.Unix(rows[0].SourceTS, 0).UTC()
	series, err := service.GetSeries(context.Background(), "eltoque", "USD", SeriesOptions{
		From:  &from,
		To:    &to,
		Limit: 10,
	})
	if err != nil {
		t.Fatalf("GetSeries: %v", err)
	}
	if len(series.Points) != 2 {
		t.Fatalf("points = %d, want 2", len(series.Points))
	}
}

func TestGetSeriesInvalidLimit(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque"})
	if _, err := service.GetSeries(context.Background(), "eltoque", "USD", SeriesOptions{Limit: 0}); !errors.Is(err, ErrInvalidLimit) {
		t.Fatalf("err = %v", err)
	}
}

func TestPlatformInfos(t *testing.T) {
	service := NewService(newTestStore(), 25, []string{"eltoque", "qvapay"})
	infos, err := service.PlatformInfos(context.Background())
	if err != nil {
		t.Fatalf("PlatformInfos: %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("infos = %+v", infos)
	}
	if !infos[0].Available || infos[0].Platform != "eltoque" || infos[0].LastCollectedAt != "2026-12-12T00:10:00Z" {
		t.Fatalf("infos[0] = %+v", infos[0])
	}
}
