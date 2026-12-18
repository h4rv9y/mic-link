package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/h4rv9y/mic-link/internal/protocol"
)

// TransferStats captures live UDP transfer rate and cumulative totals.
type TransferStats struct {
	BytesTotal  uint64
	BytesPerSec float64
	Packets     uint64
}

type rateMeter struct {
	mu           sync.Mutex
	totalBytes   uint64
	totalPackets uint64
	windowStart  time.Time
	windowBytes  uint64
	bytesPerSec  float64
}

func newRateMeter() *rateMeter {
	return &rateMeter{windowStart: time.Now()}
}

func (m *rateMeter) Add(n int) {
	now := time.Now()
	m.mu.Lock()
	m.totalBytes += uint64(n)
	m.totalPackets++
	m.windowBytes += uint64(n)
	elapsed := now.Sub(m.windowStart)
	if elapsed >= 500*time.Millisecond {
		instant := float64(m.windowBytes) / elapsed.Seconds()
		if m.bytesPerSec == 0 {
			m.bytesPerSec = instant
		} else {
			m.bytesPerSec = m.bytesPerSec*0.5 + instant*0.5
		}
		m.windowStart = now
		m.windowBytes = 0
	}
	m.mu.Unlock()
}

func (m *rateMeter) Snapshot() TransferStats {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	elapsed := now.Sub(m.windowStart)
	rate := m.bytesPerSec
	if elapsed >= 1500*time.Millisecond && m.windowBytes == 0 {
		rate = 0
	} else if rate == 0 && elapsed > 50*time.Millisecond && m.windowBytes > 0 {
		rate = float64(m.windowBytes) / elapsed.Seconds()
	}
	return TransferStats{
		BytesTotal:  m.totalBytes,
		BytesPerSec: rate,
		Packets:     m.totalPackets,
	}
}

// UDPSender streams framed PCM16 audio packets over UDP to a single remote receiver.
type UDPSender struct {
	conn      *net.UDPConn
	sessionID uint64

	mu         sync.Mutex
	seq        uint32
	mediaTS    uint64
	encodeBuf  []byte
	closed     bool
	meter      *rateMeter
	remoteAddr string
}

// NewUDPSender creates a UDP sender bound for host:port with the given sessionID.
func NewUDPSender(host string, port int, sessionID uint64) (*UDPSender, error) {
	raddr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		raddr, err = net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, fmt.Errorf("解析音频目标地址失败: %w", err)
		}
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, fmt.Errorf("建立 UDP 音频通道失败: %w", err)
	}
	_ = conn.SetWriteBuffer(256 * 1024)
	return &UDPSender{
		conn:       conn,
		sessionID:  sessionID,
		encodeBuf:  make([]byte, 0, protocol.PacketHeaderSize+protocol.FrameBytesPCM16),
		meter:      newRateMeter(),
		remoteAddr: raddr.String(),
	}, nil
}

// SendPCM16 encodes one 10ms PCM16LE frame into a UDP packet and transmits it.
func (s *UDPSender) SendPCM16(pcm16 []byte) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return net.ErrClosed
	}
	seq := s.seq
	ts := s.mediaTS
	s.seq++
	s.mediaTS += protocol.FrameSamples

	pkt, err := protocol.EncodePacket(s.encodeBuf[:0], protocol.AudioPacket{
		Version:        protocol.ProtocolVersion,
		MessageType:    protocol.PacketTypeAudio,
		SessionID:      s.sessionID,
		Sequence:       seq,
		MediaTimestamp: ts,
		Payload:        pcm16,
	})
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.encodeBuf = pkt
	n, err := s.conn.Write(pkt)
	s.mu.Unlock()

	if err != nil {
		return err
	}
	s.meter.Add(n)
	return nil
}

// Stats returns current transfer rate and cumulative bytes sent.
func (s *UDPSender) Stats() TransferStats {
	if s == nil {
		return TransferStats{}
	}
	return s.meter.Snapshot()
}

// RemoteAddr returns the destination UDP address string.
func (s *UDPSender) RemoteAddr() string {
	if s == nil {
		return ""
	}
	return s.remoteAddr
}

// Close closes the UDP sender socket.
func (s *UDPSender) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conn := s.conn
	s.mu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}

// UDPReceiver listens on a local UDP port and filters incoming frames by session ID and peer IP.
type UDPReceiver struct {
	conn      *net.UDPConn
	localPort int
	meter     *rateMeter

	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

// NewUDPReceiver binds listenPort (0 picks an ephemeral port) for incoming UDP audio.
func NewUDPReceiver(listenPort int) (*UDPReceiver, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: listenPort})
	if err != nil {
		return nil, formatPortError("UDP 音频端口", listenPort, err)
	}
	_ = conn.SetReadBuffer(256 * 1024)
	actualPort := listenPort
	if laddr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		actualPort = laddr.Port
	}
	return &UDPReceiver{
		conn:      conn,
		localPort: actualPort,
		meter:     newRateMeter(),
	}, nil
}

// LocalPort returns the bound UDP port number.
func (r *UDPReceiver) LocalPort() int {
	if r == nil {
		return 0
	}
	return r.localPort
}

// Start begins reading UDP datagrams until ctx is canceled or Close is called.
// Packets not matching expectedSessionID or expectedPeerIP are silently dropped.
func (r *UDPReceiver) Start(ctx context.Context, expectedSessionID uint64, expectedPeerIP string, onAudio func(seq uint32, pcm16 []byte)) {
	var allowedIP net.IP
	if expectedPeerIP != "" {
		allowedIP = net.ParseIP(expectedPeerIP)
	}

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		buf := make([]byte, protocol.MaxDatagramSize+64)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}

			_ = r.conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
			n, src, err := r.conn.ReadFromUDP(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					continue
				}
				r.mu.Lock()
				closed := r.closed
				r.mu.Unlock()
				if closed || errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}

			if allowedIP != nil && src != nil && !ipsMatch(allowedIP, src.IP) {
				continue
			}

			pkt, err := protocol.DecodePacket(buf[:n])
			if err != nil {
				continue
			}
			if pkt.SessionID != expectedSessionID {
				continue
			}
			if pkt.MessageType != protocol.PacketTypeAudio || len(pkt.Payload) != protocol.FrameBytesPCM16 {
				continue
			}

			r.meter.Add(n)
			if onAudio != nil {
				onAudio(pkt.Sequence, pkt.Payload)
			}
		}
	}()
}

// Stats returns current receive rate and cumulative bytes received.
func (r *UDPReceiver) Stats() TransferStats {
	if r == nil {
		return TransferStats{}
	}
	return r.meter.Snapshot()
}

// Close closes the UDP socket and waits for the read goroutine to exit.
func (r *UDPReceiver) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	conn := r.conn
	r.mu.Unlock()

	var err error
	if conn != nil {
		err = conn.Close()
	}
	r.wg.Wait()
	return err
}

func ipsMatch(a, b net.IP) bool {
	if a == nil || b == nil {
		return true
	}
	if a.Equal(b) {
		return true
	}
	// Allow IPv4/IPv6 loopback equivalence during local testing.
	if a.IsLoopback() && b.IsLoopback() {
		return true
	}
	return false
}
