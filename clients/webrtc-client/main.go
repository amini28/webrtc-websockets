// clients/webrtc-client/main.go
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v3"
)

var (
	signalURL = flag.String("signal", "ws://signaling:8080/signal", "Signaling server URL")
	role      = flag.String("role", "offerer", "offerer or answerer")
	peerID    = flag.String("peer-id", "peer", "My peer ID")
	remoteID  = flag.String("remote-id", "remote", "Remote peer ID")
)

type SignalMessage struct {
	To   string      `json:"to"`
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

func main() {
	flag.Parse()

	// ✅ Perbaikan 1: gunakan *signalURL, bukan variabel 'u' yang tidak didefinisikan
	parsedURL, err := url.Parse(*signalURL)
	if err != nil {
		log.Fatal("Invalid signal URL:", err)
	}
	// Tambahkan query parameter
	parsedURL.RawQuery = "peer-id=" + *peerID
	wsURL := parsedURL.String()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		log.Fatal("Signaling:", err)
	}
	defer conn.Close()

	// ✅ Perbaikan 2: Gunakan API SettingEngine yang benar untuk v3.2.52
	settingEngine := webrtc.SettingEngine{}
	// Nonaktifkan mDNS
	// settingEngine.DisableMulticastDNS(true)
	// Paksa gunakan loopback
	settingEngine.SetNAT1To1IPs([]string{"127.0.0.1"}, webrtc.ICECandidateTypeHost)

	// Buat API dengan setting engine
	api := webrtc.NewAPI(webrtc.WithSettingEngine(settingEngine))

	peer, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		log.Fatal(err)
	}
	defer peer.Close()

	var dc *webrtc.DataChannel
	if *role == "offerer" {
		dc, err = peer.CreateDataChannel("benchmark", nil)
		if err != nil {
			log.Fatal(err)
		}
	}

	connected := make(chan struct{})
	if *role == "offerer" {
		dc.OnOpen(func() { close(connected) })
	} else {
		peer.OnDataChannel(func(d *webrtc.DataChannel) {
			d.OnOpen(func() { close(connected) })
		})
	}

	// Handle signaling messages
	go func() {
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}

			var msg SignalMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				continue
			}

			switch msg.Type {
			case "offer":
				desc := msg.Data.(map[string]interface{})
				offer := webrtc.SessionDescription{
					Type: webrtc.SDPTypeOffer,
					SDP:  desc["sdp"].(string),
				}
				peer.SetRemoteDescription(offer)

				answer, err := peer.CreateAnswer(nil)
				if err != nil {
					log.Println("CreateAnswer error:", err)
					return
				}
				peer.SetLocalDescription(answer)

				answerMsg := SignalMessage{
					To:   *remoteID,
					Type: "answer",
					Data: map[string]interface{}{
						"type": answer.Type.String(),
						"sdp":  answer.SDP,
					},
				}
				if raw, err := json.Marshal(answerMsg); err == nil {
					conn.WriteMessage(websocket.TextMessage, raw)
				}

			case "answer":
				desc := msg.Data.(map[string]interface{})
				answer := webrtc.SessionDescription{
					Type: webrtc.SDPTypeAnswer,
					SDP:  desc["sdp"].(string),
				}
				peer.SetRemoteDescription(answer)

			case "candidate":
				// ✅ Perbaikan 3: Tangani ICE candidate dengan benar
				candidateData := msg.Data.(map[string]interface{})
				candidateStr := candidateData["candidate"].(string)
				sdpMid := candidateData["sdpMid"].(string)
				sdpMLineIndex := uint16(candidateData["sdpMLineIndex"].(float64))

				candidate := webrtc.ICECandidateInit{
					Candidate:     candidateStr,
					SDPMid:        &sdpMid,
					SDPMLineIndex: &sdpMLineIndex,
				}
				peer.AddICECandidate(candidate)
			}
		}
	}()

	// Kirim ICE candidates
	peer.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		candidateJSON := c.ToJSON()
		candidateMsg := SignalMessage{
			To:   *remoteID,
			Type: "candidate",
			Data: candidateJSON,
		}
		if raw, err := json.Marshal(candidateMsg); err == nil {
			conn.WriteMessage(websocket.TextMessage, raw)
		}
	})

	// Offerer creates and sends offer
	if *role == "offerer" {
		offer, err := peer.CreateOffer(nil)
		if err != nil {
			log.Fatal(err)
		}
		peer.SetLocalDescription(offer)

		offerMsg := SignalMessage{
			To:   *remoteID,
			Type: "offer",
			Data: map[string]interface{}{
				"type": offer.Type.String(),
				"sdp":  offer.SDP,
			},
		}
		if raw, err := json.Marshal(offerMsg); err == nil {
			conn.WriteMessage(websocket.TextMessage, raw)
		}
	}

	// Wait for connection
	select {
	case <-connected:
		log.Println("WebRTC connected!")
	case <-time.After(15 * time.Second):
		log.Fatal("WebRTC connection timeout")
	}

	// Run benchmark (offerer only)
	if *role == "offerer" {
		rtt := measureWebRTCRTT(dc)
		tps := measureWebRTCThroughput(dc)
		fmt.Printf("WEBRTC_RTT_P99_US=%d\n", rtt.Nanoseconds()/1000)
		fmt.Printf("WEBRTC_TPS=%.0f\n", tps)
	}

	select {}
}

// Fungsi benchmark (sama seperti sebelumnya)
func measureWebRTCRTT(dc *webrtc.DataChannel) time.Duration {
	for i := 0; i < 10; i++ {
		payload := make([]byte, 8)
		binary.LittleEndian.PutUint64(payload, uint64(time.Now().UnixNano()))
		dc.Send(payload)
		time.Sleep(10 * time.Millisecond)
	}

	var latencies []time.Duration
	for i := 0; i < 1000; i++ {
		sent := time.Now().UnixNano()
		payload := make([]byte, 8)
		binary.LittleEndian.PutUint64(payload, uint64(sent))
		dc.Send(payload)

		echo := make(chan time.Duration, 1)
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if len(msg.Data) == 8 {
				recv := int64(binary.LittleEndian.Uint64(msg.Data))
				echo <- time.Since(time.Unix(0, recv))
			}
		})

		select {
		case latency := <-echo:
			latencies = append(latencies, latency)
		case <-time.After(2 * time.Second):
		}
	}

	return calculatePercentile(latencies, 99)
}

func measureWebRTCThroughput(dc *webrtc.DataChannel) float64 {
	msg := make([]byte, 100)
	start := time.Now()
	count := 0
	for time.Since(start) < 5*time.Second {
		dc.Send(msg)
		count++
		time.Sleep(10 * time.Microsecond)
	}
	return float64(count) / time.Since(start).Seconds()
}

func calculatePercentile(latencies []time.Duration, p float64) time.Duration {
	if len(latencies) == 0 {
		return 0
	}
	for i := 0; i < len(latencies); i++ {
		for j := i + 1; j < len(latencies); j++ {
			if latencies[i] > latencies[j] {
				latencies[i], latencies[j] = latencies[j], latencies[i]
			}
		}
	}
	idx := int(float64(len(latencies)) * p / 100.0)
	if idx >= len(latencies) {
		idx = len(latencies) - 1
	}
	return latencies[idx]
}
