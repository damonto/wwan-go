// Package devicepath identifies control nodes shared by transports and modem backends.
package devicepath

import (
	"path/filepath"
	"strings"
)

// Key returns a process-local pool key for a control node. Relative paths and
// symlinks share an entry. An unspecified device has no key.
func Key(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return filepath.Clean(path)
}
