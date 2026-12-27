package core

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Metric struct {
	ID         string  `json:"id"`
	ServiceID  string  `json:"service_id,omitempty"` // empty = host metric
	Resolution string  `json:"resolution"`           // raw | rollup
	CPU        float64 `json:"cpu"`
	MemUsed    int64   `json:"mem_used"`
	MemLimit   int64   `json:"mem_limit"`
	DiskUsed   int64   `json:"disk_used"`
	DiskTotal  int64   `json:"disk_total"`
	NetRx      int64   `json:"net_rx"`
	NetTx      int64   `json:"net_tx"`
	PIDs       int64   `json:"pids"`
	BlkRead    int64   `json:"blk_read"`
	BlkWrite   int64   `json:"blk_write"`
	NetRxRate  float64 `json:"net_rx_rate"`
	NetTxRate  float64 `json:"net_tx_rate"`
	Restarts   int     `json:"restarts"`
	LatencyMS  float64 `json:"latency_ms"`
	Healthy    bool    `json:"healthy"`
	RecordedAt string  `json:"recorded_at"`
}

const metricCols = `id, service_id, resolution, cpu, mem_used, mem_limit, disk_used, disk_total,
	net_rx, net_tx, pids, blk_read, blk_write, net_rx_rate, net_tx_rate, restarts, latency_ms, healthy, recorded_at`

func (d *DB) CreateMetric(ctx context.Context, m *Metric) error {
	if m.RecordedAt == "" {
		m.RecordedAt = NowUTC()
	}
	if m.Resolution == "" {
		m.Resolution = "raw"
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO metrics (`+metricCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, nullString(m.ServiceID), m.Resolution, m.CPU, m.MemUsed, m.MemLimit, m.DiskUsed, m.DiskTotal,
		m.NetRx, m.NetTx, m.PIDs, m.BlkRead, m.BlkWrite, m.NetRxRate, m.NetTxRate, m.Restarts, m.LatencyMS, boolToInt(m.Healthy), m.RecordedAt,
	)
	if err != nil {
		return fmt.Errorf("create metric: %w", err)
	}
	return nil
}

func (d *DB) ListMetrics(ctx context.Context, serviceID, sinceISO string) ([]Metric, error) {
	return d.ListMetricsResolution(ctx, serviceID, "", sinceISO)
}

func (d *DB) ListMetricsResolution(ctx context.Context, serviceID, resolution, sinceISO string) ([]Metric, error) {
	q := `SELECT ` + metricCols + ` FROM metrics WHERE recorded_at >= ?`
	args := []any{sinceISO}
	if serviceID == "" {
		q += ` AND service_id IS NULL`
	} else {
		q += ` AND service_id = ?`
		args = append(args, serviceID)
	}
	if resolution != "" {
		q += ` AND resolution = ?`
		args = append(args, resolution)
	}
	q += ` ORDER BY recorded_at ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Metric{}
	for rows.Next() {
		var m Metric
		var svcID sql.NullString
		var healthy int
		if err := rows.Scan(
			&m.ID, &svcID, &m.Resolution, &m.CPU, &m.MemUsed, &m.MemLimit, &m.DiskUsed, &m.DiskTotal,
			&m.NetRx, &m.NetTx, &m.PIDs, &m.BlkRead, &m.BlkWrite, &m.NetRxRate, &m.NetTxRate,
			&m.Restarts, &m.LatencyMS, &healthy, &m.RecordedAt,
		); err != nil {
			return nil, err
		}
		m.ServiceID = svcID.String
		m.Healthy = healthy != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func (d *DB) ListRawMetricsBefore(ctx context.Context, cutoffISO string) ([]Metric, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+metricCols+` FROM metrics WHERE resolution = 'raw' AND recorded_at < ? ORDER BY recorded_at ASC`, cutoffISO)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Metric{}
	for rows.Next() {
		var m Metric
		var svcID sql.NullString
		var healthy int
		if err := rows.Scan(
			&m.ID, &svcID, &m.Resolution, &m.CPU, &m.MemUsed, &m.MemLimit, &m.DiskUsed, &m.DiskTotal,
			&m.NetRx, &m.NetTx, &m.PIDs, &m.BlkRead, &m.BlkWrite, &m.NetRxRate, &m.NetTxRate,
			&m.Restarts, &m.LatencyMS, &healthy, &m.RecordedAt,
		); err != nil {
			return nil, err
		}
		m.ServiceID = svcID.String
		m.Healthy = healthy != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func (d *DB) PruneMetricsBefore(ctx context.Context, cutoffISO string) (int64, error) {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM metrics WHERE recorded_at < ?`, cutoffISO)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (d *DB) PruneMetricsResolution(ctx context.Context, resolution, cutoffISO string) (int64, error) {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM metrics WHERE resolution = ? AND recorded_at < ?`, resolution, cutoffISO)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func ParseMetricTime(ts string) time.Time {
	t, err := time.Parse("2006-01-02T15:04:05.000Z", ts)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, ts)
	}
	return t.UTC()
}
