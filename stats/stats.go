package stats

import (
	"encoding/json"
	"sync"
	"time"
)

// Stats represents a statistics object
type Stats struct {
	TestRunID                              string            `json:"testRunID"`
	Labels                                 map[string]string `json:"labels"`
	AnswererTimeToReceiveCandidate         float64           `json:"answererTimeToReceiveCandidate"`
	OffererTimeToReceiveCandidate          float64           `json:"offererTimeToReceiveCandidate"`
	OffererDcBytesSentTotal                float64           `json:"offererDcBytesSentTotal"`
	OffererIceTransportBytesSentTotal      float64           `json:"offererIceTransportBytesSentTotal"`
	OffererIceTransportBytesReceivedTotal  float64           `json:"offererIceTransportBytesReceivedTotal"`
	AnswererDcBytesReceivedTotal           float64           `json:"answererDcBytesReceivedTotal"`
	AnswererIceTransportBytesReceivedTotal float64           `json:"answererIceTransportBytesReceivedTotal"`
	AnswererIceTransportBytesSentTotal     float64           `json:"answererIceTransportBytesSentTotal"`
	LatencyFirstPacket                     float64           `json:"latencyFirstPacket"`
	Throughput                             map[int64]float64 `json:"throughput"`
	InstantThroughput                      map[int64]float64 `json:"instantThroughput"`
	ThroughputMax                          float64           `json:"throughputMax"`
	TestRunStartedAt                       time.Time         `json:"testRunStartedAt"`
	Provider                               string            `json:"provider"`
	Scheme                                 string            `json:"scheme"`
	Protocol                               string            `json:"protocol"`
	Port                                   string            `json:"port"`
	Node                                   string            `json:"node"`
	TimeToConnectedState                   int64             `json:"timeToConnectedState"`
	Connected                              bool              `json:"connected"`
	// Mode is which way the peers reached each other, as offerer:answerer.
	Mode string `json:"mode,omitempty"`

	// The throughput fields are written while the test runs.
	mu sync.Mutex
}

// MarshalJSON reads the stats without racing the sampler.
func (s *Stats) MarshalJSON() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type plain Stats
	return json.Marshal((*plain)(s))
}

// NewStats creates a new Stats object with a given test run ID
func NewStats(testRunID string, testRunStartedAt time.Time) *Stats {
	s := &Stats{
		TestRunID:         testRunID,
		TestRunStartedAt:  testRunStartedAt,
		Throughput:        make(map[int64]float64), // Initialize the Throughput map
		InstantThroughput: make(map[int64]float64), // Initialize the InstantThroughput map
		Connected:         false,
	}

	return s
}

func (s *Stats) SetTimeToConnectedState(t int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.TimeToConnectedState = t
	s.Connected = true
}

func (s *Stats) SetProvider(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Provider = st
}

func (s *Stats) SetScheme(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Scheme = st
}

func (s *Stats) SetProtocol(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Protocol = st
}

func (s *Stats) SetPort(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Port = st
}

func (s *Stats) SetMode(m string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Mode = m
}

func (s *Stats) SetNode(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Node = st
}

func (s *Stats) SetOffererTimeToReceiveCandidate(o float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.OffererTimeToReceiveCandidate = o
}

func (s *Stats) SetAnswererTimeToReceiveCandidate(o float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.AnswererTimeToReceiveCandidate = o
}

func (s *Stats) SetOffererDcBytesSentTotal(d float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.OffererDcBytesSentTotal = d
}

func (s *Stats) SetOffererIceTransportBytesSentTotal(io float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.OffererIceTransportBytesSentTotal = io
}

func (s *Stats) SetOffererIceTransportBytesReceivedTotal(io float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.OffererIceTransportBytesReceivedTotal = io
}

func (s *Stats) SetAnswererDcBytesReceivedTotal(a float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.AnswererDcBytesReceivedTotal = a
}

func (s *Stats) SetAnswererIceTransportBytesReceivedTotal(ia float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.AnswererIceTransportBytesReceivedTotal = ia
}

func (s *Stats) SetAnswererIceTransportBytesSentTotal(ia float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.AnswererIceTransportBytesSentTotal = ia
}

func (s *Stats) SetLatencyFirstPacket(l float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LatencyFirstPacket = l
}

func (s *Stats) setThroughputMax(l float64) {
	if l < s.ThroughputMax {
		// New value is lower, don't set it
		return
	}
	s.ThroughputMax = l
}

// AddThroughput records one sample: elapsed milliseconds, the average since the
// start, the rate since the last sample, and the rate over a window (0 if there
// is not a full one yet), which is what the maximum is taken from.
func (s *Stats) AddThroughput(ms int64, average, instant, windowed float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setThroughputMax(windowed)
	// Replaced, never added to: adding doubled the point.
	s.Throughput[ms] = average
	s.InstantThroughput[ms] = instant
}

func (s *Stats) CreateLabels() {
	s.Labels = map[string]string{
		"provider": s.Provider,
		"scheme":   s.Scheme,
		"protocol": s.Protocol,
		"port":     s.Port,
		"location": s.Node,
		"mode":     s.Mode,
	}
}

// ToJSON returns the stats object as a JSON string
func (s *Stats) ToJSON() (string, error) {
	jsonBytes, err := json.Marshal(s)

	if err != nil {
		return "", err
	}
	return string(jsonBytes), nil
}
