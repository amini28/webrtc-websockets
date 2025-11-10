#!/bin/bash
set -e

echo "🚀 Memulai benchmark WebSocket vs WebRTC..."
podman-compose build
podman-compose up -d

echo "⏳ Menunggu services ready..."
sleep 5

# Apply network simulation jika ada
if [ -f network-setup.sh ]; then
  chmod +x network-setup.sh
  ./network-setup.sh
fi

echo "⏳ Menjalankan benchmark (30 detik)..."
sleep 30

echo ""
echo "📊 Collecting results..."

# Check if containers are still running or exited successfully
WS_STATUS=$(podman inspect compare_ws-bench_1 --format '{{.State.Status}}' 2>/dev/null || echo "not found")
WEBRTC_STATUS=$(podman inspect compare_webrtc-offerer_1 --format '{{.State.Status}}' 2>/dev/null || echo "not found")

echo "   - ws-bench status: $WS_STATUS"
echo "   - webrtc-offerer status: $WEBRTC_STATUS"
echo ""

# Get logs
WS_LOG=$(podman logs compare_ws-bench_1 2>&1 || echo "")
WEBRTC_LOG=$(podman logs compare_webrtc-offerer_1 2>&1 || echo "")
SIGNALING_LOG=$(podman logs compare_signaling_1 2>&1 || echo "")

# Extract metrics
WS_RTT=$(echo "$WS_LOG" | grep "WS_RTT_P99_US" | tail -1 | cut -d= -f2 | tr -d ' ')
WS_TPS=$(echo "$WS_LOG" | grep "WS_TPS" | tail -1 | cut -d= -f2 | tr -d ' ')
WEBRTC_RTT=$(echo "$WEBRTC_LOG" | grep "WEBRTC_RTT_P99_US" | tail -1 | cut -d= -f2 | tr -d ' ')
WEBRTC_TPS=$(echo "$WEBRTC_LOG" | grep "WEBRTC_TPS" | tail -1 | cut -d= -f2 | tr -d ' ')

# Try to get memory stats from ws-server
WS_MEM=$(curl -s http://localhost:8080/memstats 2>/dev/null | grep -o '"memory_per_conn":[0-9]*' | cut -d: -f2 || echo "")

# Display results
echo "✅ HASIL BENCHMARK"
echo "========================================"
printf "%-20s | %-12s | %-12s\n" "Metrik" "WebSocket" "WebRTC"
echo "----------------------------------------"
printf "%-20s | %-12s | %-12s\n" "p99 RTT (µs)" "${WS_RTT:-N/A}" "${WEBRTC_RTT:-N/A}"
printf "%-20s | %-12s | %-12s\n" "Throughput (msg/s)" "${WS_TPS:-N/A}" "${WEBRTC_TPS:-N/A}"
printf "%-20s | %-12s | %-12s\n" "Mem/Koneksi (bytes)" "${WS_MEM:-N/A}" "N/A"
echo "========================================"
echo ""

# Show detailed logs if metrics are missing
if [ -z "$WS_RTT" ] || [ -z "$WEBRTC_RTT" ]; then
  echo "⚠️  Some metrics missing. Showing detailed logs:"
  echo ""
  
  if [ -z "$WS_RTT" ]; then
    echo "--- WebSocket Client Log ---"
    echo "$WS_LOG"
    echo ""
  fi
  
  if [ -z "$WEBRTC_RTT" ]; then
    echo "--- WebRTC Offerer Log ---"
    echo "$WEBRTC_LOG"
    echo ""
    echo "--- Signaling Server Log ---"
    echo "$SIGNALING_LOG"
    echo ""
  fi
fi

echo "💡 Untuk melihat log lengkap:"
echo "   podman logs compare_ws-bench_1"
echo "   podman logs compare_webrtc-offerer_1"
echo "   