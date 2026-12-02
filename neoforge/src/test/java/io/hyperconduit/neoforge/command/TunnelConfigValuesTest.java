package io.hyperconduit.neoforge.command;

import io.hyperconduit.mod.config.HyperConduitConfig;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class TunnelConfigValuesTest {

    @Test
    void tokenIsNeverDescribedInClearText() {
        HyperConduitConfig config = new HyperConduitConfig();
        assertEquals("未设置", TunnelConfigValues.describe(config, TunnelConfigKey.SERVER_TOKEN));

        config.serverToken = "s3cret-value";
        assertEquals("已设置", TunnelConfigValues.describe(config, TunnelConfigKey.SERVER_TOKEN));
    }

    @Test
    void settingTokenDoesNotEchoIt() {
        HyperConduitConfig config = new HyperConduitConfig();
        TunnelConfigValues.Change change = TunnelConfigValues.apply(
                config, TunnelConfigKey.SERVER_TOKEN, "s3cret-value");

        assertEquals("s3cret-value", config.serverToken);
        assertFalse(change.detail().contains("s3cret-value"));
        assertFalse(change.warning().contains("s3cret-value"));
        assertTrue(change.warning().contains("日志"));
    }

    @Test
    void clearingTokenWarnsAboutLogsAndOpenAccess() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.serverToken = "s3cret-value";

        TunnelConfigValues.Change change = TunnelConfigValues.apply(
                config, TunnelConfigKey.SERVER_TOKEN, "clear");

        assertEquals("", config.serverToken);
        assertTrue(change.detail().contains("清空"));
        assertTrue(change.warning().contains("日志"));
        assertFalse(change.detail().contains("s3cret-value"));
        assertFalse(change.warning().contains("s3cret-value"));
    }

    @Test
    void rejectsUnsafeTokensWithoutEchoingThem() {
        for (String token : List.of(" leading", "trailing ", "line\nbreak", "密钥")) {
            HyperConduitConfig config = new HyperConduitConfig();
            TunnelCommandException failure = assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(config, TunnelConfigKey.SERVER_TOKEN, token));
            assertFalse(failure.getMessage().contains(token));
        }

        String tooLong = "x".repeat(1025);
        TunnelCommandException failure = assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(new HyperConduitConfig(),
                        TunnelConfigKey.SERVER_TOKEN, tooLong));
        assertFalse(failure.getMessage().contains(tooLong));
    }

    @Test
    void appliesIntegerRanges() {
        HyperConduitConfig config = new HyperConduitConfig();

        TunnelConfigValues.apply(config, TunnelConfigKey.UP_MBPS, "1000000");
        assertEquals(1_000_000, config.upMbps);

        TunnelConfigValues.apply(config, TunnelConfigKey.DOWN_MBPS, "0");
        assertEquals(0, config.downMbps);

        TunnelConfigValues.apply(config, TunnelConfigKey.CONNECT_TIMEOUT_MS, "120000");
        assertEquals(120_000, config.connectTimeoutMs);

        TunnelConfigValues.apply(config, TunnelConfigKey.MAX_CONNECTIONS, "4096");
        assertEquals(4096, config.maxConnections);
    }

    @Test
    void rejectsOutOfRangeIntegers() {
        record Case(TunnelConfigKey key, String value) {
        }
        List<Case> cases = List.of(
                new Case(TunnelConfigKey.UP_MBPS, "-1"),
                new Case(TunnelConfigKey.UP_MBPS, "1000001"),
                new Case(TunnelConfigKey.DOWN_MBPS, "1000001"),
                new Case(TunnelConfigKey.CONNECT_TIMEOUT_MS, "99"),
                new Case(TunnelConfigKey.CONNECT_TIMEOUT_MS, "120001"),
                new Case(TunnelConfigKey.MAX_CONNECTIONS, "0"),
                new Case(TunnelConfigKey.MAX_CONNECTIONS, "4097"),
                new Case(TunnelConfigKey.MAX_CONNECTIONS, "abc"));

        for (Case testCase : cases) {
            HyperConduitConfig config = new HyperConduitConfig();
            assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(config, testCase.key(), testCase.value()),
                    testCase.key() + "=" + testCase.value());
        }
    }

    @Test
    void normalizesCongestionAndRejectsUnknownControllers() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.congestion = "reno";

        TunnelConfigValues.apply(config, TunnelConfigKey.CONGESTION, "BBR");
        assertEquals("bbr", config.congestion);

        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.CONGESTION, "paced"));
    }

    @Test
    void normalizesCompressionAndRejectsUnknownValues() {
        HyperConduitConfig config = new HyperConduitConfig();
        assertEquals("none", TunnelConfigValues.describe(
                config, TunnelConfigKey.COMPRESSION_ALGORITHM));
        assertEquals("fast", TunnelConfigValues.describe(
                config, TunnelConfigKey.COMPRESSION_PRESET));

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "ZSTD");
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "BEST");
        assertEquals("zstd", config.compressionAlgorithm);
        assertEquals("best", config.compressionPreset);

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "LZ4");
        assertEquals("lz4", config.compressionAlgorithm);
        assertEquals("fast", config.compressionPreset,
                "an unavailable zstd preset must fall back to fast when switching to LZ4");

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "hc9");
        assertEquals("hc9", config.compressionPreset);

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "S2");
        assertEquals("s2", config.compressionAlgorithm);
        assertEquals("fast", config.compressionPreset);
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "BETTER");
        assertEquals("better", config.compressionPreset);

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "LZMA2");
        assertEquals("lzma2", config.compressionAlgorithm);
        assertEquals("better", config.compressionPreset);

        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "gzip"));
        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "fastest"));
        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "best"),
                "LZMA2 does not expose best");
    }

    @Test
    void lz4AcceptsFastAndAllHighCompressionLevels() {
        HyperConduitConfig config = new HyperConduitConfig();
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "lz4");

        for (String preset : List.of("fast", "hc1", "hc2", "hc3", "hc4", "hc5",
                "hc6", "hc7", "hc8", "hc9")) {
            TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, preset);
            assertEquals(preset, config.compressionPreset);
        }

        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "balanced"));
    }

    @Test
    void s2AcceptsOnlyItsThreeLevels() {
        HyperConduitConfig config = new HyperConduitConfig();
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "s2");

        for (String preset : List.of("fast", "better", "best")) {
            TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, preset);
            assertEquals(preset, config.compressionPreset);
        }

        for (String preset : List.of("balanced", "hc1")) {
            assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(
                            config, TunnelConfigKey.COMPRESSION_PRESET, preset));
        }
    }

    @Test
    void lzma2AcceptsFastAndBetter() {
        HyperConduitConfig config = new HyperConduitConfig();
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "lzma2");

        for (String preset : List.of("fast", "better")) {
            TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, preset);
            assertEquals(preset, config.compressionPreset);
        }

        for (String preset : List.of("best", "balanced", "hc1")) {
            assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(
                            config, TunnelConfigKey.COMPRESSION_PRESET, preset));
        }
    }

    @Test
    void brotliDefaultsToQualityFourAndAcceptsEveryQuality() {
        HyperConduitConfig config = new HyperConduitConfig();
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "BROTLI");

        assertEquals("brotli", config.compressionAlgorithm);
        assertEquals("q5", config.compressionPreset,
                "Brotli must fall back to its own default rather than fast");

        for (int quality = 0; quality <= 11; quality++) {
            String preset = "q" + quality;
            TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "Q" + quality);
            assertEquals(preset, config.compressionPreset);
        }

        for (String preset : List.of("fast", "balanced", "hc1", "q12", "q")) {
            assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(
                            config, TunnelConfigKey.COMPRESSION_PRESET, preset));
        }
    }

    @Test
    void kanziDefaultsToLevelThreeAndAcceptsEveryLevel() {
        HyperConduitConfig config = new HyperConduitConfig();
        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_ALGORITHM, "KANZI");

        assertEquals("kanzi", config.compressionAlgorithm);
        assertEquals("l3", config.compressionPreset,
                "Kanzi must fall back to its own default rather than fast");

        for (int level = 0; level <= 9; level++) {
            String preset = "l" + level;
            TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_PRESET, "L" + level);
            assertEquals(preset, config.compressionPreset);
        }

        for (String preset : List.of("fast", "balanced", "hc1", "q5", "l10", "l")) {
            assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(
                            config, TunnelConfigKey.COMPRESSION_PRESET, preset));
        }
    }

    @Test
    void appliesCompressionMinBlockBytesAndUsesTheApprovedError() {
        HyperConduitConfig config = new HyperConduitConfig();
        assertEquals("64", TunnelConfigValues.describe(config, TunnelConfigKey.COMPRESSION_MIN_BYTES));

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_MIN_BYTES, "0");
        assertEquals(0, config.compressionMinBytes);
        assertEquals("0", TunnelConfigValues.describe(config, TunnelConfigKey.COMPRESSION_MIN_BYTES));

        TunnelConfigValues.apply(config, TunnelConfigKey.COMPRESSION_MIN_BYTES, "65536");
        assertEquals(65536, config.compressionMinBytes);

        for (String invalid : List.of("-1", "65537", "abc", "")) {
            TunnelCommandException failure = assertThrows(TunnelCommandException.class,
                    () -> TunnelConfigValues.apply(
                            new HyperConduitConfig(), TunnelConfigKey.COMPRESSION_MIN_BYTES, invalid));
            assertEquals("最小压缩块大小无效，请输入 0 至 65536 之间的整数。",
                    failure.getMessage(), invalid);
        }
    }

    @Test
    void appliesBooleans() {
        HyperConduitConfig config = new HyperConduitConfig();

        TunnelConfigValues.apply(config, TunnelConfigKey.DISABLE_BRUTAL, "TRUE");
        assertTrue(config.disableBrutal);

        TunnelConfigValues.apply(config, TunnelConfigKey.DISABLE_BRUTAL, "false");
        assertFalse(config.disableBrutal);

        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.DISABLE_BRUTAL, "on"));
    }

    @Test
    void enablingProxyProtocolRequiresTrustedSources() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.proxyProtocolTrustedSources = List.of();

        TunnelCommandException failure = assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config, TunnelConfigKey.PROXY_PROTOCOL_V2, "true"));

        assertTrue(failure.getMessage().contains("可信来源"));
        assertFalse(config.proxyProtocolV2);
    }

    @Test
    void enablingProxyProtocolUsesTheApprovedSwitchWording() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.proxyProtocolTrustedSources = List.of("127.0.0.1");

        TunnelConfigValues.Change change = TunnelConfigValues.apply(
                config, TunnelConfigKey.PROXY_PROTOCOL_V2, "true");

        assertTrue(config.proxyProtocolV2);
        assertTrue(change.detail().contains("已开启 Proxy Protocol v2 接收支持，重启隧道程序后生效"));
        assertTrue(change.detail().contains("仅接受可信转发来源的数据"));
        assertTrue(change.detail().contains("新转发会话必须提供合法的 Proxy Protocol v2 头部"));
        assertTrue(change.detail().contains("普通 QUIC 直连无法接入"));
    }

    @Test
    void disablingProxyProtocolKeepsTrustedSources() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.proxyProtocolV2 = true;
        config.proxyProtocolTrustedSources = List.of("127.0.0.1");

        TunnelConfigValues.Change change = TunnelConfigValues.applyProxyProtocolV2(config, false);

        assertFalse(config.proxyProtocolV2);
        assertEquals(List.of("127.0.0.1"), config.proxyProtocolTrustedSources);
        assertTrue(change.detail().contains("已关闭 Proxy Protocol v2 接收支持"));
        assertTrue(change.detail().contains("同步关闭中转端"));
    }

    @Test
    void saveNoticeUsesTheApprovedCopy() {
        assertEquals("[HyperConduit] 已保存配置，重启隧道程序后生效。"
                        + "请执行 /hyperconduit tunnel restart 应用配置。"
                        + "注意：重启会断开所有通过 HyperConduit 连接的玩家，原版 TCP 连接不受影响。",
                TunnelConfigValues.SAVE_NOTICE);
    }

    @Test
    void appliesCommaSeparatedSources() {
        HyperConduitConfig config = new HyperConduitConfig();

        TunnelConfigValues.Change change = TunnelConfigValues.apply(config,
                TunnelConfigKey.PROXY_PROTOCOL_TRUSTED_SOURCES, "127.0.0.1, 10.0.0.0/8");

        assertEquals(List.of("127.0.0.1", "10.0.0.0/8"), config.proxyProtocolTrustedSources);
        assertTrue(change.detail().contains("2 条"));
    }

    @Test
    void invalidSourcesLeaveThePreviousListUntouched() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.proxyProtocolTrustedSources = List.of("127.0.0.1");

        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config,
                        TunnelConfigKey.PROXY_PROTOCOL_TRUSTED_SOURCES, "not-an-address"));

        assertEquals(List.of("127.0.0.1"), config.proxyProtocolTrustedSources);
    }

    @Test
    void clearingSourcesIsBlockedWhileProxyProtocolIsEnabled() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.proxyProtocolV2 = true;
        config.proxyProtocolTrustedSources = List.of("127.0.0.1");

        assertThrows(TunnelCommandException.class,
                () -> TunnelConfigValues.apply(config,
                        TunnelConfigKey.PROXY_PROTOCOL_TRUSTED_SOURCES, "clear"));

        assertEquals(List.of("127.0.0.1"), config.proxyProtocolTrustedSources);
    }

    @Test
    void clearingSourcesWhenDisabledEmptiesTheList() {
        HyperConduitConfig config = new HyperConduitConfig();
        config.proxyProtocolTrustedSources = List.of("127.0.0.1");

        TunnelConfigValues.apply(config, TunnelConfigKey.PROXY_PROTOCOL_TRUSTED_SOURCES, "clear");

        assertTrue(config.proxyProtocolTrustedSources.isEmpty());
    }

    @Test
    void explainsConfigCodesWithoutEchoingArbitraryMessages() {
        assertTrue(TunnelConfigValues
                .explain(new IllegalStateException("config_proxy_protocol_sources_required"))
                .contains("可信来源"));
        assertTrue(TunnelConfigValues
                .explain(new IllegalStateException("config_compression_algorithm"))
                .contains("none、zstd、lz4、s2、lzma2、brotli 或 kanzi"));
        assertTrue(TunnelConfigValues
                .explain(new IllegalStateException("config_compression_preset"))
                .contains("hc1–hc9"));
        assertTrue(TunnelConfigValues
                .explain(new IllegalStateException("config_compression_preset"))
                .contains("Brotli 支持 q0–q11"));
        assertTrue(TunnelConfigValues
                .explain(new IllegalStateException("config_compression_preset"))
                .contains("Kanzi 支持 l0–l9"));
        assertTrue(TunnelConfigValues
                .explain(new IllegalStateException("config_compression_min_bytes"))
                .contains("最小压缩块大小无效"));

        String secret = "SECRET_TOKEN";
        String message = TunnelConfigValues.explain(new IllegalStateException(secret));
        assertFalse(message.contains(secret));
        assertTrue(message.contains("保存失败"));
    }

    @Test
    void permissionHintUsesApprovedText() {
        assertEquals("权限不足，此命令仅供管理员使用。", TunnelConfigValues.permissionHint());
    }
}
