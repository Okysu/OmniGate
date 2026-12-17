package gateway

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
	"omnigate/internal/platform/netguard"
)

const quicProtocol = "omnigate-edge-v1"
const quicName = "edge.omnigate.invalid"

func validTransport(mode string, port int) bool {
	switch mode {
	case "", "auto", "quic", "h2", "ws":
	default:
		return false
	}
	return port >= 0 && port <= 65535 && (mode != "quic" || port != 0)
}

func (n EdgeNode) usesQUIC() bool {
	return !n.Disabled && n.UDPPort > 0 && (n.Transport == "" || n.Transport == "auto" || n.Transport == "quic")
}

// The Edge sends this short-lived deployment certificate only over its
// authenticated HTTPS heartbeat. Each Master trusts just this leaf.
func edgeCertificate() (tls.Certificate, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{quicName}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, pub, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

// Bind the Master proof to this TLS session. The secret never travels over UDP.
func linkProof(c *quic.Conn, secret string) ([]byte, error) {
	state := c.ConnectionState().TLS
	b, err := state.ExportKeyingMaterial("EXPORTER-OmniGate-Edge-v1", nil, 32)
	if err != nil {
		return nil, err
	}
	return []byte(proof(secret, "reverse:"+string(b))), nil
}

type quicLink struct {
	hints  bodyHints
	conn   *quic.Conn
	active atomic.Int64
}

func (l *quicLink) drain() {
	if l == nil {
		return
	}
	go func() {
		for l.active.Load() > 0 && l.conn.Context().Err() == nil {
			time.Sleep(time.Second)
		}
		_ = l.conn.CloseWithError(0, "retired")
	}()
}

type quicTurn struct {
	*quic.Stream
	link *quicLink
	once sync.Once
}

func (s *quicTurn) Close() error {
	s.once.Do(func() {
		s.CancelRead(0)
		_ = s.Stream.Close()
		if s.link != nil {
			s.link.active.Add(-1)
		}
	})
	return nil
}

func (sites edgeSites) listenQUIC(ctx context.Context, addr string) (*quic.Listener, error) {
	cert, err := edgeCertificate()
	if err != nil {
		return nil, err
	}
	listener, err := quic.ListenAddr(addr, &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{quicProtocol}, MinVersion: tls.VersionTLS13}, &quic.Config{
		MaxIncomingStreams: 1, MaxIncomingUniStreams: -1, MaxIdleTimeout: 15 * time.Second, HandshakeIdleTimeout: 4 * time.Second, Tracer: newStreamTrace,
	})
	if err != nil {
		return nil, err
	}
	for _, w := range sites {
		w.cert = base64.StdEncoding.EncodeToString(cert.Certificate[0])
	}
	go func() {
		slots := make(chan struct{}, 16)
		for {
			conn, err := listener.Accept(ctx)
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); sites.bindMaster(ctx, conn) }()
			default:
				_ = conn.CloseWithError(1, "busy")
			}
		}
	}()
	return listener, nil
}

func (sites edgeSites) bindMaster(ctx context.Context, c *quic.Conn) {
	ok := false
	defer func() {
		if !ok {
			_ = c.CloseWithError(1, "authentication failed")
		}
	}()
	check, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	st, err := c.AcceptStream(check)
	if err != nil {
		return
	}
	_ = st.SetDeadline(time.Now().Add(4 * time.Second))
	defer st.Close()
	defer st.CancelRead(0)
	var token [64]byte
	if _, err = io.ReadFull(st, token[:]); err != nil {
		return
	}
	for _, w := range sites {
		want, err := linkProof(c, w.secret)
		if err != nil || !hmac.Equal(want, token[:]) {
			continue
		}
		if _, err = st.Write([]byte{1}); err != nil {
			return
		}
		l := &quicLink{conn: c}
		w.meter.quic.Swap(l).drain()
		ok = true
		go func() { <-c.Context().Done(); w.meter.quic.CompareAndSwap(l, nil) }()
		return
	}
}

type reverseOffer struct {
	node       EdgeNode
	cert, host string
	next       http.Handler
}

func (s *EdgeManager) offerQUIC(r *http.Request, node EdgeNode, next http.Handler) {
	cert := r.Header.Get("X-Edge-Certificate")
	if !node.usesQUIC() || cert == "" || len(cert) > 2048 {
		return
	}
	select {
	case s.offers <- reverseOffer{node, cert, r.Host, next}:
	default:
	}
}

// Keep connection lifetime separate from the HTTP heartbeat that introduced it.
func (s *EdgeManager) RunQUIC(ctx context.Context) {
	type running struct {
		cancel context.CancelFunc
		done   chan struct{}
		node   EdgeNode
		cert   string
	}
	links := map[string]running{}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	defer func() {
		for _, l := range links {
			l.cancel()
			<-l.done
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if len(links) == 0 {
				continue
			}
			snapshot, err := s.snapshot(ctx)
			if err != nil {
				continue
			}
			for id, l := range links {
				keep := false
				for _, n := range snapshot.nodes {
					if n.ID == id && n.usesQUIC() && n.Secret == l.node.Secret && n.BaseURL == l.node.BaseURL && n.UDPPort == l.node.UDPPort {
						keep = true
						break
					}
				}
				if !keep {
					l.cancel()
					delete(links, id)
				}
			}
		case o := <-s.offers:
			if l, ok := links[o.node.ID]; ok {
				select {
				case <-l.done:
				default:
					if l.cert == o.cert && l.node.Secret == o.node.Secret && l.node.BaseURL == o.node.BaseURL && l.node.UDPPort == o.node.UDPPort {
						continue
					}
					l.cancel()
				}
			}
			life, cancel := context.WithCancel(ctx)
			l := running{cancel, make(chan struct{}), o.node, o.cert}
			links[o.node.ID] = l
			go func() {
				defer close(l.done)
				defer cancel()
				if err := s.reverseQUIC(life, o); err != nil && life.Err() == nil {
					slog.Debug("edge QUIC unavailable", "node", o.node.ID, "error", err)
				}
			}()
		}
	}
}
func (s *EdgeManager) reverseQUIC(ctx context.Context, o reverseOffer) error {
	dial, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u, err := url.Parse(o.node.BaseURL)
	if err != nil {
		return err
	}
	ips, err := net.DefaultResolver.LookupNetIP(dial, "ip", u.Hostname())
	if err != nil {
		return err
	}
	for _, ip := range ips {
		if !netguard.IsPublic(ip) {
			continue
		}
		address := net.JoinHostPort(ip.String(), strconv.Itoa(o.node.UDPPort))
		return s.connectQUIC(ctx, dial, address, o)
	}
	return netguard.ErrBlocked
}
func (s *EdgeManager) connectQUIC(ctx, dial context.Context, addr string, o reverseOffer) error {
	raw, err := base64.StdEncoding.DecodeString(o.cert)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(raw)
	if err != nil {
		return err
	}
	if leaf.IsCA {
		return errors.New("expected edge leaf")
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	c, err := quic.DialAddr(dial, addr, &tls.Config{RootCAs: roots, ServerName: quicName, NextProtos: []string{quicProtocol}, MinVersion: tls.VersionTLS13}, &quic.Config{MaxIncomingStreams: 32, MaxIncomingUniStreams: -1, KeepAlivePeriod: 4 * time.Second, MaxIdleTimeout: 15 * time.Second})
	if err != nil {
		return err
	}
	defer c.CloseWithError(0, "closed")
	token, err := linkProof(c, o.node.Secret)
	if err != nil {
		return err
	}
	st, err := c.OpenStream()
	if err != nil {
		return err
	}
	_ = st.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err = st.Write(token); err != nil {
		return err
	}
	_ = st.Close()
	var ack [1]byte
	if _, err = io.ReadFull(st, ack[:]); err != nil || ack[0] != 1 {
		return errors.New("edge rejected QUIC")
	}
	for {
		stream, err := c.AcceptStream(ctx)
		if err != nil {
			return err
		}
		go func() {
			turn := &quicTurn{Stream: stream}
			defer turn.Close()
			defer func() {
				if v := recover(); v != nil && v != http.ErrAbortHandler {
					slog.Error("edge QUIC turn panic")
				}
			}()
			snapshot, err := s.snapshot(ctx)
			if err != nil {
				return
			}
			for _, n := range snapshot.nodes {
				if n.ID == o.node.ID && n.usesQUIC() && n.BaseURL == o.node.BaseURL && n.UDPPort == o.node.UDPPort && hmac.Equal([]byte(n.Secret), []byte(o.node.Secret)) {
					serveTurn(ctx, &muxWire{Conn: turn}, n, o.host, o.next)
					return
				}
			}
			_ = c.CloseWithError(1, "grant changed")
		}()
	}
}
