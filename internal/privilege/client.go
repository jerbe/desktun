package privilege

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/jerbe/desktun/internal/distribution"
	"github.com/jerbe/desktun/internal/ipc"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/portable"
	"github.com/jerbe/desktun/internal/secure"
)

type State struct {
	Status model.Status `json:"status"`
	Logs   []model.Log  `json:"logs"`
}
type Client struct {
	mutex     sync.Mutex
	client    *ipc.Client
	tokenPath string
	directory string
}

func New(directory string) *Client { return &Client{directory: directory} }
func HelperPath() string {
	if distribution.Portable() {
		directory, err := portable.Directory()
		if err != nil {
			return ""
		}
		return filepath.Join(directory, "desktun-helper.exe")
	}
	if runtime.GOOS == "darwin" {
		return "/Library/PrivilegedHelperTools/com.jerbe.desktun-helper"
	}
	directory, _ := secure.InstallDirectory()
	name := "desktun-helper"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(directory, name)
}
func Ready() error {
	if distribution.Portable() {
		payload, err := portable.Embedded()
		if err != nil {
			return err
		}
		directory, err := secure.InstallDirectory()
		if err != nil {
			return err
		}
		return payload.Ready(directory)
	}
	if _, err := os.Stat(HelperPath()); err != nil {
		return errors.New("权限助手尚未构建或安装")
	}
	return secure.CheckInstall(HelperPath())
}

func CheckResources() error {
	if err := Ready(); err != nil {
		return err
	}
	if distribution.Portable() {
		payload, err := portable.Embedded()
		if err != nil {
			return err
		}
		directory, err := secure.InstallDirectory()
		if err != nil {
			return err
		}
		return payload.Verify(directory, false)
	}
	return nil
}

func (client *Client) Ensure(ctx context.Context) error {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	if client.client != nil {
		if client.client.Call(ctx, "ping", nil, nil) == nil {
			return nil
		}
		client.client = nil
	}
	if err := Ready(); err != nil {
		return err
	}
	owner, err := secure.Owner()
	if err != nil {
		return err
	}
	token, err := secure.NewToken()
	if err != nil {
		return err
	}
	tokenPath, err := secure.TokenFile(client.directory, token)
	if err != nil {
		return err
	}
	connection := &ipc.Client{Session: model.NewID(), Owner: owner, Token: token}
	exited, err := launch(HelperPath(), connection.Session, owner, tokenPath)
	if err != nil {
		os.Remove(tokenPath)
		return fmt.Errorf("权限助手启动被拒绝或失败：%w", err)
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		attempt, cancel := context.WithTimeout(ctx, time.Second)
		err = connection.Call(attempt, "ping", nil, nil)
		cancel()
		if err == nil {
			client.client = connection
			client.tokenPath = tokenPath
			os.Remove(tokenPath)
			return nil
		}
		select {
		case failure := <-exited:
			os.Remove(tokenPath)
			return failure
		case <-ctx.Done():
			os.Remove(tokenPath)
			return errors.New("等待权限助手超时或已取消")
		case <-ticker.C:
		}
	}
}

func (client *Client) Call(ctx context.Context, method string, payload, result any) error {
	client.mutex.Lock()
	connection := client.client
	client.mutex.Unlock()
	if connection == nil {
		return errors.New("权限助手未启动")
	}
	return connection.Call(ctx, method, payload, result)
}
func (client *Client) State(ctx context.Context) (State, error) {
	var state State
	err := client.Call(ctx, "status", nil, &state)
	return state, err
}
func (client *Client) Shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	_ = client.Call(ctx, "stop", nil, nil)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := client.State(ctx)
		if err != nil || state.Status.Phase == "idle" || state.Status.Phase == "failed" || state.Status.Phase == "recoveryRequired" {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
	_ = client.Call(ctx, "shutdown", nil, nil)
	client.mutex.Lock()
	defer client.mutex.Unlock()
	if client.tokenPath != "" {
		os.Remove(client.tokenPath)
	}
	client.client = nil
}
