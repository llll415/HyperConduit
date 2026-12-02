package io.hyperconduit.mod.bridge;

import io.hyperconduit.sidecar.TelemetrySnapshot;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * The lines report the authenticated handshake result, not a local setting. The ratio is framed
 * tunnel bytes divided by Minecraft business bytes; RTT is the local QUIC transport sample.
 */
class TelemetryTextTest {

    @Test
    void clientDirectionsArePlayerToHostAndHostToPlayer() {
        TelemetrySnapshot.Connection metrics = metrics("bbr", 0L, 38_000_000L, true,
                1_000_000d, 2_000_000d,
                new TelemetrySnapshot.Connection.Compression("zstd", "fast",
                        1, 1_000, 1_500, 1_000, 876), 120_000_000L);

        assertEquals("Zstd（快速）", TelemetryText.compressionLabel(metrics));
        assertEquals("上行 8.00 Mbps | 下行 16.00 Mbps | 发送 BBR",
                TelemetryText.transport(metrics, true));
        assertEquals("QUIC RTT 38 ms | P95 120 ms", TelemetryText.latency(metrics));
        assertEquals("上行 150.0% | 下行 87.6%",
                TelemetryText.compressionRatio(metrics, true));
    }

    @Test
    void labelsEverySupportedAlgorithmAndPreset() {
        assertEquals("Zstd（较高压缩）", CompressionText.value("zstd", "better"));
        assertEquals("Zstd（高压缩）", CompressionText.value("zstd", "best"));
        assertEquals("LZ4（HC9）", CompressionText.value("lz4", "hc9"));
        assertEquals("S2（最高压缩）", CompressionText.value("s2", "best"));
        assertEquals("LZMA2（快速）", CompressionText.value("lzma2", "fast"));
        assertEquals("Brotli（q4）", CompressionText.value("brotli", "q4"));
        assertEquals("Brotli（q11）", CompressionText.value("brotli", "q11"));
        assertEquals("Kanzi（L3）", CompressionText.value("kanzi", "l3"));
        assertEquals("Kanzi（L9）", CompressionText.value("kanzi", "l9"));
        assertEquals("Zstd", CompressionText.algorithmLabel("zstd"));
        assertEquals("LZ4", CompressionText.algorithmLabel("lz4"));
        assertEquals("S2", CompressionText.algorithmLabel("s2"));
        assertEquals("LZMA2", CompressionText.algorithmLabel("lzma2"));
        assertEquals("Brotli", CompressionText.algorithmLabel("brotli"));
        assertEquals("Kanzi", CompressionText.algorithmLabel("kanzi"));
    }

    @Test
    void hostDirectionsReverseTheLocalCounters() {
        TelemetrySnapshot.Connection metrics = metrics("bbr", 0L, 38_000_000L, true,
                1_000_000d, 2_000_000d,
                new TelemetrySnapshot.Connection.Compression("zstd", "fast",
                        1, 1_000, 1_500, 1_000, 876), 120_000_000L);

        assertEquals("上行 16.00 Mbps | 下行 8.00 Mbps | 发送 BBR",
                TelemetryText.transport(metrics, false));
        assertEquals("上行 87.6% | 下行 150.0%",
                TelemetryText.compressionRatio(metrics, false));
    }

    @Test
    void codecP95ReportsLocalEncodeAndDecodeTimes() {
        TelemetrySnapshot.Connection metrics = metrics("bbr", 0L, 0L, true, 0d, 0d,
                new TelemetrySnapshot.Connection.Compression("zstd", "fast",
                        1, 0, 0, 0, 0, 420_000L, 80_000L, 120L, 90L), 0L);

        assertEquals("本端压缩 0.42 ms | 本端解压 0.08 ms",
                TelemetryText.codecP95(metrics, false));
        assertEquals("本端压缩 0.42 ms（120 样本） | 本端解压 0.08 ms（90 样本）",
                TelemetryText.codecP95(metrics, true));
    }

    @Test
    void codecP95ShowsSamplingPerDirectionAndHidesWithoutCompression() {
        TelemetrySnapshot.Connection warming = metrics("bbr", 0L, 0L, true, 0d, 0d,
                new TelemetrySnapshot.Connection.Compression("zstd", "fast",
                        1, 0, 0, 0, 0, 0L, 80_000L, 3L, 90L), 0L);
        assertEquals("本端压缩 采样中 | 本端解压 0.08 ms",
                TelemetryText.codecP95(warming, false));
        assertEquals("本端压缩 采样中（3 样本） | 本端解压 0.08 ms（90 样本）",
                TelemetryText.codecP95(warming, true));

        // An older sidecar omits the codec fields entirely; both directions read as sampling.
        TelemetrySnapshot.Connection legacy = metrics("bbr", 0L, 0L, true, 0d, 0d,
                new TelemetrySnapshot.Connection.Compression("zstd", "fast",
                        1, 0, 0, 0, 0), 0L);
        assertEquals("本端压缩 采样中 | 本端解压 采样中",
                TelemetryText.codecP95(legacy, false));

        TelemetrySnapshot.Connection off = metrics("bbr", 0L, 0L, true, 0d, 0d,
                new TelemetrySnapshot.Connection.Compression("none", null,
                        1, 0, 0, 0, 0, 420_000L, 80_000L, 120L, 90L), 0L);
        assertNull(TelemetryText.codecP95(off, false));
        assertNull(TelemetryText.codecP95(metrics("bbr", 0L, 0L, true, 0d, 0d, null, 0L), false));
        assertNull(TelemetryText.codecP95(null, false));
    }

    @Test
    void disabledCompressionHidesTheRatioLine() {
        TelemetrySnapshot.Connection off = metrics("bbr", 0L, 5_000_000L, true,
                1_000_000d, 1_000_000d,
                new TelemetrySnapshot.Connection.Compression("none", null,
                        1, 1_000, 1_000, 1_000, 1_000), 0L);

        assertEquals("关闭", TelemetryText.compressionLabel(off));
        assertNull(TelemetryText.compressionRatio(off, true));
        assertEquals("QUIC RTT 5 ms | P95 采样中", TelemetryText.latency(off));
    }

    @Test
    void noDataUsesDashInsteadOfZeroPercent() {
        TelemetrySnapshot.Connection noData = metrics("bbr", 0L, 0L, true,
                0d, 0d,
                new TelemetrySnapshot.Connection.Compression("zstd", "balanced",
                        0, 0, 0, 0, 0), 0L);

        assertEquals("Zstd（均衡）", TelemetryText.compressionLabel(noData));
        assertEquals("上行 — | 下行 —", TelemetryText.compressionRatio(noData, true));
        assertEquals("采样中", TelemetryText.latency(noData));
    }

    @Test
    void missingCompressionAndRatesAreUndeclaredNotZero() {
        TelemetrySnapshot.Connection missing = metrics("bbr", 0L, 0L, false, 0d, 0d, null, 0L);

        assertEquals("未声明", TelemetryText.compressionLabel(missing));
        assertEquals("上行 速率待采样 | 下行 速率待采样 | 发送 BBR",
                TelemetryText.transport(missing, true));
        assertEquals("采样中", TelemetryText.latency(missing));
        assertNull(TelemetryText.compressionRatio(missing, true));
        assertFalse(TelemetryText.transport(missing, true).contains("0.00 Mbps"));
    }

    @Test
    void brutalDisplaysItsConfiguredTargetRate() {
        TelemetrySnapshot.Connection metrics = metrics("brutal", 1_250_000L, 10_000_000L,
                true, 0d, 0d, null, 0L);

        assertTrue(TelemetryText.transport(metrics, true)
                .contains("发送 BRUTAL（目标 10.00 Mbps）"));
    }

    @Test
    void bbrAndRenoNeverDisplayABrutalTarget() {
        for (String congestion : new String[]{"bbr", "reno"}) {
            TelemetrySnapshot.Connection metrics = metrics(congestion, 1_250_000L,
                    10_000_000L, true, 1_000_000d, 1_000_000d, null, 0L);

            assertFalse(TelemetryText.transport(metrics, true).contains("目标"));
            assertTrue(TelemetryText.transport(metrics, true)
                    .contains(congestion.toUpperCase(java.util.Locale.ROOT)));
        }
    }

    @Test
    void unknownMetricsAreReportedAsUnavailable() {
        assertEquals("未声明", TelemetryText.compressionLabel(null));
        assertEquals("指标暂不可用", TelemetryText.transport(null, true));
        assertEquals("指标暂不可用", TelemetryText.latency(null));
        assertNull(TelemetryText.compressionRatio(null, true));
    }

    private static TelemetrySnapshot.Connection metrics(String congestion, long targetBytesPerSecond,
                                                        long smoothedRttNanos, boolean ratesAvailable,
                                                        double sentBytesPerSecond,
                                                        double receivedBytesPerSecond,
                                                        TelemetrySnapshot.Connection.Compression compression,
                                                        long rttP95Nanos) {
        return new TelemetrySnapshot.Connection(1L, congestion, targetBytesPerSecond, smoothedRttNanos,
                0L, 0L, ratesAvailable, sentBytesPerSecond, receivedBytesPerSecond,
                compression, rttP95Nanos);
    }
}
