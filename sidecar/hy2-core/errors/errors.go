package errors

import (
	"fmt"
	"strconv"
)

// LimitError reports a local connection or stream admission limit.
type LimitError struct{}

func (LimitError) Error() string { return "connection limit reached" }

// ConfigError is returned when a configuration field is invalid.
type ConfigError struct {
	Field  string
	Reason string
}

func (c ConfigError) Error() string {
	return fmt.Sprintf("invalid config: %s: %s", c.Field, c.Reason)
}

// ConnectError is returned when the client fails to connect to the server.
type ConnectError struct {
	Err error
}

func (c ConnectError) Error() string {
	return "connect error: " + c.Err.Error()
}

func (c ConnectError) Unwrap() error {
	return c.Err
}

// AuthError is returned when the client fails to authenticate with the server.
type AuthError struct {
	StatusCode int
}

func (a AuthError) Error() string {
	return "authentication error, HTTP status code: " + strconv.Itoa(a.StatusCode)
}

// CompressionRequiredError is returned when the host requires the optional
// per-stream compression layer but this client did not declare support, for
// example an older build. It is distinct from an authentication failure.
type CompressionRequiredError struct{}

func (CompressionRequiredError) Error() string {
	return "server requires compression support"
}

// CompressionProtocolError is returned when the host's authenticated
// compression decision is malformed or out of the supported range. It is
// distinct from an authentication failure and never triggers a downgrade.
type CompressionProtocolError struct{}

func (CompressionProtocolError) Error() string {
	return "invalid compression negotiation"
}

// DialError is returned when the server rejects the client's dial request.
// This applies to TCP proxy streams.
type DialError struct {
	Message string
}

func (c DialError) Error() string {
	return "dial error: " + c.Message
}

// ClosedError is returned when the client attempts to use a closed connection.
type ClosedError struct {
	Err error // Can be nil
}

func (c ClosedError) Error() string {
	if c.Err == nil {
		return "connection closed"
	} else {
		return "connection closed: " + c.Err.Error()
	}
}

func (c ClosedError) Unwrap() error {
	return c.Err
}

// ProtocolError is returned when the server/client runs into an unexpected
// or malformed request/response/message.
type ProtocolError struct {
	Message string
}

func (p ProtocolError) Error() string {
	return "protocol error: " + p.Message
}
