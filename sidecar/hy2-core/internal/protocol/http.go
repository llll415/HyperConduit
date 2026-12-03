package protocol

import (
	"net/http"
	"strconv"
	"strings"
)

const (
	URLHost = "hysteria"
	URLPath = "/auth"

	RequestHeaderAuth        = "Hysteria-Auth"
	ResponseHeaderUDPEnabled = "Hysteria-UDP"
	CommonHeaderCCRX         = "Hysteria-CC-RX"

	// RequestHeaderHCCompression and RequestHeaderHCCompressionPreset carry the
	// client's additive capability declaration. A peer that does not implement
	// compression omits both; an older server ignores them. The host still
	// decides the actual algorithm and preset.
	RequestHeaderHCCompression       = "Hysteria-HC-Compression"
	RequestHeaderHCCompressionPreset = "Hysteria-HC-Compression-Preset"
	// RequestHeaderHCCompressionMinBytes is the client capability declaration
	// for a host-chosen block threshold. Its value is the capability version
	// ("1"). A host that needs a non-default threshold rejects a compressed
	// client that omits it, instead of silently mixing thresholds.
	RequestHeaderHCCompressionMinBytes = "Hysteria-HC-Compression-Min-Bytes"
	// CompressionMinBytesCapability is the only request capability value this
	// build emits and accepts.
	CompressionMinBytesCapability = "1"

	// RequestHeaderHCCapability opts a capability request into the extended
	// declaration. A request without it keeps the original five-field schema
	// so older strict readers are unaffected. Older servers ignore the header.
	RequestHeaderHCCapability  = "Hysteria-HC-Capability"
	CapabilityOptInCompression = "compression"

	// ResponseHeaderHCCompression and ResponseHeaderHCCompressionPreset carry
	// the host's authenticated compression decision. They are additive: an
	// older peer ignores them, and their absence means no compression.
	ResponseHeaderHCCompression       = "Hysteria-HC-Compression"
	ResponseHeaderHCCompressionPreset = "Hysteria-HC-Compression-Preset"
	// ResponseHeaderHCCompressionMinBytes carries the host's block threshold in
	// canonical decimal form. It is only sent for a compressed algorithm. An
	// older host omits it and a current client then uses
	// DefaultCompressionMinBytes.
	ResponseHeaderHCCompressionMinBytes = "Hysteria-HC-Compression-Min-Bytes"

	// DefaultCompressionMinBytes matches the sidecar's historical fixed
	// threshold and the value implied when the field is absent.
	DefaultCompressionMinBytes = 64
	// MaxCompressionMinBytes equals the sidecar's compress.MaxBlock, the largest
	// uncompressed payload of one frame.
	MaxCompressionMinBytes = 64 * 1024

	StatusAuthOK = 233
	// StatusCompressionRequired rejects an authenticated client that did not
	// declare support for the host's required compression policy. It is
	// distinct from authentication failure and carries no policy details.
	StatusCompressionRequired = 426

	// CompressionAlgorithmZstd, CompressionAlgorithmLz4, CompressionAlgorithmS2,
	// CompressionAlgorithmLzma2, CompressionAlgorithmBrotli and
	// CompressionAlgorithmKanzi are the fixed capability declarations this
	// build sends when a stream wrapper is installed. The host chooses one
	// algorithm and one preset it can enforce.
	CompressionAlgorithmNone   = "none"
	CompressionAlgorithmZstd   = "zstd"
	CompressionAlgorithmLz4    = "lz4"
	CompressionAlgorithmS2     = "s2"
	CompressionAlgorithmLzma2  = "lzma2"
	CompressionAlgorithmBrotli = "brotli"
	CompressionAlgorithmKanzi  = "kanzi"
	// CompressionAlgorithmList is the comma-separated capability set. Older
	// hosts use SupportsToken and still find zstd.
	CompressionAlgorithmList = "zstd,lz4,s2,lzma2,brotli,kanzi"
	// CompressionPresetList covers every preset this build can honor. hc1..hc9
	// only apply to lz4, q0..q11 only apply to brotli and l0..l9 only apply to
	// kanzi; the host still chooses the algorithm and preset.
	CompressionPresetList = "fast,balanced,better,best,hc1,hc2,hc3,hc4,hc5,hc6,hc7,hc8,hc9," +
		"q0,q1,q2,q3,q4,q5,q6,q7,q8,q9,q10,q11,l0,l1,l2,l3,l4,l5,l6,l7,l8,l9"
)

// IsCompressedAlgorithm reports whether algorithm selects the optional framed
// stream layer. "none" and the empty string keep the legacy stream.
func IsCompressedAlgorithm(algorithm string) bool {
	switch algorithm {
	case CompressionAlgorithmZstd, CompressionAlgorithmLz4, CompressionAlgorithmS2,
		CompressionAlgorithmLzma2, CompressionAlgorithmBrotli, CompressionAlgorithmKanzi:
		return true
	default:
		return false
	}
}

// AuthRequest is what client sends to server for authentication.
type AuthRequest struct {
	Auth string
	Rx   uint64 // 0 = unknown, client asks server to use bandwidth detection

	// CompressionAlgorithm is the comma-separated set of algorithms this client
	// can decode; empty means the client did not declare support.
	CompressionAlgorithm string
	// CompressionPreset is a comma-separated list of supported presets.
	CompressionPreset string
	// CompressionMinBytes is CompressionMinBytesCapability when the client can
	// honor a host-chosen block threshold; empty means an older client.
	CompressionMinBytes string
}

// AuthResponse is what server sends to client when authentication is passed.
type AuthResponse struct {
	UDPEnabled bool
	Rx         uint64 // 0 = unlimited
	RxAuto     bool   // true = server asks client to use bandwidth detection

	// CompressionAlgorithm is "none", "zstd", "lz4", "s2", "lzma2", "brotli"
	// or "kanzi"; empty means the field was not sent (an older server) and the
	// client must keep the legacy stream.
	CompressionAlgorithm string
	// CompressionPreset is only meaningful for a compressed algorithm.
	CompressionPreset string
	// CompressionMinBytes is the host's block threshold. A nil pointer means
	// the field was absent (an older host) and the client must use
	// DefaultCompressionMinBytes. A pointer to zero is meaningful: never skip
	// compression by size.
	CompressionMinBytes *int
	// CompressionMinBytesInvalid is set when the header was present but not a
	// canonical value in [0, MaxCompressionMinBytes].
	CompressionMinBytesInvalid bool
}

func AuthRequestFromHeader(h http.Header) AuthRequest {
	rx, _ := strconv.ParseUint(h.Get(CommonHeaderCCRX), 10, 64)
	return AuthRequest{
		Auth:                 h.Get(RequestHeaderAuth),
		Rx:                   rx,
		CompressionAlgorithm: h.Get(RequestHeaderHCCompression),
		CompressionPreset:    h.Get(RequestHeaderHCCompressionPreset),
		CompressionMinBytes:  h.Get(RequestHeaderHCCompressionMinBytes),
	}
}

func AuthRequestToHeader(h http.Header, req AuthRequest) {
	h.Set(RequestHeaderAuth, req.Auth)
	h.Set(CommonHeaderCCRX, strconv.FormatUint(req.Rx, 10))
	if req.CompressionAlgorithm != "" {
		h.Set(RequestHeaderHCCompression, req.CompressionAlgorithm)
	}
	if req.CompressionPreset != "" {
		h.Set(RequestHeaderHCCompressionPreset, req.CompressionPreset)
	}
	if req.CompressionMinBytes != "" {
		h.Set(RequestHeaderHCCompressionMinBytes, req.CompressionMinBytes)
	}
}

// SupportsToken reports whether list contains token as one of its
// comma-separated values. It trims surrounding spaces and ignores empty
// entries. The declaration is public capability data, not a credential.
func SupportsToken(list, token string) bool {
	for _, part := range strings.Split(list, ",") {
		if strings.TrimSpace(part) == token {
			return true
		}
	}
	return false
}

func AuthResponseFromHeader(h http.Header) AuthResponse {
	resp := AuthResponse{}
	resp.UDPEnabled, _ = strconv.ParseBool(h.Get(ResponseHeaderUDPEnabled))
	resp.CompressionAlgorithm = h.Get(ResponseHeaderHCCompression)
	resp.CompressionPreset = h.Get(ResponseHeaderHCCompressionPreset)
	if raw := h.Get(ResponseHeaderHCCompressionMinBytes); raw != "" {
		if value, ok := ParseCompressionMinBytes(raw); ok {
			resp.CompressionMinBytes = &value
		} else {
			resp.CompressionMinBytesInvalid = true
		}
	}
	rxStr := h.Get(CommonHeaderCCRX)
	if rxStr == "auto" {
		// Special case for server requesting client to use bandwidth detection
		resp.RxAuto = true
	} else {
		resp.Rx, _ = strconv.ParseUint(rxStr, 10, 64)
	}
	return resp
}

// ParseCompressionMinBytes parses the canonical decimal threshold. It rejects
// signs, whitespace, leading zeros and values outside [0, MaxCompressionMinBytes]
// so a host and client can never disagree about the same field.
func ParseCompressionMinBytes(raw string) (int, bool) {
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 || value > MaxCompressionMinBytes {
		return 0, false
	}
	if strconv.Itoa(value) != raw {
		return 0, false
	}
	return value, true
}

func AuthResponseToHeader(h http.Header, resp AuthResponse) {
	h.Set(ResponseHeaderUDPEnabled, strconv.FormatBool(resp.UDPEnabled))
	if resp.CompressionAlgorithm != "" {
		h.Set(ResponseHeaderHCCompression, resp.CompressionAlgorithm)
		// A preset and a threshold are only meaningful for a compressed
		// algorithm. "none" keeps the legacy wire without either field.
		if resp.CompressionAlgorithm != CompressionAlgorithmNone {
			if resp.CompressionPreset != "" {
				h.Set(ResponseHeaderHCCompressionPreset, resp.CompressionPreset)
			}
			if resp.CompressionMinBytes != nil {
				h.Set(ResponseHeaderHCCompressionMinBytes, strconv.Itoa(*resp.CompressionMinBytes))
			}
		}
	}
	if resp.RxAuto {
		h.Set(CommonHeaderCCRX, "auto")
	} else {
		h.Set(CommonHeaderCCRX, strconv.FormatUint(resp.Rx, 10))
	}
}
