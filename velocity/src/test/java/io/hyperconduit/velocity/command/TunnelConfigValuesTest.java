package io.hyperconduit.velocity.command;

import io.hyperconduit.velocity.config.VelocityConfig;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class TunnelConfigValuesTest {

    @Test
    void normalizesCompressionAndSwitchesPresetWithTheAlgorithm() {
        VelocityConfig config = new VelocityConfig();
        assertEquals("none", TunnelConfigValues.describe(config, TunnelConfigKey.COMPRESSION_ALGORITHM));
        assertEquals("fast", TunnelConfigValues.describe(config, TunnelConfigKey.COMPRESSION_PRESET));

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "ZSTD");
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "BEST");
        assertEquals("zstd", config.compressionAlgorithm);
        assertEquals("best", config.compressionPreset);

        TunnelConfigValues.Change switched = TunnelConfigValues.apply(
                config, TunnelConfigKey.COMPRESSION_ALGORITHM, "LZ4");
        assertEquals("lz4", config.compressionAlgorithm);
        assertEquals("fast", config.compressionPreset);
        assertTrue(switched.warning().contains("已自动切换为 fast"));

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "HC9");
        assertEquals("hc9", config.compressionPreset);
    }

    @Test
    void brotliAndKanziFallBackToTheirOwnDefaults() {
        VelocityConfig brotli = new VelocityConfig();
        TunnelConfigValues.apply(brotli, TunnelConfigKey.COMPRESSION_ALGORITHM, "brotli");
        assertEquals("q5", brotli.compressionPreset);
        for (int quality = 0; quality <= 11; quality++) {
            TunnelConfigValues.apply(brotli, TunnelConfigKey.COMPRESSION_PRESET, "Q" + quality);
            assertEquals("q" + quality, brotli.compressionPreset);
        }

        VelocityConfig kanzi = new VelocityConfig();
        TunnelConfigValues.apply(kanzi, TunnelConfigKey.COMPRESSION_ALGORITHM, "kanzi");
        assertEquals("l3", kanzi.compressionPreset);
        TunnelConfigValues.apply(kanzi, TunnelConfigKey.COMPRESSION_PRESET, "L9");
        assertEquals("l9", kanzi.compressionPreset);
    }

    @Test
    void rejectsUnsupportedAlgorithmAndPresetPairs() {
        VelocityConfig config = new VelocityConfig();
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "lzma2");
        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "best"));
        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "gzip"));
        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "fastest"));
    }

    @Test
    void appliesCompressionMinBlockBytesAndUsesTheApprovedError() {
        VelocityConfig config = new VelocityConfig();
        assertEquals("64", TunnelConfigValues.describe(config, TunnelConfigKey.COMPRESSION_MIN_BYTES));

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_MIN_BYTES, "0");
        assertEquals(0, config.compressionMinBytes);
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_MIN_BYTES, "65536");
        assertEquals(65536, config.compressionMinBytes);

        for (String invalid : List.of("-1", "65537", "abc", "")) {
            TunnelCommandException failure = assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(
                            new VelocityConfig(), TunnelConfigKey.COMPRESSION_MIN_BYTES, invalid));
            assertEquals("最小压缩块大小无效，请输入 0 至 65536 之间的整数。",
                    failure.getMessage(), invalid);
        }
    }

    @Test
    void explainsCompressionConfigurationCodesWithoutEchoingValues() {
        assertTrue(TunnelConfigValues.explain(new IllegalStateException("config_compression_algorithm"))
                .contains("none、zstd、lz4、s2、lzma2、brotli 或 kanzi"));
        assertTrue(TunnelConfigValues.explain(new IllegalStateException("config_compression_preset"))
                .contains("hc1–hc9"));
        assertTrue(TunnelConfigValues.explain(new IllegalStateException("config_compression_preset"))
                .contains("Kanzi 支持 l0–l9"));
        assertTrue(TunnelConfigValues.explain(new IllegalStateException("config_compression_min_bytes"))
                .contains("最小压缩块大小无效"));
    }
}
