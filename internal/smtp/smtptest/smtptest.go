// Package smtptest provides a minimal in-process SMTP server for tests. It
// captures the envelope and DATA of one message and optionally performs
// STARTTLS with a self-signed certificate.
package smtptest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// Stub is a minimal SMTP server capturing a single message.
type Stub struct {
	t       *testing.T
	ln      net.Listener
	tlsCert *tls.Certificate

	mu    sync.Mutex
	from  string
	rcpts []string
	auth  string
	data  []byte
}

// New starts a stub on 127.0.0.1 with a random port. When useTLS is set it
// generates a self-signed certificate and advertises STARTTLS.
func New(t *testing.T, useTLS bool) *Stub {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &Stub{t: t, ln: ln}
	if useTLS {
		cert := selfSignedCert(t, "127.0.0.1")
		s.tlsCert = &cert
	}
	go s.serve()
	return s
}

func (s *Stub) serve() {
	conn, err := s.ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	s.handle(conn)
}

func (s *Stub) handle(conn net.Conn) {
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)

	writeLine := func(line string) {
		if _, err := bw.WriteString(line + "\r\n"); err != nil {
			s.t.Errorf("server write: %v", err)
		}
		bw.Flush()
	}
	readLine := func() string {
		line, err := br.ReadString('\n')
		if err != nil {
			return ""
		}
		return strings.TrimRight(line, "\r\n")
	}

	writeLine("220 stub SMTP ready")
	for {
		line := readLine()
		if line == "" {
			return
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			if s.tlsCert != nil {
				writeLine("250-stub")
				writeLine("250-STARTTLS")
				writeLine("250 AUTH PLAIN")
			} else {
				writeLine("250-stub")
				writeLine("250 AUTH PLAIN")
			}
		case strings.HasPrefix(upper, "STARTTLS"):
			writeLine("220 ready for TLS")
			tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{*s.tlsCert}})
			if err := tlsConn.Handshake(); err != nil {
				s.t.Errorf("server TLS handshake: %v", err)
				return
			}
			br.Reset(tlsConn)
			bw.Reset(tlsConn)
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			s.mu.Lock()
			s.auth = line
			s.mu.Unlock()
			writeLine("235 authenticated")
		case strings.HasPrefix(upper, "MAIL FROM"):
			s.mu.Lock()
			s.from = line
			s.mu.Unlock()
			writeLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO"):
			s.mu.Lock()
			s.rcpts = append(s.rcpts, line)
			s.mu.Unlock()
			writeLine("250 OK")
		case upper == "DATA":
			writeLine("354 send data")
			var sb strings.Builder
			for {
				l, err := br.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				sb.WriteString(l)
			}
			s.mu.Lock()
			s.data = []byte(sb.String())
			s.mu.Unlock()
			writeLine("250 queued")
		case upper == "QUIT":
			writeLine("221 bye")
			return
		default:
			writeLine("502 not implemented")
		}
	}
}

// Addr returns the listening address (host:port).
func (s *Stub) Addr() string { return s.ln.Addr().String() }

// Port returns the TCP port.
func (s *Stub) Port() int {
	_, port, _ := net.SplitHostPort(s.Addr())
	n := 0
	for _, b := range []byte(port) {
		n = n*10 + int(b-'0')
	}
	return n
}

// From, Rcpts, Auth, Data return the captured envelope/message.
func (s *Stub) From() string { s.mu.Lock(); defer s.mu.Unlock(); return s.from }
func (s *Stub) Rcpts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]string, len(s.rcpts))
	copy(cp, s.rcpts)
	return cp
}
func (s *Stub) Auth() string { s.mu.Lock(); defer s.mu.Unlock(); return s.auth }
func (s *Stub) Data() []byte { s.mu.Lock(); defer s.mu.Unlock(); return s.data }

// CertPool returns a pool trusting the stub's self-signed certificate (nil when
// STARTTLS is not enabled), for use as the client's RootCAs.
func (s *Stub) CertPool() *x509.CertPool {
	if s.tlsCert == nil {
		return nil
	}
	parsed, err := x509.ParseCertificate(s.tlsCert.Certificate[0])
	if err != nil {
		s.t.Fatalf("parse cert: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return pool
}

// Close stops listening.
func (s *Stub) Close() error { return s.ln.Close() }

func selfSignedCert(t *testing.T, host string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		IPAddresses:  []net.IP{net.ParseIP(host)},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
