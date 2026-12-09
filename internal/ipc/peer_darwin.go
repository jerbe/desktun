package ipc

import (
	"errors"
	"golang.org/x/sys/unix"
	"net"
)

func verifyServer(connection net.Conn) error {
	socket, ok := connection.(*net.UnixConn)
	if !ok {
		return errors.New("无效的本地套接字")
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return err
	}
	var verification error
	err = raw.Control(func(descriptor uintptr) {
		credentials, failure := unix.GetsockoptXucred(int(descriptor), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if failure != nil {
			verification = failure
		} else if credentials.Uid != 0 {
			verification = errors.New("连接对端不是 root 权限助手")
		}
	})
	if err != nil {
		return err
	}
	return verification
}
