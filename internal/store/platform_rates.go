package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type PlatformRate struct {
	ID           int64
	Platform     string
	CurrencyCode string
	Rate         float64
	SourceDate   string
	SourceTS     int64
	CollectedAt  string
	Metadata     string
}

type PlatformRateRecord struct {
	Platform     string
	CurrencyCode string
	Rate         float64
	SourceDate   string
	SourceTS     int64
	Metadata     string
}

func (s *Store) UpsertPlatformRates(ctx context.Context, records []PlatformRateRecord) error {
	if len(records) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin platform rates transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	statement, err := tx.PrepareContext(ctx, `
		INSERT INTO platform_rates (platform, currency_code, rate, source_date, source_ts, metadata)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (platform, currency_code, source_ts)
		DO UPDATE SET
			rate = excluded.rate,
			source_date = excluded.source_date,
			metadata = excluded.metadata,
			collected_at = datetime('now')
	`)
	if err != nil {
		return fmt.Errorf("prepare upsert platform rates: %w", err)
	}
	defer statement.Close()

	for _, record := range records {
		metadata := record.Metadata
		if metadata == "" {
			metadata = "{}"
		}
		if _, err := statement.ExecContext(
			ctx,
			record.Platform,
			record.CurrencyCode,
			record.Rate,
			record.SourceDate,
			record.SourceTS,
			metadata,
		); err != nil {
			return fmt.Errorf("upsert platform rate %s/%s: %w", record.Platform, record.CurrencyCode, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit platform rates transaction: %w", err)
	}
	return nil
}

func (s *Store) LatestPlatformRate(ctx context.Context, platform, currencyCode string) (PlatformRate, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, platform, currency_code, rate, source_date, source_ts, collected_at, metadata
		FROM platform_rates
		WHERE platform = ? AND currency_code = ?
		ORDER BY source_ts DESC, id DESC
		LIMIT 1
	`, platform, currencyCode)

	rate, err := scanPlatformRate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return PlatformRate{}, ErrNotFound
	}
	return rate, err
}

func (s *Store) RecentPlatformRates(ctx context.Context, platform, currencyCode string, limit int) ([]PlatformRate, error) {
	if limit <= 0 {
		return nil, nil
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, platform, currency_code, rate, source_date, source_ts, collected_at, metadata
		FROM platform_rates
		WHERE platform = ? AND currency_code = ?
		ORDER BY source_ts DESC, id DESC
		LIMIT ?
	`, platform, currencyCode, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent platform rates: %w", err)
	}
	defer rows.Close()

	rates := make([]PlatformRate, 0, limit)
	for rows.Next() {
		rate, err := scanPlatformRate(rows)
		if err != nil {
			return nil, err
		}
		rates = append(rates, rate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recent platform rates: %w", err)
	}
	return rates, nil
}

func (s *Store) PlatformRatesBetween(ctx context.Context, platform, currencyCode string, fromTS, toTS *int64, limit int) ([]PlatformRate, error) {
	if limit <= 0 {
		return nil, nil
	}

	query := `
		SELECT id, platform, currency_code, rate, source_date, source_ts, collected_at, metadata
		FROM platform_rates
		WHERE platform = ? AND currency_code = ?
	`
	args := make([]any, 0, 6)
	args = append(args, platform, currencyCode)
	if fromTS != nil {
		query += ` AND source_ts >= ?`
		args = append(args, *fromTS)
	}
	if toTS != nil {
		query += ` AND source_ts < ?`
		args = append(args, *toTS)
	}
	query += ` ORDER BY source_ts DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query platform rates between: %w", err)
	}
	defer rows.Close()

	rates := make([]PlatformRate, 0, limit)
	for rows.Next() {
		rate, err := scanPlatformRate(rows)
		if err != nil {
			return nil, err
		}
		rates = append(rates, rate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate platform rates between: %w", err)
	}
	return rates, nil
}

func (s *Store) PlatformCurrencyCodes(ctx context.Context, platform string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT currency_code
		FROM platform_rates
		WHERE platform = ?
		ORDER BY currency_code
	`, platform)
	if err != nil {
		return nil, fmt.Errorf("query platform currency codes: %w", err)
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate platform currency codes: %w", err)
	}
	return codes, nil
}

func (s *Store) Platforms(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT platform
		FROM platform_rates
		ORDER BY platform
	`)
	if err != nil {
		return nil, fmt.Errorf("query platforms: %w", err)
	}
	defer rows.Close()

	var platforms []string
	for rows.Next() {
		var platform string
		if err := rows.Scan(&platform); err != nil {
			return nil, err
		}
		platforms = append(platforms, platform)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate platforms: %w", err)
	}
	return platforms, nil
}

func (s *Store) PlatformLastCollectedAt(ctx context.Context, platform string) (string, error) {
	var value sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT MAX(collected_at)
		FROM platform_rates
		WHERE platform = ?
	`, platform).Scan(&value); err != nil {
		return "", err
	}
	if !value.Valid {
		return "", nil
	}
	return value.String, nil
}

func (s *Store) PlatformLastSourceTS(ctx context.Context, platform string) (int64, error) {
	var value sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `
		SELECT MAX(source_ts)
		FROM platform_rates
		WHERE platform = ?
	`, platform).Scan(&value); err != nil {
		return 0, err
	}
	if !value.Valid {
		return 0, nil
	}
	return value.Int64, nil
}

func (s *Store) CountPlatformRates(ctx context.Context) (int64, error) {
	var count int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM platform_rates`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) PrunePlatformRates(ctx context.Context, platform string, cutoffTS int64) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM platform_rates
		WHERE platform = ? AND source_ts < ?
	`, platform, cutoffTS)
	if err != nil {
		return 0, fmt.Errorf("prune platform rates: %w", err)
	}
	return result.RowsAffected()
}

func (s *Store) InsertSyncErrorForPlatform(ctx context.Context, platform, message, detail string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sync_errors (platform, message, detail)
		VALUES (?, ?, ?)
	`, platform, message, detail)
	return err
}

func (s *Store) LatestPlatformRates(ctx context.Context) ([]PlatformRate, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.platform, r.currency_code, r.rate, r.source_date, r.source_ts, r.collected_at, r.metadata
		FROM platform_rates r
		WHERE r.id = (
			SELECT x.id
			FROM platform_rates x
			WHERE x.platform = r.platform AND x.currency_code = r.currency_code
			ORDER BY x.source_ts DESC, x.id DESC
			LIMIT 1
		)
		ORDER BY r.platform, r.currency_code
	`)
	if err != nil {
		return nil, fmt.Errorf("query latest platform rates: %w", err)
	}
	defer rows.Close()

	var rates []PlatformRate
	for rows.Next() {
		rate, err := scanPlatformRate(rows)
		if err != nil {
			return nil, err
		}
		rates = append(rates, rate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest platform rates: %w", err)
	}
	return rates, nil
}

func (s *Store) RecentPlatformRatesFiltered(ctx context.Context, platform, currencyCode string, limit int) ([]PlatformRate, error) {
	if limit <= 0 {
		return nil, nil
	}

	query := `
		SELECT id, platform, currency_code, rate, source_date, source_ts, collected_at, metadata
		FROM platform_rates
	`
	args := make([]any, 0, 3)
	switch {
	case platform != "" && currencyCode != "":
		query += ` WHERE platform = ? AND currency_code = ?`
		args = append(args, platform, currencyCode)
	case platform != "":
		query += ` WHERE platform = ?`
		args = append(args, platform)
	case currencyCode != "":
		query += ` WHERE currency_code = ?`
		args = append(args, currencyCode)
	}
	query += ` ORDER BY source_ts DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query recent platform rates: %w", err)
	}
	defer rows.Close()

	rates := make([]PlatformRate, 0, limit)
	for rows.Next() {
		rate, err := scanPlatformRate(rows)
		if err != nil {
			return nil, err
		}
		rates = append(rates, rate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recent platform rates: %w", err)
	}
	return rates, nil
}

type platformScanner interface {
	Scan(dest ...any) error
}

func scanPlatformRate(row platformScanner) (PlatformRate, error) {
	var rate PlatformRate
	err := row.Scan(
		&rate.ID,
		&rate.Platform,
		&rate.CurrencyCode,
		&rate.Rate,
		&rate.SourceDate,
		&rate.SourceTS,
		&rate.CollectedAt,
		&rate.Metadata,
	)
	return rate, err
}
