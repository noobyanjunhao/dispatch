package sim

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/noobyanjunhao/dispatch/services/netsim/internal/geo"
)

func TestCircularOrbitKeepsRadiusAndPeriod(t *testing.T) {
	o := geo.CircularOrbit{RadiusKm: geo.EarthRadiusKm + 550, InclinationRad: 53 * math.Pi / 180}
	period := 2 * math.Pi * math.Sqrt(math.Pow(o.RadiusKm, 3)/geo.MuKm3S2)
	if period < 95*60 || period > 96*60 {
		t.Fatalf("550 km period = %.1f min, want ~95.6", period/60)
	}
	for _, ts := range []float64{0, 1000, period / 3} {
		if r := o.ECEF(ts).Norm(); math.Abs(r-o.RadiusKm) > 1e-6 {
			t.Fatalf("radius drifted to %.3f at t=%v", r, ts)
		}
	}
	// Inclination bounds the latitude.
	maxLat := 0.0
	for ts := 0.0; ts < period; ts += 30 {
		p := o.ECEF(ts)
		maxLat = math.Max(maxLat, math.Asin(p.Z/p.Norm())*180/math.Pi)
	}
	if math.Abs(maxLat-53) > 0.5 {
		t.Fatalf("max latitude %.2f, want ~53", maxLat)
	}
}

func TestLineOfSightBlockedByEarth(t *testing.T) {
	a := geo.FromLatLon(0, 0, 550)
	if geo.LineOfSight(a, geo.FromLatLon(0, 180, 550)) {
		t.Fatal("antipodal satellites should not see each other")
	}
	if !geo.LineOfSight(a, geo.FromLatLon(0, 10, 550)) {
		t.Fatal("satellites 10 degrees apart at 550 km should see each other")
	}
}

func TestDefaultScenarioSustainsTenThousandLinks(t *testing.T) {
	cfg, err := DefaultConfig().Normalize()
	if err != nil {
		t.Fatal(err)
	}
	s, err := newScenario(context.Background(), "test", cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	var tick Tick
	for i := 0; i < 20; i++ {
		tick = s.Step(context.Background())
		if tick.Stats.ActiveLinks < 10_000 {
			t.Fatalf("tick %d: %d active links, want >= 10000", i, tick.Stats.ActiveLinks)
		}
	}
	st := tick.Stats
	t.Logf("nodes=%d links=%d (isl=%d ground=%d) up=%d down=%d sent=%d dropped=%d meanLatency=%.2fms tick=%.1fms",
		st.Nodes, st.ActiveLinks, st.ISLLinks, st.GroundLinks, st.LinksUp, st.LinksDown,
		st.PacketsSent, st.PacketsDropped, st.MeanLatencyMs, st.TickComputeMs)
	if st.PacketsSent == 0 || st.PacketsDelivered == 0 {
		t.Fatal("no traffic was simulated")
	}
	if st.ISLLinks == 0 || st.GroundLinks == 0 {
		t.Fatal("expected both inter-satellite and ground links")
	}
	if st.MeanLatencyMs < 1 || st.MeanLatencyMs > 30 {
		t.Fatalf("mean latency %.2f ms is outside the plausible LEO range", st.MeanLatencyMs)
	}
	// Each satellite proposes at most MaxISLPerSatellite links; union can at most double that.
	if st.ISLLinks > cfg.Satellites*cfg.MaxISLPerSatellite {
		t.Fatalf("too many ISLs: %d", st.ISLLinks)
	}
}

func TestTopologyRespectsRangeAndElevation(t *testing.T) {
	cfg, _ := DefaultConfig().Normalize()
	cfg.Satellites, cfg.Planes, cfg.GroundStations = 400, 20, 50
	s, err := newScenario(context.Background(), "t", cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	s.Step(context.Background())
	links, total := s.Links(1_000_000, "")
	if total == 0 {
		t.Fatal("no links")
	}
	idx := map[string]Node{}
	for _, n := range s.nodes {
		idx[n.ID] = n
	}
	for _, l := range links {
		a, b := idx[l.A], idx[l.B]
		switch l.Kind {
		case "isl":
			if d := a.Pos.Dist(b.Pos); d > cfg.MaxISLRangeKm+1e-6 || !geo.LineOfSight(a.Pos, b.Pos) {
				t.Fatalf("bad ISL %s-%s: %.0f km", l.A, l.B, d)
			}
		case "ground":
			gs, sat := a, b
			if gs.Kind != KindGround {
				gs, sat = b, a
			}
			if el := geo.ElevationDeg(gs.Pos, sat.Pos); el < cfg.MinElevationDeg-1e-9 {
				t.Fatalf("ground link %s-%s below mask: %.1f deg", l.A, l.B, el)
			}
		}
	}
}

func TestManagerLifecycleAndStreaming(t *testing.T) {
	m := NewManager(2, "")
	cfg := Config{Satellites: 200, Planes: 10, GroundStations: 20, TickMs: 50}
	s, err := m.Create(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	ch, unsubscribe := s.Subscribe(8)
	defer unsubscribe()
	select {
	case tick := <-ch:
		if tick.ScenarioID != s.ID || tick.Stats.ActiveLinks == 0 {
			t.Fatalf("unexpected tick %+v", tick.Stats)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no tick received")
	}
	if _, err := m.Create(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(context.Background(), cfg); err != ErrTooMany {
		t.Fatalf("want ErrTooMany, got %v", err)
	}
	if err := m.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	// Stream ends when the scenario is deleted.
	for range ch {
	}
	if _, err := m.Get(s.ID); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	m.StopAll()
}

func TestConfigValidation(t *testing.T) {
	if _, err := (Config{Source: "nope"}).Normalize(); err == nil {
		t.Fatal("expected error for unknown source")
	}
	if _, err := (Config{Satellites: 50, Planes: 60}).Normalize(); err == nil {
		t.Fatal("expected error for planes > satellites")
	}
}

func BenchmarkDefaultTick(b *testing.B) {
	cfg, _ := DefaultConfig().Normalize()
	s, _ := newScenario(context.Background(), "bench", cfg, "")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Step(context.Background())
	}
}
