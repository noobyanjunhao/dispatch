package dispatch.orbit.satellite;

import dispatch.orbit.config.OrbitProperties;
import dispatch.orbit.propagation.GeoPosition;
import dispatch.orbit.propagation.Propagator;
import dispatch.orbit.satellite.Dtos.RefreshResult;
import dispatch.orbit.tle.TleRecord;
import java.sql.Timestamp;
import java.time.Duration;
import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.atomic.AtomicInteger;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.cache.annotation.CacheEvict;
import org.springframework.context.annotation.Lazy;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

/**
 * Propagates every catalogued object to "now" and writes the positions to PostGIS, so spatial
 * queries read an indexed snapshot instead of running SGP4 for thousands of objects per request.
 *
 * <p>With several replicas, a transaction-scoped Postgres advisory lock makes sure only one
 * replica does the work each round.
 */
@Service
public class PositionRefresher {

    private static final Logger log = LoggerFactory.getLogger(PositionRefresher.class);
    private static final long LOCK_KEY = 0x0_5A7E_11_7EL; // arbitrary, fixed per application

    private final SatelliteRepository satellites;
    private final PositionRepository positions;
    private final Propagator propagator;
    private final JdbcTemplate jdbc;
    private final OrbitProperties props;
    private final Duration interval;
    private PositionRefresher self;

    public PositionRefresher(SatelliteRepository satellites, PositionRepository positions, Propagator propagator,
                             JdbcTemplate jdbc, OrbitProperties props,
                             @Value("${orbit.refresh.interval:30s}") Duration interval) {
        this.satellites = satellites;
        this.positions = positions;
        this.propagator = propagator;
        this.jdbc = jdbc;
        this.props = props;
        this.interval = interval;
    }

    /**
     * Internal calls go through the Spring proxy so @Transactional (which scopes the advisory
     * lock) and @CacheEvict actually apply.
     */
    @Autowired
    void setSelf(@Lazy PositionRefresher self) {
        this.self = self;
    }

    private PositionRefresher self() {
        return self;
    }

    @Scheduled(initialDelayString = "${orbit.refresh.initial-delay:5s}", fixedDelayString = "${orbit.refresh.interval:30s}")
    public void scheduledRefresh() {
        try {
            RefreshResult r = self().refresh(false);
            if (r.ran()) {
                log.info("refreshed {} positions ({} failed) in {} ms", r.propagated(), r.failed(), r.millis());
            }
        } catch (RuntimeException e) {
            log.warn("position refresh failed: {}", e.toString());
        }
    }

    /** Refreshes unconditionally (unless another replica is refreshing right now). */
    public RefreshResult refreshNow() {
        return self().refresh(true);
    }

    /**
     * @param force when false, skip if another replica already refreshed within half an
     *              interval, so N replicas still do roughly one refresh per interval between them
     */
    @Transactional
    @CacheEvict(cacheNames = "nearby", allEntries = true)
    public RefreshResult refresh(boolean force) {
        Boolean locked = jdbc.queryForObject("SELECT pg_try_advisory_xact_lock(?)", Boolean.class, LOCK_KEY);
        if (!Boolean.TRUE.equals(locked)) {
            return new RefreshResult(false, 0, 0, 0);
        }
        if (!force) {
            Timestamp latest = jdbc.queryForObject("SELECT max(computed_at) FROM satellite_position", Timestamp.class);
            if (latest != null && latest.toInstant().isAfter(Instant.now().minus(interval.dividedBy(2)))) {
                return new RefreshResult(false, 0, 0, 0);
            }
        }
        long t0 = System.nanoTime();
        Instant now = Instant.now();
        List<TleRecord> all = satellites.findAll();
        AtomicInteger failed = new AtomicInteger();
        List<Map.Entry<Integer, GeoPosition>> fixes = all.parallelStream()
                .map(tle -> {
                    Optional<GeoPosition> p = propagator.propagate(tle, now);
                    if (p.isEmpty()) {
                        failed.incrementAndGet();
                    }
                    return p.map(pos -> Map.entry(tle.noradId(), pos));
                })
                .flatMap(Optional::stream)
                .toList();
        positions.upsertAll(fixes, props.batchSize());
        positions.deleteOlderThan(Timestamp.from(now));
        return new RefreshResult(true, fixes.size(), failed.get(), (System.nanoTime() - t0) / 1_000_000);
    }
}
