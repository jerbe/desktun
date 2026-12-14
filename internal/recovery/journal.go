package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jerbe/desktun/internal/config"
	"github.com/jerbe/desktun/internal/network"
)

type Entry struct {
	Mutation network.Mutation `json:"mutation"`
	State    string           `json:"state"`
}
type Journal struct {
	Version   int     `json:"version"`
	SessionID string  `json:"sessionId"`
	Entries   []Entry `json:"entries"`
	path      string
}

func Open(path string) (*Journal, error) {
	journal := &Journal{Version: 1, Entries: []Entry{}, path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return journal, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, journal); err != nil {
		return nil, err
	}
	if journal.Version != 1 {
		return nil, errors.New("恢复日志版本不兼容")
	}
	return journal, nil
}

func (journal *Journal) persist() error { return config.WriteJSON(journal.path, journal) }

func (journal *Journal) Apply(ctx context.Context, driver network.Driver, mutation network.Mutation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	before, err := driver.Current(ctx, mutation)
	if err != nil {
		return err
	}
	if before == mutation.After {
		return nil
	}
	if before == "conflict" {
		return fmt.Errorf("路由 %s 已由其他网络配置使用，请先处理冲突", mutation.Prefix)
	}
	mutation.Before = before
	journal.Entries = append(journal.Entries, Entry{Mutation: mutation, State: "prepared"})
	if err = journal.persist(); err != nil {
		journal.Entries = journal.Entries[:len(journal.Entries)-1]
		return err
	}
	if err = driver.Set(ctx, mutation, mutation.After); err != nil {
		return err
	}
	if mutation.Kind == "dns" {
		current, err := driver.Current(ctx, mutation)
		if err != nil {
			return err
		}
		if current != mutation.After {
			return fmt.Errorf("%s/%s 未应用预期的 DNS 设置", mutation.Kind, mutation.Interface)
		}
	}
	journal.Entries[len(journal.Entries)-1].State = "applied"
	return journal.persist()
}

func (journal *Journal) Restore(ctx context.Context, driver network.Driver) error {
	ctx, closeCommands := network.WithPowerShellSession(ctx)
	defer closeCommands()

	var failures []error
	for index := len(journal.Entries) - 1; index >= 0; index-- {
		entry := &journal.Entries[index]
		if entry.State == "reverted" {
			continue
		}
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		mutation := entry.Mutation
		mutation.AllowExisting = false
		current, err := driver.Current(ctx, mutation)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if current != "absent" && !matchesBefore(entry.Mutation, current) {
			if current != entry.Mutation.After {
				failures = append(failures, fmt.Errorf("%s/%s 已被其他程序修改，保留当前设置", entry.Mutation.Kind, entry.Mutation.Interface))
				continue
			}
			if err = driver.Set(ctx, mutation, mutation.Before); err != nil {
				failures = append(failures, err)
				continue
			}
			if entry.Mutation.Kind == "dns" {
				current, err = driver.Current(ctx, mutation)
				if err != nil {
					failures = append(failures, err)
					continue
				}
				if current != "absent" && !matchesBefore(entry.Mutation, current) {
					failures = append(failures, fmt.Errorf("%s/%s 尚未恢复到原有 DNS 设置", entry.Mutation.Kind, entry.Mutation.Interface))
					continue
				}
			}
		}
		previous := entry.State
		entry.State = "reverted"
		if err = journal.persist(); err != nil {
			entry.State = previous
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	clean := *journal
	clean.Entries = []Entry{}
	clean.SessionID = ""
	if err := clean.persist(); err != nil {
		return err
	}
	*journal = clean
	return nil
}

func (journal *Journal) HasDNSChanges() bool {
	for _, entry := range journal.Entries {
		if entry.Mutation.Kind == "dns" {
			return true
		}
	}
	return false
}

func matchesBefore(mutation network.Mutation, current string) bool {
	if current == mutation.Before {
		return true
	}
	return mutation.Kind == "dns" && (mutation.DNSFamily == 4 || mutation.DNSFamily == 6) && current == "|1" && strings.HasSuffix(mutation.Before, "|1")
}
