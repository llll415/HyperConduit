package protocol

import (
	"net/http"
	"strconv"
	"testing"
)

func TestAuthRequestHeaderRoundTrip(t *testing.T) {
	h := http.Header{}
	AuthRequestToHeader(h, AuthRequest{Auth: "secret-token", Rx: 12345})

	if got := h.Get(RequestHeaderAuth); got != "secret-token" {
		t.Errorf("RequestHeaderAuth = %q, want %q", got, "secret-token")
	}
	if got := h.Get(CommonHeaderCCRX); got != "12345" {
		t.Errorf("CommonHeaderCCRX = %q, want %q", got, "12345")
	}
	if got := h.Get("Hysteria-Padding"); got != "" {
		t.Errorf("Hysteria-Padding should not be set, got %q", got)
	}

	req := AuthRequestFromHeader(h)
	if req.Auth != "secret-token" {
		t.Errorf("AuthRequestFromHeader().Auth = %q, want %q", req.Auth, "secret-token")
	}
	if req.Rx != 12345 {
		t.Errorf("AuthRequestFromHeader().Rx = %d, want %d", req.Rx, 12345)
	}
}

func TestAuthRequestCompressionHeaders(t *testing.T) {
	h := http.Header{}
	AuthRequestToHeader(h, AuthRequest{
		Auth:                 "secret-token",
		Rx:                   1,
		CompressionAlgorithm: CompressionAlgorithmZstd,
		CompressionPreset:    CompressionPresetList,
	})
	if got := h.Get(RequestHeaderHCCompression); got != CompressionAlgorithmZstd {
		t.Fatalf("%s = %q, want %q", RequestHeaderHCCompression, got, CompressionAlgorithmZstd)
	}
	if got := h.Get(RequestHeaderHCCompressionPreset); got != CompressionPresetList {
		t.Fatalf("%s = %q, want %q", RequestHeaderHCCompressionPreset, got, CompressionPresetList)
	}
	req := AuthRequestFromHeader(h)
	if req.CompressionAlgorithm != CompressionAlgorithmZstd || req.CompressionPreset != CompressionPresetList {
		t.Fatalf("round trip = %q/%q", req.CompressionAlgorithm, req.CompressionPreset)
	}

	// An older client sends neither header; absence means undeclared.
	h = http.Header{}
	AuthRequestToHeader(h, AuthRequest{Auth: "secret-token"})
	if got := h.Get(RequestHeaderHCCompression); got != "" {
		t.Fatalf("empty algorithm emitted a header: %q", got)
	}
	req = AuthRequestFromHeader(h)
	if req.CompressionAlgorithm != "" || req.CompressionPreset != "" {
		t.Fatalf("absent headers decoded as %q/%q", req.CompressionAlgorithm, req.CompressionPreset)
	}
}

func TestSupportsToken(t *testing.T) {
	tests := []struct {
		list  string
		token string
		want  bool
	}{
		{"zstd", "zstd", true},
		{"none,zstd", "zstd", true},
		{"fast, balanced,best", "balanced", true},
		{"fast,balanced", "best", false},
		{"", "zstd", false},
		{"zstd ", "zstd", true},
	}
	for _, tt := range tests {
		if got := SupportsToken(tt.list, tt.token); got != tt.want {
			t.Fatalf("SupportsToken(%q,%q) = %v, want %v", tt.list, tt.token, got, tt.want)
		}
	}
}

func TestCompressionCapabilityLists(t *testing.T) {
	for _, algorithm := range []string{
		CompressionAlgorithmZstd,
		CompressionAlgorithmLz4,
		CompressionAlgorithmS2,
		CompressionAlgorithmLzma2,
		CompressionAlgorithmBrotli,
		CompressionAlgorithmKanzi,
	} {
		if !SupportsToken(CompressionAlgorithmList, algorithm) {
			t.Fatalf("CompressionAlgorithmList does not contain %q", algorithm)
		}
		if !IsCompressedAlgorithm(algorithm) {
			t.Fatalf("IsCompressedAlgorithm(%q) = false", algorithm)
		}
	}
	for _, preset := range []string{"fast", "balanced", "better", "best", "hc1", "hc9", "q0", "q5", "q11", "l0", "l3", "l9"} {
		if !SupportsToken(CompressionPresetList, preset) {
			t.Fatalf("CompressionPresetList does not contain %q", preset)
		}
	}
	if IsCompressedAlgorithm(CompressionAlgorithmNone) || IsCompressedAlgorithm("") {
		t.Fatal("none/empty must not select the compressed layer")
	}
}

func TestAuthResponseHeaderRoundTrip(t *testing.T) {
	t.Run("udp disabled and rx auto", func(t *testing.T) {
		h := http.Header{}
		AuthResponseToHeader(h, AuthResponse{UDPEnabled: false, RxAuto: true})

		if got := h.Get(ResponseHeaderUDPEnabled); got != "false" {
			t.Errorf("ResponseHeaderUDPEnabled = %q, want %q", got, "false")
		}
		if got := h.Get(CommonHeaderCCRX); got != "auto" {
			t.Errorf("CommonHeaderCCRX = %q, want %q", got, "auto")
		}
		if got := h.Get("Hysteria-Padding"); got != "" {
			t.Errorf("Hysteria-Padding should not be set, got %q", got)
		}

		resp := AuthResponseFromHeader(h)
		if resp.UDPEnabled {
			t.Error("AuthResponseFromHeader().UDPEnabled = true, want false")
		}
		if !resp.RxAuto {
			t.Error("AuthResponseFromHeader().RxAuto = false, want true")
		}
		if resp.Rx != 0 {
			t.Errorf("AuthResponseFromHeader().Rx = %d, want 0", resp.Rx)
		}
	})

	t.Run("udp disabled and numeric rx", func(t *testing.T) {
		h := http.Header{}
		AuthResponseToHeader(h, AuthResponse{UDPEnabled: false, Rx: 6789})

		if got := h.Get(ResponseHeaderUDPEnabled); got != "false" {
			t.Errorf("ResponseHeaderUDPEnabled = %q, want %q", got, "false")
		}
		if got := h.Get(CommonHeaderCCRX); got != "6789" {
			t.Errorf("CommonHeaderCCRX = %q, want %q", got, "6789")
		}
		if got := h.Get("Hysteria-Padding"); got != "" {
			t.Errorf("Hysteria-Padding should not be set, got %q", got)
		}

		resp := AuthResponseFromHeader(h)
		if resp.UDPEnabled {
			t.Error("AuthResponseFromHeader().UDPEnabled = true, want false")
		}
		if resp.RxAuto {
			t.Error("AuthResponseFromHeader().RxAuto = true, want false")
		}
		if resp.Rx != 6789 {
			t.Errorf("AuthResponseFromHeader().Rx = %d, want %d", resp.Rx, 6789)
		}
	})
}

func TestAuthRequestCompressionMinBytesCapability(t *testing.T) {
	h := http.Header{}
	AuthRequestToHeader(h, AuthRequest{
		Auth:                "secret-token",
		CompressionMinBytes: CompressionMinBytesCapability,
	})
	if got := h.Get(RequestHeaderHCCompressionMinBytes); got != CompressionMinBytesCapability {
		t.Fatalf("%s = %q, want %q", RequestHeaderHCCompressionMinBytes, got, CompressionMinBytesCapability)
	}
	req := AuthRequestFromHeader(h)
	if req.CompressionMinBytes != CompressionMinBytesCapability {
		t.Fatalf("round trip = %q", req.CompressionMinBytes)
	}

	// An older client omits the capability header.
	h = http.Header{}
	AuthRequestToHeader(h, AuthRequest{Auth: "secret-token"})
	if got := h.Get(RequestHeaderHCCompressionMinBytes); got != "" {
		t.Fatalf("absent capability emitted %q", got)
	}
	if req = AuthRequestFromHeader(h); req.CompressionMinBytes != "" {
		t.Fatalf("absent capability decoded as %q", req.CompressionMinBytes)
	}
}

func TestAuthResponseCompressionMinBytes(t *testing.T) {
	for _, value := range []int{0, DefaultCompressionMinBytes, MaxCompressionMinBytes} {
		h := http.Header{}
		AuthResponseToHeader(h, AuthResponse{
			CompressionAlgorithm: "zstd",
			CompressionPreset:    "fast",
			CompressionMinBytes:  intPtr(value),
		})
		if got := h.Get(ResponseHeaderHCCompressionMinBytes); got != strconv.Itoa(value) {
			t.Fatalf("value %d: header = %q", value, got)
		}
		resp := AuthResponseFromHeader(h)
		if resp.CompressionMinBytesInvalid {
			t.Fatalf("value %d decoded as invalid", value)
		}
		if resp.CompressionMinBytes == nil || *resp.CompressionMinBytes != value {
			t.Fatalf("value %d round trip = %v", value, resp.CompressionMinBytes)
		}
	}

	// An older host omits the field: absence is not invalid and means default.
	h := http.Header{}
	AuthResponseToHeader(h, AuthResponse{CompressionAlgorithm: "zstd", CompressionPreset: "fast"})
	if got := h.Get(ResponseHeaderHCCompressionMinBytes); got != "" {
		t.Fatalf("unset min emitted %q", got)
	}
	resp := AuthResponseFromHeader(h)
	if resp.CompressionMinBytesInvalid || resp.CompressionMinBytes != nil {
		t.Fatalf("absent min decoded as invalid=%v value=%v",
			resp.CompressionMinBytesInvalid, resp.CompressionMinBytes)
	}

	// none never carries a threshold, even if a caller sets one.
	h = http.Header{}
	AuthResponseToHeader(h, AuthResponse{
		CompressionAlgorithm: "none",
		CompressionMinBytes:  intPtr(128),
	})
	if got := h.Get(ResponseHeaderHCCompressionMinBytes); got != "" {
		t.Fatalf("none emitted min %q", got)
	}
}

func TestParseCompressionMinBytesRejectsMalformed(t *testing.T) {
	for _, raw := range []string{"", "-1", "+1", " 1", "1 ", "01", "65537", "1.0", "x"} {
		if value, ok := ParseCompressionMinBytes(raw); ok {
			t.Fatalf("ParseCompressionMinBytes(%q) = %d, true", raw, value)
		}
	}
	for raw, want := range map[string]int{"0": 0, "64": 64, "65536": 65536} {
		if value, ok := ParseCompressionMinBytes(raw); !ok || value != want {
			t.Fatalf("ParseCompressionMinBytes(%q) = %d, %v; want %d, true", raw, value, ok, want)
		}
	}
}

func TestAuthResponseRejectsMalformedMinBytes(t *testing.T) {
	h := http.Header{}
	h.Set(ResponseHeaderHCCompression, "zstd")
	h.Set(ResponseHeaderHCCompressionMinBytes, "not-a-number")
	resp := AuthResponseFromHeader(h)
	if !resp.CompressionMinBytesInvalid || resp.CompressionMinBytes != nil {
		t.Fatalf("malformed min decoded as invalid=%v value=%v",
			resp.CompressionMinBytesInvalid, resp.CompressionMinBytes)
	}
}

func intPtr(value int) *int { return &value }

func TestAuthResponseCompressionHeaders(t *testing.T) {
	h := http.Header{}
	AuthResponseToHeader(h, AuthResponse{
		UDPEnabled:           false,
		Rx:                   0,
		CompressionAlgorithm: "zstd",
		CompressionPreset:    "best",
	})
	if got := h.Get(ResponseHeaderHCCompression); got != "zstd" {
		t.Fatalf("%s = %q, want zstd", ResponseHeaderHCCompression, got)
	}
	if got := h.Get(ResponseHeaderHCCompressionPreset); got != "best" {
		t.Fatalf("%s = %q, want best", ResponseHeaderHCCompressionPreset, got)
	}
	resp := AuthResponseFromHeader(h)
	if resp.CompressionAlgorithm != "zstd" || resp.CompressionPreset != "best" {
		t.Fatalf("round trip = %q/%q", resp.CompressionAlgorithm, resp.CompressionPreset)
	}

	// "none" is advertised without a preset.
	h = http.Header{}
	AuthResponseToHeader(h, AuthResponse{CompressionAlgorithm: "none", CompressionPreset: "best"})
	if got := h.Get(ResponseHeaderHCCompression); got != "none" {
		t.Fatalf("%s = %q, want none", ResponseHeaderHCCompression, got)
	}
	if got := h.Get(ResponseHeaderHCCompressionPreset); got != "" {
		t.Fatalf("none must not carry a preset, got %q", got)
	}

	// An older server sends neither header; absence means legacy.
	h = http.Header{}
	AuthResponseToHeader(h, AuthResponse{})
	if got := h.Get(ResponseHeaderHCCompression); got != "" {
		t.Fatalf("empty algorithm emitted a header: %q", got)
	}
	resp = AuthResponseFromHeader(h)
	if resp.CompressionAlgorithm != "" || resp.CompressionPreset != "" {
		t.Fatalf("absent headers decoded as %q/%q", resp.CompressionAlgorithm, resp.CompressionPreset)
	}
}
