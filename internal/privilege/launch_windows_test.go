package privilege

import (
	"testing"
	"unsafe"
)

func TestShellExecuteInfo64Layout(testingContext *testing.T) {
	var info shellExecuteInfo
	if unsafe.Sizeof(info) != 112 || unsafe.Offsetof(info.Process) != 104 || unsafe.Offsetof(info.Parameters) != 32 {
		testingContext.Fatalf("invalid SHELLEXECUTEINFOW layout: size=%d process=%d", unsafe.Sizeof(info), unsafe.Offsetof(info.Process))
	}
}
