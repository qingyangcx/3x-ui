package job

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// A sample retried after a failed commit runs long after it was collected; its
// rate must use the collection times, not when Run happened to commit it.
func TestXrayTrafficRunRecordsClientSpeedAtCollectionTime(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	job := NewXrayTrafficJob()
	if job.xrayService.IsXrayRunning() {
		t.Fatal("test requires a stopped Xray")
	}
	const email = "speed@example.test"
	collected := time.Now().Add(-time.Minute)
	job.pending = &xrayTrafficSample{id: "speed-1", collectedAt: collected, clients: []*xray.ClientTraffic{{Email: email}}}
	job.Run()
	job.pending = &xrayTrafficSample{
		id:          "speed-2",
		collectedAt: collected.Add(5 * time.Second),
		clients:     []*xray.ClientTraffic{{Email: email, Down: 5000}},
	}
	job.Run()

	history, ok := (&service.ServerService{}).GetClientSpeedHistory("1h")
	if !ok {
		t.Fatal("1h range rejected")
	}
	for _, s := range history.Series {
		if s.Email != email {
			continue
		}
		var got []float64
		for _, v := range s.Down {
			if v != nil {
				got = append(got, *v)
			}
		}
		if len(got) != 1 || got[0] != 1000 {
			t.Fatalf("sampled slots = %v, want one slot at 1000 B/s (5000 B over 5 s)", got)
		}
		return
	}
	t.Fatalf("no speed series recorded for %s", email)
}
