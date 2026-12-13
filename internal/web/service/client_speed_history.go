package service

import (
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// clientSpeedTiers is the rollup ladder of each client's download rate; each
// chart range reads the finest tier whose window covers it.
var clientSpeedTiers = []tierSpec{
	{resolution: 10, capacity: 360},  // 1h at 10s
	{resolution: 60, capacity: 1440}, // 24h at 1m
	{resolution: 720, capacity: 840}, // 7d at 12m
}

// clientSpeedMaxClients caps the store at ~2640 samples (~41 KiB) per client,
// about 4 MiB in total; past it the least recently active client is evicted.
const clientSpeedMaxClients = 100

const clientSpeedRetention = 7 * 24 * time.Hour

// clientSpeedRange is a chart window of count slots of step seconds. step is a
// multiple of the tier the range reads, so each tier bucket lands in one slot.
type clientSpeedRange struct {
	step  int64
	count int
}

var clientSpeedRanges = map[string]clientSpeedRange{
	"1h":  {step: 10, count: 360},
	"6h":  {step: 60, count: 360},
	"24h": {step: 300, count: 288},
	"7d":  {step: 1440, count: 420},
}

// ClientSpeedHistory lays every client's download rate on one grid: slot i
// starts at start+i*step, and the last slot is the one holding now.
type ClientSpeedHistory struct {
	Start  int64               `json:"start" example:"1735686010"`
	Step   int64               `json:"step" example:"10"`
	Count  int                 `json:"count" example:"360"`
	Series []ClientSpeedSeries `json:"series"`
}

// ClientSpeedSeries holds one client's mean bytes/s per slot, rounded. A slot
// no poll fell in (panel down, client not yet tracked) is null, not zero.
type ClientSpeedSeries struct {
	Email   string     `json:"email" example:"user1@example.com"`
	Comment string     `json:"comment,omitempty" example:"Alice's phone"`
	Down    []*float64 `json:"down" example:"[null,131072,0]"`
}

type clientSpeedTrack struct {
	*series
	lastActive int64
}

// clientSpeedHistory turns the traffic job's per-poll download deltas into
// rates. lastPoll is never persisted, so the first poll after a restart is skipped.
type clientSpeedHistory struct {
	mu         sync.Mutex
	maxClients int
	lastPoll   time.Time
	clients    map[string]*clientSpeedTrack
}

func newClientSpeedHistory(maxClients int) *clientSpeedHistory {
	return &clientSpeedHistory{maxClients: maxClients, clients: map[string]*clientSpeedTrack{}}
}

var clientSpeeds = newClientSpeedHistory(clientSpeedMaxClients)

// RecordClientSpeedSample feeds one committed traffic poll, collected at
// collectedAt, into the per-client download-speed history.
func RecordClientSpeedSample(collectedAt time.Time, traffics []*xray.ClientTraffic) {
	clientSpeeds.record(collectedAt, traffics)
}

// record divides each delta by the time since the previous poll, so a retried
// or delayed poll averages over its real gap instead of spiking. Buckets and
// slots take the plain mean of these rates: polls are evenly spaced 5s apart.
func (h *clientSpeedHistory) record(at time.Time, traffics []*xray.ClientTraffic) {
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.lastPoll
	h.lastPoll = at
	if prev.IsZero() || !at.After(prev) {
		return
	}
	elapsed := at.Sub(prev).Seconds()
	now := at.Unix()

	type newcomer struct {
		email string
		rate  float64
	}
	var newcomers []newcomer
	for _, ct := range traffics {
		if ct == nil || ct.Email == "" {
			continue
		}
		rate := float64(max(ct.Down, 0)) / elapsed
		track := h.clients[ct.Email]
		if track == nil {
			if rate > 0 {
				newcomers = append(newcomers, newcomer{ct.Email, rate})
			}
			continue
		}
		track.add(now, rate)
		if rate > 0 {
			track.lastActive = now
		}
	}

	cutoff := at.Add(-clientSpeedRetention).Unix()
	for email, track := range h.clients {
		if track.lastActive < cutoff {
			delete(h.clients, email)
		}
	}
	// Newcomers go last so a client already moving bytes this poll is never evicted for one.
	for _, n := range newcomers {
		if !h.makeRoom(now) {
			break
		}
		track := &clientSpeedTrack{series: newSeries(clientSpeedTiers), lastActive: now}
		track.add(now, n.rate)
		h.clients[n.email] = track
	}
}

func (h *clientSpeedHistory) makeRoom(now int64) bool {
	if len(h.clients) < h.maxClients {
		return true
	}
	victim, oldest := "", now
	for email, track := range h.clients {
		if track.lastActive < oldest {
			victim, oldest = email, track.lastActive
		}
	}
	if victim == "" {
		return false
	}
	delete(h.clients, victim)
	return true
}

// grid returns every client with a sample in the range's window, sorted by email.
func (h *clientSpeedHistory) grid(r clientSpeedRange, now int64) ClientSpeedHistory {
	start := (now/r.step)*r.step - int64(r.count-1)*r.step
	out := ClientSpeedHistory{Start: start, Step: r.step, Count: r.count, Series: []ClientSpeedSeries{}}
	span := r.step * int64(r.count)
	h.mu.Lock()
	raw := make(map[string][]MetricSample, len(h.clients))
	for email, track := range h.clients {
		raw[email] = track.pickTier(span).readSamples()
	}
	h.mu.Unlock()

	for email, samples := range raw {
		if down := slotMeans(samples, start, r.step, r.count); down != nil {
			out.Series = append(out.Series, ClientSpeedSeries{Email: email, Down: down})
		}
	}
	slices.SortFunc(out.Series, func(a, b ClientSpeedSeries) int { return strings.Compare(a.Email, b.Email) })
	return out
}

// slotMeans averages the tier buckets falling in each of count slots, leaving
// empty slots nil; it returns nil when the window holds no sample at all.
func slotMeans(samples []MetricSample, start, step int64, count int) []*float64 {
	sums := make([]float64, count)
	ns := make([]int, count)
	sampled := false
	for _, s := range samples {
		if s.T < start || s.T >= start+step*int64(count) {
			continue
		}
		i := (s.T - start) / step
		sums[i] += s.V
		ns[i]++
		sampled = true
	}
	if !sampled {
		return nil
	}
	down := make([]*float64, count)
	for i, n := range ns {
		if n > 0 {
			sums[i] = math.Round(sums[i] / float64(n))
			down[i] = &sums[i]
		}
	}
	return down
}

// GetClientSpeedHistory returns the per-client download speed over the named
// range ("1h", "6h", "24h" or "7d"); ok is false for any other name.
func (s *ServerService) GetClientSpeedHistory(rangeName string) (ClientSpeedHistory, bool) {
	r, ok := clientSpeedRanges[rangeName]
	if !ok {
		return ClientSpeedHistory{}, false
	}
	history := clientSpeeds.grid(r, time.Now().Unix())
	if err := attachClientComments(history.Series); err != nil {
		logger.Warning("client speed history: load client comments failed:", err)
	}
	return history, true
}

// attachClientComments reads each client's comment at request time, so an
// edited comment shows on the next refresh; the store keeps only emails.
func attachClientComments(series []ClientSpeedSeries) error {
	if len(series) == 0 {
		return nil
	}
	emails := make([]string, len(series))
	for i, s := range series {
		emails[i] = s.Email
	}
	var rows []model.ClientRecord
	err := database.GetDB().Model(&model.ClientRecord{}).
		Select("email", "comment").
		Where("email IN ? AND comment <> ''", emails).
		Find(&rows).Error
	if err != nil {
		return err
	}
	comments := make(map[string]string, len(rows))
	for _, r := range rows {
		comments[r.Email] = r.Comment
	}
	for i := range series {
		series[i].Comment = comments[series[i].Email]
	}
	return nil
}
