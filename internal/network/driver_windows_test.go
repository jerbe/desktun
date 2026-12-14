package network

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWindowsReadOnlyNetworkIntegration(testingContext *testing.T) {
	if os.Getenv("DESKTUN_NATIVE_READ_TEST") != "1" {
		testingContext.Skip("enable DESKTUN_NATIVE_READ_TEST for read-only host inspection")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	outbound, err := Discover(ctx, "")
	if err != nil {
		testingContext.Fatal(err)
	}
	ctx, closeCommands := WithPowerShellSession(ctx)
	defer closeCommands()
	state, err := (Native{}).Current(ctx, Mutation{
		Kind: "route", Interface: outbound.Name, Index: outbound.Index, Prefix: "0.0.0.0/0", AllowExisting: true,
	})
	if err != nil || state != "present" {
		testingContext.Fatalf("default route: %q %v", state, err)
	}
	for _, family := range []int{4, 6} {
		state, err := (Native{}).Current(ctx, Mutation{Kind: "dns", Interface: outbound.Name, Index: outbound.Index, DNSFamily: family})
		if err != nil || state == "absent" {
			testingContext.Fatalf("family %d: %q %v", family, state, err)
		}
	}
	if _, _, err = Counters(ctx, outbound.Name); err != nil {
		testingContext.Fatal(err)
	}
}

func TestWindowsPowerShellSessionRetainsProcessAfterCommandError(testingContext *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, closeCommands := WithPowerShellSession(ctx)
	defer closeCommands()

	pid, err := PowerShell(ctx, "$PID", nil)
	if err != nil || pid == "" {
		testingContext.Fatalf("could not read PowerShell PID: %q %v", pid, err)
	}
	if _, err := PowerShell(ctx, "throw '命令失败'", nil); err == nil || !strings.Contains(err.Error(), "命令失败") {
		testingContext.Fatalf("command error was lost: %v", err)
	}
	const payload = "网卡 ' \" $(throw 'payload must stay data')"
	output, err := PowerShell(ctx, "$PID.ToString() + ':' + $p.text", map[string]string{"text": payload})
	if err != nil || output != pid+":"+payload {
		testingContext.Fatalf("worker was replaced or payload changed: %q %v", output, err)
	}
}

func TestWindowsPowerShellSessionRestartsAfterTimeout(testingContext *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, closeCommands := WithPowerShellSession(ctx)
	defer closeCommands()

	if _, err := PowerShell(ctx, "$global:restoreTestMarker='present'", nil); err != nil {
		testingContext.Fatal(err)
	}
	bounded, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	_, err := PowerShell(bounded, "Start-Sleep -Seconds 30; 'old reply'", nil)
	stop()
	if !errors.Is(err, context.DeadlineExceeded) {
		testingContext.Fatalf("command did not time out: %v", err)
	}
	output, err := PowerShell(ctx, "if ($global:restoreTestMarker) {throw 'stale worker'}; 'ready'", nil)
	if err != nil || output != "ready" {
		testingContext.Fatalf("next command could not use a fresh worker: %q %v", output, err)
	}
}

func TestWindowsDNSStateUsesConfiguredServersWhenProtocolIsInactive(testingContext *testing.T) {
	for _, fixture := range []struct {
		name       string
		family     int
		effective  []string
		configured string
		wanted     string
	}{
		{name: "automatic IPv4 ignores leased server addresses", family: 4, effective: []string{"192.0.2.1"}, wanted: "|1"},
		{name: "static IPv4", family: 4, effective: []string{"127.0.0.1"}, configured: "127.0.0.1", wanted: "127.0.0.1|0"},
		{name: "static inactive IPv6", family: 6, configured: "::1", wanted: "::1|0"},
		{name: "automatic inactive IPv6", family: 6, wanted: "|1"},
		{name: "configured state differs from effective state", family: 4, effective: []string{"192.0.2.1"}, configured: "127.0.0.1", wanted: "127.0.0.1|0"},
		{name: "configured list separators", family: 4, configured: "192.0.2.1, 192.0.2.2\t192.0.2.3", wanted: "192.0.2.1,192.0.2.2,192.0.2.3|0"},
	} {
		testingContext.Run(fixture.name, func(testingContext *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			script := `function Get-DnsClientServerAddress {param($InterfaceIndex,$AddressFamily);@{ServerAddresses=$p.effective}}
function Get-NetAdapter {param($InterfaceIndex,[switch]$IncludeHidden);@{InterfaceGuid='test-guid'}}
function Get-ItemProperty {param($LiteralPath,$Name,$ErrorAction);@{NameServer=$p.configured}}
` + windowsDNSStateScript
			payload := map[string]any{"index": 1, "dnsFamily": fixture.family, "effective": fixture.effective, "configured": fixture.configured}
			actual, err := PowerShell(ctx, script, payload)
			if err != nil || actual != fixture.wanted {
				testingContext.Fatalf("got %q, want %q: %v", actual, fixture.wanted, err)
			}
		})
	}
}

func TestWindowsDNSResetUsesSpecificAddressFamilyAndChecksExitCode(testingContext *testing.T) {
	for _, fixture := range []struct {
		name     string
		family   string
		exitCode int
	}{
		{name: "IPv4", family: "ipv4"},
		{name: "IPv6", family: "ipv6"},
		{name: "command failure", family: "ipv6", exitCode: 1},
	} {
		testingContext.Run(fixture.name, func(testingContext *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			script := `function Invoke-TestNetsh {
if(($args -join ' ') -ne ('interface '+$p.family+' set dnsservers name=17 source=dhcp')){throw 'unexpected per-family reset arguments'}
$global:LASTEXITCODE=$p.exitCode
}
function Set-DnsClientServerAddress {throw 'global DNS reset must never be used'}
` + windowsDNSResetScript + ";'done'"
			payload := map[string]any{"index": 17, "family": fixture.family, "command": "Invoke-TestNetsh", "exitCode": fixture.exitCode}
			actual, err := PowerShell(ctx, script, payload)
			if fixture.exitCode == 0 {
				if err != nil || actual != "done" {
					testingContext.Fatalf("per-family reset failed: %q: %v", actual, err)
				}
			} else if err == nil {
				testingContext.Fatal("failed reset command was accepted")
			}
		})
	}
}

func TestWindowsRouteCheckSeparatesOwnedAndExternalRoutes(testingContext *testing.T) {
	for _, scenario := range []struct {
		name, nextHop, expected  string
		restoring, allowExisting bool
	}{
		{name: "foreign conflicts on apply", nextHop: "192.0.2.2", expected: "conflict"},
		{name: "existing bypass remains usable", nextHop: "192.0.2.2", expected: "present", allowExisting: true},
		{name: "foreign replacement survives restore", nextHop: "192.0.2.2", expected: "absent", restoring: true},
		{name: "owned route still present", nextHop: "192.0.2.1", expected: "present", restoring: true},
	} {
		testingContext.Run(scenario.name, func(testingContext *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			script := `function Get-NetRoute {
param($DestinationPrefix,$PolicyStore,$ErrorAction)
if($PolicyStore -ne 'ActiveStore'){throw 'expected active routes only'}
@{InterfaceIndex=17;NextHop=$p.nextHop;RouteMetric=7;Protocol='NetMgmt'}
}
` + windowsRouteStateScript
			payload := map[string]any{"prefix": "192.0.2.50/32", "index": 17, "gateway": "192.0.2.1", "nextHop": scenario.nextHop, "restoring": scenario.restoring, "allowExisting": scenario.allowExisting}
			actual, err := PowerShell(ctx, script, payload)
			if err != nil || actual != scenario.expected {
				testingContext.Fatalf("state=%q, want %q: %v", actual, scenario.expected, err)
			}
		})
	}
}
