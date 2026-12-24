package adapters

import (
	"reflect"
	"testing"
)

func TestPlan(t *testing.T) {
	c := IceServersConfig{DoThroughput: true, TestModes: []TestMode{
		{Mode: ModeRelayRelay},
		{Mode: ModeRelayRelay, DoThroughput: true},
		{Mode: "host:host"},
		{Mode: ModeRelaySrflx},
	}}

	tests, skipped := c.Plan(true)
	want := []TestMode{{ModeRelaySrflx, true}, {ModeRelayRelay, false}}
	if !reflect.DeepEqual(tests, want) {
		t.Errorf("TURN plan = %v, want %v", tests, want)
	}
	if !reflect.DeepEqual(skipped, []string{"host:host"}) {
		t.Errorf("skipped = %v", skipped)
	}

	// Extra modes are about relaying, so a STUN server only gets the standard test.
	if tests, _ := c.Plan(false); len(tests) != 1 {
		t.Errorf("STUN plan = %v", tests)
	}

	// Nothing asked for: exactly the test that ran before modes existed.
	tests, skipped = IceServersConfig{}.Plan(true)
	if !reflect.DeepEqual(tests, []TestMode{{ModeRelaySrflx, false}}) || skipped != nil {
		t.Errorf("default plan = %v, skipped %v", tests, skipped)
	}
}
