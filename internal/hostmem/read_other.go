//go:build !linux && !windows && !darwin

package hostmem

// Default returns nil: this system has no reader, and a guard on it admits every request.
func Default() Reader {
	return nil
}
