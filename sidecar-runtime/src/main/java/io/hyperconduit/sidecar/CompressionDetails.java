package io.hyperconduit.sidecar;

import java.util.List;
import java.util.Locale;

/**
 * Optional tunnel compression declaration shared by the capability probe and telemetry.
 *
 * <p>{@code none} is the compatible default. Each compressed algorithm exposes the presets its
 * codec actually supports:
 * <ul>
 *   <li>{@code zstd}: {@code fast}, {@code balanced}, {@code better}, {@code best}</li>
 *   <li>{@code lz4}: {@code fast} and {@code hc1} through {@code hc9}</li>
 *   <li>{@code s2}: {@code fast}, {@code better}, {@code best}</li>
 *   <li>{@code lzma2}: {@code fast} (HashTable4), {@code better} (BinaryTree)</li>
 *   <li>{@code brotli}: quality {@code q0} through {@code q11}</li>
 *   <li>{@code kanzi}: levels {@code l0} through {@code l9} (default {@code l3})</li>
 * </ul>
 * A missing or malformed pair is treated as undeclared rather than as a reason to reject an
 * otherwise valid policy declaration.
 */
public record CompressionDetails(String algorithm, String preset) {

    public static final String NONE = "none";
    public static final String ZSTD = "zstd";
    public static final String LZ4 = "lz4";
    public static final String S2 = "s2";
    public static final String LZMA2 = "lzma2";
    public static final String BROTLI = "brotli";
    public static final String KANZI = "kanzi";
    public static final String FAST = "fast";
    public static final String BALANCED = "balanced";
    public static final String BETTER = "better";
    public static final String BEST = "best";
    public static final String HC1 = "hc1";
    public static final String HC2 = "hc2";
    public static final String HC3 = "hc3";
    public static final String HC4 = "hc4";
    public static final String HC5 = "hc5";
    public static final String HC6 = "hc6";
    public static final String HC7 = "hc7";
    public static final String HC8 = "hc8";
    public static final String HC9 = "hc9";
    public static final String L0 = "l0";
    public static final String L1 = "l1";
    public static final String L2 = "l2";
    public static final String L3 = "l3";
    public static final String L4 = "l4";
    public static final String L5 = "l5";
    public static final String L6 = "l6";
    public static final String L7 = "l7";
    public static final String L8 = "l8";
    public static final String L9 = "l9";

    private static final List<String> ZSTD_PRESETS = List.of(FAST, BALANCED, BETTER, BEST);
    private static final List<String> LZ4_PRESETS = List.of(
            FAST, HC1, HC2, HC3, HC4, HC5, HC6, HC7, HC8, HC9);
    private static final List<String> S2_PRESETS = List.of(FAST, BETTER, BEST);
    private static final List<String> LZMA2_PRESETS = List.of(FAST, BETTER);
    /** Brotli exposes the codec's raw quality levels; {@code q5} is the default. */
    private static final List<String> BROTLI_PRESETS = List.of(
            "q0", "q1", "q2", "q3", "q4", "q5", "q6", "q7", "q8", "q9", "q10", "q11");
    /** Kanzi exposes its encoder levels; {@code l3} is the default. */
    private static final List<String> KANZI_PRESETS = List.of(
            L0, L1, L2, L3, L4, L5, L6, L7, L8, L9);
    private static final List<String> ALL_PRESETS = List.of(
            FAST, BALANCED, BETTER, BEST,
            HC1, HC2, HC3, HC4, HC5, HC6, HC7, HC8, HC9,
            "q0", "q1", "q2", "q3", "q4", "q5", "q6", "q7", "q8", "q9", "q10", "q11",
            L0, L1, L2, L3, L4, L5, L6, L7, L8, L9);
    /** Algorithm identifiers in display/completion order; {@code none} first. */
    private static final List<String> ALGORITHMS = List.of(NONE, ZSTD, LZ4, S2, LZMA2, BROTLI, KANZI);

    public CompressionDetails {
        if (algorithm != null) {
            algorithm = algorithm.toLowerCase(Locale.ROOT);
        }
        if (preset != null) {
            preset = preset.toLowerCase(Locale.ROOT);
        }
    }

    /** Returns a normalized declaration, or {@code null} when the pair is not usable. */
    public static CompressionDetails of(String algorithm, String preset) {
        if (algorithm == null) {
            return null;
        }
        String normalizedAlgorithm = algorithm.toLowerCase(Locale.ROOT);
        if (NONE.equals(normalizedAlgorithm)) {
            return new CompressionDetails(NONE, null);
        }
        if (!isAlgorithm(normalizedAlgorithm)) {
            return null;
        }
        if (preset == null) {
            return null;
        }
        String normalizedPreset = preset.toLowerCase(Locale.ROOT);
        if (!isPresetFor(normalizedAlgorithm, normalizedPreset)) {
            return null;
        }
        return new CompressionDetails(normalizedAlgorithm, normalizedPreset);
    }

    public static boolean isAlgorithm(String value) {
        return value != null && ALGORITHMS.contains(value);
    }

    /** All algorithm identifiers in display/completion order, {@code none} first. */
    public static List<String> algorithms() {
        return ALGORITHMS;
    }

    /** True for any preset name understood by at least one compressed algorithm. */
    public static boolean isPreset(String value) {
        return value != null && ALL_PRESETS.contains(value);
    }

    /** True only when {@code preset} is available for {@code algorithm}. */
    public static boolean isPresetFor(String algorithm, String preset) {
        if (preset == null) return false;
        if (ZSTD.equals(algorithm)) return ZSTD_PRESETS.contains(preset);
        if (LZ4.equals(algorithm)) return LZ4_PRESETS.contains(preset);
        if (S2.equals(algorithm)) return S2_PRESETS.contains(preset);
        if (LZMA2.equals(algorithm)) return LZMA2_PRESETS.contains(preset);
        if (BROTLI.equals(algorithm)) return BROTLI_PRESETS.contains(preset);
        if (KANZI.equals(algorithm)) return KANZI_PRESETS.contains(preset);
        return false;
    }

    /** Presets offered for {@code algorithm}, in display order; empty for {@code none}. */
    public static List<String> presetsFor(String algorithm) {
        if (ZSTD.equals(algorithm)) return ZSTD_PRESETS;
        if (LZ4.equals(algorithm)) return LZ4_PRESETS;
        if (S2.equals(algorithm)) return S2_PRESETS;
        if (LZMA2.equals(algorithm)) return LZMA2_PRESETS;
        if (BROTLI.equals(algorithm)) return BROTLI_PRESETS;
        if (KANZI.equals(algorithm)) return KANZI_PRESETS;
        return List.of();
    }

    /**
     * Suggestions for the preset command. A selected algorithm shows exactly its own presets;
     * {@code none} or an unknown value falls back to every known preset name.
     */
    public static List<String> presetSuggestions(String algorithm) {
        List<String> presets = presetsFor(algorithm);
        return presets.isEmpty() ? ALL_PRESETS : presets;
    }

    /**
     * Default preset for a compressed algorithm. Most algorithms default to {@code fast}; Brotli
     * uses quality {@code q5}, a middle level that keeps encode cost close to the other fast
     * defaults while still improving ratio; Kanzi uses its balanced default level {@code l3}.
     */
    public static String defaultPreset(String algorithm) {
        if (BROTLI.equals(algorithm)) return "q5";
        if (KANZI.equals(algorithm)) return L3;
        return FAST;
    }

    /**
     * Returns {@code current} when it is valid for {@code algorithm}; otherwise the algorithm's
     * default preset. Used when switching algorithms so an unavailable preset never blocks a save.
     */
    public static String presetFor(String algorithm, String current) {
        String normalized = current == null ? null : current.toLowerCase(Locale.ROOT);
        return isPresetFor(algorithm, normalized) ? normalized : defaultPreset(algorithm);
    }

    /** True only when the tunnel is configured to compress. */
    public boolean enabled() {
        return algorithm != null && !NONE.equals(algorithm) && ALGORITHMS.contains(algorithm);
    }
}
