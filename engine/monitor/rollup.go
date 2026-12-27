package monitor

import (
	"context"
	"time"

	"engine/core"
	"engine/crypto"
)

type bucketKey struct {
	serviceID string
	bucket    time.Time
}

type bucketAgg struct {
	count     int
	healthy   int
	cpu       float64
	memUsed   int64
	memLimit  int64
	diskUsed  int64
	diskTotal int64
	netRx     int64
	netTx     int64
	pids      int64
	blkRead   int64
	blkWrite  int64
	rxRate    float64
	txRate    float64
	restarts  int
	latency   float64
}

// Rollup aggregates raw metrics older than rawRetention into bucketDur rollup rows,
// deletes those raw rows, and prunes rollup rows older than rollupRetention.
func Rollup(ctx context.Context, db *core.DB, now time.Time, rawRetention, rollupRetention, bucketDur time.Duration) (rolled, prunedRaw, prunedRollup int64, err error) {
	if bucketDur <= 0 {
		bucketDur = 15 * time.Minute
	}
	rawCutoff := now.UTC().Add(-rawRetention).Format("2006-01-02T15:04:05.000Z")
	rows, err := db.ListRawMetricsBefore(ctx, rawCutoff)
	if err != nil {
		return 0, 0, 0, err
	}
	aggs := make(map[bucketKey]*bucketAgg)
	for _, m := range rows {
		ts := core.ParseMetricTime(m.RecordedAt)
		if ts.IsZero() {
			continue
		}
		k := bucketKey{serviceID: m.ServiceID, bucket: ts.Truncate(bucketDur)}
		a := aggs[k]
		if a == nil {
			a = &bucketAgg{}
			aggs[k] = a
		}
		a.count++
		if m.Healthy {
			a.healthy++
		}
		a.cpu += m.CPU
		a.memUsed += m.MemUsed
		if m.MemLimit > a.memLimit {
			a.memLimit = m.MemLimit
		}
		a.diskUsed += m.DiskUsed
		if m.DiskTotal > a.diskTotal {
			a.diskTotal = m.DiskTotal
		}
		if m.NetRx > a.netRx {
			a.netRx = m.NetRx
		}
		if m.NetTx > a.netTx {
			a.netTx = m.NetTx
		}
		a.pids += m.PIDs
		if m.BlkRead > a.blkRead {
			a.blkRead = m.BlkRead
		}
		if m.BlkWrite > a.blkWrite {
			a.blkWrite = m.BlkWrite
		}
		a.rxRate += m.NetRxRate
		a.txRate += m.NetTxRate
		if m.Restarts > a.restarts {
			a.restarts = m.Restarts
		}
		a.latency += m.LatencyMS
	}
	for k, a := range aggs {
		id, idErr := crypto.NewID()
		if idErr != nil {
			continue
		}
		n := float64(a.count)
		ni := int64(a.count)
		err = db.CreateMetric(ctx, &core.Metric{
			ID:         id,
			ServiceID:  k.serviceID,
			Resolution: "rollup",
			CPU:        a.cpu / n,
			MemUsed:    a.memUsed / ni,
			MemLimit:   a.memLimit,
			DiskUsed:   a.diskUsed / ni,
			DiskTotal:  a.diskTotal,
			NetRx:      a.netRx,
			NetTx:      a.netTx,
			PIDs:       a.pids / ni,
			BlkRead:    a.blkRead,
			BlkWrite:   a.blkWrite,
			NetRxRate:  a.rxRate / n,
			NetTxRate:  a.txRate / n,
			Restarts:   a.restarts,
			LatencyMS:  a.latency / n,
			Healthy:    a.healthy*2 >= a.count,
			RecordedAt: k.bucket.Format("2006-01-02T15:04:05.000Z"),
		})
		if err != nil {
			return rolled, 0, 0, err
		}
		rolled++
	}
	prunedRaw, err = db.PruneMetricsResolution(ctx, "raw", rawCutoff)
	if err != nil {
		return rolled, prunedRaw, 0, err
	}
	rollupCutoff := now.UTC().Add(-rollupRetention).Format("2006-01-02T15:04:05.000Z")
	prunedRollup, err = db.PruneMetricsResolution(ctx, "rollup", rollupCutoff)
	return rolled, prunedRaw, prunedRollup, err
}
