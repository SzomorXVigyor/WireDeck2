package history

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"wiredeck/pkg/internalclient"
)

var ErrHistoryUnavailable = errors.New("history time-series database is not configured")

// SampleRecord is a single archived register telemetry sample destined for TimescaleDB.
type SampleRecord struct {
	Time              time.Time
	SiteID            uuid.UUID
	RegisterMappingID uuid.UUID
	Value             float64
}

// HistoryPoint is one timestamped point in a queried history series.
// For raw resolution, Min/Max are nil and Count is 1.
// For continuous aggregate resolutions (1m/5m/1h/6h), Value is the LOCF avg, with Min/Max/Count from the aggregate.
type HistoryPoint struct {
	Time  time.Time `json:"time"`
	Value *float64  `json:"value"`
	Min   *float64  `json:"min,omitempty"`
	Max   *float64  `json:"max,omitempty"`
	Count int64     `json:"count"`
}

// QueryResult holds the selected resolution and per-mapping time-series points.
type QueryResult struct {
	Resolution string
	Series     map[uuid.UUID][]HistoryPoint
}

// Store abstracts TimescaleDB persistence so engine tests can mock it cleanly.
type Store interface {
	WriteBatch(ctx context.Context, rows []SampleRecord) error
	Query(ctx context.Context, siteID uuid.UUID, mappingIDs []uuid.UUID, from, to time.Time) (*QueryResult, error)
	DeleteSiteHistory(ctx context.Context, siteID uuid.UUID) error
	PruneMappingsBefore(ctx context.Context, mappingIDs []uuid.UUID, cutoff time.Time, includeRaw bool) error
	GetUsageReport(ctx context.Context) (*internalclient.TSDBUsageReport, error)
	Ping(ctx context.Context) error
	Close()
}

// Global TimescaleDB retention policies (db/tsdb/sql/002 and 003). Per-entry retention can only shorten them.
const (
	RawRetention       = 30 * 24 * time.Hour
	AggregateRetention = 365 * 24 * time.Hour
)

// ChooseResolution picks the optimal hypertable or continuous aggregate based on time range:
//   - <= 6h  : raw data_value_histories
//   - <= 24h : data_value_1m (1-minute gapfill + LOCF)
//   - <= 7d  : data_value_1m (5-minute gapfill + LOCF)
//   - <= 90d : data_value_1h (1-hour gapfill + LOCF)
//   - > 90d  : data_value_1h (6-hour gapfill + LOCF)
//
// age is how long ago the window starts. Raw rows only exist for RawRetention, so a short window starting before
// that reads data_value_1m at 1-minute buckets instead of returning nothing.
func ChooseResolution(span, age time.Duration) (resolution string, tableName string, bucketInterval string) {
	switch {
	case span <= 6*time.Hour && age > RawRetention:
		return "1m", "platform_webview_history.data_value_1m", "1 minute"
	case span <= 6*time.Hour:
		return "raw", "platform_webview_history.data_value_histories", ""
	case span <= 24*time.Hour:
		return "1m", "platform_webview_history.data_value_1m", "1 minute"
	case span <= 7*24*time.Hour:
		return "5m", "platform_webview_history.data_value_1m", "5 minutes"
	case span <= 90*24*time.Hour:
		return "1h", "platform_webview_history.data_value_1h", "1 hour"
	default:
		return "6h", "platform_webview_history.data_value_1h", "6 hours"
	}
}

// TimescaleStore persists and queries register history in TimescaleDB (platform_webview_history).
type TimescaleStore struct {
	pool *pgxpool.Pool
}

func NewTimescaleStore(ctx context.Context, dsn string) (*TimescaleStore, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse TSDB_DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 12
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create TSDB pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping TSDB: %w", err)
	}
	return &TimescaleStore{pool: pool}, nil
}

func (s *TimescaleStore) Ping(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return ErrHistoryUnavailable
	}
	return s.pool.Ping(ctx)
}

func (s *TimescaleStore) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

func (s *TimescaleStore) WriteBatch(ctx context.Context, rows []SampleRecord) error {
	if len(rows) == 0 {
		return nil
	}
	_, err := s.pool.CopyFrom(
		ctx,
		pgx.Identifier{"platform_webview_history", "data_value_histories"},
		[]string{"time", "register_mapping_id", "site_id", "value"},
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			r := rows[i]
			return []any{r.Time.UTC(), r.RegisterMappingID, r.SiteID, r.Value}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("copy history batch (%d rows): %w", len(rows), err)
	}
	return nil
}

func (s *TimescaleStore) Query(ctx context.Context, siteID uuid.UUID, mappingIDs []uuid.UUID, from, to time.Time) (*QueryResult, error) {
	from = from.UTC()
	to = to.UTC()
	if !to.After(from) {
		to = from.Add(time.Minute)
	}
	resName, viewName, bucketInterval := ChooseResolution(to.Sub(from), time.Since(from))
	series := make(map[uuid.UUID][]HistoryPoint, len(mappingIDs))
	for _, id := range mappingIDs {
		series[id] = []HistoryPoint{}
	}
	if len(mappingIDs) == 0 {
		return &QueryResult{Resolution: resName, Series: series}, nil
	}

	if resName == "raw" {
		rows, err := s.pool.Query(ctx, `
			SELECT register_mapping_id, time, value
			FROM platform_webview_history.data_value_histories
			WHERE site_id = $1
			  AND register_mapping_id = ANY($2)
			  AND time >= $3
			  AND time <= $4
			ORDER BY register_mapping_id, time ASC
		`, siteID, mappingIDs, from, to)
		if err != nil {
			return nil, fmt.Errorf("query raw history: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var mid uuid.UUID
			var ts time.Time
			var val float64
			if err := rows.Scan(&mid, &ts, &val); err != nil {
				return nil, fmt.Errorf("scan raw history: %w", err)
			}
			v := val
			series[mid] = append(series[mid], HistoryPoint{
				Time:  ts.UTC(),
				Value: &v,
				Count: 1,
			})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return &QueryResult{Resolution: resName, Series: series}, nil
	}

	// Continuous aggregate with time_bucket_gapfill + LOCF
	query := fmt.Sprintf(`
		SELECT
			register_mapping_id,
			time_bucket_gapfill($5::interval, bucket, $3::timestamptz, $4::timestamptz) AS b,
			locf(avg(avg_value)) AS val,
			min(min_value) AS min_val,
			max(max_value) AS max_val,
			COALESCE(sum(sample_count), 0)::bigint AS cnt
		FROM %s
		WHERE site_id = $1
		  AND register_mapping_id = ANY($2)
		  AND bucket >= $3::timestamptz
		  AND bucket <= $4::timestamptz
		GROUP BY register_mapping_id, b
		ORDER BY register_mapping_id, b ASC
	`, viewName)

	rows, err := s.pool.Query(ctx, query, siteID, mappingIDs, from, to, bucketInterval)
	if err != nil {
		return nil, fmt.Errorf("query %s history: %w", resName, err)
	}
	defer rows.Close()

	for rows.Next() {
		var mid uuid.UUID
		var ts time.Time
		var val, minVal, maxVal *float64
		var cnt int64
		if err := rows.Scan(&mid, &ts, &val, &minVal, &maxVal, &cnt); err != nil {
			return nil, fmt.Errorf("scan aggregate history: %w", err)
		}
		// Skip leading empty gapfill buckets before the first real observation
		if val == nil && cnt == 0 && len(series[mid]) == 0 {
			continue
		}
		series[mid] = append(series[mid], HistoryPoint{
			Time:  ts.UTC(),
			Value: val,
			Min:   minVal,
			Max:   maxVal,
			Count: cnt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &QueryResult{Resolution: resName, Series: series}, nil
}

func (s *TimescaleStore) materializationHypertables(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT materialization_hypertable_schema, materialization_hypertable_name
		FROM timescaledb_information.continuous_aggregates
		WHERE view_schema = 'platform_webview_history'
	`)
	if err != nil {
		return nil, fmt.Errorf("list continuous aggregate hypertables: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var schema, name string
		if err := rows.Scan(&schema, &name); err != nil {
			return nil, fmt.Errorf("scan continuous aggregate hypertable: %w", err)
		}
		tables = append(tables, pgx.Identifier{schema, name}.Sanitize())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tables, nil
}

func (s *TimescaleStore) DeleteSiteHistory(ctx context.Context, siteID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM platform_webview_history.data_value_histories WHERE site_id = $1`, siteID); err != nil {
		return fmt.Errorf("delete site raw history: %w", err)
	}
	tables, err := s.materializationHypertables(ctx)
	if err != nil {
		return err
	}
	for _, tbl := range tables {
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE site_id = $1`, tbl), siteID); err != nil {
			return fmt.Errorf("delete site aggregate history (%s): %w", tbl, err)
		}
	}
	return nil
}

// PruneMappingsBefore deletes history older than cutoff for all mappingIDs in one statement per table: both
// rollups, plus raw when includeRaw is set. Each statement has its own deadline so one slow (compressed) table
// cannot starve the others.
func (s *TimescaleStore) PruneMappingsBefore(ctx context.Context, mappingIDs []uuid.UUID, cutoff time.Time, includeRaw bool) error {
	if len(mappingIDs) == 0 {
		return nil
	}
	exec := func(q string) error {
		qctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		_, err := s.pool.Exec(qctx, q, mappingIDs, cutoff.UTC())
		return err
	}
	if includeRaw {
		if err := exec(`DELETE FROM platform_webview_history.data_value_histories WHERE register_mapping_id = ANY($1) AND time < $2`); err != nil {
			return fmt.Errorf("prune raw history: %w", err)
		}
	}
	tables, err := s.materializationHypertables(ctx)
	if err != nil {
		return err
	}
	for _, tbl := range tables {
		if err := exec(fmt.Sprintf(`DELETE FROM %s WHERE register_mapping_id = ANY($1) AND bucket < $2`, tbl)); err != nil {
			return fmt.Errorf("prune aggregate history (%s): %w", tbl, err)
		}
	}
	return nil
}

func (s *TimescaleStore) GetUsageReport(ctx context.Context) (*internalclient.TSDBUsageReport, error) {
	if s == nil || s.pool == nil {
		return &internalclient.TSDBUsageReport{
			Available:   false,
			Sites:       []internalclient.SiteTSDBUsage{},
			CollectedAt: time.Now().UTC(),
		}, nil
	}

	report := &internalclient.TSDBUsageReport{
		Available:   true,
		Sites:       []internalclient.SiteTSDBUsage{},
		CollectedAt: time.Now().UTC(),
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(pg_database_size(current_database()), 0)::bigint,
			COALESCE(hypertable_size('platform_webview_history.data_value_histories'), 0)::bigint
	`).Scan(&report.DatabaseBytes, &report.RawTableBytes); err != nil {
		return nil, fmt.Errorf("query tsdb raw hypertable size: %w", err)
	}

	caggRows, err := s.pool.Query(ctx, `
		SELECT
			view_name,
			COALESCE(hypertable_size(format('%I.%I', materialization_hypertable_schema, materialization_hypertable_name)), 0)::bigint
		FROM timescaledb_information.continuous_aggregates
		WHERE view_schema = 'platform_webview_history'
	`)
	if err != nil {
		return nil, fmt.Errorf("query tsdb continuous aggregate sizes: %w", err)
	}
	for caggRows.Next() {
		var name string
		var sz int64
		if err := caggRows.Scan(&name, &sz); err != nil {
			caggRows.Close()
			return nil, fmt.Errorf("scan cagg size: %w", err)
		}
		switch name {
		case "data_value_1m":
			report.Agg1mTableBytes = sz
		case "data_value_1h":
			report.Agg1hTableBytes = sz
		}
	}
	caggRows.Close()
	if err := caggRows.Err(); err != nil {
		return nil, err
	}

	report.TrackedTablesBytes = report.RawTableBytes + report.Agg1mTableBytes + report.Agg1hTableBytes

	bySite := make(map[uuid.UUID]*internalclient.SiteTSDBUsage)
	ensureSite := func(id uuid.UUID) *internalclient.SiteTSDBUsage {
		if u, ok := bySite[id]; ok {
			return u
		}
		u := &internalclient.SiteTSDBUsage{SiteID: id}
		bySite[id] = u
		return u
	}
	mergeBounds := func(u *internalclient.SiteTSDBUsage, oldest, newest *time.Time) {
		if oldest != nil {
			t := oldest.UTC()
			if u.OldestSampleAt == nil || t.Before(*u.OldestSampleAt) {
				u.OldestSampleAt = &t
			}
		}
		if newest != nil {
			t := newest.UTC()
			if u.NewestSampleAt == nil || t.After(*u.NewestSampleAt) {
				u.NewestSampleAt = &t
			}
		}
	}

	rawRows, err := s.pool.Query(ctx, `
		SELECT site_id, COUNT(*)::bigint, MIN(time), MAX(time)
		FROM platform_webview_history.data_value_histories
		GROUP BY site_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query tsdb raw site counts: %w", err)
	}
	for rawRows.Next() {
		var sid uuid.UUID
		var cnt int64
		var oldest, newest *time.Time
		if err := rawRows.Scan(&sid, &cnt, &oldest, &newest); err != nil {
			rawRows.Close()
			return nil, fmt.Errorf("scan raw site counts: %w", err)
		}
		u := ensureSite(sid)
		u.RawSamples = cnt
		report.TotalRawSamples += cnt
		mergeBounds(u, oldest, newest)
	}
	rawRows.Close()
	if err := rawRows.Err(); err != nil {
		return nil, err
	}

	m1Rows, err := s.pool.Query(ctx, `
		SELECT site_id, COUNT(*)::bigint, MIN(bucket), MAX(bucket)
		FROM platform_webview_history.data_value_1m
		GROUP BY site_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query tsdb 1m site counts: %w", err)
	}
	for m1Rows.Next() {
		var sid uuid.UUID
		var cnt int64
		var oldest, newest *time.Time
		if err := m1Rows.Scan(&sid, &cnt, &oldest, &newest); err != nil {
			m1Rows.Close()
			return nil, fmt.Errorf("scan 1m site counts: %w", err)
		}
		u := ensureSite(sid)
		u.Agg1mBuckets = cnt
		report.TotalAgg1mBuckets += cnt
		mergeBounds(u, oldest, newest)
	}
	m1Rows.Close()
	if err := m1Rows.Err(); err != nil {
		return nil, err
	}

	h1Rows, err := s.pool.Query(ctx, `
		SELECT site_id, COUNT(*)::bigint, MIN(bucket), MAX(bucket)
		FROM platform_webview_history.data_value_1h
		GROUP BY site_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query tsdb 1h site counts: %w", err)
	}
	for h1Rows.Next() {
		var sid uuid.UUID
		var cnt int64
		var oldest, newest *time.Time
		if err := h1Rows.Scan(&sid, &cnt, &oldest, &newest); err != nil {
			h1Rows.Close()
			return nil, fmt.Errorf("scan 1h site counts: %w", err)
		}
		u := ensureSite(sid)
		u.Agg1hBuckets = cnt
		report.TotalAgg1hBuckets += cnt
		mergeBounds(u, oldest, newest)
	}
	h1Rows.Close()
	if err := h1Rows.Err(); err != nil {
		return nil, err
	}

	report.Sites = make([]internalclient.SiteTSDBUsage, 0, len(bySite))
	for _, u := range bySite {
		if report.TotalRawSamples > 0 && u.RawSamples > 0 {
			u.EstimatedRawBytes = int64(math.Round(float64(report.RawTableBytes) * float64(u.RawSamples) / float64(report.TotalRawSamples)))
		}
		if report.TotalAgg1mBuckets > 0 && u.Agg1mBuckets > 0 {
			u.EstimatedAgg1mBytes = int64(math.Round(float64(report.Agg1mTableBytes) * float64(u.Agg1mBuckets) / float64(report.TotalAgg1mBuckets)))
		}
		if report.TotalAgg1hBuckets > 0 && u.Agg1hBuckets > 0 {
			u.EstimatedAgg1hBytes = int64(math.Round(float64(report.Agg1hTableBytes) * float64(u.Agg1hBuckets) / float64(report.TotalAgg1hBuckets)))
		}
		u.EstimatedTotalBytes = u.EstimatedRawBytes + u.EstimatedAgg1mBytes + u.EstimatedAgg1hBytes
		if report.TrackedTablesBytes > 0 && u.EstimatedTotalBytes > 0 {
			u.SharePercent = math.Round((float64(u.EstimatedTotalBytes)/float64(report.TrackedTablesBytes))*1000) / 10
		}
		report.Sites = append(report.Sites, *u)
	}

	return report, nil
}
