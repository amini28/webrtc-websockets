package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

type SignalingServer struct {
	peers map[string]*websocket.Conn
	mu    sync.Mutex
}

func NewSignalingServer() *SignalingServer {
	return &SignalingServer{peers: make(map[string]*websocket.Conn)}
}

func (s *SignalingServer) Handle(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("peer-id")
	if id == "" {
		http.Error(w, "peer-id required", http.StatusBadRequest)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	s.mu.Lock()
	s.peers[id] = conn
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.peers, id)
		s.mu.Unlock()
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			break
		}

		var msg struct {
			To string `json:"to"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}

		s.mu.Lock()
		if target, ok := s.peers[msg.To]; ok {
			target.WriteMessage(websocket.TextMessage, raw)
		}
		s.mu.Unlock()
	}
}

func main() {
	server := NewSignalingServer()
	http.HandleFunc("/signal", server.Handle)
	log.Println("Signaling server berjalan di :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
