package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/sysstat"
)

func camouflageScreen(lang string) reply {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	keyboard := refreshBack(lang, "nav:camouflage")
	title := b("Camouflage")
	manager := mimicmgr.Default
	instances, err := manager.List(ctx)
	if err != nil || ctx.Err() != nil {
		return screenReply(title+"\n\n"+esc(tr(lang, "Camouflage status is unavailable.")), keyboard)
	}
	if len(instances) == 0 {
		return screenReply(title+"\n\n"+esc(tr(lang, "No Camouflage instances configured.")), keyboard)
	}

	var out strings.Builder
	out.WriteString(title)
	const limit = 10 // keep the expanded status within one Telegram message
	for _, instance := range instances[:min(len(instances), limit)] {
		state := "Service inactive"
		if instance.Active {
			state = "Service active"
		}
		fmt.Fprintf(&out, "\n\n%s · %s", b(instance.Name), esc(tr(lang, state)))
		data, err := manager.Traffic(instance.Name)
		var traffic struct {
			Sent, Received uint64
			Timestamp      int64
		}
		if err == nil && json.Unmarshal(data, &traffic) == nil && traffic.Timestamp > 0 {
			fmt.Fprintf(&out, "\n%s · %s / %s", esc(tr(lang, "Sent / received")),
				sysstat.HumanBytes(traffic.Sent), sysstat.HumanBytes(traffic.Received))
		}
		if quality := camouflageQualityText(instance, time.Now(), lang); quality != "" {
			out.WriteString("\n" + quality)
		}
	}
	if len(instances) > limit {
		fmt.Fprintf(&out, "\n\n%s", esc(fmt.Sprintf(tr(lang, "Showing %d of %d instances"), limit, len(instances))))
	}
	return screenReply(out.String(), keyboard)
}
