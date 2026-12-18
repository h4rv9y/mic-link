package discovery

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

const (
	ServiceType   = "_miclink._tcp"
	ServiceDomain = "local."

	browseInterval = 8 * time.Second
	browseWindow   = 3500 * time.Millisecond
	offlineTTL     = 25 * time.Second
	removeTTL      = 2 * time.Minute
)

// Peer describes a discovered or manually added MicLink device on the LAN.
type Peer struct {
	ID                string
	Name              string
	IP                string
	ControlPort       int
	AudioPort         int
	Platform          string
	AppVersion        string
	ProtocolVersion   int
	Online            bool
	VirtualReady      bool
	VirtualDriverName string
	Capabilities      []string
	LastSeen          time.Time
	Manual            bool
}

// LocalInfo contains the metadata advertised by this machine over mDNS.
type LocalInfo struct {
	DeviceID          string
	DisplayName       string
	Platform          string
	AppVersion        string
	ProtocolVersion   int
	ControlPort       int
	AudioPort         int
	VirtualReady      bool
	VirtualDriverName string
}

// Service manages mDNS advertisement and LAN peer discovery.
type Service struct {
	mu       sync.Mutex
	enabled  bool
	local    LocalInfo
	peers    map[string]*Peer
	server   *zeroconf.Server
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	refreshC chan struct{}
	lastErr  string
	onChange func(peers []Peer, errMsg string)
}

// NewService creates a discovery service. Call Start to begin advertising and browsing.
func NewService(local LocalInfo, enabled bool, onChange func(peers []Peer, errMsg string)) *Service {
	return &Service{
		enabled:  enabled,
		local:    local,
		peers:    make(map[string]*Peer),
		refreshC: make(chan struct{}, 1),
		onChange: onChange,
	}
}

// Start begins mDNS registration and browsing if enabled.
func (s *Service) Start() {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	if !s.enabled {
		s.lastErr = ""
		s.mu.Unlock()
		s.emit()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.startServerLocked()
	s.wg.Add(1)
	go s.browseLoop(ctx)
	s.mu.Unlock()
	s.emit()
}

// Stop halts mDNS advertisement and browsing.
func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	srv := s.server
	s.server = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if srv != nil {
		srv.Shutdown()
	}
	s.wg.Wait()
}

// SetEnabled turns mDNS discovery on or off at runtime.
func (s *Service) SetEnabled(enabled bool) {
	s.mu.Lock()
	if s.enabled == enabled {
		s.mu.Unlock()
		return
	}
	s.enabled = enabled
	s.mu.Unlock()

	if enabled {
		s.Start()
	} else {
		s.Stop()
		s.mu.Lock()
		s.lastErr = ""
		s.mu.Unlock()
		s.emit()
	}
}

// UpdateLocal updates advertised metadata and re-registers the mDNS record if active.
func (s *Service) UpdateLocal(local LocalInfo) {
	s.mu.Lock()
	s.local = local
	active := s.cancel != nil && s.enabled
	if active {
		if s.server != nil {
			s.server.Shutdown()
			s.server = nil
		}
		s.startServerLocked()
	}
	s.mu.Unlock()
}

// Refresh triggers an immediate mDNS browse pass.
func (s *Service) Refresh() {
	select {
	case s.refreshC <- struct{}{}:
	default:
	}
}

// UpsertManualPeer inserts or updates a peer discovered through manual IP probe.
func (s *Service) UpsertManualPeer(peer Peer) {
	if peer.ID == "" {
		peer.ID = "manual-" + peer.IP
	}
	peer.Manual = true
	peer.Online = true
	peer.LastSeen = time.Now()

	s.mu.Lock()
	cp := peer
	s.peers[peer.ID] = &cp
	s.mu.Unlock()
	s.emit()
}

// Peers returns a sorted snapshot of discovered peers (online first, then by name).
func (s *Service) Peers() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotPeersLocked()
}

// StatusError returns the most recent mDNS error message, if any.
func (s *Service) StatusError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

func (s *Service) startServerLocked() {
	instance := sanitizeInstanceName(s.local.DisplayName, s.local.DeviceID)
	txt := buildTXTRecords(s.local)
	srv, err := zeroconf.Register(instance, ServiceType, ServiceDomain, s.local.ControlPort, txt, nil)
	if err != nil {
		s.lastErr = fmt.Sprintf("mDNS 广播不可用（%v），仍可手动输入 IP 连接", err)
		return
	}
	s.server = srv
	s.lastErr = ""
}

func (s *Service) browseLoop(ctx context.Context) {
	defer s.wg.Done()

	s.runBrowseOnce(ctx)

	browseTicker := time.NewTicker(browseInterval)
	pruneTicker := time.NewTicker(5 * time.Second)
	defer browseTicker.Stop()
	defer pruneTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.refreshC:
			s.runBrowseOnce(ctx)
		case <-browseTicker.C:
			s.runBrowseOnce(ctx)
		case <-pruneTicker.C:
			if s.pruneStale() {
				s.emit()
			}
		}
	}
}

func (s *Service) runBrowseOnce(parent context.Context) {
	resolver, err := zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4))
	if err != nil {
		s.mu.Lock()
		s.lastErr = fmt.Sprintf("mDNS 发现不可用（%v），可手动输入 IP 连接", err)
		s.mu.Unlock()
		s.emit()
		return
	}

	browseCtx, cancel := context.WithTimeout(parent, browseWindow)
	defer cancel()

	entries := make(chan *zeroconf.ServiceEntry, 32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for entry := range entries {
			if s.ingestEntry(entry) {
				s.emit()
			}
		}
	}()

	if err := resolver.Browse(browseCtx, ServiceType, ServiceDomain, entries); err != nil {
		s.mu.Lock()
		s.lastErr = fmt.Sprintf("mDNS 搜索失败（%v），可手动输入 IP 连接", err)
		s.mu.Unlock()
		s.emit()
		<-done
		return
	}

	<-browseCtx.Done()
	<-done

	s.mu.Lock()
	if s.server != nil {
		s.lastErr = ""
	}
	s.mu.Unlock()
	if s.pruneStale() {
		s.emit()
	}
}

func (s *Service) ingestEntry(entry *zeroconf.ServiceEntry) bool {
	if entry == nil {
		return false
	}
	txt := parseTXTRecords(entry.Text)
	id := strings.TrimSpace(txt["id"])
	if id == "" {
		id = strings.TrimSpace(entry.Instance)
	}
	if id == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if id == s.local.DeviceID {
		return false
	}

	ip := pickBestIPv4(entry.AddrIPv4)
	if ip == "" {
		return false
	}

	name := strings.TrimSpace(txt["name"])
	if name == "" {
		name = strings.TrimSpace(entry.Instance)
	}
	platform := strings.TrimSpace(txt["os"])
	if platform == "" {
		platform = "Unknown"
	}
	ctrlPort := entry.Port
	if p, err := strconv.Atoi(txt["port"]); err == nil && p > 0 {
		ctrlPort = p
	}
	audioPort := 5000
	if p, err := strconv.Atoi(txt["aport"]); err == nil && p > 0 {
		audioPort = p
	}
	protoVer := 1
	if v, err := strconv.Atoi(txt["proto"]); err == nil && v > 0 {
		protoVer = v
	}
	virtualReady := txt["vr"] == "1" || strings.EqualFold(txt["vr"], "true")
	virtualDriver := strings.TrimSpace(txt["vdrv"])
	if virtualDriver == "" {
		if platform == "macOS" {
			virtualDriver = "BlackHole 2ch"
		} else {
			virtualDriver = "VB-CABLE"
		}
	}
	var caps []string
	if rawCaps := strings.TrimSpace(txt["caps"]); rawCaps != "" {
		for _, c := range strings.Split(rawCaps, ",") {
			if c = strings.TrimSpace(c); c != "" {
				caps = append(caps, c)
			}
		}
	}

	now := time.Now()
	prev, exists := s.peers[id]
	updated := &Peer{
		ID:                id,
		Name:              name,
		IP:                ip,
		ControlPort:       ctrlPort,
		AudioPort:         audioPort,
		Platform:          platform,
		AppVersion:        txt["ver"],
		ProtocolVersion:   protoVer,
		Online:            true,
		VirtualReady:      virtualReady,
		VirtualDriverName: virtualDriver,
		Capabilities:      caps,
		LastSeen:          now,
		Manual:            exists && prev.Manual,
	}
	s.peers[id] = updated

	if !exists {
		return true
	}
	return prev.Name != updated.Name ||
		prev.IP != updated.IP ||
		prev.ControlPort != updated.ControlPort ||
		prev.Platform != updated.Platform ||
		prev.Online != updated.Online ||
		prev.VirtualReady != updated.VirtualReady ||
		prev.VirtualDriverName != updated.VirtualDriverName
}

func (s *Service) pruneStale() bool {
	now := time.Now()
	changed := false

	s.mu.Lock()
	for id, peer := range s.peers {
		if peer.Manual {
			continue
		}
		age := now.Sub(peer.LastSeen)
		if age > removeTTL {
			delete(s.peers, id)
			changed = true
		} else if age > offlineTTL && peer.Online {
			peer.Online = false
			changed = true
		}
	}
	s.mu.Unlock()
	return changed
}

func (s *Service) snapshotPeersLocked() []Peer {
	out := make([]Peer, 0, len(s.peers))
	for _, p := range s.peers {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].Name != out[j].Name {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Service) emit() {
	if s.onChange == nil {
		return
	}
	s.mu.Lock()
	peers := s.snapshotPeersLocked()
	errMsg := s.lastErr
	s.mu.Unlock()
	s.onChange(peers, errMsg)
}

func buildTXTRecords(local LocalInfo) []string {
	vr := "0"
	caps := "send,recv"
	if local.VirtualReady {
		vr = "1"
		caps = "send,recv,vmic"
	}
	return []string{
		"id=" + local.DeviceID,
		"name=" + local.DisplayName,
		"os=" + local.Platform,
		"ver=" + local.AppVersion,
		"proto=" + strconv.Itoa(local.ProtocolVersion),
		"port=" + strconv.Itoa(local.ControlPort),
		"aport=" + strconv.Itoa(local.AudioPort),
		"vr=" + vr,
		"vdrv=" + local.VirtualDriverName,
		"caps=" + caps,
	}
}

func parseTXTRecords(records []string) map[string]string {
	m := make(map[string]string, len(records))
	for _, rec := range records {
		k, v, ok := strings.Cut(rec, "=")
		if ok {
			m[strings.TrimSpace(k)] = v
		}
	}
	return m
}

func sanitizeInstanceName(displayName, deviceID string) string {
	shortID := deviceID
	if len(shortID) > 6 {
		shortID = shortID[:6]
	}
	base := strings.TrimSpace(displayName)
	if base == "" {
		base = "MicLink"
	}
	// Strip characters that can confuse DNS-SD labels.
	base = strings.Map(func(r rune) rune {
		if r == '.' || r < 0x20 || r == 0x7f {
			return '-'
		}
		return r
	}, base)
	instance := fmt.Sprintf("%s-%s", base, shortID)
	if len(instance) > 60 {
		instance = instance[:60]
	}
	return instance
}

func pickBestIPv4(ips []net.IP) string {
	var fallback string
	for _, raw := range ips {
		ip := raw.To4()
		if ip == nil {
			continue
		}
		if ip.IsLoopback() {
			if fallback == "" {
				fallback = ip.String()
			}
			continue
		}
		if ip.IsLinkLocalUnicast() {
			if fallback == "" {
				fallback = ip.String()
			}
			continue
		}
		return ip.String()
	}
	return fallback
}
