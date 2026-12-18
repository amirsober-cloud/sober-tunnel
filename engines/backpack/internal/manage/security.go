package manage

import (
	"time"

	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/securityview"
)

var securityCache = core.NewTTLCache[securityview.Report](15*time.Second, time.Minute)

func SecurityReport() securityview.Report {
	return securityCache.Get("local", securityview.Read)
}
