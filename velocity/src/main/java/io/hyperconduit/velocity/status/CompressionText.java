package io.hyperconduit.velocity.status;

import io.hyperconduit.sidecar.CompressionDetails;

/** Short Chinese compression labels shared by commands, status and watch. */
public final class CompressionText {

    private CompressionText() {
    }

    public static String value(CompressionDetails compression) {
        if (compression == null) {
            return "未声明";
        }
        return value(compression.algorithm(), compression.preset());
    }

    public static String value(String algorithm, String preset) {
        if (CompressionDetails.ZSTD.equals(algorithm)) {
            return compressedLabel("Zstd", algorithm, preset);
        }
        if (CompressionDetails.LZ4.equals(algorithm)) {
            return compressedLabel("LZ4", algorithm, preset);
        }
        if (CompressionDetails.S2.equals(algorithm)) {
            return compressedLabel("S2", algorithm, preset);
        }
        if (CompressionDetails.LZMA2.equals(algorithm)) {
            return compressedLabel("LZMA2", algorithm, preset);
        }
        if (CompressionDetails.BROTLI.equals(algorithm)) {
            return compressedLabel("Brotli", algorithm, preset);
        }
        if (CompressionDetails.KANZI.equals(algorithm)) {
            return compressedLabel("Kanzi", algorithm, preset);
        }
        if (CompressionDetails.NONE.equals(algorithm)) {
            return "关闭";
        }
        return "未声明";
    }

    public static String describe(CompressionDetails compression) {
        return "隧道压缩：" + value(compression);
    }

    public static String describe(String algorithm, String preset) {
        return "隧道压缩：" + value(algorithm, preset);
    }

    /** Algorithm-aware preset label. S2's best is the codec's highest-compression mode. */
    public static String presetLabel(String algorithm, String preset) {
        if (CompressionDetails.S2.equals(algorithm) && CompressionDetails.BEST.equals(preset)) {
            return "最高压缩";
        }
        return presetLabel(preset);
    }

    public static String presetLabel(String preset) {
        if (CompressionDetails.FAST.equals(preset)) return "快速";
        if (CompressionDetails.BALANCED.equals(preset)) return "均衡";
        if (CompressionDetails.BETTER.equals(preset)) return "较高压缩";
        if (CompressionDetails.BEST.equals(preset)) return "高压缩";
        if (preset != null && preset.matches("q(?:[0-9]|1[01])")) {
            return preset;
        }
        if (preset != null && preset.matches("hc[1-9]")) {
            return "HC" + preset.charAt(2);
        }
        if (preset != null && preset.matches("l[0-9]")) {
            return "L" + preset.charAt(1);
        }
        return "未声明";
    }

    /** Command label for the algorithm switch. */
    public static String algorithmLabel(String algorithm) {
        if (CompressionDetails.ZSTD.equals(algorithm)) return "Zstd";
        if (CompressionDetails.LZ4.equals(algorithm)) return "LZ4";
        if (CompressionDetails.S2.equals(algorithm)) return "S2";
        if (CompressionDetails.LZMA2.equals(algorithm)) return "LZMA2";
        if (CompressionDetails.BROTLI.equals(algorithm)) return "Brotli";
        if (CompressionDetails.KANZI.equals(algorithm)) return "Kanzi";
        return "关闭";
    }

    private static String compressedLabel(String name, String algorithm, String preset) {
        String label = presetLabel(algorithm, preset);
        return "未声明".equals(label)
                ? name + "（未声明）" : name + "（" + label + "）";
    }
}
