package io.hyperconduit.sidecar;

import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/** Per-algorithm preset rules shared by config, commands, discovery, telemetry and the bridge. */
class CompressionDetailsTest {

    @Test
    void noneIsAlwaysDisabledAndCarriesNoPreset() {
        CompressionDetails none = CompressionDetails.of("NONE", "best");
        assertEquals(CompressionDetails.NONE, none.algorithm());
        assertNull(none.preset());
        assertFalse(none.enabled());
        assertEquals(CompressionDetails.NONE, CompressionDetails.of("none", null).algorithm());
    }

    @Test
    void zstdAcceptsItsFourLevels() {
        for (String preset : List.of("fast", "balanced", "better", "best")) {
            CompressionDetails details = CompressionDetails.of("ZSTD", preset);
            assertEquals("zstd", details.algorithm());
            assertEquals(preset, details.preset());
            assertTrue(details.enabled());
        }
        assertNull(CompressionDetails.of("zstd", null));
        assertNull(CompressionDetails.of("zstd", "hc1"));
        assertNull(CompressionDetails.of("zstd", "turbo"));
    }

    @Test
    void lz4AcceptsFastAndHc1ThroughHc9Only() {
        assertEquals("fast", CompressionDetails.of("lz4", "fast").preset());
        for (int level = 1; level <= 9; level++) {
            String preset = "hc" + level;
            CompressionDetails details = CompressionDetails.of("LZ4", preset);
            assertEquals("lz4", details.algorithm());
            assertEquals(preset, details.preset());
            assertTrue(details.enabled());
        }
        assertNull(CompressionDetails.of("lz4", "balanced"));
        assertNull(CompressionDetails.of("lz4", "best"));
        assertNull(CompressionDetails.of("lz4", "hc0"));
        assertNull(CompressionDetails.of("lz4", "hc10"));
        assertNull(CompressionDetails.of("lz4", null));
    }

    @Test
    void s2AcceptsFastBetterAndBest() {
        for (String preset : List.of("fast", "better", "best")) {
            CompressionDetails details = CompressionDetails.of("s2", preset);
            assertEquals("s2", details.algorithm());
            assertEquals(preset, details.preset());
            assertTrue(details.enabled());
        }
        assertNull(CompressionDetails.of("s2", "balanced"));
        assertNull(CompressionDetails.of("s2", "hc1"));
        assertNull(CompressionDetails.of("s2", null));
    }

    @Test
    void lzma2ExposesBothMatchers() {
        CompressionDetails fast = CompressionDetails.of("lzma2", "fast");
        assertEquals("lzma2", fast.algorithm());
        assertEquals("fast", fast.preset());
        assertTrue(fast.enabled());

        assertTrue(CompressionDetails.of("lzma2", "better").enabled());

        assertNull(CompressionDetails.of("lzma2", "best"));
        assertNull(CompressionDetails.of("lzma2", "hc9"));
        assertNull(CompressionDetails.of("lzma2", null));
    }

    @Test
    void brotliAcceptsQualityZeroThroughEleven() {
        for (int quality = 0; quality <= 11; quality++) {
            String preset = "q" + quality;
            CompressionDetails details = CompressionDetails.of("BROTLI", preset);
            assertEquals("brotli", details.algorithm());
            assertEquals(preset, details.preset());
            assertTrue(details.enabled());
        }
        assertNull(CompressionDetails.of("brotli", "q12"));
        assertNull(CompressionDetails.of("brotli", "fast"));
        assertNull(CompressionDetails.of("brotli", "q"));
        assertNull(CompressionDetails.of("brotli", null));
    }

    @Test
    void kanziAcceptsLevelZeroThroughNineAndDefaultsToLevelThree() {
        for (int level = 0; level <= 9; level++) {
            String preset = "l" + level;
            CompressionDetails details = CompressionDetails.of("KANZI", preset);
            assertEquals("kanzi", details.algorithm());
            assertEquals(preset, details.preset());
            assertTrue(details.enabled());
        }
        assertNull(CompressionDetails.of("kanzi", "l10"));
        assertNull(CompressionDetails.of("kanzi", "l"));
        assertNull(CompressionDetails.of("kanzi", "fast"));
        assertNull(CompressionDetails.of("kanzi", null));
        assertEquals("l3", CompressionDetails.defaultPreset("kanzi"));
    }

    @Test
    void unknownAlgorithmsAreRejected() {
        assertFalse(CompressionDetails.isAlgorithm("gzip"));
        assertNull(CompressionDetails.of("gzip", "fast"));
        assertNull(CompressionDetails.of(null, "fast"));
    }

    @Test
    void switchingAlgorithmsFallsBackToTheAlgorithmDefault() {
        assertEquals("fast", CompressionDetails.presetFor("lz4", "best"));
        assertEquals("hc9", CompressionDetails.presetFor("lz4", "hc9"));
        assertEquals("best", CompressionDetails.presetFor("zstd", "best"));
        assertEquals("better", CompressionDetails.presetFor("s2", "better"));
        assertEquals("fast", CompressionDetails.presetFor("s2", "hc1"));
        assertEquals("better", CompressionDetails.presetFor("lzma2", "better"));
        assertEquals("fast", CompressionDetails.presetFor("lzma2", "best"));
        assertEquals("q5", CompressionDetails.presetFor("brotli", "fast"),
                "Brotli's default quality is q5, not fast");
        assertEquals("q11", CompressionDetails.presetFor("brotli", "q11"));
        assertEquals("l3", CompressionDetails.presetFor("kanzi", "fast"),
                "Kanzi's default level is l3, not fast");
        assertEquals("l7", CompressionDetails.presetFor("kanzi", "l7"));
        assertEquals("fast", CompressionDetails.presetFor("zstd", "l7"));
        assertEquals("fast", CompressionDetails.presetFor("zstd", "q4"));
        assertEquals("fast", CompressionDetails.presetFor("none", "best"));
    }

    @Test
    void presetSuggestionsFollowTheAlgorithm() {
        assertEquals(List.of("fast", "balanced", "better", "best"),
                CompressionDetails.presetSuggestions("zstd"));
        assertEquals(List.of("fast", "hc1", "hc2", "hc3", "hc4", "hc5",
                        "hc6", "hc7", "hc8", "hc9"),
                CompressionDetails.presetSuggestions("lz4"));
        assertEquals(List.of("fast", "better", "best"),
                CompressionDetails.presetSuggestions("s2"));
        assertEquals(List.of("fast", "better"),
                CompressionDetails.presetSuggestions("lzma2"));
        assertEquals(List.of("q0", "q1", "q2", "q3", "q4", "q5", "q6",
                        "q7", "q8", "q9", "q10", "q11"),
                CompressionDetails.presetSuggestions("brotli"));
        assertEquals(List.of("l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9"),
                CompressionDetails.presetSuggestions("kanzi"));
        assertEquals(CompressionDetails.presetSuggestions(null),
                CompressionDetails.presetSuggestions("none"));
    }

    @Test
    void algorithmListFollowsDisplayOrder() {
        assertEquals(List.of("none", "zstd", "lz4", "s2", "lzma2", "brotli", "kanzi"),
                CompressionDetails.algorithms());
    }
}
