package session

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/dnsproxy"
	"github.com/jerbe/desktun/internal/logbook"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/network"
	"github.com/jerbe/desktun/internal/recovery"
	"github.com/jerbe/desktun/internal/socks"
	"github.com/miekg/dns"
)

type Manager struct {
	mutex          sync.Mutex
	operation      sync.Mutex
	status         model.Status
	cancel         context.CancelFunc
	done           chan struct{}
	book           *logbook.Book
	journal        *recovery.Journal
	driver         network.Driver
	stateDirectory string
	coreDirectory  string
	stopping       bool
}

func New(stateDirectory, coreDirectory string, book *logbook.Book) (*Manager, error) {
	journal, err := recovery.Open(filepath.Join(stateDirectory, "journal.json"))
	if err != nil {
		return nil, err
	}
	manager := &Manager{status: model.Status{Phase: "idle"}, book: book, journal: journal, driver: network.Native{}, stateDirectory: stateDirectory, coreDirectory: coreDirectory}
	if len(journal.Entries) > 0 {
		manager.status.Phase = "recoveryRequired"
		manager.status.Error = "发现未完成的网络事务，需要恢复"
	}
	return manager, nil
}
func (manager *Manager) Status() model.Status {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	return manager.status
}
func (manager *Manager) phase(value string) {
	manager.mutex.Lock()
	if manager.stopping && value != "restoring" {
		manager.mutex.Unlock()
		return
	}
	manager.status.Phase = value
	manager.mutex.Unlock()
	manager.book.Add("info", "连接阶段：%s", value)
}

func (manager *Manager) Start(request model.StartRequest) error {
	if err := request.Profile.Validate(); err != nil {
		return err
	}
	if err := request.Settings.Validate(); err != nil {
		return err
	}
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	if manager.status.Phase != "idle" && manager.status.Phase != "failed" {
		return errors.New("当前会话未结束，请先断开或恢复网络")
	}
	ctx, cancel := context.WithCancel(context.Background())
	manager.cancel = cancel
	manager.done = make(chan struct{})
	manager.stopping = false
	id := model.NewID()
	manager.status = model.Status{Phase: "validating", SessionID: id, ProfileID: request.Profile.ID}
	manager.book.SetSecrets(request.Profile.Password)
	go manager.run(ctx, request, id, manager.done)
	return nil
}

func (manager *Manager) Stop() {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	manager.stopping = true
	if manager.cancel != nil {
		if manager.status.Phase != "restoring" {
			manager.status.Phase = "stopping"
		}
		manager.cancel()
	}
}
func (manager *Manager) Wait(ctx context.Context) error {
	manager.mutex.Lock()
	done := manager.done
	manager.mutex.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (manager *Manager) Recover(ctx context.Context) error {
	if !manager.operation.TryLock() {
		return errors.New("请先停止活动会话")
	}
	defer manager.operation.Unlock()
	manager.mutex.Lock()
	phase := manager.status.Phase
	if phase != "idle" && phase != "failed" && phase != "recoveryRequired" {
		manager.mutex.Unlock()
		return errors.New("请先停止活动会话")
	}
	manager.status.Phase = "restoring"
	manager.mutex.Unlock()
	manager.book.Add("info", "连接阶段：restoring")
	changedDNS := manager.journal.HasDNSChanges()
	err := manager.journal.Restore(ctx, manager.driver)
	if err == nil {
		if changedDNS {
			manager.flushDNS(ctx)
		}
		err = core.CleanupState(manager.stateDirectory)
	}
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	if err != nil {
		manager.status.Phase = "recoveryRequired"
		manager.status.Error = err.Error()
		return err
	}
	manager.status = model.Status{Phase: "idle"}
	manager.book.Add("info", "网络恢复完成")
	return nil
}

func (manager *Manager) flushDNS(ctx context.Context) {
	if err := network.FlushDNS(ctx); err != nil && ctx.Err() == nil {
		manager.book.Add("warn", "无法刷新系统 DNS 缓存：%s", err)
	}
}

func containsIPv4Answer(reply *dns.Msg) bool {
	for _, answer := range reply.Answer {
		if _, ok := answer.(*dns.A); ok {
			return true
		}
	}
	return false
}

func (manager *Manager) run(ctx context.Context, request model.StartRequest, id string, done chan struct{}) {
	manager.operation.Lock()
	defer manager.operation.Unlock()
	defer close(done)
	var process *core.Process
	var resolver *dnsproxy.Server
	err := func() error {
		startup, cancel := context.WithTimeout(ctx, 75*time.Second)
		defer cancel()
		if len(manager.journal.Entries) > 0 {
			if err := manager.journal.Restore(startup, manager.driver); err != nil {
				return err
			}
		}
		if err := core.Verify(manager.coreDirectory, true); err != nil {
			return err
		}
		if err := CheckAddresses(request.Settings); err != nil {
			return err
		}
		outbound, err := network.Discover(startup, request.Settings.Interface)
		if err != nil {
			return err
		}
		profile, endpoints, err := ResolveProxy(startup, request.Profile)
		if err != nil {
			return err
		}
		probe, err := socks.Test(startup, profile, request.Settings.HealthTarget)
		if err != nil {
			return err
		}
		if probe.UDP {
			if relay, err := socks.UDPRelay(startup, profile); err == nil {
				host, _, _ := net.SplitHostPort(relay)
				addresses, _ := net.DefaultResolver.LookupNetIP(startup, "ip", host)
				for _, address := range addresses {
					endpoints = append(endpoints, address.Unmap())
				}
			}
		}
		if request.Settings.DNSMode == "proxy" {
			resolver, err = dnsproxy.New(profile, request.Settings)
			if err != nil {
				return err
			}
			if err = resolver.Start(); err != nil {
				return err
			}
		}
		plan, err := BypassPlan(outbound, request.Settings, profile, endpoints)
		if err != nil {
			return err
		}
		manager.phase("preparing")
		manager.journal.SessionID = id
		for _, mutation := range plan {
			if err = manager.journal.Apply(startup, manager.driver, mutation); err != nil {
				return err
			}
		}
		manager.phase("starting")
		name := "dt" + id[:8]
		if runtime.GOOS == "darwin" {
			number, _ := strconv.ParseUint(id[:4], 16, 16)
			name = "utun" + strconv.Itoa(200+int(number)%2000)
		}
		if _, err = net.InterfaceByName(name); err == nil {
			return errors.New("生成的 TUN 名称已存在，请重试")
		}
		boundInterface := outbound.Name
		if address, parseErr := netip.ParseAddr(profile.Host); parseErr == nil && address.IsLoopback() {
			boundInterface = ""
		}
		process, err = core.Start(manager.coreDirectory, manager.stateDirectory, name, boundInterface, profile, request.Settings, manager.book)
		if err != nil {
			return err
		}
		var adapter *net.Interface
		deadline := time.NewTimer(12 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
	waiting:
		for {
			adapter, err = net.InterfaceByName(name)
			if err == nil {
				break
			}
			select {
			case <-startup.Done():
				return startup.Err()
			case <-deadline.C:
				return errors.New("等待 TUN 设备超时")
			case <-process.Done():
				return process.Error()
			case <-ticker.C:
				continue waiting
			}
		}
		process.ConfigLoaded()
		if err = network.ConfigureLink(startup, name, adapter.Index, request.Settings.MTU); err != nil {
			return err
		}
		for _, mutation := range TunnelPlan(name, adapter.Index, request.Settings) {
			if err = manager.journal.Apply(startup, manager.driver, mutation); err != nil {
				return err
			}
		}
		if resolver != nil {
			mutation := network.Mutation{Kind: "dns", Interface: name, Index: adapter.Index, After: "127.0.0.1,::1"}
			if runtime.GOOS == "darwin" {
				mutation.Interface = outbound.Name
				mutation.Index = outbound.Index
				mutation.Service = outbound.Service
			}
			if runtime.GOOS == "windows" {
				adapters := model.Interfaces()
				for _, item := range adapters {
					if !item.Up {
						continue
					}
					for _, family := range []int{4, 6} {
						dnsMutation := network.Mutation{Kind: "dns", Interface: item.Name, Index: item.Index, DNSFamily: family, After: "127.0.0.1|0"}
						if family == 6 {
							dnsMutation.After = "::1|0"
						}
						if err = manager.journal.Apply(startup, manager.driver, dnsMutation); err != nil {
							return err
						}
					}
				}
			} else if err = manager.journal.Apply(startup, manager.driver, mutation); err != nil {
				return err
			}
		}
		manager.phase("verifying")
		if resolver != nil {
			query := new(dns.Msg)
			query.SetQuestion("example.com.", dns.TypeA)
			reply, _, err := (&dns.Client{Timeout: 10 * time.Second}).ExchangeContext(startup, query, "127.0.0.1:53")
			if err != nil || reply == nil || reply.Rcode != dns.RcodeSuccess || !containsIPv4Answer(reply) {
				return errors.New("经代理的 DNS 检查失败")
			}
			manager.flushDNS(startup)
		}
		dnsAddress := ""
		if resolver != nil {
			dnsAddress = "127.0.0.1:53"
		}
		check, err := newTunnelHealthCheck(name, adapter.Index, dnsAddress)
		if err != nil {
			return err
		}
		check.ipv6Disabled = !request.Settings.ProxyIPv6
		health := check.verify(startup, healthTarget{endpoint: request.Settings.HealthTarget})
		stack, err := health.status()
		if startup.Err() != nil {
			return startup.Err()
		}
		if err != nil {
			return err
		}
		if !stack.IPv4 || (!stack.IPv6Disabled && !stack.IPv6) {
			family, reason := "IPv6", stack.IPv6Error
			if !stack.IPv4 {
				family, reason = "IPv4", stack.IPv4Error
			}
			manager.book.Add("warn", "%s 检查目标 %s：%s", family, request.Settings.HealthTarget, reason)
		}
		cancel()
		if resolver != nil && check.confirmsDNSFallback(ctx, health) {
			resolver.SetAddressFamilies(stack.IPv4, stack.IPv6)
			stack.DNSFiltered = true
			manager.book.Add("info", "多个独立 HTTPS 站点确认 %s 握手中断，已启用代理 DNS 降级", health.stalledFamily())
			manager.flushDNS(ctx)
		}
		manager.mutex.Lock()
		if err := ctx.Err(); err != nil {
			manager.mutex.Unlock()
			return err
		}
		manager.status.Phase = "connected"
		manager.status.Since = time.Now()
		manager.status.Interface = outbound.Name
		manager.status.TunName = name
		manager.status.UDP = probe.UDP
		manager.status.Stack = &stack
		manager.mutex.Unlock()
		manager.book.Add("info", "隧道已连接：%s → %s", name, outbound.Name)
		return manager.watch(ctx, process, name, request.Settings.Interface, outbound)
	}()
	manager.phase("restoring")
	restoreContext, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	changedDNS := manager.journal.HasDNSChanges()
	restoreErr := manager.journal.Restore(restoreContext, manager.driver)
	cancel()
	resolver.Close()
	process.Stop()
	if restoreErr == nil && changedDNS {
		manager.flushDNS(context.Background())
	}
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	manager.cancel = nil
	if restoreErr != nil {
		manager.status.Phase = "recoveryRequired"
		manager.status.Error = "网络恢复未完成：" + restoreErr.Error()
		manager.book.Add("error", "%s", manager.status.Error)
	} else if manager.stopping || errors.Is(err, context.Canceled) {
		manager.status = model.Status{Phase: "idle"}
		manager.book.Add("info", "已断开，网络设置已恢复")
	} else {
		manager.status.Phase = "failed"
		if err != nil {
			manager.status.Error = logbook.Redact(err.Error())
		}
		manager.book.Add("error", "连接失败：%s", manager.status.Error)
	}
}

func (manager *Manager) watch(ctx context.Context, process *core.Process, name, preferred string, outbound model.Network) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var lastRX, lastTX uint64
	lastTime := time.Now()
	checks := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-process.Done():
			return process.Error()
		case now := <-ticker.C:
			rx, tx, err := network.Counters(ctx, name)
			if err == nil {
				elapsed := now.Sub(lastTime).Seconds()
				manager.mutex.Lock()
				manager.status.RxBytes = rx
				manager.status.TxBytes = tx
				if rx >= lastRX && tx >= lastTX && elapsed > 0 {
					manager.status.RxRate = uint64(float64(rx-lastRX) / elapsed)
					manager.status.TxRate = uint64(float64(tx-lastTX) / elapsed)
				}
				manager.mutex.Unlock()
				lastRX = rx
				lastTX = tx
				lastTime = now
			}
			checks++
			if checks%4 == 0 {
				current, err := network.Discover(ctx, preferred)
				if err != nil || !sameOutbound(outbound, current) {
					return errors.New("出口网络已变化，已停止隧道以重新评估出口")
				}
			}
		}
	}
}

func sameOutbound(expected, current model.Network) bool {
	return expected.Index == current.Index && expected.Name == current.Name &&
		expected.Gateway4 == current.Gateway4 && expected.Gateway6 == current.Gateway6 &&
		expected.Service == current.Service && slices.Equal(expected.Addresses, current.Addresses)
}

func AddressesForTest(values ...string) []netip.Addr {
	addresses := []netip.Addr{}
	for _, value := range values {
		addresses = append(addresses, netip.MustParseAddr(value))
	}
	return addresses
}
