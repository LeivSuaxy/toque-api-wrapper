package qvapay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.qvapay.com"

type Client struct {
	baseURL    string
	appID      string
	appSecret  string
	httpClient *http.Client
	attempts   int
	backoff    time.Duration
	now        func() time.Time
}

type Average struct {
	Name         string
	Average      float64
	AverageBuy   float64
	AverageSell  float64
	Median       float64
	MedianBuy    float64
	MedianSell   float64
	Count        int
	CountBuy     int
	CountSell    int
	WindowHours  int
	UpdatedAt    time.Time
	UpdatedAtRaw string
}

type Metadata struct {
	Name        string  `json:"name"`
	Average     float64 `json:"average"`
	AverageBuy  float64 `json:"average_buy"`
	AverageSell float64 `json:"average_sell"`
	Median      float64 `json:"median"`
	MedianBuy   float64 `json:"median_buy"`
	MedianSell  float64 `json:"median_sell"`
	Count       int     `json:"count"`
	CountBuy    int     `json:"count_buy"`
	CountSell   int     `json:"count_sell"`
	WindowHours int     `json:"window_hours,omitempty"`
	UpdatedAt   string  `json:"updated_at"`
}

type statusError struct {
	status int
	detail string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("qvapay: unexpected status %d: %s", e.status, e.detail)
}

func NewClient(baseURL, appID, appSecret string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		appID:     strings.TrimSpace(appID),
		appSecret: strings.TrimSpace(appSecret),
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		attempts: 3,
		backoff:  2 * time.Second,
		now:      time.Now,
	}
}

func (c *Client) FetchAverages(ctx context.Context) (map[string]Average, error) {
	var lastErr error
	for attempt := 1; attempt <= c.attempts; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt-1) * c.backoff):
			}
		}

		averages, err := c.fetchAveragesOnce(ctx)
		if err == nil {
			return averages, nil
		}
		lastErr = err

		var status *statusError
		if errors.As(err, &status) && status.status >= 400 && status.status < 500 && status.status != http.StatusTooManyRequests {
			return nil, err
		}
	}

	return nil, fmt.Errorf("qvapay: fetch averages failed after %d attempts: %w", c.attempts, lastErr)
}

func (c *Client) fetchAveragesOnce(ctx context.Context) (map[string]Average, error) {
	endpoint := c.baseURL + "/p2p/averages"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("qvapay: build request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "toque-api-provider/2")

	if c.appID != "" {
		request.Header.Set("app-id", c.appID)
	}
	if c.appSecret != "" {
		request.Header.Set("app-secret", c.appSecret)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("qvapay: request: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("qvapay: read response: %w", err)
	}

	if response.StatusCode != http.StatusOK {
		detail := strings.TrimSpace(string(body))
		if len(detail) > 512 {
			detail = detail[:512]
		}
		return nil, &statusError{status: response.StatusCode, detail: detail}
	}

	var raw map[string]rawAverage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("qvapay: decode response: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("qvapay: empty averages response")
	}

	now := c.now().UTC()
	averages := make(map[string]Average, len(raw))
	for code, item := range raw {
		code = strings.TrimSpace(strings.ToUpper(code))
		if code == "" {
			continue
		}

		updatedAt := now
		updatedAtRaw := strings.TrimSpace(item.UpdatedAt)
		if updatedAtRaw != "" {
			if parsed, parseErr := time.Parse(time.RFC3339Nano, updatedAtRaw); parseErr == nil {
				updatedAt = parsed.UTC()
			}
		} else {
			updatedAtRaw = updatedAt.Format(time.RFC3339)
		}

		averages[code] = Average{
			Name:         item.Name,
			Average:      item.Average,
			AverageBuy:   item.AverageBuy,
			AverageSell:  item.AverageSell,
			Median:       item.Median,
			MedianBuy:    item.MedianBuy,
			MedianSell:   item.MedianSell,
			Count:        item.Count,
			CountBuy:     item.CountBuy,
			CountSell:    item.CountSell,
			WindowHours:  item.WindowHours,
			UpdatedAt:    updatedAt,
			UpdatedAtRaw: updatedAtRaw,
		}
	}

	if len(averages) == 0 {
		return nil, errors.New("qvapay: averages response without currencies")
	}
	return averages, nil
}

func (a Average) Rate() float64 {
	if a.Median > 0 {
		return a.Median
	}
	return a.Average
}

func (a Average) HasData() bool {
	return a.Count > 0 && a.Rate() > 0
}

func (a Average) Metadata() Metadata {
	return Metadata{
		Name:        a.Name,
		Average:     a.Average,
		AverageBuy:  a.AverageBuy,
		AverageSell: a.AverageSell,
		Median:      a.Median,
		MedianBuy:   a.MedianBuy,
		MedianSell:  a.MedianSell,
		Count:       a.Count,
		CountBuy:    a.CountBuy,
		CountSell:   a.CountSell,
		WindowHours: a.WindowHours,
		UpdatedAt:   a.UpdatedAtRaw,
	}
}

type rawAverage struct {
	Name        string  `json:"name"`
	Average     float64 `json:"average"`
	AverageBuy  float64 `json:"average_buy"`
	AverageSell float64 `json:"average_sell"`
	Median      float64 `json:"median"`
	MedianBuy   float64 `json:"median_buy"`
	MedianSell  float64 `json:"median_sell"`
	Count       int     `json:"count"`
	CountBuy    int     `json:"count_buy"`
	CountSell   int     `json:"count_sell"`
	WindowHours int     `json:"window_hours,omitempty"`
	UpdatedAt   string  `json:"updated_at"`
}
