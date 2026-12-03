package io.hyperconduit.velocity.status;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;

class CompressionTextTest {

    @Test
    void labelsEverySupportedAlgorithmAndPreset() {
        assertEquals("Zstd（快速）", CompressionText.value("zstd", "fast"));
        assertEquals("Zstd（均衡）", CompressionText.value("zstd", "balanced"));
        assertEquals("Zstd（较高压缩）", CompressionText.value("zstd", "better"));
        assertEquals("Zstd（高压缩）", CompressionText.value("zstd", "best"));
        assertEquals("LZ4（HC9）", CompressionText.value("lz4", "hc9"));
        assertEquals("S2（最高压缩）", CompressionText.value("s2", "best"));
        assertEquals("LZMA2（快速）", CompressionText.value("lzma2", "fast"));
        assertEquals("Brotli（q4）", CompressionText.value("brotli", "q4"));
        assertEquals("Kanzi（L3）", CompressionText.value("kanzi", "l3"));
        assertEquals("关闭", CompressionText.value("none", "fast"));
        assertEquals("未声明", CompressionText.value("gzip", "fast"));
        assertEquals("未声明", CompressionText.value(null, null));
    }

    @Test
    void describesTheRunningCompressionSetting() {
        assertEquals("隧道压缩：Kanzi（L9）", CompressionText.describe("kanzi", "l9"));
    }
}
