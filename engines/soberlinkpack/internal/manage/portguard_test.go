package manage

import (
	"reflect"
	"testing"
)

func TestGuardDistinguishesTargetAndBinding(t *testing.T) {
	s := TunnelSpec{Role: "server", Transport: "tcp", BindAddr: "[::]:9000", Ports: []string{"2022=127.0.0.1:22", "8080-8081=80-81", "[::1]:9090=99"}}
	if got := reverseBindings(s); !reflect.DeepEqual(got, []string{"[::]:9000", ":2022", ":8080", ":8081", "[::1]:9090"}) {
		t.Fatal(got)
	}
	s.Role = "client"
	if len(reverseBindings(s)) != 0 {
		t.Fatal("remote target treated as listener")
	}
}
