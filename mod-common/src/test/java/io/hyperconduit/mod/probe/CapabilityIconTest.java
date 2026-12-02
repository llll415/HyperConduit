package io.hyperconduit.mod.probe;

import org.junit.jupiter.api.Test;
import java.util.List;
import static org.junit.jupiter.api.Assertions.*;

class CapabilityIconTest {
    @Test void badgeStaysStrictlyLeftOfVanillaSignal() {
        int left = CapabilityIcon.left(10,300), signal = 10+300-15;
        assertEquals(2,signal-(left+12));
        assertTrue(CapabilityIcon.hovered(left,40,left,40));
        assertFalse(CapabilityIcon.hovered(left,40,signal,40));
        assertFalse(CapabilityIcon.hovered(left,40,left,49));
        for (Capability state : Capability.values()) assertFalse(CapabilityIcon.description(state).isBlank());
    }

    @Test void tooltipAddsPolicyAndCompressionLinesOnlyForCompleteDeclarations() {
        List<String> lines = CapabilityIcon.details(
                CapabilityDetails.declaration(true, true, false, true));
        assertEquals(4, lines.size());
        assertTrue(lines.get(0).contains("TCP"));
        assertTrue(lines.get(1).contains("Brutal"));
        assertTrue(lines.get(2).contains("令牌"));
        assertTrue(lines.get(3).contains("隧道压缩：未声明"));

        List<String> zstd = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("zstd", "best")));
        assertTrue(zstd.get(3).contains("隧道压缩：Zstd（高压缩）"));

        List<String> zstdBetter = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("zstd", "better")));
        assertTrue(zstdBetter.get(3).contains("隧道压缩：Zstd（较高压缩）"));

        List<String> lz4 = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("lz4", "hc9")));
        assertTrue(lz4.get(3).contains("隧道压缩：LZ4（HC9）"));

        List<String> s2 = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("s2", "better")));
        assertTrue(s2.get(3).contains("隧道压缩：S2（较高压缩）"));

        List<String> s2Best = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("s2", "best")));
        assertTrue(s2Best.get(3).contains("隧道压缩：S2（最高压缩）"));

        List<String> lzma2 = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("lzma2", "fast")));
        assertTrue(lzma2.get(3).contains("隧道压缩：LZMA2（快速）"));

        List<String> kanzi = CapabilityIcon.details(CapabilityDetails.declaration(
                true, true, false, true,
                io.hyperconduit.sidecar.CompressionDetails.of("kanzi", "l3")));
        assertTrue(kanzi.get(3).contains("隧道压缩：Kanzi（L3）"));

        assertTrue(CapabilityIcon.details(CapabilityDetails.UNKNOWN).isEmpty());
        assertTrue(CapabilityIcon.details(CapabilityDetails.INCOMPATIBLE).isEmpty());
    }
}
