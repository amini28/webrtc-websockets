package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"log"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
)

var serverAddr = flag.String("server", "ws-server:8080", "WebSocket server")

const (
	rttIterations = 1000
	throughputDur = 5 * time.Second
)

func main() {
	flag.Parse()
	u := url.URL{Scheme: "ws", Host: *serverAddr, Path: "/ws"}

	conn, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	rtt := measureRTT(conn)
	tps := measureThroughput(conn)

	fmt.Printf("WS_RTT_P99_US=%d\n", rtt.Nanoseconds()/1000)
	fmt.Printf("WS_TPS=%.0f\n", tps)
}

func measureRTT(conn *websocket.Conn) time.Duration {
	for i := 0; i < 10; i++ {
		payload := make([]byte, 8)
		binary.LittleEndian.PutUint64(payload, uint64(time.Now().UnixNano()))
		conn.WriteMessage(websocket.BinaryMessage, payload)
		conn.ReadMessage()
	}

	var latencies []time.Duration
	for i := 0; i < rttIterations; i++ {
		sent := time.Now().UnixNano()
		payload := make([]byte, 8)
		binary.LittleEndian.PutUint64(payload, uint64(sent))
		conn.WriteMessage(websocket.BinaryMessage, payload)

		_, msg, err := conn.ReadMessage()
		if err != nil || len(msg) != 8 {
			continue
		}

		recv := int64(binary.LittleEndian.Uint64(msg))
		latencies = append(latencies, time.Since(time.Unix(0, recv)))
	}

	return calculatePercentile(latencies, 99)
}

func measureThroughput(conn *websocket.Conn) float64 {
	msg := make([]byte, 100)
	start := time.Now()
	count := 0
	for time.Since(start) < throughputDur {
		conn.WriteMessage(websocket.BinaryMessage, msg)
		count++
		conn.ReadMessage()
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
