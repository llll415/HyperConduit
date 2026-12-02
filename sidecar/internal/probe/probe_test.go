package probe

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/server"
)

const probeTestTimeout = 10 * time.Second

func probeTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), probeTestTimeout)
	t.Cleanup(cancel)
	return ctx
}

type probeTestBackend struct {
	mu  sync.Mutex
	tcp int
}

func (b *probeTestBackend) TCP(string) (net.Conn, error) {
	b.mu.Lock()
	b.tcp++
	b.mu.Unlock()
	return nil, errors.New("probe test must not dial TCP")
}

func (b *probeTestBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tcp
}

type probeTestAuth struct {
	mu     sync.Mutex
	calls  int
	accept bool
}

func (a *probeTestAuth) Authenticate(net.Addr, string, uint64) (bool, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return a.accept, "test"
}

func (a *probeTestAuth) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func startProbeServer(t *testing.T, response []byte) (string, *probeTestBackend, *probeTestAuth) {
	t.Helper()
	return startProbeServerBodies(t, response, nil)
}

func startProbeServerBodies(t *testing.T, extended, legacy []byte) (string, *probeTestBackend, *probeTestAuth) {
	t.Helper()
	fixtures := filepath.Join("..", "..", "hy2-core", "internal", "integration_tests")
	cert, err := tls.LoadX509KeyPair(filepath.Join(fixtures, "test.crt"), filepath.Join(fixtures, "test.key"))
	if err != nil {
		t.Fatalf("load test certificate: %v", err)
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen UDP: %v", err)
	}
	backend := &probeTestBackend{}
	auth := &probeTestAuth{}
	s, err := server.NewServer(&server.Config{
		TLSConfig:                server.TLSConfig{Certificates: []tls.Certificate{cert}},
		Conn:                     pc,
		Outbound:                 backend,
		Authenticator:            auth,
		CapabilityResponse:       extended,
		CapabilityResponseLegacy: legacy,
	})
	if err != nil {
		_ = pc.Close()
		t.Fatalf("start server: %v", err)
	}
	go func() { _ = s.Serve() }()
	t.Cleanup(func() { _ = s.Close() })
	return pc.LocalAddr().String(), backend, auth
}

func TestCheckEnabled(t *testing.T) {
	addr, backend, auth := startProbeServer(t, []byte(`{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`))
	result := Check(probeTestContext(t), addr)
	if result.State != StateEnabled {
		t.Fatalf("state = %q, want %q", result.State, StateEnabled)
	}
	if result.Capability == nil {
		t.Fatal("enabled result carries no declaration")
	}
	if !result.Capability.TCPAllowed || result.Capability.DisableBrutal || !result.Capability.TokenRequired {
		t.Fatalf("unexpected policy: %+v", *result.Capability)
	}
	if auth.count() != 0 {
		t.Fatalf("capability probe authenticated: %d calls", auth.count())
	}
	if tcp := backend.count(); tcp != 0 {
		t.Fatalf("capability probe dialed backend: tcp=%d", tcp)
	}
}

func TestCheckCapabilityOptInAndLegacyServer(t *testing.T) {
	const legacy = `{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`
	const extended = `{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true,"compressionAlgorithm":"zstd","compressionPreset":"best"}`

	// A current server selects the extended document when the probe opts in.
	addr, _, _ := startProbeServerBodies(t, []byte(extended), []byte(legacy))
	result := Check(probeTestContext(t), addr)
	if result.State != StateEnabled || result.Capability == nil {
		t.Fatalf("state = %q, capability = %+v", result.State, result.Capability)
	}
	if result.Capability.CompressionAlgorithm != "zstd" || result.Capability.CompressionPreset != "best" {
		t.Fatalf("compression = %q/%q, want zstd/best",
			result.Capability.CompressionAlgorithm, result.Capability.CompressionPreset)
	}

	// An older server ignores the opt-in header and returns the five-field
	// document; the current probe must still accept it.
	addr, _, _ = startProbeServer(t, []byte(legacy))
	result = Check(probeTestContext(t), addr)
	if result.State != StateEnabled || result.Capability == nil {
		t.Fatalf("legacy state = %q, capability = %+v", result.State, result.Capability)
	}
	if result.Capability.CompressionAlgorithm != "" || result.Capability.CompressionPreset != "" {
		t.Fatalf("legacy compression = %q/%q, want undeclared",
			result.Capability.CompressionAlgorithm, result.Capability.CompressionPreset)
	}
}

func TestCheckHasNoFilesystemOrTrustSideEffects(t *testing.T) {
	// The probe has no config, token, or trust-store path. Point every temp
	// directory at an empty directory and prove a successful check writes
	// nothing there (in particular, no TOFU/known-servers file).
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)

	address, backend, auth := startProbeServer(t, []byte(`{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`))
	if result := Check(probeTestContext(t), address); result.State != StateEnabled {
		t.Fatalf("state = %q, want %q", result.State, StateEnabled)
	}
	if auth.count() != 0 {
		t.Fatalf("capability probe authenticated: %d calls", auth.count())
	}
	if tcp := backend.count(); tcp != 0 {
		t.Fatalf("capability probe dialed backend: tcp=%d", tcp)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read temp directory: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("probe created files: %v", entries)
	}
}

func TestCheckDisabled(t *testing.T) {
	addr, _, _ := startProbeServer(t, []byte(`{"protocol":2,"enabled":false,"tcpAllowed":false,"disableBrutal":true,"tokenRequired":false}`))
	result := Check(probeTestContext(t), addr)
	if result.State != StateDisabled {
		t.Fatalf("state = %q, want %q", result.State, StateDisabled)
	}
	if result.Capability == nil || result.Capability.Enabled {
		t.Fatalf("disabled result declaration = %+v", result.Capability)
	}
}

func TestCheckIncompatible(t *testing.T) {
	// The old two-field schema is recognized as incompatible, never as policy.
	addr, _, _ := startProbeServer(t, []byte(`{"protocol":1,"enabled":true}`))
	result := Check(probeTestContext(t), addr)
	if result.State != StateIncompatible {
		t.Fatalf("state = %q, want %q", result.State, StateIncompatible)
	}
	if result.Capability != nil {
		t.Fatalf("incompatible result exposed policy: %+v", *result.Capability)
	}
}

func TestCheckUndeclared(t *testing.T) {
	addr, backend, auth := startProbeServer(t, nil)
	result := Check(probeTestContext(t), addr)
	if result.State != StateUndeclared {
		t.Fatalf("state = %q, want %q", result.State, StateUndeclared)
	}
	if auth.count() != 0 {
		t.Fatalf("capability probe authenticated: %d calls", auth.count())
	}
	if tcp := backend.count(); tcp != 0 {
		t.Fatalf("capability probe dialed backend: tcp=%d", tcp)
	}
}

func TestCheckUnknownForInvalidDeclaration(t *testing.T) {
	addr, _, _ := startProbeServer(t, []byte(`{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true,"extra":1}`))
	if result := Check(probeTestContext(t), addr); result.State != StateUnknown {
		t.Fatalf("state = %q, want %q", result.State, StateUnknown)
	}
}

func TestValidateAddress(t *testing.T) {
	valid := []string{
		"127.0.0.1:443",
		"[::1]:443",
		"[fe80::1%eth0]:443",
	}
	for _, address := range valid {
		if _, err := validateAddress(address); err != nil {
			t.Fatalf("validateAddress(%q): %v", address, err)
		}
	}
	invalid := []string{
		"localhost:443",
		"example.invalid:443",
		"0.0.0.0:443",
		"[::]:443",
		"127.0.0.1:0",
		"127.0.0.1:65536",
		"127.0.0.1:notaport",
		"127.0.0.1",
	}
	for _, address := range invalid {
		if _, err := validateAddress(address); err == nil {
			t.Fatalf("validateAddress(%q) succeeded, want error", address)
		}
	}
}

func TestCheckRejectsDNSAndBadAddress(t *testing.T) {
	for _, address := range []string{
		"localhost:443", "example.invalid:443", "0.0.0.0:443", "[::]:443",
		"127.0.0.1:0", "127.0.0.1:notaport",
	} {
		start := time.Now()
		result := Check(probeTestContext(t), address)
		if result.State != StateUnknown {
			t.Fatalf("%q: state = %q, want %q", address, result.State, StateUnknown)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("%q: address validation took %v", address, elapsed)
		}
	}
}

func TestCheckCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	result := Check(ctx, "127.0.0.1:1")
	if result.State != StateUnknown {
		t.Fatalf("state = %q, want %q", result.State, StateUnknown)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("canceled check took %v", elapsed)
	}
}

func TestCheckTimeoutAgainstSilentServer(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen silent UDP: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 64*1024)
		for {
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	result := Check(ctx, pc.LocalAddr().String())
	if result.State != StateUnknown {
		t.Fatalf("state = %q, want %q", result.State, StateUnknown)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("check ignored context deadline: %v", elapsed)
	}
}

func TestParseCapabilityStrict(t *testing.T) {
	const full = `"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true`
	tests := []struct {
		name     string
		input    string
		protocol int
		enabled  bool
		tcp      bool
		wantErr  bool
	}{
		{name: "enabled", input: `{"protocol":2,` + full + `}`, protocol: 2, enabled: true, tcp: true},
		{name: "disabled", input: `{"protocol":2,"enabled":false,"tcpAllowed":false,"disableBrutal":true,"tokenRequired":false}`, protocol: 2, enabled: false},
		// Foreign protocols expose no policy, so Enabled stays false even if the
		// remote sent enabled=true.
		{name: "old protocol", input: `{"protocol":1,"enabled":true}`, protocol: 1, enabled: false},
		{name: "future protocol", input: `{"protocol":3,"enabled":true}`, protocol: 3, enabled: false},
		{name: "whitespace", input: " \n{\"protocol\":2," + full + "}\t", protocol: 2, enabled: true, tcp: true},
		{name: "missing enabled", input: `{"protocol":2,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`, wantErr: true},
		{name: "missing tcpAllowed", input: `{"protocol":2,"enabled":true,"disableBrutal":false,"tokenRequired":true}`, wantErr: true},
		{name: "missing protocol", input: `{"enabled":true}`, wantErr: true},
		{name: "unknown field", input: `{"protocol":2,` + full + `,"extra":1}`, wantErr: true},
		{name: "duplicate protocol", input: `{"protocol":2,` + full + `,"protocol":2}`, wantErr: true},
		{name: "duplicate enabled", input: `{"protocol":2,` + full + `,"enabled":false}`, wantErr: true},
		{name: "null protocol", input: `{"protocol":null,"enabled":true}`, wantErr: true},
		{name: "null enabled", input: `{"protocol":2,"enabled":null,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`, wantErr: true},
		{name: "fractional protocol", input: `{"protocol":2.0,"enabled":true}`, wantErr: true},
		{name: "exponent protocol", input: `{"protocol":2e0,"enabled":true}`, wantErr: true},
		{name: "string protocol", input: `{"protocol":"2","enabled":true}`, wantErr: true},
		{name: "zero protocol", input: `{"protocol":0,"enabled":true}`, wantErr: true},
		{name: "negative protocol", input: `{"protocol":-1,"enabled":true}`, wantErr: true},
		{name: "protocol overflow", input: `{"protocol":1000000000,"enabled":true}`, wantErr: true},
		{name: "numeric enabled", input: `{"protocol":2,"enabled":1,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`, wantErr: true},
		{name: "not object", input: `[]`, wantErr: true},
		{name: "null", input: `null`, wantErr: true},
		{name: "trailing data", input: `{"protocol":2,` + full + `} {}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			declaration, err := parseCapability([]byte(tt.input))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseCapability(%q) succeeded, want error", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCapability(%q): %v", tt.input, err)
			}
			if declaration.Protocol != tt.protocol || declaration.Enabled != tt.enabled || declaration.TCPAllowed != tt.tcp {
				t.Fatalf("parseCapability(%q) = %+v, want protocol=%d enabled=%v tcp=%v",
					tt.input, declaration, tt.protocol, tt.enabled, tt.tcp)
			}
		})
	}
}

func TestParseCapabilityCompressionFields(t *testing.T) {
	base := `"protocol":2,"enabled":true,"tcpAllowed":false,"disableBrutal":false,"tokenRequired":true`
	tests := []struct {
		name       string
		body       string
		wantAlg    string
		wantPreset string
		wantErr    bool
	}{
		{name: "legacy five fields", body: `{` + base + `}`},
		{name: "zstd best", body: `{` + base + `,"compressionAlgorithm":"zstd","compressionPreset":"best"}`, wantAlg: "zstd", wantPreset: "best"},
		{name: "zstd fast", body: `{` + base + `,"compressionAlgorithm":"zstd","compressionPreset":"fast"}`, wantAlg: "zstd", wantPreset: "fast"},
		{name: "zstd better", body: `{` + base + `,"compressionAlgorithm":"zstd","compressionPreset":"better"}`, wantAlg: "zstd", wantPreset: "better"},
		{name: "lz4 hc9", body: `{` + base + `,"compressionAlgorithm":"lz4","compressionPreset":"hc9"}`, wantAlg: "lz4", wantPreset: "hc9"},
		{name: "s2 best", body: `{` + base + `,"compressionAlgorithm":"s2","compressionPreset":"best"}`, wantAlg: "s2", wantPreset: "best"},
		{name: "lzma2 fast", body: `{` + base + `,"compressionAlgorithm":"lzma2","compressionPreset":"fast"}`, wantAlg: "lzma2", wantPreset: "fast"},
		{name: "lzma2 better", body: `{` + base + `,"compressionAlgorithm":"lzma2","compressionPreset":"better"}`, wantAlg: "lzma2", wantPreset: "better"},
		{name: "brotli q5", body: `{` + base + `,"compressionAlgorithm":"brotli","compressionPreset":"q5"}`, wantAlg: "brotli", wantPreset: "q5"},
		{name: "brotli q11", body: `{` + base + `,"compressionAlgorithm":"brotli","compressionPreset":"q11"}`, wantAlg: "brotli", wantPreset: "q11"},
		{name: "kanzi l3", body: `{` + base + `,"compressionAlgorithm":"kanzi","compressionPreset":"l3"}`, wantAlg: "kanzi", wantPreset: "l3"},
		{name: "kanzi l9", body: `{` + base + `,"compressionAlgorithm":"kanzi","compressionPreset":"l9"}`, wantAlg: "kanzi", wantPreset: "l9"},
		{name: "none", body: `{` + base + `,"compressionAlgorithm":"none"}`, wantAlg: "none"},
		{name: "zstd without preset", body: `{` + base + `,"compressionAlgorithm":"zstd"}`, wantErr: true},
		{name: "preset without algorithm", body: `{` + base + `,"compressionPreset":"fast"}`, wantErr: true},
		{name: "none with preset", body: `{` + base + `,"compressionAlgorithm":"none","compressionPreset":"fast"}`, wantErr: true},
		{name: "unknown algorithm", body: `{` + base + `,"compressionAlgorithm":"openzl"}`, wantErr: true},
		{name: "unknown preset", body: `{` + base + `,"compressionAlgorithm":"zstd","compressionPreset":"turbo"}`, wantErr: true},
		{name: "lz4 balanced", body: `{` + base + `,"compressionAlgorithm":"lz4","compressionPreset":"balanced"}`, wantErr: true},
		{name: "s2 balanced", body: `{` + base + `,"compressionAlgorithm":"s2","compressionPreset":"balanced"}`, wantErr: true},
		{name: "lzma2 balanced", body: `{` + base + `,"compressionAlgorithm":"lzma2","compressionPreset":"balanced"}`, wantErr: true},
		{name: "lzma2 best", body: `{` + base + `,"compressionAlgorithm":"lzma2","compressionPreset":"best"}`, wantErr: true},
		{name: "kanzi l10", body: `{` + base + `,"compressionAlgorithm":"kanzi","compressionPreset":"l10"}`, wantErr: true},
		{name: "kanzi fast", body: `{` + base + `,"compressionAlgorithm":"kanzi","compressionPreset":"fast"}`, wantErr: true},
		{name: "kanzi without preset", body: `{` + base + `,"compressionAlgorithm":"kanzi"}`, wantErr: true},
		{name: "duplicate field", body: `{` + base + `,"compressionAlgorithm":"zstd","compressionAlgorithm":"zstd","compressionPreset":"fast"}`, wantErr: true},
		{name: "wrong type", body: `{` + base + `,"compressionAlgorithm":1}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCapability([]byte(tt.body))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseCapability(%s) unexpectedly succeeded: %+v", tt.body, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCapability(%s): %v", tt.body, err)
			}
			if got.CompressionAlgorithm != tt.wantAlg || got.CompressionPreset != tt.wantPreset {
				t.Fatalf("compression = %q/%q, want %q/%q",
					got.CompressionAlgorithm, got.CompressionPreset, tt.wantAlg, tt.wantPreset)
			}
		})
	}
}

func TestNewDeclarationWithCompressionJSON(t *testing.T) {
	body, err := json.Marshal(NewDeclarationWithCompression(true, false, true, false, "zstd", ""))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"protocol":2,"enabled":true,"tcpAllowed":false,"disableBrutal":true,"tokenRequired":false,"compressionAlgorithm":"zstd","compressionPreset":"balanced"}`
	if string(body) != want {
		t.Fatalf("declaration = %s, want %s", body, want)
	}

	// "none" never carries a preset.
	body, err = json.Marshal(NewDeclarationWithCompression(true, false, false, false, "none", "best"))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want = `{"protocol":2,"enabled":true,"tcpAllowed":false,"disableBrutal":false,"tokenRequired":false,"compressionAlgorithm":"none"}`
	if string(body) != want {
		t.Fatalf("declaration = %s, want %s", body, want)
	}

	// New algorithms default to fast when no preset is supplied.
	body, err = json.Marshal(NewDeclarationWithCompression(true, false, false, false, "lz4", ""))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want = `{"protocol":2,"enabled":true,"tcpAllowed":false,"disableBrutal":false,"tokenRequired":false,"compressionAlgorithm":"lz4","compressionPreset":"fast"}`
	if string(body) != want {
		t.Fatalf("declaration = %s, want %s", body, want)
	}

	// Kanzi defaults to l3 when no level is supplied.
	body, err = json.Marshal(NewDeclarationWithCompression(true, false, false, false, "kanzi", ""))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want = `{"protocol":2,"enabled":true,"tcpAllowed":false,"disableBrutal":false,"tokenRequired":false,"compressionAlgorithm":"kanzi","compressionPreset":"l3"}`
	if string(body) != want {
		t.Fatalf("declaration = %s, want %s", body, want)
	}

	body, err = json.Marshal(NewDeclarationWithCompression(true, false, false, false, "brotli", ""))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want = `{"protocol":2,"enabled":true,"tcpAllowed":false,"disableBrutal":false,"tokenRequired":false,"compressionAlgorithm":"brotli","compressionPreset":"q5"}`
	if string(body) != want {
		t.Fatalf("declaration = %s, want %s", body, want)
	}
}
