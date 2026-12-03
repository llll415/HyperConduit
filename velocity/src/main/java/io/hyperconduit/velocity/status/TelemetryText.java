package io.hyperconduit.velocity.status;

import io.hyperconduit.sidecar.TelemetrySnapshot;

import java.util.Locale;

/**
 * Velocity-side rendering of the same telemetry semantics as the NeoForge
 * status lines. All directions are local QUIC transport bytes, not Minecraft
 * payload, and unavailable samples are never rendered as zero.
 *
 * <p>Compression is the value negotiated during the authenticated handshake,
 * never a local setting. The ratio compares Minecraft business bytes with
 * tunnel application bytes; compressed framing is included and QUIC overhead
 * is excluded. RTT is the local QUIC transport measurement, not game latency
 * or codec time.</p>
 */
public final class TelemetryText {

    private TelemetryText() {
    }

    /** Negotiated compression label for the player header line. */
    public static String compressionLabel(TelemetrySnapshot.Connection metrics) {
        if (metrics == null || metrics.compression() == null) {
            return CompressionText.value((String) null, null);
        }
        return CompressionText.value(metrics.compression().algorithm(),
                metrics.compression().preset());
    }

    public static String describe(TelemetrySnapshot.Connection metrics) {
        if (metrics == null) {
            return "指标暂不可用";
        }
        String congestion = metrics.congestion().toUpperCase(Locale.ROOT);
        if (metrics.congestion().equals("brutal")) {
            congestion += "（目标 " + mbps(metrics.txTargetBytesPerSecond()) + "）";
        }
        String rtt = metrics.smoothedRttNanos() <= 0
                ? "待采样"
                : String.format(Locale.ROOT, "%.1f ms", metrics.smoothedRttNanos() / 1_000_000.0);
        String p95 = metrics.rttP95Nanos() <= 0
                ? "采样中"
                : Math.round(metrics.rttP95Nanos() / 1_000_000.0) + " ms";
        String rates = metrics.ratesAvailable()
                ? "发送 " + mbps(metrics.sentBytesPerSecond())
                + " | 接收 " + mbps(metrics.receivedBytesPerSecond())
                : "速率待采样";
        return "本地发送 " + congestion + " | QUIC RTT " + rtt + " | P95 " + p95 + " | " + rates;
    }

    /**
     * One compression-ratio line, or {@code null} when compression is disabled or undeclared.
     * The percentage is framed bytes divided by business bytes, so a value above 100% means the
     * compressed frame grew. Velocity runs the server role, so {@code clientRole} is normally
     * {@code false}: uplink is the sidecar's received direction.
     */
    public static String compressionRatio(TelemetrySnapshot.Connection metrics, boolean clientRole) {
        if (metrics == null) {
            return null;
        }
        TelemetrySnapshot.Connection.Compression compression = metrics.compression();
        if (compression == null || !compression.enabled()) {
            return null;
        }
        long uplinkBusiness = clientRole
                ? compression.txPlaintextBytes() : compression.rxPlaintextBytes();
        long uplinkFramed = clientRole
                ? compression.txFramedBytes() : compression.rxFramedBytes();
        long downlinkBusiness = clientRole
                ? compression.rxPlaintextBytes() : compression.txPlaintextBytes();
        long downlinkFramed = clientRole
                ? compression.rxFramedBytes() : compression.txFramedBytes();
        return "上行 " + ratio(uplinkFramed, uplinkBusiness)
                + " | 下行 " + ratio(downlinkFramed, downlinkBusiness);
    }

    /**
     * One codec-latency line, or {@code null} when compression is disabled or undeclared.
     * Both values are local to this endpoint: {@code 本端压缩} is the outgoing encoder and
     * {@code 本端解压} the incoming decoder. A zero P95 means the recent window still has too
     * few samples, so an older sidecar without these fields reads as sampling rather than as
     * zero cost.
     */
    public static String codecP95(TelemetrySnapshot.Connection metrics, boolean includeSamples) {
        if (metrics == null) {
            return null;
        }
        TelemetrySnapshot.Connection.Compression compression = metrics.compression();
        if (compression == null || !compression.enabled()) {
            return null;
        }
        return "本端压缩 " + codecValue(compression.txCodecP95Nanos(),
                compression.txCodecSamples(), includeSamples)
                + " | 本端解压 " + codecValue(compression.rxCodecP95Nanos(),
                compression.rxCodecSamples(), includeSamples);
    }

    private static String codecValue(long p95Nanos, long samples, boolean includeSamples) {
        String value = p95Nanos <= 0
                ? "采样中" : String.format(Locale.ROOT, "%.2f ms", p95Nanos / 1_000_000.0);
        if (includeSamples && samples > 0) {
            value += "（" + samples + " 样本）";
        }
        return value;
    }

    private static String ratio(long framedBytes, long businessBytes) {
        if (businessBytes <= 0) {
            return "—";
        }
        return String.format(Locale.ROOT, "%.1f%%", (double) framedBytes / businessBytes * 100.0);
    }

    private static String mbps(double bytesPerSecond) {
        return String.format(Locale.ROOT, "%.2f Mbps", bytesPerSecond * 8 / 1_000_000.0);
    }
}
