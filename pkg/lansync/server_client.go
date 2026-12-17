// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package lansync

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anchorseek/anchorseek/pkg/keyring"
	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/store"
)

const (
	DiscoveryUDPPort   = 47788
	DiscoveryMulticast = "239.255.77.88:47788"
	DiscoveryMagic     = "ANCHORSEEK_DISCOVER_V1"
	MaxFailedAttempts  = 3
)

type DiscoveredPeer struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"` // windows | darwin | linux | android
	IP         string `json:"ip"`
	TCPPort    int    `json:"tcp_port"`
	LastSeenMS int64  `json:"last_seen_ms"`
}

type beaconPacket struct {
	Magic      string `json:"magic"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	TCPPort    int    `json:"tcp_port"`
}

// ActiveSession represents an ON-DEMAND temporary LAN sync listener.
// Zero background sockets exist when closed; automatically fuses & closes after 3 wrong password strikes.
type ActiveSession struct {
	deviceID   string
	deviceName string
	platform   string
	password   string
	st         store.Store
	vault      *keyring.Vault

	listener  net.Listener
	tcpPort   int
	failCount atomic.Int32
	fused     atomic.Bool
	cancel    context.CancelFunc

	peersMu sync.Mutex
	peers   map[string]DiscoveredPeer
}

type SyncSummary struct {
	PeerName        string `json:"peer_name"`
	MergedClusters  int    `json:"merged_clusters"`
	MergedNodes     int    `json:"merged_nodes"`
	SyncedProviders int    `json:"synced_providers"`
}

func StartOnDemandSession(
	parentCtx context.Context,
	deviceID, deviceName, platform, password string,
	st store.Store,
	vault *keyring.Vault,
	enableUDPDiscovery bool,
) (*ActiveSession, error) {
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("sync password must not be empty")
	}

	// Bind ephemeral random high TCP port
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return nil, fmt.Errorf("listen ephemeral tcp: %w", err)
	}
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithCancel(parentCtx)
	sess := &ActiveSession{
		deviceID:   deviceID,
		deviceName: deviceName,
		platform:   platform,
		password:   password,
		st:         st,
		vault:      vault,
		listener:   ln,
		tcpPort:    tcpPort,
		cancel:     cancel,
		peers:      make(map[string]DiscoveredPeer),
	}

	go sess.acceptLoop(ctx)
	if enableUDPDiscovery {
		go sess.udpDiscoveryLoop(ctx)
	}
	return sess, nil
}

func (s *ActiveSession) TCPPort() int {
	return s.tcpPort
}

func (s *ActiveSession) IsFused() bool {
	return s.fused.Load()
}

func (s *ActiveSession) FailedAttempts() int {
	return int(s.failCount.Load())
}

func (s *ActiveSession) Close() error {
	s.cancel()
	return s.listener.Close()
}

func (s *ActiveSession) DiscoveredPeers() []DiscoveredPeer {
	s.peersMu.Lock()
	defer s.peersMu.Unlock()
	now := time.Now().UnixMilli()
	var out []DiscoveredPeer
	for k, p := range s.peers {
		if now-p.LastSeenMS > 15000 {
			delete(s.peers, k)
			continue
		}
		out = append(out, p)
	}
	return out
}

func (s *ActiveSession) acceptLoop(ctx context.Context) {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				if s.fused.Load() {
					return
				}
				continue
			}
		}
		go s.handleIncomingConn(conn)
	}
}

func (s *ActiveSession) handleIncomingConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	if s.fused.Load() {
		return
	}

	aead, err := HandshakeResponder(conn, s.password)
	if err != nil {
		strikes := s.failCount.Add(1)
		if strikes >= MaxFailedAttempts {
			// 3-STRIKE BRUTE-FORCE FUSE: destroy temporary port immediately!
			s.fused.Store(true)
			_ = s.Close()
		}
		return
	}

	// Authenticated! Read peer's SyncPayload, merge locally, and send back our complete SyncPayload
	peerBytes, err := ReadEncryptedFrame(conn, aead)
	if err != nil {
		return
	}
	var peerPayload protocol.SyncPayload
	if err := json.Unmarshal(peerBytes, &peerPayload); err != nil {
		return
	}

	// Export local snapshot BEFORE or AFTER merge (exporting after merge ensures both sides converge in 1 round-trip!)
	var localProviders []protocol.ProviderConfig
	if s.vault != nil {
		localProviders = s.vault.List(false)
	}
	_, _, _ = s.st.MergeSyncPayload(peerPayload)
	if s.vault != nil && len(peerPayload.Providers) > 0 {
		_ = s.vault.MergeRemoteProviders(peerPayload.Providers, peerPayload.ForceClone)
		localProviders = s.vault.List(false)
	}

	replyPayload, err := s.st.ExportSyncPayload(s.deviceID, s.deviceName, localProviders, false)
	if err != nil {
		return
	}
	replyBytes, err := json.Marshal(replyPayload)
	if err != nil {
		return
	}
	_ = WriteEncryptedFrame(conn, aead, replyBytes)
}

// SyncWithPeer connects to a discovered peer (or manual IP:Port fallback) and performs
// bidirectional encrypted sync of API keys and SQLite ULID records.
func SyncWithPeer(
	targetAddr string,
	password string,
	deviceID, deviceName string,
	forceClone bool,
	st store.Store,
	vault *keyring.Vault,
) (*SyncSummary, error) {
	conn, err := net.DialTimeout("tcp", targetAddr, 8*time.Second)
	if err != nil {
		return nil, fmt.Errorf("connect peer %s: %w", targetAddr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	aead, err := HandshakeInitiator(conn, password)
	if err != nil {
		return nil, err
	}

	var localProviders []protocol.ProviderConfig
	if vault != nil {
		localProviders = vault.List(false)
	}
	outPayload, err := st.ExportSyncPayload(deviceID, deviceName, localProviders, forceClone)
	if err != nil {
		return nil, err
	}
	outBytes, err := json.Marshal(outPayload)
	if err != nil {
		return nil, err
	}
	if err := WriteEncryptedFrame(conn, aead, outBytes); err != nil {
		return nil, err
	}

	inBytes, err := ReadEncryptedFrame(conn, aead)
	if err != nil {
		return nil, err
	}
	var inPayload protocol.SyncPayload
	if err := json.Unmarshal(inBytes, &inPayload); err != nil {
		return nil, err
	}

	mc, mn, err := st.MergeSyncPayload(inPayload)
	if err != nil {
		return nil, err
	}
	syncedProvs := 0
	if vault != nil && len(inPayload.Providers) > 0 {
		_ = vault.MergeRemoteProviders(inPayload.Providers, false)
		syncedProvs = len(inPayload.Providers)
	}
	return &SyncSummary{
		PeerName:        inPayload.DeviceName,
		MergedClusters:  mc,
		MergedNodes:     mn,
		SyncedProviders: syncedProvs,
	}, nil
}

func (s *ActiveSession) udpDiscoveryLoop(ctx context.Context) {
	addr, err := net.ResolveUDPAddr("udp4", fmt.Sprintf("0.0.0.0:%d", DiscoveryUDPPort))
	if err != nil {
		return
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		// Still try multicast listener if broadcast port busy
		maddr, merr := net.ResolveUDPAddr("udp4", DiscoveryMulticast)
		if merr != nil {
			return
		}
		conn, err = net.ListenMulticastUDP("udp4", nil, maddr)
		if err != nil {
			return
		}
	}
	defer conn.Close()

	// Periodically broadcast presence while sync modal is open
	go func() {
		pkt := beaconPacket{
			Magic:      DiscoveryMagic,
			DeviceID:   s.deviceID,
			DeviceName: s.deviceName,
			Platform:   s.platform,
			TCPPort:    s.tcpPort,
		}
		raw, _ := json.Marshal(pkt)
		bcastAddr, _ := net.ResolveUDPAddr("udp4", fmt.Sprintf("255.255.255.255:%d", DiscoveryUDPPort))
		mcastAddr, _ := net.ResolveUDPAddr("udp4", DiscoveryMulticast)
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			if bcastAddr != nil {
				_, _ = conn.WriteToUDP(raw, bcastAddr)
			}
			if mcastAddr != nil {
				_, _ = conn.WriteToUDP(raw, mcastAddr)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	buf := make([]byte, 2048)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				continue
			}
		}
		var b beaconPacket
		if json.Unmarshal(buf[:n], &b) != nil || b.Magic != DiscoveryMagic || b.DeviceID == s.deviceID {
			continue
		}
		peerIP := src.IP.String()
		key := fmt.Sprintf("%s:%d", peerIP, b.TCPPort)
		s.peersMu.Lock()
		s.peers[key] = DiscoveredPeer{
			DeviceID:   b.DeviceID,
			DeviceName: b.DeviceName,
			Platform:   b.Platform,
			IP:         peerIP,
			TCPPort:    b.TCPPort,
			LastSeenMS: time.Now().UnixMilli(),
		}
		s.peersMu.Unlock()
	}
}

// LocalLANIPv4s returns local non-loopback IPv4 addresses for display in the manual-IP fallback bar.
func LocalLANIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if v4 := ipnet.IP.To4(); v4 != nil {
					ips = append(ips, v4.String())
				}
			}
		}
	}
	return ips
}
