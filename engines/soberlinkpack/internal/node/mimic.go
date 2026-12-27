package node

import (
	"context"
	"encoding/json"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
)

type MimicRequest = mimicmgr.ToolRequest

func executeMimic(req Request) Response {
	var r MimicRequest
	if err := json.Unmarshal(req.Body, &r); err != nil {
		return failf("invalid camouflage request")
	}
	m := mimicmgr.Default
	ctx := context.Background()
	switch r.Action {
	case "options":
		return okBody(mimicmgr.ToolOptions())
	case "prepare":
		result, err := m.Prepare(ctx, r)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "diagnose":
		result, err := m.StartDiagnostic(r)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "job":
		result, err := m.Diagnostic(r.Name, r.JobID)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "preflight":
		result, err := m.Preflight(ctx, r.Name)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "integration":
		result, err := m.Integration(r.Name)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "xray-check":
		result, err := m.ExistingXray(ctx, r.Name)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "host-action":
		result, err := m.HostAction(ctx, r)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(result)
	case "list":
		items, err := m.List(ctx)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(items)
	case "traffic":
		data, err := m.Traffic(r.Name)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(data)
	case "network-defaults":
		return okBody(mimicmgr.SetupNetworkDefaults())
	case "read":
		settings, err := m.Settings(r.Name)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(settings)
	case "logs":
		logs, err := m.Logs(ctx, r.Name)
		if err != nil {
			return failf("%v", err)
		}
		return okBody(map[string]string{"logs": logs})
	case "save":
		if err := m.SaveWithRollback(ctx, r.Name, r.Config, r.RollbackStart); err != nil {
			return failf("%v", err)
		}
	case "start", "stop", "restart", "delete":
		if err := m.Action(ctx, r.Name, r.Action); err != nil {
			return failf("%v", err)
		}
	default:
		return failf("unknown camouflage operation")
	}
	return okBody(map[string]bool{"ok": true})
}
