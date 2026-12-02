package io.hyperconduit.mod.bridge;

import io.hyperconduit.sidecar.CompressionDetails;
import io.hyperconduit.sidecar.TunnelAttributes;
import io.netty.channel.embedded.EmbeddedChannel;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

class ServerCompressionBypassTest {

    @Test
    void requiresBothVerifiedTunnelAndNegotiatedZstd() {
        assertFalse(ServerCompressionBypass.active(null));
        assertEquals(256, ServerCompressionBypass.threshold(null, 256));

        EmbeddedChannel plain = new EmbeddedChannel();
        try {
            assertFalse(ServerCompressionBypass.active(plain));
            assertEquals(256, ServerCompressionBypass.threshold(plain, 256));
        } finally {
            plain.close();
        }

        EmbeddedChannel tunnelOnly = new EmbeddedChannel();
        try {
            tunnelOnly.attr(TunnelAttributes.TUNNEL).set(true);
            assertFalse(ServerCompressionBypass.active(tunnelOnly));
            assertEquals(256, ServerCompressionBypass.threshold(tunnelOnly, 256));
        } finally {
            tunnelOnly.close();
        }

        EmbeddedChannel compressedWithoutTunnel = new EmbeddedChannel();
        try {
            compressedWithoutTunnel.attr(TunnelAttributes.COMPRESSION)
                    .set(new CompressionDetails(CompressionDetails.ZSTD, CompressionDetails.BEST));
            assertFalse(ServerCompressionBypass.active(compressedWithoutTunnel));
            assertEquals(256, ServerCompressionBypass.threshold(compressedWithoutTunnel, 256));
        } finally {
            compressedWithoutTunnel.close();
        }

        EmbeddedChannel noneTunnel = new EmbeddedChannel();
        try {
            noneTunnel.attr(TunnelAttributes.TUNNEL).set(true);
            noneTunnel.attr(TunnelAttributes.COMPRESSION).set(CompressionDetails.of("none", null));
            assertFalse(ServerCompressionBypass.active(noneTunnel));
            assertEquals(256, ServerCompressionBypass.threshold(noneTunnel, 256));
        } finally {
            noneTunnel.close();
        }
    }

    @Test
    void returnsNegativeThresholdForEveryVerifiedCompressedStream() {
        String[][] declarations = {
                {CompressionDetails.ZSTD, CompressionDetails.FAST},
                {CompressionDetails.LZ4, CompressionDetails.HC9},
                {CompressionDetails.S2, CompressionDetails.BEST},
                {CompressionDetails.LZMA2, CompressionDetails.FAST},
                {CompressionDetails.BROTLI, "q4"},
                {CompressionDetails.KANZI, CompressionDetails.L3},
        };
        for (String[] declaration : declarations) {
            EmbeddedChannel channel = new EmbeddedChannel();
            try {
                channel.attr(TunnelAttributes.TUNNEL).set(true);
                channel.attr(TunnelAttributes.COMPRESSION)
                        .set(new CompressionDetails(declaration[0], declaration[1]));

                assertTrue(ServerCompressionBypass.active(channel), declaration[0]);
                assertEquals(-1, ServerCompressionBypass.threshold(channel, 256), declaration[0]);
                assertEquals(-1, ServerCompressionBypass.threshold(channel, -1), declaration[0]);
            } finally {
                channel.close();
            }
        }
    }
}
