package ingress

import (
	"testing"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/yamuxtest"
)

func TestActiveYamuxWriteStall(t *testing.T) {
	yamuxtest.CheckWriteStall(t, hubYamuxConfig(), true)
}
func TestActiveYamuxDisconnect(t *testing.T) {
	yamuxtest.CheckDisconnect(t, hubYamuxConfig(), true)
}
