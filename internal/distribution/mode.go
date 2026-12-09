package distribution

import "runtime"

var Mode = "installed"

func Portable() bool { return runtime.GOOS == "windows" && Mode == "portable" }
