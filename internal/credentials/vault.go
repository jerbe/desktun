package credentials

import (
	"errors"
	"sync"

	"github.com/zalando/go-keyring"
)

type Vault struct {
	mutex   sync.Mutex
	session map[string]string
	backend Backend
}

type Backend interface {
	Set(string, string, string) error
	Get(string, string) (string, error)
	Delete(string, string) error
}

type systemBackend struct{}

func (systemBackend) Set(service, id, password string) error {
	return keyring.Set(service, id, password)
}
func (systemBackend) Get(service, id string) (string, error) { return keyring.Get(service, id) }
func (systemBackend) Delete(service, id string) error        { return keyring.Delete(service, id) }

func New(backends ...Backend) *Vault {
	var backend Backend = systemBackend{}
	if len(backends) > 0 {
		backend = backends[0]
	}
	return &Vault{session: map[string]string{}, backend: backend}
}

func (vault *Vault) Set(id, password string) bool {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	if err := vault.backend.Set("DeskTun", id, password); err != nil {
		vault.session[id] = password
		return false
	}
	delete(vault.session, id)
	return true
}

func (vault *Vault) Get(id string) (string, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	if password, found := vault.session[id]; found {
		return password, nil
	}
	password, err := vault.backend.Get("DeskTun", id)
	if err != nil {
		return "", errors.New("凭据不可用，请重新填写密码；未尝试明文存储")
	}
	return password, nil
}

func (vault *Vault) Delete(id string) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	delete(vault.session, id)
	_ = vault.backend.Delete("DeskTun", id)
}
