//go:build !windows

package portable

import "errors"

func Directory() (string, error) { return "", errors.New("绿色版当前仅支持 Windows") }
