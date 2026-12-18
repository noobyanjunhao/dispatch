package dispatch.orbit.tle;

import java.time.Instant;

/**
 * One two-line element set, plus the fields we index on.
 *
 * @param noradId         NORAD catalog number
 * @param name            object name (line 0); falls back to the catalog number
 * @param intlDesignator  international designator, e.g. "98067A"
 * @param epoch           element set epoch
 * @param inclinationDeg  orbital inclination in degrees
 * @param eccentricity    orbital eccentricity
 * @param meanMotionRevPerDay mean motion in revolutions per day
 * @param line1           raw TLE line 1
 * @param line2           raw TLE line 2
 */
public record TleRecord(
        int noradId,
        String name,
        String intlDesignator,
        Instant epoch,
        double inclinationDeg,
        double eccentricity,
        double meanMotionRevPerDay,
        String line1,
        String line2) {

    /** Approximate orbital period in minutes. */
    public double periodMinutes() {
        return 1440.0 / meanMotionRevPerDay;
    }
}
