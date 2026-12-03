package io.hyperconduit.sidecar;

import io.netty.util.AttributeKey;
import java.net.InetSocketAddress;

/** Attributes are set locally after authenticated bridge metadata, never by MC payload. */
public final class TunnelAttributes {
    private TunnelAttributes() {}
    public static final AttributeKey<InetSocketAddress> PEER = AttributeKey.valueOf("hyperconduit.peer");
    public static final AttributeKey<Boolean> TUNNEL = AttributeKey.valueOf("hyperconduit.tunnel");
    public static final AttributeKey<Long> CONNECTION_ID = AttributeKey.valueOf("hyperconduit.connectionId");
    public static final AttributeKey<Long> STREAM_ID = AttributeKey.valueOf("hyperconduit.streamId");
    /**
     * Negotiated per-stream compression, set only after the bridge token is verified and only when
     * the sidecar metadata declares a complete pair for a supported compressed algorithm. A
     * missing value means "do not bypass vanilla behavior".
     */
    public static final AttributeKey<CompressionDetails> COMPRESSION =
            AttributeKey.valueOf("hyperconduit.compression");
}
