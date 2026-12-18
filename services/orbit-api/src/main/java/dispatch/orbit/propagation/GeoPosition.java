package dispatch.orbit.propagation;

import java.time.Instant;

/**
 * A satellite's position at an instant.
 *
 * @param at          time of the fix
 * @param latitudeDeg geodetic latitude, degrees
 * @param longitudeDeg longitude, degrees in [-180, 180)
 * @param altitudeKm  height above the ellipsoid, km
 * @param xKm         Earth-centred Earth-fixed X, km
 * @param yKm         ECEF Y, km
 * @param zKm         ECEF Z, km
 * @param speedKms    speed relative to the rotating Earth (ECEF frame), km/s
 */
public record GeoPosition(
        Instant at,
        double latitudeDeg,
        double longitudeDeg,
        double altitudeKm,
        double xKm,
        double yKm,
        double zKm,
        double speedKms) {

    public double distanceKm(double x, double y, double z) {
        double dx = xKm - x;
        double dy = yKm - y;
        double dz = zKm - z;
        return Math.sqrt(dx * dx + dy * dy + dz * dz);
    }
}
