package dispatch.orbit.tle;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.time.Instant;
import org.junit.jupiter.api.Test;

class TleParserTest {

    // Public element set for the ISS from CelesTrak (catalog 25544).
    static final String ISS_NAME = "ISS (ZARYA)";
    static final String ISS_L1 = "1 25544U 98067A   26351.51417285  .00004360  00000+0  84590-4 0  9992";
    static final String ISS_L2 = "2 25544  51.6314 112.7510 0006962 138.7436 221.4080 15.49907948600171";

    @Test
    void parsesFieldsFromThreeLineFormat() {
        TleRecord r = TleParser.parseRecord(ISS_NAME, ISS_L1, ISS_L2);

        assertThat(r.noradId()).isEqualTo(25544);
        assertThat(r.name()).isEqualTo("ISS (ZARYA)");
        assertThat(r.intlDesignator()).isEqualTo("98067A");
        assertThat(r.inclinationDeg()).isEqualTo(51.6314);
        assertThat(r.eccentricity()).isEqualTo(0.0006962);
        assertThat(r.meanMotionRevPerDay()).isEqualTo(15.49907948);
        assertThat(r.periodMinutes()).isBetween(92.0, 94.0);
    }

    @Test
    void epochIsDayOfYearInUtc() {
        // Day 351.5 of 2026 = 17 Dec 2026, 12:20:24 UTC (approximately).
        Instant e = TleParser.parseEpoch("26351.51417285");
        assertThat(e).isBetween(Instant.parse("2026-12-17T12:20:00Z"), Instant.parse("2026-12-17T12:21:00Z"));
        assertThat(TleParser.parseEpoch("99001.00000000")).isEqualTo(Instant.parse("1999-01-01T00:00:00Z"));
    }

    @Test
    void rejectsBadChecksum() {
        String corrupted = ISS_L1.substring(0, 68) + "0";
        assertThatThrownBy(() -> TleParser.parseRecord(ISS_NAME, corrupted, ISS_L2))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("checksum");
    }

    @Test
    void parsesFileAndCountsRejects() {
        String text = String.join("\n",
                ISS_NAME, ISS_L1, ISS_L2,
                "BROKEN", ISS_L1.substring(0, 68) + "0", ISS_L2,
                "", // blank lines are ignored
                ISS_L1, ISS_L2); // two-line format without a name
        TleParser.ParseResult result = TleParser.parse(text);

        assertThat(result.records()).hasSize(2);
        assertThat(result.records().get(1).name()).isEqualTo("25544");
        assertThat(result.rejected()).isEqualTo(1);
    }
}
