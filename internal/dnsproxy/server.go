package dnsproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/socks"
	"github.com/miekg/dns"
)

type Server struct {
	client   *http.Client
	upstream string
	servers  []*dns.Server
	limit    chan struct{}
	once     sync.Once
	filtered atomic.Uint32
}

const (
	filterIPv4 uint32 = 1 << iota
	filterIPv6
)

func New(profile model.Profile, settings model.Settings) (*Server, error) {
	dialer, err := socks.Dialer(profile)
	if err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(settings.DoHURL)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: endpoint.Hostname()}, MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second, ResponseHeaderTimeout: 8 * time.Second, ForceAttemptHTTP2: true}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(host, endpoint.Hostname()) {
			return nil, errors.New("DoH 上游地址变更被拒绝")
		}
		return dialer.DialContext(ctx, "tcp", net.JoinHostPort(settings.DoHBootstrap, port))
	}
	return &Server{client: &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("DoH 重定向被拒绝") }}, upstream: settings.DoHURL, limit: make(chan struct{}, 64)}, nil
}

func (server *Server) Exchange(ctx context.Context, query *dns.Msg) (*dns.Msg, error) {
	data, err := query.Pack()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.upstream, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/dns-message")
	request.Header.Set("Accept", "application/dns-message")
	response, err := server.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/dns-message") {
		return nil, errors.New("DoH 上游返回无效响应")
	}
	data, err = io.ReadAll(io.LimitReader(response.Body, 65536))
	if err != nil {
		return nil, err
	}
	reply := new(dns.Msg)
	if err = reply.Unpack(data); err != nil {
		return nil, err
	}
	if !reply.Response || reply.Opcode != query.Opcode || reply.Id != query.Id || len(reply.Question) != len(query.Question) {
		return nil, errors.New("DoH 响应与请求不匹配")
	}
	for index, question := range query.Question {
		if reply.Question[index] != question {
			return nil, errors.New("DoH 响应问题不匹配")
		}
	}
	return reply, nil
}

func (server *Server) SetAddressFamilies(ipv4, ipv6 bool) {
	var filter uint32
	if !ipv4 {
		filter |= filterIPv4
	}
	if !ipv6 {
		filter |= filterIPv6
	}
	server.filtered.Store(filter)
}

type recordSet struct {
	name       string
	class      uint16
	recordType uint16
}

func recordSetOf(record dns.RR, recordType uint16) recordSet {
	header := record.Header()
	return recordSet{dns.CanonicalName(header.Name), header.Class, recordType}
}

func filterAddressRecords(records []dns.RR, filter uint32, changed map[recordSet]struct{}) []dns.RR {
	return slices.DeleteFunc(records, func(record dns.RR) bool {
		var remove, modified bool
		switch value := record.(type) {
		case *dns.A:
			remove = filter&filterIPv4 != 0
		case *dns.AAAA:
			remove = filter&filterIPv6 != 0
		case *dns.HTTPS:
			remove, modified = filterServiceHints(&value.SVCB, filter)
		case *dns.SVCB:
			remove, modified = filterServiceHints(value, filter)
		}
		if remove || modified {
			changed[recordSetOf(record, record.Header().Rrtype)] = struct{}{}
		}
		return remove
	})
}

func filterServiceHints(record *dns.SVCB, filter uint32) (remove, modified bool) {
	blocked := func(key dns.SVCBKey) bool {
		return key == dns.SVCB_IPV4HINT && filter&filterIPv4 != 0 || key == dns.SVCB_IPV6HINT && filter&filterIPv6 != 0
	}
	for _, value := range record.Value {
		if mandatory, ok := value.(*dns.SVCBMandatory); ok && slices.ContainsFunc(mandatory.Code, blocked) {
			return true, false
		}
	}
	previousLength := len(record.Value)
	record.Value = slices.DeleteFunc(record.Value, func(value dns.SVCBKeyValue) bool { return blocked(value.Key()) })
	return false, len(record.Value) != previousLength
}

func filterReply(reply *dns.Msg, filter uint32) {
	if filter == 0 || reply.Rcode != dns.RcodeSuccess {
		return
	}
	sections := []*[]dns.RR{&reply.Answer, &reply.Ns, &reply.Extra}
	changed := make(map[recordSet]struct{})
	for _, section := range sections {
		*section = filterAddressRecords(*section, filter, changed)
	}
	if len(changed) == 0 {
		return
	}
	for _, section := range sections {
		*section = slices.DeleteFunc(*section, func(record dns.RR) bool {
			signature, ok := record.(*dns.RRSIG)
			if !ok {
				return false
			}
			_, modified := changed[recordSetOf(signature, signature.TypeCovered)]
			return modified
		})
	}
	reply.AuthenticatedData = false
}

func (server *Server) ServeDNS(writer dns.ResponseWriter, query *dns.Msg) {
	select {
	case server.limit <- struct{}{}:
		defer func() { <-server.limit }()
	default:
		reply := new(dns.Msg)
		reply.SetRcode(query, dns.RcodeServerFailure)
		_ = writer.WriteMsg(reply)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reply, err := server.Exchange(ctx, query)
	if err != nil {
		reply = new(dns.Msg)
		reply.SetRcode(query, dns.RcodeServerFailure)
	}
	filterQueryReply(query, reply, server.filtered.Load())
	fitDNSReply(writer, query, reply)
	_ = writer.WriteMsg(reply)
}

func fitDNSReply(writer dns.ResponseWriter, query, reply *dns.Msg) {
	if _, ok := writer.LocalAddr().(*net.UDPAddr); !ok {
		return
	}
	limit := dns.MinMsgSize
	if options := query.IsEdns0(); options != nil {
		limit = max(dns.MinMsgSize, min(int(options.UDPSize()), 1232))
	}
	reply.Truncate(limit)
	if reply.Truncated {
		reply.AuthenticatedData = false
	}
}

func filterQueryReply(query, reply *dns.Msg, filter uint32) {
	if options := query.IsEdns0(); options != nil && options.Do() {
		return
	}
	filterReply(reply, filter)
}

func (server *Server) Start() error {
	for _, address := range []string{"127.0.0.1:53", "[::1]:53"} {
		packet, err := net.ListenPacket("udp", address)
		if err != nil {
			server.Close()
			return errors.New("本地 DNS UDP 53 端口不可用，请检查占用或选择保留系统 DNS")
		}
		server.servers = append(server.servers, &dns.Server{PacketConn: packet, Handler: server, UDPSize: dns.DefaultMsgSize})
		listener, err := net.Listen("tcp", address)
		if err != nil {
			server.Close()
			return errors.New("本地 DNS TCP 53 端口不可用")
		}
		server.servers = append(server.servers, &dns.Server{Listener: listener, Handler: server})
	}
	for _, instance := range server.servers {
		go instance.ActivateAndServe()
	}
	return nil
}

func (server *Server) Close() {
	if server == nil {
		return
	}
	server.once.Do(func() {
		for _, instance := range server.servers {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = instance.ShutdownContext(ctx)
			cancel()
			if instance.PacketConn != nil {
				instance.PacketConn.Close()
			}
			if instance.Listener != nil {
				instance.Listener.Close()
			}
		}
		server.client.CloseIdleConnections()
	})
}
