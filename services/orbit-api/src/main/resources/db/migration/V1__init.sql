CREATE EXTENSION IF NOT EXISTS postgis;

-- Latest element set per catalogued object.
CREATE TABLE satellite (
    norad_id          INTEGER PRIMARY KEY,
    name              TEXT        NOT NULL,
    intl_designator   TEXT        NOT NULL,
    epoch             TIMESTAMPTZ NOT NULL,
    inclination_deg   DOUBLE PRECISION NOT NULL,
    eccentricity      DOUBLE PRECISION NOT NULL,
    mean_motion       DOUBLE PRECISION NOT NULL,
    tle_line1         TEXT        NOT NULL,
    tle_line2         TEXT        NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX satellite_name_idx ON satellite (lower(name) text_pattern_ops);

-- Position snapshot, refreshed on a schedule by PositionRefresher.
-- `subpoint` is the ground point under the satellite (2D geography), used with a GiST
-- index to prefilter spatial queries; x/y/z hold the exact Earth-fixed position for the
-- final 3D distance check.
CREATE TABLE satellite_position (
    norad_id      INTEGER PRIMARY KEY REFERENCES satellite (norad_id) ON DELETE CASCADE,
    computed_at   TIMESTAMPTZ      NOT NULL,
    subpoint      GEOGRAPHY(POINT, 4326) NOT NULL,
    latitude_deg  DOUBLE PRECISION NOT NULL,
    longitude_deg DOUBLE PRECISION NOT NULL,
    altitude_km   DOUBLE PRECISION NOT NULL,
    x_km          DOUBLE PRECISION NOT NULL,
    y_km          DOUBLE PRECISION NOT NULL,
    z_km          DOUBLE PRECISION NOT NULL,
    speed_kms     DOUBLE PRECISION NOT NULL
);

CREATE INDEX satellite_position_subpoint_gix ON satellite_position USING GIST (subpoint);
