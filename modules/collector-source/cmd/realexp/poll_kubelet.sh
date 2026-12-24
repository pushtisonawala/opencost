#!/bin/bash
# Polls the kubelet's cAdvisor endpoint every second for the burner container's
# CPU counter: the same source OpenCost's collector scrapes.
NODE=$(kubectl get nodes -o jsonpath='{.items[0].metadata.name}')
OUT=${1:-kubelet.csv}
DURATION=${2:-720}
echo "ts,cpu_seconds_total,cadvisor_timestamp_ms" > "$OUT"
end=$(( $(date +%s) + DURATION ))
while [ "$(date +%s)" -lt "$end" ]; do
  now=$(python3 -c 'import time; print(f"{time.time():.3f}")')
  line=$(kubectl get --raw "/api/v1/nodes/$NODE/proxy/metrics/cadvisor" 2>/dev/null \
    | grep '^container_cpu_usage_seconds_total{' | grep 'container="burner"' | grep 'pod="burner"' | head -1)
  if [ -n "$line" ]; then
    val=$(echo "$line" | awk '{print $2}')
    ts=$(echo "$line" | awk '{print $3}')
    echo "$now,$val,$ts" >> "$OUT"
  fi
  sleep 1
done
echo "done: $(($(wc -l < "$OUT") - 1)) samples in $OUT"
