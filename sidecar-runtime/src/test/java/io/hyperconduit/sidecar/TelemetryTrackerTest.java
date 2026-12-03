package io.hyperconduit.sidecar;

import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/** Parser and rate tests with no process, no Minecraft, and no sidecar binary. */
class TelemetryTrackerTest {

    @Test
    void parsesStrictStatsAndAllConnectionFields() throws Exception {
        TelemetryTracker.Frame frame = parse(stats(3, 2_000_000_000L, false,
                conn(1, "bbr", 0, 5_000_000, 1_000, 2_000),
                conn(2, "brutal", 1_250_000, 0, 0, 0)));
        assertNotNull(frame);
        assertEquals(3, frame.sequence());
        assertEquals(2_000_000_000L, frame.elapsedNanos());
        assertFalse(frame.truncated());
        assertEquals(2, frame.connections().size());
        TelemetryTracker.Sample first = frame.connections().get(0);
        assertEquals(1, first.id());
        assertEquals("bbr", first.congestion());
        assertEquals(0, first.txTargetBytesPerSecond());
        assertEquals(5_000_000, first.smoothedRttNanos());
        assertEquals(1_000, first.bytesSent());
        assertEquals(2_000, first.bytesReceived());
        assertEquals("brutal", frame.connections().get(1).congestion());
    }

    @Test
    void rejectsUnknownDuplicateAndOutOfRangeFields() {
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":1,\"elapsedNanos\":1,"
                + "\"connections\":[],\"bindings\":[],\"truncated\":false,\"extra\":1}");
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":1,\"sequence\":2,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":false}");
        assertInvalid(stats(1, 1, false, "{\"id\":1,\"congestion\":\"bbr\","
                + "\"txTargetBytesPerSecond\":0,\"smoothedRttNanos\":0,\"bytesSent\":0,"
                + "\"bytesReceived\":0,\"peer\":\"x\"}"));
        assertInvalid(stats(1, 1, false, "{\"id\":1,\"id\":2,\"congestion\":\"bbr\","
                + "\"txTargetBytesPerSecond\":0,\"smoothedRttNanos\":0,\"bytesSent\":0,"
                + "\"bytesReceived\":0}"));
        assertInvalid(stats(0, 1, false));
        assertInvalid(stats(1, 0, false));
        assertInvalid(stats(1, 1, false, conn(0, "bbr", 0, 0, 0, 0)));
        assertInvalid(stats(1, 1, false, conn(1, "cubic", 0, 0, 0, 0)));
        assertInvalid(stats(1, 1, false, conn(1, "bbr", 0, -1, 0, 0)));
        assertInvalid(stats(1, 1, false, conn(1, "bbr", -1, 0, 0, 0)));
        // Only Brutal has a fixed target; BBR/Reno must report zero.
        assertInvalid(stats(1, 1, false, conn(1, "bbr", 1, 0, 0, 0)));
        assertInvalid(stats(1, 1, false, conn(1, "reno", 1, 0, 0, 0)));
        assertInvalid(stats(1, 1, false, conn(1, "brutal", 0, 0, 0, 0)));
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":1e3,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":false}");
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":01,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":false}");
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":9223372036854775808,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":false}");
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":1,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":\"false\"}");
        assertInvalid("{\"version\":2,\"event\":\"stats\",\"sequence\":1,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":false}");
        assertInvalid("{\"version\":1,\"event\":\"ready\",\"sequence\":1,"
                + "\"elapsedNanos\":1,\"connections\":[],\"bindings\":[],\"truncated\":false}");
        assertInvalid(stats(1, 1, false) + "{}");
    }

    @Test
    void acceptsTheOlderOptionalBindingListAndStillRejectsUnknownRootFields() throws Exception {
        String withBindings = "{\"version\":1,\"event\":\"stats\",\"sequence\":1,"
                + "\"elapsedNanos\":1000000000,\"connections\":[],\"bindings\":[],"
                + "\"truncated\":false}";
        assertNotNull(parse(withBindings));
        assertInvalid("{\"version\":1,\"event\":\"stats\",\"sequence\":1,"
                + "\"elapsedNanos\":1000000000,\"connections\":[],\"unknown\":[],"
                + "\"truncated\":false}");
    }

    @Test
    void parsesOptionalCompressionAndP95WithoutBreakingOldFrames() throws Exception {
        String line = "{\"version\":1,\"event\":\"stats\",\"sequence\":1,\"elapsedNanos\":1000000000,"
                + "\"connections\":[{\"id\":1,\"congestion\":\"bbr\",\"txTargetBytesPerSecond\":0,"
                + "\"smoothedRttNanos\":38000000,\"bytesSent\":1000,\"bytesReceived\":2000,"
                + "\"compression\":{\"algorithm\":\"zstd\",\"preset\":\"best\",\"streams\":1,"
                + "\"txPlaintextBytes\":1000,\"txFramedBytes\":800,"
                + "\"rxPlaintextBytes\":2000,\"rxFramedBytes\":2200,"
                + "\"txCodecP95Nanos\":420000,\"rxCodecP95Nanos\":80000,"
                + "\"txCodecSamples\":120,\"rxCodecSamples\":90},"
                + "\"rttP95Nanos\":120000000,\"rttSamples\":12}],\"truncated\":false}";
        TelemetryTracker.Frame frame = parse(line);
        assertNotNull(frame);
        TelemetryTracker.Sample sample = frame.connections().get(0);
        assertEquals("zstd", sample.compression().algorithm());
        assertEquals("best", sample.compression().preset());
        assertEquals(120_000_000L, sample.rttP95Nanos());
        assertEquals(800, sample.txFramedBytes());
        assertEquals(420_000L, sample.txCodecP95Nanos());
        assertEquals(80_000L, sample.rxCodecP95Nanos());
        assertEquals(120, sample.txCodecSamples());
        assertEquals(90, sample.rxCodecSamples());

        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(frame));
        TelemetrySnapshot.Connection.Compression compression =
                tracker.get().connections().get(1L).compression();
        assertNotNull(compression);
        assertTrue(compression.enabled());
        assertEquals("best", compression.preset());
        assertEquals(1, compression.streams());
        assertEquals(420_000L, compression.txCodecP95Nanos());
        assertEquals(80_000L, compression.rxCodecP95Nanos());
        assertEquals(120, compression.txCodecSamples());
        assertEquals(90, compression.rxCodecSamples());
        assertEquals(120_000_000L, tracker.get().connections().get(1L).rttP95Nanos());

        // An older sidecar has the same compression object without the codec fields; they read
        // as zero (sampling), never as a reason to drop the frame.
        String legacy = "{\"version\":1,\"event\":\"stats\",\"sequence\":1,"
                + "\"elapsedNanos\":1000000000,\"connections\":[{\"id\":1,"
                + "\"congestion\":\"bbr\",\"txTargetBytesPerSecond\":0,"
                + "\"smoothedRttNanos\":38000000,\"bytesSent\":1000,\"bytesReceived\":2000,"
                + "\"compression\":{\"algorithm\":\"zstd\",\"preset\":\"best\",\"streams\":1,"
                + "\"txPlaintextBytes\":1000,\"txFramedBytes\":800,"
                + "\"rxPlaintextBytes\":2000,\"rxFramedBytes\":2200}}],\"truncated\":false}";
        TelemetryTracker.Frame legacyFrame = parse(legacy);
        assertNotNull(legacyFrame);
        assertEquals(0L, legacyFrame.connections().get(0).txCodecP95Nanos());
        assertEquals(0L, legacyFrame.connections().get(0).rxCodecP95Nanos());
        assertEquals(0L, legacyFrame.connections().get(0).txCodecSamples());
        assertEquals(0L, legacyFrame.connections().get(0).rxCodecSamples());

        // A malformed optional codec value is ignored without dropping the frame.
        TelemetryTracker.Frame malformedCodec = parse(line
                .replace("\"txCodecP95Nanos\":420000", "\"txCodecP95Nanos\":-1"));
        assertNotNull(malformedCodec);
        assertEquals(0L, malformedCodec.connections().get(0).txCodecP95Nanos());
        assertEquals(120, malformedCodec.connections().get(0).txCodecSamples());

        // A malformed optional pair is ignored, never a reason to drop the whole frame.
        String malformed = line.replace("\"preset\":\"best\"", "\"preset\":\"fastest\"");
        TelemetryTracker.Frame tolerant = parse(malformed);
        assertNotNull(tolerant);
        assertNull(tolerant.connections().get(0).compression());

        TelemetryTracker.Frame lz4Frame = parse(line
                .replace("\"algorithm\":\"zstd\"", "\"algorithm\":\"lz4\"")
                .replace("\"preset\":\"best\"", "\"preset\":\"hc9\""));
        assertNotNull(lz4Frame);
        assertEquals("hc9", lz4Frame.connections().get(0).compression().preset());
        TelemetryTracker lz4Tracker = new TelemetryTracker();
        assertTrue(lz4Tracker.accept(lz4Frame));
        assertTrue(lz4Tracker.get().connections().get(1L).compression().enabled());

        TelemetryTracker.Frame kanziFrame = parse(line
                .replace("\"algorithm\":\"zstd\"", "\"algorithm\":\"kanzi\"")
                .replace("\"preset\":\"best\"", "\"preset\":\"l3\""));
        assertNotNull(kanziFrame);
        assertEquals("l3", kanziFrame.connections().get(0).compression().preset());
        TelemetryTracker kanziTracker = new TelemetryTracker();
        assertTrue(kanziTracker.accept(kanziFrame));
        TelemetrySnapshot.Connection.Compression kanzi =
                kanziTracker.get().connections().get(1L).compression();
        assertNotNull(kanzi);
        assertTrue(kanzi.enabled());
        assertEquals("kanzi", kanzi.algorithm());
    }

    @Test
    void rejectsMoreThan128ConnectionsAndDuplicateIds() {
        List<String> many = new ArrayList<>();
        for (int i = 1; i <= 129; i++) many.add(conn(i, "bbr", 0, 0, 0, 0));
        assertInvalid(stats(1, 1, false, many.toArray(String[]::new)));
        assertInvalid(stats(1, 1, false,
                conn(7, "bbr", 0, 0, 0, 0), conn(7, "reno", 0, 0, 0, 0)));
    }

    @Test
    void parsesStrictBindingsAndMatchesExactEndpoints() throws Exception {
        TelemetryTracker.Frame frame = parse(statsWithBindings(1, 1, false,
                conn(7, "bbr", 0, 0, 0, 0),
                binding(7, 0, "127.0.0.1:40001", "203.0.113.5:5555"),
                binding(7, 1, "[::1]:40002", "[2001:db8::1]:5556")));
        assertNotNull(frame);
        assertEquals(2, frame.bindings().size());
        assertEquals(0, frame.bindings().get(0).streamId());
        assertEquals(1, frame.bindings().get(1).streamId());

        TelemetrySnapshot snapshot = new TelemetrySnapshot(1, 1, false, System.nanoTime(),
                Map.of(), frame.bindings());
        TelemetrySnapshot.Bridge exact = snapshot.bridgeFor(address("127.0.0.1", 40001));
        assertNotNull(exact);
        assertEquals(7, exact.connectionId());
        assertEquals("203.0.113.5:5555", exact.peerAddress());
        assertNotNull(snapshot.bridgeFor(address("::1", 40002)));
        // Same host, different port is not a match.
        assertNull(snapshot.bridgeFor(address("127.0.0.1", 40003)));
        assertNull(snapshot.bridgeFor(null));
        // An IPv4-mapped IPv6 socket is the same endpoint as IPv4.
        assertNotNull(snapshot.bridgeFor(mappedAddress("127.0.0.1", 40001)));
    }

    @Test
    void rejectsInvalidAndAmbiguousBindings() throws IOException {
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, 0, "localhost:40001", "203.0.113.5:5555")));
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, 0, "127.0.0.1:0", "203.0.113.5:5555")));
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, 0, "127.0.0.1:40001", "203.0.113.5:0")));
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, 0, "0.0.0.0:40001", "203.0.113.5:5555")));
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(0, 0, "127.0.0.1:40001", "203.0.113.5:5555")));
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, -1, "127.0.0.1:40001", "203.0.113.5:5555")));
        // Duplicate local endpoints make association ambiguous.
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, 0, "127.0.0.1:40001", "203.0.113.5:5555"),
                binding(2, 0, "127.0.0.1:40001", "203.0.113.6:5556")));
        // Duplicate connection/stream identities are also ambiguous.
        assertInvalid(statsWithBindings(1, 1, false, "",
                binding(1, 0, "127.0.0.1:40001", "203.0.113.5:5555"),
                binding(1, 0, "127.0.0.1:40002", "203.0.113.6:5556")));
        assertInvalid(statsWithBindings(1, 1, false, "",
                "{\"connectionId\":1,\"streamId\":0,\"localAddr\":\"127.0.0.1:40001\","
                        + "\"peerAddr\":\"203.0.113.5:5555\",\"extra\":1}"));
        // A frame without bindings is still valid: the list is additive, so a
        // sidecar that predates bridge association (or has no bridge streams)
        // simply reports no bindings.
        TelemetryTracker.Frame noBindings = parse("{\"version\":1,\"event\":\"stats\",\"sequence\":1,"
                + "\"elapsedNanos\":1,\"connections\":[],\"truncated\":false}");
        assertNotNull(noBindings);
        assertTrue(noBindings.bindings().isEmpty());

        List<String> many = new ArrayList<>();
        for (int i = 0; i < TelemetryTracker.MAX_BINDINGS + 1; i++) {
            many.add(binding(1, i, "127.0.0.1:" + (42000 + i), "203.0.113.1:" + (42000 + i)));
        }
        assertInvalid(statsWithBindings(1, 1, false, "", many.toArray(String[]::new)));
    }

    @Test
    void ratesNeedTwoSamplesAndCounterDecreaseRebaselines() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(parse(stats(1, 1_000_000_000L, false,
                conn(1, "bbr", 0, 5_000_000, 1_000, 2_000)))));
        TelemetrySnapshot first = tracker.get();
        assertNotNull(first);
        assertFalse(first.connections().get(1L).ratesAvailable());
        assertEquals(0.0, first.connections().get(1L).sentBytesPerSecond());

        assertTrue(tracker.accept(parse(stats(2, 2_000_000_000L, false,
                conn(1, "bbr", 0, 5_000_000, 3_000, 6_000)))));
        TelemetrySnapshot second = tracker.get();
        assertNotNull(second);
        TelemetrySnapshot.Connection rate = second.connections().get(1L);
        assertTrue(rate.ratesAvailable());
        assertEquals(2_000.0, rate.sentBytesPerSecond(), 0.001);
        assertEquals(4_000.0, rate.receivedBytesPerSecond(), 0.001);

        // A counter decrease is not negative throughput: it re-baselines.
        assertTrue(tracker.accept(parse(stats(3, 3_000_000_000L, false,
                conn(1, "bbr", 0, 5_000_000, 1_000, 1_000)))));
        TelemetrySnapshot decreased = tracker.get();
        assertNotNull(decreased);
        assertFalse(decreased.connections().get(1L).ratesAvailable());

        assertTrue(tracker.accept(parse(stats(4, 4_000_000_000L, false,
                conn(1, "bbr", 0, 5_000_000, 2_000, 3_000)))));
        TelemetrySnapshot rebased = tracker.get();
        assertNotNull(rebased);
        assertTrue(rebased.connections().get(1L).ratesAvailable());
        assertEquals(1_000.0, rebased.connections().get(1L).sentBytesPerSecond(), 0.001);
        assertEquals(2_000.0, rebased.connections().get(1L).receivedBytesPerSecond(), 0.001);
    }

    @Test
    void removedConnectionsDisappearOnTheNextFrame() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        tracker.accept(parse(stats(1, 1_000_000_000L, false,
                conn(1, "bbr", 0, 0, 0, 0), conn(2, "reno", 0, 0, 0, 0))));
        assertEquals(2, tracker.get().connections().size());
        tracker.accept(parse(stats(2, 2_000_000_000L, false,
                conn(1, "bbr", 0, 0, 0, 0))));
        assertEquals(1, tracker.get().connections().size());
        assertNull(tracker.get().connections().get(2L));
    }

    @Test
    void sequenceGapsAreAcceptedButOutOfOrderFramesClearTelemetry() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(parse(stats(1, 1_000_000_000L, false))));
        assertTrue(tracker.accept(parse(stats(5, 2_000_000_000L, false))));

        assertFalse(tracker.accept(parse(stats(5, 3_000_000_000L, false))));
        assertNull(tracker.get());
        assertTrue(tracker.accept(parse(stats(6, 4_000_000_000L, false))));
        assertFalse(tracker.accept(parse(stats(7, 4_000_000_000L, false))));
        assertNull(tracker.get());
    }

    @Test
    void rejectedSequenceKeepsHighWaterSoOlderFramesStayRejected() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(parse(stats(5, 5_000_000_000L, false))));
        // seq4 is older than the accepted high-water seq5.
        assertFalse(tracker.accept(parse(stats(4, 6_000_000_000L, false))));
        assertNull(tracker.get());
        // Only a genuinely newer sequence is accepted.
        assertTrue(tracker.accept(parse(stats(6, 7_000_000_000L, false))));
    }

    @Test
    void invalidFrameAdvancesHighWaterAndDropsBaseline() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(parse(stats(4, 4_000_000_000L, false))));
        assertNotNull(tracker.get());

        // Invalid for an unknown connection field, but sequence 5 is parseable.
        tracker.reject(TelemetryTracker.parseRoot(stats(5, 5_000_000_000L, false,
                "{\"id\":1,\"congestion\":\"bbr\",\"txTargetBytesPerSecond\":0,"
                        + "\"smoothedRttNanos\":0,\"bytesSent\":0,\"bytesReceived\":0,"
                        + "\"peer\":\"x\"}")));
        assertNull(tracker.get());
        assertFalse(tracker.accept(parse(stats(4, 6_000_000_000L, false))));
        assertNull(tracker.get());
        assertTrue(tracker.accept(parse(stats(6, 7_000_000_000L, false))));
    }

    @Test
    void duplicateStatsFieldsStillAdvanceHighWater() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(parse(stats(4, 4_000_000_000L, false))));

        TelemetryTracker.DuplicateFieldException duplicate = org.junit.jupiter.api.Assertions.assertThrows(
                TelemetryTracker.DuplicateFieldException.class,
                () -> TelemetryTracker.parseRoot(stats(5, 5_000_000_000L, false,
                        "{\"id\":1,\"id\":2,\"congestion\":\"bbr\","
                                + "\"txTargetBytesPerSecond\":0,\"smoothedRttNanos\":0,"
                                + "\"bytesSent\":0,\"bytesReceived\":0}")));
        assertEquals("stats", duplicate.root().get("event"));
        tracker.reject(duplicate.root());
        assertNull(tracker.get());
        assertFalse(tracker.accept(parse(stats(4, 6_000_000_000L, false))));
        assertTrue(tracker.accept(parse(stats(6, 7_000_000_000L, false))));
    }

    @Test
    void syntacticallyMalformedStatsStillKeepsSequenceHighWater() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        assertTrue(tracker.accept(parse(stats(4, 4_000_000_000L, false))));
        tracker.reject("{\"version\":1,\"event\":\"stats\",\"sequence\":5,\"elapsedNanos\":5");
        assertNull(tracker.get());
        assertFalse(tracker.accept(parse(stats(4, 6_000_000_000L, false))));
        assertTrue(tracker.accept(parse(stats(6, 7_000_000_000L, false))));
    }

    @Test
    void staleGapResetsRateBaseline() throws Exception {
        TelemetryTracker tracker = new TelemetryTracker();
        long now = System.nanoTime();
        tracker.accept(parse(stats(1, 1_000_000_000L, false,
                conn(1, "bbr", 0, 0, 1_000, 2_000))), now - 4_000_000_000L);
        // The first frame is already stale, but the second frame is current.
        // A gap longer than 3.5s must not compute a rate across the gap.
        tracker.accept(parse(stats(2, 2_000_000_000L, false,
                conn(1, "bbr", 0, 0, 5_000, 9_000))), now);
        TelemetrySnapshot snapshot = tracker.get();
        assertNotNull(snapshot);
        assertFalse(snapshot.connections().get(1L).ratesAvailable());
        assertEquals(0.0, snapshot.connections().get(1L).sentBytesPerSecond());
    }

    @Test
    void staleSnapshotsReportUnavailable() {
        long now = System.nanoTime();
        Map<Long, TelemetrySnapshot.Connection> connections = Map.of();
        TelemetrySnapshot live = new TelemetrySnapshot(1, 1, false, now, connections, List.of());
        TelemetrySnapshot stale = new TelemetrySnapshot(1, 1, false,
                now - TelemetrySnapshot.STALE_NANOS - 1, connections, List.of());
        assertTrue(live.available());
        assertFalse(stale.available());
    }

    private static TelemetryTracker.Frame parse(String line) throws IOException {
        return TelemetryTracker.parseStats(TelemetryTracker.parseRoot(line));
    }

    private static void assertInvalid(String line) {
        try {
            assertNull(parse(line), () -> "accepted invalid stats: " + line);
        } catch (IOException expected) {
            // A syntactically invalid line is also telemetry-only invalid.
        }
    }

    private static String stats(long sequence, long elapsed, boolean truncated,
                                String... connections) {
        return "{\"version\":1,\"event\":\"stats\",\"sequence\":" + sequence
                + ",\"elapsedNanos\":" + elapsed + ",\"connections\":["
                + String.join(",", connections) + "],\"bindings\":[],\"truncated\":" + truncated + "}";
    }

    private static String statsWithBindings(long sequence, long elapsed, boolean truncated,
                                            String connections, String... bindings) {
        return "{\"version\":1,\"event\":\"stats\",\"sequence\":" + sequence
                + ",\"elapsedNanos\":" + elapsed + ",\"connections\":[" + connections
                + "],\"bindings\":[" + String.join(",", bindings) + "],\"truncated\":"
                + truncated + "}";
    }

    private static String binding(long connectionId, long streamId, String local, String peer) {
        return "{\"connectionId\":" + connectionId + ",\"streamId\":" + streamId
                + ",\"localAddr\":\"" + local + "\",\"peerAddr\":\"" + peer + "\"}";
    }

    private static String conn(long id, String congestion, long tx, long rtt,
                               long sent, long received) {
        return "{\"id\":" + id + ",\"congestion\":\"" + congestion
                + "\",\"txTargetBytesPerSecond\":" + tx
                + ",\"smoothedRttNanos\":" + rtt
                + ",\"bytesSent\":" + sent
                + ",\"bytesReceived\":" + received + "}";
    }

    private static InetSocketAddress address(String host, int port) throws IOException {
        return new InetSocketAddress(InetAddress.getByName(host), port);
    }

    private static InetSocketAddress mappedAddress(String host, int port) throws IOException {
        byte[] ipv4 = InetAddress.getByName(host).getAddress();
        byte[] mapped = new byte[16];
        mapped[10] = (byte) 0xff;
        mapped[11] = (byte) 0xff;
        System.arraycopy(ipv4, 0, mapped, 12, 4);
        return new InetSocketAddress(InetAddress.getByAddress(mapped), port);
    }
}
