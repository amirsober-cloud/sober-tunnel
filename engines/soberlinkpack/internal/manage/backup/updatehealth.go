package backup

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/enginectl"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/core"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
)

// HealthFailures applies the same local checks to an update and its rollback.
// The caller's unit restarts only after it has reported the result.
func (meta SnapshotMeta) HealthFailures(skip, failed []string) []string {
	bad := slices.Clone(failed)
	for _, unit := range []string{app.WebUIService, app.MonitorService} {
		if !slices.Contains(skip, unit) && core.FileExists(app.ServiceDir+"/"+unit) && !core.WaitServiceActive(unit, 20*time.Second) {
			bad = append(bad, unit+" inactive")
		}
	}
	for _, unit := range meta.ActiveBackpackServices {
		if slices.Contains(skip, unit) {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(unit, app.ServicePrefix), ".service")
		cfg, err := core.LoadTunnelConfig(name)
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s configuration: %v", unit, err))
			continue
		}
		managed := cfg.Server.Naive.Enabled() || cfg.Client.Naive.Enabled() || cfg.Server.Xray.Enabled() || cfg.Client.Xray.Enabled()
		err = waitLocal(30*time.Second, func(ctx context.Context) error {
			state, err := core.Systemctl("is-active", unit)
			if err != nil || state != "active" {
				return fmt.Errorf("systemd state %q", state)
			}
			// The control socket is optional for ordinary transports.
			if !managed {
				return nil
			}
			var status enginectl.Status
			if err := enginectl.AskContext(ctx, name, enginectl.OpStatus, &status); err != nil {
				return err
			}
			if status.Name != name || status.HelperReady == nil || !*status.HelperReady {
				return fmt.Errorf("local helper not ready")
			}
			return nil
		})
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", unit, err))
		}
	}
	for _, name := range meta.ActiveCamouflage {
		err := waitLocal(20*time.Second, func(ctx context.Context) error {
			return mimicmgr.Default.LocalReady(ctx, name)
		})
		if err != nil {
			bad = append(bad, fmt.Sprintf("Camouflage %s: %v", name, err))
		}
	}
	return bad
}
