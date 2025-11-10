// benchmark_final.go
// Perbandingan komprehensif WebSocket vs WebRTC dalam Go.
// Mengukur: RTT (p99), Throughput (msg/s), dan Memory per koneksi.
// Semua pengujian dilakukan secara lokal (127.0.0.1) untuk konsistensi.

package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v3"
)

// --- KONFIGURASI GLOBAL ---
// Parameter pengujian yang bisa disesuaikan
const (
	rttIterations = 1000                           // Jumlah pesan untuk pengujian RTT
	throughputDur = 5 * time.Second                // Durasi pengujian throughput
	wsPort        = ":8080"                        // Port server WebSocket lokal
	webrtcStun    = "stun:stun.l.google.com:19302" // Server STUN publik untuk WebRTC
	msgSize       = 100                            // Ukuran payload pesan dalam byte
	webRTCTimeout = 10 * time.Second               // Timeout maksimal untuk koneksi WebRTC
)

// Upgrader WebSocket: konfigurasi untuk mengubah koneksi HTTP menjadi WebSocket.
// CheckOrigin selalu true → HANYA UNTUK TESTING LOKAL! (Jangan pakai di production)
var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// ===================================================================
// bagian 1: server websocket
// ===================================================================

// startWSServer menjalankan server WebSocket sederhana dengan dua endpoint:
// - /echo  : untuk RTT dan throughput (mengembalikan pesan yang diterima)
// - /hold  : untuk pengujian memori (menahan koneksi tanpa aktivitas)
func startWSServer() {
	http.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Printf("WebSocket upgrade gagal: %v", err)
			return
		}
		defer conn.Close()

		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, msg); err != nil {
				return
			}
		}
	})

	// Endpoint /hold: buka koneksi dan tahan selamanya (simulasi idle connection)
	http.HandleFunc("/hold", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = conn // Pertahankan referensi agar koneksi tidak ditutup oleh GC
		// select{} menunggu selamanya → koneksi tetap hidup tapi tidak aktif
		select {}
	})

	// Jalankan server HTTP di port yang ditentukan
	log.Printf("WebSocket server berjalan di http://localhost%s", wsPort)
	log.Fatal(http.ListenAndServe(wsPort, nil))
}

// ===================================================================
// bagian 2: pengujian websocket
// ===================================================================

// testWSRTT mengukur Round-Trip Time (RTT) WebSocket dengan mengirim timestamp
// dan menghitung selisih waktu saat pesan dikembalikan.
func testWSRTT() time.Duration {
	// Sambung ke endpoint /echo
	conn, _, err := websocket.DefaultDialer.Dial("ws://localhost"+wsPort+"/echo", nil)
	if err != nil {
		log.Fatalf("Gagal koneksi WebSocket: %v", err)
	}
	defer conn.Close()

	var latencies []time.Duration

	// Kirim dan terima rttIterations kali
	for i := 0; i < rttIterations; i++ {
		// Catat waktu pengiriman (dalam nanodetik)
		sentTime := time.Now().UnixNano()
		payload := []byte(fmt.Sprintf("%d", sentTime))

		// Kirim pesan
		if err := conn.WriteMessage(websocket.BinaryMessage, payload); err != nil {
			log.Printf("Error kirim WS: %v", err)
			continue
		}

		// Tunggu respons
		_, msg, err := conn.ReadMessage()
		if err != nil {
			log.Printf("Error baca WS: %v", err)
			continue
		}

		// Parsing timestamp dari respons
		var recvTime int64
		_, err = fmt.Sscanf(string(msg), "%d", &recvTime)
		if err != nil {
			continue // abaikan pesan rusak
		}

		// Hitung latensi: waktu sekarang - waktu kirim
		latency := time.Since(time.Unix(0, recvTime))
		latencies = append(latencies, latency)
	}

	// Kembalikan persentil ke-99 (lebih representatif daripada rata-rata)
	return calculatePercentile(latencies, 99)
}

// testWSThroughput mengukur jumlah pesan per detik yang bisa ditangani.
func testWSThroughput() float64 {
	conn, _, err := websocket.DefaultDialer.Dial("ws://localhost"+wsPort+"/echo", nil)
	if err != nil {
		log.Fatalf("Gagal koneksi throughput WS: %v", err)
	}
	defer conn.Close()

	var count int64
	done := make(chan bool)

	// Goroutine untuk menghentikan pengiriman setelah durasi tertentu
	go func() {
		time.Sleep(throughputDur)
		done <- true
	}()

	// Buat payload tetap (100 byte)
	msg := make([]byte, msgSize)
	for i := range msg {
		msg[i] = byte('x') // isi dengan karakter tetap
	}

	// Goroutine pengirim pesan
	go func() {
		for {
			select {
			case <-done:
				return // durasi habis → berhenti
			default:
				if err := conn.WriteMessage(websocket.BinaryMessage, msg); err == nil {
					atomic.AddInt64(&count, 1)
				}
				// Tidak perlu sleep → kirim secepat mungkin
			}
		}
	}()

	<-done // Tunggu sampai durasi selesai
	return float64(atomic.LoadInt64(&count)) / throughputDur.Seconds()
}

// testWSMemory mengukur penggunaan memori per koneksi WebSocket.
func testWSMemory() uint64 {
	// Force garbage collection dan ukur memory awal
	runtime.GC()
	var m1 runtime.MemStats
	runtime.ReadMemStats(&m1)

	const N = 500 // Jumlah koneksi untuk diuji
	var wg sync.WaitGroup
	successCount := int64(0)

	// Buat N koneksi ke /hold secara konkuren
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, _, err := websocket.DefaultDialer.Dial("ws://localhost"+wsPort+"/hold", nil)
			if err == nil {
				// Jangan tutup! Biarkan menggantung untuk simulasi idle
				atomic.AddInt64(&successCount, 1)
				// Simpan referensi agar tidak di-GC terlalu dini
				_ = conn
			}
		}()
		time.Sleep(100 * time.Microsecond) // Jeda kecil agar tidak overload
	}

	wg.Wait()

	// Tunggu agar semua koneksi stabil
	time.Sleep(2 * time.Second)
	runtime.GC() // Bersihkan objek sementara
	var m2 runtime.MemStats
	runtime.ReadMemStats(&m2)

	actualN := atomic.LoadInt64(&successCount)
	if actualN == 0 {
		return 0
	}
	return (m2.Alloc - m1.Alloc) / uint64(actualN)
}

// ===================================================================
// bagian 3: pengujian webrtc
// ===================================================================

// testWebRTCRTT mengukur RTT WebRTC menggunakan DataChannel.
// Kedua peer dibuat dalam satu proses (simulasi P2P lokal).
func testWebRTCRTT() time.Duration {

	log.Printf(" Test Web RTC RTT ")
	cfg := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{{URLs: []string{webrtcStun}}},
	}

	// Buat dua peer WebRTC
	peerA, err := webrtc.NewPeerConnection(cfg)
	if err != nil {
		log.Fatalf("Gagal buat peerA: %v", err)
	}
	defer peerA.Close()

	peerB, err := webrtc.NewPeerConnection(cfg)
	if err != nil {
		log.Fatalf("Gagal buat peerB: %v", err)
	}
	defer peerB.Close()

	// Buat DataChannel di peerA
	dcA, err := peerA.CreateDataChannel("rtt", nil)
	if err != nil {
		log.Fatalf("Gagal buat DC di peerA: %v", err)
	}

	// var dcB *webrtc.DataChannel
	// Tangkap DataChannel yang masuk di peerB
	peerB.OnDataChannel(func(d *webrtc.DataChannel) {
		// Set handler: kembalikan pesan apa pun yang diterima
		d.OnMessage(func(msg webrtc.DataChannelMessage) {
			d.Send(msg.Data)
		})
		// dcB = d
	})

	// ==== Simulasi Signaling (Offer/Answer) ====
	offer, err := peerA.CreateOffer(nil)
	if err != nil {
		log.Fatalf("Gagal buat offer: %v", err)
	}
	peerA.SetLocalDescription(offer)
	peerB.SetRemoteDescription(offer)

	answer, err := peerB.CreateAnswer(nil)
	if err != nil {
		log.Fatalf("Gagal buat answer: %v", err)
	}
	peerB.SetLocalDescription(answer)
	peerA.SetRemoteDescription(answer)

	// Tunggu koneksi siap (dengan timeout)
	connected := make(chan struct{})
	dcA.OnOpen(func() {
		close(connected)
	})

	ctx, cancel := context.WithTimeout(context.Background(), webRTCTimeout)
	defer cancel()

	select {
	case <-connected:
		// Sukses terhubung
	case <-ctx.Done():
		log.Fatal("WebRTC timeout saat koneksi RTT")
	}

	// ==== Pengujian RTT ====
	var latencies []time.Duration
	for i := 0; i < rttIterations; i++ {
		sentTime := time.Now().UnixNano()
		payload := []byte(fmt.Sprintf("%d", sentTime))

		// Kirim via DataChannel
		if err := dcA.Send(payload); err != nil {
			continue
		}

		// Tunggu echo (dengan buffer channel)
		echo := make(chan []byte, 1)
		dcA.OnMessage(func(m webrtc.DataChannelMessage) {
			echo <- m.Data
		})

		select {
		case resp := <-echo:
			var recvTime int64
			_, err := fmt.Sscanf(string(resp), "%d", &recvTime)
			if err == nil {
				latency := time.Since(time.Unix(0, recvTime))
				latencies = append(latencies, latency)
			}
		case <-time.After(1 * time.Second):
			// Timeout: abaikan
		}
	}

	return calculatePercentile(latencies, 99)
}

// testWebRTCThroughput mengukur throughput WebRTC DataChannel.
func testWebRTCThroughput() float64 {

	log.Printf(" Test testWebRTCThroughput ")
	cfg := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{{URLs: []string{webrtcStun}}},
	}

	peerA, _ := webrtc.NewPeerConnection(cfg)
	peerB, _ := webrtc.NewPeerConnection(cfg)
	defer peerA.Close()
	defer peerB.Close()

	dcA, _ := peerA.CreateDataChannel("throughput", nil)

	peerB.OnDataChannel(func(d *webrtc.DataChannel) {
		d.OnMessage(func(msg webrtc.DataChannelMessage) {
			d.Send(msg.Data) // echo
		})
	})

	// Signaling cepat
	offer, _ := peerA.CreateOffer(nil)
	peerA.SetLocalDescription(offer)
	peerB.SetRemoteDescription(offer)
	answer, _ := peerB.CreateAnswer(nil)
	peerB.SetLocalDescription(answer)
	peerA.SetRemoteDescription(answer)

	// Tunggu koneksi
	connected := make(chan struct{})
	dcA.OnOpen(func() { close(connected) })
	ctx, cancel := context.WithTimeout(context.Background(), webRTCTimeout)
	defer cancel()
	select {
	case <-connected:
	case <-ctx.Done():
		log.Fatal("WebRTC timeout saat koneksi throughput")
	}

	// Pengujian throughput
	var count int64
	done := make(chan bool)
	go func() {
		time.Sleep(throughputDur)
		done <- true
	}()

	msg := make([]byte, msgSize)
	for i := range msg {
		msg[i] = byte('x')
	}

	go func() {
		for {
			select {
			case <-done:
				return
			default:
				if err := dcA.Send(msg); err == nil {
					atomic.AddInt64(&count, 1)
				}
			}
		}
	}()

	<-done
	return float64(atomic.LoadInt64(&count)) / throughputDur.Seconds()
}

// testWebRTCMemory mengukur memory per koneksi WebRTC.
func testWebRTCMemory() uint64 {
	runtime.GC()
	var m1 runtime.MemStats
	runtime.ReadMemStats(&m1)

	const N = 50 // WebRTC jauh lebih berat → uji lebih sedikit
	cfg := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{{URLs: []string{webrtcStun}}},
	}

	var peers []*webrtc.PeerConnection
	for i := 0; i < N; i++ {
		pc, err := webrtc.NewPeerConnection(cfg)
		if err == nil {
			// Buat DataChannel agar koneksi benar-benar aktif
			pc.CreateDataChannel("mem", nil)
			peers = append(peers, pc)
		}
	}

	time.Sleep(2 * time.Second)
	runtime.GC()
	var m2 runtime.MemStats
	runtime.ReadMemStats(&m2)

	// Bersihkan semua peer
	for _, pc := range peers {
		pc.Close()
	}

	if len(peers) == 0 {
		return 0
	}
	return (m2.Alloc - m1.Alloc) / uint64(len(peers))
}

// ===================================================================
// bagian 4: utilitas dan main
// ===================================================================

// calculatePercentile menghitung persentil ke-p dari slice latency.
// Menggunakan sort efisien (bukan bubble sort).
func calculatePercentile(latencies []time.Duration, p float64) time.Duration {
	if len(latencies) == 0 {
		return 0
	}
	sort.Slice(latencies, func(i, j int) bool {
		return latencies[i] < latencies[j]
	})
	idx := int(float64(len(latencies)) * p / 100.0)
	if idx >= len(latencies) {
		idx = len(latencies) - 1
	}
	return latencies[idx]
}

// main menjalankan seluruh benchmark secara berurutan dan menampilkan hasil.
// main menjalankan seluruh benchmark secara berurutan dan menampilkan hasil.
func main() {
	fmt.Println("🚀 Memulai benchmark WebSocket vs WebRTC (Go)")
	fmt.Println("   - RTT (p99) | Throughput (msg/s) | Memory per Koneksi")

	// Jalankan server WebSocket di background
	go startWSServer()
	time.Sleep(300 * time.Millisecond) // Beri waktu server siap

	// Jalankan pengujian WebSocket
	fmt.Println("\n⏳ Mengukur WebSocket...")
	wsRTT := testWSRTT()
	wsTPS := testWSThroughput()
	wsMem := testWSMemory()

	// Jalankan pengujian WebRTC
	fmt.Println("⏳ Mengukur WebRTC...")
	webrtcRTT := testWebRTCRTT()
	webrtcTPS := testWebRTCThroughput()
	webrtcMem := testWebRTCMemory()

	// Tampilkan hasil dalam tabel
	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Printf("%-12s | %-15s | %-18s | %-18s\n", "Protokol", "p99 RTT", "Throughput (msg/s)", "Mem/Koneksi")
	fmt.Println(strings.Repeat("-", 80))
	fmt.Printf("%-12s | %-15v | %-18.0f | %-18d B\n", "WebSocket", wsRTT, wsTPS, wsMem)
	fmt.Printf("%-12s | %-15v | %-18.0f | %-18d B\n", "WebRTC", webrtcRTT, webrtcTPS, webrtcMem)
	fmt.Println(strings.Repeat("=", 80))

	// Catatan penting untuk interpretasi hasil
	fmt.Println("\n💡 Catatan:")
	fmt.Println("- Semua pengujian dilakukan LOKAL (127.0.0.1)")
	fmt.Println("- WebRTC menggunakan STUN publik → butuh koneksi internet")
	fmt.Println("- Nilai WebRTC tidak merepresentasikan jaringan nyata (P2P jarak jauh lebih lambat)")
	fmt.Println("- Memory diukur dalam kondisi IDLE setelah GC")
}
