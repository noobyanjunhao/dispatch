package sim

import (
	"math"
	"sort"

	"github.com/noobyanjunhao/dispatch/services/netsim/internal/geo"
)

type LinkKind uint8

const (
	LinkISL    LinkKind = iota // satellite to satellite
	LinkGround                 // ground station to satellite
)

func (k LinkKind) String() string {
	if k == LinkISL {
		return "isl"
	}
	return "ground"
}

// linkKey identifies an undirected link by node indices, smaller first.
type linkKey struct{ a, b int32 }

func keyOf(i, j int) linkKey {
	if i > j {
		i, j = j, i
	}
	return linkKey{int32(i), int32(j)}
}

type candidate struct {
	key       linkKey
	kind      LinkKind
	distKm    float64
	elevation float64 // ground links only
}

// grid buckets satellites into cubes so neighbour search is ~O(n) instead of O(n^2).
type grid struct {
	cell  float64
	cells map[[3]int32][]int32
}

func newGrid(nodes []Node, cell float64) *grid {
	g := &grid{cell: cell, cells: make(map[[3]int32][]int32, len(nodes))}
	for i, n := range nodes {
		c := g.cellOf(n.Pos)
		g.cells[c] = append(g.cells[c], int32(i))
	}
	return g
}

func (g *grid) cellOf(p geo.Vec3) [3]int32 {
	return [3]int32{int32(math.Floor(p.X / g.cell)), int32(math.Floor(p.Y / g.cell)), int32(math.Floor(p.Z / g.cell))}
}

// near calls fn with every indexed node in the 27 cells around p.
func (g *grid) near(p geo.Vec3, fn func(int32)) {
	c := g.cellOf(p)
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				for _, idx := range g.cells[[3]int32{c[0] + dx, c[1] + dy, c[2] + dz}] {
					fn(idx)
				}
			}
		}
	}
}

// computeTopology returns the set of links that should exist for the current positions.
// nodes holds satellites first (indices < nSat), then ground stations.
//
// Inter-satellite links: each satellite proposes its k nearest neighbours in range with a
// clear line of sight; a link exists if either end proposed it.
// Ground links: each station connects to its highest-elevation satellites above the mask.
func computeTopology(nodes []Node, nSat int, cfg Config) []candidate {
	sats := nodes[:nSat]
	// Ground-to-satellite slant range at the elevation mask bounds the search radius.
	groundRange := slantRangeKm(cfg.AltitudeKmForRange(sats), cfg.MinElevationDeg)
	cell := math.Max(cfg.MaxISLRangeKm, groundRange)
	g := newGrid(sats, cell)

	out := make([]candidate, 0, nSat*cfg.MaxISLPerSatellite/2+(len(nodes)-nSat)*cfg.MaxLinksPerGroundStation)
	seen := make(map[linkKey]struct{}, cap(out))

	if cfg.MaxISLPerSatellite > 0 {
		near := make([]candidate, 0, 64)
		for i := range sats {
			near = near[:0]
			pi := sats[i].Pos
			g.near(pi, func(j32 int32) {
				j := int(j32)
				if j == i {
					return
				}
				d := pi.Dist(sats[j].Pos)
				if d <= cfg.MaxISLRangeKm && geo.LineOfSight(pi, sats[j].Pos) {
					near = append(near, candidate{key: keyOf(i, j), kind: LinkISL, distKm: d})
				}
			})
			sort.Slice(near, func(a, b int) bool { return near[a].distKm < near[b].distKm })
			for _, c := range near[:min(len(near), cfg.MaxISLPerSatellite)] {
				if _, dup := seen[c.key]; !dup {
					seen[c.key] = struct{}{}
					out = append(out, c)
				}
			}
		}
	}

	if cfg.MaxLinksPerGroundStation > 0 {
		vis := make([]candidate, 0, 64)
		for gi := nSat; gi < len(nodes); gi++ {
			vis = vis[:0]
			gp := nodes[gi].Pos
			g.near(gp, func(j32 int32) {
				j := int(j32)
				el := geo.ElevationDeg(gp, sats[j].Pos)
				if el >= cfg.MinElevationDeg {
					vis = append(vis, candidate{key: keyOf(gi, j), kind: LinkGround, distKm: gp.Dist(sats[j].Pos), elevation: el})
				}
			})
			sort.Slice(vis, func(a, b int) bool { return vis[a].elevation > vis[b].elevation })
			out = append(out, vis[:min(len(vis), cfg.MaxLinksPerGroundStation)]...)
		}
	}
	return out
}

// AltitudeKmForRange is the altitude used to size the ground search radius: the configured
// shell altitude for synthetic scenarios, or the highest satellite for live data (capped so a
// few GEO objects don't blow the grid cell up).
func (c Config) AltitudeKmForRange(sats []Node) float64 {
	if c.Source == SourceSynthetic {
		return c.AltitudeKm
	}
	maxAlt := 0.0
	for _, s := range sats {
		maxAlt = math.Max(maxAlt, s.Pos.Norm()-geo.EarthRadiusKm)
	}
	return math.Min(maxAlt, 2000)
}

// slantRangeKm from a ground station to a satellite at altitude h seen at elevation el.
func slantRangeKm(h, elDeg float64) float64 {
	re := geo.EarthRadiusKm
	el := elDeg * math.Pi / 180
	return math.Sqrt(math.Pow(re+h, 2)-math.Pow(re*math.Cos(el), 2)) - re*math.Sin(el)
}
