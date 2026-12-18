package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/noobyanjunhao/dispatch/services/netsim/internal/geo"
)

type NodeKind uint8

const (
	KindSatellite NodeKind = iota
	KindGround
)

type Node struct {
	ID   string
	Kind NodeKind
	Pos  geo.Vec3
}

// PositionSource moves the satellites. Ground stations are fixed in the Earth frame.
type PositionSource interface {
	// Update writes satellite positions for simulation time t (seconds) into sats.
	Update(ctx context.Context, t float64, sats []Node) error
}

// walkerSource is a Walker-delta constellation of circular orbits.
type walkerSource struct{ orbits []geo.CircularOrbit }

func newWalker(cfg Config) (*walkerSource, []Node) {
	perPlane := int(math.Ceil(float64(cfg.Satellites) / float64(cfg.Planes)))
	r := geo.EarthRadiusKm + cfg.AltitudeKm
	inc := cfg.InclinationDeg * math.Pi / 180
	const phasing = 1 // Walker F parameter
	orbits := make([]geo.CircularOrbit, 0, cfg.Satellites)
	nodes := make([]Node, 0, cfg.Satellites)
	for p := 0; p < cfg.Planes && len(orbits) < cfg.Satellites; p++ {
		for s := 0; s < perPlane && len(orbits) < cfg.Satellites; s++ {
			orbits = append(orbits, geo.CircularOrbit{
				RadiusKm:       r,
				InclinationRad: inc,
				RAANRad:        2 * math.Pi * float64(p) / float64(cfg.Planes),
				PhaseRad: 2*math.Pi*float64(s)/float64(perPlane) +
					2*math.Pi*phasing*float64(p)/float64(cfg.Satellites),
			})
			nodes = append(nodes, Node{ID: fmt.Sprintf("sat-%02d-%02d", p, s), Kind: KindSatellite})
		}
	}
	w := &walkerSource{orbits: orbits}
	_ = w.Update(context.Background(), 0, nodes)
	return w, nodes
}

func (w *walkerSource) Update(_ context.Context, t float64, sats []Node) error {
	for i := range sats {
		sats[i].Pos = w.orbits[i].ECEF(t)
	}
	return nil
}

// groundStations spreads n stations evenly (Fibonacci lattice) between +/-65 degrees latitude.
func groundStations(n int) []Node {
	nodes := make([]Node, n)
	golden := math.Pi * (3 - math.Sqrt(5))
	maxSin := math.Sin(65 * math.Pi / 180)
	for i := 0; i < n; i++ {
		z := maxSin * (1 - 2*(float64(i)+0.5)/float64(n))
		lat := math.Asin(z) * 180 / math.Pi
		lon := math.Mod(float64(i)*golden*180/math.Pi, 360) - 180
		nodes[i] = Node{ID: fmt.Sprintf("gs-%03d", i), Kind: KindGround, Pos: geo.FromLatLon(lat, lon, 0)}
	}
	return nodes
}

// orbitAPISource reads the latest position snapshot from orbit-api. The snapshot itself is
// refreshed by orbit-api every ~30 s, so this polls on that cadence and holds positions in between.
type orbitAPISource struct {
	baseURL   string
	client    *http.Client
	ids       []int
	lastFetch time.Time
	every     time.Duration
}

type orbitPosition struct {
	NoradID int     `json:"noradId"`
	X       float64 `json:"xKm"`
	Y       float64 `json:"yKm"`
	Z       float64 `json:"zKm"`
}

func fetchOrbitPositions(ctx context.Context, client *http.Client, baseURL string, limit int) ([]orbitPosition, error) {
	var all []orbitPosition
	for offset := 0; len(all) < limit; {
		page := min(limit-len(all), 5000)
		url := fmt.Sprintf("%s/api/positions?limit=%d&offset=%d", baseURL, page, offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		var batch []orbitPosition
		err = json.NewDecoder(resp.Body).Decode(&batch)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decode %s: %w", url, err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
		}
		all = append(all, batch...)
		if len(batch) < page {
			break
		}
		offset += len(batch)
	}
	return all, nil
}

func newOrbitAPISource(ctx context.Context, baseURL string, limit int) (*orbitAPISource, []Node, error) {
	if baseURL == "" {
		return nil, nil, fmt.Errorf("source %q needs ORBIT_API_URL", SourceOrbitAPI)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	pos, err := fetchOrbitPositions(ctx, client, baseURL, limit)
	if err != nil {
		return nil, nil, err
	}
	if len(pos) == 0 {
		return nil, nil, fmt.Errorf("orbit-api has no positions yet; load TLEs first")
	}
	src := &orbitAPISource{baseURL: baseURL, client: client, every: 30 * time.Second, lastFetch: time.Now()}
	nodes := make([]Node, len(pos))
	for i, p := range pos {
		src.ids = append(src.ids, p.NoradID)
		nodes[i] = Node{ID: fmt.Sprintf("norad-%d", p.NoradID), Kind: KindSatellite, Pos: geo.Vec3{X: p.X, Y: p.Y, Z: p.Z}}
	}
	return src, nodes, nil
}

func (s *orbitAPISource) Update(ctx context.Context, _ float64, sats []Node) error {
	if time.Since(s.lastFetch) < s.every {
		return nil
	}
	s.lastFetch = time.Now()
	pos, err := fetchOrbitPositions(ctx, s.client, s.baseURL, len(sats)*2)
	if err != nil {
		return err
	}
	byID := make(map[int]geo.Vec3, len(pos))
	for _, p := range pos {
		byID[p.NoradID] = geo.Vec3{X: p.X, Y: p.Y, Z: p.Z}
	}
	for i, id := range s.ids {
		if v, ok := byID[id]; ok {
			sats[i].Pos = v
		}
	}
	return nil
}
