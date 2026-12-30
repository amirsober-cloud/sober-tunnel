package manage

import (
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/core"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/securityview"
)

const securitySnapshotTTL=60*time.Second

type securitySnapshotReader struct{
	journal *core.TTLCache[securityview.Report]
	jails *core.TTLCache[securityview.JailSnapshot]
	readJournal func() securityview.Report
	readJails func() securityview.JailSnapshot
}

func newSecuritySnapshotReader(readJournal func()securityview.Report,readJails func()securityview.JailSnapshot)*securitySnapshotReader{
	return &securitySnapshotReader{
		journal:core.NewTTLCache[securityview.Report](securitySnapshotTTL,time.Minute*5),
		jails:core.NewTTLCache[securityview.JailSnapshot](securitySnapshotTTL,time.Minute*5),
		readJournal:readJournal,readJails:readJails,
	}
}
func (r *securitySnapshotReader) jailSnapshot()securityview.JailSnapshot{
	return r.jails.Get("local",r.readJails)
}
func (r *securitySnapshotReader) report()securityview.Report{
	return r.journal.Get("local",r.readJournal).WithJails(r.jailSnapshot())
}

var securityReader=newSecuritySnapshotReader(securityview.ReadJournal,securityview.ReadJails)

func SecurityReport() securityview.Report { return securityReader.report() }
// SecurityJails shares the panel's snapshot, but never reads a journal.
func SecurityJails() securityview.JailSnapshot { return securityReader.jailSnapshot() }
