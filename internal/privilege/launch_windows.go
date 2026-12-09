package privilege

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/jerbe/desktun/internal/distribution"
	"github.com/jerbe/desktun/internal/portable"
	"github.com/jerbe/desktun/internal/secure"
	"golang.org/x/sys/windows"
)

type shellExecuteInfo struct {
	Size       uint32
	Mask       uint32
	Window     windows.Handle
	Verb       *uint16
	File       *uint16
	Parameters *uint16
	Directory  *uint16
	Show       int32
	Instance   windows.Handle
	IDList     unsafe.Pointer
	Class      *uint16
	ClassKey   windows.Handle
	HotKey     uint32
	Icon       windows.Handle
	Process    windows.Handle
}

func launch(path, session, owner, token string) (<-chan error, error) {
	arguments := []string{"--session", session, "--owner", owner, "--token", token}
	parameters := ""
	if distribution.Portable() {
		directory, err := secure.InstallDirectory()
		if err != nil {
			return nil, err
		}
		path, parameters, err = portable.Command(directory, arguments)
		if err != nil {
			return nil, err
		}
	} else {
		for index, argument := range arguments {
			arguments[index] = syscall.EscapeArg(argument)
		}
		parameters = strings.Join(arguments, " ")
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return nil, err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	commandLine, err := windows.UTF16PtrFromString(parameters)
	if err != nil {
		return nil, err
	}
	info := shellExecuteInfo{Mask: 0x40 | 0x100, Verb: verb, File: file, Parameters: commandLine, Show: windows.SW_HIDE}
	info.Size = uint32(unsafe.Sizeof(info))
	procedure := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	result, _, failure := procedure.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	if result == 0 {
		return nil, failure
	}
	if info.Process == 0 {
		return nil, fmt.Errorf("无法获取权限助手进程句柄")
	}
	exited := make(chan error, 1)
	portableMode := distribution.Portable()
	go func() {
		defer windows.CloseHandle(info.Process)
		_, err := windows.WaitForSingleObject(info.Process, windows.INFINITE)
		var exitCode uint32
		if err == nil {
			err = windows.GetExitCodeProcess(info.Process, &exitCode)
		}
		if err != nil {
			exited <- fmt.Errorf("无法监视权限助手：%w", err)
			return
		}
		if portableMode && exitCode == 72 {
			exited <- fmt.Errorf("绿色版权限助手准备失败，请检查系统授权、受保护缓存的权限或是否有其他 DeskTun 会话正在运行")
			return
		}
		exited <- fmt.Errorf("权限助手在就绪前退出（退出码 %d）", exitCode)
	}()
	return exited, nil
}
