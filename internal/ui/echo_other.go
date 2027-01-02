//go:build !linux

package ui

import "errors"

// disableEcho is only needed on Linux, the one system the menus run on.
func disableEcho(uintptr) (func(), error) {
	return nil, errors.New("hiding typing is only supported on Linux")
}
