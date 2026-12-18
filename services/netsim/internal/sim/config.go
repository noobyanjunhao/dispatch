package sim

import (
	"errors"
	"fmt"
)

// Config describes a scenario. Zero values are replaced by defaults in Normalize.
type Config struct {
	Source                   string  `json:"source"`
	Satellites               int     `json:"satellites"`
	Planes                   int     `json:"planes"`
	AltitudeKm               float64 `json:"altitudeKm"`
	InclinationDeg           float64 `json:"inclinationDeg"`
	GroundStations           int     `json:"groundStations"`
	MaxISLRangeKm            float64 `json:"maxIslRangeKm"`
	MaxISLPerSatellite       int     `json:"maxIslPerSatellite"`
	MaxLinksPerGroundStation int     `json:"maxLinksPerGroundStation"`
	MinElevationDeg          float64 `json:"minElevationDeg"`
	TickMs                   int     `json:"tickMs"`
	TimeScale                float64 `json:"timeScale"`
	PacketsPerLink           int     `json:"packetsPerLink"`
	Seed                     int64   `json:"seed"`
}

const (
	SourceSynthetic = "synthetic"
	SourceOrbitAPI  = "orbit-api"

	maxSatellites     = 20000
	maxGroundStations = 5000
)

// DefaultConfig is a Starlink-like shell (72 planes x 22 satellites at 550 km, 53 deg) plus
// 600 ground stations: about 6,900 inter-satellite and 4,300 ground links (11,000+ in total)
// alive on every tick.
func DefaultConfig() Config {
	return Config{
		Source:                   SourceSynthetic,
		Satellites:               1584,
		Planes:                   72,
		AltitudeKm:               550,
		InclinationDeg:           53,
		GroundStations:           600,
		MaxISLRangeKm:            5000,
		MaxISLPerSatellite:       8,
		MaxLinksPerGroundStation: 8,
		MinElevationDeg:          25,
		TickMs:                   1000,
		TimeScale:                10,
		PacketsPerLink:           50,
		Seed:                     1,
	}
}

// Normalize fills zero fields from DefaultConfig and validates the result.
func (c Config) Normalize() (Config, error) {
	d := DefaultConfig()
	if c.Source == "" {
		c.Source = d.Source
	}
	setInt := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	setF := func(v *float64, def float64) {
		if *v == 0 {
			*v = def
		}
	}
	setInt(&c.Satellites, d.Satellites)
	setInt(&c.Planes, d.Planes)
	setF(&c.AltitudeKm, d.AltitudeKm)
	setF(&c.InclinationDeg, d.InclinationDeg)
	setInt(&c.GroundStations, d.GroundStations)
	setF(&c.MaxISLRangeKm, d.MaxISLRangeKm)
	setInt(&c.MaxISLPerSatellite, d.MaxISLPerSatellite)
	setInt(&c.MaxLinksPerGroundStation, d.MaxLinksPerGroundStation)
	setF(&c.MinElevationDeg, d.MinElevationDeg)
	setInt(&c.TickMs, d.TickMs)
	setF(&c.TimeScale, d.TimeScale)
	setInt(&c.PacketsPerLink, d.PacketsPerLink)
	if c.Seed == 0 {
		c.Seed = d.Seed
	}

	var errs []error
	if c.Source != SourceSynthetic && c.Source != SourceOrbitAPI {
		errs = append(errs, fmt.Errorf("source must be %q or %q", SourceSynthetic, SourceOrbitAPI))
	}
	if c.Satellites < 1 || c.Satellites > maxSatellites {
		errs = append(errs, fmt.Errorf("satellites must be 1..%d", maxSatellites))
	}
	if c.Planes < 1 || c.Planes > c.Satellites {
		errs = append(errs, errors.New("planes must be 1..satellites"))
	}
	if c.GroundStations < 0 || c.GroundStations > maxGroundStations {
		errs = append(errs, fmt.Errorf("groundStations must be 0..%d", maxGroundStations))
	}
	if c.AltitudeKm < 160 || c.AltitudeKm > 40000 {
		errs = append(errs, errors.New("altitudeKm must be 160..40000"))
	}
	if c.MaxISLPerSatellite < 0 || c.MaxISLPerSatellite > 32 {
		errs = append(errs, errors.New("maxIslPerSatellite must be 0..32"))
	}
	if c.MaxLinksPerGroundStation < 0 || c.MaxLinksPerGroundStation > 64 {
		errs = append(errs, errors.New("maxLinksPerGroundStation must be 0..64"))
	}
	if c.TickMs < 50 || c.TickMs > 60000 {
		errs = append(errs, errors.New("tickMs must be 50..60000"))
	}
	if c.PacketsPerLink < 0 || c.PacketsPerLink > 10000 {
		errs = append(errs, errors.New("packetsPerLink must be 0..10000"))
	}
	return c, errors.Join(errs...)
}
