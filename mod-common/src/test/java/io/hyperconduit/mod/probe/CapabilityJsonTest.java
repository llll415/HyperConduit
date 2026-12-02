package io.hyperconduit.mod.probe;

import org.junit.jupiter.api.Test;
import static org.junit.jupiter.api.Assertions.*;

class CapabilityJsonTest {
    private static final String ENABLED =
            "{\"protocol\":2,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true}";
    private static final String DISABLED =
            "{\"protocol\":2,\"enabled\":false,\"tcpAllowed\":true,\"disableBrutal\":true,\"tokenRequired\":false}";

    @Test void readsCapabilityWithoutConfusingVanillaFields() {
        assertEquals(Capability.UNDECLARED, CapabilityJson.read("{\"description\":\"hyperconduit\",\"players\":{}}"));
        assertEquals(Capability.ENABLED, CapabilityJson.read("{\"description\":{},\"hyperconduit\":" + ENABLED + "}"));
        assertEquals(Capability.DISABLED, CapabilityJson.read("{\"hyperconduit\":" + DISABLED + "}"));
        assertEquals(Capability.INCOMPATIBLE, CapabilityJson.read("{\"hyperconduit\":{\"protocol\":1,\"enabled\":true}}"));
    }

    @Test void exposesFullPolicyOnlyForCompatibleDeclarations() {
        var details = CapabilityJson.readDetails("{\"hyperconduit\":" + ENABLED + "}");
        assertEquals(Capability.ENABLED, details.state());
        assertTrue(details.compatible());
        assertTrue(details.enabled());
        assertTrue(details.tcpAllowed());
        assertFalse(details.disableBrutal());
        assertTrue(details.tokenRequired());

        var old = CapabilityJson.readDetails("{\"hyperconduit\":{\"protocol\":1,\"enabled\":true}}");
        assertEquals(Capability.INCOMPATIBLE, old.state());
        assertFalse(old.compatible());
        assertNull(old.tcpAllowed());
    }

    @Test void siblingCompressionKeepsTheOriginalFiveFieldPolicy() {
        String withZstd = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"zstd\",\"preset\":\"balanced\"}}";
        var details = CapabilityJson.readDetails(withZstd);
        assertEquals(Capability.ENABLED, details.state());
        assertTrue(details.compatible());
        assertNotNull(details.compression());
        assertTrue(details.compression().enabled());
        assertEquals("balanced", details.compression().preset());

        String withLz4 = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"lz4\",\"preset\":\"hc9\"}}";
        var lz4 = CapabilityJson.readDetails(withLz4);
        assertEquals("lz4", lz4.compression().algorithm());
        assertEquals("hc9", lz4.compression().preset());
        assertTrue(lz4.compression().enabled());

        String withS2 = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"s2\",\"preset\":\"best\"}}";
        var s2 = CapabilityJson.readDetails(withS2);
        assertEquals("s2", s2.compression().algorithm());
        assertEquals("best", s2.compression().preset());
        assertTrue(s2.compression().enabled());

        String withLzma2 = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"lzma2\",\"preset\":\"fast\"}}";
        var lzma2 = CapabilityJson.readDetails(withLzma2);
        assertEquals("lzma2", lzma2.compression().algorithm());
        assertTrue(lzma2.compression().enabled());

        String withLzma2Better = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"lzma2\",\"preset\":\"better\"}}";
        var lzma2Better = CapabilityJson.readDetails(withLzma2Better);
        assertEquals("better", lzma2Better.compression().preset());

        String withBrotli = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"brotli\",\"preset\":\"q4\"}}";
        var brotli = CapabilityJson.readDetails(withBrotli);
        assertEquals("brotli", brotli.compression().algorithm());
        assertEquals("q4", brotli.compression().preset());
        assertTrue(brotli.compression().enabled());

        String withKanzi = "{\"hyperconduit\":" + ENABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"kanzi\",\"preset\":\"l3\"}}";
        var kanzi = CapabilityJson.readDetails(withKanzi);
        assertEquals("kanzi", kanzi.compression().algorithm());
        assertEquals("l3", kanzi.compression().preset());
        assertTrue(kanzi.compression().enabled());

        String withNone = "{\"hyperconduit\":" + DISABLED + ","
                + "\"hyperconduitCompression\":{\"algorithm\":\"none\"}}";
        var none = CapabilityJson.readDetails(withNone);
        assertEquals(Capability.DISABLED, none.state());
        assertNotNull(none.compression());
        assertFalse(none.compression().enabled());

        // Old declarations without the sibling still parse as a complete policy.
        var old = CapabilityJson.readDetails("{\"hyperconduit\":" + ENABLED + "}");
        assertTrue(old.compatible());
        assertNull(old.compression());

        // The five-field declaration must never grow compression keys, or an older reader that
        // rejects extra keys would lose tcpAllowed/tokenRequired.
        String embedded = "{\"hyperconduit\":{\"protocol\":2,\"enabled\":true,\"tcpAllowed\":true,"
                + "\"disableBrutal\":false,\"tokenRequired\":true,"
                + "\"compressionAlgorithm\":\"zstd\",\"compressionPreset\":\"fast\"}}";
        assertEquals(Capability.UNKNOWN, CapabilityJson.readDetails(embedded).state(), embedded);

        // A malformed sibling is ignored; the original five-field policy stays usable.
        for (String raw : new String[]{
                "{\"hyperconduit\":" + ENABLED + ",\"hyperconduitCompression\":{\"preset\":\"fast\"}}",
                "{\"hyperconduit\":" + ENABLED + ",\"hyperconduitCompression\":{\"algorithm\":\"zstd\"}}",
                "{\"hyperconduit\":" + ENABLED + ",\"hyperconduitCompression\":{\"algorithm\":\"lz4\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"lz4\",\"preset\":\"hc0\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"s2\",\"preset\":\"balanced\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"lzma2\",\"preset\":\"best\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"brotli\",\"preset\":\"q12\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"kanzi\",\"preset\":\"l10\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"kanzi\",\"preset\":\"fast\"}}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"none\",\"preset\":\"fast\"}}",
                "{\"hyperconduit\":" + ENABLED + ",\"hyperconduitCompression\":\"bad\"}",
                "{\"hyperconduit\":" + ENABLED
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"zstd\",\"preset\":\"fast\"}"
                        + ",\"hyperconduitCompression\":{\"algorithm\":\"best\"}}"}) {
            var parsed = CapabilityJson.readDetails(raw);
            assertEquals(Capability.ENABLED, parsed.state(), raw);
            assertTrue(parsed.compatible(), raw);
            assertNull(parsed.compression(), raw);
        }
    }

    @Test void duplicateFieldsAndMalformedDeclarationsAreNotAccepted() {
        for (String raw : new String[]{
                "{\"hyperconduit\":{\"protocol\":2,\"protocol\":2,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true}}",
                "{\"hyperconduit\":{},\"hyperconduit\":" + ENABLED + "}",
                "{\"hyperconduit\":{\"protocol\":2.0,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true}}",
                "{\"hyperconduit\":{\"protocol\":2e0,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true}}",
                "{\"hyperconduit\":{\"protocol\":02,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true}}",
                "{\"hyperconduit\":{\"protocol\":2,\"enabled\":\"true\",\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true}}",
                "{\"hyperconduit\":{\"protocol\":2,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false}}",
                "{\"hyperconduit\":{\"protocol\":2,\"enabled\":true,\"tcpAllowed\":true,\"disableBrutal\":false,\"tokenRequired\":true,\"token\":\"no\"}}",
                "{", "{} {}"}) {
            assertEquals(Capability.UNKNOWN, CapabilityJson.read(raw), raw);
        }
    }
}
