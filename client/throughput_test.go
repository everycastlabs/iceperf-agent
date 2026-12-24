package client

import (
	"math"
	"testing"
	"time"
)

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.01 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

const mib = 1024 * 1024

func TestSteadyRate(t *testing.T) {
	start := time.Unix(0, 0)
	m := newThroughputMeter(start)
	for i := 1; i <= 10; i++ {
		m.add(mib)
		_, average, instant, windowed, ok := m.sample(start.Add(time.Duration(i) * 100 * time.Millisecond))
		if !ok {
			t.Fatal("sample refused")
		}
		near(t, "average", average, 80)
		near(t, "instant", instant, 80)
		if i >= 5 {
			near(t, "windowed", windowed, 80)
		} else if windowed != 0 {
			t.Errorf("windowed = %v before a full window", windowed)
		}
	}
}

// The old code counted whatever arrived during a stall as 100ms of traffic.
func TestLateSampleDoesNotSpike(t *testing.T) {
	start := time.Unix(0, 0)
	m := newThroughputMeter(start)
	m.add(mib)
	m.sample(start.Add(100 * time.Millisecond))
	m.add(40 * mib)
	_, average, instant, windowed, _ := m.sample(start.Add(4100 * time.Millisecond))
	near(t, "instant", instant, 80)
	near(t, "average", average, 80)
	near(t, "windowed", windowed, 80)

	// A second tick right behind it, as a ticker sends after a stall.
	if _, _, _, _, ok := m.sample(start.Add(4100*time.Millisecond + 10*time.Microsecond)); ok {
		t.Error("took two samples in one millisecond")
	}
}
