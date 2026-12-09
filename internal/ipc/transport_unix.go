//go:build linux || darwin

package ipc

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/jerbe/desktun/internal/secure"
)

func runtimeDirectory() string {
	if runtime.GOOS == "darwin" {
		return "/private/var/run/desktun"
	}
	return "/run/desktun"
}
func endpoint(session, owner string) string {
	return filepath.Join(runtimeDirectory(), owner+"-"+session+".sock")
}
func Listen(session, owner string) (net.Listener, error) {
	if err := secure.ValidateSession(session); err != nil {
		return nil, err
	}
	uid, err := strconv.Atoi(owner)
	if err != nil || uid < 0 {
		return nil, fmt.Errorf("无效的用户身份")
	}
	if err = os.MkdirAll(runtimeDirectory(), 0711); err != nil {
		return nil, err
	}
	if err = secure.CheckInstall(runtimeDirectory()); err != nil {
		return nil, err
	}
	path := endpoint(session, owner)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	if err = os.Chown(path, uid, -1); err != nil {
		listener.Close()
		return nil, err
	}
	return listener, nil
}
func Dial(ctx context.Context, session, owner string) (net.Conn, error) {
	if err := secure.ValidateSession(session); err != nil {
		return nil, err
	}
	if _, err := strconv.Atoi(owner); err != nil {
		return nil, err
	}
	connection, err := (&net.Dialer{}).DialContext(ctx, "unix", endpoint(session, owner))
	if err != nil {
		return nil, err
	}
	if err = verifyServer(connection); err != nil {
		connection.Close()
		return nil, err
	}
	return connection, nil
}
