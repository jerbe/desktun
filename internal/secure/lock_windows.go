package secure

import (
	"errors"
	"golang.org/x/sys/windows"
	"unsafe"
)

func GlobalLock() (func(), error) {
	name, _ := windows.UTF16PtrFromString(`Global\DeskTunNetworkHelper`)
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;BA)")
	if err != nil {
		return nil, err
	}
	attributes := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor}
	handle, err := windows.CreateMutex(attributes, false, name)
	if err != nil {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		return nil, errors.New("另一 DeskTun 助手正在管理网络")
	}
	return func() { windows.CloseHandle(handle) }, nil
}
