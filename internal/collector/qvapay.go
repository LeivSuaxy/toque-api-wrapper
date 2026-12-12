package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/qvapay"
	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

type AveragesClient interface {
	FetchAverages(ctx context.Context) (map[string]qvapay.Average, error)
}

type QvaPaySource struct {
	client AveragesClient
}

func NewQvaPaySource(client AveragesClient) *QvaPaySource {
	return &QvaPaySource{client: client}
}

func (s *QvaPaySource) Name() string {
	return "qvapay"
}

func (s *QvaPaySource) Fetch(ctx context.Context) ([]store.PlatformRateRecord, error) {
	averages, err := s.client.FetchAverages(ctx)
	if err != nil {
		return nil, err
	}

	records := make([]store.PlatformRateRecord, 0, len(averages))
	for code, average := range averages {
		if !average.HasData() {
			continue
		}

		metadata, err := json.Marshal(average.Metadata())
		if err != nil {
			return nil, fmt.Errorf("qvapay: encode metadata for %s: %w", code, err)
		}

		updatedAt := average.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = time.Now().UTC()
		}

		records = append(records, store.PlatformRateRecord{
			Platform:     s.Name(),
			CurrencyCode: code,
			Rate:         average.Rate(),
			SourceDate:   updatedAt.UTC().Format(time.RFC3339),
			SourceTS:     updatedAt.UTC().Unix(),
			Metadata:     string(metadata),
		})
	}

	if len(records) == 0 {
		return nil, errors.New("qvapay: no averages with data")
	}

	sort.Slice(records, func(i, j int) bool {
		return records[i].CurrencyCode < records[j].CurrencyCode
	})
	return records, nil
}
