package main

import (
	"flag"
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var (
	serverAddr = flag.String("server", "ws-server:8080", "Server address")
	count      = flag.Int("count", 1000, "Jumlah koneksi")
)

func main() {
	flag.Parse()
	u := url.URL{Scheme: "ws", Host: *serverAddr, Path: "/hold"}

	var wg sync.WaitGroup
	for i := 0; i < *count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
			if err != nil {
				return
			}
			_ = conn
		}()
		time.Sleep(1 * time.Millisecond)
	}
	wg.Wait()
	log.Printf("Berhasil buka %d koneksi idle", *count)
	select {}
}
