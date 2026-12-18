package dispatch.orbit.propagation;

/** WGS-84 helpers. */
public final class Geodesy {

    public static final double WGS84_A_KM = 6378.137;
    private static final double WGS84_F = 1.0 / 298.257223563;
    private static final double E2 = WGS84_F * (2 - WGS84_F);

    private Geodesy() {
    }

    /** Geodetic latitude/longitude (degrees) and height (km) to ECEF (km). */
    public static double[] toEcef(double latDeg, double lonDeg, double altKm) {
        double lat = Math.toRadians(latDeg);
        double lon = Math.toRadians(lonDeg);
        double sinLat = Math.sin(lat);
        double n = WGS84_A_KM / Math.sqrt(1 - E2 * sinLat * sinLat);
        double x = (n + altKm) * Math.cos(lat) * Math.cos(lon);
        double y = (n + altKm) * Math.cos(lat) * Math.sin(lon);
        double z = (n * (1 - E2) + altKm) * sinLat;
        return new double[] {x, y, z};
    }

    /** Wraps a longitude in degrees into [-180, 180). */
    public static double normalizeLongitude(double lonDeg) {
        double l = ((lonDeg + 180.0) % 360.0 + 360.0) % 360.0 - 180.0;
        return l == 180.0 ? -180.0 : l;
    }
}
