package dispatch.orbit.satellite;

import dispatch.orbit.config.OrbitProperties;
import dispatch.orbit.satellite.Dtos.IngestResult;
import dispatch.orbit.tle.TleParser;
import dispatch.orbit.tle.TleParser.ParseResult;
import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.context.event.ApplicationReadyEvent;
import org.springframework.cache.annotation.CacheEvict;
import org.springframework.cache.annotation.Caching;
import org.springframework.context.annotation.Lazy;
import org.springframework.context.event.EventListener;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

/** Loads public TLE data (e.g. CelesTrak's GP feeds) into the catalogue. */
@Service
public class TleIngestService {

    private static final Logger log = LoggerFactory.getLogger(TleIngestService.class);

    /** Arbitrary fixed key, distinct from the position refresher's. */
    private static final long STARTUP_LOAD_LOCK = 0x71E_10ADL;

    private final SatelliteRepository satellites;
    private final OrbitProperties props;
    private final JdbcTemplate jdbc;
    private TleIngestService self;

    public TleIngestService(SatelliteRepository satellites, OrbitProperties props, JdbcTemplate jdbc) {
        this.satellites = satellites;
        this.props = props;
        this.jdbc = jdbc;
    }

    /** Calls through the Spring proxy so @Transactional (which scopes the advisory lock) applies. */
    @Autowired
    void setSelf(@Lazy TleIngestService self) {
        this.self = self;
    }

    @Transactional
    @Caching(evict = {
        @CacheEvict(cacheNames = "satellite", allEntries = true),
        @CacheEvict(cacheNames = "trajectory", allEntries = true),
        @CacheEvict(cacheNames = "nearby", allEntries = true)
    })
    public IngestResult ingest(String tleText) {
        ParseResult parsed = TleParser.parse(tleText);
        satellites.upsertAll(parsed.records(), props.batchSize());
        return new IngestResult(parsed.records().size(), parsed.rejected(), satellites.count());
    }

    /**
     * On first start with an empty catalogue, pull from the configured source.
     *
     * <p>CelesTrak asks clients not to download the same data more than once every couple of
     * hours, and refuses repeats with HTTP 403. Every replica starts at about the same time and
     * sees the same empty table, so the download runs under a Postgres advisory lock: one
     * replica fetches, and any other replica that can't get the lock skips, because the shared
     * database is being filled for it.
     */
    @EventListener(ApplicationReadyEvent.class)
    public void loadOnStartup() {
        String url = props.tleSourceUrl();
        if (url == null || url.isBlank()) {
            return;
        }
        try {
            self.loadFromSourceOnce(url);
        } catch (RuntimeException e) {
            log.warn("startup TLE load failed: {} (POST TLEs to /api/admin/tle instead)", e.toString());
        }
    }

    /** Downloads and ingests {@code url} unless another replica is doing it or it's already loaded. */
    @Transactional
    public void loadFromSourceOnce(String url) {
        Boolean locked = jdbc.queryForObject("SELECT pg_try_advisory_xact_lock(?)", Boolean.class, STARTUP_LOAD_LOCK);
        if (!Boolean.TRUE.equals(locked)) {
            log.info("another replica is loading TLEs; skipping the download here");
            return;
        }
        // Re-check under the lock: a replica that finished a moment ago has already committed.
        long existing = satellites.count();
        if (existing > 0) {
            log.info("catalogue already has {} objects; skipping the download", existing);
            return;
        }
        try {
            HttpClient client = HttpClient.newBuilder()
                    .connectTimeout(Duration.ofSeconds(10))
                    .followRedirects(HttpClient.Redirect.NORMAL)
                    .build();
            HttpResponse<String> resp = client.send(
                    HttpRequest.newBuilder(URI.create(url)).timeout(Duration.ofSeconds(60)).GET().build(),
                    HttpResponse.BodyHandlers.ofString());
            if (resp.statusCode() != 200) {
                log.warn("TLE source returned HTTP {}; catalogue stays empty (POST TLEs to /api/admin/tle instead)",
                        resp.statusCode());
                return;
            }
            IngestResult r = ingest(resp.body()); // same transaction; nothing is cached yet at startup
            log.info("loaded {} element sets from {} ({} rejected)", r.accepted(), url, r.rejected());
        } catch (IOException e) {
            log.warn("could not load TLEs from {}: {} (POST them to /api/admin/tle instead)", url, e.toString());
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }
}
