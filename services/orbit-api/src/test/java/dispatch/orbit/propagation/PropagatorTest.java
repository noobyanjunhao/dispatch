package dispatch.orbit.propagation;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.within;

import dispatch.orbit.tle.TleParser;
import dispatch.orbit.tle.TleRecord;
import java.time.Duration;
import java.time.Instant;
import java.util.List;
import org.junit.jupiter.api.Test;

class PropagatorTest {

    static final TleRecord ISS = TleParser.parseRecord("ISS (ZARYA)",
            "1 25544U 98067A   26351.51417285  .00004360  00000+0  84590-4 0  9992",
            "2 25544  51.6314 112.7510 0006962 138.7436 221.4080 15.49907948600171");

    final Propagator propagator = new Propagator();

    @Test
    void issIsInLowEarthOrbitNearEpoch() {
        GeoPosition p = propagator.propagate(ISS, ISS.epoch().plus(Duration.ofHours(3))).orElseThrow();

        assertThat(p.altitudeKm()).isBetween(400.0, 440.0);
        assertThat(Math.abs(p.latitudeDeg())).isLessThanOrEqualTo(51.7); // never above its inclination
        assertThat(p.longitudeDeg()).isBetween(-180.0, 180.0);
        // ~7.66 km/s inertial; Earth-fixed speed is a little lower.
        assertThat(p.speedKms()).isBetween(6.9, 7.8);
        // ECEF radius matches the altitude.
        double r = Math.sqrt(p.xKm() * p.xKm() + p.yKm() * p.yKm() + p.zKm() * p.zKm());
        assertThat(r).isBetween(6356.0 + 400, 6378.2 + 440);
    }

    @Test
    void trajectoryRoughlyRepeatsAfterOnePeriod() {
        Instant start = ISS.epoch();
        long periodSeconds = Math.round(ISS.periodMinutes() * 60);
        List<GeoPosition> pts = propagator.trajectory(ISS, start, Duration.ofSeconds(periodSeconds), 2);

        // After one orbit latitude returns close to where it was; longitude shifts west as Earth turns.
        assertThat(pts).hasSize(2);
        assertThat(pts.get(1).latitudeDeg()).isCloseTo(pts.get(0).latitudeDeg(), within(1.0));
        double westShift = Geodesy.normalizeLongitude(pts.get(0).longitudeDeg() - pts.get(1).longitudeDeg());
        assertThat(westShift).isBetween(21.0, 25.0); // ~360 deg * 92.9 min / 1436 min
    }

    @Test
    void refusesStaleElementSets() {
        assertThat(propagator.propagate(ISS, ISS.epoch().plus(Duration.ofDays(365)))).isEmpty();
    }

    @Test
    void geodesyRoundTripsTheEquator() {
        double[] e = Geodesy.toEcef(0, 90, 0);
        assertThat(e[0]).isCloseTo(0, within(1e-6));
        assertThat(e[1]).isCloseTo(Geodesy.WGS84_A_KM, within(1e-6));
        assertThat(Geodesy.normalizeLongitude(190)).isEqualTo(-170);
        assertThat(Geodesy.normalizeLongitude(-180)).isEqualTo(-180);
    }
}
