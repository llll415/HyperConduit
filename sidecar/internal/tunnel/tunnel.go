// Package tunnel implements the fixed-service transport, not a generic proxy.
package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
	"github.com/apernet/hysteria/core/v2/observe"
	"github.com/apernet/hysteria/core/v2/server"

	"github.com/llll415/HyperConduit/sidecar/internal/compress"
	"github.com/llll415/HyperConduit/sidecar/internal/config"
	"github.com/llll415/HyperConduit/sidecar/internal/identity"
	"github.com/llll415/HyperConduit/sidecar/internal/privatefile"
	"github.com/llll415/HyperConduit/sidecar/internal/probe"
)

// capabilityResponse is the public declaration served before authentication. It
// reflects the running server's actual config, never a credential value.
func capabilityResponse(c config.Config) []byte {
	decision := c.CompressionDecision()
	body, err := json.Marshal(probe.NewDeclarationWithCompression(
		true, c.TCPAllowed, c.DisableBrutal, c.Token != "",
		decision.Algorithm, decision.Preset,
	))
	if err != nil {
		// Never invent an open-auth policy if declaration serialization changes in the future.
		return nil
	}
	return body
}

// legacyCapabilityResponse keeps the original five-field schema. It is served
// to probes that do not opt in to the additive compression declaration, so an
// older strict reader still sees the policy it knows.
func legacyCapabilityResponse(c config.Config) []byte {
	body, err := json.Marshal(probe.NewDeclaration(
		true, c.TCPAllowed, c.DisableBrutal, c.Token != "",
	))
	if err != nil {
		return nil
	}
	return body
}

// Endpoint owns every socket and copy loop created for one role. No reconnect or
// direct-TCP fallback is performed. READY only describes this endpoint's listener.
type Endpoint struct {
	addr        net.Addr
	cancel      context.CancelFunc
	once        sync.Once
	done        chan struct{}
	stop        func()
	waitErr     error // written before done is closed
	status      *statusStore
	fingerprint string
}

func (e *Endpoint) Addr() net.Addr { return e.addr }

// Fingerprint is the server's public SPKI fingerprint; it contains no key data.
func (e *Endpoint) Fingerprint() string { return e.fingerprint }

// Status returns only active connection/stream associations and bounded counters.
func (e *Endpoint) Status() Status { return e.status.snapshot() }

func (e *Endpoint) Wait() error {
	<-e.done
	return e.waitErr
}

func (e *Endpoint) Close() error {
	e.once.Do(func() {
		e.cancel()
		e.stop()
	})
	return e.Wait()
}

// StartServer loads or creates a persisted identity, unless explicit certificate
// files were supplied by the administrator.
func StartServer(parent context.Context, raw config.Config) (*Endpoint, error) {
	endpoint, err := openServer(parent, raw)
	return endpoint, classifyError("server", err)
}

func openServer(parent context.Context, raw config.Config) (*Endpoint, error) {
	c, err := raw.Normalize("server")
	if err != nil {
		return nil, &Error{Code: CodeConfig, Op: "server", Err: err}
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	var cert tls.Certificate
	if c.CertFile == "" {
		cert, err = identity.LoadOrCreate(parent, c.IdentityFile)
	} else {
		var certPEM, keyPEM []byte
		certPEM, err = privatefile.Read(c.CertFile, 1<<20)
		if err == nil {
			keyPEM, err = privatefile.Read(c.KeyFile, 64<<10)
		}
		if err == nil {
			cert, err = tls.X509KeyPair(certPEM, keyPEM)
		}
	}
	if err != nil {
		if c.CertFile == "" {
			return nil, &Error{Code: CodeStorage, Op: "identity", Err: err}
		}
		return nil, &Error{Code: CodeTLS, Op: "server", Err: err}
	}
	ctx, cancel := context.WithCancel(parent)
	pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", c.Listen)
	if err != nil {
		cancel()
		return nil, err
	}
	if c.ProxyProtocolV2 {
		wrapped, wrapErr := newProxyPacketConn(pc, c.ProxyProtocolTrustedSources, c.MaxConnections)
		if wrapErr != nil {
			cancel()
			_ = pc.Close()
			return nil, &Error{Code: CodeConfig, Op: "proxy_protocol", Err: wrapErr}
		}
		pc = wrapped
	}
	conns := newConnSet(c.MaxConnections)
	status := newStatusStore()
	decision := c.CompressionDecision()
	prefaceTimeout := 2 * time.Second
	if requestTimeout := time.Duration(c.RequestTimeoutMS) * time.Millisecond; requestTimeout < prefaceTimeout {
		prefaceTimeout = requestTimeout
	}
	negotiator := compress.NewServerWithMinBytes(status.compression, decision, c.CompressionMinBytes, prefaceTimeout)
	serverTLS := server.TLSConfig{Certificates: []tls.Certificate{cert}}
	if c.CertFile == "" {
		serverTLS = server.TLSConfig{GetCertificate: managedCertificate(c.IdentityFile, cert)}
	}
	var velocityCompressionKey []byte
	if c.VelocityCompressionKey != "" {
		// Config.Normalize already validated the encoding; this guard only
		// protects callers that construct Config values directly.
		decoded, decodeErr := hex.DecodeString(c.VelocityCompressionKey)
		if decodeErr != nil {
			cancel()
			_ = pc.Close()
			return nil, &Error{Code: CodeConfig, Op: "proxy_output", Err: errors.New("invalid velocity compression key")}
		}
		velocityCompressionKey = decoded
	}
	outbound := &fixedOutbound{ctx: ctx, target: c.Target, timeout: time.Duration(c.ConnectTimeoutMS) * time.Millisecond, conns: conns, status: status, bridgeToken: c.BridgeToken, proxyOutput: c.ProxyProtocolV2Output, velocityCompressionKey: velocityCompressionKey, velocityCompressionPort: c.VelocityCompressionPort}
	s, err := server.NewServer(&server.Config{
		Conn:      pc,
		TLSConfig: serverTLS,
		QUICConfig: server.QUICConfig{
			// Proxy framing is consumed by a plain PacketConn adapter, not UDP OOB/GSO.
			DisableGSO:                 c.ProxyProtocolV2,
			InitialStreamReceiveWindow: 256 * 1024, MaxStreamReceiveWindow: 4 * 1024 * 1024,
			InitialConnectionReceiveWindow: 512 * 1024, MaxConnectionReceiveWindow: 8 * 1024 * 1024,
			MaxIdleTimeout: time.Duration(c.IdleTimeoutMS) * time.Millisecond, MaxIncomingStreams: c.MaxStreams,
		},
		Outbound:                 outbound,
		Authenticator:            statusAuthenticator{tokenAuthenticator{expected: c.Token}, status},
		CongestionConfig:         server.CongestionConfig{Type: c.Congestion},
		BandwidthConfig:          server.BandwidthConfig{MaxTx: c.UpBytesPerSecond(), MaxRx: c.DownBytesPerSecond()},
		IgnoreClientBandwidth:    c.DisableBrutal,
		RequestTimeout:           time.Duration(c.RequestTimeoutMS) * time.Millisecond,
		MaxConnections:           c.MaxConnections,
		CapabilityResponse:       capabilityResponse(c),
		CapabilityResponseLegacy: legacyCapabilityResponse(c),
		CompressionAlgorithm:     decision.Algorithm,
		CompressionPreset:        decision.Preset,
		CompressionMinBytes:      c.CompressionMinBytes,
		CompressionMinBytesSet:   true,
		StreamWrapper:            negotiator.Wrap,
		ConnectionObserver: func(conn *observe.Connection, online bool) {
			status.connection(conn, online)
			if online && conn != nil {
				// Record the decision at connect time so telemetry reports the
				// actual result even before the first stream exists.
				status.setCompressionDecision(conn.ID(), decision.Algorithm, decision.Preset)
			}
		},
		ErrorObserver: func(err error) { status.record(classifyError("request", err)) },
	})
	if err != nil {
		cancel()
		_ = pc.Close()
		return nil, err
	}
	if cert.Leaf == nil {
		cert.Leaf, _ = x509.ParseCertificate(cert.Certificate[0])
	}
	e := &Endpoint{addr: pc.LocalAddr(), cancel: cancel, done: make(chan struct{}), status: status, fingerprint: identity.Fingerprint(cert.Leaf)}
	e.stop = func() { _ = s.Close(); conns.close() }
	go func() {
		stop := context.AfterFunc(ctx, func() { e.once.Do(e.stop) })
		err := s.Serve()
		stop()
		wasCanceled := ctx.Err() != nil
		e.once.Do(func() { cancel(); e.stop() })
		if !wasCanceled {
			e.waitErr = classifyError("server", err)
			status.record(e.waitErr)
		}
		close(e.done)
	}()
	return e, nil
}

func StartClient(parent context.Context, raw config.Config) (*Endpoint, error) {
	endpoint, err := openClient(parent, raw)
	return endpoint, classifyError("client", err)
}

func openClient(parent context.Context, raw config.Config) (*Endpoint, error) {
	c, err := raw.Normalize("client")
	if err != nil {
		return nil, &Error{Code: CodeConfig, Op: "client", Err: err}
	}
	ctx, cancel := context.WithCancel(parent)
	connectCtx, connectCancel := context.WithTimeout(ctx, time.Duration(c.ConnectTimeoutMS)*time.Millisecond)
	defer connectCancel()
	// The registry must exist before the client is built because the stream
	// wrapper is installed in the client config; the decision is filled in only
	// after the authenticated handshake.
	status := newStatusStore()
	negotiator := compress.NewClient(status.compression)
	tlsConfig, trustSession, err := clientTLS(connectCtx, c)
	if err != nil {
		cancel()
		return nil, &Error{Code: CodeTLS, Op: "client", Err: err}
	}
	host, port, _ := net.SplitHostPort(c.Server)
	ips, err := net.DefaultResolver.LookupNetIP(connectCtx, "ip", host)
	if err != nil || len(ips) == 0 {
		cancel()
		if err == nil {
			err = errors.New("server resolved to no addresses")
		}
		return nil, err
	}
	udpAddr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(ips[0].String(), port))
	if err != nil {
		cancel()
		return nil, err
	}
	// Keep certificate identity distinct from the resolved network address.
	if tlsConfig.ServerName == "" {
		tlsConfig.ServerName = host
	}
	hy, handshake, err := client.NewClientContext(connectCtx, &client.Config{
		ServerAddr: udpAddr, Auth: c.Token, TLSConfig: tlsConfig,
		QUICConfig: client.QUICConfig{
			InitialStreamReceiveWindow: 256 * 1024, MaxStreamReceiveWindow: 4 * 1024 * 1024,
			InitialConnectionReceiveWindow: 512 * 1024, MaxConnectionReceiveWindow: 8 * 1024 * 1024,
			MaxIdleTimeout:  time.Duration(c.IdleTimeoutMS) * time.Millisecond,
			KeepAlivePeriod: 2 * time.Second,
		},
		CongestionConfig: client.CongestionConfig{Type: c.Congestion},
		BandwidthConfig:  client.BandwidthConfig{MaxTx: c.UpBytesPerSecond(), MaxRx: c.DownBytesPerSecond()},
		StreamWrapper:    negotiator.Wrap,
	})
	if err != nil {
		cancel()
		return nil, err
	}
	// The compression decision comes only from the authenticated handshake,
	// after TLS identity verification. An unsupported or malformed decision
	// refuses the connection instead of silently downgrading.
	decision, err := compress.ParseDecision(handshake.CompressionAlgorithm, handshake.CompressionPreset)
	if err == nil {
		err = negotiator.SetDecision(decision)
	}
	if err == nil && compress.IsCompressed(decision.Algorithm) {
		err = negotiator.SetMinBytes(handshake.CompressionMinBytes)
	}
	if err != nil {
		cancel()
		_ = hy.Close()
		return nil, &Error{Code: CodeCompressionUnsupported, Op: "client", Err: err}
	}
	// Pin only after TLS key proof and HY2 authentication succeeded. Recheck
	// under the store lock so concurrent first connections cannot both win.
	if err := trustSession.commit(connectCtx); err != nil {
		cancel()
		_ = hy.Close()
		return nil, classifyError("trust", err)
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.Listen)
	if err != nil {
		cancel()
		_ = hy.Close()
		return nil, err
	}
	conns := newConnSet(c.MaxConnections)
	// Local observations use the core-assigned ID, shared by all its streams.
	status.connection(hy.Observation(), true)
	status.setCompressionDecision(hy.Observation().ID(), decision.Algorithm, decision.Preset)
	contextClient := hy
	e := &Endpoint{addr: ln.Addr(), cancel: cancel, done: make(chan struct{}), status: status}
	e.stop = func() { _ = ln.Close(); conns.close(); _ = hy.Close() }
	go func() {
		stop := context.AfterFunc(ctx, func() { e.once.Do(e.stop) })
		monitorDone := make(chan struct{})
		defer close(monitorDone)
		go func() {
			select {
			case <-contextClient.Done():
				_ = ln.Close()
			case <-monitorDone:
			}
		}()
		var wg sync.WaitGroup
		var acceptErr error
		for {
			local, err := ln.Accept()
			if err != nil {
				acceptErr = err
				break
			}
			if !conns.reserve() {
				status.record(&Error{Code: CodeLimit, Op: "accept"})
				_ = local.Close()
				continue
			}
			owned, ok := conns.add(local)
			if !ok {
				break
			}
			wg.Add(1)
			bindingID := status.addBinding(local.LocalAddr().String(), local.RemoteAddr().String())
			go func() {
				defer wg.Done()
				defer owned.Close()
				defer status.removeBinding(bindingID)
				requestCtx, requestCancel := context.WithTimeout(ctx, time.Duration(c.RequestTimeoutMS)*time.Millisecond)
				remote, err := contextClient.TCPContext(requestCtx, serviceAddress)
				requestCancel()
				if err != nil {
					status.record(classifyError("stream", err))
					return
				}
				status.establish(bindingID, remote.(client.StreamConnection).StreamContext())
				bridge(owned, remote)
			}()
		}
		stop()
		wasCanceled := ctx.Err() != nil
		e.once.Do(func() { cancel(); e.stop() })
		wg.Wait()
		status.connection(hy.Observation(), false)
		if !wasCanceled {
			e.waitErr = classifyError("client", acceptErr)
			status.record(e.waitErr)
		}
		close(e.done)
	}()
	return e, nil
}

func bridge(a, b net.Conn) {
	done := make(chan struct{}, 2)
	copyOne := func(dst, src net.Conn) {
		// Hide ReaderFrom/WriterTo optimizations so buffers remain explicitly bounded.
		_, _ = io.CopyBuffer(writer{dst}, reader{src}, make([]byte, 32*1024))
		done <- struct{}{}
	}
	go copyOne(a, b)
	go copyOne(b, a)
	<-done
	_ = a.Close()
	_ = b.Close()
	<-done
}

type reader struct{ io.Reader }
type writer struct{ io.Writer }
