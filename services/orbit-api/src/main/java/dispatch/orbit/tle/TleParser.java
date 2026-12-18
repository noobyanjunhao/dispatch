package dispatch.orbit.tle;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.List;

/**
 * Parses the classic three-line TLE format (name line + two element lines), as served by
 * CelesTrak's {@code FORMAT=tle} endpoints. Lines with bad checksums are rejected.
 */
public final class TleParser {

    private TleParser() {
    }

    /** Result of parsing a whole file: the good records plus a count of rejected entries. */
    public record ParseResult(List<TleRecord> records, int rejected) {
    }

    public static ParseResult parse(String text) {
        List<String> lines = text.lines().map(String::stripTrailing).filter(l -> !l.isBlank()).toList();
        List<TleRecord> out = new ArrayList<>();
        int rejected = 0;
        int i = 0;
        while (i < lines.size()) {
            String name = null;
            if (!isElementLine(lines.get(i), '1')) {
                name = lines.get(i).strip();
                i++;
            }
            if (i + 1 >= lines.size()) {
                rejected++;
                break;
            }
            String l1 = lines.get(i);
            String l2 = lines.get(i + 1);
            if (!isElementLine(l1, '1') || !isElementLine(l2, '2')) {
                rejected++;
                i++; // resynchronise on the next line
                continue;
            }
            try {
                out.add(parseRecord(name, l1, l2));
            } catch (IllegalArgumentException e) {
                rejected++;
            }
            i += 2;
        }
        return new ParseResult(out, rejected);
    }

    public static TleRecord parseRecord(String name, String line1, String line2) {
        if (line1.length() < 69 || line2.length() < 69) {
            throw new IllegalArgumentException("TLE lines must be 69 characters");
        }
        if (!checksumOk(line1) || !checksumOk(line2)) {
            throw new IllegalArgumentException("TLE checksum mismatch");
        }
        int norad = Integer.parseInt(line1.substring(2, 7).strip());
        int norad2 = Integer.parseInt(line2.substring(2, 7).strip());
        if (norad != norad2) {
            throw new IllegalArgumentException("catalog numbers differ between lines");
        }
        String intl = line1.substring(9, 17).strip();
        Instant epoch = parseEpoch(line1.substring(18, 32).strip());
        double incl = Double.parseDouble(line2.substring(8, 16).strip());
        double ecc = Double.parseDouble("0." + line2.substring(26, 33).strip());
        double meanMotion = Double.parseDouble(line2.substring(52, 63).strip());
        String cleanName = (name == null || name.isBlank()) ? String.valueOf(norad) : stripLineZero(name);
        return new TleRecord(norad, cleanName, intl, epoch, incl, ecc, meanMotion,
                line1.substring(0, 69), line2.substring(0, 69));
    }

    /** TLE epoch "YYDDD.DDDDDDDD": two-digit year (57-99 = 19xx) and fractional day of year. */
    static Instant parseEpoch(String s) {
        int yy = Integer.parseInt(s.substring(0, 2));
        int year = yy < 57 ? 2000 + yy : 1900 + yy;
        double dayOfYear = Double.parseDouble(s.substring(2));
        Instant start = LocalDate.of(year, 1, 1).atStartOfDay(ZoneOffset.UTC).toInstant();
        long micros = Math.round((dayOfYear - 1.0) * 86_400_000_000L);
        return start.plus(Duration.ofNanos(micros * 1000));
    }

    /** Modulo-10 checksum: digits count as themselves, '-' counts as 1, everything else 0. */
    static boolean checksumOk(String line) {
        int sum = 0;
        for (int k = 0; k < 68; k++) {
            char c = line.charAt(k);
            if (Character.isDigit(c)) {
                sum += c - '0';
            } else if (c == '-') {
                sum += 1;
            }
        }
        return Character.isDigit(line.charAt(68)) && sum % 10 == line.charAt(68) - '0';
    }

    private static boolean isElementLine(String line, char number) {
        return line.length() >= 69 && line.charAt(0) == number && line.charAt(1) == ' ';
    }

    private static String stripLineZero(String name) {
        // Some sources prefix the name line with "0 ".
        return name.startsWith("0 ") ? name.substring(2).strip() : name.strip();
    }
}
