package dispatch.orbit.config;

import java.time.Duration;
import org.springframework.boot.context.properties.ConfigurationProperties;
import org.springframework.boot.context.properties.bind.DefaultValue;

/**
 * @param tleSourceUrl  where to fetch TLEs on startup when the catalogue is empty (blank = don't)
 * @param batchSize     JDBC batch size for bulk upserts
 * @param maxTrajectoryPoints upper bound on points per trajectory request
 * @param maxNearbyResults    upper bound on results per nearby request
 * @param cacheTtl      TTLs for the Redis caches
 */
@ConfigurationProperties(prefix = "orbit")
public record OrbitProperties(
        @DefaultValue("") String tleSourceUrl,
        @DefaultValue("1000") int batchSize,
        @DefaultValue("2000") int maxTrajectoryPoints,
        @DefaultValue("500") int maxNearbyResults,
        @DefaultValue CacheTtl cacheTtl) {

    public record CacheTtl(
            @DefaultValue("1h") Duration satellite,
            @DefaultValue("1h") Duration trajectory,
            @DefaultValue("15s") Duration nearby) {
    }
}
