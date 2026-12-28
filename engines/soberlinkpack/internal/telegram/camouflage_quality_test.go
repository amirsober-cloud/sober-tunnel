package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/telemetry"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
)

func TestCamouflageHealthSeparatesPoolsAndLegacy(t *testing.T) {
	now := time.Now()
	q := &telemetry.HubQuality{Taken: now.UnixMilli(), Nodes: []telemetry.Node{{Alias: "lab", TCP: &telemetry.Pool{}, UDP: &telemetry.Pool{Active: 2}}}, TCPUnavailable: 1}
	item := mimicmgr.Instance{Role: "iran", Active: true, Live: &mimicmgr.LiveCounters{Hub: &telemetry.HubStatus{Nodes: 1, Quality: q}}}
	if reason, known := camouflageHealth(item, now); !known || reason != "TCP pool unavailable" {
		t.Fatal(reason, known)
	}
	if reason, _ := camouflageHealth(item, now.Add(21*time.Second)); reason != "live quality unavailable" {
		t.Fatal(reason)
	}
	if text := camouflageQualityText(item, now, "en"); !strings.Contains(text, "TCP: 0 active · 1 unavailable") || !strings.Contains(text, "RTT unavailable") {
		t.Fatal(text)
	}
	item.Live.Hub.Quality = nil
	if reason, known := camouflageHealth(item, now); !known || reason != "" {
		t.Fatal(reason, known)
	}
	if text := camouflageQualityText(item, now, "en"); text != "Live pool quality unavailable" {
		t.Fatal(text)
	}
}

func TestCamouflageQualityDoesNotClearOnIdleOrPartialSample(t *testing.T) {
	p := &telemetry.Pool{Active: 2, FreshWeak: 1, Retransmission: &telemetry.Retransmission{Sent: 300, Retransmitted: 60, Samples: 1}}
	q := &telemetry.HubQuality{FreshWeak: 1, Nodes: []telemetry.Node{{TCP: p}}}
	if reason, known := camouflageQuality(q); !known || reason != "TCP retransmission degradation" {
		t.Fatal(reason, known)
	}
	q.FreshWeak = 0
	p.FreshWeak = 0
	if _, known := camouflageQuality(q); known {
		t.Fatal("partial sample cleared warning")
	}
	p.Retransmission = nil
	if _, known := camouflageQuality(q); known {
		t.Fatal("idle sample cleared warning")
	}
	p.Retransmission = &telemetry.Retransmission{Sent: 300, Samples: 2}
	if reason, known := camouflageQuality(q); !known || reason != "" {
		t.Fatal(reason, known)
	}
}
