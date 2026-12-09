//go:build !server

package main

import "github.com/jerbe/desktun/internal/distribution"

func instanceID() string {
	if distribution.Portable() {
		return "com.jerbe.desktun.portable"
	}
	return "com.jerbe.desktun"
}
