package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/h4rv9y/mic-link/internal/protocol"
)

const (
	maxControlLineBytes = 64 * 1024
	controlWriteTimeout = 5 * time.Second
	probeDialTimeout    = 3 * time.Second
)

// ControlConn wraps a framed JSON-lines TCP control connection.
type ControlConn struct {
	conn    net.Conn
	reader  *bufio.Reader
	writeMu sync.Mutex
	closed  sync.Once
}

// WrapControlConn wraps an established TCP connection.
func WrapControlConn(conn net.Conn) *ControlConn {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(15 * time.Second)
	}
	return &ControlConn{
		conn:   conn,
		reader: bufio.NewReaderSize(conn, 8192),
	}
}

// DialControl opens a TCP control connection to host:port.
func DialControl(ctx context.Context, host string, port int) (*ControlConn, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", addr)
	if err != nil {
		// Fall back to generic tcp if ipv6/hostname resolution is needed.
		conn, err = dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
	}
	return WrapControlConn(conn), nil
}

// RemoteIP returns the remote peer's IP address string without port.
func (c *ControlConn) RemoteIP() string {
	if c == nil || c.conn == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(c.conn.RemoteAddr().String())
	if err != nil {
		return c.conn.RemoteAddr().String()
	}
	return host
}

// RemoteAddr returns the raw remote net.Addr.
func (c *ControlConn) RemoteAddr() net.Addr {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.RemoteAddr()
}

// Send marshals and writes one ControlMessage safely from any goroutine.
func (c *ControlConn) Send(msg protocol.ControlMessage) error {
	if msg.ProtocolVersion == 0 {
		msg.ProtocolVersion = protocol.ProtocolVersion
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(controlWriteTimeout))
	_, err = c.conn.Write(data)
	return err
}

// Receive reads one ControlMessage with an optional timeout (0 disables deadline).
func (c *ControlConn) Receive(timeout time.Duration) (protocol.ControlMessage, error) {
	if timeout > 0 {
		_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	} else {
		_ = c.conn.SetReadDeadline(time.Time{})
	}
	line, err := readLineLimited(c.reader, maxControlLineBytes)
	if err != nil {
		return protocol.ControlMessage{}, err
	}
	var msg protocol.ControlMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return protocol.ControlMessage{}, fmt.Errorf("control: invalid json message: %w", err)
	}
	return msg, nil
}

// Close closes the underlying TCP connection once.
func (c *ControlConn) Close() error {
	var err error
	c.closed.Do(func() {
		if c.conn != nil {
			err = c.conn.Close()
		}
	})
	return err
}

func readLineLimited(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		frag, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		buf = append(buf, frag...)
		if len(buf) > limit {
			return nil, errors.New("control: message exceeds max size")
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

// ProbePeer connects to host:port, sends ProbeRequest, and returns the remote device's metadata.
func ProbePeer(ctx context.Context, host string, port int, localReq protocol.ControlMessage) (protocol.ControlMessage, error) {
	probeCtx, cancel := context.WithTimeout(ctx, probeDialTimeout)
	defer cancel()

	cc, err := DialControl(probeCtx, host, port)
	if err != nil {
		return protocol.ControlMessage{}, err
	}
	defer cc.Close()

	localReq.Type = protocol.TypeProbeRequest
	localReq.ProtocolVersion = protocol.ProtocolVersion
	if err := cc.Send(localReq); err != nil {
		return protocol.ControlMessage{}, err
	}
	resp, err := cc.Receive(probeDialTimeout)
	if err != nil {
		return protocol.ControlMessage{}, err
	}
	if resp.Type != protocol.TypeProbeResponse {
		return protocol.ControlMessage{}, fmt.Errorf("unexpected probe response type %q", resp.Type)
	}
	return resp, nil
}

// ControlServer listens for inbound TCP control connections.
type ControlServer struct {
	listener net.Listener
	port     int
	wg       sync.WaitGroup
	closeMu  sync.Mutex
	closed   bool
}

// ListenControl starts a TCP listener on port (0 chooses an ephemeral port).
func ListenControl(port int, handler func(*ControlConn)) (*ControlServer, error) {
	addr := fmt.Sprintf(":%d", port)
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		// Fall back to dual-stack if tcp4 fails on unusual setups.
		ln, err = net.Listen("tcp", addr)
		if err != nil {
			return nil, formatPortError("TCP 控制端口", port, err)
		}
	}

	actualPort := port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}

	srv := &ControlServer{
		listener: ln,
		port:     actualPort,
	}

	srv.wg.Add(1)
	go func() {
		defer srv.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				srv.closeMu.Lock()
				closed := srv.closed
				srv.closeMu.Unlock()
				if closed || errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			go handler(WrapControlConn(conn))
		}
	}()

	return srv, nil
}

// Port returns the bound TCP port.
func (s *ControlServer) Port() int {
	if s == nil {
		return 0
	}
	return s.port
}

// Close stops accepting new control connections.
func (s *ControlServer) Close() error {
	if s == nil {
		return nil
	}
	s.closeMu.Lock()
	if s.closed {
		s.closeMu.Unlock()
		return nil
	}
	s.closed = true
	s.closeMu.Unlock()

	err := s.listener.Close()
	s.wg.Wait()
	return err
}

// IsAddrInUse checks whether err indicates a port conflict.
func IsAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "only one usage of each socket address")
}

func formatPortError(label string, port int, err error) error {
	if IsAddrInUse(err) {
		return fmt.Errorf("%s %d 已被占用（可能与旧版 MicLink 或其他程序冲突）", label, port)
	}
	return fmt.Errorf("无法监听 %s %d：%w", label, port, err)
}

// IsCleanEOF reports whether err is an expected connection close.
func IsCleanEOF(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}
