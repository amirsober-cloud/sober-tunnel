package host

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// DirectPrerequisites reports local metadata only. It never opens a device or
// network socket, and cannot establish authorization or end-to-end connectivity.
type DirectPrerequisites struct {
	NetAdmin string `json:"netAdmin"`
	NetRaw   string `json:"netRaw"`
	Tun      string `json:"tun"`
	OS       string `json:"os"`
}

func capStatus(status string, bit uint) string {
	for _, line := range strings.Split(status, "\n") {
		if !strings.HasPrefix(line, "CapEff:") {
			continue
		}
		mask, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "CapEff:")), 16, 64)
		if err != nil {
			return "unknown"
		}
		if mask&(uint64(1)<<bit) != 0 {
			return "present"
		}
		return "missing"
	}
	return "unknown"
}

func tunMetadata(mode os.FileMode, err error) string {
	if os.IsNotExist(err) {
		return "missing"
	}
	if err != nil {
		return "unknown"
	}
	if mode&os.ModeDevice == 0 || mode&os.ModeCharDevice == 0 {
		return "not_character_device"
	}
	return "present"
}

// ReadDirectPrerequisites observes the panel process, not the tunnel service.
// Presence of a character device does not imply access to it.
func ReadDirectPrerequisites() DirectPrerequisites {
	r := DirectPrerequisites{OS: runtime.GOOS, NetAdmin: "unknown", NetRaw: "unknown", Tun: "unknown"}
	if runtime.GOOS != "linux" {
		return r
	}
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		r.NetAdmin = capStatus(string(b), 12)
		r.NetRaw = capStatus(string(b), 13)
	}
	info, err := os.Stat("/dev/net/tun")
	var mode os.FileMode
	if err == nil {
		mode = info.Mode()
	}
	r.Tun = tunMetadata(mode, err)
	return r
}
