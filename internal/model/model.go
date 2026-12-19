package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Version = "0.1.0"
const SchemaVersion = 1

type Profile struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	Username       string   `json:"username"`
	Password       string   `json:"password,omitempty"`
	HasPassword    bool     `json:"hasPassword"`
	ClearPassword  bool     `json:"clearPassword,omitempty"`
	CredentialID   string   `json:"credentialId,omitempty"`
	UpstreamBypass []string `json:"upstreamBypass"`
	UpstreamBound  bool     `json:"upstreamBound"`
}

type Settings struct {
	ProxyIPv6     bool     `json:"proxyIPv6"`
	Interface     string   `json:"interface"`
	MTU           int      `json:"mtu"`
	IPv4CIDR      string   `json:"ipv4CIDR"`
	IPv6CIDR      string   `json:"ipv6CIDR"`
	BypassLAN     bool     `json:"bypassLAN"`
	BypassCIDRs   []string `json:"bypassCIDRs"`
	DNSMode       string   `json:"dnsMode"`
	DoHURL        string   `json:"dohURL"`
	DoHBootstrap  string   `json:"dohBootstrap"`
	HealthTarget  string   `json:"healthTarget"`
	Theme         string   `json:"theme"`
	CloseBehavior string   `json:"closeBehavior"`
}

type Config struct {
	SchemaVersion int       `json:"schemaVersion"`
	SelectedID    string    `json:"selectedId"`
	Profiles      []Profile `json:"profiles"`
	Settings      Settings  `json:"settings"`
}

type Interface struct {
	Name      string   `json:"name"`
	Index     int      `json:"index"`
	Addresses []string `json:"addresses"`
	Up        bool     `json:"up"`
}

type Network struct {
	Name      string   `json:"name"`
	Index     int      `json:"index"`
	Gateway4  string   `json:"gateway4"`
	Gateway6  string   `json:"gateway6"`
	Service   string   `json:"service"`
	Addresses []string `json:"addresses,omitempty"`
}

type Log struct {
	ID      uint64    `json:"id"`
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

type Status struct {
	Phase     string       `json:"phase"`
	SessionID string       `json:"sessionId"`
	ProfileID string       `json:"profileId"`
	Interface string       `json:"interface"`
	TunName   string       `json:"tunName"`
	Since     time.Time    `json:"since"`
	Error     string       `json:"error"`
	RxBytes   uint64       `json:"rxBytes"`
	TxBytes   uint64       `json:"txBytes"`
	RxRate    uint64       `json:"rxRate"`
	TxRate    uint64       `json:"txRate"`
	UDP       bool         `json:"udp"`
	Stack     *StackStatus `json:"stack,omitempty"`
}

type StackStatus struct {
	IPv6Disabled bool   `json:"ipv6Disabled"`
	IPv4         bool   `json:"ipv4"`
	IPv6         bool   `json:"ipv6"`
	Check        string `json:"check"`
	IPv4Error    string `json:"ipv4Error,omitempty"`
	IPv6Error    string `json:"ipv6Error,omitempty"`
	DNSFiltered  bool   `json:"dnsFiltered"`
}

type Snapshot struct {
	Distribution  string      `json:"distribution"`
	DataDirectory string      `json:"dataDirectory"`
	Version       string      `json:"version"`
	Platform      string      `json:"platform"`
	Config        Config      `json:"config"`
	Status        Status      `json:"status"`
	Logs          []Log       `json:"logs"`
	Interfaces    []Interface `json:"interfaces"`
	CoreReady     bool        `json:"coreReady"`
	HelperReady   bool        `json:"helperReady"`
	CoreError     string      `json:"coreError"`
	HelperError   string      `json:"helperError"`
}

type StartRequest struct {
	Profile  Profile  `json:"profile"`
	Settings Settings `json:"settings"`
}

type ProxyResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latencyMs"`
	UDP       bool   `json:"udp"`
	Message   string `json:"message"`
}

func NewID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buffer)
}

func ValidID(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}

func Defaults() Config {
	return Config{SchemaVersion: SchemaVersion, Profiles: []Profile{}, Settings: Settings{
		MTU: 1500, IPv4CIDR: "198.18.0.1/30", IPv6CIDR: "fd00:da7a::1/126", BypassLAN: true,
		BypassCIDRs: []string{}, DNSMode: "proxy", DoHURL: "https://cloudflare-dns.com/dns-query",
		DoHBootstrap: "1.1.1.1", HealthTarget: "example.com:443", Theme: "system", CloseBehavior: "hide",
	}}
}

func (profile Profile) Address() string {
	return net.JoinHostPort(profile.Host, fmt.Sprint(profile.Port))
}

func (profile Profile) CredentialKey() string {
	if profile.CredentialID != "" {
		return profile.CredentialID
	}
	return profile.ID
}

func (profile Profile) ProxyURL() string {
	endpoint := &url.URL{Scheme: "socks5", Host: profile.Address()}
	if profile.Username != "" {
		endpoint.User = url.UserPassword(profile.Username, profile.Password)
	}
	return endpoint.String()
}

func (profile Profile) Validate() error {
	if profile.ID != "" && !ValidID(profile.ID) {
		return errors.New("配置 ID 无效")
	}
	if profile.CredentialID != "" && !ValidID(profile.CredentialID) {
		return errors.New("凭据标识无效")
	}
	if strings.TrimSpace(profile.Name) == "" || len(profile.Name) > 100 {
		return errors.New("配置名称需要 1–100 个字节")
	}
	if profile.Port < 1 || profile.Port > 65535 {
		return errors.New("端口应为 1–65535")
	}
	if profile.Host == "" || len(profile.Host) > 253 || strings.ContainsAny(profile.Host, "/\\ \t\r\n@?#") {
		return errors.New("请输入有效的 IP 或域名，不要包含协议和端口")
	}
	if len(profile.Username) > 255 || len(profile.Password) > 255 {
		return errors.New("SOCKS5 用户名或密码不能超过 255 字节")
	}
	if profile.Password != "" && profile.Username == "" {
		return errors.New("使用密码认证时需要填写用户名")
	}
	for _, prefix := range profile.UpstreamBypass {
		if _, err := ParsePrefix(prefix); err != nil {
			return fmt.Errorf("上游绕过地址无效：%s", prefix)
		}
	}
	return nil
}

func (settings Settings) Validate() error {
	if settings.MTU < 1280 || settings.MTU > 9000 {
		return errors.New("MTU 应为 1280–9000")
	}
	for _, address := range []string{settings.IPv4CIDR, settings.IPv6CIDR} {
		prefix, err := netip.ParsePrefix(address)
		if err != nil || prefix.Addr().IsLoopback() || prefix.Addr().IsMulticast() || prefix.Addr().IsUnspecified() || prefix.Bits() < 8 {
			return errors.New("TUN 地址必须是有效的单播 CIDR")
		}
	}
	ipv4, _ := netip.ParsePrefix(settings.IPv4CIDR)
	ipv6, _ := netip.ParsePrefix(settings.IPv6CIDR)
	if !ipv4.Addr().Is4() || !ipv6.Addr().Is6() {
		return errors.New("请分别填写 IPv4 和 IPv6 TUN 地址")
	}
	if settings.DNSMode != "proxy" && settings.DNSMode != "system" {
		return errors.New("DNS 模式无效")
	}
	endpoint, err := url.Parse(settings.DoHURL)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" {
		return errors.New("DoH 上游必须是有效的 HTTPS 地址")
	}
	if address, err := netip.ParseAddr(settings.DoHBootstrap); err != nil || !address.IsGlobalUnicast() || address.Zone() != "" {
		return errors.New("DoH bootstrap 必须是 IP 地址")
	}
	host, port, err := net.SplitHostPort(settings.HealthTarget)
	if err != nil || host == "" || strings.ContainsAny(host, "/\\ \t\r\n\x00") {
		return errors.New("连通性检查地址必须包含主机与端口")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return errors.New("连通性检查端口应为 1–65535")
	}
	if settings.Theme != "system" && settings.Theme != "light" && settings.Theme != "dark" {
		return errors.New("主题无效")
	}
	if settings.CloseBehavior != "hide" && settings.CloseBehavior != "quit" {
		return errors.New("关闭窗口行为无效")
	}
	if len(settings.BypassCIDRs) > 256 {
		return errors.New("最多支持 256 个绕过网段")
	}
	for _, prefix := range settings.BypassCIDRs {
		if _, err := ParsePrefix(prefix); err != nil {
			return fmt.Errorf("绕过网段无效：%s", prefix)
		}
	}
	if len(settings.Interface) > 128 || strings.ContainsAny(settings.Interface, "\r\n\x00") {
		return errors.New("网卡名称无效")
	}
	return nil
}

func ParsePrefix(value string) (netip.Prefix, error) {
	if address, err := netip.ParseAddr(value); err == nil {
		if address.Zone() != "" {
			return netip.Prefix{}, errors.New("绕过地址不支持接口作用域")
		}
		return netip.PrefixFrom(address, address.BitLen()), nil
	}
	prefix, err := netip.ParsePrefix(value)
	if err == nil && prefix.Bits() < 1 {
		return netip.Prefix{}, errors.New("不能绕过全部地址")
	}
	return prefix.Masked(), err
}

func Interfaces() []Interface {
	result := []Interface{}
	interfaces, _ := net.Interfaces()
	for _, network := range interfaces {
		if network.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := network.Addrs()
		item := Interface{Name: network.Name, Index: network.Index, Up: network.Flags&net.FlagUp != 0, Addresses: []string{}}
		for _, address := range addresses {
			item.Addresses = append(item.Addresses, address.String())
		}
		result = append(result, item)
	}
	return result
}
