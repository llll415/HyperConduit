package compress

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/observe"
	"github.com/flanglet/kanzi-go/v2/bitstream"
	kio "github.com/flanglet/kanzi-go/v2/io"
	brrr "github.com/molecule-man/go-brrr"
)

// memoryRWC is a single-ended in-memory byte stream: Write appends to buf and
// Read consumes r. It lets a test inspect the exact framed bytes.
type memoryRWC struct {
	buf bytes.Buffer
	r   io.Reader
}

func (m *memoryRWC) Read(p []byte) (int, error) {
	if m.r == nil {
		return 0, io.EOF
	}
	return m.r.Read(p)
}

func (m *memoryRWC) Write(p []byte) (int, error) { return m.buf.Write(p) }
func (m *memoryRWC) Close() error                { return nil }

func compressibleBytes(n int) []byte {
	pattern := []byte("hyperconduit compression frame payload ")
	out := make([]byte, 0, n)
	for len(out) < n {
		out = append(out, pattern...)
	}
	return out[:n]
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return buf
}

// readFrames parses the raw wire bytes into frame type, uncompressed length and
// payload length without decoding them.
func readFrames(t *testing.T, wire []byte) []struct {
	Type         byte
	Uncompressed uint32
	Payload      []byte
} {
	t.Helper()
	var frames []struct {
		Type         byte
		Uncompressed uint32
		Payload      []byte
	}
	for len(wire) > 0 {
		if len(wire) < frameHeaderSize {
			t.Fatalf("truncated frame header: %d bytes left", len(wire))
		}
		uncompressed := binary.BigEndian.Uint32(wire[1:5])
		payloadLen := binary.BigEndian.Uint32(wire[5:9])
		if int(payloadLen) > len(wire)-frameHeaderSize {
			t.Fatalf("truncated frame payload: want %d, have %d", payloadLen, len(wire)-frameHeaderSize)
		}
		frames = append(frames, struct {
			Type         byte
			Uncompressed uint32
			Payload      []byte
		}{wire[0], uncompressed, wire[frameHeaderSize : frameHeaderSize+int(payloadLen)]})
		wire = wire[frameHeaderSize+int(payloadLen):]
	}
	return frames
}

func TestWriteFramesCompressibleAndRaw(t *testing.T) {
	tests := []struct {
		name         string
		data         []byte
		wantType     byte
		wantMaxFrame int
	}{
		{name: "compressible", data: compressibleBytes(40 * 1024), wantType: frameTypeZstd, wantMaxFrame: MaxBlock},
		{name: "random", data: randomBytes(t, 40*1024), wantType: frameTypeRaw, wantMaxFrame: MaxBlock},
		{name: "one byte", data: []byte{0x42}, wantType: frameTypeRaw, wantMaxFrame: 1},
		{name: "empty", data: nil, wantMaxFrame: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sink := &memoryRWC{}
			conn := newFramedConn(sink, PresetBalanced, nil)
			n, err := conn.Write(tc.data)
			if err != nil {
				t.Fatalf("Write: %v", err)
			}
			if n != len(tc.data) {
				t.Fatalf("Write returned %d, want %d", n, len(tc.data))
			}
			frames := readFrames(t, sink.buf.Bytes())
			if len(tc.data) == 0 {
				if len(frames) != 0 {
					t.Fatalf("empty write produced %d frames", len(frames))
				}
				return
			}
			for _, frame := range frames {
				if frame.Type != tc.wantType {
					t.Fatalf("frame type = %d, want %d", frame.Type, tc.wantType)
				}
				if int(frame.Uncompressed) > tc.wantMaxFrame {
					t.Fatalf("frame uncompressed = %d, limit %d", frame.Uncompressed, tc.wantMaxFrame)
				}
				if frame.Type == frameTypeRaw && int(frame.Uncompressed) != len(frame.Payload) {
					t.Fatalf("raw frame lengths differ: %d/%d", frame.Uncompressed, len(frame.Payload))
				}
				if frame.Type == frameTypeZstd && len(frame.Payload) >= int(frame.Uncompressed) {
					t.Fatalf("compressed frame is not smaller: %d/%d", len(frame.Payload), frame.Uncompressed)
				}
			}
		})
	}
}

func TestWriteSplitsLargeWritesAtBlockBoundary(t *testing.T) {
	data := compressibleBytes(2*MaxBlock + 123)
	sink := &memoryRWC{}
	conn := newFramedConn(sink, PresetFast, nil)
	if _, err := conn.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	frames := readFrames(t, sink.buf.Bytes())
	if len(frames) != 3 {
		t.Fatalf("got %d frames, want 3", len(frames))
	}
	total := 0
	for _, frame := range frames {
		total += int(frame.Uncompressed)
		if int(frame.Uncompressed) > MaxBlock {
			t.Fatalf("frame exceeds MaxBlock: %d", frame.Uncompressed)
		}
	}
	if total != len(data) {
		t.Fatalf("frames cover %d bytes, want %d", total, len(data))
	}
}

func TestWriteHonorsMinBytes(t *testing.T) {
	// 100 compressible bytes are smaller as zstd, so the default threshold
	// compresses them and a higher threshold must keep them raw.
	data := compressibleBytes(100)
	for _, tc := range []struct {
		name     string
		minBytes int
		wantType byte
	}{
		{name: "default", minBytes: DefaultMinBytes, wantType: frameTypeZstd},
		{name: "zero", minBytes: 0, wantType: frameTypeZstd},
		{name: "above block", minBytes: 128, wantType: frameTypeRaw},
		{name: "max block", minBytes: MaxBlock, wantType: frameTypeRaw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &memoryRWC{}
			conn := newFramedConnWithMin(sink, PresetBalanced, tc.minBytes, nil)
			if _, err := conn.Write(data); err != nil {
				t.Fatalf("Write: %v", err)
			}
			frames := readFrames(t, sink.buf.Bytes())
			if len(frames) != 1 {
				t.Fatalf("got %d frames, want 1", len(frames))
			}
			if frames[0].Type != tc.wantType {
				t.Fatalf("frame type = %d, want %d", frames[0].Type, tc.wantType)
			}
		})
	}
}

func TestValidateMinBytes(t *testing.T) {
	for _, value := range []int{0, DefaultMinBytes, MaxBlock} {
		if err := ValidateMinBytes(value); err != nil {
			t.Fatalf("ValidateMinBytes(%d) = %v", value, err)
		}
	}
	for _, value := range []int{-1, MaxBlock + 1} {
		if err := ValidateMinBytes(value); !errors.Is(err, ErrInvalidMinBytes) {
			t.Fatalf("ValidateMinBytes(%d) = %v, want ErrInvalidMinBytes", value, err)
		}
	}
}

func TestClientSetMinBytes(t *testing.T) {
	client := NewClient(NewRegistry())
	if got := client.MinBytes(); got != DefaultMinBytes {
		t.Fatalf("default MinBytes = %d, want %d", got, DefaultMinBytes)
	}
	if err := client.SetMinBytes(0); err != nil {
		t.Fatalf("SetMinBytes(0): %v", err)
	}
	if got := client.MinBytes(); got != 0 {
		t.Fatalf("MinBytes = %d, want 0", got)
	}
	if err := client.SetMinBytes(MaxBlock + 1); !errors.Is(err, ErrInvalidMinBytes) {
		t.Fatalf("SetMinBytes(too high) = %v, want ErrInvalidMinBytes", err)
	}
}

func TestNegotiatedRoundTripUsesHostMinBytes(t *testing.T) {
	// The host threshold applies to the client's encoder too: a 100-byte
	// compressible payload is raw when the host asks for 128.
	clientSide, serverSide := net.Pipe()
	decision := Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}
	serverNegotiator := NewServerWithMinBytes(NewRegistry(), decision, 128, 0)
	clientNegotiator := NewClient(NewRegistry())
	if err := clientNegotiator.SetDecision(decision); err != nil {
		t.Fatalf("SetDecision: %v", err)
	}
	if err := clientNegotiator.SetMinBytes(128); err != nil {
		t.Fatalf("SetMinBytes: %v", err)
	}
	type result struct {
		conn io.ReadWriteCloser
		err  error
	}
	serverDone := make(chan result, 1)
	go func() {
		conn, err := serverNegotiator.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1})
		serverDone <- result{conn, err}
	}()
	clientConn, err := clientNegotiator.Wrap(context.Background(), clientSide, observe.StreamContext{ConnectionID: 1})
	if err != nil {
		t.Fatalf("client Wrap: %v", err)
	}
	serverConn := <-serverDone
	if serverConn.err != nil {
		t.Fatalf("server Wrap: %v", serverConn.err)
	}
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.conn.Close()
	})
	assertTransfer(t, clientConn, serverConn.conn, compressibleBytes(100))
}

func TestReadRejectsOversizedAndMalformedFrames(t *testing.T) {
	header := func(frameType byte, uncompressed, payload uint32) []byte {
		var buf [frameHeaderSize]byte
		buf[0] = frameType
		binary.BigEndian.PutUint32(buf[1:5], uncompressed)
		binary.BigEndian.PutUint32(buf[5:9], payload)
		return buf[:]
	}
	tests := []struct {
		name string
		wire []byte
		want error
	}{
		{name: "uncompressed over limit", wire: header(frameTypeRaw, MaxBlock+1, 1), want: ErrLimit},
		{name: "payload over limit", wire: header(frameTypeRaw, 1, maxPayload+1), want: ErrLimit},
		{name: "unknown type", wire: header(9, 1, 1), want: ErrFrame},
		{name: "raw length mismatch", wire: header(frameTypeRaw, 4, 2), want: ErrFrame},
		{name: "truncated payload", wire: append(header(frameTypeRaw, 4, 4), 1, 2), want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conn := newFramedConn(&memoryRWC{r: bytes.NewReader(tc.wire)}, PresetFast, nil)
			buf := make([]byte, MaxBlock)
			_, err := conn.Read(buf)
			if err == nil {
				t.Fatal("Read unexpectedly succeeded")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("Read error = %v, want %v", err, tc.want)
			}
			var compressErr *Error
			if !errors.As(err, &compressErr) {
				t.Fatalf("Read error %v is not a *compress.Error", err)
			}
		})
	}
}

func TestReadTruncatedHeaderAndCleanEOF(t *testing.T) {
	conn := newFramedConn(&memoryRWC{r: bytes.NewReader(nil)}, PresetFast, nil)
	buf := make([]byte, 16)
	if _, err := conn.Read(buf); !errors.Is(err, io.EOF) {
		t.Fatalf("clean EOF = %v, want io.EOF", err)
	}

	conn = newFramedConn(&memoryRWC{r: bytes.NewReader([]byte{frameTypeRaw, 0, 0})}, PresetFast, nil)
	if _, err := conn.Read(buf); err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("truncated header = %v, want a non-EOF error", err)
	}
}

func TestReadRejectsCorruptZstdPayload(t *testing.T) {
	sink := &memoryRWC{}
	writer := newFramedConn(sink, PresetBalanced, nil)
	data := compressibleBytes(8 * 1024)
	if _, err := writer.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	wire := append([]byte(nil), sink.buf.Bytes()...)
	if wire[0] != frameTypeZstd {
		t.Fatalf("test payload was not compressed (type %d)", wire[0])
	}
	// Flip a payload byte; the zstd frame checksum must reject it.
	wire[frameHeaderSize+10] ^= 0xff
	reader := newFramedConn(&memoryRWC{r: bytes.NewReader(wire)}, PresetBalanced, nil)
	buf := make([]byte, len(data))
	if _, err := io.ReadFull(reader, buf); !errors.Is(err, ErrDecode) {
		t.Fatalf("corrupt frame error = %v, want ErrDecode", err)
	}
}

func TestReadRejectsDecodedSizeMismatch(t *testing.T) {
	enc, err := newFramedConn(&memoryRWC{}, PresetFast, nil).compress([]byte("0123456789"))
	if err != nil {
		t.Fatalf("compress: %v", err)
	}
	var header [frameHeaderSize]byte
	header[0] = frameTypeZstd
	binary.BigEndian.PutUint32(header[1:5], 20) // lie about the output size
	binary.BigEndian.PutUint32(header[5:9], uint32(len(enc)))
	wire := append(header[:], enc...)

	reader := newFramedConn(&memoryRWC{r: bytes.NewReader(wire)}, PresetFast, nil)
	if _, err := io.ReadFull(reader, make([]byte, 20)); !errors.Is(err, ErrDecode) {
		t.Fatalf("size mismatch error = %v, want ErrDecode", err)
	}
}

// TestBrotliDecodeRejectsExpansionBeyondBlock covers the decoder-side bomb
// guard: the frame header still caps the declared size at MaxBlock, and
// go-brrr is additionally constructed with MaxDecodedBytes=MaxBlock so a
// stream that really expands past the negotiated block is rejected before its
// ring buffer grows. The reusable output buffer is exactly MaxBlock.
func TestBrotliDecodeRejectsExpansionBeyondBlock(t *testing.T) {
	bomb, err := brrr.Compress(bytes.Repeat([]byte("a"), 2*MaxBlock), 1)
	if err != nil {
		t.Fatalf("compress bomb: %v", err)
	}
	var header [frameHeaderSize]byte
	header[0] = frameTypeBrotli
	binary.BigEndian.PutUint32(header[1:5], MaxBlock)
	binary.BigEndian.PutUint32(header[5:9], uint32(len(bomb)))
	wire := append(header[:], bomb...)

	reader := newFramedConnFor(&memoryRWC{r: bytes.NewReader(wire)},
		Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ1}, 0, nil)
	buf := make([]byte, MaxBlock)
	if _, err := io.ReadFull(reader, buf); !errors.Is(err, ErrLimit) {
		t.Fatalf("bomb error = %v, want ErrLimit", err)
	}
	if cap(reader.brotliDecoded) != MaxBlock {
		t.Fatalf("brotli decode buffer capacity = %d, want %d", cap(reader.brotliDecoded), MaxBlock)
	}
}

// wrapPair connects a client and server negotiator over an in-memory pipe and
// returns both wrapped ends.
func wrapPair(t *testing.T, decision Decision) (client, server io.ReadWriteCloser) {
	t.Helper()
	clientSide, serverSide := net.Pipe()
	serverNegotiator := NewServer(NewRegistry(), decision, 0)
	clientNegotiator := NewClient(NewRegistry())
	if err := clientNegotiator.SetDecision(decision); err != nil {
		t.Fatalf("SetDecision: %v", err)
	}
	type result struct {
		conn io.ReadWriteCloser
		err  error
	}
	serverDone := make(chan result, 1)
	go func() {
		conn, err := serverNegotiator.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1})
		serverDone <- result{conn, err}
	}()
	clientConn, err := clientNegotiator.Wrap(context.Background(), clientSide, observe.StreamContext{ConnectionID: 1})
	if err != nil {
		t.Fatalf("client Wrap: %v", err)
	}
	got := <-serverDone
	if got.err != nil {
		t.Fatalf("server Wrap: %v", got.err)
	}
	if got.conn == nil {
		t.Fatal("server returned a nil wrapper")
	}
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = got.conn.Close()
	})
	return clientConn, got.conn
}

func TestNegotiatedRoundTripBothDirections(t *testing.T) {
	payloads := map[string][]byte{
		"compressible": compressibleBytes(300 * 1024),
		"random":       randomBytes(t, 150*1024),
		"small":        []byte("hello minecraft"),
	}
	for name, payload := range payloads {
		t.Run(name, func(t *testing.T) {
			client, server := wrapPair(t, Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced})
			assertTransfer(t, client, server, payload)

			reverseClient, reverseServer := wrapPair(t, Decision{Algorithm: AlgorithmZstd, Preset: PresetBest})
			assertTransfer(t, reverseServer, reverseClient, payload)
		})
	}
}

func assertTransfer(t *testing.T, writer, reader io.ReadWriteCloser, payload []byte) {
	t.Helper()
	type readResult struct {
		data []byte
		err  error
	}
	done := make(chan readResult, 1)
	go func() {
		data, err := io.ReadAll(reader)
		// Close the read side so a decode error cannot leave the writer
		// blocked on the in-memory pipe forever.
		_ = reader.Close()
		done <- readResult{data, err}
	}()
	if _, err := writer.Write(payload); err != nil {
		got := <-done
		if got.err != nil {
			t.Fatalf("read: %v (write error: %v)", got.err, err)
		}
		t.Fatalf("write: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	got := <-done
	if got.err != nil {
		t.Fatalf("read: %v", got.err)
	}
	if !bytes.Equal(got.data, payload) {
		t.Fatalf("round trip mismatch: got %d bytes, want %d", len(got.data), len(payload))
	}
}

func TestNoneDecisionReturnsNoWrapper(t *testing.T) {
	reg := NewRegistry()
	client := NewClient(reg)
	if err := client.SetDecision(Decision{Algorithm: AlgorithmNone}); err != nil {
		t.Fatalf("SetDecision: %v", err)
	}
	server := NewServer(reg, Decision{Algorithm: AlgorithmNone}, 0)
	clientSide, serverSide := net.Pipe()
	defer clientSide.Close()
	defer serverSide.Close()
	if got, err := client.Wrap(context.Background(), clientSide, observe.StreamContext{ConnectionID: 1}); got != nil || err != nil {
		t.Fatalf("client none Wrap = %v, %v; want nil, nil", got, err)
	}
	if got, err := server.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1}); got != nil || err != nil {
		t.Fatalf("server none Wrap = %v, %v; want nil, nil", got, err)
	}
}

func TestServerRejectsUnsupportedDeclaration(t *testing.T) {
	serverSide, clientSide := net.Pipe()
	negotiator := NewServer(NewRegistry(), Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}, 0)
	done := make(chan error, 1)
	go func() {
		_, err := negotiator.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1})
		done <- err
	}()
	// Declare none only: a peer that cannot decode zstd.
	preface := []byte{clientPrefaceMagic[0], clientPrefaceMagic[1], clientPrefaceMagic[2], clientPrefaceMagic[3], prefaceVersion, algNoneBit, 0x07, 0}
	if _, err := clientSide.Write(preface); err != nil {
		t.Fatalf("write preface: %v", err)
	}
	var response [prefaceSize]byte
	if _, err := io.ReadFull(clientSide, response[:]); err != nil {
		t.Fatalf("read response: %v", err)
	}
	if string(response[0:4]) != serverPrefaceMagic || response[5] != statusUnsupportedAlgorithm {
		t.Fatalf("unexpected response: %v", response)
	}
	if err := <-done; !errors.Is(err, ErrUnsupported) {
		t.Fatalf("server error = %v, want ErrUnsupported", err)
	}
}

func TestServerRejectsWrongAlgorithmOrPreset(t *testing.T) {
	cases := []struct {
		name      string
		decision  Decision
		algorithm byte
		preset    byte
	}{
		{"lz4 host, zstd client", Decision{Algorithm: AlgorithmLz4, Preset: PresetFast}, algNoneBit | algZstdBit, presetFastBit | presetBalancedBit | presetBestBit},
		{"s2 host, fast client", Decision{Algorithm: AlgorithmS2, Preset: PresetBest}, algS2Bit, presetID(PresetFast)},
		{"lz4 hc9 host, hc1 client", Decision{Algorithm: AlgorithmLz4, Preset: PresetHC9}, algLz4Bit, presetID(PresetHC1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serverSide, clientSide := net.Pipe()
			negotiator := NewServer(NewRegistry(), tc.decision, 0)
			done := make(chan error, 1)
			go func() {
				_, err := negotiator.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1})
				done <- err
			}()
			preface := []byte{
				clientPrefaceMagic[0], clientPrefaceMagic[1], clientPrefaceMagic[2], clientPrefaceMagic[3],
				prefaceVersion, tc.algorithm, tc.preset, 0,
			}
			if _, err := clientSide.Write(preface); err != nil {
				t.Fatalf("write preface: %v", err)
			}
			var response [prefaceSize]byte
			if _, err := io.ReadFull(clientSide, response[:]); err != nil {
				t.Fatalf("read response: %v", err)
			}
			if string(response[0:4]) != serverPrefaceMagic || response[5] != statusUnsupportedAlgorithm {
				t.Fatalf("unexpected response: %v", response)
			}
			if err := <-done; !errors.Is(err, ErrUnsupported) {
				t.Fatalf("server error = %v, want ErrUnsupported", err)
			}
		})
	}
}

func TestServerRejectsMalformedPrefaceWithoutResponse(t *testing.T) {
	serverSide, clientSide := net.Pipe()
	negotiator := NewServer(NewRegistry(), Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}, 0)
	done := make(chan error, 1)
	go func() {
		_, err := negotiator.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1})
		done <- err
	}()
	// Plaintext from an older client: it must not look like a preface, and the
	// server must not write a preface frame the old client would misparse.
	// net.Pipe is unbuffered, so write exactly the eight bytes the server reads.
	if _, err := clientSide.Write([]byte("GET / HT")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := <-done; !errors.Is(err, ErrMalformedPreface) {
		t.Fatalf("server error = %v, want ErrMalformedPreface", err)
	}
	_ = clientSide.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	buf := make([]byte, 8)
	if n, _ := clientSide.Read(buf); n != 0 {
		t.Fatalf("server wrote %d bytes after a malformed preface", n)
	}
}

func TestServerRejectsLegacyPeerAfterPrefaceTimeout(t *testing.T) {
	serverSide, clientSide := net.Pipe()
	defer clientSide.Close()
	negotiator := NewServer(NewRegistry(), Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}, 50*time.Millisecond)
	done := make(chan error, 1)
	go func() {
		_, err := negotiator.Wrap(context.Background(), serverSide, observe.StreamContext{ConnectionID: 1})
		done <- err
	}()
	// A legacy peer sends the TCP request and then waits for the response, so
	// nothing is written here. The preface deadline must reject it.
	select {
	case err := <-done:
		if !errors.Is(err, ErrMalformedPreface) {
			t.Fatalf("server error = %v, want ErrMalformedPreface", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not reject a legacy peer")
	}
}

func TestClientSetDecisionRejectsUnsupported(t *testing.T) {
	client := NewClient(NewRegistry())
	if err := client.SetDecision(Decision{Algorithm: "openzl"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("SetDecision(openzl) = %v, want ErrUnsupported", err)
	}
	if err := client.SetDecision(Decision{Algorithm: AlgorithmZstd, Preset: ""}); err == nil {
		t.Fatal("SetDecision accepted an empty zstd preset")
	}
	if err := client.SetDecision(Decision{Algorithm: AlgorithmLz4, Preset: ""}); err == nil {
		t.Fatal("SetDecision accepted an empty lz4 preset")
	}
	if err := client.SetDecision(Decision{Algorithm: AlgorithmLz4, Preset: PresetHC9}); err != nil {
		t.Fatalf("SetDecision(lz4/hc9) = %v", err)
	}
	if err := client.SetDecision(Decision{Algorithm: AlgorithmZstd, Preset: PresetBest}); err != nil {
		t.Fatalf("SetDecision(zstd/best) = %v", err)
	}
	if got := client.Decision(); got.Algorithm != AlgorithmZstd || got.Preset != PresetBest {
		t.Fatalf("Decision = %+v", got)
	}
}

func TestClientRejectsMismatchedServerDecision(t *testing.T) {
	clientSide, serverSide := net.Pipe()
	defer clientSide.Close()
	defer serverSide.Close()
	negotiator := NewClient(NewRegistry())
	if err := negotiator.SetDecision(Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		// Consume the client preface, then answer with a different preset.
		var preface [prefaceSize]byte
		if _, err := io.ReadFull(serverSide, preface[:]); err != nil {
			done <- err
			return
		}
		if err := writeResponse(serverSide, statusOK, Decision{Algorithm: AlgorithmZstd, Preset: PresetBest}); err != nil {
			done <- err
			return
		}
		done <- nil
	}()
	_, err := negotiator.Wrap(context.Background(), clientSide, observe.StreamContext{ConnectionID: 1})
	if !errors.Is(err, ErrMismatch) {
		t.Fatalf("Wrap error = %v, want ErrMismatch", err)
	}
	<-done
}

func TestWriteFramesUseAlgorithmFrameType(t *testing.T) {
	decisions := []Decision{
		{Algorithm: AlgorithmZstd, Preset: PresetFast},
		{Algorithm: AlgorithmZstd, Preset: PresetBalanced},
		{Algorithm: AlgorithmZstd, Preset: PresetBetter},
		{Algorithm: AlgorithmZstd, Preset: PresetBest},
		{Algorithm: AlgorithmLz4, Preset: PresetFast},
		{Algorithm: AlgorithmLz4, Preset: PresetHC1},
		{Algorithm: AlgorithmLz4, Preset: PresetHC9},
		{Algorithm: AlgorithmS2, Preset: PresetFast},
		{Algorithm: AlgorithmS2, Preset: PresetBetter},
		{Algorithm: AlgorithmS2, Preset: PresetBest},
		{Algorithm: AlgorithmLzma2, Preset: PresetFast},
		{Algorithm: AlgorithmLzma2, Preset: PresetBetter},
		{Algorithm: AlgorithmBrotli, Preset: PresetQ0},
		{Algorithm: AlgorithmBrotli, Preset: PresetQ5},
		{Algorithm: AlgorithmBrotli, Preset: PresetQ11},
		{Algorithm: AlgorithmKanzi, Preset: PresetL1},
		{Algorithm: AlgorithmKanzi, Preset: PresetL2},
		{Algorithm: AlgorithmKanzi, Preset: PresetL3},
		{Algorithm: AlgorithmKanzi, Preset: PresetL4},
		{Algorithm: AlgorithmKanzi, Preset: PresetL5},
		{Algorithm: AlgorithmKanzi, Preset: PresetL6},
		{Algorithm: AlgorithmKanzi, Preset: PresetL7},
		{Algorithm: AlgorithmKanzi, Preset: PresetL8},
		{Algorithm: AlgorithmKanzi, Preset: PresetL9},
	}
	wantType := map[string]byte{
		AlgorithmZstd:   frameTypeZstd,
		AlgorithmLz4:    frameTypeLz4,
		AlgorithmS2:     frameTypeS2,
		AlgorithmLzma2:  frameTypeLzma2,
		AlgorithmBrotli: frameTypeBrotli,
		AlgorithmKanzi:  frameTypeKanzi,
	}
	for _, d := range decisions {
		t.Run(d.Algorithm+"/"+d.Preset, func(t *testing.T) {
			sink := &memoryRWC{}
			conn := newFramedConnFor(sink, d, DefaultMinBytes, nil)
			if _, err := conn.Write(compressibleBytes(40 * 1024)); err != nil {
				t.Fatalf("Write compressible: %v", err)
			}
			frames := readFrames(t, sink.buf.Bytes())
			if len(frames) == 0 || frames[0].Type != wantType[d.Algorithm] {
				t.Fatalf("compressible frame type = %v, want %d", frames, wantType[d.Algorithm])
			}
			for _, frame := range frames {
				if frame.Type != wantType[d.Algorithm] {
					t.Fatalf("mixed frame types: %v", frames)
				}
				if len(frame.Payload) >= int(frame.Uncompressed) {
					t.Fatalf("compressed frame is not smaller: %d/%d", len(frame.Payload), frame.Uncompressed)
				}
			}

			randomSink := &memoryRWC{}
			randomConn := newFramedConnFor(randomSink, d, DefaultMinBytes, nil)
			if _, err := randomConn.Write(randomBytes(t, 40*1024)); err != nil {
				t.Fatalf("Write random: %v", err)
			}
			for _, frame := range readFrames(t, randomSink.buf.Bytes()) {
				if frame.Type != frameTypeRaw {
					t.Fatalf("incompressible frame type = %d, want raw", frame.Type)
				}
			}
		})
	}
}

func TestPrefaceKeepsZstdWireAndAddsAlgorithmIDs(t *testing.T) {
	// The original zstd preface bytes must stay identical for fast/balanced/best.
	for _, preset := range []string{PresetFast, PresetBalanced, PresetBest} {
		var buf bytes.Buffer
		if err := writePreface(&buf, Decision{Algorithm: AlgorithmZstd, Preset: preset}); err != nil {
			t.Fatalf("writePreface: %v", err)
		}
		if got := buf.Bytes(); len(got) != prefaceSize || got[5] != algNoneBit|algZstdBit || got[6] != presetFastBit|presetBalancedBit|presetBestBit {
			t.Fatalf("zstd/%s preface = %v, want original zstd bytes", preset, got)
		}
	}

	cases := []struct {
		decision Decision
		algBit   byte
		preset   byte
	}{
		{Decision{Algorithm: AlgorithmZstd, Preset: PresetBetter}, algNoneBit | algZstdBit, byte(supportedPresets)},
		{Decision{Algorithm: AlgorithmLz4, Preset: PresetFast}, algLz4Bit, wirePresetFast},
		{Decision{Algorithm: AlgorithmLz4, Preset: PresetHC9}, algLz4Bit, wirePresetHC9},
		{Decision{Algorithm: AlgorithmS2, Preset: PresetBest}, algS2Bit, wirePresetBest},
		{Decision{Algorithm: AlgorithmLzma2, Preset: PresetFast}, algLzma2Bit, wirePresetFast},
		{Decision{Algorithm: AlgorithmLzma2, Preset: PresetBetter}, algLzma2Bit, wirePresetBetter},
		{Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ0}, algBrotliBit, wirePresetQ0},
		{Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ5}, algBrotliBit, wirePresetQ5},
		{Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ11}, algBrotliBit, wirePresetQ11},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL0}, algKanziBit, wirePresetL0},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL1}, algKanziBit, wirePresetL1},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL2}, algKanziBit, wirePresetL2},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, algKanziBit, wirePresetL3},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL4}, algKanziBit, wirePresetL4},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL5}, algKanziBit, wirePresetL5},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL6}, algKanziBit, wirePresetL6},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL7}, algKanziBit, wirePresetL7},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL8}, algKanziBit, wirePresetL8},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL9}, algKanziBit, wirePresetL9},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		if err := writePreface(&buf, tc.decision); err != nil {
			t.Fatalf("writePreface: %v", err)
		}
		got := buf.Bytes()
		if got[5] != tc.algBit || got[6] != tc.preset {
			t.Fatalf("%s/%s preface bits = %#x/%#x, want %#x/%#x",
				tc.decision.Algorithm, tc.decision.Preset, got[5], got[6], tc.algBit, tc.preset)
		}
	}
}

func TestNegotiatedRoundTripAllAlgorithms(t *testing.T) {
	decisions := []struct {
		decision Decision
		payload  int
	}{
		{Decision{Algorithm: AlgorithmZstd, Preset: PresetBetter}, 300 * 1024},
		{Decision{Algorithm: AlgorithmLz4, Preset: PresetFast}, 300 * 1024},
		{Decision{Algorithm: AlgorithmLz4, Preset: PresetHC9}, 300 * 1024},
		{Decision{Algorithm: AlgorithmS2, Preset: PresetFast}, 300 * 1024},
		{Decision{Algorithm: AlgorithmS2, Preset: PresetBetter}, 300 * 1024},
		{Decision{Algorithm: AlgorithmS2, Preset: PresetBest}, 300 * 1024},
		{Decision{Algorithm: AlgorithmLzma2, Preset: PresetFast}, 300 * 1024},
		// BinaryTree is much slower per block, so this case uses two blocks
		// (one partial) instead of five to keep the suite fast while still
		// exercising frame boundaries.
		{Decision{Algorithm: AlgorithmLzma2, Preset: PresetBetter}, 80 * 1024},
		{Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ0}, 300 * 1024},
		{Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ5}, 300 * 1024},
		// q11 is intentionally much slower; exercise two blocks only.
		{Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ11}, 80 * 1024},
		// Kanzi l0 is a framed no-op (raw fallback), l1..l9 compress. Two
		// blocks keep the slower high levels fast while crossing a frame
		// boundary.
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL0}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL1}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL2}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL4}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL5}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL6}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL7}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL8}, 128 * 1024},
		{Decision{Algorithm: AlgorithmKanzi, Preset: PresetL9}, 128 * 1024},
	}
	for _, tc := range decisions {
		d := tc.decision
		t.Run(d.Algorithm+"/"+d.Preset, func(t *testing.T) {
			client, server := wrapPair(t, d)
			assertTransfer(t, client, server, compressibleBytes(tc.payload))
		})
	}
}

// TestLzma2BetterSurvivesBinaryTreeDefect covers the upstream ulikunitz/xz
// BinaryTree encoder defect: for some inputs (for example a block that begins
// with 0x00) it emits an LZMA2 chunk sequence that no decoder can read. The
// preset must still deliver a decodable frame, falling back to HashTable4 for
// that block.
func TestLzma2BetterSurvivesBinaryTreeDefect(t *testing.T) {
	for _, size := range []int{1024, 32 * 1024, 64 * 1024} {
		t.Run(fmt.Sprintf("%d", size), func(t *testing.T) {
			block := make([]byte, size)
			for i := range block {
				block[i] = byte(i % 251) // first byte is 0x00
			}
			conn := newFramedConnFor(&memoryRWC{}, Decision{Algorithm: AlgorithmLzma2, Preset: PresetBetter}, 0, nil)
			frame, plain, err := conn.encodeBlock(block)
			if err != nil {
				t.Fatalf("encodeBlock: %v", err)
			}
			if plain != size {
				t.Fatalf("plain = %d, want %d", plain, size)
			}
			if frame[0] != frameTypeLzma2 {
				t.Fatalf("frame type = %d, want lzma2 (fallback should still compress)", frame[0])
			}
			payload := frame[frameHeaderSize:]
			decoded, err := conn.decodeLzma2(payload, size)
			if err != nil {
				t.Fatalf("decodeLzma2: %v", err)
			}
			if !bytes.Equal(decoded, block) {
				t.Fatal("decoded block differs from the original")
			}
		})
	}
}

func TestRegistryCountersAndRemoval(t *testing.T) {
	reg := NewRegistry()
	reg.SetDecision(7, AlgorithmZstd, PresetFast)
	stats := reg.For(7, AlgorithmZstd, PresetFast)
	stats.Streams.Add(1)
	stats.TxPlain.Add(100)
	stats.TxFramed.Add(40)
	stats.RxPlain.Add(50)
	stats.RxFramed.Add(20)
	stats.txCodec.observe(120 * time.Microsecond)
	stats.rxCodec.observe(80 * time.Microsecond)

	snapshot := reg.Snapshot()
	got, ok := snapshot[7]
	if !ok {
		t.Fatalf("connection 7 missing from %+v", snapshot)
	}
	if got.Algorithm != AlgorithmZstd || got.Preset != PresetFast || got.Streams != 1 {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
	if got.TxPlaintextBytes != 100 || got.TxFramedBytes != 40 || got.RxPlaintextBytes != 50 || got.RxFramedBytes != 20 {
		t.Fatalf("unexpected counters: %+v", got)
	}
	if got.TxCodecSamples != 1 || got.RxCodecSamples != 1 || got.TxCodecP95Nanos != 0 || got.RxCodecP95Nanos != 0 {
		t.Fatalf("unexpected codec snapshot: %+v", got)
	}
	reg.Remove(7)
	if _, ok := reg.Snapshot()[7]; ok {
		t.Fatal("removed connection is still reported")
	}
}

func TestCodecSamplerWindowAndPercentile(t *testing.T) {
	var sampler codecSampler
	for i := 1; i < codecMinSamples; i++ {
		sampler.observe(time.Duration(i) * time.Millisecond)
	}
	if p95, samples := sampler.stats(); p95 != 0 || samples != codecMinSamples-1 {
		t.Fatalf("below the floor = %d/%d, want 0/%d", p95, samples, codecMinSamples-1)
	}
	sampler.observe(time.Duration(codecMinSamples) * time.Millisecond)
	// For 8 samples the nearest-rank index is the maximum.
	if p95, samples := sampler.stats(); p95 != int64(codecMinSamples)*int64(time.Millisecond) || samples != codecMinSamples {
		t.Fatalf("at the floor = %d/%d, want %d/%d",
			p95, samples, int64(codecMinSamples)*int64(time.Millisecond), codecMinSamples)
	}

	for i := 1; i <= codecWindowSamples+10; i++ {
		sampler.observe(time.Duration(i) * time.Millisecond)
	}
	p95, samples := sampler.stats()
	if samples != codecWindowSamples {
		t.Fatalf("samples = %d, want %d", samples, codecWindowSamples)
	}
	// The ring keeps the newest 128 values (11..138 ms); P95 is 132 ms.
	if p95 != 132*int64(time.Millisecond) {
		t.Fatalf("p95 = %d, want %d", p95, 132*int64(time.Millisecond))
	}
}

func TestCodecSamplesExcludeSkipsAndRawDecode(t *testing.T) {
	t.Run("compressed encode and decode are sampled", func(t *testing.T) {
		data := compressibleBytes(40 * 1024)
		stats := &ConnStats{Algorithm: AlgorithmZstd, Preset: PresetFast}
		sink := &memoryRWC{}
		conn := newFramedConnFor(sink, Decision{Algorithm: AlgorithmZstd, Preset: PresetFast}, DefaultMinBytes, stats)
		if _, err := conn.Write(data); err != nil {
			t.Fatalf("Write: %v", err)
		}
		if p95, samples := stats.txCodec.stats(); samples != 1 || p95 != 0 {
			t.Fatalf("tx below the floor = %d/%d, want 0/1", p95, samples)
		}

		reader := newFramedConnFor(&memoryRWC{r: bytes.NewReader(sink.buf.Bytes())},
			Decision{Algorithm: AlgorithmZstd, Preset: PresetFast}, DefaultMinBytes, stats)
		if _, err := io.ReadFull(reader, make([]byte, len(data))); err != nil {
			t.Fatalf("ReadFull: %v", err)
		}
		if p95, samples := stats.rxCodec.stats(); samples != 1 || p95 != 0 {
			t.Fatalf("rx below the floor = %d/%d, want 0/1", p95, samples)
		}
	})

	t.Run("size threshold skip is not sampled", func(t *testing.T) {
		data := compressibleBytes(100)
		stats := &ConnStats{Algorithm: AlgorithmZstd, Preset: PresetFast}
		conn := newFramedConnFor(&memoryRWC{}, Decision{Algorithm: AlgorithmZstd, Preset: PresetFast}, 128, stats)
		if _, err := conn.Write(data); err != nil {
			t.Fatalf("Write: %v", err)
		}
		if _, samples := stats.txCodec.stats(); samples != 0 {
			t.Fatalf("skipped block produced %d samples, want 0", samples)
		}
	})

	t.Run("kanzi l0 is not sampled", func(t *testing.T) {
		stats := &ConnStats{Algorithm: AlgorithmKanzi, Preset: PresetL0}
		conn := newFramedConnFor(&memoryRWC{}, Decision{Algorithm: AlgorithmKanzi, Preset: PresetL0}, 0, stats)
		if _, err := conn.Write(compressibleBytes(40 * 1024)); err != nil {
			t.Fatalf("Write: %v", err)
		}
		if _, samples := stats.txCodec.stats(); samples != 0 {
			t.Fatalf("kanzi l0 produced %d samples, want 0", samples)
		}
	})

	t.Run("raw fallback encode is sampled but raw decode is not", func(t *testing.T) {
		data := randomBytes(t, 40*1024)
		stats := &ConnStats{Algorithm: AlgorithmZstd, Preset: PresetFast}
		sink := &memoryRWC{}
		conn := newFramedConnFor(sink, Decision{Algorithm: AlgorithmZstd, Preset: PresetFast}, DefaultMinBytes, stats)
		if _, err := conn.Write(data); err != nil {
			t.Fatalf("Write: %v", err)
		}
		frames := readFrames(t, sink.buf.Bytes())
		if len(frames) != 1 || frames[0].Type != frameTypeRaw {
			t.Fatalf("expected one raw frame, got %+v", frames)
		}
		if _, samples := stats.txCodec.stats(); samples != 1 {
			t.Fatalf("raw fallback produced %d samples, want 1", samples)
		}

		reader := newFramedConnFor(&memoryRWC{r: bytes.NewReader(sink.buf.Bytes())},
			Decision{Algorithm: AlgorithmZstd, Preset: PresetFast}, DefaultMinBytes, stats)
		if _, err := io.ReadFull(reader, make([]byte, len(data))); err != nil {
			t.Fatalf("ReadFull: %v", err)
		}
		if _, samples := stats.rxCodec.stats(); samples != 0 {
			t.Fatalf("raw decode produced %d samples, want 0", samples)
		}
	})

	t.Run("lzma2 better fallback is one encode attempt", func(t *testing.T) {
		block := make([]byte, 32*1024)
		for i := range block {
			block[i] = byte(i % 251) // begins with 0x00, triggers the BinaryTree fallback
		}
		stats := &ConnStats{Algorithm: AlgorithmLzma2, Preset: PresetBetter}
		conn := newFramedConnFor(&memoryRWC{}, Decision{Algorithm: AlgorithmLzma2, Preset: PresetBetter}, 0, stats)
		frame, _, err := conn.encodeBlock(block)
		if err != nil {
			t.Fatalf("encodeBlock: %v", err)
		}
		if frame[0] != frameTypeLzma2 {
			t.Fatalf("frame type = %d, want lzma2", frame[0])
		}
		if _, samples := stats.txCodec.stats(); samples != 1 {
			t.Fatalf("fallback attempt produced %d samples, want 1", samples)
		}
	})
}

func TestParseDecision(t *testing.T) {
	tests := []struct {
		algorithm string
		preset    string
		want      Decision
		wantErr   bool
	}{
		{algorithm: "", want: Decision{Algorithm: AlgorithmNone}},
		{algorithm: "none", preset: "best", want: Decision{Algorithm: AlgorithmNone}},
		{algorithm: "zstd", want: Decision{Algorithm: AlgorithmZstd, Preset: PresetBalanced}},
		{algorithm: "zstd", preset: "fast", want: Decision{Algorithm: AlgorithmZstd, Preset: PresetFast}},
		{algorithm: "zstd", preset: "better", want: Decision{Algorithm: AlgorithmZstd, Preset: PresetBetter}},
		{algorithm: "zstd", preset: "best", want: Decision{Algorithm: AlgorithmZstd, Preset: PresetBest}},
		{algorithm: "zstd", preset: "turbo", wantErr: true},
		{algorithm: "lz4", want: Decision{Algorithm: AlgorithmLz4, Preset: PresetFast}},
		{algorithm: "lz4", preset: "fast", want: Decision{Algorithm: AlgorithmLz4, Preset: PresetFast}},
		{algorithm: "lz4", preset: "hc1", want: Decision{Algorithm: AlgorithmLz4, Preset: PresetHC1}},
		{algorithm: "lz4", preset: "hc9", want: Decision{Algorithm: AlgorithmLz4, Preset: PresetHC9}},
		{algorithm: "lz4", preset: "balanced", wantErr: true},
		{algorithm: "s2", want: Decision{Algorithm: AlgorithmS2, Preset: PresetFast}},
		{algorithm: "s2", preset: "better", want: Decision{Algorithm: AlgorithmS2, Preset: PresetBetter}},
		{algorithm: "s2", preset: "best", want: Decision{Algorithm: AlgorithmS2, Preset: PresetBest}},
		{algorithm: "s2", preset: "balanced", wantErr: true},
		{algorithm: "lzma2", want: Decision{Algorithm: AlgorithmLzma2, Preset: PresetFast}},
		{algorithm: "lzma2", preset: "fast", want: Decision{Algorithm: AlgorithmLzma2, Preset: PresetFast}},
		{algorithm: "lzma2", preset: "better", want: Decision{Algorithm: AlgorithmLzma2, Preset: PresetBetter}},
		{algorithm: "lzma2", preset: "balanced", wantErr: true},
		{algorithm: "lzma2", preset: "best", wantErr: true},
		{algorithm: "brotli", want: Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ5}},
		{algorithm: "brotli", preset: "q0", want: Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ0}},
		{algorithm: "brotli", preset: "q5", want: Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ5}},
		{algorithm: "brotli", preset: "q11", want: Decision{Algorithm: AlgorithmBrotli, Preset: PresetQ11}},
		{algorithm: "brotli", preset: "fast", wantErr: true},
		{algorithm: "brotli", preset: "q12", wantErr: true},
		{algorithm: "kanzi", want: Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}},
		{algorithm: "kanzi", preset: "l0", want: Decision{Algorithm: AlgorithmKanzi, Preset: PresetL0}},
		{algorithm: "kanzi", preset: "l3", want: Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}},
		{algorithm: "kanzi", preset: "l9", want: Decision{Algorithm: AlgorithmKanzi, Preset: PresetL9}},
		{algorithm: "kanzi", preset: "l10", wantErr: true},
		{algorithm: "kanzi", preset: "fast", wantErr: true},
		{algorithm: "openzl", wantErr: true},
	}
	for _, tc := range tests {
		got, err := ParseDecision(tc.algorithm, tc.preset)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseDecision(%q,%q) unexpectedly succeeded", tc.algorithm, tc.preset)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseDecision(%q,%q): %v", tc.algorithm, tc.preset, err)
		}
		if got != tc.want {
			t.Fatalf("ParseDecision(%q,%q) = %+v, want %+v", tc.algorithm, tc.preset, got, tc.want)
		}
	}
}

func TestKanziPresetMapping(t *testing.T) {
	want := map[string][2]string{
		PresetL0: {"NONE", "NONE"},
		PresetL1: {"LZX", "NONE"},
		PresetL2: {"DNA+LZ", "HUFFMAN"},
		PresetL3: {"TEXT+UTF+PACK+MM+LZX", "HUFFMAN"},
		PresetL4: {"TEXT+UTF+EXE+PACK+MM+ROLZ", "NONE"},
		PresetL5: {"TEXT+UTF+BWT+RANK+ZRLT", "ANS0"},
		PresetL6: {"TEXT+UTF+BWT+SRT+ZRLT", "FPAQ"},
		PresetL7: {"LZP+TEXT+UTF+BWT+LZP", "CM"},
		PresetL8: {"EXE+RLT+TEXT+UTF+DNA", "TPAQ"},
		PresetL9: {"EXE+RLT+TEXT+UTF+DNA", "TPAQX"},
	}
	for preset, pair := range want {
		transform, entropy, ok := kanziCodec(preset)
		if !ok || transform != pair[0] || entropy != pair[1] {
			t.Fatalf("kanziCodec(%q) = %q/%q/%v, want %q/%q", preset, transform, entropy, ok, pair[0], pair[1])
		}
	}
	for _, preset := range []string{"", "l", "l10", "L3", "l3x", "fast"} {
		if _, _, ok := kanziCodec(preset); ok {
			t.Fatalf("kanziCodec(%q) unexpectedly accepted", preset)
		}
	}
}

// TestKanziFrameRoundTrip exercises every level through the public framed
// path. l0 is a framed no-op and must fall back to a raw frame; l1..l9 must
// compress repetitive text. Random data must always use the raw fallback.
func TestKanziFrameRoundTrip(t *testing.T) {
	presets := []string{
		PresetL0, PresetL1, PresetL2, PresetL3, PresetL4,
		PresetL5, PresetL6, PresetL7, PresetL8, PresetL9,
	}
	blocks := map[string][]byte{
		"text":   compressibleBytes(MaxBlock),
		"random": randomBytes(t, MaxBlock),
	}
	for _, preset := range presets {
		for name, block := range blocks {
			t.Run(preset+"/"+name, func(t *testing.T) {
				sink := &memoryRWC{}
				writer := newFramedConnFor(sink,
					Decision{Algorithm: AlgorithmKanzi, Preset: preset}, 0, nil)
				if _, err := writer.Write(block); err != nil {
					t.Fatalf("Write: %v", err)
				}
				frames := readFrames(t, sink.buf.Bytes())
				if len(frames) != 1 {
					t.Fatalf("got %d frames, want 1", len(frames))
				}
				frame := frames[0]
				if int(frame.Uncompressed) != len(block) {
					t.Fatalf("frame uncompressed = %d, want %d", frame.Uncompressed, len(block))
				}
				if len(frame.Payload) > MaxBlock {
					t.Fatalf("frame payload = %d, limit %d", len(frame.Payload), MaxBlock)
				}
				switch {
				case name == "random":
					if frame.Type != frameTypeRaw {
						t.Fatalf("random frame type = %d, want raw", frame.Type)
					}
				case preset == PresetL0:
					if frame.Type != frameTypeRaw {
						t.Fatalf("l0 frame type = %d, want raw", frame.Type)
					}
				default:
					if frame.Type != frameTypeKanzi {
						t.Fatalf("frame type = %d, want kanzi", frame.Type)
					}
					if len(frame.Payload) >= len(block) {
						t.Fatalf("frame is not smaller: %d/%d", len(frame.Payload), len(block))
					}
				}

				reader := newFramedConnFor(&memoryRWC{r: bytes.NewReader(sink.buf.Bytes())},
					Decision{Algorithm: AlgorithmKanzi, Preset: preset}, 0, nil)
				got, err := io.ReadAll(reader)
				if err != nil {
					t.Fatalf("Read: %v", err)
				}
				if !bytes.Equal(got, block) {
					t.Fatalf("round trip mismatch: got %d bytes, want %d", len(got), len(block))
				}
				if frame.Type == frameTypeKanzi && cap(reader.kanziDecoded) != MaxBlock {
					t.Fatalf("kanzi decode buffer capacity = %d, want %d", cap(reader.kanziDecoded), MaxBlock)
				}
			})
		}
	}
}

// kanziStream encodes data with the public library API so a test can build a
// stream whose real output is larger than one HyperConduit frame.
func kanziStream(t *testing.T, preset string, data []byte, blockSize uint) []byte {
	t.Helper()
	transform, entropy, ok := kanziCodec(preset)
	if !ok {
		t.Fatalf("unknown preset %q", preset)
	}
	var out bytes.Buffer
	obs, err := bitstream.NewDefaultOutputBitStream(kanziWriteCloser{&out}, kanziBitstreamBuffer)
	if err != nil {
		t.Fatalf("output bitstream: %v", err)
	}
	w, err := kio.NewWriterWithCtx2(obs, map[string]any{
		"entropy":    entropy,
		"transform":  transform,
		"blockSize":  blockSize,
		"jobs":       uint(1),
		"checksum":   uint(0),
		"fileSize":   int64(len(data)),
		"headerless": true,
	})
	if err != nil {
		t.Fatalf("writer: %v", err)
	}
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		t.Fatalf("write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return out.Bytes()
}

// TestKanziDecodeRejectsDeclaredSizeMismatch changes only the frame's declared
// uncompressed length. The decoder must not return the extra block output.
func TestKanziDecodeRejectsDeclaredSizeMismatch(t *testing.T) {
	block := compressibleBytes(MaxBlock)
	sink := &memoryRWC{}
	writer := newFramedConnFor(sink,
		Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, 0, nil)
	if _, err := writer.Write(block); err != nil {
		t.Fatalf("Write: %v", err)
	}
	wire := append([]byte(nil), sink.buf.Bytes()...)
	binary.BigEndian.PutUint32(wire[1:5], 1000)
	reader := newFramedConnFor(&memoryRWC{r: bytes.NewReader(wire)},
		Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, 0, nil)
	if _, err := io.ReadFull(reader, make([]byte, 1000)); !errors.Is(err, ErrDecode) {
		t.Fatalf("declared-size mismatch error = %v, want ErrDecode", err)
	}
}

// TestKanziDecodeRejectsExpansionBeyondBlock puts a two-block stream inside one
// frame that declares MaxBlock. The headerless decoder is fixed at MaxBlock, so
// it reads the first block and then rejects the trailing block. The reusable
// output buffer never exceeds MaxBlock.
func TestKanziDecodeRejectsExpansionBeyondBlock(t *testing.T) {
	stream := kanziStream(t, PresetL3, compressibleBytes(2*MaxBlock), MaxBlock)
	if len(stream) > MaxBlock {
		t.Fatalf("test stream = %d bytes, must fit one frame", len(stream))
	}
	var header [frameHeaderSize]byte
	header[0] = frameTypeKanzi
	binary.BigEndian.PutUint32(header[1:5], MaxBlock)
	binary.BigEndian.PutUint32(header[5:9], uint32(len(stream)))
	wire := append(header[:], stream...)

	reader := newFramedConnFor(&memoryRWC{r: bytes.NewReader(wire)},
		Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, 0, nil)
	if _, err := io.ReadFull(reader, make([]byte, MaxBlock)); !errors.Is(err, ErrDecode) {
		t.Fatalf("expansion error = %v, want ErrDecode", err)
	}
	if cap(reader.kanziDecoded) != MaxBlock {
		t.Fatalf("kanzi decode buffer capacity = %d, want %d", cap(reader.kanziDecoded), MaxBlock)
	}
}

func TestKanziDecodeRejectsMalformedPayload(t *testing.T) {
	reader := newFramedConnFor(&memoryRWC{},
		Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, 0, nil)
	if _, err := reader.decodeKanzi([]byte("not a kanzi stream"), 100); !errors.Is(err, ErrDecode) {
		t.Fatalf("malformed payload error = %v, want ErrDecode", err)
	}
	if _, err := reader.decodeKanzi(nil, 0); !errors.Is(err, ErrDecode) {
		t.Fatalf("empty payload error = %v, want ErrDecode", err)
	}
}

// BenchmarkKanziFrame records the encoder's per-block allocation profile. The
// library's Writer allocates a 256 KiB block buffer per instance, and l8/l9
// allocate tens of MiB inside TPAQ/TPAQX; this benchmark keeps those costs
// visible without making the normal test suite depend on them.
func BenchmarkKanziFrame(b *testing.B) {
	block := compressibleBytes(MaxBlock)
	for _, preset := range []string{PresetL0, PresetL3, PresetL7, PresetL9} {
		preset := preset
		b.Run(preset, func(b *testing.B) {
			conn := newFramedConnFor(&memoryRWC{},
				Decision{Algorithm: AlgorithmKanzi, Preset: preset}, 0, nil)
			b.ReportAllocs()
			b.SetBytes(int64(len(block)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := conn.encodeBlock(block); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkKanziDecodeFrame records the decoder's per-block allocation profile.
// It uses a pre-encoded frame so only decode costs are measured.
func BenchmarkKanziDecodeFrame(b *testing.B) {
	block := compressibleBytes(MaxBlock)
	for _, preset := range []string{PresetL3, PresetL7, PresetL9} {
		preset := preset
		b.Run(preset, func(b *testing.B) {
			enc := newFramedConnFor(&memoryRWC{},
				Decision{Algorithm: AlgorithmKanzi, Preset: preset}, 0, nil)
			frame, plain, err := enc.encodeBlock(block)
			if err != nil {
				b.Fatalf("encode: %v", err)
			}
			payload := append([]byte(nil), frame[frameHeaderSize:]...)
			dec := newFramedConnFor(&memoryRWC{},
				Decision{Algorithm: AlgorithmKanzi, Preset: preset}, 0, nil)
			b.ReportAllocs()
			b.SetBytes(int64(len(block)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := dec.decodeKanzi(payload, plain); err != nil {
					b.Fatalf("decode: %v", err)
				}
			}
		})
	}
}

func TestKanziHonorsMinBytes(t *testing.T) {
	data := compressibleBytes(8 * 1024)
	for _, tc := range []struct {
		name     string
		minBytes int
		wantType byte
	}{
		{name: "zero", minBytes: 0, wantType: frameTypeKanzi},
		{name: "below block", minBytes: 1024, wantType: frameTypeKanzi},
		{name: "above block", minBytes: 16 * 1024, wantType: frameTypeRaw},
		{name: "max block", minBytes: MaxBlock, wantType: frameTypeRaw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &memoryRWC{}
			conn := newFramedConnFor(sink,
				Decision{Algorithm: AlgorithmKanzi, Preset: PresetL3}, tc.minBytes, nil)
			if _, err := conn.Write(data); err != nil {
				t.Fatalf("Write: %v", err)
			}
			frames := readFrames(t, sink.buf.Bytes())
			if len(frames) != 1 {
				t.Fatalf("got %d frames, want 1", len(frames))
			}
			if frames[0].Type != tc.wantType {
				t.Fatalf("frame type = %d, want %d", frames[0].Type, tc.wantType)
			}
		})
	}
}

func TestEffectiveCompression(t *testing.T) {
	tests := []struct {
		algorithm string
		preset    string
		want      bool
	}{
		{AlgorithmNone, "", false},
		{AlgorithmZstd, PresetFast, true},
		{AlgorithmLz4, PresetHC9, true},
		{AlgorithmS2, PresetBest, true},
		{AlgorithmLzma2, PresetBetter, true},
		{AlgorithmBrotli, PresetQ0, true},
		{AlgorithmKanzi, PresetL0, false},
		{AlgorithmKanzi, PresetL1, true},
		{AlgorithmKanzi, PresetL9, true},
		{"bogus", PresetFast, false},
	}
	for _, tt := range tests {
		if got := Effective(tt.algorithm, tt.preset); got != tt.want {
			t.Errorf("Effective(%q, %q) = %v, want %v", tt.algorithm, tt.preset, got, tt.want)
		}
	}
}
