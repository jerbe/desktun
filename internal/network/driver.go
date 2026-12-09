package network

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jerbe/desktun/internal/model"
)

type Mutation struct {
	Kind          string `json:"kind"`
	Interface     string `json:"interface"`
	Index         int    `json:"index"`
	Prefix        string `json:"prefix,omitempty"`
	Gateway       string `json:"gateway,omitempty"`
	Service       string `json:"service,omitempty"`
	Before        string `json:"before"`
	After         string `json:"after"`
	AllowExisting bool   `json:"allowExisting,omitempty"`
	DNSFamily     int    `json:"dnsFamily,omitempty"`
}

type Driver interface {
	Current(context.Context, Mutation) (string, error)
	Set(context.Context, Mutation, string) error
}

type Native struct{}

const windowsDNSStateScript = `$family='IPv4';$protocol='Tcpip'
if($p.dnsFamily -eq 6){$family='IPv6';$protocol='Tcpip6'}
$null=Get-DnsClientServerAddress -InterfaceIndex $p.index -AddressFamily $family
$guid=(Get-NetAdapter -InterfaceIndex $p.index -IncludeHidden).InterfaceGuid
$registry='HKLM:\SYSTEM\CurrentControlSet\Services\'+$protocol+'\Parameters\Interfaces\'+$guid
$static=(Get-ItemProperty -LiteralPath $registry -Name NameServer -ErrorAction SilentlyContinue).NameServer
if([string]::IsNullOrWhiteSpace($static)){'|1'}else{(@($static -split '[,\s]+'|Where-Object{$_}) -join ',')+'|0'}`

const windowsDNSResetScript = `& $p.command interface $p.family set dnsservers ('name='+$p.index) source=dhcp
if($LASTEXITCODE -ne 0){throw ('按地址族恢复 DNS 失败，退出码：'+$LASTEXITCODE)}`

const windowsRouteStateScript = `$all=@(Get-NetRoute -PolicyStore ActiveStore -DestinationPrefix $p.prefix -ErrorAction SilentlyContinue)
$matching=@($all|Where-Object{$_.InterfaceIndex -eq $p.index -and ($p.allowExisting -or ($_.NextHop -eq $p.gateway -and $_.RouteMetric -eq 7 -and $_.Protocol -eq 'NetMgmt'))})
if($matching.Count -gt 0){'present'}elseif($all.Count -gt 0 -and -not $p.restoring){'conflict'}else{'absent'}`

func Run(ctx context.Context, name string, arguments ...string) (string, error) {
	var executable string
	if runtime.GOOS == "windows" {
		root := systemDirectory()
		if strings.EqualFold(name, "powershell") {
			executable = filepath.Join(root, "WindowsPowerShell", "v1.0", "powershell.exe")
		} else {
			return "", errors.New("不允许的系统命令")
		}
	} else {
		allowed := map[string]bool{"ip": true, "resolvectl": true, "route": true, "netstat": true, "ifconfig": true, "networksetup": true}
		if !allowed[name] {
			return "", errors.New("不允许的系统命令")
		}
		for _, directory := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
			candidate := filepath.Join(directory, name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				executable = candidate
				break
			}
		}
	}
	if executable == "" {
		return "", fmt.Errorf("缺少系统命令 %s", name)
	}
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	command := exec.CommandContext(bounded, executable, arguments...)
	command.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	if runtime.GOOS == "windows" {
		root := systemDirectory()
		command.Env = append(command.Env, "PSModulePath="+filepath.Join(root, "WindowsPowerShell", "v1.0", "Modules"), "PATH="+root+";"+filepath.Dir(root))
	}
	hideCommand(command)
	output, err := command.Output()
	if err != nil {
		var exitError *exec.ExitError
		if errors.As(err, &exitError) && len(exitError.Stderr) > 0 {
			output = exitError.Stderr
		}
		return "", fmt.Errorf("%s 执行失败：%s", name, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func PowerShell(ctx context.Context, script string, payload any) (string, error) {
	data, _ := json.Marshal(payload)
	source := "$ErrorActionPreference='Stop';$ProgressPreference='SilentlyContinue';$WarningPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;$p=ConvertFrom-Json ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + base64.StdEncoding.EncodeToString(data) + "')));" + script
	encoded := utf16.Encode([]rune(source))
	buffer := make([]byte, len(encoded)*2)
	for index, value := range encoded {
		buffer[index*2] = byte(value)
		buffer[index*2+1] = byte(value >> 8)
	}
	return Run(ctx, "powershell", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(buffer))
}

func FlushDNS(ctx context.Context) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := PowerShell(bounded, `Clear-DnsClientCache`, nil)
	return err
}

func Discover(ctx context.Context, preferred string) (model.Network, error) {
	switch runtime.GOOS {
	case "windows":
		output, err := PowerShell(ctx, `$routes=@(Get-NetRoute -AddressFamily IPv4 -DestinationPrefix '0.0.0.0/0' | Where-Object { $_.NextHop -ne '0.0.0.0' -and ($p -eq '' -or $_.InterfaceAlias -eq $p) } | Sort-Object @{Expression={$_.RouteMetric+(Get-NetIPInterface -InterfaceIndex $_.InterfaceIndex -AddressFamily IPv4).InterfaceMetric}});if($routes.Count -eq 0){throw '没有找到 IPv4 默认出口'};$r=$routes[0];$v6=Get-NetRoute -AddressFamily IPv6 -DestinationPrefix '::/0' -InterfaceIndex $r.InterfaceIndex -ErrorAction SilentlyContinue|Sort-Object RouteMetric|Select-Object -First 1;@{name=$r.InterfaceAlias;index=$r.InterfaceIndex;gateway4=$r.NextHop;gateway6=$v6.NextHop}|ConvertTo-Json -Compress`, preferred)
		if err != nil {
			return model.Network{}, err
		}
		var result model.Network
		err = json.Unmarshal([]byte(output), &result)
		return withAddresses(result), err
	case "linux":
		output, err := Run(ctx, "ip", "-j", "-4", "route", "show", "default")
		if err != nil {
			return model.Network{}, err
		}
		var routes []struct {
			Dev     string `json:"dev"`
			Gateway string `json:"gateway"`
			Metric  int    `json:"metric"`
		}
		if err = json.Unmarshal([]byte(output), &routes); err != nil {
			return model.Network{}, err
		}
		sort.SliceStable(routes, func(left, right int) bool { return routes[left].Metric < routes[right].Metric })
		for _, route := range routes {
			if preferred != "" && route.Dev != preferred {
				continue
			}
			adapter, err := net.InterfaceByName(route.Dev)
			if err != nil {
				continue
			}
			result := model.Network{Name: route.Dev, Index: adapter.Index, Gateway4: route.Gateway}
			output, _ = Run(ctx, "ip", "-j", "-6", "route", "show", "default", "dev", route.Dev)
			var ipv6 []struct {
				Gateway string `json:"gateway"`
			}
			_ = json.Unmarshal([]byte(output), &ipv6)
			if len(ipv6) > 0 {
				result.Gateway6 = ipv6[0].Gateway
			}
			return withAddresses(result), nil
		}
	case "darwin":
		output, err := Run(ctx, "route", "-n", "get", "default")
		if err != nil {
			return model.Network{}, err
		}
		result := model.Network{}
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 {
				if fields[0] == "gateway:" {
					result.Gateway4 = fields[1]
				}
				if fields[0] == "interface:" {
					result.Name = fields[1]
				}
			}
		}
		if preferred != "" && preferred != result.Name {
			return result, errors.New("macOS 首版要求所选网卡是当前默认出口")
		}
		adapter, err := net.InterfaceByName(result.Name)
		if err != nil {
			return result, err
		}
		result.Index = adapter.Index
		output, _ = Run(ctx, "route", "-n", "get", "-inet6", "default")
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[0] == "gateway:" {
				result.Gateway6 = fields[1]
			}
		}
		output, err = Run(ctx, "networksetup", "-listnetworkserviceorder")
		if err != nil {
			return result, err
		}
		service := ""
		for _, line := range strings.Split(output, "\n") {
			if strings.HasPrefix(line, "(") && !strings.Contains(line, "Hardware Port:") {
				if end := strings.Index(line, ") "); end >= 0 {
					service = line[end+2:]
				}
			}
			if strings.Contains(line, "Device: "+result.Name+")") {
				result.Service = service
				break
			}
		}
		if result.Service == "" {
			return result, errors.New("无法确定默认网卡对应的 macOS 网络服务")
		}
		return withAddresses(result), nil
	}
	return model.Network{}, errors.New("没有找到可用的默认出口")
}

func withAddresses(outbound model.Network) model.Network {
	adapter, err := net.InterfaceByIndex(outbound.Index)
	if err != nil || adapter.Name != outbound.Name {
		return outbound
	}
	addresses, _ := adapter.Addrs()
	for _, address := range addresses {
		outbound.Addresses = append(outbound.Addresses, address.String())
	}
	sort.Strings(outbound.Addresses)
	return outbound
}

func (Native) Current(ctx context.Context, mutation Mutation) (string, error) {
	adapter, err := net.InterfaceByName(mutation.Interface)
	if err != nil || adapter.Index != mutation.Index {
		return "absent", nil
	}
	switch mutation.Kind {
	case "address":
		addresses, err := adapter.Addrs()
		if err != nil {
			return "", err
		}
		wanted, _ := netip.ParsePrefix(mutation.Prefix)
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err == nil && prefix == wanted {
				return "present", nil
			}
		}
		return "absent", nil
	case "route":
		return routeCurrent(ctx, mutation)
	case "dns":
		switch runtime.GOOS {
		case "windows":
			return PowerShell(ctx, windowsDNSStateScript, mutation)
		case "darwin":
			output, err := Run(ctx, "networksetup", "-getdnsservers", mutation.Service)
			if strings.Contains(output, "aren't any DNS Servers") {
				return "", err
			}
			return strings.Join(strings.Fields(output), ","), err
		case "linux":
			output, err := Run(ctx, "resolvectl", "dns", mutation.Interface)
			if err != nil {
				return "", err
			}
			if split := strings.Index(output, ":"); split >= 0 {
				output = output[split+1:]
			}
			return strings.Join(strings.Fields(output), ","), nil
		}
	}
	return "", errors.New("未知的网络操作")
}

func routeCurrent(ctx context.Context, mutation Mutation) (string, error) {
	switch runtime.GOOS {
	case "windows":
		return PowerShell(ctx, windowsRouteStateScript, map[string]any{
			"prefix": mutation.Prefix, "index": mutation.Index, "gateway": mutation.Gateway,
			"allowExisting": mutation.AllowExisting, "restoring": mutation.Before == "absent",
		})
	case "linux":
		family := "-4"
		if strings.Contains(mutation.Prefix, ":") {
			family = "-6"
		}
		output, err := Run(ctx, "ip", "-j", family, "route", "show", "exact", mutation.Prefix)
		if err != nil {
			return "", err
		}
		var routes []struct {
			Dev      string `json:"dev"`
			Gateway  string `json:"gateway"`
			Metric   int    `json:"metric"`
			Protocol string `json:"protocol"`
		}
		if err = json.Unmarshal([]byte(output), &routes); err != nil {
			return "", err
		}
		for _, route := range routes {
			if route.Dev == mutation.Interface && (mutation.AllowExisting || route.Gateway == mutation.Gateway && route.Metric == 7 && route.Protocol == "static") {
				return "present", nil
			}
		}
		if len(routes) > 0 && mutation.Before != "absent" {
			return "conflict", nil
		}
	case "darwin":
		family := "inet"
		if strings.Contains(mutation.Prefix, ":") {
			family = "inet6"
		}
		output, err := Run(ctx, "netstat", "-rn", "-f", family)
		if err != nil {
			return "", err
		}
		return darwinRouteCurrent(output, mutation), nil
	}
	return "absent", nil
}

func darwinRouteCurrent(output string, mutation Mutation) string {
	wanted, err := netip.ParsePrefix(mutation.Prefix)
	if err != nil {
		return "conflict"
	}
	conflict := false
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		parts := strings.SplitN(fields[0], "/", 2)
		parts[0], _, _ = strings.Cut(parts[0], "%")
		if !strings.Contains(parts[0], ":") {
			segments := strings.Split(parts[0], ".")
			for len(segments) < 4 {
				segments = append(segments, "0")
			}
			parts[0] = strings.Join(segments, ".")
		}
		parsed, err := model.ParsePrefix(strings.Join(parts, "/"))
		if err != nil || parsed.Masked() != wanted.Masked() {
			continue
		}
		if fields[3] == mutation.Interface && (mutation.AllowExisting || (mutation.Gateway == "" || fields[1] == mutation.Gateway) && strings.Contains(fields[2], "S")) {
			return "present"
		}
		conflict = true
	}
	if conflict && mutation.Before != "absent" {
		return "conflict"
	}
	return "absent"
}

func (Native) Set(ctx context.Context, mutation Mutation, desired string) error {
	adapter, err := net.InterfaceByName(mutation.Interface)
	if err != nil {
		return err
	}
	if adapter.Index != mutation.Index {
		return fmt.Errorf("网卡 %s 的接口索引已变化", mutation.Interface)
	}
	switch mutation.Kind {
	case "route":
		return routeSet(ctx, mutation, desired == "present")
	case "address":
		prefix, err := netip.ParsePrefix(mutation.Prefix)
		if err != nil {
			return err
		}
		present := desired == "present"
		switch runtime.GOOS {
		case "windows":
			script := `New-NetIPAddress -InterfaceIndex $p.index -IPAddress $p.ip -PrefixLength $p.bits -PolicyStore ActiveStore|Out-Null`
			if !present {
				script = `Get-NetIPAddress -PolicyStore ActiveStore -InterfaceIndex $p.index -IPAddress $p.ip -ErrorAction SilentlyContinue|Remove-NetIPAddress -Confirm:$false`
			}
			_, err = PowerShell(ctx, script, map[string]any{"index": mutation.Index, "ip": prefix.Addr().String(), "bits": prefix.Bits()})
		case "linux":
			action := "add"
			if !present {
				action = "del"
			}
			_, err = Run(ctx, "ip", "address", action, mutation.Prefix, "dev", mutation.Interface)
		case "darwin":
			family := "inet6"
			if prefix.Addr().Is4() {
				family = "inet"
			}
			if !present {
				_, err = Run(ctx, "ifconfig", mutation.Interface, family, prefix.Addr().String(), "-alias")
			} else if prefix.Addr().Is4() {
				_, err = Run(ctx, "ifconfig", mutation.Interface, "inet", prefix.Addr().String(), prefix.Addr().Next().String(), "netmask", net.IP(net.CIDRMask(prefix.Bits(), 32)).String(), "up")
			} else {
				_, err = Run(ctx, "ifconfig", mutation.Interface, "inet6", prefix.Addr().String(), "prefixlen", strconv.Itoa(prefix.Bits()), "alias")
			}
		}
		return err
	case "dns":
		servers := []string{}
		if desired != "" && desired != "absent" {
			servers = strings.Split(desired, ",")
		}
		switch runtime.GOOS {
		case "windows":
			parts := strings.Split(desired, "|")
			servers = []string{}
			if len(parts) > 0 && parts[0] != "" {
				servers = strings.Split(parts[0], ",")
			}
			automatic := len(parts) < 2 || parts[1] == "1"
			family := "IPv4"
			if mutation.DNSFamily == 6 {
				family = "IPv6"
			}
			if automatic {
				_, err := PowerShell(ctx, windowsDNSResetScript, map[string]any{"index": mutation.Index, "family": strings.ToLower(family), "command": filepath.Join(systemDirectory(), "netsh.exe")})
				return err
			}
			script := `Get-DnsClientServerAddress -InterfaceIndex $p.index -AddressFamily $p.family|Set-DnsClientServerAddress -ServerAddresses $p.servers`
			_, err := PowerShell(ctx, script, map[string]any{"index": mutation.Index, "servers": servers, "family": family})
			return err
		case "darwin":
			if len(servers) == 0 {
				servers = []string{"Empty"}
			}
			_, err := Run(ctx, "networksetup", append([]string{"-setdnsservers", mutation.Service}, servers...)...)
			return err
		case "linux":
			if len(servers) == 0 {
				_, err := Run(ctx, "resolvectl", "revert", mutation.Interface)
				return err
			}
			if _, err := Run(ctx, "resolvectl", append([]string{"dns", mutation.Interface}, servers...)...); err != nil {
				return err
			}
			_, err := Run(ctx, "resolvectl", "domain", mutation.Interface, "~.")
			return err
		}
	}
	return errors.New("未知的网络操作")
}

func routeSet(ctx context.Context, mutation Mutation, present bool) error {
	switch runtime.GOOS {
	case "windows":
		script := `New-NetRoute -DestinationPrefix $p.prefix -InterfaceIndex $p.index -NextHop $p.gateway -RouteMetric 7 -PolicyStore ActiveStore -Protocol NetMgmt|Out-Null`
		if !present {
			script = `Get-NetRoute -PolicyStore ActiveStore -DestinationPrefix $p.prefix -InterfaceIndex $p.index -ErrorAction SilentlyContinue|Where-Object{$_.NextHop -eq $p.gateway -and $_.RouteMetric -eq 7 -and $_.Protocol -eq 'NetMgmt'}|Remove-NetRoute -Confirm:$false`
		}
		_, err := PowerShell(ctx, script, mutation)
		return err
	case "linux":
		action := "add"
		if !present {
			action = "del"
		}
		arguments := []string{"route", action, mutation.Prefix}
		if strings.Contains(mutation.Prefix, ":") {
			arguments = append([]string{"-6"}, arguments...)
		}
		if mutation.Gateway != "" {
			arguments = append(arguments, "via", mutation.Gateway)
		}
		arguments = append(arguments, "dev", mutation.Interface, "metric", "7", "proto", "static")
		_, err := Run(ctx, "ip", arguments...)
		return err
	case "darwin":
		action := "add"
		if !present {
			action = "delete"
		}
		arguments := []string{"-n", action}
		if strings.Contains(mutation.Prefix, ":") {
			arguments = append(arguments, "-inet6")
		}
		arguments = append(arguments, "-net", mutation.Prefix)
		if mutation.Gateway != "" {
			arguments = append(arguments, mutation.Gateway)
		} else {
			arguments = append(arguments, "-interface", mutation.Interface)
		}
		_, err := Run(ctx, "route", arguments...)
		return err
	}
	return errors.New("系统不受支持")
}

func ConfigureLink(ctx context.Context, name string, index, mtu int) error {
	switch runtime.GOOS {
	case "windows":
		_, err := PowerShell(ctx, `Set-NetIPInterface -InterfaceIndex $p.index -NlMtuBytes $p.mtu -InterfaceMetric 1 -Forwarding Disabled`, map[string]int{"index": index, "mtu": mtu})
		return err
	case "linux":
		_, err := Run(ctx, "ip", "link", "set", "dev", name, "mtu", strconv.Itoa(mtu), "up")
		return err
	case "darwin":
		_, err := Run(ctx, "ifconfig", name, "mtu", strconv.Itoa(mtu), "up")
		return err
	}
	return errors.New("系统不受支持")
}

func Counters(ctx context.Context, name string) (uint64, uint64, error) {
	switch runtime.GOOS {
	case "windows":
		output, err := PowerShell(ctx, `$s=Get-NetAdapterStatistics -Name $p;@{rx=$s.ReceivedBytes;tx=$s.SentBytes}|ConvertTo-Json -Compress`, name)
		if err != nil {
			return 0, 0, err
		}
		var result struct {
			Rx uint64 `json:"rx"`
			Tx uint64 `json:"tx"`
		}
		err = json.Unmarshal([]byte(output), &result)
		return result.Rx, result.Tx, err
	case "linux":
		rx, err := os.ReadFile(filepath.Join("/sys/class/net", name, "statistics/rx_bytes"))
		if err != nil {
			return 0, 0, err
		}
		tx, err := os.ReadFile(filepath.Join("/sys/class/net", name, "statistics/tx_bytes"))
		first, _ := strconv.ParseUint(strings.TrimSpace(string(rx)), 10, 64)
		second, _ := strconv.ParseUint(strings.TrimSpace(string(tx)), 10, 64)
		return first, second, err
	case "darwin":
		output, err := Run(ctx, "netstat", "-ibn", "-I", name)
		if err != nil {
			return 0, 0, err
		}
		lines := strings.Split(output, "\n")
		if len(lines) < 2 {
			return 0, 0, errors.New("流量统计暂不可用")
		}
		header := strings.Fields(lines[0])
		rxIndex, txIndex := -1, -1
		for index, field := range header {
			if field == "Ibytes" {
				rxIndex = index
			}
			if field == "Obytes" {
				txIndex = index
			}
		}
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if rxIndex >= 0 && txIndex >= 0 && len(fields) > txIndex && strings.HasPrefix(fields[2], "<Link") {
				rx, _ := strconv.ParseUint(fields[rxIndex], 10, 64)
				tx, _ := strconv.ParseUint(fields[txIndex], 10, 64)
				return rx, tx, nil
			}
		}
	}
	return 0, 0, errors.New("流量统计暂不可用")
}
