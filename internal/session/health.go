package session

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jerbe/desktun/internal/model"
)

const healthTimeout = 8 * time.Second

type healthTarget struct {
	endpoint string
	ipv4     string
	ipv6     string
}

var familyCheckTargets = [...]healthTarget{
	{endpoint: "one.one.one.one:443", ipv4: "1.1.1.1", ipv6: "2606:4700:4700::1111"},
	{endpoint: "dns.quad9.net:443", ipv4: "9.9.9.9", ipv6: "2620:fe::fe"},
}

const (
	healthDNS   = "DNS 解析"
	healthRoute = "TUN 选路"
	healthTCP   = "TCP 建连"
	healthTLS   = "TLS 握手"
	healthHTTP  = "HTTP 响应"
)

type healthError struct {
	stage string
	err   error
}

func (failure *healthError) Error() string { return failure.stage + "失败：" + failure.err.Error() }
func (failure *healthError) Unwrap() error { return failure.err }

type healthResult struct {
	ipv6Disabled bool
	https        bool
	ipv4Err      error
	ipv6Err      error
}

type healthCheck struct {
	ipv6Disabled bool
	dial         func(context.Context, string, string) (net.Conn, error)
	tlsConfig    *tls.Config
	sources      []net.Addr
}

const (
	probeTLS int32 = iota + 1
	probeHTTP
)

func newTunnelHealthCheck(tunName string, tunIndex int, dnsAddress string) (healthCheck, error) {
	adapter, err := net.InterfaceByIndex(tunIndex)
	if err != nil || adapter.Name != tunName {
		return healthCheck{}, errors.New("无法确认连通性检查所用的 TUN 网卡")
	}
	addresses, err := adapter.Addrs()
	if err != nil {
		return healthCheck{}, fmt.Errorf("无法读取 TUN 网卡地址：%w", err)
	}
	dialer := &net.Dialer{}
	if dnsAddress != "" {
		dialer.Resolver = tunnelResolver(dnsAddress)
	}
	return healthCheck{dial: dialer.DialContext, sources: addresses}, nil
}

func tunnelResolver(address string) *net.Resolver {
	return &net.Resolver{PreferGo: true, StrictErrors: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
}

func (target healthTarget) usesHTTPS() bool {
	_, port, _ := net.SplitHostPort(target.endpoint)
	portNumber, _ := strconv.Atoi(port)
	return portNumber == 443
}

func (check healthCheck) verify(ctx context.Context, target healthTarget) healthResult {
	bounded, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	if check.ipv6Disabled {
		return healthResult{https: target.usesHTTPS(), ipv4Err: check.probe(bounded, "tcp4", target), ipv6Disabled: true}
	}
	results := make(chan error, 1)
	go func() { results <- check.probe(bounded, "tcp6", target) }()
	ipv4Err := check.probe(bounded, "tcp4", target)
	return healthResult{https: target.usesHTTPS(), ipv4Err: ipv4Err, ipv6Err: <-results}
}

func (result healthResult) status() (model.StackStatus, error) {
	if result.ipv6Disabled && result.ipv4Err != nil {
		return model.StackStatus{}, fmt.Errorf("隧道 IPv4 连通性检查失败，正在恢复网络：%w", result.ipv4Err)
	}
	if result.ipv4Err != nil && result.ipv6Err != nil {
		return model.StackStatus{}, fmt.Errorf("隧道连通性检查失败，正在恢复网络（IPv4：%v；IPv6：%v）", result.ipv4Err, result.ipv6Err)
	}
	stack := model.StackStatus{IPv4: result.ipv4Err == nil, IPv6: !result.ipv6Disabled && result.ipv6Err == nil, IPv6Disabled: result.ipv6Disabled, Check: "tcp"}
	if result.https {
		stack.Check = "https"
	}
	if result.ipv4Err != nil {
		stack.IPv4Error = result.ipv4Err.Error()
	}
	if result.ipv6Err != nil {
		stack.IPv6Error = result.ipv6Err.Error()
	}
	return stack, nil
}

func stalledTLS(err error) bool {
	var failure *healthError
	if !errors.As(err, &failure) || failure.stage != healthTLS {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var operation *net.OpError
	return errors.As(err, &operation) && (operation.Op == "read" || operation.Op == "write")
}

func (result healthResult) stalledFamily() string {
	if result.https && !result.ipv6Disabled {
		if result.ipv4Err == nil && stalledTLS(result.ipv6Err) {
			return "IPv6"
		}
		if result.ipv6Err == nil && stalledTLS(result.ipv4Err) {
			return "IPv4"
		}
	}
	return ""
}

func (check healthCheck) confirmsDNSFallback(ctx context.Context, primary healthResult) bool {
	family := primary.stalledFamily()
	if family == "" {
		return false
	}
	bounded, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	results := make(chan healthResult, len(familyCheckTargets))
	for _, target := range familyCheckTargets {
		go func() { results <- check.verify(bounded, target) }()
	}
	for range familyCheckTargets {
		select {
		case result := <-results:
			if result.stalledFamily() != family {
				return false
			}
		case <-ctx.Done():
			return false
		}
	}
	return ctx.Err() == nil
}

func (check healthCheck) probe(ctx context.Context, family string, target healthTarget) error {
	host, port, err := net.SplitHostPort(target.endpoint)
	if err != nil {
		return err
	}
	address := target.endpoint
	if family == "tcp4" && target.ipv4 != "" {
		address = net.JoinHostPort(target.ipv4, port)
	}
	if family == "tcp6" && target.ipv6 != "" {
		address = net.JoinHostPort(target.ipv6, port)
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		connection, err := check.dial(ctx, family, address)
		if err != nil {
			var dnsError *net.DNSError
			var addrError *net.AddrError
			if errors.As(err, &dnsError) || errors.As(err, &addrError) {
				return nil, &healthError{healthDNS, err}
			}
			return nil, &healthError{healthTCP, err}
		}
		local, ok := connection.LocalAddr().(*net.TCPAddr)
		if ok {
			for _, source := range check.sources {
				if address, ok := source.(*net.IPNet); ok && address.IP.Equal(local.IP) {
					return connection, nil
				}
			}
		}
		connection.Close()
		return nil, &healthError{healthRoute, errors.New("检查目标未经过 TUN，请检查绕过设置")}
	}
	if !target.usesHTTPS() {
		connection, err := dial(ctx, family, address)
		if err != nil {
			return err
		}
		connection.Close()
		return nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if check.tlsConfig != nil {
		tlsConfig = check.tlsConfig.Clone()
	}
	if tlsConfig.ServerName == "" {
		tlsConfig.ServerName = strings.TrimSuffix(host, ".")
	}
	var stage atomic.Int32
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() { stage.Store(probeTLS) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				stage.Store(probeHTTP)
			}
		},
	}
	transport := &http.Transport{ForceAttemptHTTP2: true, DialContext: dial, TLSClientConfig: tlsConfig}
	transport.DisableKeepAlives = true
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	endpoint := url.URL{Scheme: "https", Host: net.JoinHostPort(strings.TrimSuffix(host, "."), "443"), Path: "/"}
	request, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		var failure *healthError
		if errors.As(err, &failure) {
			return failure
		}
		var requestError *url.Error
		if errors.As(err, &requestError) {
			err = requestError.Err
		}
		phase := healthTCP
		switch stage.Load() {
		case probeTLS:
			phase = healthTLS
		case probeHTTP:
			phase = healthHTTP
		}
		return &healthError{phase, err}
	}
	response.Body.Close()
	return nil
}
