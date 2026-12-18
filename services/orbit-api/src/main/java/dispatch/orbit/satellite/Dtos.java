package dispatch.orbit.satellite;

import java.time.Instant;
import java.util.List;

/** API response types. Records so they serialise cleanly to JSON and into the Redis cache. */
public final class Dtos {

    private Dtos() {
    }

    public record SatelliteSummary(
            int noradId,
            String name,
            String intlDesignator,
            Instant epoch,
            double inclinationDeg,
            double eccentricity,
            double periodMinutes) {
    }

    public record SatelliteDetail(
            int noradId,
            String name,
            String intlDesignator,
            Instant epoch,
            double inclinationDeg,
            double eccentricity,
            double meanMotionRevPerDay,
            double periodMinutes,
            String tleLine1,
            String tleLine2) {
    }

    public record Position(
            int noradId,
            Instant at,
            double latitudeDeg,
            double longitudeDeg,
            double altitudeKm,
            double speedKms) {
    }

    public record TrajectoryPoint(Instant at, double latitudeDeg, double longitudeDeg, double altitudeKm) {
    }

    public record Trajectory(int noradId, Instant start, int stepSeconds, List<TrajectoryPoint> points) {
    }

    public record NearbySatellite(
            int noradId,
            String name,
            double latitudeDeg,
            double longitudeDeg,
            double altitudeKm,
            double distanceKm) {
    }

    /**
     * @param asOf     time of the position snapshot the answer is based on
     * @param strategy "indexed" (PostGIS snapshot) or "scan" (propagate every object on request)
     */
    public record NearbyResult(
            Instant asOf,
            String strategy,
            double centerLatitudeDeg,
            double centerLongitudeDeg,
            double centerAltitudeKm,
            double radiusKm,
            List<NearbySatellite> satellites) {
    }

    public record PositionSnapshot(
            int noradId,
            String name,
            Instant computedAt,
            double latitudeDeg,
            double longitudeDeg,
            double altitudeKm,
            double xKm,
            double yKm,
            double zKm,
            double speedKms) {
    }

    public record IngestResult(int accepted, int rejected, long totalSatellites) {
    }

    public record RefreshResult(boolean ran, int propagated, int failed, long millis) {
    }
}
