// Package probe performs an unauthenticated, read-only HTTP/3 capability
// discovery request. It never authenticates, opens a proxy stream, dials a
// backend, reads the trust store, or sends a token.
package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
)

const (
	// StateEnabled means the server declares the current protocol with enabled=true.
	StateEnabled = "enabled"
	// StateDisabled means the server declares the current protocol with enabled=false.
	StateDisabled = "disabled"
	// StateUndeclared means the endpoint is absent (HTTP 404).
	StateUndeclared = "undeclared"
	// StateUnknown means no usable answer was obtained. It is never proof that
	// the server is absent.
	StateUnknown = "unknown"
	// StateIncompatible means the server declared a different protocol version.
	StateIncompatible = "incompatible"

	// Protocol is the current capability wire protocol.
	Protocol = 2

	capabilityHost = "hyperconduit"
	capabilityPath = "/capability"

	// capabilityOptInHeader asks a current server for the extended declaration
	// (including compression). The wire values must match the server's protocol
	// constants; an older server ignores the header and returns the original
	// five-field document, which this parser still accepts.
	capabilityOptInHeader = "Hysteria-HC-Capability"
	capabilityOptInValue  = "compression"

	checkTimeout           = 3 * time.Second
	maxResponseHeaderBytes = 4 << 10
	maxBodyBytes           = 1024
	maxProtocol            = 999_999_999 // matches the Java-side [1-9][0-9]{0,8}
)

// Declaration is the exact public capability object. It contains no
// credentials; tokenRequired is a boolean, never the token itself.
//
// CompressionAlgorithm and CompressionPreset are additive optional fields:
// older servers omit both, which means "undeclared" rather than "disabled".
// A declaration without them must stay valid for old and new readers.
type Declaration struct {
	Protocol      int  `json:"protocol"`
	Enabled       bool `json:"enabled"`
	TCPAllowed    bool `json:"tcpAllowed"`
	DisableBrutal bool `json:"disableBrutal"`
	TokenRequired bool `json:"tokenRequired"`

	CompressionAlgorithm string `json:"compressionAlgorithm,omitempty"`
	CompressionPreset    string `json:"compressionPreset,omitempty"`
}

// NewDeclaration builds a current-protocol declaration without compression
// fields, matching the original five-field schema.
func NewDeclaration(enabled, tcpAllowed, disableBrutal, tokenRequired bool) Declaration {
	return Declaration{
		Protocol:      Protocol,
		Enabled:       enabled,
		TCPAllowed:    tcpAllowed,
		DisableBrutal: disableBrutal,
		TokenRequired: tokenRequired,
	}
}

// NewDeclarationWithCompression builds a current-protocol declaration that also
// advertises the host's effective compression policy. An empty algorithm means
// "none"; the preset is only emitted for a compressed algorithm.
func NewDeclarationWithCompression(enabled, tcpAllowed, disableBrutal, tokenRequired bool, algorithm, preset string) Declaration {
	d := NewDeclaration(enabled, tcpAllowed, disableBrutal, tokenRequired)
	if algorithm == "" {
		algorithm = "none"
	}
	d.CompressionAlgorithm = algorithm
	switch algorithm {
	case "none":
	case "zstd":
		if preset == "" {
			preset = "balanced"
		}
		d.CompressionPreset = preset
	case "lz4", "s2", "lzma2":
		if preset == "" {
			preset = "fast"
		}
		d.CompressionPreset = preset
	case "brotli":
		if preset == "" {
			preset = "q5"
		}
		d.CompressionPreset = preset
	case "kanzi":
		if preset == "" {
			preset = "l3"
		}
		d.CompressionPreset = preset
	}
	return d
}

// Result is the only output of a capability check. State is one of the State*
// constants above. Capability is non-nil only for a valid compatible
// declaration; incompatible and unknown results never carry policy.
type Result struct {
	State      string
	Capability *Declaration
}

// Check asks address (a literal IP:port supplied by the caller's resolver) for
// its public capability declaration. DNS names are rejected rather than
// resolved. TLS certificate verification is deliberately disabled because this
// request carries no secret and is only advisory display data; the TLS
// handshake still proves possession of the server key. The caller must not use
// this result as an authenticated server identity.
func Check(ctx context.Context, address string) Result {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	addrPort, err := validateAddress(address)
	if err != nil {
		return Result{State: StateUnknown}
	}
	if ctx.Err() != nil {
		return Result{State: StateUnknown}
	}

	dialer := &probeDialer{address: addrPort}
	transport := &http3.Transport{
		// InsecureSkipVerify is intentional and scoped to this disposable probe
		// transport. It does not read or write the trust store, does not carry a
		// token, and cannot authorize a proxy connection.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		// The transport sets ALPN to h3 from this config. The custom dial below
		// connects only to the already-validated literal address.
		MaxResponseHeaderBytes: maxResponseHeaderBytes,
		DisableCompression:     true,
		Dial:                   dialer.dial,
	}
	defer func() {
		// Cancel first so a dial still in progress cannot make Close wait.
		cancel()
		_ = transport.Close()
		dialer.close()
	}()

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://"+capabilityHost+capabilityPath, nil)
	if err != nil {
		return Result{State: StateUnknown}
	}
	req.Header.Set(capabilityOptInHeader, capabilityOptInValue)
	resp, err := client.Do(req)
	if err != nil {
		return Result{State: StateUnknown}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return Result{State: StateUndeclared}
	}
	if resp.StatusCode != http.StatusOK {
		return Result{State: StateUnknown}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil || len(body) > maxBodyBytes {
		return Result{State: StateUnknown}
	}
	declaration, err := parseCapability(body)
	if err != nil {
		return Result{State: StateUnknown}
	}
	if declaration.Protocol != Protocol {
		return Result{State: StateIncompatible}
	}
	state := StateDisabled
	if declaration.Enabled {
		state = StateEnabled
	}
	// Copy so the caller owns a stable value even if future code reuses buffers.
	capability := declaration
	return Result{State: state, Capability: &capability}
}

// probeDialer owns the UDP sockets and QUIC connections created for one Check.
// The http3 transport may drop a failed client from its cache without closing
// it, so close explicitly to guarantee no socket outlives the check.
type probeDialer struct {
	address netip.AddrPort

	mu      sync.Mutex
	closed  bool
	conns   []*quic.Conn
	sockets []*net.UDPConn
}

func (d *probeDialer) dial(ctx context.Context, _ string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
	// The address is already a parsed literal; constructing UDPAddr directly
	// guarantees this path cannot resolve a hostname.
	udpAddr := net.UDPAddrFromAddrPort(d.address)
	network := "udp4"
	bind := &net.UDPAddr{IP: net.IPv4zero}
	if udpAddr.IP.To4() == nil {
		network = "udp6"
		bind = &net.UDPAddr{IP: net.IPv6unspecified}
	}
	socket, err := net.ListenUDP(network, bind)
	if err != nil {
		return nil, err
	}
	conn, err := quic.DialEarly(ctx, socket, udpAddr, tlsCfg, cfg)
	if err != nil {
		_ = socket.Close()
		return nil, err
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		_ = conn.CloseWithError(0, "")
		_ = socket.Close()
		return nil, context.Canceled
	}
	d.conns = append(d.conns, conn)
	d.sockets = append(d.sockets, socket)
	d.mu.Unlock()
	return conn, nil
}

func (d *probeDialer) close() {
	d.mu.Lock()
	d.closed = true
	conns := d.conns
	sockets := d.sockets
	d.conns = nil
	d.sockets = nil
	d.mu.Unlock()
	for _, conn := range conns {
		_ = conn.CloseWithError(0, "")
	}
	for _, socket := range sockets {
		_ = socket.Close()
	}
}

// validateAddress accepts only a literal IP and a numeric port. The main Java
// resolver owns DNS; this process must never perform its own lookup.
func validateAddress(address string) (netip.AddrPort, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return netip.AddrPort{}, errors.New("probe: address must be ip:port")
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.AddrPort{}, errors.New("probe: address must be a literal IP")
	}
	if addr.IsUnspecified() {
		return netip.AddrPort{}, errors.New("probe: address must not be unspecified")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return netip.AddrPort{}, errors.New("probe: invalid port")
	}
	return netip.AddrPortFrom(addr, uint16(p)), nil
}

// parseCapability enforces no duplicate keys, no unknown keys, no trailing data,
// a positive integer protocol, and boolean policy values. A different positive
// protocol is returned without policy so the caller can report incompatible;
// the current protocol requires the five original fields and accepts the two
// optional compression fields as a pair.
func parseCapability(data []byte) (Declaration, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return Declaration{}, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return Declaration{}, errors.New("probe: capability is not an object")
	}

	seen := make(map[string]struct{}, 7)
	var declaration Declaration
	var haveProtocol, haveEnabled, haveTCPAllowed, haveDisableBrutal, haveTokenRequired bool
	var haveCompressionAlgorithm, haveCompressionPreset bool
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return Declaration{}, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return Declaration{}, errors.New("probe: invalid capability key")
		}
		if _, duplicate := seen[key]; duplicate {
			return Declaration{}, errors.New("probe: duplicate capability key")
		}
		seen[key] = struct{}{}

		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return Declaration{}, err
		}
		switch key {
		case "protocol":
			var value *int
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid protocol")
			}
			declaration.Protocol = *value
			haveProtocol = true
		case "enabled":
			var value *bool
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid enabled")
			}
			declaration.Enabled = *value
			haveEnabled = true
		case "tcpAllowed":
			var value *bool
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid tcpAllowed")
			}
			declaration.TCPAllowed = *value
			haveTCPAllowed = true
		case "disableBrutal":
			var value *bool
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid disableBrutal")
			}
			declaration.DisableBrutal = *value
			haveDisableBrutal = true
		case "tokenRequired":
			var value *bool
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid tokenRequired")
			}
			declaration.TokenRequired = *value
			haveTokenRequired = true
		case "compressionAlgorithm":
			var value *string
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid compressionAlgorithm")
			}
			switch *value {
			case "none", "zstd", "lz4", "s2", "lzma2", "brotli", "kanzi":
			default:
				return Declaration{}, errors.New("probe: invalid compressionAlgorithm")
			}
			declaration.CompressionAlgorithm = *value
			haveCompressionAlgorithm = true
		case "compressionPreset":
			var value *string
			if err := json.Unmarshal(raw, &value); err != nil || value == nil {
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
			switch *value {
			case "fast", "balanced", "better", "best",
				"hc1", "hc2", "hc3", "hc4", "hc5", "hc6", "hc7", "hc8", "hc9",
				"q0", "q1", "q2", "q3", "q4", "q5", "q6", "q7", "q8", "q9", "q10", "q11",
				"l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
			declaration.CompressionPreset = *value
			haveCompressionPreset = true
		default:
			return Declaration{}, errors.New("probe: unknown capability field")
		}
	}

	tok, err = dec.Token()
	if err != nil {
		return Declaration{}, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '}' {
		return Declaration{}, errors.New("probe: invalid capability object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return Declaration{}, errors.New("probe: trailing capability data")
	}
	if !haveProtocol {
		return Declaration{}, errors.New("probe: missing capability field")
	}
	if declaration.Protocol < 1 || declaration.Protocol > maxProtocol {
		return Declaration{}, errors.New("probe: protocol out of range")
	}
	if declaration.Protocol != Protocol {
		// Old or future schema: only the protocol is meaningful.
		return Declaration{Protocol: declaration.Protocol}, nil
	}
	if !haveEnabled || !haveTCPAllowed || !haveDisableBrutal || !haveTokenRequired {
		return Declaration{}, errors.New("probe: missing capability field")
	}
	// Compression fields are optional as a pair. A preset without an algorithm
	// is meaningless, and "none" never carries a preset.
	if haveCompressionPreset && !haveCompressionAlgorithm {
		return Declaration{}, errors.New("probe: compressionPreset without compressionAlgorithm")
	}
	if haveCompressionAlgorithm {
		switch declaration.CompressionAlgorithm {
		case "none":
			if haveCompressionPreset {
				return Declaration{}, errors.New("probe: compressionPreset with compressionAlgorithm none")
			}
		case "zstd":
			if !haveCompressionPreset {
				return Declaration{}, errors.New("probe: missing compressionPreset")
			}
			switch declaration.CompressionPreset {
			case "fast", "balanced", "better", "best":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
		case "lz4":
			if !haveCompressionPreset {
				return Declaration{}, errors.New("probe: missing compressionPreset")
			}
			switch declaration.CompressionPreset {
			case "fast", "hc1", "hc2", "hc3", "hc4", "hc5", "hc6", "hc7", "hc8", "hc9":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
		case "s2":
			if !haveCompressionPreset {
				return Declaration{}, errors.New("probe: missing compressionPreset")
			}
			switch declaration.CompressionPreset {
			case "fast", "better", "best":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
		case "lzma2":
			if !haveCompressionPreset {
				return Declaration{}, errors.New("probe: missing compressionPreset")
			}
			switch declaration.CompressionPreset {
			case "fast", "better":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
		case "brotli":
			if !haveCompressionPreset {
				return Declaration{}, errors.New("probe: missing compressionPreset")
			}
			switch declaration.CompressionPreset {
			case "q0", "q1", "q2", "q3", "q4", "q5", "q6", "q7", "q8", "q9", "q10", "q11":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
		case "kanzi":
			if !haveCompressionPreset {
				return Declaration{}, errors.New("probe: missing compressionPreset")
			}
			switch declaration.CompressionPreset {
			case "l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9":
			default:
				return Declaration{}, errors.New("probe: invalid compressionPreset")
			}
		}
	}
	if len(seen) != 5+boolInt(haveCompressionAlgorithm)+boolInt(haveCompressionPreset) {
		return Declaration{}, errors.New("probe: unknown capability field")
	}
	return declaration, nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
