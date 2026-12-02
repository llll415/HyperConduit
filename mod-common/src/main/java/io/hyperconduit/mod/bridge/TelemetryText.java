package io.hyperconduit.mod.bridge;

import io.hyperconduit.sidecar.TelemetrySnapshot;
import java.util.Locale;

/**
 * F3 and status/watch telemetry lines.
 *
 * <p>Compression is the value negotiated during the authenticated handshake, never a local
 * setting. The ratio compares Minecraft business bytes with tunnel application bytes; compressed
 * framing is included and QUIC overhead is excluded. RTT is the local QUIC transport measurement,
 * not game latency or codec time.
 *
 * <p>Uplink is always player-to-host and downlink is always host-to-player. The sidecar reports
 * local tx/rx, so {@code clientRole} maps those counters to the two directions.
 */
public final class TelemetryText {
    private TelemetryText() {}

    /** Negotiated compression label for the header line. */
    public static String compressionLabel(TelemetrySnapshot.Connection metrics) {
        if (metrics == null || metrics.compression() == null) {
            return CompressionText.value((String) null, null);
        }
        return CompressionText.value(metrics.compression().algorithm(),
                metrics.compression().preset());
    }

    /**
     * One transport line with both directions and the local sender's congestion controller.
     * Rates are unavailable until the second sample arrives.
     */
    public static String transport(TelemetrySnapshot.Connection metrics, boolean clientRole) {
        if (metrics == null) return "指标暂不可用";
        String sender = congestion(metrics);
        if (!metrics.ratesAvailable()) {
            return "上行 速率待采样 | 下行 速率待采样 | 发送 " + sender;
        }
        double uplink = clientRole
                ? metrics.sentBytesPerSecond() : metrics.receivedBytesPerSecond();
        double downlink = clientRole
                ? metrics.receivedBytesPerSecond() : metrics.sentBytesPerSecond();
        return "上行 " + mbps(uplink) + " | 下行 " + mbps(downlink) + " | 发送 " + sender;
    }

    /** One latency line. A zero sample means the transport has not measured it yet. */
    public static String latency(TelemetrySnapshot.Connection metrics) {
        if (metrics == null) return "指标暂不可用";
        long rtt = metrics.smoothedRttNanos();
        long p95 = metrics.rttP95Nanos();
        if (rtt <= 0 && p95 <= 0) return "采样中";
        return "QUIC RTT " + rttValue(rtt) + " | P95 " + rttValue(p95);
    }

    /**
     * One compression-ratio line, or {@code null} when compression is disabled or undeclared.
     * The percentage is framed bytes divided by business bytes, so a value above 100% means the
     * compressed frame grew.
     */
    public static String compressionRatio(TelemetrySnapshot.Connection metrics, boolean clientRole) {
        if (metrics == null) return null;
        TelemetrySnapshot.Connection.Compression compression = metrics.compression();
        if (compression == null || !compression.enabled()) return null;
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
     * zero cost. Commands may append the retained sample counts; F3 keeps the line short.
     */
    public static String codecP95(TelemetrySnapshot.Connection metrics, boolean includeSamples) {
        if (metrics == null) return null;
        TelemetrySnapshot.Connection.Compression compression = metrics.compression();
        if (compression == null || !compression.enabled()) return null;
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

    private static String congestion(TelemetrySnapshot.Connection metrics) {
        String cc = metrics.congestion().toUpperCase(Locale.ROOT);
        if (metrics.congestion().equals("brutal")) {
            cc += "（目标 " + mbps(metrics.txTargetBytesPerSecond()) + "）";
        }
        return cc;
    }

    private static String ratio(long framedBytes, long businessBytes) {
        if (businessBytes <= 0) return "—";
        return percent((double) framedBytes / businessBytes);
    }

    private static String percent(double ratio) {
        return String.format(Locale.ROOT, "%.1f%%", ratio * 100.0);
    }

    private static String rttValue(long nanos) {
        if (nanos <= 0) return "采样中";
        return Math.round(nanos / 1_000_000.0) + " ms";
    }

    private static String mbps(double bytesPerSecond) {
        return String.format(Locale.ROOT, "%.2f Mbps", bytesPerSecond * 8 / 1_000_000.0);
    }
}
