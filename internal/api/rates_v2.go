package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/httpx"
	"github.com/LeivSuaxy/toque-api-provider/internal/ratesv2"
	"github.com/LeivSuaxy/toque-api-provider/internal/timeutil"
)

type ratesV2Response struct {
	Mode        string                            `json:"mode"`
	Fixed       bool                              `json:"fixed"`
	SampleSize  int                               `json:"sample_size"`
	GeneratedAt string                            `json:"generated_at"`
	Filter      []string                          `json:"filter"`
	Data        map[string]ratesv2.PlatformResult `json:"data"`
}

type seriesV2Response struct {
	Mode        string                            `json:"mode"`
	DateFrom    string                            `json:"date_from,omitempty"`
	DateTo      string                            `json:"date_to,omitempty"`
	Limit       int                               `json:"limit"`
	GeneratedAt string                            `json:"generated_at"`
	Filter      []string                          `json:"filter"`
	Data        map[string]ratesv2.PlatformSeries `json:"data"`
}

type platformsV2Response struct {
	GeneratedAt string                 `json:"generated_at"`
	Data        []ratesv2.PlatformInfo `json:"data"`
}

func (deps Deps) ratesV2(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if deps.RatesV2 == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "no_data", "no rate data available yet")
		return
	}

	query := r.URL.Query()
	from, to, hasRange, ok := parseDateRange(w, query.Get("date_from"), query.Get("date_to"))
	if !ok {
		return
	}

	platforms, ok := deps.parsePlatformFilters(w, query["filter"])
	if !ok {
		return
	}

	if hasRange {
		deps.ratesV2Series(w, r, platforms, from, to)
		return
	}

	fixed := true
	if raw := query.Get("fixed"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_fixed", "fixed must be a boolean")
			return
		}
		fixed = value
	}

	currencies := parseCurrencyFilters(query["currency"])
	results, err := deps.RatesV2.GetAll(r.Context(), platforms, currencies, fixed)
	if errors.Is(err, ratesv2.ErrNoData) {
		httpx.WriteError(w, http.StatusServiceUnavailable, "no_data", "no rate data available yet")
		return
	}
	if errors.Is(err, ratesv2.ErrCurrencyNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "currency_not_found", currencyNotFoundMessage(currencies, false))
		return
	}
	if errors.Is(err, ratesv2.ErrPlatformNotFound) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_filter", "filter contains an unsupported platform")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "could not read rates")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, ratesV2Response{
		Mode:        "aggregate",
		Fixed:       fixed,
		SampleSize:  deps.RatesV2.SampleSize(),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Filter:      platforms,
		Data:        results,
	})
}

func (deps Deps) ratesV2Series(w http.ResponseWriter, r *http.Request, platforms []string, from, to *time.Time) {
	query := r.URL.Query()

	limit, ok := parseSeriesLimit(query.Get("limit"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_limit", "limit must be an integer between 1 and 10000")
		return
	}

	options := ratesv2.SeriesOptions{Limit: limit}
	if from != nil {
		start := timeutil.StartOfDay(*from)
		options.From = &start
	}
	if to != nil {
		end := timeutil.EndOfDayExclusive(*to)
		options.To = &end
	}

	currencies := parseCurrencyFilters(query["currency"])
	results, err := deps.RatesV2.GetAllSeries(r.Context(), platforms, currencies, options)
	if errors.Is(err, ratesv2.ErrNoData) {
		httpx.WriteError(w, http.StatusServiceUnavailable, "no_data", "no rate data available for the requested range")
		return
	}
	if errors.Is(err, ratesv2.ErrCurrencyNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "currency_not_found", currencyNotFoundMessage(currencies, true))
		return
	}
	if errors.Is(err, ratesv2.ErrPlatformNotFound) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_filter", "filter contains an unsupported platform")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "could not read rates")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, seriesV2Response{
		Mode:        "series",
		DateFrom:    formatDate(from),
		DateTo:      formatDate(to),
		Limit:       limit,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Filter:      platforms,
		Data:        results,
	})
}

func (deps Deps) platformsV2(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if deps.RatesV2 == nil {
		httpx.WriteJSON(w, http.StatusOK, platformsV2Response{
			GeneratedAt: time.Now().UTC().Format(time.RFC3339),
			Data:        []ratesv2.PlatformInfo{},
		})
		return
	}

	infos, err := deps.RatesV2.PlatformInfos(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "could not read platforms")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, platformsV2Response{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Data:        infos,
	})
}

func currencyNotFoundMessage(currencies []string, series bool) string {
	message := "currency not found"
	if series {
		message = "currency not found in range"
	}
	if len(currencies) > 0 {
		message += ": " + strings.Join(currencies, ", ")
	}
	return message
}

func (deps Deps) parsePlatformFilters(w http.ResponseWriter, values []string) ([]string, bool) {
	enabled := deps.RatesV2.Platforms()
	if len(enabled) == 0 {
		httpx.WriteError(w, http.StatusServiceUnavailable, "no_data", "no rate data available yet")
		return nil, false
	}

	allowed := make(map[string]struct{}, len(enabled))
	for _, platform := range enabled {
		allowed[platform] = struct{}{}
	}

	if len(values) == 0 {
		return enabled, true
	}

	seen := make(map[string]struct{}, len(values))
	platforms := make([]string, 0, len(values))
	add := func(platform string) {
		if _, exists := seen[platform]; exists {
			return
		}
		seen[platform] = struct{}{}
		platforms = append(platforms, platform)
	}

	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.ToLower(strings.TrimSpace(part))
			if part == "" {
				continue
			}
			if part == "all" {
				for _, platform := range enabled {
					add(platform)
				}
				continue
			}
			if _, exists := allowed[part]; !exists {
				httpx.WriteError(
					w,
					http.StatusBadRequest,
					"invalid_filter",
					"filter must contain enabled platforms: "+strings.Join(enabled, ", "),
				)
				return nil, false
			}
			add(part)
		}
	}

	if len(platforms) == 0 {
		return enabled, true
	}
	return platforms, true
}
