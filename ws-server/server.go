package main

import (
	"encoding/json"
	"log"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

var (
	activeConnections int64
	connMutex         sync.RWMutex
)

func echoHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	connMutex.Lock()
	activeConnections++
	connMutex.Unlock()
	defer func() {
		connMutex.Lock()
		activeConnections--
		connMutex.Unlock()
	}()

	for {
		msgType, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		conn.WriteMessage(msgType, msg)
	}
}

func holdHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	_ = conn

	connMutex.Lock()
	activeConnections++
	connMutex.Unlock()
	defer func() {
		connMutex.Lock()
		activeConnections--
		connMutex.Unlock()
	}()

	select {}
}

func memStatsHandler(w http.ResponseWriter, r *http.Request) {
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	connMutex.RLock()
	conns := activeConnections
	connMutex.RUnlock()

	var memPerConn uint64
	if conns > 0 {
		memPerConn = mem.Alloc / uint64(conns)
	}

	resp := map[string]interface{}{
		"total_connections": conns,
		"heap_alloc_bytes":  mem.Alloc,
		"memory_per_conn":   memPerConn,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func main() {
	http.HandleFunc("/ws", echoHandler)
	http.HandleFunc("/hold", holdHandler)
	http.HandleFunc("/memstats", memStatsHandler)

	go func() {
		for {
			connMutex.RLock()
			conns := activeConnections
			connMutex.RUnlock()
			log.Printf("[MemStat] Koneksi aktif: %d", conns)
			time.Sleep(5 * time.Second)
		}
	}()

	log.Println("WebSocket server berjalan di :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
