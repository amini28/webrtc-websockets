#!/bin/bash

echo "🔍 Debugging Container Connectivity"
echo "===================================="
echo ""

# Check if containers are running
echo "1️⃣  Container Status:"
podman ps --filter "name=compare" --format "table {{.Names}}\t{{.Status}}\t{{.Ports}}"
echo ""

# Check network
echo "2️⃣  Network Info:"
podman network inspect bench-net --format '{{json .}}' | grep -o '"Subnet":"[^"]*"' || echo "Network not found"
echo ""

# Test DNS resolution from containers
echo "3️⃣  DNS Resolution Test:"
echo "   Testing from webrtc-offerer..."
podman exec compare_webrtc-offerer_1 nslookup stun.l.google.com 2>&1 | grep -A2 "Name:" || echo "   ❌ DNS failed"
echo ""

# Test internet connectivity
echo "4️⃣  Internet Connectivity:"
echo "   Testing from webrtc-offerer..."
podman exec compare_webrtc-offerer_1 ping -c 2 8.8.8.8 2>&1 | grep "bytes from" || echo "   ❌ No internet"
echo ""

# Test inter-container connectivity
echo "5️⃣  Inter-container Connectivity:"
echo "   ws-bench → ws-server..."
podman exec compare_ws-bench_1 ping -c 2 ws-server 2>&1 | grep "bytes from" || echo "   ❌ Cannot reach ws-server"

echo "   webrtc-offerer → signaling..."
podman exec compare_webrtc-offerer_1 ping -c 2 signaling 2>&1 | grep "bytes from" || echo "   ❌ Cannot reach signaling"
echo ""

# Check if services are listening
echo "6️⃣  Service Listening Check:"
echo "   ws-server port 8080..."
podman exec compare_ws-server_1 netstat -tln 2>/dev/null | grep ":8080" || echo "   ℹ️  netstat not available (normal in alpine)"

echo "   signaling port 8080..."
podman exec compare_signaling_1 netstat -tln 2>/dev/null | grep ":8080" || echo "   ℹ️  netstat not available"
echo ""

# Show recent logs
echo "7️⃣  Recent Logs (last 10 lines):"
echo ""
echo "--- ws-server ---"
podman logs --tail 10 compare_ws-server_1 2>&1
echo ""
echo "--- signaling ---"
podman logs --tail 10 compare_signaling_1 2>&1
echo ""
echo "--- ws-bench ---"
podman logs --tail 10 compare_ws-bench_1 2>&1
echo ""
echo "--- webrtc-offerer ---"
podman logs --tail 10 compare_webrtc-offerer_1 2>&1
echo ""

echo "✅ Debug check complete!"
echo ""
echo "💡 Next steps:"
echo "   - If DNS fails: Check /etc/resolv.conf in container"
echo "   - If internet fails: Try --network=host mode"
echo "   - If inter-container fails: Check network configuration"