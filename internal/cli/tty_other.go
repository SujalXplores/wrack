//go:build !(linux || darwin || freebsd || netbsd || openbsd)

package cli

import "os"

func isatty(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
