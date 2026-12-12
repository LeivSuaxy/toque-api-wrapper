package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/auth"
	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

const (
	diagnosticsMinLimit     = 10
	diagnosticsDefaultLimit = 50
	diagnosticsMaxLimit     = 200
)

type diagnosticsView struct {
	Summary             store.DiagnosticsSummary
	LatestRates         []store.Rate
	RecentRates         []store.Rate
	LatestPlatformRates []platformRateRow
	RecentPlatformRates []platformRateRow
	Requests            []store.APIRequestRecord
	AuthFailures        []store.AuthFailureRecord
	SyncErrors          []store.SyncError
	Currencies          []string
	Platforms           []string
	FilterKeys          []store.APIKey
	Limit               int
	Currency            string
	Platform            string
	KeyID               int64
	ElToqueBaseURL      string
	FetchInterval       time.Duration
	SampleSize          int
	QvaPayEnabled       bool
	QvaPayBaseURL       string
	QvaPayFetchInterval time.Duration
	CollectorAvailable  bool
}

type platformRateRow struct {
	Platform     string
	CurrencyCode string
	Rate         float64
	Name         string
	Count        int
	WindowHours  int
	SourceDate   string
	SourceTS     int64
	CollectedAt  string
}

type platformRateMetadata struct {
	Name        string `json:"name"`
	Count       int    `json:"count"`
	WindowHours int    `json:"window_hours"`
}

func (h *adminHandlers) diagnostics(w http.ResponseWriter, r *http.Request) {
	session, ok := auth.SessionFromRequest(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	limit := parseDiagnosticsLimit(r.URL.Query().Get("limit"))
	currency := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("currency")))
	keyID := parseKeyFilter(r.URL.Query().Get("key"))
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if !h.platformEnabled(platform) {
		platform = ""
	}

	view, err := h.loadDiagnostics(r.Context(), currency, keyID, platform, limit)
	if err != nil {
		h.logger.Error("load diagnostics", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	view.ElToqueBaseURL = h.cfg.ElToqueBaseURL
	view.FetchInterval = h.cfg.FetchInterval
	view.SampleSize = h.cfg.SampleSize
	view.QvaPayEnabled = h.cfg.QvaPayEnabled
	view.QvaPayBaseURL = h.cfg.QvaPayBaseURL
	view.QvaPayFetchInterval = h.cfg.QvaPayFetchInterval
	view.CollectorAvailable = h.collector != nil

	h.render(w, http.StatusOK, "diagnostics.html", pageData{
		Title:       "Diagnóstico",
		Username:    session.Username,
		CSRF:        session.CSRF,
		Error:       r.URL.Query().Get("error"),
		OK:          r.URL.Query().Get("ok"),
		Diagnostics: &view,
	})
}

func (h *adminHandlers) collectNow(w http.ResponseWriter, r *http.Request) {
	if !h.form(w, r) {
		return
	}

	if h.collector == nil {
		redirectDiagnostics(w, r, "error", "El collector no está disponible.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	if err := h.collector.RunOnce(ctx); err != nil {
		h.logger.Error("manual collect", "err", err)
		redirectDiagnostics(w, r, "error", "Error al recolectar: "+err.Error())
		return
	}

	redirectDiagnostics(w, r, "ok", "Recolección ejecutada correctamente.")
}

func (h *adminHandlers) loadDiagnostics(ctx context.Context, currency string, keyID int64, platform string, limit int) (diagnosticsView, error) {
	var view diagnosticsView

	var err error
	if view.Summary, err = h.store.DiagnosticsSummary(ctx); err != nil {
		return view, err
	}
	if view.LatestRates, err = h.store.LatestRates(ctx); err != nil {
		return view, err
	}
	if view.RecentRates, err = h.store.RecentRatesFiltered(ctx, currency, limit); err != nil {
		return view, err
	}
	latestPlatformRates, err := h.store.LatestPlatformRates(ctx)
	if err != nil {
		return view, err
	}
	view.LatestPlatformRates = platformRateRows(latestPlatformRates)
	recentPlatformRates, err := h.store.RecentPlatformRatesFiltered(ctx, platform, currency, limit)
	if err != nil {
		return view, err
	}
	view.RecentPlatformRates = platformRateRows(recentPlatformRates)
	if view.Requests, err = h.store.RecentAPIRequests(ctx, keyID, limit); err != nil {
		return view, err
	}
	if view.AuthFailures, err = h.store.RecentAuthFailures(ctx, limit); err != nil {
		return view, err
	}
	if view.SyncErrors, err = h.store.RecentSyncErrors(ctx, limit); err != nil {
		return view, err
	}
	if view.Currencies, err = h.store.CurrencyCodes(ctx); err != nil {
		return view, err
	}
	if view.FilterKeys, err = h.store.ListAPIKeys(ctx); err != nil {
		return view, err
	}

	view.Platforms = h.cfg.EnabledPlatforms()
	currencySet := make(map[string]struct{}, len(view.Currencies))
	for _, code := range view.Currencies {
		currencySet[code] = struct{}{}
	}
	for _, platformName := range view.Platforms {
		codes, err := h.store.PlatformCurrencyCodes(ctx, platformName)
		if err != nil {
			return view, err
		}
		for _, code := range codes {
			currencySet[code] = struct{}{}
		}
	}
	view.Currencies = view.Currencies[:0]
	for code := range currencySet {
		view.Currencies = append(view.Currencies, code)
	}
	sort.Strings(view.Currencies)

	view.Limit = limit
	view.Currency = currency
	view.Platform = platform
	view.KeyID = keyID
	return view, nil
}

func (h *adminHandlers) platformEnabled(platform string) bool {
	if platform == "" {
		return true
	}
	for _, enabled := range h.cfg.EnabledPlatforms() {
		if enabled == platform {
			return true
		}
	}
	return false
}

func platformRateRows(rates []store.PlatformRate) []platformRateRow {
	rows := make([]platformRateRow, 0, len(rates))
	for _, rate := range rates {
		var metadata platformRateMetadata
		_ = json.Unmarshal([]byte(rate.Metadata), &metadata)
		rows = append(rows, platformRateRow{
			Platform:     rate.Platform,
			CurrencyCode: rate.CurrencyCode,
			Rate:         rate.Rate,
			Name:         metadata.Name,
			Count:        metadata.Count,
			WindowHours:  metadata.WindowHours,
			SourceDate:   rate.SourceDate,
			SourceTS:     rate.SourceTS,
			CollectedAt:  rate.CollectedAt,
		})
	}
	return rows
}

func redirectDiagnostics(w http.ResponseWriter, r *http.Request, param, message string) {
	http.Redirect(w, r, "/admin/diagnostics?"+param+"="+url.QueryEscape(message), http.StatusSeeOther)
}

func parseDiagnosticsLimit(raw string) int {
	if raw == "" {
		return diagnosticsDefaultLimit
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < diagnosticsMinLimit || value > diagnosticsMaxLimit {
		return diagnosticsDefaultLimit
	}
	return value
}

func parseKeyFilter(raw string) int64 {
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}
