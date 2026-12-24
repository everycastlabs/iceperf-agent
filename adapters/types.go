package adapters

import "github.com/pion/webrtc/v4"

// A test mode names which kind of candidate each peer uses, as
// offerer:answerer.
const (
	// ModeRelaySrflx is the standard test: the offerer goes through the TURN
	// server and the answerer is reached directly. STUN tests report it too.
	ModeRelaySrflx = "relay:srflx"
	// ModeRelayRelay sends both ends through the TURN server.
	ModeRelayRelay = "relay:relay"
)

type TestMode struct {
	Mode         string `json:"mode"`
	DoThroughput bool   `json:"doThroughput"`
}

type IceServersConfig struct {
	IceServers   []webrtc.ICEServer
	DoThroughput bool
	// Modes to run on TURN servers as well as the standard test.
	TestModes []TestMode
}

// Plan lists the tests to run against one of the servers: the standard one,
// then, for a TURN server, each extra mode this agent knows how to run.
// Modes it doesn't know are returned in skipped.
func (c IceServersConfig) Plan(isTURN bool) (tests []TestMode, skipped []string) {
	tests = []TestMode{{Mode: ModeRelaySrflx, DoThroughput: c.DoThroughput}}
	if !isTURN {
		return tests, nil
	}
	seen := map[string]bool{ModeRelaySrflx: true}
	for _, m := range c.TestModes {
		switch {
		case seen[m.Mode]:
		case m.Mode == ModeRelayRelay:
			tests = append(tests, m)
		default:
			skipped = append(skipped, m.Mode)
		}
		seen[m.Mode] = true
	}
	return tests, skipped
}
