package session

import (
	"context"
	"github.com/jerbe/desktun/internal/model"
	"net/netip"
	"runtime"
	"testing"
)

func TestLocalNetworkProxyUsesOnLinkRoute(testingContext *testing.T) {
	settings := model.Defaults().Settings
	settings.BypassLAN = false
	plan, err := BypassPlan(model.Network{Name: "eth0", Index: 2, Gateway4: "192.168.1.1", Addresses: []string{"192.168.1.10/24"}}, settings, model.Profile{}, []netip.Addr{netip.MustParseAddr("192.168.1.20")})
	if err != nil || len(plan) != 1 {
		testingContext.Fatal(plan, err)
	}
	wanted := ""
	if runtime.GOOS == "windows" {
		wanted = "0.0.0.0"
	}
	if plan[0].Gateway != wanted {
		testingContext.Fatal("local proxy was incorrectly routed through the default gateway", plan)
	}
}

func TestLoopbackBypassDoesNotProtectLocalUpstream(testingContext *testing.T) {
	_, _, err := ResolveProxy(context.Background(), model.Profile{Host: "127.0.0.1", UpstreamBypass: []string{"127.0.0.1/32"}})
	if err == nil {
		testingContext.Fatal("loopback bypass was mistaken for remote upstream protection")
	}
}

func TestEndpointProtectionAndDeduplication(testingContext *testing.T) {
	settings := model.Defaults().Settings
	settings.BypassLAN = false
	settings.BypassCIDRs = []string{"192.0.2.10"}
	profile := model.Profile{UpstreamBypass: []string{"192.0.2.10/32"}}
	plan, err := BypassPlan(model.Network{Name: "eth0", Index: 2, Gateway4: "192.0.2.1"}, settings, profile, []netip.Addr{netip.MustParseAddr("192.0.2.10")})
	if err != nil || len(plan) != 1 || plan[0].Gateway != "192.0.2.1" {
		testingContext.Fatalf("%+v %v", plan, err)
	}
}
func TestIPv6EndpointRequiresPhysicalGateway(testingContext *testing.T) {
	settings := model.Defaults().Settings
	settings.BypassLAN = false
	settings.ProxyIPv6 = true
	_, err := BypassPlan(model.Network{Name: "eth0", Gateway4: "192.0.2.1"}, settings, model.Profile{}, []netip.Addr{netip.MustParseAddr("2001:db8::1")})
	if err == nil {
		testingContext.Fatal("IPv6 endpoint could loop into tunnel")
	}
}
func TestLocalProxyRequiresUpstreamProtection(testingContext *testing.T) {
	_, _, err := ResolveProxy(context.Background(), model.Profile{Host: "127.0.0.1"})
	if err == nil {
		testingContext.Fatal("unprotected local upstream accepted")
	}
}
func TestDualStackSplitDefaultRoutes(testingContext *testing.T) {
	settings := model.Defaults().Settings
	settings.ProxyIPv6 = true
	plan := TunnelPlan("test", 123, settings)
	seen := map[string]bool{}
	for _, mutation := range plan {
		seen[mutation.Prefix] = true
	}
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"} {
		if !seen[prefix] {
			testingContext.Fatal("missing global route", prefix)
		}
	}
}

func TestIPv4OnlyPlanLeavesIPv6Untouched(t *testing.T) {
	settings := model.Defaults().Settings
	if settings.ProxyIPv6 {
		t.Fatal("IPv6 proxy must default to disabled")
	}
	plan := TunnelPlan("test", 123, settings)
	if len(plan) != 3 {
		t.Fatalf("expected one address and two IPv4 routes: %+v", plan)
	}
	for _, mutation := range plan {
		prefix := netip.MustParsePrefix(mutation.Prefix)
		if !prefix.Addr().Is4() {
			t.Fatalf("unexpected IPv6 mutation: %+v", mutation)
		}
	}
	settings.BypassLAN = false
	settings.BypassCIDRs = []string{"2001:db8::/32", "192.0.2.0/24"}
	routes, err := BypassPlan(model.Network{Name: "eth0", Gateway4: "192.0.2.1"}, settings, model.Profile{UpstreamBypass: []string{"2001:db8:1::1"}}, []netip.Addr{netip.MustParseAddr("2001:db8::1")})
	if err != nil || len(routes) != 1 || routes[0].Prefix != "192.0.2.0/24" {
		t.Fatalf("IPv6 must remain on system routes: %+v %v", routes, err)
	}
}
