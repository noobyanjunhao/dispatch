package dispatch.orbit.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import dispatch.orbit.satellite.Dtos.NearbyResult;
import dispatch.orbit.satellite.Dtos.SatelliteDetail;
import dispatch.orbit.satellite.Dtos.Trajectory;
import java.time.Duration;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.boot.autoconfigure.cache.RedisCacheManagerBuilderCustomizer;
import org.springframework.cache.Cache;
import org.springframework.cache.annotation.CachingConfigurer;
import org.springframework.cache.annotation.EnableCaching;
import org.springframework.cache.interceptor.CacheErrorHandler;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.data.redis.cache.RedisCacheConfiguration;
import org.springframework.data.redis.serializer.Jackson2JsonRedisSerializer;
import org.springframework.data.redis.serializer.RedisSerializationContext.SerializationPair;

@Configuration
@EnableCaching
public class CacheConfig implements CachingConfigurer {

    private static final Logger log = LoggerFactory.getLogger(CacheConfig.class);

    /** One typed JSON serializer and TTL per cache. */
    @Bean
    RedisCacheManagerBuilderCustomizer orbitCaches(ObjectMapper mapper, OrbitProperties props) {
        return builder -> builder
                .withCacheConfiguration("satellite", typed(mapper, SatelliteDetail.class, props.cacheTtl().satellite()))
                .withCacheConfiguration("trajectory", typed(mapper, Trajectory.class, props.cacheTtl().trajectory()))
                .withCacheConfiguration("nearby", typed(mapper, NearbyResult.class, props.cacheTtl().nearby()));
    }

    private static <T> RedisCacheConfiguration typed(ObjectMapper mapper, Class<T> type, Duration ttl) {
        return RedisCacheConfiguration.defaultCacheConfig()
                .entryTtl(ttl)
                .disableCachingNullValues()
                .prefixCacheNameWith("orbit:")
                .serializeValuesWith(SerializationPair.fromSerializer(new Jackson2JsonRedisSerializer<>(mapper, type)));
    }

    /** A Redis outage degrades to uncached reads instead of failing requests. */
    @Override
    public CacheErrorHandler errorHandler() {
        return new CacheErrorHandler() {
            @Override
            public void handleCacheGetError(RuntimeException e, Cache cache, Object key) {
                log.warn("cache get failed ({}): {}", cache.getName(), e.toString());
            }

            @Override
            public void handleCachePutError(RuntimeException e, Cache cache, Object key, Object value) {
                log.warn("cache put failed ({}): {}", cache.getName(), e.toString());
            }

            @Override
            public void handleCacheEvictError(RuntimeException e, Cache cache, Object key) {
                log.warn("cache evict failed ({}): {}", cache.getName(), e.toString());
            }

            @Override
            public void handleCacheClearError(RuntimeException e, Cache cache) {
                log.warn("cache clear failed ({}): {}", cache.getName(), e.toString());
            }
        };
    }
}
