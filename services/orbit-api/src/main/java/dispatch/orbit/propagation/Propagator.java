package dispatch.orbit.propagation;

import com.github.amsacode.predict4java.GroundStationPosition;
import com.github.amsacode.predict4java.SatPos;
import com.github.amsacode.predict4java.Satellite;
import com.github.amsacode.predict4java.SatelliteFactory;
import com.github.amsacode.predict4java.TLE;
import dispatch.orbit.tle.TleRecord;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Date;
import java.util.List;
import java.util.Optional;
import org.springframework.stereotype.Component;

/**
 * SGP4/SDP4 propagation via predict4java.
 *
 * <p>predict4java's {@link Satellite} objects keep mutable state, so a fresh instance is built
 * for every call; that keeps this class thread-safe and is cheap compared with the propagation
 * itself.
 */
@Component
public class Propagator {

    private static final GroundStationPosition ORIGIN = new GroundStationPosition(0, 0, 0);
    /** Element sets this far from their epoch are too stale to trust. */
    private static final Duration MAX_EPOCH_AGE = Duration.ofDays(60);

    public Optional<GeoPosition> propagate(TleRecord tle, Instant at) {
        if (Duration.between(tle.epoch(), at).abs().compareTo(MAX_EPOCH_AGE) > 0) {
            return Optional.empty();
        }
        Satellite sat = create(tle);
        return positionAt(sat, at);
    }

    /** Positions from {@code start}, every {@code step}, {@code count} points. */
    public List<GeoPosition> trajectory(TleRecord tle, Instant start, Duration step, int count) {
        Satellite sat = create(tle);
        List<GeoPosition> points = new ArrayList<>(count);
        for (int i = 0; i < count; i++) {
            positionAt(sat, start.plus(step.multipliedBy(i))).ifPresent(points::add);
        }
        return points;
    }

    private static Satellite create(TleRecord tle) {
        return SatelliteFactory.createSatellite(new TLE(new String[] {tle.name(), tle.line1(), tle.line2()}));
    }

    private static Optional<GeoPosition> positionAt(Satellite sat, Instant at) {
        try {
            double[] p0 = fix(sat, at);
            // Speed by central difference over two seconds in the Earth-fixed frame.
            double[] pa = fix(sat, at.minusSeconds(1));
            double[] pb = fix(sat, at.plusSeconds(1));
            double[] e0 = Geodesy.toEcef(p0[0], p0[1], p0[2]);
            double[] ea = Geodesy.toEcef(pa[0], pa[1], pa[2]);
            double[] eb = Geodesy.toEcef(pb[0], pb[1], pb[2]);
            double speed = Math.sqrt(sq(eb[0] - ea[0]) + sq(eb[1] - ea[1]) + sq(eb[2] - ea[2])) / 2.0;
            if (!Double.isFinite(p0[0]) || !Double.isFinite(p0[2]) || p0[2] < 0 || !Double.isFinite(speed)) {
                return Optional.empty(); // decayed or numerically broken element set
            }
            return Optional.of(new GeoPosition(at, p0[0], p0[1], p0[2], e0[0], e0[1], e0[2], speed));
        } catch (RuntimeException e) {
            return Optional.empty();
        }
    }

    /** Returns {latDeg, lonDeg, altKm}. */
    private static double[] fix(Satellite sat, Instant at) {
        SatPos pos = sat.getPosition(ORIGIN, Date.from(at));
        return new double[] {
            Math.toDegrees(pos.getLatitude()),
            Geodesy.normalizeLongitude(Math.toDegrees(pos.getLongitude())),
            pos.getAltitude()
        };
    }

    private static double sq(double v) {
        return v * v;
    }
}
