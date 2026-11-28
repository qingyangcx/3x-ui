package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Traffic-history bucket resolutions and retention windows, in seconds: the
// RRD-style rollup ladder behind per-client traffic-history curves.
const (
	trafficHistoryRes10m = 600
	trafficHistoryRes1h  = 3600
	trafficHistoryRes1d  = 86400

	trafficHistoryKeep10m = 7 * 24 * 3600
	trafficHistoryKeep1h  = 90 * 24 * 3600
	trafficHistoryKeep1d  = 365 * 24 * 3600
)

// ErrInvalidTrafficHistoryRange is returned by GetTrafficHistory for an
// unrecognized range key.
var ErrInvalidTrafficHistoryRange = errors.New("invalid traffic history range")

// ClientTrafficPoint is one bucket of a client's traffic-history curve.
type ClientTrafficPoint struct {
	T    int64 `json:"t" example:"1735689600"`
	Up   int64 `json:"up" example:"1048576"`
	Down int64 `json:"down" example:"2097152"`
}

// ClientTrafficHistory is the traffic-history chart payload for one client.
type ClientTrafficHistory struct {
	Email  string               `json:"email" example:"user1@example.com"`
	Range  string               `json:"range" example:"24h"`
	Points []ClientTrafficPoint `json:"points"`
}

// SnapshotClientTrafficHistory adds each client's up/down delta since the last snapshot to
// the current 10m bucket; no baseline means delta 0, a lower counter (reset) counts from 0.
func (s *ClientService) SnapshotClientTrafficHistory() error {
	traffics, err := (&InboundService{}).GetAllClientTraffics()
	if err != nil {
		return err
	}
	if len(traffics) == 0 {
		return nil
	}
	db := database.GetDB()
	emails := make([]string, 0, len(traffics))
	for _, t := range traffics {
		if t != nil && t.Email != "" {
			emails = append(emails, t.Email)
		}
	}
	baselines := make(map[string]model.ClientTrafficBaseline, len(emails))
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var page []model.ClientTrafficBaseline
		if err := db.Where("email IN ?", batch).Find(&page).Error; err != nil {
			return err
		}
		for _, b := range page {
			baselines[b.Email] = b
		}
	}

	bucket := (time.Now().Unix() / trafficHistoryRes10m) * trafficHistoryRes10m

	return db.Transaction(func(tx *gorm.DB) error {
		for _, t := range traffics {
			if t == nil || t.Email == "" {
				continue
			}
			var deltaUp, deltaDown int64
			if base, ok := baselines[t.Email]; ok {
				if t.Up >= base.Up {
					deltaUp = t.Up - base.Up
				} else {
					deltaUp = max(0, t.Up)
				}
				if t.Down >= base.Down {
					deltaDown = t.Down - base.Down
				} else {
					deltaDown = max(0, t.Down)
				}
			}
			if err := upsertClientTrafficBaseline(tx, t.Email, t.Up, t.Down); err != nil {
				return err
			}
			if err := addClientTrafficSampleDelta(tx, t.Email, bucket, trafficHistoryRes10m, deltaUp, deltaDown); err != nil {
				return err
			}
		}
		return nil
	})
}

// upsertClientTrafficBaseline records the cumulative up/down last seen for
// email, across SQLite and Postgres.
func upsertClientTrafficBaseline(tx *gorm.DB, email string, up, down int64) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "email"}},
		DoUpdates: clause.AssignmentColumns([]string{"up", "down"}),
	}).Create(&model.ClientTrafficBaseline{Email: email, Up: up, Down: down}).Error
}

// addClientTrafficSampleDelta is additive (update, then create on a miss) so a second run
// inside the same bucket, e.g. around a restart, extends the row instead of duplicating it.
func addClientTrafficSampleDelta(tx *gorm.DB, email string, bucket int64, resolution int, up, down int64) error {
	res := tx.Model(&model.ClientTrafficSample{}).
		Where("email = ? AND resolution = ? AND bucket_start = ?", email, resolution, bucket).
		Updates(map[string]any{
			"up":   gorm.Expr("up + ?", up),
			"down": gorm.Expr("down + ?", down),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	return tx.Create(&model.ClientTrafficSample{
		Email: email, Resolution: resolution, BucketStart: bucket, Up: up, Down: down,
	}).Error
}

// RetainClientTrafficHistory folds buckets past each tier's window into the next coarser
// tier and hard-deletes past the last one; a rerun finds nothing left past any cutoff.
func (s *ClientService) RetainClientTrafficHistory() error {
	db := database.GetDB()
	now := time.Now().Unix()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := downsampleClientTrafficTier(tx, trafficHistoryRes10m, trafficHistoryRes1h, now-trafficHistoryKeep10m); err != nil {
			return err
		}
		if err := downsampleClientTrafficTier(tx, trafficHistoryRes1h, trafficHistoryRes1d, now-trafficHistoryKeep1h); err != nil {
			return err
		}
		return tx.Where("bucket_start < ?", now-trafficHistoryKeep1d).Delete(&model.ClientTrafficSample{}).Error
	})
}

// downsampleClientTrafficTier sums fromRes rows older than cutoff into their toRes bucket
// and deletes them; toRes is a multiple of fromRes, so the boundaries align exactly.
func downsampleClientTrafficTier(tx *gorm.DB, fromRes, toRes int, cutoff int64) error {
	bucketExpr := fmt.Sprintf("(bucket_start / %d) * %d", toRes, toRes)
	var rows []struct {
		Email  string
		Bucket int64
		Up     int64
		Down   int64
	}
	if err := tx.Model(&model.ClientTrafficSample{}).
		Select(fmt.Sprintf("email, %s AS bucket, SUM(up) AS up, SUM(down) AS down", bucketExpr)).
		Where("resolution = ? AND bucket_start < ?", fromRes, cutoff).
		Group("email, bucket").
		Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		if err := addClientTrafficSampleDelta(tx, r.Email, r.Bucket, toRes, r.Up, r.Down); err != nil {
			return err
		}
	}
	return tx.Where("resolution = ? AND bucket_start < ?", fromRes, cutoff).Delete(&model.ClientTrafficSample{}).Error
}

// trafficHistoryRangeSpec maps a range key to its display bucket and span in seconds; reads
// re-bucket any stored tier, so it holds before and after rows are downsampled.
func trafficHistoryRangeSpec(rangeKey string) (bucket, span int64, err error) {
	switch rangeKey {
	case "24h":
		return trafficHistoryRes10m, 24 * 3600, nil
	case "7d":
		return trafficHistoryRes1h, 7 * 24 * 3600, nil
	case "30d":
		return trafficHistoryRes1d, 30 * 24 * 3600, nil
	case "1y":
		return trafficHistoryRes1d, 365 * 24 * 3600, nil
	default:
		return 0, 0, ErrInvalidTrafficHistoryRange
	}
}

// GetTrafficHistory returns email's traffic-history curve for rangeKey, with
// empty buckets filled with zeros so the curve stays continuous.
func (s *ClientService) GetTrafficHistory(email, rangeKey string) (*ClientTrafficHistory, error) {
	bucket, span, err := trafficHistoryRangeSpec(rangeKey)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	to := (now / bucket) * bucket
	from := to - span + bucket

	bucketExpr := fmt.Sprintf("(bucket_start / %d) * %d", bucket, bucket)
	var rows []struct {
		Bucket int64
		Up     int64
		Down   int64
	}
	if err := database.GetDB().Model(&model.ClientTrafficSample{}).
		Select(fmt.Sprintf("%s AS bucket, SUM(up) AS up, SUM(down) AS down", bucketExpr)).
		Where("email = ? AND bucket_start >= ? AND bucket_start < ?", email, from, to+bucket).
		Group("bucket").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	byBucket := make(map[int64]ClientTrafficPoint, len(rows))
	for _, r := range rows {
		byBucket[r.Bucket] = ClientTrafficPoint{T: r.Bucket, Up: r.Up, Down: r.Down}
	}
	points := make([]ClientTrafficPoint, 0, span/bucket+1)
	for t := from; t <= to; t += bucket {
		if p, ok := byBucket[t]; ok {
			points = append(points, p)
		} else {
			points = append(points, ClientTrafficPoint{T: t})
		}
	}
	return &ClientTrafficHistory{Email: email, Range: rangeKey, Points: points}, nil
}
