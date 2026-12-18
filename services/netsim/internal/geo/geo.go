// Package geo has the small amount of vector maths the simulator needs. Positions are
// Earth-centred Earth-fixed (ECEF), in kilometres.
package geo

import "math"

const (
	EarthRadiusKm = 6371.0
	// MuKm3S2 is Earth's gravitational parameter, km^3/s^2.
	MuKm3S2 = 398600.4418
	// EarthRotationRadS is Earth's sidereal rotation rate.
	EarthRotationRadS = 7.2921159e-5
	// SpeedOfLightKmS in vacuum.
	SpeedOfLightKmS = 299792.458
	// GrazingAltitudeKm: a line of sight closer to the surface than this is treated as blocked.
	GrazingAltitudeKm = 80.0
)

type Vec3 struct{ X, Y, Z float64 }

func (a Vec3) Sub(b Vec3) Vec3      { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a Vec3) Add(b Vec3) Vec3      { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a Vec3) Scale(k float64) Vec3 { return Vec3{a.X * k, a.Y * k, a.Z * k} }
func (a Vec3) Dot(b Vec3) float64   { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a Vec3) Norm() float64        { return math.Sqrt(a.Dot(a)) }
func (a Vec3) Dist(b Vec3) float64  { return a.Sub(b).Norm() }
func (a Vec3) Unit() Vec3           { return a.Scale(1 / a.Norm()) }

// FromLatLon converts geocentric latitude/longitude (degrees) and altitude (km) on a
// spherical Earth to ECEF.
func FromLatLon(latDeg, lonDeg, altKm float64) Vec3 {
	lat, lon := latDeg*math.Pi/180, lonDeg*math.Pi/180
	r := EarthRadiusKm + altKm
	return Vec3{r * math.Cos(lat) * math.Cos(lon), r * math.Cos(lat) * math.Sin(lon), r * math.Sin(lat)}
}

// LineOfSight reports whether the segment a-b stays above the grazing altitude.
func LineOfSight(a, b Vec3) bool {
	d := b.Sub(a)
	dd := d.Dot(d)
	if dd == 0 {
		return true
	}
	// Closest point on the segment to Earth's centre.
	t := -a.Dot(d) / dd
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	closest := a.Add(d.Scale(t))
	return closest.Norm() >= EarthRadiusKm+GrazingAltitudeKm
}

// ElevationDeg is the elevation of target as seen from a ground observer.
func ElevationDeg(observer, target Vec3) float64 {
	up := observer.Unit()
	los := target.Sub(observer)
	sinEl := up.Dot(los) / los.Norm()
	return math.Asin(math.Max(-1, math.Min(1, sinEl))) * 180 / math.Pi
}

// CircularOrbit is a satellite on a circular Keplerian orbit.
type CircularOrbit struct {
	RadiusKm       float64
	InclinationRad float64
	RAANRad        float64
	PhaseRad       float64 // argument of latitude at t=0
}

// ECEF position at t seconds after the scenario epoch (Earth's rotation angle is 0 at t=0).
func (o CircularOrbit) ECEF(t float64) Vec3 {
	n := math.Sqrt(MuKm3S2 / (o.RadiusKm * o.RadiusKm * o.RadiusKm))
	u := o.PhaseRad + n*t
	// Position in the orbital plane, rotated by inclination (about X) then RAAN (about Z).
	xo, yo := o.RadiusKm*math.Cos(u), o.RadiusKm*math.Sin(u)
	ci, si := math.Cos(o.InclinationRad), math.Sin(o.InclinationRad)
	x1, y1, z1 := xo, yo*ci, yo*si
	cr, sr := math.Cos(o.RAANRad), math.Sin(o.RAANRad)
	xi, yi := x1*cr-y1*sr, x1*sr+y1*cr
	// Inertial -> Earth-fixed: rotate by -theta.
	th := EarthRotationRadS * t
	ct, st := math.Cos(th), math.Sin(th)
	return Vec3{xi*ct + yi*st, -xi*st + yi*ct, z1}
}
