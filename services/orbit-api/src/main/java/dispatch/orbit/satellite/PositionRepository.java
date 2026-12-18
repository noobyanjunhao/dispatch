package dispatch.orbit.satellite;

import dispatch.orbit.propagation.GeoPosition;
import dispatch.orbit.satellite.Dtos.NearbySatellite;
import dispatch.orbit.satellite.Dtos.PositionSnapshot;
import java.sql.Timestamp;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Repository;

@Repository
public class PositionRepository {

    private static final String UPSERT = """
            INSERT INTO satellite_position (norad_id, computed_at, subpoint, latitude_deg, longitude_deg,
                                            altitude_km, x_km, y_km, z_km, speed_kms)
            VALUES (?, ?, ST_SetSRID(ST_MakePoint(?, ?), 4326)::geography, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT (norad_id) DO UPDATE SET
                computed_at = EXCLUDED.computed_at,
                subpoint = EXCLUDED.subpoint,
                latitude_deg = EXCLUDED.latitude_deg,
                longitude_deg = EXCLUDED.longitude_deg,
                altitude_km = EXCLUDED.altitude_km,
                x_km = EXCLUDED.x_km,
                y_km = EXCLUDED.y_km,
                z_km = EXCLUDED.z_km,
                speed_kms = EXCLUDED.speed_kms
            """;

    /**
     * Two-stage nearby query. Stage 1 uses the GiST index on the ground subpoint: two objects
     * whose straight-line distance is d can't have subpoints more than (pi/2)*d apart along the
     * surface, so ST_DWithin with that radius never drops a true match. Stage 2 applies the exact
     * 3D Earth-fixed distance.
     */
    private static final String NEARBY = """
            SELECT p.norad_id, s.name, p.latitude_deg, p.longitude_deg, p.altitude_km, p.computed_at,
                   sqrt(power(p.x_km - ?, 2) + power(p.y_km - ?, 2) + power(p.z_km - ?, 2)) AS distance_km
            FROM satellite_position p
            JOIN satellite s ON s.norad_id = p.norad_id
            WHERE ST_DWithin(p.subpoint, ST_SetSRID(ST_MakePoint(?, ?), 4326)::geography, ?)
              AND p.norad_id <> ?
              AND sqrt(power(p.x_km - ?, 2) + power(p.y_km - ?, 2) + power(p.z_km - ?, 2)) <= ?
            ORDER BY distance_km
            LIMIT ?
            """;

    private final JdbcTemplate jdbc;

    public PositionRepository(JdbcTemplate jdbc) {
        this.jdbc = jdbc;
    }

    public void upsertAll(List<Map.Entry<Integer, GeoPosition>> positions, int batchSize) {
        jdbc.batchUpdate(UPSERT, positions, batchSize, (ps, e) -> {
            GeoPosition p = e.getValue();
            ps.setInt(1, e.getKey());
            ps.setTimestamp(2, Timestamp.from(p.at()));
            ps.setDouble(3, p.longitudeDeg());
            ps.setDouble(4, p.latitudeDeg());
            ps.setDouble(5, p.latitudeDeg());
            ps.setDouble(6, p.longitudeDeg());
            ps.setDouble(7, p.altitudeKm());
            ps.setDouble(8, p.xKm());
            ps.setDouble(9, p.yKm());
            ps.setDouble(10, p.zKm());
            ps.setDouble(11, p.speedKms());
        });
    }

    /** Removes snapshots for objects that could not be propagated this round. */
    public int deleteOlderThan(Timestamp cutoff) {
        return jdbc.update("DELETE FROM satellite_position WHERE computed_at < ?", cutoff);
    }

    /**
     * Satellites within {@code radiusKm} (straight line) of the Earth-fixed point (x, y, z), whose
     * ground subpoint is at (lat, lon).
     */
    public List<NearbySatellite> nearby(double lat, double lon, double[] ecef, double radiusKm,
                                        int excludeNoradId, int limit) {
        // pi/2 bound plus slack for Earth's flattening and geodetic-vs-geocentric latitude.
        double prefilterMeters = (radiusKm * (Math.PI / 2) * 1.01 + 50.0) * 1000.0;
        return jdbc.query(NEARBY,
                (rs, i) -> new NearbySatellite(
                        rs.getInt("norad_id"),
                        rs.getString("name"),
                        rs.getDouble("latitude_deg"),
                        rs.getDouble("longitude_deg"),
                        rs.getDouble("altitude_km"),
                        rs.getDouble("distance_km")),
                ecef[0], ecef[1], ecef[2],
                lon, lat, prefilterMeters,
                excludeNoradId,
                ecef[0], ecef[1], ecef[2], radiusKm,
                limit);
    }

    public Optional<PositionSnapshot> findById(int noradId) {
        return jdbc.query(SNAPSHOT_SELECT + " WHERE p.norad_id = ?", PositionRepository::mapSnapshot, noradId)
                .stream().findFirst();
    }

    public List<PositionSnapshot> page(int limit, int offset) {
        return jdbc.query(SNAPSHOT_SELECT + " ORDER BY p.norad_id LIMIT ? OFFSET ?",
                PositionRepository::mapSnapshot, limit, offset);
    }

    public long count() {
        Long n = jdbc.queryForObject("SELECT count(*) FROM satellite_position", Long.class);
        return n == null ? 0 : n;
    }

    private static final String SNAPSHOT_SELECT = """
            SELECT p.norad_id, s.name, p.computed_at, p.latitude_deg, p.longitude_deg, p.altitude_km,
                   p.x_km, p.y_km, p.z_km, p.speed_kms
            FROM satellite_position p JOIN satellite s ON s.norad_id = p.norad_id
            """;

    private static PositionSnapshot mapSnapshot(java.sql.ResultSet rs, int i) throws java.sql.SQLException {
        return new PositionSnapshot(
                rs.getInt("norad_id"),
                rs.getString("name"),
                rs.getTimestamp("computed_at").toInstant(),
                rs.getDouble("latitude_deg"),
                rs.getDouble("longitude_deg"),
                rs.getDouble("altitude_km"),
                rs.getDouble("x_km"),
                rs.getDouble("y_km"),
                rs.getDouble("z_km"),
                rs.getDouble("speed_kms"));
    }
}
