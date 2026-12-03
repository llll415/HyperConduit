package client

import (
	"context"
	"io"
	"testing"

	"github.com/apernet/hysteria/core/v2/observe"
)

func TestConfigRejectsStreamWrapperWithFastOpen(t *testing.T) {
	c := &Config{
		ServerAddr: &testAddr{},
		FastOpen:   true,
		StreamWrapper: func(context.Context, io.ReadWriteCloser, observe.StreamContext) (io.ReadWriteCloser, error) {
			return nil, nil
		},
	}
	if err := c.verifyAndFill(); err == nil {
		t.Fatal("FastOpen with StreamWrapper was accepted")
	}
}

type testAddr struct{}

func (testAddr) Network() string { return "udp" }
func (testAddr) String() string  { return "127.0.0.1:1" }
