package sim

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/noobyanjunhao/dispatch/services/netsim/internal/geo"
)

// Link is the live state of one simulated communication link.
type Link struct {
	key          linkKey
	Kind         LinkKind
	DistanceKm   float64
	LatencyMs    float64
	CapacityMbps float64
	LossRate     float64
	Delivered    int64
	Dropped      int64
}

type Stats struct {
	Tick             int64   `json:"tick"`
	SimTimeS         float64 `json:"simTimeS"`
	Nodes            int     `json:"nodes"`
	ActiveLinks      int     `json:"activeLinks"`
	ISLLinks         int     `json:"islLinks"`
	GroundLinks      int     `json:"groundLinks"`
	LinksUp          int     `json:"linksUp"`
	LinksDown        int     `json:"linksDown"`
	PacketsSent      int64   `json:"packetsSent"`
	PacketsDelivered int64   `json:"packetsDelivered"`
	PacketsDropped   int64   `json:"packetsDropped"`
	MeanLatencyMs    float64 `json:"meanLatencyMs"`
	TickComputeMs    float64 `json:"tickComputeMs"`
}

type LinkEvent struct {
	A  string `json:"a"`
	B  string `json:"b"`
	Up bool   `json:"up"`
}

// Tick is what subscribers (WebSocket and gRPC streams) receive after every step.
type Tick struct {
	ScenarioID      string      `json:"scenarioId"`
	Stats           Stats       `json:"stats"`
	Events          []LinkEvent `json:"events"`
	EventsTruncated int         `json:"eventsTruncated"`
}

type LinkView struct {
	A            string  `json:"a"`
	B            string  `json:"b"`
	Kind         string  `json:"kind"`
	DistanceKm   float64 `json:"distanceKm"`
	LatencyMs    float64 `json:"latencyMs"`
	CapacityMbps float64 `json:"capacityMbps"`
	LossRate     float64 `json:"lossRate"`
	Delivered    int64   `json:"delivered"`
	Dropped      int64   `json:"dropped"`
}

const maxEventsPerTick = 500

// Scenario owns the node set, link table and the tick loop.
type Scenario struct {
	ID        string
	Config    Config
	CreatedAt time.Time

	src     PositionSource
	nodes   []Node
	nSat    int
	workers int
	rngs    []*rand.Rand

	mu     sync.RWMutex // guards links, stats, state
	links  map[linkKey]*Link
	stats  Stats
	state  string
	tick   int64
	hub    *Hub
	cancel context.CancelFunc
	done   chan struct{}
}

func newScenario(ctx context.Context, id string, cfg Config, orbitAPIURL string) (*Scenario, error) {
	var (
		src  PositionSource
		sats []Node
	)
	switch cfg.Source {
	case SourceSynthetic:
		src, sats = newWalker(cfg)
	case SourceOrbitAPI:
		s, n, err := newOrbitAPISource(ctx, orbitAPIURL, cfg.Satellites)
		if err != nil {
			return nil, err
		}
		src, sats = s, n
	}
	nodes := append(sats, groundStations(cfg.GroundStations)...)
	workers := runtime.GOMAXPROCS(0)
	rngs := make([]*rand.Rand, workers)
	for w := range rngs {
		rngs[w] = rand.New(rand.NewPCG(uint64(cfg.Seed), uint64(w)))
	}
	s := &Scenario{
		ID: id, Config: cfg, CreatedAt: time.Now().UTC(),
		src: src, nodes: nodes, nSat: len(sats), workers: workers, rngs: rngs,
		links: make(map[linkKey]*Link), state: "created", hub: NewHub(), done: make(chan struct{}),
	}
	return s, nil
}

// Step advances the simulation by one tick and returns what subscribers are sent.
func (s *Scenario) Step(ctx context.Context) Tick {
	start := time.Now()
	s.tick++
	simT := float64(s.tick) * float64(s.Config.TickMs) / 1000 * s.Config.TimeScale
	if err := s.src.Update(ctx, simT, s.nodes[:s.nSat]); err != nil {
		slog.Warn("position update failed; keeping previous positions", "scenario", s.ID, "err", err)
	}

	cands := computeTopology(s.nodes, s.nSat, s.Config)

	// Diff against the previous link table; links that persist keep their counters.
	s.mu.Lock()
	next := make(map[linkKey]*Link, len(cands))
	var events []LinkEvent
	truncated, up, down := 0, 0, 0
	addEvent := func(k linkKey, isUp bool) {
		if len(events) < maxEventsPerTick {
			events = append(events, LinkEvent{A: s.nodes[k.a].ID, B: s.nodes[k.b].ID, Up: isUp})
		} else {
			truncated++
		}
	}
	for _, c := range cands {
		l, ok := s.links[c.key]
		if !ok {
			l = &Link{key: c.key, Kind: c.kind}
			up++
			addEvent(c.key, true)
		}
		applyPhysics(l, c)
		next[c.key] = l
	}
	for k := range s.links {
		if _, ok := next[k]; !ok {
			down++
			addEvent(k, false)
		}
	}
	s.links = next
	linkList := make([]*Link, 0, len(next))
	for _, l := range next {
		linkList = append(linkList, l)
	}
	// Traffic updates per-link counters, so it runs under the same lock readers take.
	sent, delivered, dropped, latSum := s.pushTraffic(linkList)
	s.mu.Unlock()

	isl := 0
	for _, l := range linkList {
		if l.Kind == LinkISL {
			isl++
		}
	}
	st := Stats{
		Tick: s.tick, SimTimeS: simT, Nodes: len(s.nodes),
		ActiveLinks: len(linkList), ISLLinks: isl, GroundLinks: len(linkList) - isl,
		LinksUp: up, LinksDown: down,
		PacketsSent: sent, PacketsDelivered: delivered, PacketsDropped: dropped,
		TickComputeMs: float64(time.Since(start).Microseconds()) / 1000,
	}
	if delivered > 0 {
		st.MeanLatencyMs = latSum / float64(delivered)
	}
	s.mu.Lock()
	s.stats = st
	s.mu.Unlock()

	t := Tick{ScenarioID: s.ID, Stats: st, Events: events, EventsTruncated: truncated}
	s.hub.Publish(t)
	return t
}

// applyPhysics sets latency, capacity and loss from link geometry.
func applyPhysics(l *Link, c candidate) {
	l.DistanceKm = c.distKm
	propagation := c.distKm / geo.SpeedOfLightKmS * 1000
	switch c.kind {
	case LinkISL:
		l.CapacityMbps = 10_000 // optical inter-satellite link
		l.LatencyMs = propagation + 0.2
		l.LossRate = 1e-5 + 2e-4*(c.distKm/5000) // pointing loss grows with range
	default:
		l.CapacityMbps = 2_000 // Ka/Ku-band ground link
		l.LatencyMs = propagation + 1.0
		// More atmosphere (and rain fade) at low elevation.
		l.LossRate = 5e-4 + 0.02*(1-math.Sin(c.elevation*math.Pi/180))
	}
}

// pushTraffic sends packets over every link, sharded across worker goroutines.
func (s *Scenario) pushTraffic(links []*Link) (sent, delivered, dropped int64, latSum float64) {
	if s.Config.PacketsPerLink == 0 || len(links) == 0 {
		return
	}
	type acc struct {
		sent, delivered, dropped int64
		lat                      float64
	}
	results := make([]acc, s.workers)
	shard := (len(links) + s.workers - 1) / s.workers
	var wg sync.WaitGroup
	for w := 0; w < s.workers; w++ {
		lo, hi := w*shard, min((w+1)*shard, len(links))
		if lo >= hi {
			break
		}
		wg.Add(1)
		go func(w, lo, hi int) {
			defer wg.Done()
			rng := s.rngs[w]
			var a acc
			for _, l := range links[lo:hi] {
				n := poisson(rng, float64(s.Config.PacketsPerLink))
				lost := binomial(rng, n, l.LossRate)
				ok := n - lost
				// Queueing jitter: exponential with a 0.3 ms mean, per delivered packet on average.
				lat := l.LatencyMs + rng.ExpFloat64()*0.3
				l.Delivered += ok
				l.Dropped += lost
				a.sent += n
				a.delivered += ok
				a.dropped += lost
				a.lat += lat * float64(ok)
			}
			results[w] = a
		}(w, lo, hi)
	}
	wg.Wait()
	for _, a := range results {
		sent += a.sent
		delivered += a.delivered
		dropped += a.dropped
		latSum += a.lat
	}
	return
}

func poisson(rng *rand.Rand, lambda float64) int64 {
	if lambda > 30 {
		v := math.Round(lambda + math.Sqrt(lambda)*rng.NormFloat64())
		return int64(math.Max(0, v))
	}
	l, k, p := math.Exp(-lambda), int64(0), 1.0
	for {
		p *= rng.Float64()
		if p <= l {
			return k
		}
		k++
	}
}

func binomial(rng *rand.Rand, n int64, p float64) int64 {
	if n == 0 || p <= 0 {
		return 0
	}
	mean := float64(n) * p
	if mean > 10 && float64(n)*(1-p) > 10 {
		v := math.Round(mean + math.Sqrt(mean*(1-p))*rng.NormFloat64())
		return int64(math.Min(float64(n), math.Max(0, v)))
	}
	if mean < 1 {
		// Poisson approximation is accurate here and avoids n coin flips.
		return min(n, poisson(rng, mean))
	}
	var k int64
	for i := int64(0); i < n; i++ {
		if rng.Float64() < p {
			k++
		}
	}
	return k
}

// run ticks until ctx is cancelled.
func (s *Scenario) run(ctx context.Context) {
	defer close(s.done)
	s.setState("running")
	interval := time.Duration(s.Config.TickMs) * time.Millisecond
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			s.setState("stopped")
			s.hub.Close()
			return
		case <-timer.C:
			t0 := time.Now()
			s.Step(ctx)
			// Fixed-rate ticks; if a step overruns, start the next one straight away.
			timer.Reset(max(0, interval-time.Since(t0)))
		}
	}
}

func (s *Scenario) setState(st string) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

// Snapshot returns the current state and stats.
func (s *Scenario) Snapshot() (string, Stats) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state, s.stats
}

// Links returns up to limit links (longest first), optionally filtered by kind.
func (s *Scenario) Links(limit int, kind string) ([]LinkView, int) {
	s.mu.RLock()
	views := make([]LinkView, 0, len(s.links))
	for _, l := range s.links {
		if kind != "" && kind != l.Kind.String() {
			continue
		}
		views = append(views, LinkView{
			A: s.nodes[l.key.a].ID, B: s.nodes[l.key.b].ID, Kind: l.Kind.String(),
			DistanceKm: l.DistanceKm, LatencyMs: l.LatencyMs, CapacityMbps: l.CapacityMbps,
			LossRate: l.LossRate, Delivered: l.Delivered, Dropped: l.Dropped,
		})
	}
	s.mu.RUnlock()
	sort.Slice(views, func(i, j int) bool {
		if views[i].DistanceKm != views[j].DistanceKm {
			return views[i].DistanceKm > views[j].DistanceKm
		}
		return views[i].A+views[i].B < views[j].A+views[j].B
	})
	total := len(views)
	return views[:min(limit, total)], total
}

// Subscribe returns a channel of ticks and a function to stop receiving them.
func (s *Scenario) Subscribe(buffer int) (<-chan Tick, func()) { return s.hub.Subscribe(buffer) }

func (s *Scenario) String() string { return fmt.Sprintf("scenario %s (%d nodes)", s.ID, len(s.nodes)) }
