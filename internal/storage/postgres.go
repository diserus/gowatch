package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("metric point not found")

type PostgresStorage struct {
	pool *pgxpool.Pool
}

func NewPostgresStorage(pool *pgxpool.Pool) *PostgresStorage {
	return &PostgresStorage{pool: pool}
}

func Connect(ctx context.Context, databaseURL string) (*PostgresStorage, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return NewPostgresStorage(pool), nil
}

func (s *PostgresStorage) Close() {
	s.pool.Close()
}

func (s *PostgresStorage) PoolStats() (active, idle, total int) {
	stat := s.pool.Stat()
	return int(stat.AcquiredConns()), int(stat.IdleConns()), int(stat.TotalConns())
}

func (s *PostgresStorage) WriteBatch(ctx context.Context, points []MetricPoint) error {
	if len(points) == 0 {
		return nil
	}

	batch := &pgx.Batch{}
	for _, point := range points {
		labels, err := json.Marshal(point.Labels)
		if err != nil {
			return fmt.Errorf("marshal labels for %s: %w", point.Name, err)
		}
		ts := point.Timestamp
		if ts.IsZero() {
			ts = time.Now()
		}
		batch.Queue(
			`INSERT INTO metrics (name, labels, value, ts) VALUES ($1, $2::jsonb, $3, $4)`,
			point.Name,
			string(labels),
			point.Value,
			ts,
		)
	}

	results := s.pool.SendBatch(ctx, batch)
	defer results.Close()

	for range points {
		if _, err := results.Exec(); err != nil {
			return fmt.Errorf("insert metric batch: %w", err)
		}
	}

	return nil
}

func (s *PostgresStorage) QueryRange(ctx context.Context, q RangeQuery) ([]Series, error) {
	labelsJSON, err := json.Marshal(nonNilLabels(q.LabelMatch))
	if err != nil {
		return nil, fmt.Errorf("marshal label match: %w", err)
	}
	if q.To.IsZero() {
		q.To = time.Now()
	}
	if q.From.IsZero() {
		q.From = q.To.Add(-time.Hour)
	}

	var rows pgx.Rows
	if q.Step > 0 {
		rows, err = s.pool.Query(ctx, `
			SELECT
				name,
				labels,
				to_timestamp(floor(extract(epoch from ts) / $5) * $5) AS bucket_ts,
				avg(value) AS value
			FROM metrics
			WHERE name = $1
				AND labels @> $2::jsonb
				AND ts >= $3
				AND ts <= $4
			GROUP BY name, labels, bucket_ts
			ORDER BY labels, bucket_ts ASC
		`, q.MetricName, string(labelsJSON), q.From, q.To, int(q.Step.Seconds()))
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT name, labels, ts, value
			FROM metrics
			WHERE name = $1
				AND labels @> $2::jsonb
				AND ts >= $3
				AND ts <= $4
			ORDER BY labels, ts ASC
		`, q.MetricName, string(labelsJSON), q.From, q.To)
	}
	if err != nil {
		return nil, fmt.Errorf("query range: %w", err)
	}
	defer rows.Close()

	seriesByKey := make(map[string]*Series)
	order := make([]string, 0)
	for rows.Next() {
		var (
			name      string
			rawLabels []byte
			ts        time.Time
			value     float64
		)
		if err := rows.Scan(&name, &rawLabels, &ts, &value); err != nil {
			return nil, fmt.Errorf("scan range row: %w", err)
		}

		labels := map[string]string{}
		if err := json.Unmarshal(rawLabels, &labels); err != nil {
			return nil, fmt.Errorf("unmarshal labels: %w", err)
		}
		key := name + "\x00" + string(rawLabels)
		series := seriesByKey[key]
		if series == nil {
			series = &Series{Name: name, Labels: labels}
			seriesByKey[key] = series
			order = append(order, key)
		}
		series.Points = append(series.Points, Point{Timestamp: ts, Value: value})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("range rows: %w", err)
	}

	result := make([]Series, 0, len(order))
	for _, key := range order {
		result = append(result, *seriesByKey[key])
	}
	return result, nil
}

func (s *PostgresStorage) QueryLatest(ctx context.Context, name string, labels map[string]string) (float64, time.Time, error) {
	labelsJSON, err := json.Marshal(nonNilLabels(labels))
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("marshal label match: %w", err)
	}

	var (
		value float64
		ts    time.Time
	)
	err = s.pool.QueryRow(ctx, `
		SELECT value, ts
		FROM metrics
		WHERE name = $1 AND labels @> $2::jsonb
		ORDER BY ts DESC
		LIMIT 1
	`, name, string(labelsJSON)).Scan(&value, &ts)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, time.Time{}, ErrNotFound
	}
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("query latest: %w", err)
	}

	return value, ts, nil
}


func (s *PostgresStorage) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM metrics WHERE ts < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete old metrics: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (s *PostgresStorage) StartRetention(ctx context.Context, every, keepFor time.Duration, logger *slog.Logger, onDelete func(deleted int64)) {
	if logger == nil {
		logger = slog.Default()
	}
	if every <= 0 {
		every = time.Hour
	}

	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				deleted, err := s.DeleteOlderThan(ctx, time.Now().Add(-keepFor))
				if err != nil {
					logger.Error("retention cleanup failed", "error", err)
					continue
				}
				logger.Info("retention cleanup completed", "deleted", deleted)
				if onDelete != nil {
					onDelete(deleted)
				}
			case <-ctx.Done():
				return
			}
		}
	}()
}

func nonNilLabels(labels map[string]string) map[string]string {
	if labels == nil {
		return map[string]string{}
	}
	return labels
}
