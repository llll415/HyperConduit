package io.hyperconduit.velocity.tunnel;

import io.hyperconduit.velocity.config.VelocityConfig;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.file.Path;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;

class SidecarTunnelProcessTest {

    private static final String KEY_PROPERTY = SidecarTunnelProcess.AGENT_COMPRESSION_KEY_PROPERTY;
    private static final String VALID_KEY = "0123456789abcdef".repeat(4);

    @TempDir Path root;

    @BeforeEach
    void clearBefore() {
        System.clearProperty(KEY_PROPERTY);
        System.clearProperty(KEY_PROPERTY + ".port");
    }

    @AfterEach
    void clearAfter() {
        System.clearProperty(KEY_PROPERTY);
        System.clearProperty(KEY_PROPERTY + ".port");
    }

    @Test
    void serverConfigIncludesTheAgentKeyWhenPublished() {
        VelocityConfig config = new VelocityConfig();
        config.proxyProtocolV2Output = true;
        System.setProperty(KEY_PROPERTY, VALID_KEY);
        System.setProperty(KEY_PROPERTY + ".port", "12345");
        try {
            Map<String, Object> values = SidecarTunnelProcess.serverConfig(config, loopback(), root);
            assertEquals(VALID_KEY, values.get("velocityCompressionKey"));
        } finally {
            System.clearProperty(KEY_PROPERTY);
        System.clearProperty(KEY_PROPERTY + ".port");
        }
    }

    @Test
    void serverConfigAlwaysCarriesHostCompressionSettings() {
        VelocityConfig config = new VelocityConfig();
        config.compressionAlgorithm = "zstd";
        config.compressionPreset = "better";
        config.compressionMinBytes = 0;

        Map<String, Object> values = SidecarTunnelProcess.serverConfig(config, loopback(), root);

        assertEquals("zstd", values.get("compressionAlgorithm"));
        assertEquals("better", values.get("compressionPreset"));
        assertEquals(0, values.get("compressionMinBytes"));
    }

    @Test
    void agentKeyWorksWithOrWithoutProxyOutputOnLoopback() throws Exception {
        VelocityConfig config = new VelocityConfig();
        config.proxyProtocolV2Output = true;

        assertEquals(VALID_KEY, SidecarTunnelProcess.agentCompressionKey(
                config, loopback(), property(VALID_KEY)));

        config.proxyProtocolV2Output = false;
        assertEquals(VALID_KEY, SidecarTunnelProcess.agentCompressionKey(
                config, loopback(), property(VALID_KEY)));
        assertFalse(SidecarTunnelProcess.serverConfig(config, loopback(), root)
                .containsKey("velocityCompressionKey"));

        config.proxyProtocolV2Output = true;
        assertNull(SidecarTunnelProcess.agentCompressionKey(
                config, publicTarget(), property(VALID_KEY)));
        assertFalse(SidecarTunnelProcess.serverConfig(config, publicTarget(), root)
                .containsKey("velocityCompressionKey"));
    }

    @Test
    void absentOrMalformedAgentKeyKeepsTheLegacyStream() {
        VelocityConfig config = new VelocityConfig();
        config.proxyProtocolV2Output = true;

        assertNull(SidecarTunnelProcess.agentCompressionKey(config, loopback(), property(null)));
        assertNull(SidecarTunnelProcess.agentCompressionKey(config, loopback(), property("")));
        assertNull(SidecarTunnelProcess.agentCompressionKey(
                config, loopback(), property("abcd")));
        assertNull(SidecarTunnelProcess.agentCompressionKey(
                config, loopback(), property("z".repeat(64))));
        assertNull(SidecarTunnelProcess.agentCompressionKey(
                config, loopback(), property(VALID_KEY + "00")));
        assertFalse(SidecarTunnelProcess.serverConfig(config, loopback(), root)
                .containsKey("velocityCompressionKey"));
    }

    @Test
    void uppercaseHexKeyIsAccepted() {
        VelocityConfig config = new VelocityConfig();
        config.proxyProtocolV2Output = true;
        String uppercase = VALID_KEY.toUpperCase(java.util.Locale.ROOT);
        assertEquals(uppercase, SidecarTunnelProcess.agentCompressionKey(
                config, loopback(), property(uppercase)));
    }

    private static EndpointResolver.Endpoint loopback() {
        return EndpointResolver.resolve(new InetSocketAddress("127.0.0.1", 25565)).orElseThrow();
    }

    private static EndpointResolver.Endpoint publicTarget() {
        try {
            InetAddress address = InetAddress.getByAddress(
                    new byte[] {(byte) 203, 0, 113, 5});
            return new EndpointResolver.Endpoint(
                    new InetSocketAddress("127.0.0.1", 25565),
                    new InetSocketAddress(address, 25565));
        } catch (Exception impossible) {
            throw new IllegalStateException(impossible);
        }
    }

    private static java.util.function.Function<String, String> property(String value) {
        return name -> KEY_PROPERTY.equals(name) ? value : null;
    }
}
