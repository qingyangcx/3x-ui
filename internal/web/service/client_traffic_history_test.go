package service

import (
	"errors"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func trafficSamplesOf(t *testing.T, email string) []model.ClientTrafficSample {
	t.Helper()
	var rows []model.ClientTrafficSample
	if err := database.GetDB().Where("email = ?", email).Order("resolution, bucket_start").Find(&rows).Error; err != nil {
		t.Fatalf("read traffic samples: %v", err)
	}
	return rows
}

func baselineOf(t *testing.T, email string) (model.ClientTrafficBaseline, bool) {
	t.Helper()
	var b model.ClientTrafficBaseline
	err := database.GetDB().Where("email = ?", email).First(&b).Error
	if err != nil {
		return model.ClientTrafficBaseline{}, false
	}
	return b, true
}

// The very first snapshot has no baseline to diff against, so it must record
// a zero delta instead of treating the whole cumulative counter as new usage.
func TestSnapshotClientTrafficHistoryFirstRunRecordsZeroDelta(t *testing.T) {
	const email = "first-snapshot@example.test"
	seedUsageHistoryClient(t, &InboundService{}, email, "aaaaaaaa-1111-4111-8111-111111111111", 1000, 2000)

	if err := (&ClientService{}).SnapshotClientTrafficHistory(); err != nil {
		t.Fatalf("SnapshotClientTrafficHistory: %v", err)
	}

	base, ok := baselineOf(t, email)
	if !ok || base.Up != 1000 || base.Down != 2000 {
		t.Fatalf("baseline = %+v, ok=%v, want 1000/2000", base, ok)
	}
	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Up != 0 || samples[0].Down != 0 || samples[0].Resolution != trafficHistoryRes10m {
		t.Fatalf("samples = %+v, want exactly one 10m row with delta 0/0", samples)
	}
}

// A normal run diffs against the stored baseline and only records the usage
// since then, not the whole cumulative counter again.
func TestSnapshotClientTrafficHistoryRecordsDeltaSinceBaseline(t *testing.T) {
	const email = "delta-snapshot@example.test"
	seedUsageHistoryClient(t, &InboundService{}, email, "bbbbbbbb-1111-4111-8111-111111111111", 1500, 2200)
	if err := database.GetDB().Create(&model.ClientTrafficBaseline{Email: email, Up: 1000, Down: 2000}).Error; err != nil {
		t.Fatalf("seed baseline: %v", err)
	}

	if err := (&ClientService{}).SnapshotClientTrafficHistory(); err != nil {
		t.Fatalf("SnapshotClientTrafficHistory: %v", err)
	}

	base, ok := baselineOf(t, email)
	if !ok || base.Up != 1500 || base.Down != 2200 {
		t.Fatalf("baseline = %+v, ok=%v, want updated to 1500/2200", base, ok)
	}
	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Up != 500 || samples[0].Down != 200 {
		t.Fatalf("samples = %+v, want exactly one row with delta 500/200", samples)
	}
}

// A counter below the baseline (traffic reset, or the client re-added) must be counted
// from zero: never a negative delta, never a spike of the old cumulative value.
func TestSnapshotClientTrafficHistoryTreatsLowerCounterAsReset(t *testing.T) {
	const email = "reset-snapshot@example.test"
	seedUsageHistoryClient(t, &InboundService{}, email, "cccccccc-1111-4111-8111-111111111111", 100, 50)
	if err := database.GetDB().Create(&model.ClientTrafficBaseline{Email: email, Up: 1_000_000, Down: 2_000_000}).Error; err != nil {
		t.Fatalf("seed baseline: %v", err)
	}

	if err := (&ClientService{}).SnapshotClientTrafficHistory(); err != nil {
		t.Fatalf("SnapshotClientTrafficHistory: %v", err)
	}

	base, ok := baselineOf(t, email)
	if !ok || base.Up != 100 || base.Down != 50 {
		t.Fatalf("baseline = %+v, ok=%v, want reset to 100/50", base, ok)
	}
	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Up != 100 || samples[0].Down != 50 {
		t.Fatalf("samples = %+v, want exactly one row with delta 100/50 (counted from zero, not negative)", samples)
	}
}

// Two snapshots that land in the same 10-minute bucket (e.g. a restart right
// after the previous run) must add into the same row, not create a second one.
func TestSnapshotClientTrafficHistoryAccumulatesWithinTheSameBucket(t *testing.T) {
	const email = "same-bucket@example.test"
	seedUsageHistoryClient(t, &InboundService{}, email, "dddddddd-1111-4111-8111-111111111111", 100, 100)
	svc := &ClientService{}
	if err := svc.SnapshotClientTrafficHistory(); err != nil {
		t.Fatalf("first SnapshotClientTrafficHistory: %v", err)
	}
	if err := database.GetDB().Table("client_traffics").Where("email = ?", email).
		Updates(map[string]any{"up": 150, "down": 180}).Error; err != nil {
		t.Fatalf("advance live counters: %v", err)
	}
	if err := svc.SnapshotClientTrafficHistory(); err != nil {
		t.Fatalf("second SnapshotClientTrafficHistory: %v", err)
	}

	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Up != 50 || samples[0].Down != 80 {
		t.Fatalf("samples = %+v, want one bucket accumulating to 50/80", samples)
	}
}

// Downsampling must preserve the sum of deltas exactly (loss-free) and must
// delete the rows it folded, so a rerun right after finds nothing left to do.
func TestRetainClientTrafficHistoryDownsamples10mInto1hIdempotently(t *testing.T) {
	setupBulkDB(t)
	const email = "downsample@example.test"
	db := database.GetDB()
	// Past the 7-day cutoff for 10m buckets, but well inside the 90-day window
	// for 1h buckets, so the folded row must survive this same run.
	old := db.NowFunc().Unix() - 10*24*3600
	hourBucket := (old / trafficHistoryRes1h) * trafficHistoryRes1h
	rows := []model.ClientTrafficSample{
		{Email: email, Resolution: trafficHistoryRes10m, BucketStart: hourBucket, Up: 10, Down: 20},
		{Email: email, Resolution: trafficHistoryRes10m, BucketStart: hourBucket + 600, Up: 30, Down: 40},
		{Email: email, Resolution: trafficHistoryRes10m, BucketStart: hourBucket + 1200, Up: 50, Down: 60},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed 10m rows: %v", err)
	}

	svc := &ClientService{}
	if err := svc.RetainClientTrafficHistory(); err != nil {
		t.Fatalf("RetainClientTrafficHistory: %v", err)
	}

	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Resolution != trafficHistoryRes1h || samples[0].BucketStart != hourBucket ||
		samples[0].Up != 90 || samples[0].Down != 120 {
		t.Fatalf("samples after downsample = %+v, want one 1h row at %d with 90/120", samples, hourBucket)
	}

	// Idempotency: rerunning finds nothing left at 10m resolution to fold.
	if err := svc.RetainClientTrafficHistory(); err != nil {
		t.Fatalf("second RetainClientTrafficHistory: %v", err)
	}
	again := trafficSamplesOf(t, email)
	if len(again) != 1 || again[0] != samples[0] {
		t.Fatalf("samples after rerun = %+v, want unchanged %+v", again, samples[0])
	}
}

// The second rollup tier (1h -> 1d) must also be loss-free and idempotent.
func TestRetainClientTrafficHistoryDownsamples1hInto1dIdempotently(t *testing.T) {
	setupBulkDB(t)
	const email = "downsample-day@example.test"
	db := database.GetDB()
	// Past the 90-day cutoff for 1h buckets, but well inside the 365-day
	// window for 1d buckets, so the folded row must survive this same run.
	old := db.NowFunc().Unix() - 150*24*3600
	dayBucket := (old / trafficHistoryRes1d) * trafficHistoryRes1d
	rows := []model.ClientTrafficSample{
		{Email: email, Resolution: trafficHistoryRes1h, BucketStart: dayBucket, Up: 5, Down: 7},
		{Email: email, Resolution: trafficHistoryRes1h, BucketStart: dayBucket + 3600, Up: 9, Down: 11},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed 1h rows: %v", err)
	}

	svc := &ClientService{}
	if err := svc.RetainClientTrafficHistory(); err != nil {
		t.Fatalf("RetainClientTrafficHistory: %v", err)
	}

	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Resolution != trafficHistoryRes1d || samples[0].BucketStart != dayBucket ||
		samples[0].Up != 14 || samples[0].Down != 18 {
		t.Fatalf("samples after downsample = %+v, want one 1d row at %d with 14/18", samples, dayBucket)
	}
}

// Anything past the oldest tier's window is hard-deleted regardless of resolution.
func TestRetainClientTrafficHistoryHardDeletesPastOneYear(t *testing.T) {
	setupBulkDB(t)
	const email = "ancient@example.test"
	db := database.GetDB()
	ancient := int64(1_400_000_000) // 2014-ish, well past the 365-day cutoff from "now"
	row := model.ClientTrafficSample{Email: email, Resolution: trafficHistoryRes1d, BucketStart: ancient, Up: 1, Down: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed ancient row: %v", err)
	}

	if err := (&ClientService{}).RetainClientTrafficHistory(); err != nil {
		t.Fatalf("RetainClientTrafficHistory: %v", err)
	}

	if samples := trafficSamplesOf(t, email); len(samples) != 0 {
		t.Fatalf("samples = %+v, want the ancient row hard-deleted", samples)
	}
}

// A recent 10m row inside its tier's retention window must survive untouched.
func TestRetainClientTrafficHistoryLeavesRecentBucketsAlone(t *testing.T) {
	setupBulkDB(t)
	const email = "recent@example.test"
	db := database.GetDB()
	now := database.GetDB().NowFunc().Unix()
	bucket := (now / trafficHistoryRes10m) * trafficHistoryRes10m
	row := model.ClientTrafficSample{Email: email, Resolution: trafficHistoryRes10m, BucketStart: bucket, Up: 3, Down: 4}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed recent row: %v", err)
	}

	if err := (&ClientService{}).RetainClientTrafficHistory(); err != nil {
		t.Fatalf("RetainClientTrafficHistory: %v", err)
	}

	samples := trafficSamplesOf(t, email)
	if len(samples) != 1 || samples[0].Resolution != trafficHistoryRes10m || samples[0].Up != 3 || samples[0].Down != 4 {
		t.Fatalf("samples = %+v, want the recent row untouched", samples)
	}
}

// With no stored samples, every bucket in the requested range must still be
// present and zeroed, so the chart renders a continuous (flat) curve.
func TestGetTrafficHistoryFillsEmptyBucketsWithZero(t *testing.T) {
	setupBulkDB(t)
	history, err := (&ClientService{}).GetTrafficHistory("nobody@example.test", "24h")
	if err != nil {
		t.Fatalf("GetTrafficHistory: %v", err)
	}
	if len(history.Points) != 144 {
		t.Fatalf("points = %d, want 144 (24h at 10-minute buckets)", len(history.Points))
	}
	for _, p := range history.Points {
		if p.Up != 0 || p.Down != 0 {
			t.Fatalf("point %+v, want zeroed", p)
		}
	}
	for i := 1; i < len(history.Points); i++ {
		if history.Points[i].T-history.Points[i-1].T != trafficHistoryRes10m {
			t.Fatalf("points not evenly spaced at index %d: %+v", i, history.Points[i-1:i+1])
		}
	}
}

// A 7d query re-buckets 10-minute rows into hourly points on the fly, summing
// whatever falls in each hour.
func TestGetTrafficHistoryAggregatesFinerRowsIntoRequestedBuckets(t *testing.T) {
	setupBulkDB(t)
	const email = "aggregate@example.test"
	db := database.GetDB()
	now := db.NowFunc().Unix()
	hourBucket := (now / trafficHistoryRes1h) * trafficHistoryRes1h
	rows := []model.ClientTrafficSample{
		{Email: email, Resolution: trafficHistoryRes10m, BucketStart: hourBucket, Up: 10, Down: 1},
		{Email: email, Resolution: trafficHistoryRes10m, BucketStart: hourBucket + 600, Up: 20, Down: 2},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	history, err := (&ClientService{}).GetTrafficHistory(email, "7d")
	if err != nil {
		t.Fatalf("GetTrafficHistory: %v", err)
	}
	if len(history.Points) != 168 {
		t.Fatalf("points = %d, want 168 (7d at hourly buckets)", len(history.Points))
	}
	var found bool
	for _, p := range history.Points {
		if p.T == hourBucket {
			found = true
			if p.Up != 30 || p.Down != 3 {
				t.Fatalf("hour bucket = %+v, want summed 30/3", p)
			}
		}
	}
	if !found {
		t.Fatalf("hour bucket %d not present in points", hourBucket)
	}
}

// Once a client is gone, the orphan reaper that clears usage history must clear its
// traffic samples and baseline row too, or they leak forever.
func TestReapOrphanClientHistoryClearsTrafficSamplesAndBaseline(t *testing.T) {
	const gone, kept = "gone-traffic@example.test", "kept-traffic@example.test"
	inbounds, clients := &InboundService{}, &ClientService{}
	seedUsageHistoryClient(t, inbounds, gone, "17171717-2222-4222-8222-222222222222", 0, 0)
	stays := model.Client{Email: kept, ID: "18181818-2222-4222-8222-222222222222", SubID: kept, Enable: true}
	ib := mkInbound(t, 54507, model.VLESS, clientsSettings(t, []model.Client{stays}))
	if err := clients.SyncInbound(nil, ib.Id, []model.Client{stays}); err != nil {
		t.Fatal(err)
	}
	db := database.GetDB()
	for _, email := range []string{gone, kept} {
		if err := db.Create(&model.ClientTrafficSample{Email: email, Resolution: trafficHistoryRes10m, BucketStart: 600, Up: 5, Down: 5}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ClientTrafficBaseline{Email: email, Up: 5, Down: 5}).Error; err != nil {
			t.Fatal(err)
		}
	}
	record, err := clients.GetRecordByEmail(nil, gone)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clients.Delete(inbounds, record.Id, false); err != nil {
		t.Fatal(err)
	}

	if _, err := clients.ReapOrphanClientHistory(); err != nil {
		t.Fatalf("ReapOrphanClientHistory: %v", err)
	}
	if samples := trafficSamplesOf(t, gone); len(samples) != 0 {
		t.Fatalf("deleted client still has %d traffic samples", len(samples))
	}
	if _, ok := baselineOf(t, gone); ok {
		t.Fatal("deleted client still has a traffic baseline row")
	}
	if samples := trafficSamplesOf(t, kept); len(samples) != 1 {
		t.Fatalf("living client has %d traffic samples, want 1", len(samples))
	}
	if _, ok := baselineOf(t, kept); !ok {
		t.Fatal("living client lost its traffic baseline row")
	}
}

func TestGetTrafficHistoryRejectsUnknownRange(t *testing.T) {
	setupBulkDB(t)
	_, err := (&ClientService{}).GetTrafficHistory("whoever@example.test", "forever")
	if !errors.Is(err, ErrInvalidTrafficHistoryRange) {
		t.Fatalf("err = %v, want ErrInvalidTrafficHistoryRange", err)
	}
}

// A rename must carry the traffic-history samples and baseline to the new email, or
// the reaper drops the curve; a stale orphan under the new name must not block it.
func TestRenameMigratesClientTrafficHistory(t *testing.T) {
	const oldEmail, newEmail = "curve-old@example.test", "curve-new@example.test"
	setupBulkDB(t)
	db := database.GetDB()
	rec := model.ClientRecord{Email: oldEmail, SubID: oldEmail, Enable: true}
	if err := db.Create(&rec).Error; err != nil {
		t.Fatal(err)
	}
	seed := []any{
		&model.ClientTrafficSample{Email: oldEmail, Resolution: trafficHistoryRes10m, BucketStart: 600, Up: 5, Down: 6},
		&model.ClientTrafficBaseline{Email: oldEmail, Up: 50, Down: 60},
		&model.ClientTrafficSample{Email: newEmail, Resolution: trafficHistoryRes10m, BucketStart: 600, Up: 1, Down: 1},
		&model.ClientTrafficBaseline{Email: newEmail, Up: 1, Down: 1},
	}
	for _, row := range seed {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	renamed := rec.ToClient()
	renamed.Email = newEmail
	if _, err := (&ClientService{}).Update(&InboundService{}, rec.Id, *renamed, rec.LimitHwid); err != nil {
		t.Fatalf("rename Update: %v", err)
	}

	if left := trafficSamplesOf(t, oldEmail); len(left) != 0 {
		t.Fatalf("old email still has samples %+v, want them moved", left)
	}
	if _, ok := baselineOf(t, oldEmail); ok {
		t.Fatal("old email still has a baseline row, want it moved")
	}
	moved := trafficSamplesOf(t, newEmail)
	if len(moved) != 1 || moved[0].Up != 5 || moved[0].Down != 6 {
		t.Fatalf("new email samples = %+v, want only the moved 5/6 row", moved)
	}
	base, ok := baselineOf(t, newEmail)
	if !ok || base.Up != 50 || base.Down != 60 {
		t.Fatalf("new email baseline = %+v (ok=%v), want the moved 50/60 row", base, ok)
	}
}
