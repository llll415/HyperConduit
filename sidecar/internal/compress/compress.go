// Package compress implements the optional HyperConduit per-stream compression
// layer.
//
// The layer is deliberately small and self-contained:
//
//   - One independent framed stream per QUIC stream and per direction.
//   - Every Write becomes one or more bounded frames immediately; there is no
//     cross-write aggregation, no dictionary and no shared encoder state.
//   - A block that does not shrink is sent as a raw frame instead, so the layer
//     never makes incompressible traffic larger than a fixed header.
//   - The decoder enforces hard memory and output bounds before allocating.
//
// Zstd, LZ4, S2, LZMA2, Brotli and Kanzi share the frame envelope and
// negotiation preface. The zstd values keep their original wire
// representation; the other algorithms are additive.
package compress

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	kanzi "github.com/flanglet/kanzi-go/v2"
	"github.com/flanglet/kanzi-go/v2/bitstream"
	kio "github.com/flanglet/kanzi-go/v2/io"
	"github.com/klauspost/compress/s2"
	"github.com/klauspost/compress/zstd"
	brrr "github.com/molecule-man/go-brrr"
	"github.com/pierrec/lz4/v4"
	"github.com/ulikunitz/xz/lzma"
)

const (
	// AlgorithmNone keeps the legacy byte stream with no preface and no frames.
	AlgorithmNone = "none"
	// AlgorithmZstd is the klauspost zstd codec.
	AlgorithmZstd = "zstd"
	// AlgorithmLz4 is the pierrec/lz4 block codec.
	AlgorithmLz4 = "lz4"
	// AlgorithmS2 is the klauspost S2 block codec.
	AlgorithmS2 = "s2"
	// AlgorithmLzma2 is the ulikunitz/xz LZMA2 chunk-sequence codec.
	AlgorithmLzma2 = "lzma2"
	// AlgorithmBrotli is the molecule-man/go-brrr RFC 7932 codec (pure Go).
	AlgorithmBrotli = "brotli"
	// AlgorithmKanzi is the flanglet/kanzi-go block codec (pure Go).
	AlgorithmKanzi = "kanzi"

	// Zstd maps fast/balanced/better/best to the klauspost encoder levels
	// SpeedFastest/SpeedDefault/SpeedBetterCompression/SpeedBestCompression.
	// LZ4 exposes fast plus high-compression levels hc1..hc9. S2 exposes the
	// three distinct klauspost encoders. LZMA2 exposes its two native matchers:
	// fast uses HashTable4 and better uses BinaryTree. Both are honored even
	// though BinaryTree is much slower on 64 KiB blocks, because the host may
	// explicitly choose it. Brotli exposes every real encoder quality q0..q11;
	// q5 is the default because it is the first quality that materially beats
	// zstd on this layer's 64 KiB blocks while staying interactive. Kanzi
	// exposes its ten CLI levels l0..l9; l3 is the default.
	PresetFast     = "fast"
	PresetBalanced = "balanced"
	PresetBetter   = "better"
	PresetBest     = "best"
	PresetHC1      = "hc1"
	PresetHC2      = "hc2"
	PresetHC3      = "hc3"
	PresetHC4      = "hc4"
	PresetHC5      = "hc5"
	PresetHC6      = "hc6"
	PresetHC7      = "hc7"
	PresetHC8      = "hc8"
	PresetHC9      = "hc9"

	PresetQ0  = "q0"
	PresetQ1  = "q1"
	PresetQ2  = "q2"
	PresetQ3  = "q3"
	PresetQ4  = "q4"
	PresetQ5  = "q5"
	PresetQ6  = "q6"
	PresetQ7  = "q7"
	PresetQ8  = "q8"
	PresetQ9  = "q9"
	PresetQ10 = "q10"
	PresetQ11 = "q11"

	// Kanzi exposes the ten CLI levels l0..l9. Each level maps to one fixed
	// transform/entropy pair; l3 is the default.
	PresetL0 = "l0"
	PresetL1 = "l1"
	PresetL2 = "l2"
	PresetL3 = "l3"
	PresetL4 = "l4"
	PresetL5 = "l5"
	PresetL6 = "l6"
	PresetL7 = "l7"
	PresetL8 = "l8"
	PresetL9 = "l9"

	// MaxBlock is the largest uncompressed payload of one frame. It bounds both
	// the encoder input chunk and the decoder output, so per-stream memory stays
	// small and predictable.
	MaxBlock = 64 * 1024

	// DefaultMinBytes is the historical block threshold. Blocks smaller than
	// this value are sent raw instead of being compressed. It is also the value
	// an older peer implies when it does not carry the min-bytes field.
	DefaultMinBytes = 64

	// frameHeaderSize is type(1) + uncompressed length(4) + payload length(4).
	frameHeaderSize = 9

	frameTypeRaw    = 0
	frameTypeZstd   = 1
	frameTypeLz4    = 2
	frameTypeS2     = 3
	frameTypeLzma2  = 4
	frameTypeBrotli = 5
	frameTypeKanzi  = 6

	// maxPayload equals MaxBlock: a compressed block that would be larger than
	// the input is sent raw, so no frame payload can exceed MaxBlock.
	maxPayload = MaxBlock

	// Kanzi frames use one independent headerless stream per block with a fixed
	// block size, one job, no checksum and bitstream version 7. The decoder
	// therefore never trusts a frame-declared block size. kanziOutputLimit
	// leaves room for the copy-block and end-block overhead before the caller
	// decides that a raw frame is smaller; kanziBitstreamBuffer keeps the
	// library's own I/O buffers far below its 256 KiB default.
	kanziBlockSize       = MaxBlock
	kanziBitstreamBuffer = 4096
	kanziOutputLimit     = MaxBlock + 1024

	// Decoder limits. They are intentionally a small multiple of MaxBlock and
	// are enforced by klauspost before any output buffer is allocated.
	maxDecoderMemory = 1 << 20
	maxDecoderWindow = 1 << 20

	// maxRegistryEntries bounds per-endpoint counter storage. Connections are
	// removed on disconnect; this is only a hard stop for abnormal lifetimes.
	maxRegistryEntries = 4096

	// codecWindowSamples bounds the per-connection codec latency ring. It is a
	// near window of the most recent encode/decode operations, not a lifetime
	// average, so a slow startup or a transient stall ages out quickly.
	codecWindowSamples = 128
	// codecMinSamples is the number of samples required before a P95 is
	// reported. Below it the percentile is 0 and telemetry shows "sampling".
	codecMinSamples = 8
)

// Error is a fixed, non-sensitive compression failure. It never wraps
// transport errors, so it is safe to log and to map to a Java error code.
type Error struct {
	Reason string
}

func (e *Error) Error() string {
	if e == nil {
		return "compression error"
	}
	return e.Reason
}

var (
	// ErrMalformedPreface rejects a preface that is not the expected fixed
	// 8-byte client preface.
	ErrMalformedPreface = &Error{Reason: "invalid compression preface"}
	// ErrUnsupported rejects a peer that does not declare the required
	// algorithm or preset.
	ErrUnsupported = &Error{Reason: "compression algorithm not supported"}
	// ErrMismatch rejects a server decision that differs from the value that
	// was received during the authenticated handshake.
	ErrMismatch = &Error{Reason: "compression negotiation mismatch"}
	// ErrFrame rejects a frame with an unknown type or inconsistent lengths.
	ErrFrame = &Error{Reason: "invalid compression frame"}
	// ErrLimit rejects a frame that exceeds the fixed memory/output bounds.
	ErrLimit = &Error{Reason: "compression frame exceeds limit"}
	// ErrDecode rejects a frame that cannot be decoded to its declared size.
	ErrDecode = &Error{Reason: "compression frame decode failed"}
	// ErrInvalidMinBytes rejects a host threshold outside [0, MaxBlock].
	ErrInvalidMinBytes = &Error{Reason: "invalid compression minimum block size"}
)

// Decision is the negotiated algorithm and preset. Preset is empty when the
// algorithm is none.
type Decision struct {
	Algorithm string
	Preset    string
}

// ParseDecision validates a wire/config pair and returns its canonical form.
// An empty algorithm means "not declared" (an older peer) and maps to none.
// An empty preset maps to each algorithm's documented default: zstd balanced,
// lz4/s2/lzma2 fast, brotli q5 and kanzi l3.
func ParseDecision(algorithm, preset string) (Decision, error) {
	switch algorithm {
	case "", AlgorithmNone:
		return Decision{Algorithm: AlgorithmNone}, nil
	case AlgorithmZstd:
		switch preset {
		case "":
			return Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}, nil
		case PresetFast, PresetBalanced, PresetBetter, PresetBest:
			return Decision{Algorithm: AlgorithmZstd, Preset: preset}, nil
		default:
			return Decision{}, &Error{Reason: "invalid compression preset"}
		}
	case AlgorithmLz4:
		switch preset {
		case "", PresetFast:
			return Decision{Algorithm: AlgorithmLz4, Preset: PresetFast}, nil
		case PresetHC1, PresetHC2, PresetHC3, PresetHC4, PresetHC5,
			PresetHC6, PresetHC7, PresetHC8, PresetHC9:
			return Decision{Algorithm: AlgorithmLz4, Preset: preset}, nil
		default:
			return Decision{}, &Error{Reason: "invalid compression preset"}
		}
	case AlgorithmS2:
		switch preset {
		case "", PresetFast:
			return Decision{Algorithm: AlgorithmS2, Preset: PresetFast}, nil
		case PresetBetter, PresetBest:
			return Decision{Algorithm: AlgorithmS2, Preset: preset}, nil
		default:
			return Decision{}, &Error{Reason: "invalid compression preset"}
		}
	case AlgorithmLzma2:
		switch preset {
		case "", PresetFast:
			return Decision{Algorithm: AlgorithmLzma2, Preset: PresetFast}, nil
		case PresetBetter:
			return Decision{Algorithm: AlgorithmLzma2, Preset: PresetBetter}, nil
		default:
			return Decision{}, &Error{Reason: "invalid compression preset"}
		}
	case AlgorithmBrotli:
		switch preset {
		case "":
			return Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ5}, nil
		case PresetQ0, PresetQ1, PresetQ2, PresetQ3, PresetQ4, PresetQ5,
			PresetQ6, PresetQ7, PresetQ8, PresetQ9, PresetQ10, PresetQ11:
			return Decision{Algorithm: AlgorithmBrotli, Preset: preset}, nil
		default:
			return Decision{}, &Error{Reason: "invalid compression preset"}
		}
	case AlgorithmKanzi:
		switch preset {
		case "":
			return Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, nil
		case PresetL0, PresetL1, PresetL2, PresetL3, PresetL4, PresetL5,
			PresetL6, PresetL7, PresetL8, PresetL9:
			return Decision{Algorithm: AlgorithmKanzi, Preset: preset}, nil
		default:
			return Decision{}, &Error{Reason: "invalid compression preset"}
		}
	default:
		return Decision{}, &Error{Reason: "invalid compression algorithm"}
	}
}

// DefaultPreset returns the preset an omitted value maps to. It never invents
// a preset for an unknown or disabled algorithm.
func DefaultPreset(algorithm string) string {
	switch algorithm {
	case AlgorithmZstd:
		return PresetBalanced
	case AlgorithmLz4, AlgorithmS2, AlgorithmLzma2:
		return PresetFast
	case AlgorithmBrotli:
		return PresetQ5
	case AlgorithmKanzi:
		return PresetL3
	default:
		return ""
	}
}

// IsCompressed reports whether algorithm selects a framed compressed stream.
func IsCompressed(algorithm string) bool {
	switch algorithm {
	case AlgorithmZstd, AlgorithmLz4, AlgorithmS2, AlgorithmLzma2, AlgorithmBrotli, AlgorithmKanzi:
		return true
	default:
		return false
	}
}

// Effective reports whether a negotiated decision actually reduces bytes on the
// wire. kanzi level l0 is a pass-through encoder, so a framed kanzi/l0 stream is
// not an effective compression result even though the algorithm is supported.
func Effective(algorithm, preset string) bool {
	if !IsCompressed(algorithm) {
		return false
	}
	return !(algorithm == AlgorithmKanzi && preset == PresetL0)
}

// Supported reports whether this build can encode and decode algorithm.
// The client declares exactly these algorithms to the host.
func Supported(algorithm string) bool {
	return algorithm == AlgorithmNone || IsCompressed(algorithm)
}

// ValidateMinBytes checks a host block threshold. Zero means "do not skip by
// size" and MaxBlock means "only full blocks are worth compressing".
func ValidateMinBytes(minBytes int) error {
	if minBytes < 0 || minBytes > MaxBlock {
		return ErrInvalidMinBytes
	}
	return nil
}

func encoderLevel(preset string) zstd.EncoderLevel {
	switch preset {
	case PresetFast:
		return zstd.SpeedFastest
	case PresetBetter:
		return zstd.SpeedBetterCompression
	case PresetBest:
		return zstd.SpeedBestCompression
	default:
		return zstd.SpeedDefault
	}
}

// brotliQuality maps a preset to the RFC 7932 encoder quality. Every value is
// a real go-brrr level; there is no hidden remapping.
func brotliQuality(preset string) (int, bool) {
	switch preset {
	case PresetQ0:
		return 0, true
	case PresetQ1:
		return 1, true
	case PresetQ2:
		return 2, true
	case PresetQ3:
		return 3, true
	case PresetQ4:
		return 4, true
	case PresetQ5:
		return 5, true
	case PresetQ6:
		return 6, true
	case PresetQ7:
		return 7, true
	case PresetQ8:
		return 8, true
	case PresetQ9:
		return 9, true
	case PresetQ10:
		return 10, true
	case PresetQ11:
		return 11, true
	default:
		return 0, false
	}
}

// kanziPresets maps each l0..l9 preset to the exact transform/entropy pair
// selected by the kanzi CLI for -l 0..9. The wire carries only the level; both
// peers derive the same pair from it. l8 (TPAQ) and l9 (TPAQX) are exposed
// because the host may explicitly choose them, but they allocate tens of MiB of
// scratch per 64 KiB block; l3 remains the default for interactive streams.
var kanziPresets = [...]struct {
	transform string
	entropy   string
}{
	{"NONE", "NONE"},
	{"LZX", "NONE"},
	{"DNA+LZ", "HUFFMAN"},
	{"TEXT+UTF+PACK+MM+LZX", "HUFFMAN"},
	{"TEXT+UTF+EXE+PACK+MM+ROLZ", "NONE"},
	{"TEXT+UTF+BWT+RANK+ZRLT", "ANS0"},
	{"TEXT+UTF+BWT+SRT+ZRLT", "FPAQ"},
	{"LZP+TEXT+UTF+BWT+LZP", "CM"},
	{"EXE+RLT+TEXT+UTF+DNA", "TPAQ"},
	{"EXE+RLT+TEXT+UTF+DNA", "TPAQX"},
}

// kanziCodec returns the transform and entropy pair for a kanzi preset. It
// accepts exactly l0..l9 so an unknown level can never select a different
// codec silently.
func kanziCodec(preset string) (string, string, bool) {
	if len(preset) != 2 || preset[0] != 'l' || preset[1] < '0' || preset[1] > '9' {
		return "", "", false
	}
	entry := kanziPresets[preset[1]-'0']
	return entry.transform, entry.entropy, true
}

func lz4Level(preset string) lz4.CompressionLevel {
	switch preset {
	case PresetHC1:
		return lz4.Level1
	case PresetHC2:
		return lz4.Level2
	case PresetHC3:
		return lz4.Level3
	case PresetHC4:
		return lz4.Level4
	case PresetHC5:
		return lz4.Level5
	case PresetHC6:
		return lz4.Level6
	case PresetHC7:
		return lz4.Level7
	case PresetHC8:
		return lz4.Level8
	case PresetHC9:
		return lz4.Level9
	default:
		return lz4.Fast
	}
}

// ConnStats are the per-connection counters. Directions are local: Tx is what
// this endpoint sent, Rx is what it received. Plaintext is the business byte
// count; framed is what actually crossed the QUIC stream, including frame
// headers and the per-stream negotiation preface.
//
// txCodec and rxCodec are bounded rings of codec-only latency samples shared by
// every stream on the connection. They exclude stream IO, frame headers and
// negotiation, and are updated by the copy goroutines, so each sampler has its
// own mutex.
type ConnStats struct {
	Algorithm string
	Preset    string

	Streams  atomic.Int64
	TxPlain  atomic.Uint64
	TxFramed atomic.Uint64
	RxPlain  atomic.Uint64
	RxFramed atomic.Uint64

	txCodec codecSampler
	rxCodec codecSampler
}

// Snapshot is an immutable copy of one connection's counters.
type Snapshot struct {
	Algorithm        string
	Preset           string
	Streams          int
	TxPlaintextBytes uint64
	TxFramedBytes    uint64
	RxPlaintextBytes uint64
	RxFramedBytes    uint64
	TxCodecP95Nanos  int64
	RxCodecP95Nanos  int64
	TxCodecSamples   int
	RxCodecSamples   int
}

// codecSampler is a fixed-size ring of recent codec durations. It is safe for
// concurrent use because several streams of one connection may encode or
// decode at the same time. Durations are stored in nanoseconds.
type codecSampler struct {
	mu     sync.Mutex
	values [codecWindowSamples]int64
	next   int
	count  int
}

func (s *codecSampler) observe(d time.Duration) {
	nanos := d.Nanoseconds()
	if nanos < 0 {
		nanos = 0
	}
	s.mu.Lock()
	s.values[s.next] = nanos
	s.next = (s.next + 1) % codecWindowSamples
	if s.count < codecWindowSamples {
		s.count++
	}
	s.mu.Unlock()
}

// stats returns the P95 and the number of retained samples. The P95 is 0 until
// codecMinSamples samples exist so the caller can show "sampling". The window
// keeps the most recent codecWindowSamples observations.
func (s *codecSampler) stats() (int64, int) {
	s.mu.Lock()
	count := s.count
	if count == 0 {
		s.mu.Unlock()
		return 0, 0
	}
	values := make([]int64, count)
	copy(values, s.values[:count])
	s.mu.Unlock()
	if count < codecMinSamples {
		return 0, count
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	index := (95*len(values)+99)/100 - 1
	return values[index], count
}

// Registry keeps per-connection counters for one endpoint. It is shared by the
// negotiator (which creates stream counters) and the status snapshot.
type Registry struct {
	mu sync.Mutex
	m  map[uint64]*ConnStats
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{m: make(map[uint64]*ConnStats)}
}

// SetDecision records the connection's negotiated decision. It is called once
// the connection is authenticated (server) or the authenticated handshake has
// been read (client), so telemetry can report the actual result even before the
// first stream exists.
func (r *Registry) SetDecision(id uint64, algorithm, preset string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if stats, ok := r.m[id]; ok {
		stats.Algorithm = algorithm
		stats.Preset = preset
		return
	}
	if len(r.m) >= maxRegistryEntries {
		return
	}
	r.m[id] = &ConnStats{Algorithm: algorithm, Preset: preset}
}

// For returns the counters for a stream on connection id. It never replaces an
// existing decision; a missing entry (for example a test or a connection whose
// decision was not recorded) is created with the given values.
func (r *Registry) For(id uint64, algorithm, preset string) *ConnStats {
	if r == nil {
		return &ConnStats{Algorithm: algorithm, Preset: preset}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if stats, ok := r.m[id]; ok {
		return stats
	}
	if len(r.m) >= maxRegistryEntries {
		// Still count the stream, but do not grow the registry. The snapshot
		// simply omits this connection instead of dropping another one.
		return &ConnStats{Algorithm: algorithm, Preset: preset}
	}
	stats := &ConnStats{Algorithm: algorithm, Preset: preset}
	r.m[id] = stats
	return stats
}

// Remove forgets a closed connection.
func (r *Registry) Remove(id uint64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.m, id)
	r.mu.Unlock()
}

// Snapshot copies every active connection's counters.
func (r *Registry) Snapshot() map[uint64]Snapshot {
	if r == nil {
		return map[uint64]Snapshot{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[uint64]Snapshot, len(r.m))
	for id, stats := range r.m {
		txP95, txSamples := stats.txCodec.stats()
		rxP95, rxSamples := stats.rxCodec.stats()
		out[id] = Snapshot{
			Algorithm:        stats.Algorithm,
			Preset:           stats.Preset,
			Streams:          int(stats.Streams.Load()),
			TxPlaintextBytes: stats.TxPlain.Load(),
			TxFramedBytes:    stats.TxFramed.Load(),
			RxPlaintextBytes: stats.RxPlain.Load(),
			RxFramedBytes:    stats.RxFramed.Load(),
			TxCodecP95Nanos:  txP95,
			RxCodecP95Nanos:  rxP95,
			TxCodecSamples:   txSamples,
			RxCodecSamples:   rxSamples,
		}
	}
	return out
}

// framedConn is one direction-pair of framed traffic over a byte stream.
//
// Read and Write are each used by a single copy goroutine, so the encoder and
// decoder need no locking. Close only closes the underlying stream; the codecs
// are released by the garbage collector, which avoids racing a blocked copy.
type framedConn struct {
	rw        io.ReadWriteCloser
	algorithm string
	preset    string
	level     zstd.EncoderLevel
	minBytes  int
	stats     *ConnStats

	closeOnce sync.Once

	// Read side.
	pending     []byte
	payload     []byte
	decoded     []byte
	lz4Decoded  []byte
	s2Decoded   []byte
	lzmaDecoded []byte
	lzmaVerify  []byte
	dec         *zstd.Decoder

	brotliDecoded []byte
	brotliReader  *brrr.Reader
	brotliSrc     bytes.Reader
	brotliBuf     bytes.Buffer
	brotliWriter  *brrr.Writer

	// Kanzi is stateless across frames: every frame is one independent
	// headerless stream, so no encoder or decoder is retained.
	kanziDecoded []byte
	kanziSrc     bytes.Reader

	// Write side.
	frame    []byte
	enc      *zstd.Encoder
	lz4c     lz4.Compressor
	lz4hc    lz4.CompressorHC
	lz4Out   []byte
	s2Out    []byte
	lzmaBuf  []byte
	kanziBuf []byte
}

func newFramedConn(rw io.ReadWriteCloser, preset string, stats *ConnStats) *framedConn {
	return newFramedConnWithMin(rw, preset, DefaultMinBytes, stats)
}

func newFramedConnWithMin(rw io.ReadWriteCloser, preset string, minBytes int, stats *ConnStats) *framedConn {
	return newFramedConnFor(rw, Decision{Algorithm: AlgorithmZstd, Preset: preset}, minBytes, stats)
}

func newFramedConnFor(rw io.ReadWriteCloser, d Decision, minBytes int, stats *ConnStats) *framedConn {
	if stats != nil {
		stats.Streams.Add(1)
	}
	c := &framedConn{
		rw:        rw,
		algorithm: d.Algorithm,
		preset:    d.Preset,
		level:     encoderLevel(d.Preset),
		minBytes:  minBytes,
		stats:     stats,
	}
	if d.Algorithm == AlgorithmLz4 && d.Preset != PresetFast {
		c.lz4hc.Level = lz4Level(d.Preset)
	}
	return c
}

func (c *framedConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		if c.stats != nil {
			c.stats.Streams.Add(-1)
		}
		err = c.rw.Close()
	})
	return err
}

// Write frames p immediately. Blocks are limited to MaxBlock and are sent raw
// whenever compression does not make them smaller.
func (c *framedConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	written := 0
	for len(p) > 0 {
		n := len(p)
		if n > MaxBlock {
			n = MaxBlock
		}
		frame, plain, err := c.encodeBlock(p[:n])
		if err != nil {
			return written, err
		}
		if err := writeFull(c.rw, frame); err != nil {
			return written, err
		}
		written += plain
		p = p[n:]
		if c.stats != nil {
			c.stats.TxPlain.Add(uint64(plain))
			c.stats.TxFramed.Add(uint64(len(frame)))
		}
	}
	return written, nil
}

// encodeBlock returns one complete frame for block. The returned buffer is
// reused by the next call, so the caller must write it before encoding again.
func (c *framedConn) encodeBlock(block []byte) ([]byte, int, error) {
	var frameType byte = frameTypeRaw
	payload := block
	if c.attemptCompression(len(block)) {
		var start time.Time
		if c.stats != nil {
			start = time.Now()
		}
		compressed, err := c.compress(block)
		if c.stats != nil {
			c.stats.txCodec.observe(time.Since(start))
		}
		if err != nil {
			return nil, 0, err
		}
		if len(compressed) > 0 && len(compressed) < len(block) {
			frameType = c.frameType()
			payload = compressed
		}
	}
	need := frameHeaderSize + len(payload)
	if cap(c.frame) < need {
		c.frame = make([]byte, need)
	}
	frame := c.frame[:need]
	frame[0] = byte(frameType)
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(block)))
	binary.BigEndian.PutUint32(frame[5:9], uint32(len(payload)))
	copy(frame[frameHeaderSize:], payload)
	return frame, len(block), nil
}

// attemptCompression reports whether this block reaches a codec at all. A block
// below the host threshold is skipped by design, and kanzi l0 is NONE|NONE so
// it can only add overhead. Neither is a codec attempt, so neither contributes
// a latency sample.
func (c *framedConn) attemptCompression(size int) bool {
	if c.minBytes > 0 && size < c.minBytes {
		return false
	}
	if !Effective(c.algorithm, c.preset) {
		return false
	}
	return true
}

func (c *framedConn) frameType() byte {
	switch c.algorithm {
	case AlgorithmZstd:
		return frameTypeZstd
	case AlgorithmLz4:
		return frameTypeLz4
	case AlgorithmS2:
		return frameTypeS2
	case AlgorithmLzma2:
		return frameTypeLzma2
	case AlgorithmBrotli:
		return frameTypeBrotli
	case AlgorithmKanzi:
		return frameTypeKanzi
	default:
		return frameTypeRaw
	}
}

func (c *framedConn) compress(block []byte) ([]byte, error) {
	switch c.algorithm {
	case AlgorithmZstd:
		return c.compressZstd(block)
	case AlgorithmLz4:
		return c.compressLz4(block)
	case AlgorithmS2:
		return c.compressS2(block)
	case AlgorithmLzma2:
		return c.compressLzma2(block)
	case AlgorithmBrotli:
		return c.compressBrotli(block)
	case AlgorithmKanzi:
		return c.compressKanzi(block)
	default:
		return nil, &Error{Reason: "unsupported compression algorithm"}
	}
}

// compressBrotli encodes one independent RFC 7932 stream per frame. A reusable
// Writer with LGWin=16 caps the encoder ring buffer at 128 KiB instead of the
// library default 4 MiB window; every frame is at most 64 KiB, so a larger
// window only costs memory. The output buffer is also reused, so a steady
// stream does not allocate a fresh compressed slice per block.
func (c *framedConn) compressBrotli(block []byte) ([]byte, error) {
	quality, ok := brotliQuality(c.preset)
	if !ok {
		return nil, &Error{Reason: "invalid compression preset"}
	}
	if c.brotliWriter == nil {
		w, err := brrr.NewWriterOptions(&c.brotliBuf, quality, brrr.WriterOptions{
			LGWin:    16,
			SizeHint: MaxBlock,
		})
		if err != nil {
			return nil, &Error{Reason: "cannot initialize compression encoder"}
		}
		c.brotliWriter = w
	}
	c.brotliBuf.Reset()
	c.brotliWriter.ResetWithSizeHint(&c.brotliBuf, uint(len(block)))
	if n, err := c.brotliWriter.Write(block); err != nil || n != len(block) {
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	if err := c.brotliWriter.Close(); err != nil {
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	return c.brotliBuf.Bytes(), nil
}

// compressKanzi encodes one independent headerless Kanzi stream per frame.
// The block size is fixed at MaxBlock, jobs is 1, checksum is 0 and the
// bitstream version is 7. A fresh Writer is required per frame because Kanzi
// flushes a partial block and writes the end marker only on Close; the output
// is bounded so an expanding block falls back to a raw frame. The library
// allocates a 256 KiB block buffer per Writer even at a 64 KiB block size, so
// every frame carries that transient scratch allocation; l8/l9 additionally
// allocate tens of MiB inside TPAQ/TPAQX.
func (c *framedConn) compressKanzi(block []byte) ([]byte, error) {
	if c.preset == PresetL0 {
		// l0 is NONE|NONE: the encoder can only emit a copy block with header
		// overhead, so it is never smaller than the input. Skip it and let the
		// caller send a raw frame.
		return nil, nil
	}
	transform, entropy, ok := kanziCodec(c.preset)
	if !ok {
		return nil, &Error{Reason: "invalid compression preset"}
	}
	out := boundedWriter{buf: c.kanziBuf[:0], limit: kanziOutputLimit}
	obs, err := bitstream.NewDefaultOutputBitStream(kanziWriteCloser{&out}, kanziBitstreamBuffer)
	if err != nil {
		return nil, &Error{Reason: "cannot initialize compression encoder"}
	}
	w, err := kio.NewWriterWithCtx2(obs, map[string]any{
		"entropy":    entropy,
		"transform":  transform,
		"blockSize":  uint(kanziBlockSize),
		"jobs":       uint(1),
		"checksum":   uint(0),
		"fileSize":   int64(len(block)),
		"headerless": true,
	})
	if err != nil {
		_ = obs.Close()
		return nil, &Error{Reason: "cannot initialize compression encoder"}
	}
	if _, err := w.Write(block); err != nil {
		_ = w.Close()
		c.kanziBuf = out.buf[:0]
		if out.overflow {
			return nil, nil
		}
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	if err := w.Close(); err != nil {
		c.kanziBuf = out.buf[:0]
		if out.overflow {
			return nil, nil
		}
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	c.kanziBuf = out.buf
	if len(c.kanziBuf) == 0 {
		return nil, nil
	}
	return c.kanziBuf, nil
}

func (c *framedConn) compressZstd(block []byte) ([]byte, error) {
	if c.enc == nil {
		enc, err := zstd.NewWriter(nil,
			zstd.WithEncoderLevel(c.level),
			zstd.WithEncoderConcurrency(1),
			zstd.WithWindowSize(MaxBlock),
			zstd.WithSingleSegment(true),
			zstd.WithLowerEncoderMem(true),
		)
		if err != nil {
			return nil, &Error{Reason: "cannot initialize compression encoder"}
		}
		c.enc = enc
	}
	return c.enc.EncodeAll(block, nil), nil
}

// compressLz4 uses the block API: the frame envelope already carries the
// uncompressed and payload lengths, so no LZ4 frame/checksum header is needed.
// CompressBlock returns zero when the block does not fit in the destination;
// the caller then falls back to a raw frame.
func (c *framedConn) compressLz4(block []byte) ([]byte, error) {
	need := lz4.CompressBlockBound(len(block))
	if cap(c.lz4Out) < need {
		c.lz4Out = make([]byte, need)
	}
	dst := c.lz4Out[:need]
	var (
		n   int
		err error
	)
	if c.lz4hc.Level != lz4.Fast {
		n, err = c.lz4hc.CompressBlock(block, dst)
	} else {
		n, err = c.lz4c.CompressBlock(block, dst)
	}
	if err != nil {
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	if n <= 0 {
		return nil, nil
	}
	return dst[:n], nil
}

// compressS2 uses the three distinct klauspost S2 encoders. The destination is
// pre-sized to MaxEncodedLen so the encoder never allocates per write.
func (c *framedConn) compressS2(block []byte) ([]byte, error) {
	need := s2.MaxEncodedLen(len(block))
	if need < 0 {
		return nil, &Error{Reason: "compression frame exceeds limit"}
	}
	if cap(c.s2Out) < need {
		c.s2Out = make([]byte, need)
	}
	dst := c.s2Out[:need]
	var out []byte
	switch c.preset {
	case PresetBetter:
		out = s2.EncodeBetter(dst, block)
	case PresetBest:
		out = s2.EncodeBest(dst, block)
	default:
		out = s2.Encode(dst, block)
	}
	c.s2Out = out
	return out, nil
}

// compressLzma2 writes one independent LZMA2 chunk sequence per frame. The
// dictionary is fixed at MaxBlock, the lookahead buffer is fixed, and output is
// capped at MaxBlock; anything larger is rejected and sent raw by the caller.
// fast selects the HashTable4 matcher and better selects the library's
// BinaryTree matcher. A writer is created per frame because frames must stay
// independent: reusing encoder state would let a chunk reference bytes from a
// previous frame that the decoder never sees.
//
// The ulikunitz/xz BinaryTree encoder has a data-dependent defect: for some
// inputs it emits a match distance the decoder cannot resolve, producing a
// corrupt LZMA2 chunk sequence. Because a corrupt frame would abort the whole
// stream, every BinaryTree result is decoded and compared before it is used;
// on failure the block is re-encoded with HashTable4. This keeps the wire
// format standard LZMA2, so a peer implementation is unaffected.
func (c *framedConn) compressLzma2(block []byte) ([]byte, error) {
	if c.preset == PresetBetter {
		encoded, err := c.encodeLzma2(block, lzma.BinaryTree)
		if err != nil {
			return nil, err
		}
		if encoded != nil && c.verifyLzma2(encoded, block) {
			return encoded, nil
		}
		return c.encodeLzma2(block, lzma.HashTable4)
	}
	return c.encodeLzma2(block, lzma.HashTable4)
}

// encodeLzma2 runs one matcher over block. A nil result with a nil error means
// the encoder overflowed MaxBlock and the caller should send a raw frame.
func (c *framedConn) encodeLzma2(block []byte, matcher lzma.MatchAlgorithm) ([]byte, error) {
	cfg := lzma.Writer2Config{
		DictCap: MaxBlock,
		BufSize: 4096,
		Matcher: matcher,
	}
	out := boundedWriter{buf: c.lzmaBuf[:0], limit: MaxBlock}
	w, err := cfg.NewWriter2(&out)
	if err != nil {
		return nil, &Error{Reason: "cannot initialize compression encoder"}
	}
	if _, err := w.Write(block); err != nil {
		c.lzmaBuf = out.buf[:0]
		if out.overflow {
			return nil, nil
		}
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	if err := w.Close(); err != nil {
		c.lzmaBuf = out.buf[:0]
		if out.overflow {
			return nil, nil
		}
		return nil, &Error{Reason: "compression frame encode failed"}
	}
	c.lzmaBuf = out.buf
	if len(c.lzmaBuf) == 0 {
		return nil, nil
	}
	return c.lzmaBuf, nil
}

// verifyLzma2 decodes a freshly encoded chunk sequence and compares it with the
// input. It uses a write-side scratch buffer so it never races the read side.
func (c *framedConn) verifyLzma2(payload, block []byte) bool {
	if cap(c.lzmaVerify) < len(block) {
		c.lzmaVerify = make([]byte, len(block))
	}
	dst := c.lzmaVerify[:len(block)]
	if err := readLzma2Exact(payload, dst); err != nil {
		return false
	}
	return bytes.Equal(dst, block)
}

// boundedWriter caps encoder output without growing past limit. It reports
// overflow so the caller can fall back to a raw frame instead of failing the
// stream.
type boundedWriter struct {
	buf      []byte
	limit    int
	overflow bool
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if w.overflow || len(w.buf)+len(p) > w.limit {
		w.overflow = true
		return 0, io.ErrShortWrite
	}
	w.buf = append(w.buf, p...)
	return len(p), nil
}

// Read returns decompressed plaintext. A frame boundary at EOF is a clean EOF;
// a truncated frame is an error.
func (c *framedConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(c.pending) > 0 {
		return c.drain(p), nil
	}
	if err := c.readFrame(); err != nil {
		return 0, err
	}
	return c.drain(p), nil
}

func (c *framedConn) drain(p []byte) int {
	n := copy(p, c.pending)
	c.pending = c.pending[n:]
	return n
}

func (c *framedConn) readFrame() error {
	var header [frameHeaderSize]byte
	if _, err := io.ReadFull(c.rw, header[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return &Error{Reason: "truncated compression frame header"}
		}
		return err
	}
	frameType := header[0]
	uncompressed := binary.BigEndian.Uint32(header[1:5])
	payloadLen := binary.BigEndian.Uint32(header[5:9])
	if uncompressed > MaxBlock {
		return ErrLimit
	}
	if payloadLen > maxPayload {
		return ErrLimit
	}
	if frameType != frameTypeRaw && frameType != frameTypeZstd && frameType != frameTypeLz4 &&
		frameType != frameTypeS2 && frameType != frameTypeLzma2 && frameType != frameTypeBrotli &&
		frameType != frameTypeKanzi {
		return ErrFrame
	}
	if frameType == frameTypeRaw && payloadLen != uncompressed {
		return ErrFrame
	}
	if cap(c.payload) < int(payloadLen) {
		c.payload = make([]byte, payloadLen)
	}
	payload := c.payload[:payloadLen]
	if _, err := io.ReadFull(c.rw, payload); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return &Error{Reason: "truncated compression frame payload"}
		}
		return err
	}
	if c.stats != nil {
		c.stats.RxFramed.Add(uint64(frameHeaderSize) + uint64(payloadLen))
	}
	if frameType == frameTypeRaw {
		c.pending = payload
		if c.stats != nil {
			c.stats.RxPlain.Add(uint64(payloadLen))
		}
		return nil
	}
	var start time.Time
	if c.stats != nil {
		start = time.Now()
	}
	decoded, err := c.decode(frameType, payload, int(uncompressed))
	if c.stats != nil {
		c.stats.rxCodec.observe(time.Since(start))
	}
	if err != nil {
		return err
	}
	if len(decoded) != int(uncompressed) {
		return ErrDecode
	}
	c.pending = decoded
	if c.stats != nil {
		c.stats.RxPlain.Add(uint64(len(decoded)))
	}
	return nil
}

func (c *framedConn) decode(frameType byte, payload []byte, expected int) ([]byte, error) {
	switch frameType {
	case frameTypeZstd:
		return c.decodeZstd(payload)
	case frameTypeLz4:
		return c.decodeLz4(payload, expected)
	case frameTypeS2:
		return c.decodeS2(payload, expected)
	case frameTypeLzma2:
		return c.decodeLzma2(payload, expected)
	case frameTypeBrotli:
		return c.decodeBrotli(payload, expected)
	case frameTypeKanzi:
		return c.decodeKanzi(payload, expected)
	default:
		return nil, ErrFrame
	}
}

func (c *framedConn) decodeZstd(payload []byte) ([]byte, error) {
	if c.dec == nil {
		dec, err := zstd.NewReader(nil,
			zstd.WithDecoderConcurrency(1),
			zstd.WithDecoderLowmem(true),
			zstd.WithDecoderMaxMemory(maxDecoderMemory),
			zstd.WithDecoderMaxWindow(maxDecoderWindow),
		)
		if err != nil {
			return nil, &Error{Reason: "cannot initialize compression decoder"}
		}
		c.dec = dec
	}
	// Reuse the output buffer, but never hand out a slice of a buffer that is
	// still referenced by pending: readFrame is only called when pending is
	// empty.
	out, err := c.dec.DecodeAll(payload, c.decoded[:0])
	if err != nil {
		return nil, ErrDecode
	}
	if len(out) > MaxBlock {
		return nil, ErrLimit
	}
	c.decoded = out
	return out, nil
}

// decodeLz4 decodes one block into a bounded buffer. UncompressBlock trusts the
// caller-provided destination length, so MaxBlock is the hard output bound; the
// declared frame length is checked by readFrame afterwards.
func (c *framedConn) decodeLz4(payload []byte, expected int) ([]byte, error) {
	if expected < 0 || expected > MaxBlock {
		return nil, ErrLimit
	}
	if cap(c.lz4Decoded) < MaxBlock {
		c.lz4Decoded = make([]byte, MaxBlock)
	}
	dst := c.lz4Decoded[:MaxBlock]
	n, err := lz4.UncompressBlock(payload, dst)
	if err != nil {
		return nil, ErrDecode
	}
	if n < 0 || n > MaxBlock {
		return nil, ErrLimit
	}
	if n != expected {
		return nil, ErrDecode
	}
	return dst[:n], nil
}

// decodeS2 validates the block's declared size before Decode can allocate, then
// decodes into a reusable MaxBlock buffer.
func (c *framedConn) decodeS2(payload []byte, expected int) ([]byte, error) {
	if expected < 0 || expected > MaxBlock {
		return nil, ErrLimit
	}
	declared, err := s2.DecodedLen(payload)
	if err != nil {
		return nil, ErrDecode
	}
	if declared < 0 || declared > MaxBlock {
		return nil, ErrLimit
	}
	if declared != expected {
		return nil, ErrDecode
	}
	if cap(c.s2Decoded) < MaxBlock {
		c.s2Decoded = make([]byte, MaxBlock)
	}
	out, err := s2.Decode(c.s2Decoded[:0], payload)
	if err != nil {
		return nil, ErrDecode
	}
	if len(out) != expected || len(out) > MaxBlock {
		return nil, ErrDecode
	}
	c.s2Decoded = out
	return out, nil
}

// decodeLzma2 reads exactly the declared block size from one LZMA2 chunk
// sequence. The dictionary is fixed at MaxBlock and the destination is bounded;
// one extra byte is read to reject a stream that expands beyond the frame.
func (c *framedConn) decodeLzma2(payload []byte, expected int) ([]byte, error) {
	if expected < 0 || expected > MaxBlock {
		return nil, ErrLimit
	}
	if cap(c.lzmaDecoded) < MaxBlock {
		c.lzmaDecoded = make([]byte, MaxBlock)
	}
	dst := c.lzmaDecoded[:expected]
	if err := readLzma2Exact(payload, dst); err != nil {
		return nil, err
	}
	return dst, nil
}

// decodeBrotli decodes one independent RFC 7932 stream into a reusable,
// MaxBlock-sized buffer. The reader is created with MaxDecodedBytes=MaxBlock,
// so a frame whose real expansion exceeds the negotiated block size is rejected
// by go-brrr before its ring buffer grows. ReadFull then enforces the exact
// declared frame length, and the extra read rejects a stream with trailing
// output.
func (c *framedConn) decodeBrotli(payload []byte, expected int) ([]byte, error) {
	if expected < 0 || expected > MaxBlock {
		return nil, ErrLimit
	}
	if expected == 0 {
		return c.brotliDecoded[:0], nil
	}
	if cap(c.brotliDecoded) < MaxBlock {
		c.brotliDecoded = make([]byte, MaxBlock)
	}
	dst := c.brotliDecoded[:expected]
	if c.brotliReader == nil {
		r, err := brrr.NewReaderOptions(nil, brrr.ReaderOptions{MaxDecodedBytes: MaxBlock})
		if err != nil {
			return nil, &Error{Reason: "cannot initialize compression decoder"}
		}
		c.brotliReader = r
	}
	c.brotliSrc.Reset(payload)
	c.brotliReader.Reset(&c.brotliSrc)
	if _, err := io.ReadFull(c.brotliReader, dst); err != nil {
		if errors.Is(err, brrr.ErrDecodedSizeLimit) {
			return nil, ErrLimit
		}
		return nil, ErrDecode
	}
	var extra [1]byte
	if n, err := c.brotliReader.Read(extra[:]); n != 0 || (err != nil && !errors.Is(err, io.EOF)) {
		if errors.Is(err, brrr.ErrDecodedSizeLimit) {
			return nil, ErrLimit
		}
		return nil, ErrDecode
	}
	return dst, nil
}

// decodeKanzi decodes one independent headerless stream into a reusable
// MaxBlock buffer. The decoder is told the exact block size, transform,
// entropy, checksum and bitstream version, so a payload cannot choose a larger
// block and force a larger allocation. The declared frame length is enforced
// by reading exactly expected bytes and rejecting any trailing output.
func (c *framedConn) decodeKanzi(payload []byte, expected int) ([]byte, error) {
	if expected < 0 || expected > MaxBlock {
		return nil, ErrLimit
	}
	transform, entropy, ok := kanziCodec(c.preset)
	if !ok {
		return nil, ErrFrame
	}
	c.kanziSrc.Reset(payload)
	ibs, err := bitstream.NewDefaultInputBitStream(kanziReadCloser{&c.kanziSrc}, kanziBitstreamBuffer)
	if err != nil {
		return nil, &Error{Reason: "cannot initialize compression decoder"}
	}
	r, err := kio.NewReaderWithCtx2(ibs, map[string]any{
		"jobs":       uint(1),
		"transform":  transform,
		"entropy":    entropy,
		"blockSize":  uint(kanziBlockSize),
		"checksum":   uint(0),
		"outputSize": int64(expected),
		"bsVersion":  uint(7),
		"headerless": true,
	})
	if err != nil {
		_ = ibs.Close()
		return nil, &Error{Reason: "cannot initialize compression decoder"}
	}
	defer r.Close()
	if cap(c.kanziDecoded) < MaxBlock {
		c.kanziDecoded = make([]byte, MaxBlock)
	}
	dst := c.kanziDecoded[:expected]
	if expected > 0 {
		if _, err := io.ReadFull(r, dst); err != nil {
			return nil, kanziDecodeError(err)
		}
	}
	var extra [1]byte
	if n, err := r.Read(extra[:]); n != 0 || (err != nil && !errors.Is(err, io.EOF)) {
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, kanziDecodeError(err)
		}
		return nil, ErrDecode
	}
	return dst, nil
}

// kanziDecodeError maps the library's block-size failures to the fixed limit
// error and every other decode failure to the fixed decode error. No library
// detail reaches the caller.
func kanziDecodeError(err error) error {
	var ioErr *kio.IOError
	if errors.As(err, &ioErr) && ioErr.ErrorCode() == kanzi.ERR_BLOCK_SIZE {
		return ErrLimit
	}
	return ErrDecode
}

type kanziWriteCloser struct{ io.Writer }

func (kanziWriteCloser) Close() error { return nil }

type kanziReadCloser struct{ io.Reader }

func (kanziReadCloser) Close() error { return nil }

// readLzma2Exact decodes one chunk sequence into dst, which must have exactly
// the expected uncompressed length. Reading one extra byte rejects a stream
// that expands beyond the declared frame size.
func readLzma2Exact(payload, dst []byte) error {
	r, err := lzma.Reader2Config{DictCap: MaxBlock}.NewReader2(bytes.NewReader(payload))
	if err != nil {
		return ErrDecode
	}
	if _, err := io.ReadFull(r, dst); err != nil {
		return ErrDecode
	}
	var extra [1]byte
	if n, err := r.Read(extra[:]); n != 0 || !errors.Is(err, io.EOF) {
		return ErrDecode
	}
	return nil
}

// writeFull writes all of p, reporting short writes instead of looping forever
// on a writer that accepts nothing.
func writeFull(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if n < 0 || n > len(p) {
			return io.ErrShortWrite
		}
		p = p[n:]
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
