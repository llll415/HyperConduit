package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/apernet/hysteria/core/v2/internal/protocol"
	"github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
)

const capabilityTestTimeout = 10 * time.Second

type capabilityBackend struct {
	mu  sync.Mutex
	tcp int
}

func (b *capabilityBackend) TCP(string) (net.Conn, error) {
	b.mu.Lock()
	b.tcp++
	b.mu.Unlock()
	return nil, context.DeadlineExceeded
}

func (b *capabilityBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tcp
}

type capabilityAuth struct {
	mu     sync.Mutex
	calls  int
	accept bool
}

func (a *capabilityAuth) Authenticate(net.Addr, string, uint64) (bool, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return a.accept, "capability-test"
}

func (a *capabilityAuth) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func startCapabilityServer(t *testing.T, response []byte, auth *capabilityAuth) (string, *capabilityBackend) {
	t.Helper()
	return startCapabilityServerBodies(t, response, response, auth)
}

func startCapabilityServerBodies(t *testing.T, extended, legacy []byte, auth *capabilityAuth) (string, *capabilityBackend) {
	t.Helper()
	fixtures := filepath.Join("..", "internal", "integration_tests")
	cert, err := tls.LoadX509KeyPair(filepath.Join(fixtures, "test.crt"), filepath.Join(fixtures, "test.key"))
	require.NoError(t, err)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	if auth == nil {
		auth = &capabilityAuth{}
	}
	backend := &capabilityBackend{}
	s, err := NewServer(&Config{
		TLSConfig:                TLSConfig{Certificates: []tls.Certificate{cert}},
		Conn:                     pc,
		Outbound:                 backend,
		Authenticator:            auth,
		CapabilityResponse:       extended,
		CapabilityResponseLegacy: legacy,
	})
	if err != nil {
		_ = pc.Close()
		t.Fatalf("start capability server: %v", err)
	}
	go func() { _ = s.Serve() }()
	t.Cleanup(func() { _ = s.Close() })
	return pc.LocalAddr().String(), backend
}

type capabilityClient struct {
	tr   *http3.Transport
	conn *quic.Conn
}

func newCapabilityClient(t *testing.T, address string) *capabilityClient {
	t.Helper()
	c := &capabilityClient{}
	c.tr = &http3.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		Dial: func(ctx context.Context, _ string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
			conn, err := quic.DialAddrEarly(ctx, address, tlsCfg, cfg)
			if err != nil {
				return nil, err
			}
			c.conn = conn
			return conn, nil
		},
	}
	t.Cleanup(func() { _ = c.tr.Close() })
	return c
}

func (c *capabilityClient) do(t *testing.T, method, host, path string, header http.Header) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), capabilityTestTimeout)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+path, nil)
	require.NoError(t, err)
	if header != nil {
		req.Header = header
	}
	resp, err := c.tr.RoundTrip(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func startCompressionAuthServer(t *testing.T, algorithm, preset string, minBytes int) string {
	t.Helper()
	fixtures := filepath.Join("..", "internal", "integration_tests")
	cert, err := tls.LoadX509KeyPair(filepath.Join(fixtures, "test.crt"), filepath.Join(fixtures, "test.key"))
	require.NoError(t, err)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	s, err := NewServer(&Config{
		TLSConfig:              TLSConfig{Certificates: []tls.Certificate{cert}},
		Conn:                   pc,
		Outbound:               &capabilityBackend{},
		Authenticator:          &capabilityAuth{accept: true},
		CompressionAlgorithm:   algorithm,
		CompressionPreset:      preset,
		CompressionMinBytes:    minBytes,
		CompressionMinBytesSet: true,
	})
	if err != nil {
		_ = pc.Close()
		t.Fatalf("start compression auth server: %v", err)
	}
	go func() { _ = s.Serve() }()
	t.Cleanup(func() { _ = s.Close() })
	return pc.LocalAddr().String()
}

func authWithCompression(minCapability string) http.Header {
	header := make(http.Header)
	protocol.AuthRequestToHeader(header, protocol.AuthRequest{
		Auth:                 "right-token",
		CompressionAlgorithm: protocol.CompressionAlgorithmZstd,
		CompressionPreset:    protocol.CompressionPresetList,
		CompressionMinBytes:  minCapability,
	})
	return header
}

func TestAuthCompressionMinBytesRequiresCapability(t *testing.T) {
	// The default threshold keeps older zstd clients working.
	address := startCompressionAuthServer(t, "zstd", "fast", protocol.DefaultCompressionMinBytes)
	c := newCapabilityClient(t, address)
	resp := c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, authWithCompression(""))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)

	// A non-default threshold rejects a client that cannot declare the
	// capability, instead of silently mixing thresholds.
	address = startCompressionAuthServer(t, "zstd", "fast", 128)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, authWithCompression(""))
	assert.Equal(t, protocol.StatusCompressionRequired, resp.StatusCode)

	// A current client declares the capability and receives the host value.
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath,
		authWithCompression(protocol.CompressionMinBytesCapability))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, "128", resp.Header.Get(protocol.ResponseHeaderHCCompressionMinBytes))

	// Explicit zero is transmitted as zero, not omitted as a default.
	address = startCompressionAuthServer(t, "zstd", "fast", 0)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath,
		authWithCompression(protocol.CompressionMinBytesCapability))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, "0", resp.Header.Get(protocol.ResponseHeaderHCCompressionMinBytes))

	// A none host never emits the threshold and never requires the capability.
	address = startCompressionAuthServer(t, "none", "", 128)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, authWithCompression(""))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Empty(t, resp.Header.Get(protocol.ResponseHeaderHCCompressionMinBytes))
}

func TestAuthCompressionAlgorithmNegotiation(t *testing.T) {
	header := func(algorithm, preset string) http.Header {
		h := make(http.Header)
		protocol.AuthRequestToHeader(h, protocol.AuthRequest{
			Auth:                 "right-token",
			CompressionAlgorithm: algorithm,
			CompressionPreset:    preset,
			CompressionMinBytes:  protocol.CompressionMinBytesCapability,
		})
		return h
	}

	// An lz4 host rejects a client that only declares zstd.
	address := startCompressionAuthServer(t, "lz4", "hc9", protocol.DefaultCompressionMinBytes)
	c := newCapabilityClient(t, address)
	resp := c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmZstd, protocol.CompressionPresetList))
	assert.Equal(t, protocol.StatusCompressionRequired, resp.StatusCode)

	// A client declaring the lz4 capability is accepted and receives the
	// host's exact algorithm/preset.
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmList, protocol.CompressionPresetList))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, protocol.CompressionAlgorithmLz4, resp.Header.Get(protocol.ResponseHeaderHCCompression))
	assert.Equal(t, "hc9", resp.Header.Get(protocol.ResponseHeaderHCCompressionPreset))

	// The same rule applies to s2: declaring only zstd is not enough.
	address = startCompressionAuthServer(t, "s2", "best", protocol.DefaultCompressionMinBytes)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmZstd, protocol.CompressionPresetList))
	assert.Equal(t, protocol.StatusCompressionRequired, resp.StatusCode)

	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmList, protocol.CompressionPresetList))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, protocol.CompressionAlgorithmS2, resp.Header.Get(protocol.ResponseHeaderHCCompression))
	assert.Equal(t, "best", resp.Header.Get(protocol.ResponseHeaderHCCompressionPreset))

	// lzma2/better is a native matcher, not just an alias: a client declaring
	// only zstd is rejected and a full-capability client receives it verbatim.
	address = startCompressionAuthServer(t, "lzma2", "better", protocol.DefaultCompressionMinBytes)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmZstd, protocol.CompressionPresetList))
	assert.Equal(t, protocol.StatusCompressionRequired, resp.StatusCode)

	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmList, protocol.CompressionPresetList))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, protocol.CompressionAlgorithmLzma2, resp.Header.Get(protocol.ResponseHeaderHCCompression))
	assert.Equal(t, "better", resp.Header.Get(protocol.ResponseHeaderHCCompressionPreset))

	// brotli/q11 is a real encoder quality, and a zstd-only client must not be
	// upgraded silently.
	address = startCompressionAuthServer(t, "brotli", "q11", protocol.DefaultCompressionMinBytes)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmZstd, protocol.CompressionPresetList))
	assert.Equal(t, protocol.StatusCompressionRequired, resp.StatusCode)

	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmList, protocol.CompressionPresetList))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, protocol.CompressionAlgorithmBrotli, resp.Header.Get(protocol.ResponseHeaderHCCompression))
	assert.Equal(t, "q11", resp.Header.Get(protocol.ResponseHeaderHCCompressionPreset))

	// kanzi/l9 is a real level and must be advertised verbatim; a zstd-only
	// client is still rejected.
	address = startCompressionAuthServer(t, "kanzi", "l9", protocol.DefaultCompressionMinBytes)
	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmZstd, protocol.CompressionPresetList))
	assert.Equal(t, protocol.StatusCompressionRequired, resp.StatusCode)

	c = newCapabilityClient(t, address)
	resp = c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, header(protocol.CompressionAlgorithmList, protocol.CompressionPresetList))
	require.Equal(t, protocol.StatusAuthOK, resp.StatusCode)
	assert.Equal(t, protocol.CompressionAlgorithmKanzi, resp.Header.Get(protocol.ResponseHeaderHCCompression))
	assert.Equal(t, "l9", resp.Header.Get(protocol.ResponseHeaderHCCompressionPreset))
}

func TestCapabilityExactRequestReturnsFixedJSON(t *testing.T) {
	body := []byte(`{"protocol":1,"enabled":true}`)
	address, backend := startCapabilityServer(t, body, nil)
	c := newCapabilityClient(t, address)

	header := make(http.Header)
	protocol.AuthRequestToHeader(header, protocol.AuthRequest{Auth: "wrong-token"})
	resp := c.do(t, http.MethodGet, capabilityHost, capabilityPath, header)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, body, got)
	if tcp := backend.count(); tcp != 0 {
		t.Fatalf("capability request dialed backend: tcp=%d", tcp)
	}
}

func TestCapabilityDoesNotAuthenticate(t *testing.T) {
	auth := &capabilityAuth{accept: true}
	address, backend := startCapabilityServer(t, []byte(`{"protocol":1,"enabled":true}`), auth)
	c := newCapabilityClient(t, address)

	header := make(http.Header)
	protocol.AuthRequestToHeader(header, protocol.AuthRequest{Auth: "wrong-token"})
	resp := c.do(t, http.MethodGet, capabilityHost, capabilityPath, header)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Zero(t, auth.count(), "capability request must not call the authenticator")

	// The original auth endpoint must still work and must be the only path that
	// authenticates the connection.
	authHeader := make(http.Header)
	protocol.AuthRequestToHeader(authHeader, protocol.AuthRequest{Auth: "right-token"})
	authResp := c.do(t, http.MethodPost, protocol.URLHost, protocol.URLPath, authHeader)
	require.Equal(t, protocol.StatusAuthOK, authResp.StatusCode)
	assert.Equal(t, 1, auth.count())
	if tcp := backend.count(); tcp != 0 {
		t.Fatalf("capability/auth requests dialed backend: tcp=%d", tcp)
	}
}

func TestCapabilityEndpointMismatchesReturnNotFound(t *testing.T) {
	address, _ := startCapabilityServer(t, []byte(`{"protocol":1,"enabled":true}`), nil)
	c := newCapabilityClient(t, address)

	tests := []struct {
		name   string
		method string
		host   string
		path   string
	}{
		{name: "wrong host", method: http.MethodGet, host: "other", path: capabilityPath},
		{name: "wrong path", method: http.MethodGet, host: capabilityHost, path: "/other"},
		{name: "query", method: http.MethodGet, host: capabilityHost, path: capabilityPath + "?x=1"},
		{name: "post", method: http.MethodPost, host: capabilityHost, path: capabilityPath},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := c.do(t, tt.method, tt.host, tt.path, nil)
			assert.Equal(t, http.StatusNotFound, resp.StatusCode)
		})
	}
}

func TestCapabilityServedOncePerConnection(t *testing.T) {
	body := []byte(`{"protocol":1,"enabled":true}`)
	address, _ := startCapabilityServer(t, body, nil)
	c := newCapabilityClient(t, address)

	first := c.do(t, http.MethodGet, capabilityHost, capabilityPath, nil)
	require.Equal(t, http.StatusOK, first.StatusCode)
	got, err := io.ReadAll(first.Body)
	require.NoError(t, err)
	assert.Equal(t, body, got)

	second := c.do(t, http.MethodGet, capabilityHost, capabilityPath, nil)
	assert.Equal(t, http.StatusNotFound, second.StatusCode,
		"a second capability request on the same connection must be bounded")
}

func TestCapabilityUndeclaredWhenResponseEmpty(t *testing.T) {
	address, _ := startCapabilityServer(t, nil, nil)
	c := newCapabilityClient(t, address)
	resp := c.do(t, http.MethodGet, capabilityHost, capabilityPath, nil)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestCapabilityLegacyRequestKeepsFiveFields(t *testing.T) {
	const legacy = `{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true}`
	const extended = `{"protocol":2,"enabled":true,"tcpAllowed":true,"disableBrutal":false,"tokenRequired":true,"compressionAlgorithm":"zstd","compressionPreset":"best"}`
	address, _ := startCapabilityServerBodies(t, []byte(extended), []byte(legacy), nil)

	// A request without the opt-in header must receive the original five-field
	// document. Use a fresh connection because capability is served once.
	oldClient := newCapabilityClient(t, address)
	resp := oldClient.do(t, http.MethodGet, capabilityHost, capabilityPath, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, legacy, string(body))
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &fields))
	assert.Len(t, fields, 5)
	assert.NotContains(t, fields, "compressionAlgorithm")
	assert.NotContains(t, fields, "compressionPreset")

	// A current probe opts in with the request header and gets the extended
	// document on the same path.
	newClient := newCapabilityClient(t, address)
	header := make(http.Header)
	header.Set(protocol.RequestHeaderHCCapability, protocol.CapabilityOptInCompression)
	resp = newClient.do(t, http.MethodGet, capabilityHost, capabilityPath, header)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err = io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, extended, string(body))
}

func TestCapabilityResponseValidation(t *testing.T) {
	c := newValidTestConfig(t)
	c.CapabilityResponse = make([]byte, maxCapabilityResponseBytes+1)
	assertConfigError(t, c.fill(), "CapabilityResponse")

	c = newValidTestConfig(t)
	c.CapabilityResponse = make([]byte, maxCapabilityResponseBytes)
	require.NoError(t, c.fill())

	c = newValidTestConfig(t)
	c.CapabilityResponse = nil
	require.NoError(t, c.fill())

	c = newValidTestConfig(t)
	c.CapabilityResponseLegacy = make([]byte, maxCapabilityResponseBytes+1)
	assertConfigError(t, c.fill(), "CapabilityResponseLegacy")

	c = newValidTestConfig(t)
	c.CapabilityResponseLegacy = make([]byte, maxCapabilityResponseBytes)
	require.NoError(t, c.fill())
}
