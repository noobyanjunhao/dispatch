package dispatch.orbit.satellite;

import dispatch.orbit.satellite.Dtos.IngestResult;
import dispatch.orbit.satellite.Dtos.NearbyResult;
import dispatch.orbit.satellite.Dtos.Position;
import dispatch.orbit.satellite.Dtos.PositionSnapshot;
import dispatch.orbit.satellite.Dtos.RefreshResult;
import dispatch.orbit.satellite.Dtos.SatelliteDetail;
import dispatch.orbit.satellite.Dtos.SatelliteSummary;
import dispatch.orbit.satellite.Dtos.Trajectory;
import jakarta.validation.constraints.DecimalMax;
import jakarta.validation.constraints.DecimalMin;
import jakarta.validation.constraints.Max;
import jakarta.validation.constraints.Min;
import java.time.Instant;
import java.util.List;
import org.springframework.http.MediaType;
import org.springframework.validation.annotation.Validated;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/api")
@Validated
public class SatelliteController {

    private final SatelliteService service;
    private final TleIngestService ingest;
    private final PositionRefresher refresher;

    public SatelliteController(SatelliteService service, TleIngestService ingest, PositionRefresher refresher) {
        this.service = service;
        this.ingest = ingest;
        this.refresher = refresher;
    }

    @GetMapping("/satellites")
    public List<SatelliteSummary> search(
            @RequestParam(required = false) String name,
            @RequestParam(defaultValue = "50") @Min(1) @Max(500) int limit,
            @RequestParam(defaultValue = "0") @Min(0) int offset) {
        return service.search(name, limit, offset);
    }

    @GetMapping("/satellites/{noradId}")
    public SatelliteDetail detail(@PathVariable int noradId) {
        return service.detail(noradId);
    }

    @GetMapping("/satellites/{noradId}/position")
    public Position position(@PathVariable int noradId, @RequestParam(required = false) Instant at) {
        return service.position(noradId, at == null ? Instant.now() : at);
    }

    @GetMapping("/satellites/{noradId}/trajectory")
    public Trajectory trajectory(
            @PathVariable int noradId,
            @RequestParam(required = false) Instant start,
            @RequestParam(defaultValue = "90") @Min(1) @Max(10080) int minutes,
            @RequestParam(defaultValue = "60") @Min(1) @Max(3600) int stepSeconds) {
        Instant s = start == null ? Instant.now() : start;
        // Align to the step so nearby-in-time requests hit the same cache entry.
        Instant aligned = Instant.ofEpochSecond(Math.floorDiv(s.getEpochSecond(), stepSeconds) * stepSeconds);
        int points = service.clampTrajectoryPoints(minutes * 60 / stepSeconds + 1);
        return service.trajectory(noradId, aligned, stepSeconds, points);
    }

    @GetMapping("/satellites/{noradId}/nearby")
    public NearbyResult nearSatellite(
            @PathVariable int noradId,
            @RequestParam(defaultValue = "500") @DecimalMin("0.1") @DecimalMax("20000") double radiusKm,
            @RequestParam(defaultValue = "50") int limit) {
        return service.nearSatellite(noradId, radiusKm, service.clampNearbyLimit(limit));
    }

    /**
     * Objects within {@code radiusKm} (straight line) of a point. {@code strategy=scan} runs the
     * unindexed baseline for comparison.
     */
    @GetMapping("/nearby")
    public NearbyResult nearPoint(
            @RequestParam @DecimalMin("-90") @DecimalMax("90") double lat,
            @RequestParam @DecimalMin("-180") @DecimalMax("180") double lon,
            @RequestParam(defaultValue = "0") @DecimalMin("-1") @DecimalMax("100000") double altKm,
            @RequestParam(defaultValue = "1000") @DecimalMin("0.1") @DecimalMax("20000") double radiusKm,
            @RequestParam(defaultValue = "50") int limit,
            @RequestParam(defaultValue = "indexed") String strategy) {
        int n = service.clampNearbyLimit(limit);
        if ("scan".equalsIgnoreCase(strategy)) {
            return service.nearPointByScan(lat, lon, altKm, radiusKm, n);
        }
        // Round the centre to ~1 km so nearby requests share cache entries.
        return service.nearPoint(round(lat, 2), round(lon, 2), round(altKm, 0), radiusKm, n);
    }

    /** Bulk snapshot of current positions, paged. Used by the network simulator. */
    @GetMapping("/positions")
    public List<PositionSnapshot> positions(
            @RequestParam(defaultValue = "1000") @Min(1) @Max(20000) int limit,
            @RequestParam(defaultValue = "0") @Min(0) int offset) {
        return service.snapshot(limit, offset);
    }

    @PostMapping(path = "/admin/tle", consumes = MediaType.TEXT_PLAIN_VALUE)
    public IngestResult ingest(@RequestBody String body) {
        IngestResult r = ingest.ingest(body);
        refresher.refreshNow();
        return r;
    }

    @PostMapping("/admin/refresh")
    public RefreshResult refresh() {
        return refresher.refreshNow();
    }

    private static double round(double v, int places) {
        double f = Math.pow(10, places);
        return Math.round(v * f) / f;
    }
}
