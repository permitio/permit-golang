package permit

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/validate"
)

// tlsTestServer is an https server that speaks HTTP/2, whose certificate the authority of
// httptest signs, and that answers each request with an object whose key is the last segment of
// its path.
type tlsTestServer struct {
	*httptest.Server

	// authority is a pool that holds the authority that signs the server's certificate.
	authority *x509.CertPool

	// http2 counts the requests that came over HTTP/2.
	http2 atomic.Int32

	// closed receives a value each time one of the server's connections closes.
	closed chan struct{}
}

// startTLSServer starts a tlsTestServer, and stops it when the test ends.
func startTLSServer(t *testing.T) *tlsTestServer {
	t.Helper()
	s := &tlsTestServer{closed: make(chan struct{}, 16)}
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.ProtoMajor == 2 {
				s.http2.Add(1)
			}
			key := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			_, _ = io.WriteString(w, `{"key":"`+key+`"}`)
		}))
	s.EnableHTTP2 = true
	// The handshakes of a client that does not trust the server fail, as the test expects.
	s.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			select {
			case s.closed <- struct{}{}:
			default:
			}
		}
	}
	s.StartTLS()
	t.Cleanup(s.Close)
	s.authority = x509.NewCertPool()
	s.authority.AddCert(s.Certificate())
	return s
}

// TestWithTLSConfigTrustsItsAuthority checks that a client trusts the authority of the TLS
// configuration that WithTLSConfig gives, which the system does not trust, over a transport of
// its own that keeps the settings of the default one, HTTP/2 among them; that it keeps a copy of
// the configuration; and that Close closes its idle connections.
func TestWithTLSConfigTrustsItsAuthority(t *testing.T) {
	srv := startTLSServer(t)
	key := canary.Key("tls")
	untrusted := urlClient(t, key, srv.URL, WithRetry(RetryPolicy{}))
	t.Cleanup(func() { _ = untrusted.Close() })
	_, err := do[testObject](t.Context(), untrusted, get("a"))
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); !ok {
		t.Fatalf("a client without WithTLSConfig returned %v, want the error of a certificate "+
			"that the system does not trust", err)
	}
	// The failed handshake closes its connection. Taking that close here makes each later wait
	// need a close of a connection of the trusted client.
	waitClosed(t, srv.closed, func() {}, "the server kept the connection of the failed handshake")

	config := &tls.Config{RootCAs: srv.authority, MinVersion: tls.VersionTLS12}
	c := urlClient(t, key, srv.URL, WithTLSConfig(config), WithRetry(RetryPolicy{}))
	if got, err := do[testObject](t.Context(), c, get("a")); err != nil || got.Key != "a" {
		t.Fatalf("a client with WithTLSConfig returned %+v, %v; want the object", got, err)
	}
	if n := srv.http2.Load(); n != 1 {
		t.Errorf("%d requests came over HTTP/2, want 1: the transport attempts HTTP/2, as "+
			"http.DefaultTransport does", n)
	}
	tr := c.transport
	if tr == nil || c.httpClient.Transport != tr {
		t.Fatal("the client has no transport of its own, which its Close closes")
	}
	if tr.MaxIdleConnsPerHost != maxIdleConnsPerHost ||
		funcPointer(tr.Proxy) != funcPointer(http.ProxyFromEnvironment) {
		t.Error("the transport lost a setting of the client's own transport")
	}
	if tr.TLSClientConfig == config {
		t.Error("the transport holds the configuration given, which the caller may change")
	}

	config.RootCAs = x509.NewCertPool()
	tr.CloseIdleConnections()
	waitClosed(t, srv.closed, func() {}, "the idle connection stayed open")
	if got, err := do[testObject](t.Context(), c, get("b")); err != nil || got.Key != "b" {
		t.Fatalf("after a change to the configuration given, the client returned %+v, %v; "+
			"want the object, as the client keeps a copy", got, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, srv.closed, func() {}, "Close did not close the idle connection")
	runtime.KeepAlive(c)
}

// TestWithTLSConfigWithAReplacedDefaultTransport checks that New rejects WithTLSConfig while
// http.DefaultTransport is not an *http.Transport, as when a test replaced it: the client would
// send through it, and could not use the configuration.
func TestWithTLSConfigWithAReplacedDefaultTransport(t *testing.T) {
	clearEnv(t)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = &closeRecorder{RoundTripper: original}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	c, err := New(append(localOptions(), WithTLSConfig(config))...)
	checkConfigError(t, c, err, "WithTLSConfig", validate.TLSConfigDefaultTransport)
}
