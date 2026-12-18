package dispatch.orbit.satellite;

import dispatch.orbit.config.OrbitProperties;
import dispatch.orbit.satellite.Dtos.IngestResult;
import dispatch.orbit.tle.TleParser;
import dispatch.orbit.tle.TleParser.ParseResult;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.boot.context.event.ApplicationReadyEvent;
import org.springframework.cache.annotation.CacheEvict;
import org.springframework.cache.annotation.Caching;
import org.springframework.context.event.EventListener;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

/** Loads public TLE data (e.g. CelesTrak's GP feeds) into the catalogue. */
@Service
public class TleIngestService {

    private static final Logger log = LoggerFactory.getLogger(TleIngestService.class);

    private final SatelliteRepository satellites;
    private final OrbitProperties props;

    public TleIngestService(SatelliteRepository satellites, OrbitProperties props) {
        this.satellites = satellites;
        this.props = props;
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
     * On first start with an empty catalogue, pull from the configured source. CelesTrak asks
     * clients not to re-download the same data more than once every couple of hours, so this
     * only runs when there's nothing loaded yet.
     */
    @EventListener(ApplicationReadyEvent.class)
    public void loadOnStartup() {
        String url = props.tleSourceUrl();
        if (url == null || url.isBlank() || satellites.count() > 0) {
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
                log.warn("TLE source returned HTTP {}; catalogue stays empty", resp.statusCode());
                return;
            }
            IngestResult r = ingest(resp.body());
            log.info("loaded {} element sets from {} ({} rejected)", r.accepted(), url, r.rejected());
        } catch (Exception e) {
            if (e instanceof InterruptedException) {
                Thread.currentThread().interrupt();
            }
            log.warn("could not load TLEs from {}: {} (POST them to /api/admin/tle instead)", url, e.toString());
        }
    }
}
