package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/ipc"
	"github.com/jerbe/desktun/internal/logbook"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/network"
	"github.com/jerbe/desktun/internal/privilege"
	"github.com/jerbe/desktun/internal/secure"
	"github.com/jerbe/desktun/internal/session"
)

func execute() error {
	sessionID := flag.String("session", "", "IPC session")
	owner := flag.String("owner", "", "owner identity")
	tokenPath := flag.String("token", "", "authentication token file")
	version := flag.Bool("version", false, "print version")
	check := flag.Bool("check", false, "print read-only environment checks")
	recoverOnly := flag.Bool("recover", false, "restore unfinished network transactions and exit")
	supervisor := flag.String("core-supervisor", "", "internal macOS core lifetime supervisor")
	flag.Parse()
	if *version {
		fmt.Println(model.Version)
		return nil
	}
	if *check {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		outbound, err := network.Discover(ctx, "")
		result := map[string]any{"version": model.Version, "elevated": secure.Elevated(), "interfaces": model.Interfaces(), "network": outbound}
		if err != nil {
			result["networkError"] = err.Error()
		}
		if err = core.Verify(core.Directory(), false); err != nil {
			result["coreError"] = err.Error()
		}
		data, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	if !secure.Elevated() {
		return errors.New("权限助手需要管理员授权")
	}
	if !*recoverOnly && *supervisor == "" {
		if err := secure.ValidateSession(*sessionID); err != nil {
			return err
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err = secure.CheckInstall(executable); err != nil {
		return err
	}
	if *supervisor != "" {
		return core.Supervise(*supervisor)
	}
	if err = core.ContainChildren(); err != nil {
		return fmt.Errorf("无法建立核心进程生命周期隔离：%w", err)
	}
	token := ""
	if !*recoverOnly {
		token, err = secure.ReadToken(*tokenPath, *owner)
		if err != nil {
			return err
		}
	}
	stateDirectory, err := secure.StateDirectory()
	if err != nil {
		return err
	}
	releaseGlobal, err := secure.GlobalLock()
	if err != nil {
		return err
	}
	defer releaseGlobal()
	lock := flock.New(filepath.Join(stateDirectory, "network.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("另一 DeskTun 权限助手正在管理网络")
	}
	defer lock.Close()
	book := logbook.New()
	manager, err := session.New(stateDirectory, core.Directory(), book)
	if err != nil {
		return err
	}
	if *recoverOnly {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err = manager.Recover(ctx); err != nil {
			return err
		}
		fmt.Println("DeskTun 网络恢复完成")
		return nil
	}
	listener, err := ipc.Listen(*sessionID, *owner)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var heartbeat atomic.Int64
	heartbeat.Store(time.Now().UnixNano())
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				manager.Stop()
				return
			case <-ticker.C:
				if time.Since(time.Unix(0, heartbeat.Load())) > 25*time.Second {
					book.Add("warn", "应用心跳中断，正在恢复网络")
					manager.Stop()
					wait, cancelWait := context.WithTimeout(context.Background(), 70*time.Second)
					_ = manager.Wait(wait)
					cancelWait()
					cancel()
					return
				}
			}
		}
	}()
	err = ipc.Serve(ctx, listener, token, func(requestContext context.Context, method string, payload json.RawMessage) (any, error) {
		heartbeat.Store(time.Now().UnixNano())
		switch method {
		case "ping":
			return model.Version, nil
		case "status":
			return privilege.State{Status: manager.Status(), Logs: book.Entries()}, nil
		case "start":
			var request model.StartRequest
			if err := json.Unmarshal(payload, &request); err != nil {
				return nil, errors.New("连接参数无效")
			}
			return nil, manager.Start(request)
		case "stop":
			manager.Stop()
			return nil, nil
		case "recover":
			bounded, cancelRequest := context.WithTimeout(requestContext, 60*time.Second)
			defer cancelRequest()
			return nil, manager.Recover(bounded)
		case "shutdown":
			manager.Stop()
			go func() {
				bounded, stop := context.WithTimeout(context.Background(), 70*time.Second)
				defer stop()
				_ = manager.Wait(bounded)
				cancel()
			}()
			return nil, nil
		default:
			return nil, errors.New("不支持的助手操作")
		}
	})
	manager.Stop()
	bounded, stop := context.WithTimeout(context.Background(), 70*time.Second)
	defer stop()
	_ = manager.Wait(bounded)
	return err
}

func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
