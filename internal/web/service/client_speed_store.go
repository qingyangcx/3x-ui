package service

import (
	"cmp"
	"encoding/gob"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const clientSpeedStoreVersion = 1

// persistedClientSpeeds is the on-disk client speed store. Tiers match back by
// resolution, so a changed ladder drops the layers it lost instead of failing.
type persistedClientSpeeds struct {
	Version int
	Clients map[string]persistedClientSpeed
}

type persistedClientSpeed struct {
	LastActive int64
	Tiers      []persistedClientTier
}

// persistedClientTier keeps the open bucket too, so a restart inside a 12m
// bucket resumes it instead of losing up to 12 minutes of the 7d view.
type persistedClientTier struct {
	Resolution int
	Samples    []MetricSample
	OpenStart  int64
	OpenSum    float64
	OpenCount  int
}

// clientSpeedStorePath holds ~45 KiB per tracked client with full tiers, so at
// most ~4.3 MiB at the 100-client cap.
func clientSpeedStorePath() string {
	return filepath.Join(config.GetDBFolderPath(), "client_speed.gob")
}

// PersistClientSpeeds writes the per-client speed history next to the database.
// Called on the same 1m timer and shutdown hook as PersistSystemMetrics.
func PersistClientSpeeds() error {
	return clientSpeeds.save(clientSpeedStorePath())
}

// RestoreClientSpeeds loads the per-client speed history on startup; a missing,
// unreadable or other-version file leaves the store empty.
func RestoreClientSpeeds() {
	clientSpeeds.load(clientSpeedStorePath(), time.Now())
}

func (h *clientSpeedHistory) save(path string) error {
	return writeGobAtomic(path, h.snapshot())
}

func (h *clientSpeedHistory) snapshot() persistedClientSpeeds {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := persistedClientSpeeds{Version: clientSpeedStoreVersion, Clients: make(map[string]persistedClientSpeed, len(h.clients))}
	for email, track := range h.clients {
		tiers := make([]persistedClientTier, len(track.tiers))
		for i, tb := range track.tiers {
			tiers[i] = persistedClientTier{
				Resolution: tb.resolution,
				Samples:    slices.Clone(tb.samples),
				OpenStart:  tb.openStart,
				OpenSum:    tb.openSum,
				OpenCount:  tb.openCount,
			}
		}
		out.Clients[email] = persistedClientSpeed{LastActive: track.lastActive, Tiers: tiers}
	}
	return out
}

func (h *clientSpeedHistory) load(path string, now time.Time) {
	f, err := os.Open(path)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.Warning("restore client speeds failed:", err)
		}
		return
	}
	defer f.Close()
	var data persistedClientSpeeds
	if err := gob.NewDecoder(f).Decode(&data); err != nil {
		logger.Warning("decode client speeds failed, starting empty:", err)
		return
	}
	if data.Version != clientSpeedStoreVersion {
		logger.Warningf("client speed store version %d is not %d, starting empty", data.Version, clientSpeedStoreVersion)
		return
	}
	h.restore(data, now.Unix())
}

// restore keeps the maxClients most recently active clients within the
// retention, and of each tier only what its window still covers at now.
func (h *clientSpeedHistory) restore(data persistedClientSpeeds, now int64) {
	cutoff := now - int64(clientSpeedRetention/time.Second)
	emails := make([]string, 0, len(data.Clients))
	for email, pc := range data.Clients {
		if email != "" && pc.LastActive >= cutoff {
			emails = append(emails, email)
		}
	}
	slices.SortFunc(emails, func(a, b string) int {
		return cmp.Or(cmp.Compare(data.Clients[b].LastActive, data.Clients[a].LastActive), cmp.Compare(a, b))
	})
	if len(emails) > h.maxClients {
		emails = emails[:h.maxClients]
	}

	clients := make(map[string]*clientSpeedTrack, len(emails))
	for _, email := range emails {
		pc := data.Clients[email]
		track := &clientSpeedTrack{series: newSeries(clientSpeedTiers), lastActive: pc.LastActive}
		for _, pt := range pc.Tiers {
			if i := slices.IndexFunc(track.tiers, func(tb *tierBuf) bool { return tb.resolution == pt.Resolution }); i >= 0 {
				track.tiers[i].restoreWindow(pt, now)
			}
		}
		clients[email] = track
	}
	h.mu.Lock()
	h.clients = clients
	h.mu.Unlock()
}

func (tb *tierBuf) restoreWindow(pt persistedClientTier, now int64) {
	keepFrom := now - int64(tb.resolution)*int64(tb.capacity)
	samples := pt.Samples
	if i := slices.IndexFunc(samples, func(s MetricSample) bool { return s.T >= keepFrom }); i >= 0 {
		samples = samples[i:]
	} else {
		samples = nil
	}
	if len(samples) > tb.capacity {
		samples = samples[len(samples)-tb.capacity:]
	}
	tb.samples = samples
	if pt.OpenCount > 0 && pt.OpenStart >= keepFrom {
		tb.open, tb.openStart, tb.openSum, tb.openCount = true, pt.OpenStart, pt.OpenSum, pt.OpenCount
	}
}
