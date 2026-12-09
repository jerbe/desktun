package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jerbe/desktun/internal/config"
	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/credentials"
	"github.com/jerbe/desktun/internal/distribution"
	"github.com/jerbe/desktun/internal/logbook"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/privilege"
	"github.com/jerbe/desktun/internal/secure"
	"github.com/jerbe/desktun/internal/socks"
)

type helperClient interface {
	Ensure(context.Context) error
	Call(context.Context, string, any, any) error
	State(context.Context) (privilege.State, error)
	Shutdown()
}

type Service struct {
	mutex         sync.Mutex
	changes       sync.Mutex
	store         *config.Store
	vault         *credentials.Vault
	book          *logbook.Book
	helper        helperClient
	status        model.Status
	helperLogs    []model.Log
	helperActive  bool
	pending       bool
	connectCancel context.CancelFunc
	ctx           context.Context
	cancel        context.CancelFunc
	coreError     string
	interfaces    []model.Interface
	directory     string
}

func New(directory string) (*Service, error) {
	if directory == "" && distribution.Portable() {
		base, err := secure.InstallDirectory()
		if err != nil {
			return nil, err
		}
		directory = filepath.Join(base, "data")
	}
	if directory == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		directory = filepath.Join(base, "DeskTun")
	}
	store, err := config.Open(filepath.Join(directory, "config.json"))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	service := &Service{store: store, vault: credentials.New(), book: logbook.New(), helper: privilege.New(directory), status: model.Status{Phase: "idle"}, helperLogs: []model.Log{}, ctx: ctx, cancel: cancel, directory: directory, interfaces: model.Interfaces()}
	if err := core.Verify(core.Directory(), false); err != nil {
		service.coreError = err.Error()
	}
	service.book.Add("info", "DeskTun %s 已启动（%s/%s）", model.Version, runtime.GOOS, runtime.GOARCH)
	go service.poll()
	return service, nil
}

func (service *Service) GetSnapshot() model.Snapshot {
	value := service.store.Get()
	helperError := ""
	if err := privilege.Ready(); err != nil {
		helperError = err.Error()
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	logs := append(service.book.Entries(), service.helperLogs...)
	sort.SliceStable(logs, func(left, right int) bool { return logs[left].Time.Before(logs[right].Time) })
	if len(logs) > 1000 {
		logs = logs[len(logs)-1000:]
	}
	return model.Snapshot{Version: model.Version, Platform: runtime.GOOS + "/" + runtime.GOARCH, Distribution: distribution.Mode, DataDirectory: service.directory, Config: value, Status: service.status, Logs: logs, Interfaces: append([]model.Interface{}, service.interfaces...), CoreReady: service.coreError == "", HelperReady: helperError == "", CoreError: service.coreError, HelperError: helperError}
}

func (service *Service) active() bool {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	return service.pending || service.status.Phase != "idle" && service.status.Phase != "failed"
}

func (service *Service) SaveProfile(profile model.Profile) (model.Profile, error) {
	service.changes.Lock()
	defer service.changes.Unlock()
	if service.active() {
		return profile, errors.New("请先断开连接再修改配置")
	}
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Host = strings.TrimSpace(profile.Host)
	if profile.ID == "" {
		profile.ID = model.NewID()
	}
	if err := profile.Validate(); err != nil {
		return profile, err
	}
	value := service.store.Get()
	index := -1
	profile.HasPassword = false
	profile.CredentialID = ""
	previousKey := profile.ID
	for position, item := range value.Profiles {
		if item.ID == profile.ID {
			index = position
			profile.HasPassword = item.HasPassword
			profile.CredentialID = item.CredentialID
			previousKey = item.CredentialKey()
			break
		}
	}
	password := profile.Password
	if profile.ClearPassword {
		profile.HasPassword = false
		profile.CredentialID = ""
	} else if profile.Password != "" {
		profile.HasPassword = true
		profile.CredentialID = model.NewID()
	}
	if profile.HasPassword && profile.Username == "" {
		return profile, errors.New("请填写用户名，或移除已保存的密码")
	}
	profile.Password = ""
	profile.ClearPassword = false
	if index < 0 {
		value.Profiles = append(value.Profiles, profile)
	} else {
		value.Profiles[index] = profile
	}
	if value.SelectedID == "" {
		value.SelectedID = profile.ID
	}
	if err := service.store.Save(value); err != nil {
		return profile, err
	}
	if !profile.HasPassword {
		service.vault.Delete(previousKey)
	} else if password != "" {
		if !service.vault.Set(profile.CredentialKey(), password) {
			service.book.Add("warn", "系统凭据存储不可用，密码仅保留在本次应用会话中")
		}
		if previousKey != profile.CredentialKey() {
			service.vault.Delete(previousKey)
		}
	}
	service.book.Add("info", "代理配置已保存：%s", profile.Name)
	return profile, nil
}

func (service *Service) DeleteProfile(id string) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	if service.active() {
		return errors.New("请先断开连接再删除配置")
	}
	value := service.store.Get()
	found := false
	credentialKey := id
	profiles := []model.Profile{}
	for _, profile := range value.Profiles {
		if profile.ID == id {
			found = true
			credentialKey = profile.CredentialKey()
			continue
		}
		profiles = append(profiles, profile)
	}
	if !found {
		return errors.New("配置不存在")
	}
	value.Profiles = profiles
	if value.SelectedID == id {
		value.SelectedID = ""
		if len(profiles) > 0 {
			value.SelectedID = profiles[0].ID
		}
	}
	if err := service.store.Save(value); err != nil {
		return err
	}
	service.vault.Delete(credentialKey)
	return nil
}

func (service *Service) SaveSettings(settings model.Settings) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	if service.active() {
		return errors.New("请先断开连接再修改设置")
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	value := service.store.Get()
	value.Settings = settings
	return service.store.Save(value)
}

func (service *Service) profile(id string) (model.Profile, error) {
	for _, profile := range service.store.Get().Profiles {
		if profile.ID == id {
			if profile.HasPassword {
				password, err := service.vault.Get(profile.CredentialKey())
				if err != nil {
					return profile, err
				}
				profile.Password = password
			}
			return profile, nil
		}
	}
	return model.Profile{}, errors.New("请先添加或选择代理配置")
}

func (service *Service) TestProxy(id string) (model.ProxyResult, error) {
	profile, err := service.profile(id)
	if err != nil {
		return model.ProxyResult{}, err
	}
	ctx, cancel := context.WithTimeout(service.ctx, 20*time.Second)
	defer cancel()
	result, err := socks.Test(ctx, profile, service.store.Get().Settings.HealthTarget)
	if err != nil {
		service.book.Add("warn", "代理测试失败")
		return result, err
	}
	service.book.Add("info", "代理测试成功：TCP %d ms，UDP 能力 %t", result.LatencyMS, result.UDP)
	return result, nil
}

func (service *Service) Connect(id string) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	if service.active() {
		return errors.New("当前会话正在运行，请先断开")
	}
	profile, err := service.profile(id)
	if err != nil {
		return err
	}
	if service.coreError != "" {
		return errors.New(service.coreError)
	}
	value := service.store.Get()
	value.SelectedID = id
	if err = service.store.Save(value); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(service.ctx, 100*time.Second)
	service.mutex.Lock()
	service.pending = true
	service.connectCancel = cancel
	service.status = model.Status{Phase: "authorizing", ProfileID: id}
	service.mutex.Unlock()
	service.book.Add("info", "正在请求系统授权")
	go func() {
		defer cancel()
		failure := service.helper.Ensure(ctx)
		ensured := failure == nil
		if ensured {
			service.mutex.Lock()
			service.helperActive = true
			service.mutex.Unlock()
			if ctx.Err() == nil {
				failure = service.helper.Call(ctx, "start", model.StartRequest{Profile: profile, Settings: value.Settings}, nil)
			}
		}
		var cleanupError error
		if ensured && (failure != nil || ctx.Err() != nil) {
			cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			cleanupError = service.helper.Call(cleanupContext, "stop", nil, nil)
			cleanupCancel()
		}
		service.mutex.Lock()
		defer service.mutex.Unlock()
		service.pending = false
		service.connectCancel = nil
		if failure != nil || ctx.Err() != nil {
			if cleanupError != nil {
				service.status.Phase = "recoveryRequired"
				service.status.Error = "无法确认连接已取消，请运行网络恢复"
			} else if ensured && ctx.Err() != nil {
				service.status.Phase = "stopping"
			} else if ctx.Err() != nil {
				service.status = model.Status{Phase: "idle"}
			} else {
				service.status.Phase = "failed"
				service.status.Error = failure.Error()
				service.book.Add("error", "%s", failure.Error())
			}
			return
		}
		service.helperActive = true
		service.status.Phase = "validating"
	}()
	return nil
}

func (service *Service) Disconnect() error {
	service.mutex.Lock()
	pending := service.pending
	if service.connectCancel != nil {
		service.connectCancel()
	}
	active := service.helperActive
	if pending || active {
		service.status.Phase = "stopping"
	}
	service.mutex.Unlock()
	if !active {
		return nil
	}
	ctx, cancel := context.WithTimeout(service.ctx, 12*time.Second)
	defer cancel()
	return service.helper.Call(ctx, "stop", nil, nil)
}

func (service *Service) Recover() error {
	service.changes.Lock()
	defer service.changes.Unlock()
	service.mutex.Lock()
	phase := service.status.Phase
	pending := service.pending
	service.mutex.Unlock()
	if pending || phase != "idle" && phase != "failed" && phase != "recoveryRequired" {
		return errors.New("请先停止活动连接")
	}
	ctx, cancel := context.WithTimeout(service.ctx, 100*time.Second)
	defer cancel()
	if err := service.helper.Ensure(ctx); err != nil {
		return err
	}
	service.mutex.Lock()
	service.helperActive = true
	service.status.Phase = "restoring"
	service.mutex.Unlock()
	if err := service.helper.Call(ctx, "recover", nil, nil); err != nil {
		service.mutex.Lock()
		service.status.Phase = "recoveryRequired"
		service.status.Error = err.Error()
		service.mutex.Unlock()
		return err
	}
	return nil
}

func (service *Service) ExportConfig() string {
	value := service.store.Get()
	for index := range value.Profiles {
		value.Profiles[index].Password = ""
		value.Profiles[index].HasPassword = false
		value.Profiles[index].CredentialID = ""
	}
	data, _ := json.MarshalIndent(value, "", "  ")
	return string(data)
}
func (service *Service) ImportConfig(contents string) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	if service.active() {
		return errors.New("请先断开连接再导入配置")
	}
	if len(contents) > 1<<20 {
		return errors.New("配置文件不能超过 1 MiB")
	}
	value := model.Defaults()
	decoder := json.NewDecoder(strings.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return errors.New("配置文件格式无效")
	}
	if err := config.Validate(value); err != nil {
		return err
	}
	current := service.store.Get()
	for _, profile := range value.Profiles {
		profile.ID = model.NewID()
		profile.Password = ""
		profile.HasPassword = false
		profile.ClearPassword = false
		profile.CredentialID = ""
		current.Profiles = append(current.Profiles, profile)
	}
	if current.SelectedID == "" && len(current.Profiles) > 0 {
		current.SelectedID = current.Profiles[0].ID
	}
	if err := service.store.Save(current); err != nil {
		return err
	}
	service.book.Add("info", "已导入 %d 个代理配置，密码需重新填写", len(value.Profiles))
	return nil
}

func (service *Service) GetDiagnostics() string {
	snapshot := service.GetSnapshot()
	if err := privilege.CheckResources(); err != nil {
		snapshot.HelperReady = false
		snapshot.HelperError = err.Error()
	}
	for index := range snapshot.Config.Profiles {
		snapshot.Config.Profiles[index].Password = ""
		snapshot.Config.Profiles[index].HasPassword = false
		snapshot.Config.Profiles[index].CredentialID = ""
	}
	document := struct {
		Generated time.Time      `json:"generated"`
		Snapshot  model.Snapshot `json:"snapshot"`
		Helper    string         `json:"helperCheck"`
	}{Generated: time.Now(), Snapshot: snapshot, Helper: snapshot.HelperError}
	data, _ := json.MarshalIndent(document, "", "  ")
	return string(data)
}
func (service *Service) Close() {
	service.mutex.Lock()
	if service.connectCancel != nil {
		service.connectCancel()
	}
	service.mutex.Unlock()
	service.cancel()
	service.helper.Shutdown()
}

func (service *Service) poll() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	iterations := 0
	for {
		select {
		case <-service.ctx.Done():
			return
		case <-ticker.C:
			iterations++
			if iterations%10 == 0 {
				adapters := model.Interfaces()
				service.mutex.Lock()
				service.interfaces = adapters
				service.mutex.Unlock()
			}
			service.mutex.Lock()
			active := service.helperActive
			pending := service.pending
			service.mutex.Unlock()
			if !active || pending {
				continue
			}
			ctx, cancel := context.WithTimeout(service.ctx, 8*time.Second)
			state, err := service.helper.State(ctx)
			cancel()
			service.mutex.Lock()
			if err != nil {
				service.helperActive = false
				if service.status.Phase != "idle" && service.status.Phase != "failed" {
					service.status.Phase = "recoveryRequired"
					service.status.Error = "权限助手连接中断，请运行网络恢复"
				}
				service.book.Add("error", "权限助手连接中断")
			} else if !service.pending {
				service.status = state.Status
				service.helperLogs = state.Logs
			}
			service.mutex.Unlock()
		}
	}
}

func (service *Service) String() string { return fmt.Sprintf("DeskTun %s", model.Version) }
