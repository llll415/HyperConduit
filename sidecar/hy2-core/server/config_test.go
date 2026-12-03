package server

import (
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/apernet/hysteria/core/v2/errors"
	"github.com/apernet/hysteria/core/v2/internal/protocol"
)

// testConfigOutbound is a minimal Outbound for config validation tests.
// None of its methods are expected to be called by fill().
type testConfigOutbound struct{}

func (testConfigOutbound) TCP(reqAddr string) (net.Conn, error) {
	return nil, errors.ConfigError{Field: "Outbound", Reason: "not available in tests"}
}

type testConfigAuthenticator struct{}

func (testConfigAuthenticator) Authenticate(addr net.Addr, auth string, tx uint64) (bool, string) {
	return false, ""
}

// newValidTestConfig returns a Config that passes fill(), backed by a real
// loopback packet conn that is closed automatically after the test.
func newValidTestConfig(t *testing.T) *Config {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return &Config{
		TLSConfig: TLSConfig{
			// fill() only checks that at least one certificate is present.
			Certificates: []tls.Certificate{{}},
		},
		Conn:          conn,
		Outbound:      testConfigOutbound{},
		Authenticator: testConfigAuthenticator{},
	}
}

// assertConfigError asserts that err is a ConfigError for the given field.
func assertConfigError(t *testing.T, err error, field string) {
	t.Helper()
	var configErr errors.ConfigError
	require.ErrorAs(t, err, &configErr)
	assert.Equal(t, field, configErr.Field)
}

// TestConfigFillRequiresOutbound makes sure a server can no longer silently
// fall back to dialing arbitrary destinations.
func TestConfigFillRequiresOutbound(t *testing.T) {
	c := newValidTestConfig(t)
	c.Outbound = nil

	err := c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "Outbound")
}

func TestConfigFillRejectsNegativeMaxConnections(t *testing.T) {
	c := newValidTestConfig(t)
	c.MaxConnections = -1

	err := c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "MaxConnections")
}

func TestConfigFillRejectsNegativeRequestTimeout(t *testing.T) {
	c := newValidTestConfig(t)
	c.RequestTimeout = -time.Second

	err := c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "RequestTimeout")
}

// TestConfigFillAcceptsZeroAndPositiveLimits verifies the new fields are
// optional: zero means unlimited/disabled and positive values are accepted.
func TestConfigFillAcceptsZeroAndPositiveLimits(t *testing.T) {
	c := newValidTestConfig(t)
	require.NoError(t, c.fill())
	assert.Zero(t, c.MaxConnections)
	assert.Zero(t, c.RequestTimeout)

	c = newValidTestConfig(t)
	c.MaxConnections = 64
	c.RequestTimeout = 5 * time.Second
	require.NoError(t, c.fill())
	assert.Equal(t, 64, c.MaxConnections)
	assert.Equal(t, 5*time.Second, c.RequestTimeout)
}

func TestConfigFillCompression(t *testing.T) {
	c := newValidTestConfig(t)
	c.CompressionAlgorithm = "zstd"
	c.CompressionPreset = "best"
	require.NoError(t, c.fill())
	assert.Equal(t, "zstd", c.CompressionAlgorithm)
	assert.Equal(t, "best", c.CompressionPreset)

	// zstd without an explicit preset uses the same balanced default as the
	// sidecar config, so the host always has a preset it can enforce.
	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "zstd"
	require.NoError(t, c.fill())
	assert.Equal(t, "balanced", c.CompressionPreset)

	// none never keeps a preset.
	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "none"
	c.CompressionPreset = "fast"
	require.NoError(t, c.fill())
	assert.Empty(t, c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "lz4"
	require.NoError(t, c.fill())
	assert.Equal(t, "fast", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "lz4"
	c.CompressionPreset = "hc9"
	require.NoError(t, c.fill())
	assert.Equal(t, "hc9", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "s2"
	require.NoError(t, c.fill())
	assert.Equal(t, "fast", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "lzma2"
	require.NoError(t, c.fill())
	assert.Equal(t, "fast", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "lzma2"
	c.CompressionPreset = "better"
	require.NoError(t, c.fill())
	assert.Equal(t, "better", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "lzma2"
	c.CompressionPreset = "best"
	err := c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "brotli"
	require.NoError(t, c.fill())
	assert.Equal(t, "q5", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "brotli"
	c.CompressionPreset = "q11"
	require.NoError(t, c.fill())
	assert.Equal(t, "q11", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "brotli"
	c.CompressionPreset = "best"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "kanzi"
	require.NoError(t, c.fill())
	assert.Equal(t, "l3", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "kanzi"
	c.CompressionPreset = "l0"
	require.NoError(t, c.fill())
	assert.Equal(t, "l0", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "kanzi"
	c.CompressionPreset = "l9"
	require.NoError(t, c.fill())
	assert.Equal(t, "l9", c.CompressionPreset)

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "kanzi"
	c.CompressionPreset = "l10"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "kanzi"
	c.CompressionPreset = "fast"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "openzl"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionAlgorithm")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "lz4"
	c.CompressionPreset = "balanced"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "zstd"
	c.CompressionPreset = "turbo"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")

	c = newValidTestConfig(t)
	c.CompressionAlgorithm = "zstd"
	c.CompressionPreset = "hc9"
	err = c.fill()
	require.Error(t, err)
	assertConfigError(t, err, "CompressionPreset")
}

func TestConfigFillCompressionMinBytes(t *testing.T) {
	// An unset field defaults to the historical threshold.
	c := newValidTestConfig(t)
	require.NoError(t, c.fill())
	assert.Equal(t, protocol.DefaultCompressionMinBytes, c.CompressionMinBytes)

	// Explicit zero is meaningful and must survive fill.
	c = newValidTestConfig(t)
	c.CompressionMinBytes = 0
	c.CompressionMinBytesSet = true
	require.NoError(t, c.fill())
	assert.Zero(t, c.CompressionMinBytes)

	c = newValidTestConfig(t)
	c.CompressionMinBytes = protocol.MaxCompressionMinBytes
	c.CompressionMinBytesSet = true
	require.NoError(t, c.fill())
	assert.Equal(t, protocol.MaxCompressionMinBytes, c.CompressionMinBytes)

	for _, value := range []int{-1, protocol.MaxCompressionMinBytes + 1} {
		c = newValidTestConfig(t)
		c.CompressionMinBytes = value
		c.CompressionMinBytesSet = true
		err := c.fill()
		require.Error(t, err)
		assertConfigError(t, err, "CompressionMinBytes")
	}
}
