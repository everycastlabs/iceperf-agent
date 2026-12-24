package client

import (
	"sync/atomic"
	"time"
)

// The shortest span a rate is quoted over when looking for the highest one.
// Shorter spans mostly measure how bunched up delivery was.
const maxRateWindow = 500 * time.Millisecond

// throughputMeter turns a running count of received bytes into the figures the
// API stores, in Mibit/s: the average since the start, the rate since the
// previous sample, and the highest rate over a window. Every rate is divided by
// the time that really passed, so a late sample can't inflate it.
type throughputMeter struct {
	start    time.Time
	received atomic.Uint64
	samples  []meterSample
	from     int // newest sample at least a window older than the latest
}

type meterSample struct {
	at    time.Time
	bytes uint64
}

func newThroughputMeter(start time.Time) *throughputMeter {
	return &throughputMeter{start: start, samples: []meterSample{{at: start}}}
}

func (m *throughputMeter) add(n int) {
	m.received.Add(uint64(n))
}

func mibps(bytes uint64, over time.Duration) float64 {
	return float64(bytes) * 8 / over.Seconds() / 1024 / 1024
}

// sample reads the count. ok is false if no time has passed since the last one,
// and windowed is zero until a full window has.
func (m *throughputMeter) sample(now time.Time) (elapsed time.Duration, average, instant, windowed float64, ok bool) {
	last := m.samples[len(m.samples)-1]
	// Samples are keyed by the millisecond, so two in one would collide.
	if now.Sub(last.at) < time.Millisecond {
		return 0, 0, 0, 0, false
	}
	total := m.received.Load()
	m.samples = append(m.samples, meterSample{at: now, bytes: total})
	for m.from+1 < len(m.samples) && now.Sub(m.samples[m.from+1].at) >= maxRateWindow {
		m.from++
	}
	if from := m.samples[m.from]; now.Sub(from.at) >= maxRateWindow {
		windowed = mibps(total-from.bytes, now.Sub(from.at))
	}
	elapsed = now.Sub(m.start)
	return elapsed, mibps(total, elapsed), mibps(total-last.bytes, now.Sub(last.at)), windowed, true
}
