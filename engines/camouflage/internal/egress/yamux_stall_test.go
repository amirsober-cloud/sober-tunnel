package egress

import (
	"testing"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/yamuxtest"
)

func TestActiveYamuxWriteStall(t *testing.T) {
	yamuxtest.CheckWriteStall(t, serverYamuxConfig(), false)
}
func TestActiveYamuxDisconnect(t *testing.T) {
	yamuxtest.CheckDisconnect(t, serverYamuxConfig(), false)
}
