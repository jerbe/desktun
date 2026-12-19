package session

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestHTTPSHealthRequiresResponseOnEachAddressFamily(testingContext *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.Host != "example.com:443" {
			testingContext.Errorf("unexpected health request: %s %s", request.Method, request.Host)
		}
		http.Redirect(writer, request, "https://redirect.invalid/", http.StatusMovedPermanently)
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer listener.Close()
	go func() {
		connection, err := listener.Accept()
		if err == nil {
			connection.Close()
		}
	}()
	check := healthCheck{
		sources:   []net.Addr{&net.IPNet{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)}},
		tlsConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		dial: func(ctx context.Context, family, target string) (net.Conn, error) {
			if target != "example.com:443" {
				return nil, errors.New("unexpected health target or followed redirect")
			}
			if family == "tcp4" {
				return (&net.Dialer{}).DialContext(ctx, "tcp4", server.Listener.Addr().String())
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", listener.Addr().String())
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	target := healthTarget{endpoint: "example.com:443"}
	result := check.verify(ctx, target)
	status, err := result.status()
	if err != nil || !status.IPv4 || status.IPv6 || status.Check != "https" || result.stalledFamily() != "IPv6" {
		testingContext.Fatalf("expected working IPv4 and failed IPv6 TLS, got %+v: %v", status, err)
	}
	check.sources = nil
	var failure *healthError
	if err := check.probe(ctx, "tcp4", target); !errors.As(err, &failure) || failure.stage != healthRoute {
		testingContext.Fatalf("expected route check failure: %v", err)
	}
}

func TestHealthRequiresAtLeastOneWorkingAddressFamily(testingContext *testing.T) {
	unavailable := errors.New("unavailable")
	if _, err := (healthResult{ipv4Err: unavailable, ipv6Err: unavailable}).status(); err == nil {
		testingContext.Fatal("accepted two failed probes")
	}
	status, err := (healthResult{https: true, ipv4Err: unavailable}).status()
	if err != nil || status.IPv4 || !status.IPv6 {
		testingContext.Fatalf("IPv6-only connectivity rejected: %+v %v", status, err)
	}
}

func TestDNSFallbackRequiresCorroboration(testingContext *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	stalled := &healthError{healthTLS, io.EOF}
	fixtures := []struct {
		name         string
		primary      healthResult
		workingIPv6  string
		wantFallback bool
	}{
		{name: "one site still works", primary: healthResult{https: true, ipv6Err: stalled}, workingIPv6: familyCheckTargets[1].ipv6},
		{name: "independent failures", primary: healthResult{https: true, ipv6Err: stalled}, wantFallback: true},
		{name: "target has no address", primary: healthResult{https: true, ipv6Err: &healthError{healthDNS, errors.New("no address")}}},
		{name: "route mismatch", primary: healthResult{https: true, ipv6Err: &healthError{healthRoute, errors.New("bypassed TUN")}}},
		{name: "certificate failure", primary: healthResult{https: true, ipv6Err: &healthError{healthTLS, x509.UnknownAuthorityError{}}}},
		{name: "TCP result only", primary: healthResult{ipv6Err: stalled}},
	}
	for _, fixture := range fixtures {
		testingContext.Run(fixture.name, func(testingContext *testing.T) {
			check := healthCheck{
				sources:   []net.Addr{&net.IPNet{IP: net.IPv4(127, 0, 0, 1)}},
				tlsConfig: &tls.Config{RootCAs: roots, ServerName: "example.com"},
			}
			check.dial = func(ctx context.Context, network, target string) (net.Conn, error) {
				host, _, _ := net.SplitHostPort(target)
				if network == "tcp4" || host == fixture.workingIPv6 {
					return (&net.Dialer{}).DialContext(ctx, "tcp4", server.Listener.Addr().String())
				}
				connection, peer := net.Pipe()
				go func() {
					defer peer.Close()
					_, _ = peer.Read(make([]byte, 32768))
				}()
				return &healthTestConn{Conn: connection}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if got := check.confirmsDNSFallback(ctx, fixture.primary); got != fixture.wantFallback {
				testingContext.Fatalf("fallback=%t, want %t", got, fixture.wantFallback)
			}
		})
	}
}

type healthTestConn struct{ net.Conn }

func (connection *healthTestConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
}

func TestHealthLookupUsesTunnelDNSInsteadOfSystemCache(testingContext *testing.T) {
	packet, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	server := &dns.Server{PacketConn: packet, Handler: dns.HandlerFunc(func(writer dns.ResponseWriter, query *dns.Msg) {
		reply := new(dns.Msg).SetReply(query)
		if query.Question[0].Name == "desktun-health.test." && query.Question[0].Qtype == dns.TypeA {
			reply.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: query.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET}, A: net.IPv4(192, 0, 2, 20)}}
		}
		_ = writer.WriteMsg(reply)
	})}
	ready := make(chan struct{})
	server.NotifyStartedFunc = func() { close(ready) }
	go server.ActivateAndServe()
	<-ready
	defer server.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addresses, err := tunnelResolver(packet.LocalAddr().String()).LookupHost(ctx, "desktun-health.test.")
	if err != nil || len(addresses) != 1 || addresses[0] != "192.0.2.20" {
		testingContext.Fatalf("did not resolve through the tunnel DNS listener: %v, %v", addresses, err)
	}
}

func TestNativeReadOnlyHealthCheck(testingContext *testing.T) {
	tunName := os.Getenv("DESKTUN_NATIVE_HEALTH_TUN")
	target := os.Getenv("DESKTUN_NATIVE_HEALTH_TARGET")
	if tunName == "" || target == "" {
		testingContext.Skip("set DESKTUN_NATIVE_HEALTH_TUN and DESKTUN_NATIVE_HEALTH_TARGET to inspect an existing tunnel")
	}
	adapter, err := net.InterfaceByName(tunName)
	if err != nil {
		testingContext.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	check, err := newTunnelHealthCheck(tunName, adapter.Index, os.Getenv("DESKTUN_NATIVE_HEALTH_DNS"))
	if err != nil {
		testingContext.Fatal(err)
	}
	result := check.verify(ctx, healthTarget{endpoint: target})
	status, err := result.status()
	if err != nil {
		testingContext.Fatal(err)
	}
	testingContext.Logf("%s IPv4=%t IPv6=%t IPv4Error=%q IPv6Error=%q DNSFallbackConfirmed=%t", target, status.IPv4, status.IPv6, status.IPv4Error, status.IPv6Error, check.confirmsDNSFallback(ctx, result))
}

func TestIPv4OnlyHealthDoesNotProbeIPv6(t *testing.T) {
	calls := 0
	failure := errors.New("IPv4 unavailable")
	check := healthCheck{ipv6Disabled: true, dial: func(_ context.Context, family, _ string) (net.Conn, error) {
		calls++
		if family != "tcp4" {
			t.Errorf("unexpected family %s", family)
		}
		return nil, failure
	}}
	result := check.verify(context.Background(), healthTarget{endpoint: "example.com:80"})
	if calls != 1 {
		t.Fatalf("unexpected probes: %d", calls)
	}
	if _, err := result.status(); err == nil {
		t.Fatal("IPv4 failure must not be masked by disabled IPv6")
	}
	result.ipv4Err = nil
	status, err := result.status()
	if err != nil || !status.IPv4 || status.IPv6 || !status.IPv6Disabled || status.IPv6Error != "" {
		t.Fatalf("invalid disabled state: %+v %v", status, err)
	}
	if result.stalledFamily() != "" || check.confirmsDNSFallback(context.Background(), result) {
		t.Fatal("disabled IPv6 must not trigger DNS fallback")
	}
}
