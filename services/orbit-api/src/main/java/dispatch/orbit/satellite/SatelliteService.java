package dispatch.orbit.satellite;

import dispatch.orbit.config.OrbitProperties;
import dispatch.orbit.propagation.GeoPosition;
import dispatch.orbit.propagation.Geodesy;
import dispatch.orbit.propagation.Propagator;
import dispatch.orbit.satellite.Dtos.NearbyResult;
import dispatch.orbit.satellite.Dtos.NearbySatellite;
import dispatch.orbit.satellite.Dtos.Position;
import dispatch.orbit.satellite.Dtos.PositionSnapshot;
import dispatch.orbit.satellite.Dtos.SatelliteDetail;
import dispatch.orbit.satellite.Dtos.SatelliteSummary;
import dispatch.orbit.satellite.Dtos.Trajectory;
import dispatch.orbit.satellite.Dtos.TrajectoryPoint;
import dispatch.orbit.tle.TleRecord;
import java.time.Duration;
import java.time.Instant;
import java.util.Comparator;
import java.util.List;
import java.util.Optional;
import org.springframework.cache.annotation.Cacheable;
import org.springframework.stereotype.Service;

@Service
public class SatelliteService {

    private final SatelliteRepository satellites;
    private final PositionRepository positions;
    private final Propagator propagator;
    private final OrbitProperties props;

    public SatelliteService(SatelliteRepository satellites, PositionRepository positions, Propagator propagator,
                            OrbitProperties props) {
        this.satellites = satellites;
        this.positions = positions;
        this.propagator = propagator;
        this.props = props;
    }

    public List<SatelliteSummary> search(String name, int limit, int offset) {
        return satellites.search(name, limit, offset).stream()
                .map(t -> new SatelliteSummary(t.noradId(), t.name(), t.intlDesignator(), t.epoch(),
                        t.inclinationDeg(), t.eccentricity(), t.periodMinutes()))
                .toList();
    }

    @Cacheable(cacheNames = "satellite", key = "#noradId")
    public SatelliteDetail detail(int noradId) {
        TleRecord t = tle(noradId);
        return new SatelliteDetail(t.noradId(), t.name(), t.intlDesignator(), t.epoch(), t.inclinationDeg(),
                t.eccentricity(), t.meanMotionRevPerDay(), t.periodMinutes(), t.line1(), t.line2());
    }

    public Position position(int noradId, Instant at) {
        GeoPosition p = propagator.propagate(tle(noradId), at)
                .orElseThrow(() -> new PropagationException(noradId, at));
        return new Position(noradId, at, p.latitudeDeg(), p.longitudeDeg(), p.altitudeKm(), p.speedKms());
    }

    /**
     * Callers pass a start already aligned to the step (see the controller) so repeated
     * requests share cache entries.
     */
    @Cacheable(cacheNames = "trajectory", key = "#noradId + ':' + #start.epochSecond + ':' + #stepSeconds + ':' + #points")
    public Trajectory trajectory(int noradId, Instant start, int stepSeconds, int points) {
        List<TrajectoryPoint> pts = propagator.trajectory(tle(noradId), start, Duration.ofSeconds(stepSeconds), points)
                .stream()
                .map(p -> new TrajectoryPoint(p.at(), p.latitudeDeg(), p.longitudeDeg(), p.altitudeKm()))
                .toList();
        if (pts.isEmpty()) {
            throw new PropagationException(noradId, start);
        }
        return new Trajectory(noradId, start, stepSeconds, pts);
    }

    /** Objects near another catalogued object, using the indexed snapshot. */
    @Cacheable(cacheNames = "nearby", key = "'sat:' + #noradId + ':' + #radiusKm + ':' + #limit")
    public NearbyResult nearSatellite(int noradId, double radiusKm, int limit) {
        tle(noradId); // 404 for unknown ids
        PositionSnapshot c = positions.findById(noradId)
                .orElseThrow(() -> new PropagationException(noradId, Instant.now()));
        List<NearbySatellite> found = positions.nearby(c.latitudeDeg(), c.longitudeDeg(),
                new double[] {c.xKm(), c.yKm(), c.zKm()}, radiusKm, noradId, limit);
        return new NearbyResult(c.computedAt(), "indexed", c.latitudeDeg(), c.longitudeDeg(), c.altitudeKm(),
                radiusKm, found);
    }

    /** Objects near a point (e.g. a ground station at altitude 0), using the indexed snapshot. */
    @Cacheable(cacheNames = "nearby", key = "'pt:' + #lat + ':' + #lon + ':' + #altKm + ':' + #radiusKm + ':' + #limit")
    public NearbyResult nearPoint(double lat, double lon, double altKm, double radiusKm, int limit) {
        double[] ecef = Geodesy.toEcef(lat, lon, altKm);
        List<NearbySatellite> found = positions.nearby(lat, lon, ecef, radiusKm, -1, limit);
        Instant asOf = found.isEmpty() ? Instant.now()
                : positions.findById(found.get(0).noradId()).map(PositionSnapshot::computedAt).orElse(Instant.now());
        return new NearbyResult(asOf, "indexed", lat, lon, altKm, radiusKm, found);
    }

    /**
     * Baseline for comparison: propagate every catalogued object right now and filter in memory.
     * Not cached. This is what the indexed path replaces.
     */
    public NearbyResult nearPointByScan(double lat, double lon, double altKm, double radiusKm, int limit) {
        Instant now = Instant.now();
        double[] c = Geodesy.toEcef(lat, lon, altKm);
        List<NearbySatellite> found = satellites.findAll().stream()
                .map(t -> propagator.propagate(t, now).map(p -> new NearbySatellite(t.noradId(), t.name(),
                        p.latitudeDeg(), p.longitudeDeg(), p.altitudeKm(), p.distanceKm(c[0], c[1], c[2]))))
                .flatMap(Optional::stream)
                .filter(n -> n.distanceKm() <= radiusKm)
                .sorted(Comparator.comparingDouble(NearbySatellite::distanceKm))
                .limit(limit)
                .toList();
        return new NearbyResult(now, "scan", lat, lon, altKm, radiusKm, found);
    }

    public List<PositionSnapshot> snapshot(int limit, int offset) {
        return positions.page(limit, offset);
    }

    public int clampTrajectoryPoints(int requested) {
        return Math.max(1, Math.min(requested, props.maxTrajectoryPoints()));
    }

    public int clampNearbyLimit(int requested) {
        return Math.max(1, Math.min(requested, props.maxNearbyResults()));
    }

    private TleRecord tle(int noradId) {
        return satellites.findById(noradId).orElseThrow(() -> new SatelliteNotFoundException(noradId));
    }

    public static class SatelliteNotFoundException extends RuntimeException {
        public SatelliteNotFoundException(int noradId) {
            super("no satellite with NORAD id " + noradId);
        }
    }

    public static class PropagationException extends RuntimeException {
        public PropagationException(int noradId, Instant at) {
            super("could not compute a position for " + noradId + " at " + at
                    + " (element set too old for that time, or object has decayed)");
        }
    }
}
