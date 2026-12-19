package session

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"strings"

	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/network"
)

func BypassPlan(outbound model.Network, settings model.Settings, profile model.Profile, endpoints []netip.Addr) ([]network.Mutation, error) {
	prefixes := []netip.Prefix{}
	for _, address := range endpoints {
		if !address.IsLoopback() {
			prefixes = append(prefixes, netip.PrefixFrom(address, address.BitLen()))
		}
	}
	for _, value := range append(append([]string{}, settings.BypassCIDRs...), profile.UpstreamBypass...) {
		prefix, err := model.ParsePrefix(value)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, prefix)
	}
	if settings.BypassLAN {
		for _, value := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
			prefixes = append(prefixes, netip.MustParsePrefix(value))
		}
		if outbound.Gateway6 != "" {
			prefixes = append(prefixes, netip.MustParsePrefix("fc00::/7"))
		}
	}
	result := []network.Mutation{}
	seen := map[string]bool{}
	for _, prefix := range prefixes {
		if prefix.Addr().Is6() && !settings.ProxyIPv6 {
			continue
		}
		if seen[prefix.String()] {
			continue
		}
		seen[prefix.String()] = true
		gateway := outbound.Gateway4
		if prefix.Addr().Is6() {
			gateway = outbound.Gateway6
		}
		direct := false
		for _, address := range outbound.Addresses {
			connected, err := netip.ParsePrefix(address)
			if err == nil && connected.Bits() <= prefix.Bits() && connected.Contains(prefix.Addr()) {
				direct = true
				break
			}
		}
		if direct {
			gateway = ""
			if runtime.GOOS == "windows" {
				gateway = "0.0.0.0"
				if prefix.Addr().Is6() {
					gateway = "::"
				}
			}
		} else if prefix.Addr().Is6() && gateway == "" {
			return nil, fmt.Errorf("绕过地址 %s 需要可用的 IPv6 物理出口", prefix)
		}
		result = append(result, network.Mutation{Kind: "route", Interface: outbound.Name, Index: outbound.Index, Prefix: prefix.String(), Gateway: gateway, After: "present", AllowExisting: true})
	}
	return result, nil
}

func TunnelPlan(name string, index int, settings model.Settings) []network.Mutation {
	result := []network.Mutation{{Kind: "address", Interface: name, Index: index, Prefix: settings.IPv4CIDR, After: "present"}}
	prefixes := []string{"0.0.0.0/1", "128.0.0.0/1"}
	if settings.ProxyIPv6 {
		result = append(result, network.Mutation{Kind: "address", Interface: name, Index: index, Prefix: settings.IPv6CIDR, After: "present"})
		prefixes = append(prefixes, "::/1", "8000::/1")
	}
	for _, prefix := range prefixes {
		gateway := ""
		if runtime.GOOS == "windows" {
			gateway = "0.0.0.0"
			if strings.Contains(prefix, ":") {
				gateway = "::"
			}
		}
		result = append(result, network.Mutation{Kind: "route", Interface: name, Index: index, Prefix: prefix, Gateway: gateway, After: "present"})
	}
	return result
}

func ResolveProxy(ctx context.Context, profile model.Profile) (model.Profile, []netip.Addr, error) {
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", profile.Host)
	if err != nil || len(addresses) == 0 {
		return profile, nil, errors.New("无法解析代理服务器地址")
	}
	selected := addresses[0].Unmap()
	for _, address := range addresses {
		if address.Is4() {
			selected = address
			break
		}
	}
	if selected.IsMulticast() || selected.IsUnspecified() {
		return profile, nil, errors.New("代理地址不能是组播或未指定地址")
	}
	protected := profile.UpstreamBound
	for _, value := range profile.UpstreamBypass {
		prefix, err := model.ParsePrefix(value)
		if err == nil && !prefix.Addr().IsLoopback() && !prefix.Addr().IsUnspecified() && !prefix.Addr().IsMulticast() {
			protected = true
		}
	}
	if selected.IsLoopback() && !protected {
		return profile, nil, errors.New("本地代理需要填写远端服务器绕过地址，或确认上游已绑定物理出口")
	}
	profile.Host = selected.String()
	return profile, []netip.Addr{selected}, nil
}

func CheckAddresses(settings model.Settings) error {
	requested := []netip.Prefix{netip.MustParsePrefix(settings.IPv4CIDR).Masked()}
	if settings.ProxyIPv6 {
		requested = append(requested, netip.MustParsePrefix(settings.IPv6CIDR).Masked())
	}
	for _, adapter := range model.Interfaces() {
		for _, address := range adapter.Addresses {
			prefix, err := netip.ParsePrefix(address)
			if err != nil {
				continue
			}
			for _, wanted := range requested {
				if wanted.Overlaps(prefix) {
					return fmt.Errorf("TUN 地址与网卡 %s 的 %s 冲突", adapter.Name, address)
				}
			}
		}
	}
	return nil
}
