//go:build linux || darwin

package secure

func GlobalLock() (func(), error) { return func() {}, nil }
