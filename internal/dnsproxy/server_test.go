package dnsproxy

import (
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/testutil"
	"github.com/miekg/dns"
)

func TestDoHUsesAuthenticatedProxyWithoutUDP(testingContext *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, _ := io.ReadAll(request.Body)
		query := new(dns.Msg)
		if err := query.Unpack(data); err != nil {
			testingContext.Error(err)
			return
		}
		reply := new(dns.Msg)
		reply.SetReply(query)
		record, _ := dns.NewRR("example.test. 60 IN A 192.0.2.20")
		reply.Answer = append(reply.Answer, record)
		packed, _ := reply.Pack()
		writer.Header().Set("Content-Type", "application/dns-message")
		writer.Write(packed)
	}))
	defer upstream.Close()
	settings := model.Defaults().Settings
	settings.DoHURL = upstream.URL + "/dns-query"
	settings.DoHBootstrap = "127.0.0.1"
	profile := testutil.Proxy(testingContext, "dns-user", "dns-password")
	server, err := New(profile, settings)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(upstream.Certificate())
	server.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	query := new(dns.Msg)
	query.SetQuestion("example.test.", dns.TypeA)
	reply, err := server.Exchange(ctx, query)
	if err != nil || len(reply.Answer) != 1 {
		testingContext.Fatalf("reply=%v error=%v", reply, err)
	}
	profile.Password = "incorrect"
	blocked, _ := New(profile, settings)
	defer blocked.Close()
	blocked.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	if _, err = blocked.Exchange(ctx, query); err == nil {
		testingContext.Fatal("DoH bypassed failed proxy authentication")
	}
}

func TestUntrustedTLSNeverFallsBackDirect(testingContext *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		testingContext.Error("untrusted endpoint received application request")
	}))
	defer upstream.Close()
	settings := model.Defaults().Settings
	settings.DoHURL = upstream.URL
	settings.DoHBootstrap = "127.0.0.1"
	server, _ := New(testutil.Proxy(testingContext, "", ""), settings)
	defer server.Close()
	query := new(dns.Msg)
	query.SetQuestion("example.test.", dns.TypeA)
	if _, err := server.Exchange(context.Background(), query); err == nil {
		testingContext.Fatal("untrusted TLS accepted")
	}
}

func TestMismatchedDNSResponseRejected(testingContext *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, _ := io.ReadAll(request.Body)
		query := new(dns.Msg)
		_ = query.Unpack(data)
		reply := new(dns.Msg)
		reply.SetReply(query)
		reply.Id++
		packed, _ := reply.Pack()
		writer.Header().Set("Content-Type", "application/dns-message")
		writer.Write(packed)
	}))
	defer upstream.Close()
	settings := model.Defaults().Settings
	settings.DoHURL = upstream.URL
	settings.DoHBootstrap = "127.0.0.1"
	server, _ := New(testutil.Proxy(testingContext, "", ""), settings)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(upstream.Certificate())
	server.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	query := new(dns.Msg)
	query.SetQuestion("example.test.", dns.TypeA)
	if _, err := server.Exchange(context.Background(), query); err == nil {
		testingContext.Fatal("mismatched DNS response accepted")
	}
}

func TestFilteredDNSRemovesAAAAAndHTTPSIPv6Hints(testingContext *testing.T) {
	query := new(dns.Msg).SetQuestion("example.test.", dns.TypeHTTPS)
	reply := new(dns.Msg).SetReply(query)
	reply.AuthenticatedData = true
	for _, input := range []string{
		"example.test. 60 IN A 192.0.2.20",
		"example.test. 60 IN AAAA 2001:db8::20",
		"example.test. 60 IN HTTPS 1 . alpn=h2 ipv4hint=192.0.2.20 ipv6hint=2001:db8::20",
		"example.test. 60 IN HTTPS 2 . mandatory=ipv6hint ipv6hint=2001:db8::21",
	} {
		record, err := dns.NewRR(input)
		if err != nil {
			testingContext.Fatal(err)
		}
		reply.Answer = append(reply.Answer, record)
	}
	reply.Extra = []dns.RR{dns.Copy(reply.Answer[1])}
	filterReply(reply, 0)
	if len(reply.Answer) != 4 || !reply.AuthenticatedData {
		testingContext.Fatal("dual-stack response changed")
	}
	filterReply(reply, filterIPv6)
	if len(reply.Answer) != 2 || len(reply.Extra) != 0 || reply.AuthenticatedData || reply.Rcode != dns.RcodeSuccess {
		testingContext.Fatalf("unexpected filtered reply: %s", reply)
	}
	service, ok := reply.Answer[1].(*dns.HTTPS)
	if !ok || len(service.Value) != 2 || service.Value[0].Key() != dns.SVCB_ALPN || service.Value[1].Key() != dns.SVCB_IPV4HINT {
		testingContext.Fatalf("IPv6 hint was not removed or usable service parameters were lost: %s", reply)
	}
}

func TestFilteredAAAAIsNoDataRatherThanNameError(testingContext *testing.T) {
	query := new(dns.Msg).SetQuestion("example.test.", dns.TypeAAAA)
	reply := new(dns.Msg).SetReply(query)
	record, err := dns.NewRR("example.test. 60 IN AAAA 2001:db8::20")
	if err != nil {
		testingContext.Fatal(err)
	}
	reply.Answer = []dns.RR{record}
	filterReply(reply, filterIPv6)
	if reply.Rcode != dns.RcodeSuccess || len(reply.Answer) != 0 || reply.Question[0] != query.Question[0] {
		testingContext.Fatalf("unexpected NODATA reply: %s", reply)
	}
}

func TestDNSFallbackPreservesSignaturesOfUnchangedRecordSets(testingContext *testing.T) {
	query := new(dns.Msg).SetQuestion("example.test.", dns.TypeHTTPS)
	reply := new(dns.Msg).SetReply(query)
	reply.AuthenticatedData = true
	for _, textRecord := range []string{
		"example.test. 60 IN HTTPS 1 . alpn=h2 ipv6hint=2001:db8::20",
		"example.test. 60 IN HTTPS 2 . alpn=h2",
		"other.test. 60 IN HTTPS 1 . alpn=h2",
	} {
		record, err := dns.NewRR(textRecord)
		if err != nil {
			testingContext.Fatal(err)
		}
		reply.Answer = append(reply.Answer, record)
	}
	modified := &dns.RRSIG{Hdr: dns.RR_Header{Name: "Example.Test.", Class: dns.ClassINET, Rrtype: dns.TypeRRSIG}, TypeCovered: dns.TypeHTTPS}
	untouched := &dns.RRSIG{Hdr: dns.RR_Header{Name: "other.test.", Class: dns.ClassINET, Rrtype: dns.TypeRRSIG}, TypeCovered: dns.TypeHTTPS}
	reply.Extra = []dns.RR{modified, untouched}
	filterReply(reply, filterIPv6)
	if len(reply.Answer) != 3 || len(reply.Extra) != 1 || reply.Extra[0] != untouched || reply.AuthenticatedData {
		testingContext.Fatalf("incorrect record set signature filtering: %s", reply)
	}
	reply.AuthenticatedData = true
	filterReply(reply, filterIPv6)
	if len(reply.Extra) != 1 || !reply.AuthenticatedData {
		testingContext.Fatal("untouched reply lost DNSSEC metadata")
	}
}

func TestDNSSECRequestsKeepOriginalReplyDuringFallback(testingContext *testing.T) {
	query := new(dns.Msg).SetQuestion("example.test.", dns.TypeAAAA)
	query.SetEdns0(1232, true)
	reply := new(dns.Msg).SetReply(query)
	reply.AuthenticatedData = true
	address, err := dns.NewRR("example.test. 60 IN AAAA 2001:db8::20")
	if err != nil {
		testingContext.Fatal(err)
	}
	signature := &dns.RRSIG{Hdr: dns.RR_Header{Name: "example.test.", Class: dns.ClassINET, Rrtype: dns.TypeRRSIG}, TypeCovered: dns.TypeAAAA}
	reply.Answer = []dns.RR{address, signature}
	filterQueryReply(query, reply, filterIPv6)
	if len(reply.Answer) != 2 || !reply.AuthenticatedData {
		testingContext.Fatalf("DNSSEC reply was modified: %s", reply)
	}
}

type replyWriter struct {
	dns.ResponseWriter
	address net.Addr
}

func (writer replyWriter) LocalAddr() net.Addr { return writer.address }

func TestDNSReplySizeRespectsClientTransport(testingContext *testing.T) {
	query := new(dns.Msg).SetQuestion("example.test.", dns.TypeTXT)
	reply := new(dns.Msg).SetReply(query)
	reply.AuthenticatedData = true
	for index := 0; index < 15; index++ {
		reply.Answer = append(reply.Answer, &dns.TXT{
			Hdr: dns.RR_Header{Name: "example.test.", Class: dns.ClassINET, Rrtype: dns.TypeTXT},
			Txt: []string{strings.Repeat("a", 220)},
		})
	}
	for _, scenario := range []struct {
		name    string
		address net.Addr
		edns    uint16
		limit   int
	}{
		{name: "classic UDP", address: &net.UDPAddr{}, limit: 512},
		{name: "small EDNS buffer", address: &net.UDPAddr{}, edns: 768, limit: 768},
		{name: "bounded EDNS response", address: &net.UDPAddr{}, edns: 4096, limit: 1232},
		{name: "TCP response stays complete", address: &net.TCPAddr{}},
	} {
		testingContext.Run(scenario.name, func(testingContext *testing.T) {
			request := query.Copy()
			if scenario.edns != 0 {
				request.SetEdns0(scenario.edns, true)
			}
			message := reply.Copy()
			fitDNSReply(replyWriter{address: scenario.address}, request, message)
			data, err := message.Pack()
			if err != nil {
				testingContext.Fatal(err)
			}
			if scenario.limit > 0 {
				if len(data) > scenario.limit || !message.Truncated || message.AuthenticatedData {
					testingContext.Fatalf("incorrect UDP truncation: bytes=%d, TC=%t, AD=%t", len(data), message.Truncated, message.AuthenticatedData)
				}
			} else if len(message.Answer) != len(reply.Answer) || message.Truncated || !message.AuthenticatedData {
				testingContext.Fatal("TCP response was modified by UDP limits")
			}
		})
	}
}
