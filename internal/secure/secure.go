package secure

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/jerbe/desktun/internal/model"
)

func NewToken() (string, error) {
	buffer := make([]byte, 32)
	_, err := rand.Read(buffer)
	return hex.EncodeToString(buffer), err
}

func ValidateSession(id string) error {
	if !model.ValidID(id) {
		return errors.New("无效的助手会话")
	}
	return nil
}

func TokenFile(directory, token string) (string, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(directory, "helper-*.token")
	if err != nil {
		return "", err
	}
	path := file.Name()
	if err = file.Chmod(0600); err == nil {
		_, err = file.WriteString(token)
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = UserOnly(path)
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func ReadToken(path, owner string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != 64 {
		return "", errors.New("助手令牌文件无效")
	}
	if err := CheckToken(path, owner); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	decoded, err := hex.DecodeString(string(data))
	if err != nil || len(decoded) != 32 {
		return "", errors.New("助手令牌格式无效")
	}
	return string(data), nil
}

func InstallDirectory() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(executable), nil
}
