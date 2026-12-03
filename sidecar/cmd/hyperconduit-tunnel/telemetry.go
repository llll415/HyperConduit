package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/apernet/hysteria/core/v2/observe"

	"github.com/llll415/HyperConduit/sidecar/internal/tunnel"
)

const (
	telemetryInterval       = time.Second
	telemetryMaxConnections = 128
	telemetryMaxBindings    = 256
	telemetryMaxLineBytes   = 65536

	// rttWindowSamples bounds the number of distinct LatestRTT observations
	// kept per connection. It is not a time window: quic-go exposes only the
	// latest estimate, not a sample counter or timestamp.
	rttWindowSamples = 60
	// rttMinSamples is the minimum number of observed RTT changes before a P95
	// is reported. Below it the value is 0 and the Java side shows "sampling".
	rttMinSamples = 8
)

// telemetryConnection is the fixed, bounded stats schema. It intentionally has
// no addresses, binding identifiers, credentials, or peer congestion guesses.
type telemetryConnection struct {
	ID                     uint64 `json:"id"`
	Congestion             string `json:"congestion"`
	TxTargetBytesPerSecond uint64 `json:"txTargetBytesPerSecond"`
	SmoothedRTTNanos       int64  `json:"smoothedRttNanos"`
	BytesSent              uint64 `json:"bytesSent"`
	BytesReceived          uint64 `json:"bytesReceived"`
	// Compression is the actual negotiated per-connection result and the
	// business/framed byte counters. It is absent only before a connection has
	// a recorded decision.
	Compression *tunnel.CompressionSnapshot `json:"compression,omitempty"`
	// RttP95Nanos is a P95 of observed LatestRTT changes in the past minute.
	// A sample is appended only when the reported estimate changes, because
	// quic-go does not expose a sample counter or timestamp. An idle
	// connection therefore does not manufacture a full window; 0 means fewer
	// than rttMinSamples observed changes are available.
	RttP95Nanos int64 `json:"rttP95Nanos"`
	RttSamples  int   `json:"rttSamples"`
}

// telemetryBinding exposes only the exact local TCP endpoint used to reach the
// configured target and the QUIC peer that owns the stream. The Java consumer
// uses LocalAddr for an exact endpoint match against the proxy's accepted
// socket; it is never used as a public-IP guess.
type telemetryBinding struct {
	ConnectionID uint64 `json:"connectionId"`
	StreamID     int64  `json:"streamId"`
	LocalAddr    string `json:"localAddr"`
	PeerAddr     string `json:"peerAddr"`
}

type telemetryStats struct {
	Version      int                   `json:"version"`
	Event        string                `json:"event"`
	Sequence     int64                 `json:"sequence"`
	ElapsedNanos int64                 `json:"elapsedNanos"`
	Connections  []telemetryConnection `json:"connections"`
	Bindings     []telemetryBinding    `json:"bindings"`
	Truncated    bool                  `json:"truncated"`
}

// streamTelemetry is the opt-in stats loop. It waits for observe (the closed
// signal), then writes one bounded stats line per second until the context ends
// or the endpoint exits. It runs in the same goroutine as the ready event so
// stdout has exactly one writer and events can never interleave.
//
// Writes are intentionally synchronous: a parent that stops draining stdout
// can block this loop. The Java supervisor always drains stdout and enforces a
// bounded kill, so blocking here cannot leak the transport forever.
func streamTelemetry(ctx context.Context, endpoint *tunnel.Endpoint, endpointDone <-chan error, observe <-chan struct{}, stdout io.Writer) error {
	select {
	case <-observe:
	case <-ctx.Done():
		// The deferred endpoint.Close in runEndpointObserved stops the
		// transport; the waiter goroutine drains into a buffered channel.
		return nil
	case err := <-endpointDone:
		return err
	}

	ticker := time.NewTicker(telemetryInterval)
	defer ticker.Stop()
	// time.Now carries a monotonic reading, so time.Since cannot jump with
	// wall-clock adjustments. Sampling starts at the observe opt-in.
	start := time.Now()
	sampler := newRttSampler()
	var sequence int64
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-endpointDone:
			return err
		case <-ticker.C:
		}
		sequence++
		elapsed := time.Since(start).Nanoseconds()
		if elapsed <= 0 {
			// The schema requires a positive duration; a zero reading is
			// only possible on a clock without monotonic support.
			elapsed = 1
		}
		status := endpoint.Status()
		sampler.observe(status.Connections)
		line, err := encodeTelemetry(buildTelemetry(sequence, elapsed, status, status.Compression, sampler))
		if err != nil {
			return err
		}
		if _, err := stdout.Write(line); err != nil {
			return err
		}
	}
}

// buildTelemetry converts real observed connection snapshots into the fixed
// wire schema. Only established connections with a known local congestion
// controller are reported; closed or unknown values are dropped instead of
// being guessed. Connections are sorted by ID before the 128-entry cap so the
// output is stable.
//
// Bindings are emitted only for established TCP bridge streams with a literal
// local endpoint and a literal QUIC peer. A binding that cannot be represented
// exactly is dropped rather than approximated. Duplicate local endpoints or
// duplicate (connectionId, streamId) pairs are also dropped: the Java parser
// treats those as an invalid frame, and a broken stats line must never replace
// a usable one.
func buildTelemetry(sequence, elapsedNanos int64, status tunnel.Status, compression map[uint64]tunnel.CompressionSnapshot, sampler *rttSampler) telemetryStats {
	connections := make([]telemetryConnection, 0, len(status.Connections))
	for _, snapshot := range status.Connections {
		if snapshot.State != "established" || snapshot.ID == 0 || snapshot.ID > math.MaxInt64 {
			continue
		}
		congestion := strings.ToLower(snapshot.Congestion.Type)
		switch congestion {
		case "bbr", "reno", "brutal":
		default:
			// Configuration validation normally makes this unreachable. Drop
			// the entry rather than emit a value outside the fixed schema.
			continue
		}
		entry := telemetryConnection{
			ID:                     snapshot.ID,
			Congestion:             congestion,
			TxTargetBytesPerSecond: boundedUint64(snapshot.Congestion.TxBytesPerSecond),
			SmoothedRTTNanos:       maxInt64(snapshot.SmoothedRTTNanos, 0),
			BytesSent:              boundedUint64(snapshot.BytesSent),
			BytesReceived:          boundedUint64(snapshot.BytesReceived),
		}
		if stats, ok := compression[snapshot.ID]; ok {
			copied := stats
			entry.Compression = &copied
		}
		if sampler != nil {
			entry.RttP95Nanos, entry.RttSamples = sampler.stats(snapshot.ID)
		}
		connections = append(connections, entry)
	}
	sort.Slice(connections, func(i, j int) bool { return connections[i].ID < connections[j].ID })

	bindings := make([]telemetryBinding, 0, len(status.Bindings))
	seenLocal := make(map[string]struct{}, len(status.Bindings))
	type streamKey struct {
		connectionID uint64
		streamID     int64
	}
	seenStream := make(map[streamKey]struct{}, len(status.Bindings))
	for _, binding := range status.Bindings {
		if binding.State != "established" || binding.StreamID == nil || *binding.StreamID < 0 {
			continue
		}
		if binding.ConnectionID == 0 || binding.ConnectionID > math.MaxInt64 {
			continue
		}
		local, ok := canonicalTelemetryEndpoint(binding.LocalAddr)
		if !ok {
			continue
		}
		peer, ok := canonicalTelemetryEndpoint(binding.PeerAddr)
		if !ok {
			continue
		}
		key := streamKey{connectionID: binding.ConnectionID, streamID: *binding.StreamID}
		if _, duplicate := seenLocal[local]; duplicate {
			continue
		}
		if _, duplicate := seenStream[key]; duplicate {
			continue
		}
		seenLocal[local] = struct{}{}
		seenStream[key] = struct{}{}
		bindings = append(bindings, telemetryBinding{
			ConnectionID: binding.ConnectionID,
			StreamID:     *binding.StreamID,
			LocalAddr:    local,
			PeerAddr:     peer,
		})
	}
	sort.Slice(bindings, func(i, j int) bool {
		if bindings[i].ConnectionID != bindings[j].ConnectionID {
			return bindings[i].ConnectionID < bindings[j].ConnectionID
		}
		if bindings[i].StreamID != bindings[j].StreamID {
			return bindings[i].StreamID < bindings[j].StreamID
		}
		return bindings[i].LocalAddr < bindings[j].LocalAddr
	})

	truncated := len(connections) > telemetryMaxConnections || len(bindings) > telemetryMaxBindings
	if len(connections) > telemetryMaxConnections {
		connections = connections[:telemetryMaxConnections]
	}
	if len(bindings) > telemetryMaxBindings {
		bindings = bindings[:telemetryMaxBindings]
	}
	return telemetryStats{
		Version:      1,
		Event:        "stats",
		Sequence:     sequence,
		ElapsedNanos: elapsedNanos,
		Connections:  connections,
		Bindings:     bindings,
		Truncated:    truncated,
	}
}

// canonicalTelemetryEndpoint accepts only a literal IP:port with a non-zero
// port. netip.ParseAddrPort never resolves DNS; zones and unspecified
// addresses are rejected because they cannot be matched against a proxy socket.
func canonicalTelemetryEndpoint(text string) (string, bool) {
	addrPort, err := netip.ParseAddrPort(text)
	if err != nil {
		return "", false
	}
	addr := addrPort.Addr()
	if !addr.IsValid() || addr.IsUnspecified() || addr.Zone() != "" || addrPort.Port() == 0 {
		return "", false
	}
	return netip.AddrPortFrom(addr.Unmap(), addrPort.Port()).String(), true
}

// encodeTelemetry enforces the 64 KiB line bound locally. The parent never has
// to kill the game tunnel because an unexpectedly large stats frame appeared.
func encodeTelemetry(event telemetryStats) ([]byte, error) {
	// The wire schema always carries arrays, never null: an older Java reader
	// rejects a null binding list, and an empty list means "nothing to show".
	if event.Connections == nil {
		event.Connections = []telemetryConnection{}
	}
	if event.Bindings == nil {
		event.Bindings = []telemetryBinding{}
	}
	for {
		var buffer bytes.Buffer
		encoder := json.NewEncoder(&buffer)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(event); err != nil {
			return nil, err
		}
		if buffer.Len() <= telemetryMaxLineBytes {
			return buffer.Bytes(), nil
		}
		// Bindings are auxiliary association data; drop them before the
		// transport counters that drive the visible rates.
		if len(event.Bindings) > 0 {
			event.Bindings = event.Bindings[:len(event.Bindings)-1]
			event.Truncated = true
			continue
		}
		if len(event.Connections) == 0 {
			return nil, errors.New("telemetry line exceeds limit")
		}
		event.Connections = event.Connections[:len(event.Connections)-1]
		event.Truncated = true
	}
}

func maxInt64(value, floor int64) int64 {
	if value < floor {
		return floor
	}
	return value
}

// boundedUint64 keeps a counter representable as a signed 64-bit integer. The
// wire schema is unsigned, but the Java consumer stores it in a long; real QUIC
// counters never approach this bound, so clamping only protects the frame.
func boundedUint64(value uint64) uint64 {
	const maxSigned = uint64(math.MaxInt64)
	if value > maxSigned {
		return maxSigned
	}
	return value
}

// rttSampler keeps a bounded ring of distinct LatestRTT observations per
// connection. quic-go exposes only min/latest/smoothed RTT estimates, not a
// per-packet sample counter or timestamp, so the sampler appends a value only
// when it differs from the previous observation. Repeating the same value
// every tick would fabricate a full window for an idle connection. This is a
// window of observed changes, not a per-second measurement.
// It is only touched by the telemetry goroutine.
type rttSampler struct {
	rings map[uint64]*rttRing
	last  map[uint64]int64
}

type rttRing struct {
	values [rttWindowSamples]rttObservation
	next   int
	count  int
}

type rttObservation struct {
	value int64
	at    time.Time
}

func newRttSampler() *rttSampler {
	return &rttSampler{
		rings: make(map[uint64]*rttRing),
		last:  make(map[uint64]int64),
	}
}

// observe appends a sample only when the connection's LatestRTT changed and
// forgets closed connections. An unchanged value is not a new measurement.
func (s *rttSampler) observe(snapshots []observe.Snapshot) {
	s.observeAt(snapshots, time.Now())
}

func (s *rttSampler) observeAt(snapshots []observe.Snapshot, now time.Time) {
	if s == nil {
		return
	}
	active := make(map[uint64]struct{}, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.State != "established" || snapshot.ID == 0 {
			continue
		}
		active[snapshot.ID] = struct{}{}
		if snapshot.LatestRTTNanos <= 0 {
			continue
		}
		if previous, ok := s.last[snapshot.ID]; ok && previous == snapshot.LatestRTTNanos {
			continue
		}
		s.last[snapshot.ID] = snapshot.LatestRTTNanos
		ring := s.rings[snapshot.ID]
		if ring == nil {
			if len(s.rings) >= telemetryMaxConnections {
				continue
			}
			ring = &rttRing{}
			s.rings[snapshot.ID] = ring
		}
		ring.add(rttObservation{value: snapshot.LatestRTTNanos, at: now})
	}
	for id := range s.rings {
		if _, ok := active[id]; !ok {
			delete(s.rings, id)
		}
	}
	for id := range s.last {
		if _, ok := active[id]; !ok {
			delete(s.last, id)
		}
	}
}

func (r *rttRing) add(value rttObservation) {
	r.values[r.next] = value
	r.next = (r.next + 1) % rttWindowSamples
	if r.count < rttWindowSamples {
		r.count++
	}
}

// stats returns the P95 and sample count. The P95 is suppressed to 0 until
// rttMinSamples samples exist, so the Java side can show "sampling".
func (s *rttSampler) stats(id uint64) (int64, int) {
	return s.statsAt(id, time.Now())
}

func (s *rttSampler) statsAt(id uint64, now time.Time) (int64, int) {
	if s == nil {
		return 0, 0
	}
	ring := s.rings[id]
	if ring == nil || ring.count == 0 {
		return 0, 0
	}
	values := make([]int64, 0, ring.count)
	cutoff := now.Add(-time.Minute)
	for _, sample := range ring.values[:ring.count] {
		if sample.at.After(cutoff) {
			values = append(values, sample.value)
		}
	}
	if len(values) < rttMinSamples {
		return 0, len(values)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	index := (95*len(values)+99)/100 - 1
	return values[index], len(values)
}
