package io.hyperconduit.mod.probe;

import com.google.gson.stream.JsonReader;
import com.google.gson.stream.JsonToken;
import io.hyperconduit.sidecar.CompressionDetails;

import java.io.StringReader;
import java.util.HashSet;
import java.util.Set;

/**
 * Reads only the discovery field, rejecting ambiguity without breaking vanilla status.
 *
 * <p>The {@code hyperconduit} object stays the strict original five-field declaration. Optional
 * compression is read from a sibling top-level {@code hyperconduitCompression} object so a reader
 * that only knows the five-field schema (an older client) still sees the full policy.
 */
public final class CapabilityJson {
    /** Sibling status key carrying the optional compression declaration. */
    public static final String COMPRESSION_KEY = "hyperconduitCompression";
    private static final String DECLARATION_KEY = "hyperconduit";

    private CapabilityJson() {}

    /** State-only compatibility view. */
    public static Capability read(String raw) {
        return readDetails(raw).state();
    }

    /**
     * Reads the exact five-field declaration plus the optional sibling compression object. A
     * duplicate or unknown field in the declaration, a wrong type, a malformed object or trailing
     * data is {@link Capability#UNKNOWN}. A valid object with a different positive protocol is
     * {@link Capability#INCOMPATIBLE} and exposes no policy. A malformed compression sibling is
     * ignored, never a reason to discard an otherwise valid policy.
     */
    public static CapabilityDetails readDetails(String raw) {
        if (raw == null) return CapabilityDetails.UNDECLARED;
        try {
            JsonReader reader = new JsonReader(new StringReader(raw));
            reader.setLenient(false);
            if (reader.peek() != JsonToken.BEGIN_OBJECT) return CapabilityDetails.UNKNOWN;
            reader.beginObject();
            CapabilityDetails result = CapabilityDetails.UNDECLARED;
            CompressionDetails compression = null;
            boolean seenDeclaration = false;
            boolean seenCompression = false;
            while (reader.hasNext()) {
                String name = reader.nextName();
                if (DECLARATION_KEY.equals(name)) {
                    if (seenDeclaration) return CapabilityDetails.UNKNOWN;
                    seenDeclaration = true;
                    if (reader.peek() != JsonToken.BEGIN_OBJECT) return CapabilityDetails.UNKNOWN;
                    CapabilityDetails declaration = readDeclaration(reader);
                    if (declaration == null) return CapabilityDetails.UNKNOWN;
                    result = declaration;
                } else if (COMPRESSION_KEY.equals(name)) {
                    if (seenCompression) {
                        // Compression is advisory display data: a duplicate must not erase a
                        // valid five-field policy.
                        reader.skipValue();
                        compression = null;
                        continue;
                    }
                    seenCompression = true;
                    if (reader.peek() != JsonToken.BEGIN_OBJECT) {
                        reader.skipValue();
                        compression = null;
                    } else {
                        compression = readCompression(reader);
                    }
                } else {
                    reader.skipValue();
                }
            }
            reader.endObject();
            if (reader.peek() != JsonToken.END_DOCUMENT) return CapabilityDetails.UNKNOWN;
            if (!result.hasPolicy()) return result;
            return result.withCompression(compression);
        } catch (Exception invalid) {
            return CapabilityDetails.UNKNOWN;
        }
    }

    /** Returns null for an invalid object; the caller then abandons the reader. */
    private static CapabilityDetails readDeclaration(JsonReader reader) throws java.io.IOException {
        reader.beginObject();
        Set<String> keys = new HashSet<>(5);
        Integer protocol = null;
        Boolean enabled = null;
        Boolean tcpAllowed = null;
        Boolean disableBrutal = null;
        Boolean tokenRequired = null;
        while (reader.hasNext()) {
            String key = reader.nextName();
            if (!keys.add(key)) return null;
            switch (key) {
                case "protocol" -> {
                    if (reader.peek() != JsonToken.NUMBER) return null;
                    String raw = reader.nextString();
                    if (!raw.matches("[1-9][0-9]{0,8}")) return null;
                    protocol = Integer.parseInt(raw);
                }
                case "enabled" -> {
                    if (reader.peek() != JsonToken.BOOLEAN) return null;
                    enabled = reader.nextBoolean();
                }
                case "tcpAllowed" -> {
                    if (reader.peek() != JsonToken.BOOLEAN) return null;
                    tcpAllowed = reader.nextBoolean();
                }
                case "disableBrutal" -> {
                    if (reader.peek() != JsonToken.BOOLEAN) return null;
                    disableBrutal = reader.nextBoolean();
                }
                case "tokenRequired" -> {
                    if (reader.peek() != JsonToken.BOOLEAN) return null;
                    tokenRequired = reader.nextBoolean();
                }
                default -> {
                    return null;
                }
            }
        }
        reader.endObject();
        if (protocol == null || protocol < 1 || protocol > 999_999_999) return null;
        if (protocol != Capability.PROTOCOL) return CapabilityDetails.INCOMPATIBLE;
        if (keys.size() != 5 || enabled == null || tcpAllowed == null
                || disableBrutal == null || tokenRequired == null) {
            return null;
        }
        return CapabilityDetails.declaration(enabled, tcpAllowed, disableBrutal, tokenRequired);
    }

    /**
     * Reads the optional sibling compression object. Malformed values are consumed and reported as
     * {@code null} (undeclared) so an older or newer writer cannot invalidate the base policy.
     */
    private static CompressionDetails readCompression(JsonReader reader) throws java.io.IOException {
        reader.beginObject();
        Set<String> keys = new HashSet<>(2);
        String algorithm = null;
        String preset = null;
        boolean valid = true;
        while (reader.hasNext()) {
            String key = reader.nextName();
            if (!keys.add(key)) {
                valid = false;
                reader.skipValue();
                continue;
            }
            switch (key) {
                case "algorithm" -> {
                    if (reader.peek() == JsonToken.STRING) {
                        algorithm = reader.nextString();
                    } else {
                        valid = false;
                        reader.skipValue();
                    }
                }
                case "preset" -> {
                    if (reader.peek() == JsonToken.STRING) {
                        preset = reader.nextString();
                    } else {
                        valid = false;
                        reader.skipValue();
                    }
                }
                default -> {
                    valid = false;
                    reader.skipValue();
                }
            }
        }
        reader.endObject();
        if (!valid || algorithm == null) return null;
        if (CompressionDetails.NONE.equalsIgnoreCase(algorithm)) {
            return preset == null ? new CompressionDetails(CompressionDetails.NONE, null) : null;
        }
        CompressionDetails parsed = CompressionDetails.of(algorithm, preset);
        return parsed != null && parsed.enabled() ? parsed : null;
    }
}
