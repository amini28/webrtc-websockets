#!/bin/bash
get_pid() {
  podman inspect "$1" --format '{{.State.Pid}}' 2>/dev/null || echo ""
}

run_tc() {
  local pid=$1; local cmd=$2
  [ -n "$pid" ] && [ "$pid" != "0" ] && sudo nsenter -t "$pid" -n tc qdisc $cmd 2>/dev/null || true
}

IDS=("ws-server" "ws-bench" "webrtc-offerer" "webrtc-answerer")
PIDS=()
for id in "${IDS[@]}"; do
  PIDS+=("$(get_pid $id)")
done

for pid in "${PIDS[@]}"; do
  run_tc "$pid" "del dev eth0 root"
done

for pid in "${PIDS[@]}"; do
  run_tc "$pid" "add dev eth0 root netem delay 5ms loss 0.1%"
done

echo "✅ Simulasi jaringan aktif: 10ms RTT, 0.1% loss"