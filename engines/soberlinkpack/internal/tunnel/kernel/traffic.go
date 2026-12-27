package kernel

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A missed read must not look like a device counter reset.
func deviceBytes(iface, field string) (uint64, bool) {
	b, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "statistics", field))
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}
