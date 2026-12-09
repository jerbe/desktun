package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/jerbe/desktun/internal/model"
)

type Store struct {
	mutex  sync.Mutex
	path   string
	config model.Config
}

func Open(path string) (*Store, error) {
	store := &Store{path: path, config: model.Defaults()}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &store.config); err != nil {
		return nil, fmt.Errorf("读取配置失败，原文件已保留：%w", err)
	}
	if err := Validate(store.config); err != nil {
		return nil, err
	}
	return store, nil
}

func Validate(value model.Config) error {
	if value.SchemaVersion != model.SchemaVersion {
		return errors.New("配置版本不受支持，请升级 DeskTun 或检查导入文件")
	}
	if len(value.Profiles) > 100 {
		return errors.New("最多保存 100 个代理配置")
	}
	seen := map[string]bool{}
	for _, profile := range value.Profiles {
		if !model.ValidID(profile.ID) || seen[profile.ID] {
			return errors.New("配置包含无效或重复 ID")
		}
		seen[profile.ID] = true
		if err := profile.Validate(); err != nil {
			return err
		}
	}
	if value.SelectedID != "" && !seen[value.SelectedID] {
		return errors.New("选中的配置不存在")
	}
	return value.Settings.Validate()
}

func (store *Store) Get() model.Config {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	data, _ := json.Marshal(store.config)
	var result model.Config
	_ = json.Unmarshal(data, &result)
	if result.Profiles == nil {
		result.Profiles = []model.Profile{}
	}
	return result
}

func (store *Store) Save(value model.Config) error {
	if err := Validate(value); err != nil {
		return err
	}
	for index := range value.Profiles {
		value.Profiles[index].Password = ""
		value.Profiles[index].ClearPassword = false
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if err := WriteJSON(store.path, value); err != nil {
		return err
	}
	store.config = value
	return nil
}

func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".desktun-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if err := temporary.Chmod(0600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
