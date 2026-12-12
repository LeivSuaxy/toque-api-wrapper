package collector

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"time"

	"github.com/LeivSuaxy/toque-api-provider/internal/store"
)

type Source interface {
	Name() string
	Fetch(ctx context.Context) ([]store.PlatformRateRecord, error)
}

type PlatformStore interface {
	UpsertPlatformRates(ctx context.Context, records []store.PlatformRateRecord) error
	PrunePlatformRates(ctx context.Context, platform string, cutoffTS int64) (int64, error)
	InsertSyncErrorForPlatform(ctx context.Context, platform, message, detail string) error
}

type PlatformCollector struct {
	source    Source
	store     PlatformStore
	interval  time.Duration
	retention time.Duration
	logger    *slog.Logger
}

func NewPlatform(source Source, store PlatformStore, interval, retention time.Duration, logger *slog.Logger) *PlatformCollector {
	return &PlatformCollector{
		source:    source,
		store:     store,
		interval:  interval,
		retention: retention,
		logger:    logger,
	}
}

func (c *PlatformCollector) Name() string {
	return c.source.Name()
}

func (c *PlatformCollector) Run(ctx context.Context) {
	c.runOnce(ctx)

	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.runOnce(ctx)
		}
	}
}

func (c *PlatformCollector) RunOnce(ctx context.Context) error {
	fetchCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	records, err := c.source.Fetch(fetchCtx)
	if err != nil {
		c.recordError(ctx, "fetch "+c.Name()+" rates", err)
		return err
	}
	if len(records) == 0 {
		err = errors.New("no rates returned")
		c.recordError(ctx, "fetch "+c.Name()+" rates", err)
		return err
	}

	for i := range records {
		records[i].Platform = c.Name()
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].CurrencyCode < records[j].CurrencyCode
	})

	writeCtx, cancelWrite := context.WithTimeout(ctx, 30*time.Second)
	defer cancelWrite()

	if err := c.store.UpsertPlatformRates(writeCtx, records); err != nil {
		c.recordError(ctx, "persist "+c.Name()+" rates", err)
		return err
	}

	cutoff := time.Now().Add(-c.retention).Unix()
	if _, err := c.store.PrunePlatformRates(writeCtx, c.Name(), cutoff); err != nil {
		c.logger.Error("prune platform rates", "platform", c.Name(), "err", err)
	}

	c.logger.Info("platform rates collected",
		"platform", c.Name(),
		"currencies", len(records),
	)
	return nil
}

func (c *PlatformCollector) runOnce(ctx context.Context) {
	if err := c.RunOnce(ctx); err != nil {
		c.logger.Error("collect platform rates", "platform", c.Name(), "err", err)
	}
}

func (c *PlatformCollector) recordError(ctx context.Context, message string, cause error) {
	errorCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	if err := c.store.InsertSyncErrorForPlatform(errorCtx, c.Name(), message, cause.Error()); err != nil {
		c.logger.Error("record sync error", "platform", c.Name(), "err", err)
	}
}
