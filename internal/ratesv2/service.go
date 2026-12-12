package ratesv2

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

var (
	ErrNoData           = errors.New("ratesv2: no data")
	ErrCurrencyNotFound = errors.New("ratesv2: currency not found")
	ErrPlatformNotFound = errors.New("ratesv2: platform not found")
	ErrInvalidLimit     = errors.New("ratesv2: invalid limit")
)

type Store interface {
	RecentPlatformRates(ctx context.Context, platform, currencyCode string, limit int) ([]store.PlatformRate, error)
	PlatformRatesBetween(ctx context.Context, platform, currencyCode string, fromTS, toTS *int64, limit int) ([]store.PlatformRate, error)
	LatestPlatformRate(ctx context.Context, platform, currencyCode string) (store.PlatformRate, error)
	PlatformCurrencyCodes(ctx context.Context, platform string) ([]string, error)
	PlatformLastCollectedAt(ctx context.Context, platform string) (string, error)
}

type Service struct {
	store      Store
	sampleSize int
	platforms  []string
}

type Result struct {
	CurrencyCode string          `json:"currency_code"`
	Rate         float64         `json:"rate"`
	RecordsUsed  int             `json:"records_used"`
	SourceDate   string          `json:"source_date"`
	SourceTS     int64           `json:"source_ts"`
	Min          float64         `json:"min"`
	Max          float64         `json:"max"`
	LatestRate   float64         `json:"latest_rate"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
}

type Point struct {
	Rate       float64 `json:"rate"`
	SourceDate string  `json:"source_date"`
	SourceTS   int64   `json:"source_ts"`
}

type Series struct {
	CurrencyCode string  `json:"currency_code"`
	Truncated    bool    `json:"truncated"`
	Points       []Point `json:"points"`
}

type PlatformResult struct {
	Platform        string            `json:"platform"`
	LastCollectedAt string            `json:"last_collected_at,omitempty"`
	Rates           map[string]Result `json:"rates"`
}

type PlatformSeries struct {
	Platform        string            `json:"platform"`
	LastCollectedAt string            `json:"last_collected_at,omitempty"`
	Rates           map[string]Series `json:"rates"`
}

type PlatformInfo struct {
	Platform        string   `json:"platform"`
	Enabled         bool     `json:"enabled"`
	Available       bool     `json:"available"`
	LastCollectedAt string   `json:"last_collected_at,omitempty"`
	Currencies      []string `json:"currencies"`
}

type SeriesOptions struct {
	From  *time.Time
	To    *time.Time
	Limit int
}

func NewService(store Store, sampleSize int, platforms []string) *Service {
	return &Service{
		store:      store,
		sampleSize: sampleSize,
		platforms:  append([]string(nil), platforms...),
	}
}

func (s *Service) SampleSize() int {
	return s.sampleSize
}

func (s *Service) Platforms() []string {
	return append([]string(nil), s.platforms...)
}

func (s *Service) HasPlatform(platform string) bool {
	for _, enabled := range s.platforms {
		if enabled == platform {
			return true
		}
	}
	return false
}

func (s *Service) Get(ctx context.Context, platform, currencyCode string, fixed bool) (Result, error) {
	if !s.HasPlatform(platform) {
		return Result{}, ErrPlatformNotFound
	}
	if !fixed {
		return s.latest(ctx, platform, currencyCode)
	}

	recent, err := s.store.RecentPlatformRates(ctx, platform, currencyCode, s.sampleSize)
	if err != nil {
		return Result{}, err
	}
	if len(recent) == 0 {
		return Result{}, ErrCurrencyNotFound
	}

	values := make([]float64, len(recent))
	minValue := recent[0].Rate
	maxValue := recent[0].Rate
	for i, rate := range recent {
		values[i] = rate.Rate
		if rate.Rate < minValue {
			minValue = rate.Rate
		}
		if rate.Rate > maxValue {
			maxValue = rate.Rate
		}
	}
	latest := recent[0]

	return Result{
		CurrencyCode: currencyCode,
		Rate:         round4(median(values)),
		RecordsUsed:  len(recent),
		SourceDate:   latest.SourceDate,
		SourceTS:     latest.SourceTS,
		Min:          round4(minValue),
		Max:          round4(maxValue),
		LatestRate:   round4(latest.Rate),
		Metadata:     metadata(latest.Metadata),
	}, nil
}

func (s *Service) latest(ctx context.Context, platform, currencyCode string) (Result, error) {
	rate, err := s.store.LatestPlatformRate(ctx, platform, currencyCode)
	if errors.Is(err, store.ErrNotFound) {
		return Result{}, ErrCurrencyNotFound
	}
	if err != nil {
		return Result{}, err
	}

	return Result{
		CurrencyCode: currencyCode,
		Rate:         round4(rate.Rate),
		RecordsUsed:  1,
		SourceDate:   rate.SourceDate,
		SourceTS:     rate.SourceTS,
		Min:          round4(rate.Rate),
		Max:          round4(rate.Rate),
		LatestRate:   round4(rate.Rate),
		Metadata:     metadata(rate.Metadata),
	}, nil
}

func (s *Service) GetAll(ctx context.Context, platforms, currencies []string, fixed bool) (map[string]PlatformResult, error) {
	results := make(map[string]PlatformResult, len(platforms))
	for _, platform := range platforms {
		if !s.HasPlatform(platform) {
			return nil, ErrPlatformNotFound
		}

		codes := uniqueStrings(currencies)
		if len(codes) == 0 {
			var err error
			codes, err = s.store.PlatformCurrencyCodes(ctx, platform)
			if err != nil {
				return nil, err
			}
		}

		platformResult := PlatformResult{
			Platform: platform,
			Rates:    make(map[string]Result, len(codes)),
		}
		for _, code := range codes {
			result, err := s.Get(ctx, platform, code, fixed)
			if errors.Is(err, ErrCurrencyNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			platformResult.Rates[code] = result
		}
		if len(platformResult.Rates) == 0 {
			continue
		}

		lastCollectedAt, err := s.store.PlatformLastCollectedAt(ctx, platform)
		if err != nil {
			return nil, err
		}
		platformResult.LastCollectedAt = formatCollectedAt(lastCollectedAt)
		results[platform] = platformResult
	}

	if len(results) == 0 {
		if len(currencies) > 0 {
			return nil, ErrCurrencyNotFound
		}
		return nil, ErrNoData
	}
	return results, nil
}

func (s *Service) GetSeries(ctx context.Context, platform, currencyCode string, opts SeriesOptions) (Series, error) {
	if !s.HasPlatform(platform) {
		return Series{}, ErrPlatformNotFound
	}
	if opts.Limit <= 0 {
		return Series{}, ErrInvalidLimit
	}

	var fromTS, toTS *int64
	if opts.From != nil {
		value := opts.From.Unix()
		fromTS = &value
	}
	if opts.To != nil {
		value := opts.To.Unix()
		toTS = &value
	}

	rows, err := s.store.PlatformRatesBetween(ctx, platform, currencyCode, fromTS, toTS, opts.Limit+1)
	if err != nil {
		return Series{}, err
	}
	if len(rows) == 0 {
		return Series{}, ErrCurrencyNotFound
	}

	truncated := len(rows) > opts.Limit
	if truncated {
		rows = rows[:opts.Limit]
	}

	points := make([]Point, len(rows))
	for i, row := range rows {
		points[i] = Point{
			Rate:       round4(row.Rate),
			SourceDate: row.SourceDate,
			SourceTS:   row.SourceTS,
		}
	}

	return Series{
		CurrencyCode: currencyCode,
		Points:       points,
		Truncated:    truncated,
	}, nil
}

func (s *Service) GetAllSeries(ctx context.Context, platforms, currencies []string, opts SeriesOptions) (map[string]PlatformSeries, error) {
	results := make(map[string]PlatformSeries, len(platforms))
	for _, platform := range platforms {
		if !s.HasPlatform(platform) {
			return nil, ErrPlatformNotFound
		}

		codes := uniqueStrings(currencies)
		if len(codes) == 0 {
			var err error
			codes, err = s.store.PlatformCurrencyCodes(ctx, platform)
			if err != nil {
				return nil, err
			}
		}

		platformSeries := PlatformSeries{
			Platform: platform,
			Rates:    make(map[string]Series, len(codes)),
		}
		for _, code := range codes {
			series, err := s.GetSeries(ctx, platform, code, opts)
			if errors.Is(err, ErrCurrencyNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			platformSeries.Rates[code] = series
		}
		if len(platformSeries.Rates) == 0 {
			continue
		}

		lastCollectedAt, err := s.store.PlatformLastCollectedAt(ctx, platform)
		if err != nil {
			return nil, err
		}
		platformSeries.LastCollectedAt = formatCollectedAt(lastCollectedAt)
		results[platform] = platformSeries
	}

	if len(results) == 0 {
		if len(currencies) > 0 {
			return nil, ErrCurrencyNotFound
		}
		return nil, ErrNoData
	}
	return results, nil
}

func (s *Service) PlatformInfos(ctx context.Context) ([]PlatformInfo, error) {
	infos := make([]PlatformInfo, 0, len(s.platforms))
	for _, platform := range s.platforms {
		currencies, err := s.store.PlatformCurrencyCodes(ctx, platform)
		if err != nil {
			return nil, err
		}
		if currencies == nil {
			currencies = []string{}
		}

		lastCollectedAt, err := s.store.PlatformLastCollectedAt(ctx, platform)
		if err != nil {
			return nil, err
		}

		infos = append(infos, PlatformInfo{
			Platform:        platform,
			Enabled:         true,
			Available:       len(currencies) > 0,
			LastCollectedAt: formatCollectedAt(lastCollectedAt),
			Currencies:      currencies,
		})
	}
	return infos, nil
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)

	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

func metadata(raw string) json.RawMessage {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || !json.Valid([]byte(raw)) {
		return nil
	}
	return json.RawMessage(raw)
}

func formatCollectedAt(value string) string {
	if value == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return value
}
