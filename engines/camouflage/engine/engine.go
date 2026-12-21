// Package engine exposes Camouflage's networking core to the sober-tunnel binary.
// The standalone upstream CLI remains available for advanced setup utilities.
package engine

import (
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/egress"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/ingress"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/logging"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/securestream"
	"os"
	"path/filepath"
)

func Check(path string) error { _, err := config.LoadFile(path); return err }

// Run owns this process and blocks until termination, like the other engines.
func Run(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	cfg, err := config.LoadFile(abs)
	if err != nil {
		return err
	}
	if err := os.Setenv("SOBER_MIMIC_CONFIG", abs); err != nil {
		return err
	}
	logging.Init(false)
	securestream.StartMetrics(abs + ".traffic.json")
	if cfg.Role == "foreign" {
		egress.StartForeignDaemon(cfg)
	} else {
		ingress.StartIranHub(cfg)
	}
	return nil
}
