package email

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
	"testing"
	"time"

	"github.com/wneessen/go-mail"
)

// implicitTLSServer is a minimal SMTP server that speaks TLS from the first byte, like smtp.mx.cloudflare.net:465.
func implicitTLSServer(t *testing.T) (port int, roots *x509.CertPool, received <-chan string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	roots = x509.NewCertPool()
	roots.AddCert(cert)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		r, w := bufio.NewReader(conn), conn
		reply := func(s string) { _, _ = w.Write([]byte(s + "\r\n")) }
		reply("220 localhost ESMTP")
		var body strings.Builder
		for inData := false; ; {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					got <- body.String()
					reply("250 2.0.0 Ok")
				} else {
					body.WriteString(line)
				}
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"):
				reply("250-localhost\r\n250 AUTH PLAIN")
			case strings.HasPrefix(cmd, "AUTH PLAIN"):
				reply("235 2.7.0 Authentication successful")
			case cmd == "DATA":
				inData = true
				reply("354 go ahead")
			case cmd == "QUIT":
				reply("221 bye")
				return
			default:
				reply("250 Ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, roots, got
}

func testMessage(t *testing.T) *mail.Msg {
	t.Helper()
	m := mail.NewMsg()
	if err := m.From("firm@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := m.To("client@example.com"); err != nil {
		t.Fatal(err)
	}
	m.Subject("implicit TLS")
	m.SetBodyString(mail.TypeTextPlain, "hello over 465")
	return m
}

// sendVia dials the test server with the options production chooses for config, redirected to the test port and CA.
func sendVia(t *testing.T, config *SMTPConfig, port int, roots *x509.CertPool) error {
	t.Helper()
	opts := append(smtpTLSOptions(config),
		mail.WithPort(port),
		mail.WithTimeout(2*time.Second),
		mail.WithSMTPAuth(mail.SMTPAuthPlain), mail.WithUsername("api_token"), mail.WithPassword("synthetic"),
		mail.WithTLSConfig(&tls.Config{ServerName: "localhost", RootCAs: roots, MinVersion: tls.VersionTLS12}),
	)
	client, err := mail.NewClient("localhost", opts...)
	if err != nil {
		return err
	}
	return client.DialAndSend(testMessage(t))
}

func TestSMTPPort465UsesImplicitTLS(t *testing.T) {
	port, roots, received := implicitTLSServer(t)
	// UseTLS false on purpose: port 465 means TLS from connect regardless.
	if err := sendVia(t, &SMTPConfig{Host: "localhost", Port: 465}, port, roots); err != nil {
		t.Fatalf("send over implicit TLS: %v", err)
	}
	select {
	case body := <-received:
		if !strings.Contains(body, "hello over 465") {
			t.Fatalf("server got unexpected body: %q", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server received no message")
	}
}

func TestSMTPStartTLSCannotReachImplicitTLSServer(t *testing.T) {
	// The pre-fix behavior: a plaintext greeting is expected, so an implicit-TLS server is unreachable.
	port, roots, _ := implicitTLSServer(t)
	if err := sendVia(t, &SMTPConfig{Host: "localhost", Port: 587, UseTLS: true}, port, roots); err == nil {
		t.Fatal("STARTTLS client unexpectedly delivered to an implicit-TLS server")
	}
}

func TestSMTPTLSOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  SMTPConfig
		want int
	}{
		{"465 implicit TLS", SMTPConfig{Host: "h", Port: 465}, 2},
		{"587 STARTTLS", SMTPConfig{Host: "h", Port: 587, UseTLS: true}, 2},
		{"25 plaintext", SMTPConfig{Host: "h", Port: 25}, 0},
	} {
		if got := len(smtpTLSOptions(&tc.cfg)); got != tc.want {
			t.Errorf("%s: %d options, want %d", tc.name, got, tc.want)
		}
	}
}
