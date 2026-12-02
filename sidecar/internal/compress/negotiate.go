package compress

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/apernet/hysteria/core/v2/observe"
)

// Stream preface exchanged inside a TCP proxy stream, after the HY2 TCP request
// and before the HY2 TCP response. It only exists when the host has compression
// enabled, so a "none" host keeps the legacy wire byte for byte.
const (
	prefaceVersion = 1
	prefaceSize    = 8

	clientPrefaceMagic = "HCZ1"
	serverPrefaceMagic = "HCZR"

	algNoneBit   = 1 << 0
	algZstdBit   = 1 << 1
	algLz4Bit    = 1 << 2
	algS2Bit     = 1 << 3
	algLzma2Bit  = 1 << 4
	algBrotliBit = 1 << 5
	algKanziBit  = 1 << 6

	presetFastBit     = 1 << 0
	presetBalancedBit = 1 << 1
	presetBestBit     = 1 << 2
	presetBetterBit   = 1 << 3

	statusOK                   = 0
	statusUnsupportedAlgorithm = 1
	statusMalformedPreface     = 2
	statusInternal             = 3

	wireAlgorithmNone   = 0
	wireAlgorithmZstd   = 1
	wireAlgorithmLz4    = 2
	wireAlgorithmS2     = 3
	wireAlgorithmLzma2  = 4
	wireAlgorithmBrotli = 5
	wireAlgorithmKanzi  = 6

	// Response preset IDs preserve the original zstd values (fast=0,
	// balanced=1, best=2). better=3 and hc1..hc9=4..12 are additive. The
	// client preface uses the same IDs for non-zstd algorithms; zstd keeps its
	// original bitmap so an older zstd peer sees identical bytes.
	wirePresetFast     = 0
	wirePresetBalanced = 1
	wirePresetBest     = 2
	wirePresetBetter   = 3
	wirePresetHC1      = 4
	wirePresetHC2      = 5
	wirePresetHC3      = 6
	wirePresetHC4      = 7
	wirePresetHC5      = 8
	wirePresetHC6      = 9
	wirePresetHC7      = 10
	wirePresetHC8      = 11
	wirePresetHC9      = 12
	wirePresetQ0       = 13
	wirePresetQ1       = 14
	wirePresetQ2       = 15
	wirePresetQ3       = 16
	wirePresetQ4       = 17
	wirePresetQ5       = 18
	wirePresetQ6       = 19
	wirePresetQ7       = 20
	wirePresetQ8       = 21
	wirePresetQ9       = 22
	wirePresetQ10      = 23
	wirePresetQ11      = 24
	wirePresetL0       = 25
	wirePresetL1       = 26
	wirePresetL2       = 27
	wirePresetL3       = 28
	wirePresetL4       = 29
	wirePresetL5       = 30
	wirePresetL6       = 31
	wirePresetL7       = 32
	wirePresetL8       = 33
	wirePresetL9       = 34
)

// supportedAlgorithms is what this build can decode. A client preface declares
// only the algorithm the authenticated host already chose, so an older zstd
// server still sees the original zstd-only bits. Brotli and Kanzi are additive:
// they use new bits and preset IDs, leaving every existing byte untouched.
const supportedAlgorithms = algNoneBit | algZstdBit | algLz4Bit | algS2Bit | algLzma2Bit | algBrotliBit | algKanziBit

// supportedPresets is the zstd bitmap. New algorithms use a preset ID byte
// because hc1..hc9 plus fast do not fit in one byte of bits.
const supportedPresets = presetFastBit | presetBalancedBit | presetBestBit | presetBetterBit

// Client is the client-side negotiator. It learns the host decision from the
// authenticated handshake and asserts it on every stream.
type Client struct {
	registry *Registry

	mu       sync.RWMutex
	decision Decision
	minBytes int
}

// NewClient returns a client negotiator that defaults to none until
// SetDecision is called. The block threshold defaults to DefaultMinBytes until
// the authenticated host decision supplies another value.
func NewClient(registry *Registry) *Client {
	return &Client{registry: registry, decision: Decision{Algorithm: AlgorithmNone}, minBytes: DefaultMinBytes}
}

// SetDecision records the host's authenticated decision. It fails when this
// build cannot honor it, so the caller can refuse the connection instead of
// silently downgrading.
func (c *Client) SetDecision(d Decision) error {
	if !Supported(d.Algorithm) {
		return ErrUnsupported
	}
	if IsCompressed(d.Algorithm) {
		if d.Preset == "" {
			return &Error{Reason: "invalid compression preset"}
		}
		if _, err := ParseDecision(d.Algorithm, d.Preset); err != nil {
			return err
		}
	}
	c.mu.Lock()
	c.decision = d
	c.mu.Unlock()
	return nil
}

// Decision returns the current decision.
func (c *Client) Decision() Decision {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.decision
}

// SetMinBytes records the host's authenticated block threshold. It is applied
// to the local encoder, so both directions follow the host even though the
// client never chooses the value.
func (c *Client) SetMinBytes(minBytes int) error {
	if err := ValidateMinBytes(minBytes); err != nil {
		return err
	}
	c.mu.Lock()
	c.minBytes = minBytes
	c.mu.Unlock()
	return nil
}

// MinBytes returns the current block threshold.
func (c *Client) MinBytes() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.minBytes
}

// Wrap implements the core stream hook. A nil wrapper means "use the stream
// unchanged", which is exactly the legacy behavior for none.
func (c *Client) Wrap(_ context.Context, stream io.ReadWriteCloser, info observe.StreamContext) (io.ReadWriteCloser, error) {
	c.mu.RLock()
	d := c.decision
	minBytes := c.minBytes
	c.mu.RUnlock()
	if !IsCompressed(d.Algorithm) {
		return nil, nil
	}
	if err := writePreface(stream, d); err != nil {
		return nil, err
	}
	algorithm, preset, err := readResponse(stream)
	if err != nil {
		return nil, err
	}
	if algorithm != d.Algorithm || preset != d.Preset {
		return nil, ErrMismatch
	}
	return newFramedConnFor(stream, d, minBytes, c.registry.For(info.ConnectionID, d.Algorithm, d.Preset)), nil
}

func writePreface(w io.Writer, d Decision) error {
	var frame [prefaceSize]byte
	copy(frame[0:4], clientPrefaceMagic)
	frame[4] = prefaceVersion
	frame[5] = prefaceAlgorithms(d)
	frame[6] = prefacePreset(d)
	frame[7] = 0
	return writeFull(w, frame[:])
}

// prefaceAlgorithms keeps the original zstd-only bits for zstd and declares
// exactly the chosen algorithm otherwise. The host already chose it during the
// authenticated handshake, so no full capability set is needed here.
func prefaceAlgorithms(d Decision) byte {
	switch d.Algorithm {
	case AlgorithmZstd:
		return algNoneBit | algZstdBit
	case AlgorithmLz4:
		return algLz4Bit
	case AlgorithmS2:
		return algS2Bit
	case AlgorithmLzma2:
		return algLzma2Bit
	case AlgorithmBrotli:
		return algBrotliBit
	case AlgorithmKanzi:
		return algKanziBit
	default:
		return algNoneBit
	}
}

// prefacePreset uses the historical zstd bitmap for fast/balanced/best so an
// older zstd server sees identical bytes. zstd/better and every new algorithm
// use the response preset ID byte.
func prefacePreset(d Decision) byte {
	if d.Algorithm != AlgorithmZstd {
		return presetID(d.Preset)
	}
	if d.Preset == PresetBetter {
		return byte(supportedPresets)
	}
	return presetFastBit | presetBalancedBit | presetBestBit
}

func readResponse(r io.Reader) (string, string, error) {
	var frame [prefaceSize]byte
	if _, err := io.ReadFull(r, frame[:]); err != nil {
		return "", "", ErrMalformedPreface
	}
	if string(frame[0:4]) != serverPrefaceMagic || frame[4] != prefaceVersion {
		return "", "", ErrMalformedPreface
	}
	switch frame[5] {
	case statusOK:
	case statusUnsupportedAlgorithm:
		return "", "", ErrUnsupported
	case statusMalformedPreface:
		return "", "", ErrMalformedPreface
	default:
		return "", "", ErrMalformedPreface
	}
	algorithm, ok := algorithmFromWire(frame[6])
	if !ok {
		return "", "", ErrMalformedPreface
	}
	preset, ok := presetFromWire(algorithm, frame[7])
	if !ok {
		return "", "", ErrMalformedPreface
	}
	return algorithm, preset, nil
}

// Server is the host-side negotiator. It enforces the configured decision and
// rejects a peer that does not declare the required algorithm before any
// backend connection is made.
type Server struct {
	registry       *Registry
	decision       Decision
	minBytes       int
	prefaceTimeout time.Duration
}

// NewServer returns a host negotiator for a validated decision with the
// historical DefaultMinBytes block threshold. prefaceTimeout bounds how long
// the server waits for the client preface before treating the peer as a legacy
// client; a non-positive value leaves the caller's deadline in place.
func NewServer(registry *Registry, d Decision, prefaceTimeout time.Duration) *Server {
	return NewServerWithMinBytes(registry, d, DefaultMinBytes, prefaceTimeout)
}

// NewServerWithMinBytes returns a host negotiator that applies minBytes to both
// directions. Callers must pass a validated value (see ValidateMinBytes).
func NewServerWithMinBytes(registry *Registry, d Decision, minBytes int, prefaceTimeout time.Duration) *Server {
	return &Server{registry: registry, decision: d, minBytes: minBytes, prefaceTimeout: prefaceTimeout}
}

// Decision returns the host decision.
func (s *Server) Decision() Decision { return s.decision }

// Wrap implements the core stream hook.
func (s *Server) Wrap(_ context.Context, stream io.ReadWriteCloser, info observe.StreamContext) (io.ReadWriteCloser, error) {
	if !IsCompressed(s.decision.Algorithm) {
		return nil, nil
	}
	// A conforming client sends the preface together with the TCP request, so
	// it arrives within one RTT. A legacy client sends nothing and waits for
	// the TCP response; the shorter deadline rejects it without holding the
	// request slot for the full request timeout.
	if s.prefaceTimeout > 0 {
		if setter, ok := stream.(interface{ SetReadDeadline(time.Time) error }); ok {
			_ = setter.SetReadDeadline(time.Now().Add(s.prefaceTimeout))
		}
	}
	algorithms, presets, err := readPreface(stream)
	if err != nil {
		// The peer is not speaking the preface protocol at all (for example an
		// older client). Do not write a preface frame: the caller's fixed
		// TCPResponse error is the only thing that peer can parse.
		return nil, err
	}
	if algorithms&algorithmBit(s.decision.Algorithm) == 0 {
		_ = writeResponse(stream, statusUnsupportedAlgorithm, s.decision)
		return nil, ErrUnsupported
	}
	if s.decision.Algorithm == AlgorithmZstd {
		// zstd keeps the historical preset bitmap.
		if presets&^byte(supportedPresets) != 0 || presets&presetBit(s.decision.Preset) == 0 {
			_ = writeResponse(stream, statusUnsupportedAlgorithm, s.decision)
			return nil, ErrUnsupported
		}
	} else if presets != presetID(s.decision.Preset) {
		// New algorithms declare one preset ID because hc1..hc9 do not fit in
		// a bitmap.
		_ = writeResponse(stream, statusUnsupportedAlgorithm, s.decision)
		return nil, ErrUnsupported
	}
	if err := writeResponse(stream, statusOK, s.decision); err != nil {
		return nil, err
	}
	return newFramedConnFor(stream, s.decision, s.minBytes, s.registry.For(info.ConnectionID, s.decision.Algorithm, s.decision.Preset)), nil
}

func readPreface(r io.Reader) (byte, byte, error) {
	var frame [prefaceSize]byte
	if _, err := io.ReadFull(r, frame[:]); err != nil {
		return 0, 0, ErrMalformedPreface
	}
	if string(frame[0:4]) != clientPrefaceMagic || frame[4] != prefaceVersion || frame[7] != 0 {
		return 0, 0, ErrMalformedPreface
	}
	if frame[5]&^byte(supportedAlgorithms) != 0 {
		return 0, 0, ErrMalformedPreface
	}
	return frame[5], frame[6], nil
}

func writeResponse(w io.Writer, status byte, d Decision) error {
	var frame [prefaceSize]byte
	copy(frame[0:4], serverPrefaceMagic)
	frame[4] = prefaceVersion
	frame[5] = status
	if status == statusOK && IsCompressed(d.Algorithm) {
		frame[6] = algorithmByte(d.Algorithm)
		frame[7] = presetID(d.Preset)
	} else {
		frame[6] = wireAlgorithmNone
		frame[7] = wirePresetFast
	}
	return writeFull(w, frame[:])
}

func algorithmBit(algorithm string) byte {
	switch algorithm {
	case AlgorithmZstd:
		return algZstdBit
	case AlgorithmLz4:
		return algLz4Bit
	case AlgorithmS2:
		return algS2Bit
	case AlgorithmLzma2:
		return algLzma2Bit
	case AlgorithmBrotli:
		return algBrotliBit
	case AlgorithmKanzi:
		return algKanziBit
	default:
		return 0
	}
}

func algorithmByte(algorithm string) byte {
	switch algorithm {
	case AlgorithmZstd:
		return wireAlgorithmZstd
	case AlgorithmLz4:
		return wireAlgorithmLz4
	case AlgorithmS2:
		return wireAlgorithmS2
	case AlgorithmLzma2:
		return wireAlgorithmLzma2
	case AlgorithmBrotli:
		return wireAlgorithmBrotli
	case AlgorithmKanzi:
		return wireAlgorithmKanzi
	default:
		return wireAlgorithmNone
	}
}

func algorithmFromWire(value byte) (string, bool) {
	switch value {
	case wireAlgorithmNone:
		return AlgorithmNone, true
	case wireAlgorithmZstd:
		return AlgorithmZstd, true
	case wireAlgorithmLz4:
		return AlgorithmLz4, true
	case wireAlgorithmS2:
		return AlgorithmS2, true
	case wireAlgorithmLzma2:
		return AlgorithmLzma2, true
	case wireAlgorithmBrotli:
		return AlgorithmBrotli, true
	case wireAlgorithmKanzi:
		return AlgorithmKanzi, true
	default:
		return "", false
	}
}

func presetBit(preset string) byte {
	switch preset {
	case PresetFast:
		return presetFastBit
	case PresetBalanced:
		return presetBalancedBit
	case PresetBest:
		return presetBestBit
	case PresetBetter:
		return presetBetterBit
	default:
		return 0
	}
}

func presetID(preset string) byte {
	switch preset {
	case PresetFast:
		return wirePresetFast
	case PresetBalanced:
		return wirePresetBalanced
	case PresetBest:
		return wirePresetBest
	case PresetBetter:
		return wirePresetBetter
	case PresetHC1:
		return wirePresetHC1
	case PresetHC2:
		return wirePresetHC2
	case PresetHC3:
		return wirePresetHC3
	case PresetHC4:
		return wirePresetHC4
	case PresetHC5:
		return wirePresetHC5
	case PresetHC6:
		return wirePresetHC6
	case PresetHC7:
		return wirePresetHC7
	case PresetHC8:
		return wirePresetHC8
	case PresetHC9:
		return wirePresetHC9
	case PresetQ0:
		return wirePresetQ0
	case PresetQ1:
		return wirePresetQ1
	case PresetQ2:
		return wirePresetQ2
	case PresetQ3:
		return wirePresetQ3
	case PresetQ4:
		return wirePresetQ4
	case PresetQ5:
		return wirePresetQ5
	case PresetQ6:
		return wirePresetQ6
	case PresetQ7:
		return wirePresetQ7
	case PresetQ8:
		return wirePresetQ8
	case PresetQ9:
		return wirePresetQ9
	case PresetQ10:
		return wirePresetQ10
	case PresetQ11:
		return wirePresetQ11
	case PresetL0:
		return wirePresetL0
	case PresetL1:
		return wirePresetL1
	case PresetL2:
		return wirePresetL2
	case PresetL3:
		return wirePresetL3
	case PresetL4:
		return wirePresetL4
	case PresetL5:
		return wirePresetL5
	case PresetL6:
		return wirePresetL6
	case PresetL7:
		return wirePresetL7
	case PresetL8:
		return wirePresetL8
	case PresetL9:
		return wirePresetL9
	default:
		return 0xff
	}
}

func presetFromWire(algorithm string, value byte) (string, bool) {
	switch algorithm {
	case AlgorithmZstd:
		switch value {
		case wirePresetFast:
			return PresetFast, true
		case wirePresetBalanced:
			return PresetBalanced, true
		case wirePresetBest:
			return PresetBest, true
		case wirePresetBetter:
			return PresetBetter, true
		}
	case AlgorithmLz4:
		switch value {
		case wirePresetFast:
			return PresetFast, true
		case wirePresetHC1:
			return PresetHC1, true
		case wirePresetHC2:
			return PresetHC2, true
		case wirePresetHC3:
			return PresetHC3, true
		case wirePresetHC4:
			return PresetHC4, true
		case wirePresetHC5:
			return PresetHC5, true
		case wirePresetHC6:
			return PresetHC6, true
		case wirePresetHC7:
			return PresetHC7, true
		case wirePresetHC8:
			return PresetHC8, true
		case wirePresetHC9:
			return PresetHC9, true
		}
	case AlgorithmS2:
		switch value {
		case wirePresetFast:
			return PresetFast, true
		case wirePresetBetter:
			return PresetBetter, true
		case wirePresetBest:
			return PresetBest, true
		}
	case AlgorithmLzma2:
		switch value {
		case wirePresetFast:
			return PresetFast, true
		case wirePresetBetter:
			return PresetBetter, true
		}
	case AlgorithmBrotli:
		switch value {
		case wirePresetQ0:
			return PresetQ0, true
		case wirePresetQ1:
			return PresetQ1, true
		case wirePresetQ2:
			return PresetQ2, true
		case wirePresetQ3:
			return PresetQ3, true
		case wirePresetQ4:
			return PresetQ4, true
		case wirePresetQ5:
			return PresetQ5, true
		case wirePresetQ6:
			return PresetQ6, true
		case wirePresetQ7:
			return PresetQ7, true
		case wirePresetQ8:
			return PresetQ8, true
		case wirePresetQ9:
			return PresetQ9, true
		case wirePresetQ10:
			return PresetQ10, true
		case wirePresetQ11:
			return PresetQ11, true
		}
	case AlgorithmKanzi:
		switch value {
		case wirePresetL0:
			return PresetL0, true
		case wirePresetL1:
			return PresetL1, true
		case wirePresetL2:
			return PresetL2, true
		case wirePresetL3:
			return PresetL3, true
		case wirePresetL4:
			return PresetL4, true
		case wirePresetL5:
			return PresetL5, true
		case wirePresetL6:
			return PresetL6, true
		case wirePresetL7:
			return PresetL7, true
		case wirePresetL8:
			return PresetL8, true
		case wirePresetL9:
			return PresetL9, true
		}
	case AlgorithmNone:
		if value == wirePresetFast {
			return PresetFast, true
		}
	}
	return "", false
}
