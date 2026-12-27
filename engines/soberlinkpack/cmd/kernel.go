package cmd

import (
	"context"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/tunnel/kernel"
)

func runKernelTunnel(cfg *config.Config, ctx context.Context, path string) {
	c, err := kernel.Resolve(cfg.Kernel)
	if err != nil {
		logger.Errorf("kernel tunnel: %v", err)
		return
	}
	var totals nativeTraffic
	stop := startMetricsWithTraffic(context.WithoutCancel(ctx), path, "kernel-"+c.Method, c.Role, totals.rx.Load, totals.tx.Load)
	defer stop()
	for ctx.Err() == nil {
		err = kernel.RunWithTraffic(ctx, c, totals.session())
		if ctx.Err() != nil {
			return
		}
		logger.Errorf("kernel tunnel stopped: %v; retrying in %s", err, l3RestartDelay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(l3RestartDelay):
		}
	}
}
