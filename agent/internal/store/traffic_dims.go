package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Dimensions of traffic_dim_agg. Each holds complete sums for the whole network,
// unlike the flow table, which keeps only the top domains of every device.
const (
	DimClass = "class" // what happened to the traffic, see traffic.ClassStats
	DimRule  = "rule"
	DimProxy = "proxy" // exit, as in the first entry of a chain
)

// Route bits of a row. A row with both was reached either way.
const (
	RouteBitDirect = 1
	RouteBitProxy  = 2
)

type TrafficDimRow struct {
	Granularity int
	Ts          int64
	Dim         string
	Key         string
	Egress      string
	Detail      string
	Route       int
	DownBytes   uint64
	UpBytes     uint64
	Conns       uint32
}

func upsertTrafficDimsTx(ctx context.Context, tx *sql.Tx, dims []TrafficDimRow, earliestMinuteTs int64) (int64, error) {
	if len(dims) == 0 {
		return earliestMinuteTs, nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO traffic_dim_agg(granularity, ts, dim, key, egress, detail, route, down_bytes, up_bytes, conns)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(granularity, ts, dim, key) DO UPDATE SET
			egress     = excluded.egress,
			detail     = excluded.detail,
			route      = excluded.route,
			down_bytes = excluded.down_bytes,
			up_bytes   = excluded.up_bytes,
			conns      = excluded.conns
	`)
	if err != nil {
		return earliestMinuteTs, err
	}
	defer stmt.Close()
	for _, d := range dims {
		if d.Dim == "" || d.Key == "" || d.Ts <= 0 {
			continue
		}
		if d.Granularity == GranularityMinute && (earliestMinuteTs == 0 || d.Ts < earliestMinuteTs) {
			earliestMinuteTs = d.Ts
		}
		if _, err := stmt.ExecContext(ctx, d.Granularity, d.Ts, d.Dim, d.Key, d.Egress, d.Detail, d.Route,
			int64(d.DownBytes), int64(d.UpBytes), int64(d.Conns)); err != nil {
			return earliestMinuteTs, err
		}
	}
	return earliestMinuteTs, nil
}

func rollupCountriesTx(ctx context.Context, tx *sql.Tx, hourStart, hourEnd int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM dst_country_agg WHERE granularity = 3600 AND ts = ?`, hourStart); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO dst_country_agg (granularity, ts, country, direct_bytes, proxy_bytes, down_bytes, up_bytes, conns, direct_conns, proxy_conns)
		SELECT 3600, ?, country, SUM(direct_bytes), SUM(proxy_bytes), SUM(down_bytes), SUM(up_bytes), SUM(conns), SUM(direct_conns), SUM(proxy_conns)
		FROM dst_country_agg
		WHERE granularity = 60 AND ts >= ? AND ts < ?
		GROUP BY country
	`, hourStart, hourStart, hourEnd)
	return err
}

func rollupTrafficDimsTx(ctx context.Context, tx *sql.Tx, hourStart, hourEnd int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM traffic_dim_agg WHERE granularity = 3600 AND ts = ?`, hourStart); err != nil {
		return err
	}
	// The exit shown for a rule comes from a minute with a known route, if any.
	_, err := tx.ExecContext(ctx, `
		INSERT INTO traffic_dim_agg(granularity, ts, dim, key, egress, detail, route, down_bytes, up_bytes, conns)
		SELECT 3600, ?, dim, key,
			COALESCE(MAX(CASE WHEN route > 0 THEN egress END), MAX(egress)),
			MAX(detail),
			MAX(route & 1) | MAX(route & 2),
			SUM(down_bytes), SUM(up_bytes), SUM(conns)
		FROM traffic_dim_agg
		WHERE granularity = 60 AND ts >= ? AND ts < ?
		GROUP BY dim, key
	`, hourStart, hourStart, hourEnd)
	return err
}

// LoadTrafficDims reads the complete per-class, per-rule and per-exit sums in
// [startTs, endTs), or from startTs on when endTs <= 0.
func (s *Store) LoadTrafficDims(ctx context.Context, granularity int, startTs, endTs int64) ([]TrafficDimRow, error) {
	if s == nil || s.metrics == nil || s.metrics.readDB == nil {
		return nil, nil
	}
	where, args := "granularity = ? AND ts >= ?", []any{granularity, startTs}
	if endTs > 0 {
		where, args = where+" AND ts < ?", append(args, endTs)
	}
	rows, err := s.metrics.readDB.QueryContext(ctx, `SELECT ts, dim, key, egress, detail, route, down_bytes, up_bytes, conns
		FROM traffic_dim_agg WHERE `+where+` ORDER BY ts ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("load traffic_dim_agg: %w", err)
	}
	defer rows.Close()
	var out []TrafficDimRow
	for rows.Next() {
		r := TrafficDimRow{Granularity: granularity}
		if err := rows.Scan(&r.Ts, &r.Dim, &r.Key, &r.Egress, &r.Detail, &r.Route, &r.DownBytes, &r.UpBytes, &r.Conns); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
