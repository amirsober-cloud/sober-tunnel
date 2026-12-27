package core

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
)

func TestExplicitMappingAcceptsEndPorts(t *testing.T) {
	result := make(chan [2]string, 2)
	ParsePortMappings([]string{"1=127.0.0.1:80", "65535=127.0.0.1:81"}, logrus.New(), func(local, remote string) {
		result <- [2]string{local, remote}
	})
	want := map[string]string{":1": "127.0.0.1:80", ":65535": "127.0.0.1:81"}
	for range 2 {
		select {
		case pair := <-result:
			if want[pair[0]] != pair[1] {
				t.Errorf("unexpected listener mapping %q", pair)
			}
			delete(want, pair[0])
		case <-time.After(time.Second):
			t.Fatal("mapping not started")
		}
	}
	if len(want) != 0 {
		t.Errorf("missing mappings: %v", want)
	}
}
