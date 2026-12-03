package io.hyperconduit.velocity.tunnel;

import io.hyperconduit.sidecar.ProcessStatus;
import io.hyperconduit.sidecar.SidecarProcess;
import io.hyperconduit.sidecar.TelemetrySnapshot;
import io.hyperconduit.velocity.config.VelocityConfig;

import java.net.InetAddress;
import java.nio.file.Path;
import java.util.Map;
import java.util.Objects;
import java.util.concurrent.CompletableFuture;
import java.util.function.Function;
import java.util.regex.Pattern;

/** Production adapter around the shared {@link SidecarProcess} runtime. */
final class SidecarTunnelProcess implements TunnelProcess {

    /**
     * JVM system property published after the login hook and control listener
     * are ready. The value is a random 32-byte key as 64 hex characters. It is never read from
     * disk or the command line, and it must never be logged or echoed back.
     */
    static final String AGENT_COMPRESSION_KEY_PROPERTY =
            "io.hyperconduit.velocity.agent.compressionKey";

    private static final Pattern AGENT_COMPRESSION_KEY = Pattern.compile("[0-9a-fA-F]{64}");

    private final SidecarProcess process;

    SidecarTunnelProcess(SidecarProcess process) {
        this.process = Objects.requireNonNull(process, "process");
    }

    /**
     * Builds the private server JSON handed to the sidecar.
     *
     * <p>The local agent's control endpoint is included only for loopback targets when the agent
     * publishes a valid port and key. The key value is never logged.</p>
     */
    static Map<String, Object> serverConfig(VelocityConfig config, EndpointResolver.Endpoint endpoint,
                                            Path stateDirectory) {
        Map<String, Object> values = TunnelSettings.serverConfig(config, endpoint, stateDirectory);
        String key = agentCompressionKey(config, endpoint, System::getProperty);
        int port = agentControlPort();
        if (key != null && port != 0) {
            values.put("velocityCompressionPort", port);
            values.put("velocityCompressionKey", key);
        }
        return values;
    }

    /**
     * Returns the agent key only under the exact conditions the bypass supports, otherwise
     * {@code null}. This helper is pure so the decision can be tested without a process.
     */
    static String agentCompressionKey(VelocityConfig config, EndpointResolver.Endpoint endpoint,
                                      Function<String, String> property) {
        if (config == null || endpoint == null || property == null) {
            return null;
        }
        InetAddress target = endpoint.target().getAddress();
        if (target == null || !target.isLoopbackAddress()) {
            return null;
        }
        String value = property.apply(AGENT_COMPRESSION_KEY_PROPERTY);
        if (value == null || !AGENT_COMPRESSION_KEY.matcher(value).matches()) {
            return null;
        }
        return value;
    }

    static String compressionBridgeUnavailable(VelocityConfig config, EndpointResolver.Endpoint endpoint) {
        String reason;
        if (endpoint.target().getAddress() == null || !endpoint.target().getAddress().isLoopbackAddress()) {
            reason = "桥接目标不是回环地址";
        } else if (System.getProperty(AGENT_COMPRESSION_KEY_PROPERTY) == null) {
            reason = "未检测到就绪的 Velocity Java agent";
        } else {
            reason = "Velocity Java agent 压缩登记信息无效";
        }
        return reason + "，未启用压缩桥接，保留原版 Zlib 设置。";
    }

    private static int agentControlPort() {
        try {
            int port = Integer.parseInt(System.getProperty(AGENT_COMPRESSION_KEY_PROPERTY + ".port", ""));
            return port > 0 && port <= 65535 ? port : 0;
        } catch (NumberFormatException ignored) {
            return 0;
        }
    }

    @Override
    public CompletableFuture<SidecarProcess.Ready> ready() {
        return process.ready();
    }

    @Override
    public CompletableFuture<Integer> exit() {
        return process.exit();
    }

    @Override
    public boolean isAlive() {
        return process.isAlive();
    }

    @Override
    public long pid() {
        return process.pid();
    }

    @Override
    public ProcessStatus processStatus() {
        return process.processStatus();
    }

    @Override
    public boolean processStatusPending() {
        return process.processStatusPending();
    }

    @Override
    public void enableTelemetry() {
        process.enableTelemetry();
    }

    @Override
    public TelemetrySnapshot telemetry() {
        return process.telemetry();
    }

    @Override
    public void close() {
        process.close();
    }
}
