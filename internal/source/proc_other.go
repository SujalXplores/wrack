//go:build !unix

package source

import "errors"

var errUnsupported = errors.New("stopping processes is only supported on macOS and Linux")

func terminate(int) error { return errUnsupported }

func kill(int) error { return errUnsupported }

func alive(int) bool { return false }
