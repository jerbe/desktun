package ipc

import (
	"context"
	"errors"
	"github.com/Microsoft/go-winio"
	"github.com/jerbe/desktun/internal/secure"
	"golang.org/x/sys/windows"
	"net"
	"path/filepath"
	"strings"
)

func endpoint(session string) string { return `\\.\pipe\DeskTun-` + session }
func Listen(session, owner string) (net.Listener, error) {
	if err := secure.ValidateSession(session); err != nil {
		return nil, err
	}
	return winio.ListenPipe(endpoint(session), &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;" + owner + ")(A;;GA;;;SY)(A;;GA;;;BA)", InputBufferSize: 65536, OutputBufferSize: 65536})
}
func Dial(ctx context.Context, session, owner string) (net.Conn, error) {
	if err := secure.ValidateSession(session); err != nil {
		return nil, err
	}
	connection, err := winio.DialPipeContext(ctx, endpoint(session))
	if err != nil {
		return nil, err
	}
	if err = verifyServer(connection); err != nil {
		connection.Close()
		return nil, err
	}
	return connection, nil
}

func verifyServer(connection net.Conn) error {
	file, ok := connection.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("无法验证助手连接")
	}
	var processID uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &processID); err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, processID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err = windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	if !token.IsElevated() {
		return errors.New("连接对端不是管理员权限助手")
	}
	buffer := make([]uint16, 32768)
	length := uint32(len(buffer))
	if err = windows.QueryFullProcessImageName(process, 0, &buffer[0], &length); err != nil {
		return err
	}
	path := windows.UTF16ToString(buffer[:length])
	if !strings.EqualFold(filepath.Base(path), "desktun-helper.exe") {
		return errors.New("助手进程身份无效")
	}
	return secure.CheckInstall(path)
}
