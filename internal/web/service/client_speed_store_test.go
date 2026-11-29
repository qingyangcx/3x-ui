package service

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func writeSpeedStore(t *testing.T, path string, v any) {
	t.Helper()
	if err := writeGobAtomic(path, v); err != nil {
		t.Fatal(err)
	}
}

// pollSpeeds records a 5s poll at every step of [from, to], each carrying the
// same email, bytes-per-poll pairs.
func pollSpeeds(h *clientSpeedHistory, from, to time.Time, pairs ...any) {
	for at := from; !at.After(to); at = at.Add(5 * time.Second) {
		h.record(at, downs(pairs...))
	}
}

func TestClientSpeedStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client_speed.gob")
	h := newClientSpeedHistory(10)
	h.record(speedT0, nil)
	// 2h7s so every tier, including the 12m one, has closed buckets and an open one.
	pollSpeeds(h, speedT0.Add(5*time.Second), speedT0.Add(2*time.Hour+7*time.Second), "a", 5000, "b", 2500)
	stop := speedT0.Add(2*time.Hour + 7*time.Second)
	if err := h.save(path); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("store mode = %v, want 0600: it lists client emails", perm)
		}
	}

	restored := newClientSpeedHistory(10)
	restored.load(path, stop)
	for name := range clientSpeedRanges {
		want, got := speedGrid(t, h, name, stop), speedGrid(t, restored, name, stop)
		for _, email := range []string{"a", "b"} {
			assertSlots(t, speedSlots(t, got, email), speedSlots(t, want, email))
		}
	}
}

// The panel was down for ten minutes: those slots must stay gaps, and the first
// poll after the restart, whose delta spans the downtime, must not spike.
func TestClientSpeedStoreRestartLeavesAGapWithoutASpike(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client_speed.gob")
	h := newClientSpeedHistory(10)
	h.record(speedT0, nil)
	pollSpeeds(h, speedT0.Add(5*time.Second), speedT0.Add(5*time.Minute-5*time.Second), "a", 5000)
	if err := h.save(path); err != nil {
		t.Fatal(err)
	}

	back := speedT0.Add(15 * time.Minute)
	restored := newClientSpeedHistory(10)
	restored.load(path, back)
	restored.record(back, downs("a", 10_000_000))
	pollSpeeds(restored, back.Add(5*time.Second), back.Add(2*time.Minute-5*time.Second), "a", 5000)

	slots := speedSlots(t, speedGrid(t, restored, "6h", back.Add(2*time.Minute-5*time.Second)), "a")
	want := append(append(repeatSlot("1000", 5), repeatSlot("-", 10)...), "1000", "1000")
	assertSlots(t, slots[len(slots)-17:], want)
}

func TestClientSpeedStoreUnreadableFilesStartEmpty(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
	}{
		{"missing file", func(*testing.T, string) {}},
		{"corrupt file", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("not a gob stream"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"other store version", func(t *testing.T, path string) {
			writeSpeedStore(t, path, persistedClientSpeeds{
				Version: clientSpeedStoreVersion + 1,
				Clients: map[string]persistedClientSpeed{"a": {LastActive: speedT0.Unix()}},
			})
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "client_speed.gob")
			tc.write(t, path)
			h := newClientSpeedHistory(10)
			h.load(path, speedT0.Add(time.Minute))
			if len(h.clients) != 0 {
				t.Fatalf("clients = %v, want an empty store", h.clients)
			}
			h.record(speedT0.Add(time.Minute), nil)
			h.record(speedT0.Add(time.Minute+5*time.Second), downs("a", 5000))
			if h.clients["a"] == nil {
				t.Fatal("store does not record after a failed restore")
			}
		})
	}
}

func TestClientSpeedStoreRestoreTrimsToRetentionAndCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client_speed.gob")
	h := newClientSpeedHistory(10)
	h.record(speedT0, nil)
	h.record(speedT0.Add(5*time.Second), downs("stale", 5000))
	// Every poll stays inside stale's retention, so only the restore can drop it.
	resume := speedT0.Add(clientSpeedRetention - 3*time.Hour)
	h.record(resume, nil)
	pollSpeeds(h, resume.Add(5*time.Second), resume.Add(2*time.Hour), "old", 5000, "mid", 5000, "new", 5000)
	h.record(resume.Add(2*time.Hour+5*time.Second), downs("new", 5000, "mid", 5000))
	h.record(resume.Add(2*time.Hour+10*time.Second), downs("new", 5000))
	if err := h.save(path); err != nil {
		t.Fatal(err)
	}

	now := resume.Add(4 * time.Hour)
	roomy := newClientSpeedHistory(10)
	roomy.load(path, now)
	if _, ok := roomy.clients["stale"]; ok || len(roomy.clients) != 3 {
		t.Fatalf("clients = %v, want old, mid and new: stale is past the retention", roomy.clients)
	}
	restored := newClientSpeedHistory(2)
	restored.load(path, now)
	if len(restored.clients) != 2 || restored.clients["new"] == nil || restored.clients["mid"] == nil {
		t.Fatalf("clients = %v, want new and mid: old is the least recently active", restored.clients)
	}
	tiers := restored.clients["new"].tiers
	if len(tiers[0].samples) != 0 || tiers[0].openCount != 0 {
		t.Fatalf("10s tier kept %d samples (open %d) last written 2h ago, past its 1h window", len(tiers[0].samples), tiers[0].openCount)
	}
	if n := len(tiers[1].samples); n != 2*60 {
		t.Fatalf("1m tier kept %d samples, want the 120 minutes still inside its 24h window", n)
	}
}

func TestClientSpeedStoreTierLadderChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client_speed.gob")
	at := speedT0.Unix()
	writeSpeedStore(t, path, persistedClientSpeeds{
		Version: clientSpeedStoreVersion,
		Clients: map[string]persistedClientSpeed{"a": {LastActive: at, Tiers: []persistedClientTier{
			{Resolution: 30, Samples: []MetricSample{{T: at, V: 111}}},
			{Resolution: 60, Samples: []MetricSample{{T: at - 60, V: 222}}, OpenStart: at, OpenSum: 666, OpenCount: 2},
		}}},
	})
	h := newClientSpeedHistory(10)
	h.load(path, speedT0.Add(30*time.Second))
	slots := speedSlots(t, speedGrid(t, h, "6h", speedT0.Add(30*time.Second)), "a")
	assertSlots(t, slots[len(slots)-3:], []string{"-", "222", "333"})
	for _, tb := range h.clients["a"].tiers {
		if tb.resolution != 60 && (len(tb.samples) > 0 || tb.openCount > 0) {
			t.Fatalf("tier %ds = %+v, want it empty: the file has no layer of that resolution", tb.resolution, tb)
		}
	}
}
