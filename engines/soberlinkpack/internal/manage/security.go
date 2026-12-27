package manage

import (
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/core"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/securityview"
)

var securityCache = core.NewTTLCache[securityview.Report](15*time.Second, time.Minute)

func SecurityReport() securityview.Report {
	return securityCache.Get("local", securityview.Read)
}
