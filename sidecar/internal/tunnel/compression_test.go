package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	hyclient "github.com/apernet/hysteria/core/v2/client"
	coreerrors "github.com/apernet/hysteria/core/v2/errors"

	"github.com/llll415/HyperConduit/sidecar/internal/compress"
	"github.com/llll415/HyperConduit/sidecar/internal/config"
	"github.com/llll415/HyperConduit/sidecar/internal/probe"
)

func startCompressionServer(t *testing.T, ctx context.Context, target string, id *testIdentity, algorithm, preset string, requestTimeoutMS int) *Endpoint {
	t.Helper()
	e, err := StartServer(ctx, config.Config{
		Listen:               "127.0.0.1:0",
		Target:               target,
		CertFile:             id.certFile,
		KeyFile:              id.keyFile,
		CompressionAlgorithm: algorithm,
		CompressionPreset:    preset,
		RequestTimeoutMS:     requestTimeoutMS,
	})
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func startCompressionClient(t *testing.T, ctx context.Context, serverAddr string, id *testIdentity) *Endpoint {
	t.Helper()
	e, err := StartClient(ctx, config.Config{
		Listen: "127.0.0.1:0",
		Server: serverAddr,
		CAFile: id.certFile,
	})
	if err != nil {
		t.Fatalf("StartClient: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func startCompressionServerWithMin(t *testing.T, ctx context.Context, target string, id *testIdentity, algorithm, preset string, minBytes int) *Endpoint {
	t.Helper()
	e, err := StartServer(ctx, config.Config{
		Listen:                 "127.0.0.1:0",
		Target:                 target,
		CertFile:               id.certFile,
		KeyFile:                id.keyFile,
		CompressionAlgorithm:   algorithm,
		CompressionPreset:      preset,
		CompressionMinBytes:    minBytes,
		CompressionMinBytesSet: true,
		RequestTimeoutMS:       5000,
	})
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func TestCompressionHostMinBytesRoundTrip(t *testing.T) {
	for _, minBytes := range []int{0, 128, 64 * 1024} {
		t.Run(fmt.Sprintf("min=%d", minBytes), func(t *testing.T) {
			ctx := newTestContext(t)
			id := newTestIdentity(t, "localhost")
			echo := newEchoServer(t)
			s := startCompressionServerWithMin(t, ctx, echo.Addr(), id, "zstd", "fast", minBytes)
			c := startCompressionClient(t, ctx, s.Addr().String(), id)

			payload := testPayload(256 * 1024)
			roundTrip(t, c.Addr().String(), payload)

			waitForCondition(t, ctx, 10*time.Second, "compression counters", func() bool {
				stats := compressionFor(t, c, "client")
				return stats.TxPlaintextBytes >= uint64(len(payload)) &&
					stats.RxPlaintextBytes >= uint64(len(payload))
			})
			serverStats := compressionFor(t, s, "server")
			if serverStats.Algorithm != "zstd" || serverStats.Preset != "fast" {
				t.Fatalf("server decision = %q/%q", serverStats.Algorithm, serverStats.Preset)
			}
			if got := c.Status().Errors[CodeCompressionUnsupported]; got != 0 {
				t.Fatalf("client recorded %d compression errors", got)
			}
		})
	}
}

// newRawCoreClient builds a client directly on the HY2 core with no stream
// wrapper. It behaves like a client from before the compression feature: it
// does not declare compression support, never sends a preface, and never
// frames its bytes. The error is returned so a test can assert the
// authentication-phase rejection.
func newRawCoreClient(t *testing.T, ctx context.Context, serverAddr string, id *testIdentity) (hyclient.ContextClient, error) {
	t.Helper()
	udpAddr, err := net.ResolveUDPAddr("udp", serverAddr)
	if err != nil {
		return nil, err
	}
	c, _, err := hyclient.NewClientContext(ctx, &hyclient.Config{
		ServerAddr:       udpAddr,
		TLSConfig:        hyclient.TLSConfig{ServerName: "localhost", RootCAs: id.pool},
		CongestionConfig: hyclient.CongestionConfig{Type: "bbr"},
	})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, nil
}

func rawCoreClient(t *testing.T, ctx context.Context, serverAddr string, id *testIdentity) hyclient.ContextClient {
	t.Helper()
	c, err := newRawCoreClient(t, ctx, serverAddr, id)
	if err != nil {
		t.Fatalf("NewClientContext: %v", err)
	}
	return c
}

// testPayload returns deterministic, well-compressible bytes.
func testPayload(n int) []byte {
	payload := make([]byte, n)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	return payload
}

func roundTrip(t *testing.T, listen string, payload []byte) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", listen, connDeadline)
	if err != nil {
		t.Fatalf("dial client listener: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(ioDeadline))

	writeErr := make(chan error, 1)
	go func() {
		_, err := conn.Write(payload)
		writeErr <- err
	}()
	reply := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatalf("read through tunnel: %v", err)
	}
	if err := <-writeErr; err != nil {
		t.Fatalf("write through tunnel: %v", err)
	}
	if !bytes.Equal(reply, payload) {
		t.Fatal("echoed payload differs from the original")
	}
}

func compressionFor(t *testing.T, e *Endpoint, role string) CompressionSnapshot {
	t.Helper()
	status := e.Status()
	if len(status.Connections) != 1 {
		t.Fatalf("%s has %d connections, want 1", role, len(status.Connections))
	}
	id := status.Connections[0].ID
	stats, ok := status.Compression[id]
	if !ok {
		t.Fatalf("%s has no compression entry for connection %d: %+v", role, id, status.Compression)
	}
	return stats
}

func TestCompressionZstdPresetsRoundTripAndTelemetry(t *testing.T) {
	for _, preset := range []string{"fast", "balanced", "best"} {
		t.Run(preset, func(t *testing.T) {
			ctx := newTestContext(t)
			id := newTestIdentity(t, "localhost")
			echo := newEchoServer(t)
			s := startCompressionServer(t, ctx, echo.Addr(), id, "zstd", preset, 5000)
			c := startCompressionClient(t, ctx, s.Addr().String(), id)

			payload := testPayload(256 * 1024)
			roundTrip(t, c.Addr().String(), payload)

			// Both ends record the actual negotiated result at connect time and
			// count business and framed bytes once the stream has run.
			waitForCondition(t, ctx, 10*time.Second, "client compression counters", func() bool {
				stats := compressionFor(t, c, "client")
				return stats.TxPlaintextBytes >= uint64(len(payload)) && stats.RxPlaintextBytes >= uint64(len(payload))
			})
			clientStats := compressionFor(t, c, "client")
			if clientStats.Algorithm != "zstd" || clientStats.Preset != preset {
				t.Fatalf("client decision = %q/%q, want zstd/%s", clientStats.Algorithm, clientStats.Preset, preset)
			}
			// Streams is the active-stream gauge, so it may already be back at
			// zero when the transfer has completed. The cumulative plaintext
			// and framed counters below are the proof that a stream ran.
			if clientStats.TxFramedBytes == 0 || clientStats.RxFramedBytes == 0 {
				t.Fatalf("framed counters were not recorded: %+v", clientStats)
			}
			if clientStats.TxFramedBytes >= clientStats.TxPlaintextBytes {
				t.Fatalf("compressible upload was not smaller: framed=%d plain=%d",
					clientStats.TxFramedBytes, clientStats.TxPlaintextBytes)
			}
			if clientStats.RxFramedBytes >= clientStats.RxPlaintextBytes {
				t.Fatalf("compressible download was not smaller: framed=%d plain=%d",
					clientStats.RxFramedBytes, clientStats.RxPlaintextBytes)
			}

			serverStats := compressionFor(t, s, "server")
			if serverStats.Algorithm != "zstd" || serverStats.Preset != preset {
				t.Fatalf("server decision = %q/%q, want zstd/%s", serverStats.Algorithm, serverStats.Preset, preset)
			}
			if serverStats.RxPlaintextBytes < uint64(len(payload)) {
				t.Fatalf("server received %d plaintext bytes, want at least %d",
					serverStats.RxPlaintextBytes, len(payload))
			}
			if serverStats.RxFramedBytes >= serverStats.RxPlaintextBytes {
				t.Fatalf("server upload was not compressed: framed=%d plain=%d",
					serverStats.RxFramedBytes, serverStats.RxPlaintextBytes)
			}
			if got := c.Status().Errors[CodeCompressionUnsupported]; got != 0 {
				t.Fatalf("client recorded %d compression errors", got)
			}
		})
	}
}

func TestCompressionCodecLatencyTelemetry(t *testing.T) {
	ctx := newTestContext(t)
	id := newTestIdentity(t, "localhost")
	echo := newEchoServer(t)
	s := startCompressionServer(t, ctx, echo.Addr(), id, "zstd", "fast", 5000)
	c := startCompressionClient(t, ctx, s.Addr().String(), id)

	// 16 full blocks per direction populate the per-connection codec rings.
	// The percentile itself is covered deterministically by the sampler unit
	// tests; here we verify the copy path actually feeds real samples.
	payload := testPayload(1024 * 1024)
	roundTrip(t, c.Addr().String(), payload)

	waitForCondition(t, ctx, 10*time.Second, "codec latency samples", func() bool {
		stats := compressionFor(t, c, "client")
		return stats.TxCodecSamples >= 8 && stats.RxCodecSamples >= 8
	})
	stats := compressionFor(t, c, "client")
	if stats.TxCodecP95Nanos < 0 || stats.RxCodecP95Nanos < 0 {
		t.Fatalf("negative codec P95: %+v", stats)
	}
	if stats.TxCodecSamples > 128 || stats.RxCodecSamples > 128 {
		t.Fatalf("codec sample ring is not bounded: %+v", stats)
	}
}

func TestCompressionExperimentalAlgorithmsRoundTripAndTelemetry(t *testing.T) {
	cases := []struct {
		algorithm string
		preset    string
	}{
		{algorithm: "zstd", preset: "better"},
		{algorithm: "lz4", preset: "fast"},
		{algorithm: "lz4", preset: "hc1"},
		{algorithm: "lz4", preset: "hc9"},
		{algorithm: "s2", preset: "fast"},
		{algorithm: "s2", preset: "better"},
		{algorithm: "s2", preset: "best"},
		{algorithm: "lzma2", preset: "fast"},
		{algorithm: "lzma2", preset: "better"},
		{algorithm: "brotli", preset: "q0"},
		{algorithm: "brotli", preset: "q5"},
		{algorithm: "brotli", preset: "q11"},
		{algorithm: "kanzi", preset: "l1"},
		{algorithm: "kanzi", preset: "l3"},
		{algorithm: "kanzi", preset: "l9"},
	}
	for _, tc := range cases {
		t.Run(tc.algorithm+"/"+tc.preset, func(t *testing.T) {
			ctx := newTestContext(t)
			id := newTestIdentity(t, "localhost")
			echo := newEchoServer(t)
			s := startCompressionServer(t, ctx, echo.Addr(), id, tc.algorithm, tc.preset, 5000)
			c := startCompressionClient(t, ctx, s.Addr().String(), id)

			payload := testPayload(128 * 1024)
			roundTrip(t, c.Addr().String(), payload)

			waitForCondition(t, ctx, 10*time.Second, "client compression counters", func() bool {
				stats := compressionFor(t, c, "client")
				return stats.TxPlaintextBytes >= uint64(len(payload)) && stats.RxPlaintextBytes >= uint64(len(payload))
			})
			clientStats := compressionFor(t, c, "client")
			if clientStats.Algorithm != tc.algorithm || clientStats.Preset != tc.preset {
				t.Fatalf("client decision = %q/%q, want %s/%s",
					clientStats.Algorithm, clientStats.Preset, tc.algorithm, tc.preset)
			}
			if clientStats.TxFramedBytes == 0 || clientStats.RxFramedBytes == 0 {
				t.Fatalf("framed counters were not recorded: %+v", clientStats)
			}
			if clientStats.TxFramedBytes >= clientStats.TxPlaintextBytes {
				t.Fatalf("compressible upload was not smaller: framed=%d plain=%d",
					clientStats.TxFramedBytes, clientStats.TxPlaintextBytes)
			}
			if clientStats.RxFramedBytes >= clientStats.RxPlaintextBytes {
				t.Fatalf("compressible download was not smaller: framed=%d plain=%d",
					clientStats.RxFramedBytes, clientStats.RxPlaintextBytes)
			}

			serverStats := compressionFor(t, s, "server")
			if serverStats.Algorithm != tc.algorithm || serverStats.Preset != tc.preset {
				t.Fatalf("server decision = %q/%q, want %s/%s",
					serverStats.Algorithm, serverStats.Preset, tc.algorithm, tc.preset)
			}
			if got := c.Status().Errors[CodeCompressionUnsupported]; got != 0 {
				t.Fatalf("client recorded %d compression errors", got)
			}
		})
	}
}

func TestCompressionNoneKeepsLegacyWire(t *testing.T) {
	ctx := newTestContext(t)
	id := newTestIdentity(t, "localhost")
	echo := newEchoServer(t)
	s := startCompressionServer(t, ctx, echo.Addr(), id, "none", "", 5000)

	// A core client with no stream wrapper is byte-for-byte the legacy path:
	// no preface and no frames. It must keep working against a none host.
	raw := rawCoreClient(t, ctx, s.Addr().String(), id)
	conn, err := raw.TCPContext(ctx, serviceAddress)
	if err != nil {
		t.Fatalf("legacy TCPContext: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(ioDeadline))
	if _, err := conn.Write([]byte("legacy-wire")); err != nil {
		t.Fatalf("legacy write: %v", err)
	}
	reply := make([]byte, len("legacy-wire"))
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatalf("legacy read: %v", err)
	}
	if string(reply) != "legacy-wire" {
		t.Fatalf("legacy echo = %q", reply)
	}

	waitForCondition(t, ctx, 10*time.Second, "server connection", func() bool {
		return len(s.Status().Connections) == 1
	})
	stats := compressionFor(t, s, "server")
	if stats.Algorithm != "none" || stats.Preset != "" {
		t.Fatalf("none host decision = %q/%q, want none/empty", stats.Algorithm, stats.Preset)
	}
	if stats.RxPlaintextBytes != 0 || stats.RxFramedBytes != 0 {
		t.Fatalf("none host counted framed bytes: %+v", stats)
	}
}

func TestCompressionZstdRejectsLegacyCoreClient(t *testing.T) {
	ctx := newTestContext(t)
	id := newTestIdentity(t, "localhost")
	echo := newEchoServer(t)
	s := startCompressionServer(t, ctx, echo.Addr(), id, "zstd", "balanced", 1000)

	// The host rejects the client during authentication, before any stream or
	// backend dial. The error is the dedicated compression-upgrade signal, not
	// a generic authentication failure.
	_, err := newRawCoreClient(t, ctx, s.Addr().String(), id)
	var required coreerrors.CompressionRequiredError
	if !errors.As(err, &required) {
		t.Fatalf("legacy client error = %v, want CompressionRequiredError", err)
	}
	if active := echo.Active(); active != 0 {
		t.Fatalf("backend was dialed for a rejected client: %d active", active)
	}
	waitForCondition(t, ctx, 10*time.Second, "compression error counter", func() bool {
		return s.Status().Errors[CodeCompressionUpgradeRequired] >= 1
	})
}

func TestLegacyCapabilityResponseKeepsStrictFiveFields(t *testing.T) {
	for _, c := range []config.Config{
		{CompressionAlgorithm: "none"},
		{CompressionAlgorithm: "zstd", CompressionPreset: "best"},
	} {
		body := legacyCapabilityResponse(c)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatalf("legacy capability is not valid JSON: %v", err)
		}
		if len(fields) != 5 {
			t.Fatalf("legacy capability has %d fields, want exactly 5: %v", len(fields), fields)
		}
		for _, key := range []string{"protocol", "enabled", "tcpAllowed", "disableBrutal", "tokenRequired"} {
			if _, ok := fields[key]; !ok {
				t.Fatalf("legacy capability is missing %q: %v", key, fields)
			}
		}
		if _, ok := fields["compressionAlgorithm"]; ok {
			t.Fatalf("legacy capability carries compressionAlgorithm: %v", fields)
		}
		if _, ok := fields["compressionPreset"]; ok {
			t.Fatalf("legacy capability carries compressionPreset: %v", fields)
		}
	}
}

func TestCapabilityResponseAdvertisesCompression(t *testing.T) {
	body := capabilityResponse(config.Config{
		CompressionAlgorithm: "zstd",
		CompressionPreset:    "best",
	})
	var declaration probe.Declaration
	if err := json.Unmarshal(body, &declaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if declaration.Protocol != probe.Protocol || !declaration.Enabled {
		t.Fatalf("unexpected declaration: %+v", declaration)
	}
	if declaration.CompressionAlgorithm != "zstd" || declaration.CompressionPreset != "best" {
		t.Fatalf("compression declaration = %q/%q", declaration.CompressionAlgorithm, declaration.CompressionPreset)
	}

	// A new algorithm advertises its own preset and defaults to fast.
	body = capabilityResponse(config.Config{CompressionAlgorithm: "lz4"})
	var lz4Declaration probe.Declaration
	if err := json.Unmarshal(body, &lz4Declaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if lz4Declaration.CompressionAlgorithm != "lz4" || lz4Declaration.CompressionPreset != "fast" {
		t.Fatalf("lz4 declaration = %q/%q", lz4Declaration.CompressionAlgorithm, lz4Declaration.CompressionPreset)
	}

	// lzma2 better is a real preset and must be advertised verbatim.
	body = capabilityResponse(config.Config{CompressionAlgorithm: "lzma2", CompressionPreset: "better"})
	var lzmaDeclaration probe.Declaration
	if err := json.Unmarshal(body, &lzmaDeclaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if lzmaDeclaration.CompressionAlgorithm != "lzma2" || lzmaDeclaration.CompressionPreset != "better" {
		t.Fatalf("lzma2 declaration = %q/%q", lzmaDeclaration.CompressionAlgorithm, lzmaDeclaration.CompressionPreset)
	}

	// A none host advertises the algorithm without a preset.
	body = capabilityResponse(config.Config{CompressionAlgorithm: "brotli"})
	var brotliDeclaration probe.Declaration
	if err := json.Unmarshal(body, &brotliDeclaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if brotliDeclaration.CompressionAlgorithm != "brotli" || brotliDeclaration.CompressionPreset != "q5" {
		t.Fatalf("brotli declaration = %q/%q", brotliDeclaration.CompressionAlgorithm, brotliDeclaration.CompressionPreset)
	}

	// Kanzi defaults to l3 and advertises a real level verbatim.
	body = capabilityResponse(config.Config{CompressionAlgorithm: "kanzi"})
	var kanziDeclaration probe.Declaration
	if err := json.Unmarshal(body, &kanziDeclaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if kanziDeclaration.CompressionAlgorithm != "kanzi" || kanziDeclaration.CompressionPreset != "l3" {
		t.Fatalf("kanzi declaration = %q/%q", kanziDeclaration.CompressionAlgorithm, kanziDeclaration.CompressionPreset)
	}

	body = capabilityResponse(config.Config{CompressionAlgorithm: "kanzi", CompressionPreset: "l9"})
	if err := json.Unmarshal(body, &kanziDeclaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if kanziDeclaration.CompressionAlgorithm != "kanzi" || kanziDeclaration.CompressionPreset != "l9" {
		t.Fatalf("kanzi declaration = %q/%q", kanziDeclaration.CompressionAlgorithm, kanziDeclaration.CompressionPreset)
	}

	body = capabilityResponse(config.Config{CompressionAlgorithm: "none"})
	var noneDeclaration probe.Declaration
	if err := json.Unmarshal(body, &noneDeclaration); err != nil {
		t.Fatalf("capability response is not valid JSON: %v", err)
	}
	if noneDeclaration.CompressionAlgorithm != "none" || noneDeclaration.CompressionPreset != "" {
		t.Fatalf("none declaration = %q/%q", noneDeclaration.CompressionAlgorithm, noneDeclaration.CompressionPreset)
	}
}

// Ensure the tunnel still reports compression failures as their own error code
// rather than folding them into target/transport.
func TestCompressionErrorClassification(t *testing.T) {
	err := classifyError("compression", compress.ErrUnsupported)
	var coded *Error
	if !errors.As(err, &coded) || coded.Code != CodeCompressionUnsupported {
		t.Fatalf("classified error = %+v, want code %q", err, CodeCompressionUnsupported)
	}
	if knownErrorCode(CodeCompressionUnsupported) != CodeCompressionUnsupported {
		t.Fatal("compression_unsupported is not a known error code")
	}

	upgrade := classifyError("client", coreerrors.CompressionRequiredError{})
	if !errors.As(upgrade, &coded) || coded.Code != CodeCompressionUpgradeRequired {
		t.Fatalf("classified upgrade error = %+v, want code %q", upgrade, CodeCompressionUpgradeRequired)
	}
	if knownErrorCode(CodeCompressionUpgradeRequired) != CodeCompressionUpgradeRequired {
		t.Fatal("compression_upgrade_required is not a known error code")
	}
}
