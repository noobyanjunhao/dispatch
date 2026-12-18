package dispatch.orbit.satellite;

import dispatch.orbit.tle.TleRecord;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Timestamp;
import java.util.List;
import java.util.Optional;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Repository;

@Repository
public class SatelliteRepository {

    private static final String COLUMNS =
            "norad_id, name, intl_designator, epoch, inclination_deg, eccentricity, mean_motion, tle_line1, tle_line2";

    private static final String UPSERT = """
            INSERT INTO satellite (norad_id, name, intl_designator, epoch, inclination_deg, eccentricity,
                                   mean_motion, tle_line1, tle_line2, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, now())
            ON CONFLICT (norad_id) DO UPDATE SET
                name = EXCLUDED.name,
                intl_designator = EXCLUDED.intl_designator,
                epoch = EXCLUDED.epoch,
                inclination_deg = EXCLUDED.inclination_deg,
                eccentricity = EXCLUDED.eccentricity,
                mean_motion = EXCLUDED.mean_motion,
                tle_line1 = EXCLUDED.tle_line1,
                tle_line2 = EXCLUDED.tle_line2,
                updated_at = now()
            WHERE satellite.epoch <= EXCLUDED.epoch
            """;

    private final JdbcTemplate jdbc;

    public SatelliteRepository(JdbcTemplate jdbc) {
        this.jdbc = jdbc;
    }

    /** Upserts in JDBC batches; older element sets never replace newer ones. */
    public void upsertAll(List<TleRecord> records, int batchSize) {
        jdbc.batchUpdate(UPSERT, records, batchSize, (ps, r) -> {
            ps.setInt(1, r.noradId());
            ps.setString(2, r.name());
            ps.setString(3, r.intlDesignator());
            ps.setTimestamp(4, Timestamp.from(r.epoch()));
            ps.setDouble(5, r.inclinationDeg());
            ps.setDouble(6, r.eccentricity());
            ps.setDouble(7, r.meanMotionRevPerDay());
            ps.setString(8, r.line1());
            ps.setString(9, r.line2());
        });
    }

    public Optional<TleRecord> findById(int noradId) {
        return jdbc.query("SELECT " + COLUMNS + " FROM satellite WHERE norad_id = ?", SatelliteRepository::map, noradId)
                .stream().findFirst();
    }

    public List<TleRecord> findAll() {
        return jdbc.query("SELECT " + COLUMNS + " FROM satellite ORDER BY norad_id", SatelliteRepository::map);
    }

    public List<TleRecord> search(String namePrefix, int limit, int offset) {
        if (namePrefix == null || namePrefix.isBlank()) {
            return jdbc.query("SELECT " + COLUMNS + " FROM satellite ORDER BY norad_id LIMIT ? OFFSET ?",
                    SatelliteRepository::map, limit, offset);
        }
        String pattern = namePrefix.strip().toLowerCase().replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_") + "%";
        return jdbc.query("SELECT " + COLUMNS + " FROM satellite WHERE lower(name) LIKE ? ORDER BY name LIMIT ? OFFSET ?",
                SatelliteRepository::map, pattern, limit, offset);
    }

    public long count() {
        Long n = jdbc.queryForObject("SELECT count(*) FROM satellite", Long.class);
        return n == null ? 0 : n;
    }

    private static TleRecord map(ResultSet rs, int row) throws SQLException {
        return new TleRecord(
                rs.getInt("norad_id"),
                rs.getString("name"),
                rs.getString("intl_designator"),
                rs.getTimestamp("epoch").toInstant(),
                rs.getDouble("inclination_deg"),
                rs.getDouble("eccentricity"),
                rs.getDouble("mean_motion"),
                rs.getString("tle_line1"),
                rs.getString("tle_line2"));
    }
}
