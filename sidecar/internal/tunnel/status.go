package tunnel

import (
	"errors"
	"sort"
	"sync"

	"github.com/apernet/hysteria/core/v2/observe"

	"github.com/llll415/HyperConduit/sidecar/internal/compress"
)

const (
	bindingStateOpening     = "opening"
	bindingStateEstablished = "established"
)

// Binding is the observed state of one local TCP connection and its mapping to
// a remote stream. StreamID is a pointer because stream 0 is valid and must be
// distinguishable from "not established yet".
type Binding struct {
	ID           uint64 `json:"id"`
	ConnectionID uint64 `json:"connectionId"`
	StreamID     *int64 `json:"streamId,omitempty"`
	LocalAddr    string `json:"localAddr"`
	RemoteAddr   string `json:"remoteAddr"`
	PeerAddr     string `json:"peerAddr,omitempty"` // QUIC peer; distinct from the local TCP socket addresses.
	State        string `json:"state"`
}

// CompressionSnapshot is the per-connection compression telemetry. Directions
// are local: Tx is what this endpoint sent, Rx is what it received. Plaintext
// is the business byte count; framed includes frame headers and the per-stream
// negotiation preface. Algorithm and preset are the actual negotiated values.
//
// The codec percentiles measure only encoder/decoder work on the copy path,
// excluding stream IO. Encoding samples include codec fallbacks; blocks skipped
// by the size threshold, kanzi l0 and raw-frame decodes are not sampled. A
// percentile of 0 means the bounded recent window still has too few samples.
type CompressionSnapshot struct {
	Algorithm        string `json:"algorithm"`
	Preset           string `json:"preset,omitempty"`
	Streams          int    `json:"streams"`
	TxPlaintextBytes uint64 `json:"txPlaintextBytes"`
	TxFramedBytes    uint64 `json:"txFramedBytes"`
	RxPlaintextBytes uint64 `json:"rxPlaintextBytes"`
	RxFramedBytes    uint64 `json:"rxFramedBytes"`
	TxCodecP95Nanos  int64  `json:"txCodecP95Nanos"`
	RxCodecP95Nanos  int64  `json:"rxCodecP95Nanos"`
	TxCodecSamples   int    `json:"txCodecSamples"`
	RxCodecSamples   int    `json:"rxCodecSamples"`
}

// Status is a point-in-time, immutable view of active connections and bindings
// plus cumulative error counts. It deliberately contains no closed history and
// no credentials or raw error messages.
type Status struct {
	Connections []observe.Snapshot             `json:"connections"`
	Bindings    []Binding                      `json:"bindings"`
	Errors      map[ErrorCode]uint64           `json:"errors"`
	Compression map[uint64]CompressionSnapshot `json:"compression"`
}

// statusStore keeps only active connections and bindings. All access is
// serialized by mu; binding IDs are monotonic for the lifetime of the store.
type statusStore struct {
	mu          sync.Mutex
	connections map[uint64]*observe.Connection
	bindings    map[uint64]Binding
	errors      map[ErrorCode]uint64
	compression *compress.Registry
	nextBinding uint64
}

func newStatusStore() *statusStore {
	return &statusStore{
		connections: make(map[uint64]*observe.Connection),
		bindings:    make(map[uint64]Binding),
		errors:      make(map[ErrorCode]uint64),
		compression: compress.NewRegistry(),
	}
}

// connection adds or removes an observed connection. Closed connections are
// removed rather than retained as history.
func (s *statusStore) connection(c *observe.Connection, online bool) {
	if c == nil {
		return
	}
	id := c.ID()
	s.mu.Lock()
	defer s.mu.Unlock()
	if online {
		s.connections[id] = c
		return
	}
	delete(s.connections, id)
	s.compression.Remove(id)
}

// setCompressionDecision records the negotiated compression decision for an
// active connection. It is called at connect time, so telemetry can report the
// actual result even before the first stream exists.
func (s *statusStore) setCompressionDecision(id uint64, algorithm, preset string) {
	s.compression.SetDecision(id, algorithm, preset)
}

// addBinding records a new local-to-remote binding in the opening state and
// returns its stable, monotonic ID.
func (s *statusStore) addBinding(local, remote string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextBinding++
	id := s.nextBinding
	s.bindings[id] = Binding{
		ID:         id,
		LocalAddr:  local,
		RemoteAddr: remote,
		State:      bindingStateOpening,
	}
	return id
}

// establish associates a binding with its observed QUIC connection and stream.
// The stream ID is copied so the returned snapshot never aliases caller data.
// Unknown binding IDs are ignored: the binding may already have been removed.
func (s *statusStore) establish(id uint64, info observe.StreamContext) {
	streamID := info.StreamID
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bindings[id]
	if !ok {
		return
	}
	b.ConnectionID = info.ConnectionID
	b.PeerAddr = info.RemoteAddr
	b.StreamID = &streamID
	b.State = bindingStateEstablished
	s.bindings[id] = b
}

// removeBinding forgets a binding once it is no longer active.
func (s *statusStore) removeBinding(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.bindings, id)
}

// record increments the counter for err's structured code. Errors without a
// recognized *Error code are counted as transport errors, so the key set can
// never grow beyond the fixed whitelist. Raw error text is never retained.
func (s *statusStore) record(err error) {
	if err == nil {
		return
	}
	code := CodeTransport
	var coded *Error
	if errors.As(err, &coded) && coded != nil {
		code = knownErrorCode(coded.Code)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errors[code]++
}

// knownErrorCode restricts counters to the fixed set of codes. Anything else is
// folded into CodeTransport instead of creating an arbitrary map key.
func knownErrorCode(code ErrorCode) ErrorCode {
	switch code {
	case CodeConfig, CodeTLS, CodeIdentity, CodeStorage, CodeAuthentication, CodeTimeout,
		CodeCanceled, CodeLimit, CodeTarget, CodeCompressionUnsupported,
		CodeCompressionUpgradeRequired, CodeTransport:
		return code
	default:
		return CodeTransport
	}
}

// snapshot returns a deep copy of the active state. Connection snapshots and
// binding stream IDs are copied, the error map is copied, and both slices are
// always non-nil so JSON encodes them as [] rather than null. Results are sorted
// by ID for stable output.
func (s *statusStore) snapshot() Status {
	s.mu.Lock()
	conns := make([]*observe.Connection, 0, len(s.connections))
	for _, c := range s.connections {
		conns = append(conns, c)
	}
	bindings := make([]Binding, 0, len(s.bindings))
	for _, b := range s.bindings {
		bindings = append(bindings, cloneBinding(b))
	}
	errs := make(map[ErrorCode]uint64, len(s.errors))
	for code, count := range s.errors {
		errs[code] = count
	}
	s.mu.Unlock()

	snapshots := make([]observe.Snapshot, 0, len(conns))
	for _, c := range conns {
		snapshots = append(snapshots, c.Snapshot())
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].ID < snapshots[j].ID })
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].ID < bindings[j].ID })

	compression := s.compression.Snapshot()
	out := make(map[uint64]CompressionSnapshot, len(compression))
	for id, stats := range compression {
		out[id] = CompressionSnapshot{
			Algorithm:        stats.Algorithm,
			Preset:           stats.Preset,
			Streams:          stats.Streams,
			TxPlaintextBytes: stats.TxPlaintextBytes,
			TxFramedBytes:    stats.TxFramedBytes,
			RxPlaintextBytes: stats.RxPlaintextBytes,
			RxFramedBytes:    stats.RxFramedBytes,
			TxCodecP95Nanos:  stats.TxCodecP95Nanos,
			RxCodecP95Nanos:  stats.RxCodecP95Nanos,
			TxCodecSamples:   stats.TxCodecSamples,
			RxCodecSamples:   stats.RxCodecSamples,
		}
	}

	return Status{Connections: snapshots, Bindings: bindings, Errors: errs, Compression: out}
}

func cloneBinding(b Binding) Binding {
	if b.StreamID != nil {
		streamID := *b.StreamID
		b.StreamID = &streamID
	}
	return b
}
