package io.hyperconduit.velocity.status;

import com.google.gson.JsonObject;
import io.hyperconduit.sidecar.CompressionDetails;
import io.hyperconduit.velocity.config.VelocityConfig;

/**
 * The five-field HyperConduit discovery object attached to the status JSON.
 *
 * <p>The wire shape is identical to the NeoForge status declaration:
 * {@code {protocol:2, enabled, tcpAllowed, disableBrutal, tokenRequired}}.
 * Values come only from the running sidecar configuration snapshot. In
 * Velocity, {@code tcpAllowed} is always true because the proxy's TCP listener
 * remains open; it describes that structural fact and is not an access-control
 * guarantee.</p>
 *
 * <p>Compression is advisory and is written as a sibling top-level
 * {@value #COMPRESSION_KEY} object, never inside the strict five-field
 * declaration. An older reader that rejects extra declaration keys still sees
 * the complete policy.</p>
 */
public final class StatusDeclaration {

    public static final int PROTOCOL = 2;
    /** Sibling status key carrying the optional compression declaration. */
    public static final String COMPRESSION_KEY = "hyperconduitCompression";

    private StatusDeclaration() {
    }

    /** Returns the declaration, or {@code null} when no tunnel is running. */
    public static JsonObject fromRunning(VelocityConfig runningConfig) {
        if (runningConfig == null || !runningConfig.enabled) {
            return null;
        }
        JsonObject declaration = new JsonObject();
        declaration.addProperty("protocol", PROTOCOL);
        declaration.addProperty("enabled", true);
        declaration.addProperty("tcpAllowed", true);
        declaration.addProperty("disableBrutal", runningConfig.disableBrutal);
        declaration.addProperty("tokenRequired",
                runningConfig.serverToken != null && !runningConfig.serverToken.isEmpty());
        return declaration;
    }

    /**
     * Returns the sibling compression declaration from the same running snapshot, or {@code null}
     * when no tunnel is running. {@code none} is declared as {@code {"algorithm":"none"}} so a
     * reader can distinguish "compression off" from "older sidecar did not declare it".
     */
    public static JsonObject compressionFromRunning(VelocityConfig runningConfig) {
        if (runningConfig == null || !runningConfig.enabled) {
            return null;
        }
        CompressionDetails compression = CompressionDetails.of(
                runningConfig.compressionAlgorithm, runningConfig.compressionPreset);
        if (compression == null) {
            return null;
        }
        JsonObject object = new JsonObject();
        object.addProperty("algorithm", compression.algorithm());
        if (compression.preset() != null) {
            object.addProperty("preset", compression.preset());
        }
        return object;
    }
}
