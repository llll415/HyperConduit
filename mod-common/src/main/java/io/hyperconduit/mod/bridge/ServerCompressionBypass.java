package io.hyperconduit.mod.bridge;

import io.hyperconduit.sidecar.CompressionDetails;
import io.hyperconduit.sidecar.TunnelAttributes;
import io.netty.channel.Channel;

/**
 * Decides whether the server login phase may skip vanilla {@code Set Compression}.
 *
 * <p>Both conditions come from the private listener's verified bridge metadata, never from
 * Minecraft payload: {@link TunnelAttributes#TUNNEL} is set only after the per-listener token
 * check, and {@link TunnelAttributes#COMPRESSION} is set only when that authenticated metadata
 * declared a complete compression negotiation for this stream. A normal TCP listener, an
 * in-memory connection, a legacy sidecar or a {@code none} tunnel therefore keeps the exact
 * vanilla behavior.</p>
 */
public final class ServerCompressionBypass {
    private ServerCompressionBypass() {}

    /** True only for a verified tunnel stream that actually negotiated a compressed algorithm. */
    public static boolean active(Channel channel) {
        if (channel == null) return false;
        if (!Boolean.TRUE.equals(channel.attr(TunnelAttributes.TUNNEL).get())) return false;
        CompressionDetails compression = channel.attr(TunnelAttributes.COMPRESSION).get();
        return compression != null && compression.enabled();
    }

    /**
     * Returns the threshold vanilla should see. A negative value makes the login listener skip both
     * the {@code ClientboundLoginCompressionPacket} send and the {@code setupCompression} install.
     */
    public static int threshold(Channel channel, int configured) {
        return active(channel) ? -1 : configured;
    }
}
