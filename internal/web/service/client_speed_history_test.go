package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// t0 sits on a 12m boundary so every tier and requested bucket starts aligned.
var speedT0 = time.Unix(1_735_689_600, 0)

func downs(pairs ...any) []*xray.ClientTraffic {
	out := make([]*xray.ClientTraffic, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, &xray.ClientTraffic{Email: pairs[i].(string), Down: int64(pairs[i+1].(int))})
	}
	return out
}

func speedPoints(t *testing.T, got []ClientSpeedSeries, email string) []ClientSpeedPoint {
	t.Helper()
	for _, s := range got {
		if s.Email == email {
			return s.Points
		}
	}
	t.Fatalf("no series for %q in %+v", email, got)
	return nil
}

func TestClientSpeedHistoryRate(t *testing.T) {
	tests := []struct {
		name   string
		polls  []time.Duration
		down   []int
		wantT  int64
		wantBs float64
	}{
		{
			name:   "delta over the poll interval",
			polls:  []time.Duration{0, 5 * time.Second},
			down:   []int{999_999, 5000},
			wantT:  speedT0.Unix() + 5,
			wantBs: 1000,
		},
		{
			// A commit retried after the core stalled spreads its bytes over the real gap.
			name:   "long gap averages instead of spiking",
			polls:  []time.Duration{0, 50 * time.Second},
			down:   []int{0, 5000},
			wantT:  speedT0.Unix() + 50,
			wantBs: 100,
		},
		{
			name:   "negative delta clamps to zero",
			polls:  []time.Duration{0, 5 * time.Second, 10 * time.Second},
			down:   []int{0, 5000, -7000},
			wantT:  speedT0.Unix() + 5,
			wantBs: 500,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newClientSpeedHistory(10)
			for i, d := range tc.polls {
				h.record(speedT0.Add(d), downs("a", tc.down[i]))
			}
			raw := h.clients["a"].tiers[0].readSamples()
			if len(raw) != 1 || raw[0].T != speedT0.Unix() {
				t.Fatalf("1m tier = %+v, want one bucket at %d", raw, speedT0.Unix())
			}
			got := h.aggregate(2, 60, tc.wantT)
			pts := speedPoints(t, got, "a")
			if pts[0].Down != tc.wantBs {
				t.Fatalf("first point = %+v, want down %v", pts[0], tc.wantBs)
			}
		})
	}
}

func TestClientSpeedHistoryFirstPollAndRepeatedTimestampRecordNothing(t *testing.T) {
	h := newClientSpeedHistory(10)
	h.record(speedT0, downs("a", 5000))
	if len(h.clients) != 0 {
		t.Fatalf("first poll after start created %d series; it has no interval to divide by", len(h.clients))
	}
	h.record(speedT0, downs("a", 5000))
	if len(h.clients) != 0 {
		t.Fatalf("a repeated timestamp created a series (zero-length interval)")
	}
	h.record(speedT0.Add(-time.Second), downs("a", 5000))
	if len(h.clients) != 0 {
		t.Fatalf("a clock step backwards created a series")
	}
}

func TestClientSpeedHistoryDownsamplesToRequestedBuckets(t *testing.T) {
	h := newClientSpeedHistory(10)
	h.record(speedT0.Add(-5*time.Second), nil)
	// One hour of 5s polls: minute m downloads at (m+1) KiB/s.
	for i := range 720 {
		minute := i / 12
		h.record(speedT0.Add(time.Duration(i*5)*time.Second), downs("a", 5*1024*(minute+1)))
	}
	now := speedT0.Unix() + 3600

	hour := speedPoints(t, h.aggregate(60, 60, now), "a")
	if len(hour) != 60 {
		t.Fatalf("1h view has %d points, want 60", len(hour))
	}
	for m, p := range hour {
		if want := float64(1024 * (m + 1)); p.Down != want || p.T != speedT0.Unix()+int64(m*60) {
			t.Fatalf("1h point %d = %+v, want t=%d down=%v", m, p, speedT0.Unix()+int64(m*60), want)
		}
	}

	day := speedPoints(t, h.aggregate(1440, 60, now), "a")
	if len(day) != 3 {
		t.Fatalf("24h view over one hour of data has %d points, want 3 (24m buckets): %+v", len(day), day)
	}
	// Bucket 0 covers minutes 0..23 (the 12m tier holds 0-11 and 12-23): mean rate 12.5 KiB/s.
	if want := 12.5 * 1024; day[0].Down != want || day[0].T != speedT0.Unix() {
		t.Fatalf("24h first bucket = %+v, want t=%d down=%v", day[0], speedT0.Unix(), want)
	}
}

func TestClientSpeedHistoryResponseIsSortedAndScopedToTheWindow(t *testing.T) {
	h := newClientSpeedHistory(10)
	h.record(speedT0, nil)
	h.record(speedT0.Add(5*time.Second), downs("sony-tv", 500, "windows-nanjing", 500))
	h.record(speedT0.Add(2*time.Hour), downs("windows-nanjing", 500))

	got := h.aggregate(60, 60, speedT0.Unix()+2*3600)
	if len(got) != 1 || got[0].Email != "windows-nanjing" {
		t.Fatalf("1h window two hours later = %+v, want only windows-nanjing", got)
	}
	got = h.aggregate(360, 60, speedT0.Unix()+2*3600)
	if len(got) != 2 || got[0].Email != "sony-tv" || got[1].Email != "windows-nanjing" {
		t.Fatalf("6h window = %+v, want sony-tv then windows-nanjing", got)
	}
}

func TestClientSpeedHistoryBounds(t *testing.T) {
	t.Run("idle clients are never admitted", func(t *testing.T) {
		h := newClientSpeedHistory(10)
		h.record(speedT0, nil)
		h.record(speedT0.Add(5*time.Second), downs("idle", 0, "busy", 10))
		if _, ok := h.clients["idle"]; ok || len(h.clients) != 1 {
			t.Fatalf("clients = %v, want only busy", h.clients)
		}
	})

	t.Run("tracked clients keep a zero line once idle", func(t *testing.T) {
		h := newClientSpeedHistory(10)
		h.record(speedT0, nil)
		h.record(speedT0.Add(60*time.Second), downs("a", 6000))
		h.record(speedT0.Add(120*time.Second), downs("a", 0))
		pts := speedPoints(t, h.aggregate(60, 60, speedT0.Unix()+120), "a")
		if len(pts) != 2 || pts[0].Down != 100 || pts[1].Down != 0 {
			t.Fatalf("points = %+v, want 100 B/s then 0", pts)
		}
	})

	t.Run("full store evicts the least recently active client", func(t *testing.T) {
		h := newClientSpeedHistory(4)
		h.record(speedT0, nil)
		for i, email := range []string{"c2", "c0", "c3", "c1"} {
			h.record(speedT0.Add(time.Duration(i+1)*time.Second), downs(email, 10))
		}
		h.record(speedT0.Add(10*time.Second), downs("fresh", 10))
		if _, ok := h.clients["c2"]; ok || len(h.clients) != 4 || h.clients["fresh"] == nil {
			t.Fatalf("clients = %v, want c2 (oldest activity) replaced by fresh", h.clients)
		}
	})

	t.Run("clients active this poll are not evicted for a newcomer", func(t *testing.T) {
		h := newClientSpeedHistory(2)
		h.record(speedT0, nil)
		h.record(speedT0.Add(5*time.Second), downs("a", 10, "b", 10))
		h.record(speedT0.Add(10*time.Second), downs("c", 10, "a", 10, "b", 10))
		if _, ok := h.clients["c"]; ok || len(h.clients) != 2 {
			t.Fatalf("clients = %v, want a and b kept", h.clients)
		}
	})

	t.Run("a client idle for the whole retention is dropped", func(t *testing.T) {
		h := newClientSpeedHistory(10)
		h.record(speedT0, nil)
		h.record(speedT0.Add(5*time.Second), downs("gone", 10, "busy", 10))
		later := speedT0.Add(5*time.Second + clientSpeedRetention + time.Second)
		h.record(later, downs("gone", 0, "busy", 10))
		if _, ok := h.clients["gone"]; ok || h.clients["busy"] == nil {
			t.Fatalf("clients = %v, want gone dropped and busy kept", h.clients)
		}
	})

	t.Run("tier rings stay at capacity", func(t *testing.T) {
		h := newClientSpeedHistory(1)
		h.record(speedT0, nil)
		step := 6 * time.Minute
		for i := 1; i <= 3000; i++ {
			h.record(speedT0.Add(time.Duration(i)*step), downs("a", 1))
		}
		for _, tb := range h.clients["a"].tiers {
			if len(tb.samples) != tb.capacity {
				t.Fatalf("tier %ds holds %d samples, want its capacity %d", tb.resolution, len(tb.samples), tb.capacity)
			}
		}
	})
}
