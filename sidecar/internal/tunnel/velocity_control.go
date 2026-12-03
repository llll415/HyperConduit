package tunnel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/apernet/hysteria/core/v2/observe"
	"github.com/llll415/HyperConduit/sidecar/internal/compress"
)

var velocityRegistrationWarning sync.Once

func registerVelocityCompression(ctx context.Context, bridge net.Conn, info observe.StreamContext, key []byte, port int) {
	decision, err := compress.ParseDecision(info.CompressionAlgorithm, info.CompressionPreset)
	if err != nil || !compress.Effective(decision.Algorithm, decision.Preset) {
		return
	}
	local, localOK := bridge.LocalAddr().(*net.TCPAddr)
	remote, remoteOK := bridge.RemoteAddr().(*net.TCPAddr)
	if !localOK || !remoteOK || local == nil || remote == nil || !local.IP.IsLoopback() || !remote.IP.IsLoopback() {
		return
	}
	if !sendVelocityRegistration(ctx, local, remote, key, port) {
		velocityRegistrationWarning.Do(func() {
			log.Print("[HyperConduit] Velocity 压缩登记未收到确认；未登记的连接保留原版 Zlib 设置。")
		})
	}
}

func sendVelocityRegistration(ctx context.Context, local, remote *net.TCPAddr, key []byte, port int) bool {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return false
	}
	var challenge [16]byte
	if _, err := io.ReadFull(conn, challenge[:]); err != nil {
		return false
	}
	var endpoints [36]byte
	copy(endpoints[:16], local.IP.To16())
	binary.BigEndian.PutUint16(endpoints[16:18], uint16(local.Port))
	copy(endpoints[18:34], remote.IP.To16())
	binary.BigEndian.PutUint16(endpoints[34:], uint16(remote.Port))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("HyperConduit Velocity registration v1\n"))
	mac.Write(challenge[:])
	mac.Write(endpoints[:])
	if err := writePrefaceFrame(ctx, conn, append(endpoints[:], mac.Sum(nil)...)); err != nil {
		return false
	}
	var ack [1]byte
	_, err = io.ReadFull(conn, ack[:])
	return err == nil && ack[0] == 1
}
