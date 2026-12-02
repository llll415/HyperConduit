package io.hyperconduit.neoforge.command;

import io.hyperconduit.mod.config.HyperConduitConfig;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

class TunnelConfigKeyTest {

    @Test
    void exposesStableKeysAndCompletionValues() {
        assertTrue(TunnelConfigKey.keys().contains("proxyProtocolV2"));
        assertTrue(TunnelConfigKey.keys().contains("proxyProtocolTrustedSources"));
        assertTrue(TunnelConfigKey.keys().contains("serverToken"));
        assertTrue(TunnelConfigKey.keys().contains("compressionAlgorithm"));
        assertTrue(TunnelConfigKey.keys().contains("compressionPreset"));
        assertTrue(TunnelConfigKey.keys().contains("compressionMinBytes"));

        assertEquals(List.of("bbr", "reno"), TunnelConfigKey.CONGESTION.valueSuggestions());
        assertEquals(List.of("none", "zstd", "lz4", "s2", "lzma2", "brotli", "kanzi"),
                TunnelConfigKey.COMPRESSION_ALGORITHM.valueSuggestions());
        assertEquals(List.of("fast", "balanced", "better", "best",
                        "hc1", "hc2", "hc3", "hc4", "hc5", "hc6", "hc7", "hc8", "hc9",
                        "q0", "q1", "q2", "q3", "q4", "q5", "q6",
                        "q7", "q8", "q9", "q10", "q11",
                        "l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions());
        assertEquals(List.of("true", "false"), TunnelConfigKey.PROXY_PROTOCOL_V2.valueSuggestions());
        assertEquals(List.of("clear"),
                TunnelConfigKey.PROXY_PROTOCOL_TRUSTED_SOURCES.valueSuggestions());
    }

    @Test
    void presetSuggestionsFollowTheSelectedAlgorithm() {
        HyperConduitConfig config = new HyperConduitConfig();

        config.compressionAlgorithm = "zstd";
        assertEquals(List.of("fast", "balanced", "better", "best"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));

        config.compressionAlgorithm = "lz4";
        assertEquals(List.of("fast", "hc1", "hc2", "hc3", "hc4", "hc5",
                        "hc6", "hc7", "hc8", "hc9"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));

        config.compressionAlgorithm = "s2";
        assertEquals(List.of("fast", "better", "best"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));

        config.compressionAlgorithm = "lzma2";
        assertEquals(List.of("fast", "better"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));

        config.compressionAlgorithm = "brotli";
        assertEquals(List.of("q0", "q1", "q2", "q3", "q4", "q5", "q6",
                        "q7", "q8", "q9", "q10", "q11"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));

        config.compressionAlgorithm = "kanzi";
        assertEquals(List.of("l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9"),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));

        config.compressionAlgorithm = "none";
        assertEquals(TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(),
                TunnelConfigKey.COMPRESSION_PRESET.valueSuggestions(config));
    }

    @Test
    void onlyTheServerTokenIsSecret() {
        for (TunnelConfigKey key : TunnelConfigKey.values()) {
            if (key == TunnelConfigKey.SERVER_TOKEN) {
                assertTrue(key.secret());
            } else {
                assertFalse(key.secret());
            }
        }
    }

    @Test
    void exposesIntegerBoundsUsedByValidation() {
        assertEquals(0, TunnelConfigKey.UP_MBPS.minValue());
        assertEquals(1_000_000, TunnelConfigKey.UP_MBPS.maxValue());
        assertEquals(0, TunnelConfigKey.DOWN_MBPS.minValue());
        assertEquals(1_000_000, TunnelConfigKey.DOWN_MBPS.maxValue());
        assertEquals(100, TunnelConfigKey.CONNECT_TIMEOUT_MS.minValue());
        assertEquals(120_000, TunnelConfigKey.CONNECT_TIMEOUT_MS.maxValue());
        assertEquals(1, TunnelConfigKey.MAX_CONNECTIONS.minValue());
        assertEquals(4096, TunnelConfigKey.MAX_CONNECTIONS.maxValue());
        assertEquals(0, TunnelConfigKey.COMPRESSION_MIN_BYTES.minValue());
        assertEquals(64 * 1024, TunnelConfigKey.COMPRESSION_MIN_BYTES.maxValue());
    }

    @Test
    void commandPathPointsAtTheTunnelConfigSubtree() {
        assertEquals("/hyperconduit tunnel config upMbps", TunnelConfigKey.UP_MBPS.commandPath());
        assertFalse(TunnelConfigKey.SERVER_TOKEN.commandPath().contains("s3cret"));
    }
}
