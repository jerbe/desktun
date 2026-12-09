package portable

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/secure"
)

//go:embed payload.json
var embeddedPayload []byte

var fileNames = []string{"desktun-helper.exe", "core/manifest.json", "core/tun2socks.exe", "core/wintun.dll"}

type File struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Payload struct {
	Version string          `json:"version"`
	Arch    string          `json:"arch"`
	Files   map[string]File `json:"files"`
}

func Create(directory, arch string) ([]byte, error) {
	payload := Payload{Version: model.Version, Arch: arch, Files: map[string]File{}}
	for _, name := range fileNames {
		path := filepath.Join(directory, filepath.FromSlash(name))
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("绿色版资源必须是非空普通文件：%s", name)
		}
		digest, err := core.Digest(path)
		if err != nil {
			return nil, err
		}
		payload.Files[name] = File{SHA256: digest, Size: info.Size()}
	}
	return json.Marshal(payload)
}

func Decode(data []byte, arch string) (Payload, error) {
	var payload Payload
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return payload, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return payload, errors.New("绿色版资源清单包含多余数据")
	}
	if arch != "amd64" && arch != "arm64" || payload.Version != model.Version || payload.Arch != arch || len(payload.Files) != len(fileNames) {
		return payload, errors.New("绿色版内嵌资源清单无效，请重新下载完整的免安装发布包")
	}
	for _, name := range fileNames {
		file := payload.Files[name]
		digest, err := hex.DecodeString(file.SHA256)
		if err != nil || len(digest) != sha256.Size || file.Size <= 0 {
			return payload, fmt.Errorf("绿色版资源清单缺少有效的 %s 校验信息", name)
		}
	}
	return payload, nil
}

func Embedded() (Payload, error) { return Decode(embeddedPayload, runtime.GOARCH) }

func (payload Payload) ID() string {
	data, _ := json.Marshal(payload)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (payload Payload) Ready(directory string) error {
	for _, name := range fileNames {
		path := filepath.Join(directory, filepath.FromSlash(name))
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != payload.Files[name].Size {
			return fmt.Errorf("绿色版资源缺失或大小不符：%s，请重新完整解压免安装发布包", name)
		}
	}
	return nil
}

func (payload Payload) Verify(directory string, privileged bool) error {
	if err := payload.Ready(directory); err != nil {
		return err
	}
	for _, name := range fileNames {
		path := filepath.Join(directory, filepath.FromSlash(name))
		if privileged {
			if err := secure.CheckInstall(path); err != nil {
				return err
			}
		}
		actual, err := core.Digest(path)
		if err != nil {
			return err
		}
		if actual != payload.Files[name].SHA256 {
			return fmt.Errorf("绿色版资源校验失败：%s，请重新下载完整的免安装发布包", name)
		}
	}
	return nil
}
