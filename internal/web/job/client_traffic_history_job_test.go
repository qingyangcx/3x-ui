package job

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Without this job wired in, a client's traffic-history curve never gets a
// first sample and old buckets never roll up or expire.
func TestClientTrafficHistoryJobSnapshotsAndRetains(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	db := database.GetDB()
	const email = "job-client@example.test"
	if err := db.Create(&xray.ClientTraffic{Email: email, Up: 1000, Down: 2000}).Error; err != nil {
		t.Fatal(err)
	}
	// An ancient sample, far past every retention tier, must be hard-deleted
	// by the same job run that writes the fresh snapshot.
	ancient := time.Now().Unix() - 2*365*24*3600
	if err := db.Create(&model.ClientTrafficSample{Email: email, Resolution: 86400, BucketStart: ancient, Up: 1, Down: 1}).Error; err != nil {
		t.Fatal(err)
	}

	NewClientTrafficHistoryJob().Run()

	var baseline model.ClientTrafficBaseline
	if err := db.Where("email = ?", email).First(&baseline).Error; err != nil {
		t.Fatalf("baseline not written: %v", err)
	}
	if baseline.Up != 1000 || baseline.Down != 2000 {
		t.Fatalf("baseline = %+v, want 1000/2000", baseline)
	}

	var samples []model.ClientTrafficSample
	if err := db.Where("email = ?", email).Find(&samples).Error; err != nil {
		t.Fatal(err)
	}
	if len(samples) != 1 || samples[0].BucketStart == ancient {
		t.Fatalf("samples = %+v, want only the fresh zero-delta snapshot (ancient row retired)", samples)
	}
	if samples[0].Up != 0 || samples[0].Down != 0 {
		t.Fatalf("first snapshot delta = %+v, want 0/0", samples[0])
	}
}
