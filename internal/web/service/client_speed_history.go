package service

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// clientSpeedTiers is the rollup ladder of each client's download rate. 1m
// buckets serve the 1h and 6h views, 12m buckets the 24h and 7d ones.
var clientSpeedTiers = []tierSpec{
	{resolution: 60, capacity: 360},  // 6h at 1m
	{resolution: 720, capacity: 840}, // 7d at 12m
}

// clientSpeedMaxClients caps the store at ~1200 samples (~19 KiB) per client,
// about 2 MiB in total; past it the least recently active client is evicted.
const clientSpeedMaxClients = 100

const clientSpeedRetention = 7 * 24 * time.Hour

// ClientSpeedPoint is one bucket of a client's mean download rate in bytes/s.
type ClientSpeedPoint struct {
	T    int64   `json:"t" example:"1735689600"`
	Down float64 `json:"down" example:"131072"`
}

// ClientSpeedSeries is one client's download-speed curve on the overview.
type ClientSpeedSeries struct {
	Email  string             `json:"email" example:"user1@example.com"`
	Points []ClientSpeedPoint `json:"points"`
}

type clientSpeedTrack struct {
	*series
	lastActive int64
}

// clientSpeedHistory turns the traffic job's per-poll download deltas into
// rates. It is in-memory only, so a panel restart starts it empty.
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
// or delayed poll averages over its real gap instead of spiking.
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

// aggregate returns, per client with samples in the window, up to maxPoints
// mean rates of bucketSeconds each, sorted by email.
func (h *clientSpeedHistory) aggregate(bucketSeconds int, maxPoints int, now int64) []ClientSpeedSeries {
	out := []ClientSpeedSeries{}
	if bucketSeconds <= 0 || maxPoints <= 0 {
		return out
	}
	span := int64(bucketSeconds) * int64(maxPoints)
	h.mu.Lock()
	raw := make(map[string][]MetricSample, len(h.clients))
	for email, track := range h.clients {
		raw[email] = track.pickTier(span).readSamples()
	}
	h.mu.Unlock()

	for email, samples := range raw {
		means := bucketMeans(samples, bucketSeconds, maxPoints, now)
		if len(means) == 0 {
			continue
		}
		points := make([]ClientSpeedPoint, len(means))
		for i, m := range means {
			points[i] = ClientSpeedPoint{T: m.T, Down: m.V}
		}
		out = append(out, ClientSpeedSeries{Email: email, Points: points})
	}
	slices.SortFunc(out, func(a, b ClientSpeedSeries) int { return strings.Compare(a.Email, b.Email) })
	return out
}

// AggregateClientSpeedHistory returns each recently active client's download
// speed over the last bucketSeconds*maxPoints seconds.
func (s *ServerService) AggregateClientSpeedHistory(bucketSeconds int, maxPoints int) []ClientSpeedSeries {
	return clientSpeeds.aggregate(bucketSeconds, maxPoints, time.Now().Unix())
}
