package client

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nimbleape/iceperf-agent/adapters"
	"github.com/nimbleape/iceperf-agent/config"
	"github.com/nimbleape/iceperf-agent/stats"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

type ConnectionPair struct {
	OfferPC                    *webrtc.PeerConnection
	OfferDC                    *webrtc.DataChannel
	AnswerPC                   *webrtc.PeerConnection
	LogOfferer                 *slog.Logger
	LogAnswerer                *slog.Logger
	config                     *config.Config
	sentInitialMessageViaDC    atomic.Int64 // unix nanoseconds
	answerMeter                atomic.Pointer[throughputMeter]
	iceServerInfo              *stun.URI
	provider                   string
	stats                      *stats.Stats
	doThroughputTest           bool
	closeChan                  chan struct{}
	bufferedAmountLowThreshold uint64
	maxBufferedAmount          uint64
}

func NewConnectionPair(config *config.Config, iceServerInfo *stun.URI, provider string, stats *stats.Stats, doThroughputTest bool, closeChan chan struct{}) (c *ConnectionPair, err error) {
	return newConnectionPair(config, iceServerInfo, provider, stats, doThroughputTest, closeChan)
}

func newConnectionPair(cc *config.Config, iceServerInfo *stun.URI, provider string, stats *stats.Stats, doThroughputTest bool, closeChan chan struct{}) (*ConnectionPair, error) {
	logOfferer := cc.Logger.With("peer", "Offerer")
	logAnswerer := cc.Logger.With("peer", "Answerer")

	bufferedAmountLowThreshold := uint64(512 * 1024) // 512 KB default
	maxBufferedAmount := uint64(1024 * 1024)         // 1 MB default

	if doThroughputTest {
		bufferedAmountLowThreshold = 4 * 1024 * 1024 // 4 MB for throughput tests
		maxBufferedAmount = 8 * 1024 * 1024          // 8 MB for throughput tests
	}

	cp := &ConnectionPair{
		config:                     cc,
		LogOfferer:                 logOfferer,
		LogAnswerer:                logAnswerer,
		iceServerInfo:              iceServerInfo,
		provider:                   provider,
		stats:                      stats,
		doThroughputTest:           doThroughputTest,
		closeChan:                  closeChan,
		bufferedAmountLowThreshold: bufferedAmountLowThreshold,
		maxBufferedAmount:          maxBufferedAmount,
	}

	config := webrtc.Configuration{}

	if cc.WebRTCConfig.ICEServers != nil {
		config.ICEServers = cc.WebRTCConfig.ICEServers
	}

	config.ICETransportPolicy = cc.WebRTCConfig.ICETransportPolicy
	config.SDPSemantics = webrtc.SDPSemanticsUnifiedPlanWithFallback

	// Only offerer should force TURN (if configured)
	if err := cp.createOfferer(config); err != nil {
		return nil, fmt.Errorf("failed to create offerer: %w", err)
	}

	// Normally the answerer only needs to learn its own address. For
	// turn-to-turn it is set up like the offerer, relaying through the same
	// server.
	answererConfig := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{
				URLs: []string{"stun:stun.l.google.com:19302"},
			},
		},
	}
	if cc.TestMode == adapters.ModeRelayRelay {
		answererConfig = config
	}
	if err := cp.createAnswerer(answererConfig); err != nil {
		return nil, fmt.Errorf("failed to create answerer: %w", err)
	}

	return cp, nil
}

func (cp *ConnectionPair) setRemoteDescription(pc *webrtc.PeerConnection, sdp []byte) error {
	var desc webrtc.SessionDescription
	if err := json.Unmarshal(sdp, &desc); err != nil {
		return err
	}

	// Apply the desc as the remote description
	return pc.SetRemoteDescription(desc)
}

func (cp *ConnectionPair) createOfferer(config webrtc.Configuration) error {
	// Create a new PeerConnection
	settingEngine := webrtc.SettingEngine{}
	settingEngine.SetICETimeouts(
		cp.config.Timeouts.ICEGathering,
		cp.config.Timeouts.ICEConnection,
		cp.config.Timeouts.ICECheckInterval,
	)
	// pion holds back from nominating a pair in case a better one turns up: 2s
	// for a relay candidate, and 1s when the other side's address was only
	// learnt from its checks (prflx), as happens behind NAT. Only one route is
	// under test, so either wait is just added to the time to connect.
	settingEngine.SetRelayAcceptanceMinWait(0)
	settingEngine.SetPrflxAcceptanceMinWait(0)
	settingEngine.SetSrflxAcceptanceMinWait(0)
	api := webrtc.NewAPI(webrtc.WithSettingEngine(settingEngine))

	pc, err := api.NewPeerConnection(config)
	if err != nil {
		return fmt.Errorf("failed to create offerer peer connection: %w", err)
	}

	buf := make([]byte, 1024)

	ordered := false
	maxRetransmits := uint16(0)
	hasSentData := false

	options := &webrtc.DataChannelInit{
		Ordered:        &ordered,
		MaxRetransmits: &maxRetransmits,
	}

	sendMoreCh := make(chan struct{}, 1)
	offererClosed := make(chan struct{})
	var closeOfferer sync.Once

	// Create a datachannel with label 'data'
	dc, err := pc.CreateDataChannel("data", options)
	if err != nil {
		return fmt.Errorf("failed to create data channel: %w", err)
	}

	cp.OfferDC = dc

	if cp.iceServerInfo.Scheme == stun.SchemeTypeTURN || cp.iceServerInfo.Scheme == stun.SchemeTypeTURNS {

		// labels := map[string]string{
		// 	"provider": cp.provider,
		// 	"scheme":   cp.iceServerInfo.Scheme.String(),
		// 	"protocol": cp.iceServerInfo.Proto.String(),
		// 	"port":     fmt.Sprintf("%d", cp.iceServerInfo.Port),
		// }

		// Register channel opening handling
		dc.OnOpen(func() {

			stats := pc.GetStats()
			iceTransportStats := stats["iceTransport"].(webrtc.TransportStats)
			// for k, v := range stats {
			cp.LogOfferer.Info("Offerer Stats", "iceTransportStats", iceTransportStats.BytesReceived)
			//}

			cp.LogOfferer.Info("OnOpen: Start sending a series of 1024-byte packets as fast as it can", "dataChannelLabel", dc.Label(),
				"dataChannelId", dc.ID(),
			)

			for {
				if !hasSentData {
					cp.sentInitialMessageViaDC.Store(time.Now().UnixNano())
					hasSentData = true
				}
				err2 := dc.Send(buf)
				if err2 != nil {
					break
				}

				if dc.BufferedAmount() > cp.maxBufferedAmount {
					// Wait until the bufferedAmount becomes lower than the threshold
					select {
					case <-sendMoreCh:
					case <-offererClosed:
						return
					}
				}
			}
		})

		// Set bufferedAmountLowThreshold so that we can get notified when
		// we can send more
		dc.SetBufferedAmountLowThreshold(cp.bufferedAmountLowThreshold)

		// This callback is made when the current bufferedAmount becomes lower than the threshold
		dc.OnBufferedAmountLow(func() {
			// Make sure to not block this channel or perform long running operations in this callback
			// This callback is executed by pion/sctp. If this callback is blocking it will stop operations
			if cp.doThroughputTest {
				select {
				case sendMoreCh <- struct{}{}:
				default:
				}
			} else {
				//a noop
			}
		})

		dc.OnClose(func() {
			closeOfferer.Do(func() { close(offererClosed) })

		})
	}
	cp.OfferPC = pc
	return nil
}

func (cp *ConnectionPair) createAnswerer(config webrtc.Configuration) error {
	// Create a new PeerConnection
	pc, err := webrtc.NewPeerConnection(config)
	if err != nil {
		return fmt.Errorf("failed to create answerer peer connection: %w", err)
	}

	if cp.iceServerInfo.Scheme == stun.SchemeTypeTURN || cp.iceServerInfo.Scheme == stun.SchemeTypeTURNS {

		// labels := map[string]string{
		// 	"provider": cp.provider,
		// 	"scheme":   cp.iceServerInfo.Scheme.String(),
		// 	"protocol": cp.iceServerInfo.Proto.String(),
		// 	"port":     fmt.Sprintf("%d", cp.iceServerInfo.Port),
		// }

		pc.OnDataChannel(func(dc *webrtc.DataChannel) {
			// Counted as messages arrive. Reading it back from GetStats on every
			// sample held up the sampling.
			meter := newThroughputMeter(time.Now())
			cp.answerMeter.Store(meter)
			closed := make(chan struct{})
			var closeOnce, firstMessage, signalOnce sync.Once

			// Register channel opening handling
			dc.OnOpen(func() {

				cp.LogAnswerer.Info("OnOpen: Start receiving data", "dataChannelLabel", dc.Label(),
					"dataChannelId", dc.ID())

				ticker := time.NewTicker(cp.config.Timeouts.ThroughputTicker)
				defer ticker.Stop()

				for {
					select {
					case <-closed:
						// Nothing more is coming, so later samples would only
						// drag the average down.
						return
					case <-ticker.C:
						if pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
							return
						}
						elapsed, average, instant, windowed, ok := meter.sample(time.Now())
						if !ok || !cp.doThroughputTest {
							continue
						}
						cp.LogAnswerer.Info("On ticker: Calculated throughput", "throughput", instant, "avgthroughput", average, "eventTime", time.Now())
						cp.stats.AddThroughput(elapsed.Milliseconds(), average, instant, windowed)
					}
				}
			})

			// Register the OnMessage to handle incoming messages
			dc.OnMessage(func(dcMsg webrtc.DataChannelMessage) {
				meter.add(len(dcMsg.Data))

				firstMessage.Do(func() {
					latency := time.Since(time.Unix(0, cp.sentInitialMessageViaDC.Load())).Milliseconds()
					cp.stats.SetLatencyFirstPacket(float64(latency))
					cp.LogAnswerer.Info("Received first Packet", "latencyFirstPacketInMs", latency)
				})
				if !cp.doThroughputTest {
					signalOnce.Do(func() {
						cp.LogAnswerer.Info("Sending to close")
						signal(cp.closeChan)
					})
				}
			})

			dc.OnClose(func() {
				closeOnce.Do(func() { close(closed) })

			})
		})
	}

	cp.AnswerPC = pc
	return nil
}

// signal tells whoever is waiting that the test can end, without blocking if it
// has already stopped listening.
func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// The byte totals are read while the test is being stopped, not from the data
// channels' OnClose: the close message queues behind the data, so it can arrive
// after the result has been posted.

// recordOffererTotals must run before the offerer's channel is closed, while
// GetStats still knows about it.
func (cp *ConnectionPair) recordOffererTotals() {
	if cp.OfferPC == nil || cp.OfferDC == nil {
		return
	}
	dcSent, _, iceSent, iceReceived, ok := getBytesStats(cp.OfferPC, cp.OfferDC)
	if !ok {
		return
	}
	cp.stats.SetOffererDcBytesSentTotal(float64(dcSent))
	cp.stats.SetOffererIceTransportBytesSentTotal(float64(iceSent))
	cp.stats.SetOffererIceTransportBytesReceivedTotal(float64(iceReceived))
	cp.LogOfferer.Info("Sent total", "dcSentBytesTotal", dcSent, "cpSentBytesTotal", iceSent)
}

func (cp *ConnectionPair) recordAnswererTotals() {
	meter := cp.answerMeter.Load()
	if cp.AnswerPC == nil || meter == nil {
		return
	}
	received := meter.received.Load()
	cp.stats.SetAnswererDcBytesReceivedTotal(float64(received))

	transport, ok := cp.AnswerPC.GetStats()["iceTransport"].(webrtc.TransportStats)
	if !ok {
		return
	}
	cp.stats.SetAnswererIceTransportBytesReceivedTotal(float64(transport.BytesReceived))
	cp.stats.SetAnswererIceTransportBytesSentTotal(float64(transport.BytesSent))
	cp.LogAnswerer.Info("Received total", "dcReceivedBytesTotal", received,
		"iceTransportReceivedBytesTotal", transport.BytesReceived)
}

func getBytesStats(pc *webrtc.PeerConnection, dc *webrtc.DataChannel) (uint64, uint64, uint64, uint64, bool) {

	stats := pc.GetStats()

	// for _, report := range stats {
	// 	//if candidatePairStats, ok := report.(webrtc.ICECandidatePairStats); ok {
	// 	// Check if this candidate pair is the selected one
	// 	// if candidatePairStats.Nominated {
	// 	// fmt.Printf("WebRTC Stat: %+v\n", report)
	// 	//			}
	// 	//}
	// }

	dcStats, ok := stats.GetDataChannelStats(dc)
	if !ok {
		return 0, 0, 0, 0, ok
	}

	iceTransportStatsRaw, ok := stats["iceTransport"]
	if !ok {
		return 0, 0, 0, 0, false
	}

	iceTransportStats, ok := iceTransportStatsRaw.(webrtc.TransportStats)
	if !ok {
		return 0, 0, 0, 0, false
	}

	return dcStats.BytesSent, dcStats.BytesReceived, iceTransportStats.BytesSent, iceTransportStats.BytesReceived, true
}
