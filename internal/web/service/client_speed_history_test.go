package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// t0 sits on a 24m boundary so every tier and every range's slots start aligned.
var speedT0 = time.Unix(1_735_689_600, 0)

func downs(pairs ...any) []*xray.ClientTraffic {
	out := make([]*xray.ClientTraffic, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, &xray.ClientTraffic{Email: pairs[i].(string), Down: int64(pairs[i+1].(int))})
	}
	return out
}

// speedSlots renders a client's slots as strings so a gap ("-") can never
// compare equal to a zero ("0").
func speedSlots(t *testing.T, got ClientSpeedHistory, email string) []string {
	t.Helper()
	for _, s := range got.Series {
		if s.Email != email {
			continue
		}
		out := make([]string, len(s.Down))
		for i, v := range s.Down {
			out[i] = "-"
			if v != nil {
				out[i] = fmt.Sprint(*v)
			}
		}
		return out
	}
	t.Fatalf("no series for %q in %+v", email, got.Series)
	return nil
}

func speedGrid(t *testing.T, h *clientSpeedHistory, rangeName string, now time.Time) ClientSpeedHistory {
	t.Helper()
	r, ok := clientSpeedRanges[rangeName]
	if !ok {
		t.Fatalf("unknown range %q", rangeName)
	}
	return h.grid(r, now.Unix())
}

func repeatSlot(v string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func assertSlots(t *testing.T, got, want []string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("slots =\n%v\nwant\n%v", got, want)
	}
}

func TestClientSpeedHistoryRate(t *testing.T) {
	tests := []struct {
		name  string
		polls []time.Duration
		down  []int
		want  []string
	}{
		{
			name:  "delta over the poll interval",
			polls: []time.Duration{0, 5 * time.Second},
			down:  []int{999_999, 5000},
			want:  []string{"-", "-", "1000"},
		},
		{
			// A commit retried after the core stalled spreads its bytes over the real gap.
			name:  "long gap averages instead of spiking",
			polls: []time.Duration{0, 50 * time.Second},
			down:  []int{0, 5000},
			want:  []string{"-", "-", "100"},
		},
		{
			name:  "negative delta clamps to zero",
			polls: []time.Duration{0, 5 * time.Second, 10 * time.Second},
			down:  []int{0, 5000, -7000},
			want:  []string{"-", "1000", "0"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newClientSpeedHistory(10)
			for i, d := range tc.polls {
				h.record(speedT0.Add(d), downs("a", tc.down[i]))
			}
			last := speedT0.Add(tc.polls[len(tc.polls)-1])
			slots := speedSlots(t, speedGrid(t, h, "1h", last), "a")
			assertSlots(t, slots[len(slots)-3:], tc.want)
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

// Two minutes after a restart each coarse range held one partial bucket, which
// the chart drew as nothing; every range must lay it in the window's last slot.
func TestClientSpeedHistoryEveryRangeShowsTheFirstMinutesAfterStart(t *testing.T) {
	now := speedT0.Add(7 * time.Second)
	begin := now.Add(-2 * time.Minute)
	h := newClientSpeedHistory(10)
	h.record(begin, nil)
	for at := begin.Add(5 * time.Second); !at.After(now); at = at.Add(5 * time.Second) {
		late := 0
		if at.Sub(begin) > time.Minute {
			late = 10_000
		}
		h.record(at, downs("a", 5000, "b", late))
	}

	tests := []struct {
		rangeName string
		window    time.Duration
		wantA     []string // the newest slots; every older one must be a gap
		wantB     []string
	}{
		{"1h", time.Hour, repeatSlot("1000", 12), repeatSlot("2000", 6)},
		{"6h", 6 * time.Hour, []string{"1000", "1000", "1000"}, []string{"2000", "2000"}},
		{"24h", 24 * time.Hour, []string{"1000", "1000"}, []string{"2000", "2000"}},
		{"7d", 7 * 24 * time.Hour, []string{"1000", "1000"}, []string{"2000", "2000"}},
	}
	for _, tc := range tests {
		t.Run(tc.rangeName, func(t *testing.T) {
			got := speedGrid(t, h, tc.rangeName, now)
			lastSlot := got.Start + int64(got.Count-1)*got.Step
			if lastSlot > now.Unix() || now.Unix() >= lastSlot+got.Step {
				t.Fatalf("last slot [%d,+%d) does not hold now %d", lastSlot, got.Step, now.Unix())
			}
			if span := time.Duration(int64(got.Count)*got.Step) * time.Second; span < tc.window || span > tc.window+time.Duration(got.Step)*time.Second {
				t.Fatalf("grid spans %v, want the %v window", span, tc.window)
			}
			for _, s := range got.Series {
				if len(s.Down) != got.Count {
					t.Fatalf("%s has %d slots, want count %d", s.Email, len(s.Down), got.Count)
				}
			}
			for email, want := range map[string][]string{"a": tc.wantA, "b": tc.wantB} {
				wantAll := append(repeatSlot("-", got.Count-len(want)), want...)
				assertSlots(t, speedSlots(t, got, email), wantAll)
			}
		})
	}
}

func TestClientSpeedHistoryDownsamplesEachRange(t *testing.T) {
	h := newClientSpeedHistory(10)
	h.record(speedT0.Add(-5*time.Second), nil)
	// One hour of 5s polls: minute m downloads at (m+1) KiB/s.
	for i := range 720 {
		minute := i / 12
		h.record(speedT0.Add(time.Duration(i*5)*time.Second), downs("a", 5*1024*(minute+1)))
	}
	now := speedT0.Add(3595 * time.Second)
	kib := func(v float64) string { return fmt.Sprint(v * 1024) }

	var hour []string
	for slot := range 360 {
		hour = append(hour, kib(float64(slot/6+1)))
	}
	assertSlots(t, speedSlots(t, speedGrid(t, h, "1h", now), "a"), hour)

	sixHours := repeatSlot("-", 300)
	for m := range 60 {
		sixHours = append(sixHours, kib(float64(m+1)))
	}
	assertSlots(t, speedSlots(t, speedGrid(t, h, "6h", now), "a"), sixHours)

	// A 5m slot averages minutes 5k..5k+4 of the 1m tier.
	day := repeatSlot("-", 288-12)
	for k := range 12 {
		day = append(day, kib(float64(5*k+3)))
	}
	assertSlots(t, speedSlots(t, speedGrid(t, h, "24h", now), "a"), day)

	// A 24m slot averages two 12m tier buckets: minutes 0-11 and 12-23 mean 12.5 KiB/s.
	week := append(repeatSlot("-", 420-3), kib(12.5), kib(36.5), kib(54.5))
	assertSlots(t, speedSlots(t, speedGrid(t, h, "7d", now), "a"), week)
}

func TestClientSpeedHistoryResponseIsSortedAndScopedToTheWindow(t *testing.T) {
	h := newClientSpeedHistory(10)
	h.record(speedT0, nil)
	h.record(speedT0.Add(5*time.Second), downs("sony-tv", 500, "windows-nanjing", 500))
	h.record(speedT0.Add(2*time.Hour), downs("windows-nanjing", 500))

	got := speedGrid(t, h, "1h", speedT0.Add(2*time.Hour))
	if len(got.Series) != 1 || got.Series[0].Email != "windows-nanjing" {
		t.Fatalf("1h window two hours later = %+v, want only windows-nanjing", got.Series)
	}
	got = speedGrid(t, h, "6h", speedT0.Add(2*time.Hour))
	if len(got.Series) != 2 || got.Series[0].Email != "sony-tv" || got.Series[1].Email != "windows-nanjing" {
		t.Fatalf("6h window = %+v, want sony-tv then windows-nanjing", got.Series)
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

	t.Run("tracked clients keep a zero line once idle, a gap before they appear", func(t *testing.T) {
		h := newClientSpeedHistory(10)
		h.record(speedT0, nil)
		h.record(speedT0.Add(60*time.Second), downs("a", 6000))
		h.record(speedT0.Add(120*time.Second), downs("a", 0))
		slots := speedSlots(t, speedGrid(t, h, "6h", speedT0.Add(120*time.Second)), "a")
		assertSlots(t, slots[len(slots)-4:], []string{"-", "-", "100", "0"})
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

// The chart legend showed only emails, so nobody could tell whose line it was.
func TestClientSpeedHistoryCarriesEachClientsComment(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	for _, rec := range []model.ClientRecord{
		{Email: "251365625@qq.com", Comment: "Alice phone"},
		{Email: "sony-tv"},
	} {
		if err := db.Create(&rec).Error; err != nil {
			t.Fatalf("create client %q: %v", rec.Email, err)
		}
	}

	h := newClientSpeedHistory(10)
	h.record(speedT0, nil)
	h.record(speedT0.Add(5*time.Second), downs("251365625@qq.com", 500, "sony-tv", 500, "deleted", 500))
	got := speedGrid(t, h, "1h", speedT0.Add(5*time.Second))
	if err := attachClientComments(got.Series); err != nil {
		t.Fatalf("attachClientComments: %v", err)
	}

	comments := map[string]string{}
	for _, s := range got.Series {
		comments[s.Email] = s.Comment
	}
	want := map[string]string{"251365625@qq.com": "Alice phone", "sony-tv": "", "deleted": ""}
	if fmt.Sprint(comments) != fmt.Sprint(want) {
		t.Fatalf("comments = %v, want %v", comments, want)
	}
}
