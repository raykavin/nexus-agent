#!/usr/bin/env bash
set -e

#
# Runtime configuration
#
PPROF_BIND="0.0.0.0"
PPROF_PORT="6060"
PPROF_UI_PORT="3001"

echo "Starting application with pprof enabled..."
echo "--------------------------------------------------"
echo "pprof endpoints: http://${PPROF_BIND}:${PPROF_PORT}/debug/pprof/"
echo "pprof UI:        http://localhost:${PPROF_UI_PORT}"
echo "--------------------------------------------------"

#
# Start application in background
#
go run ./cmd/api/main.go \
  --pprof \
  --pprof-bind="${PPROF_BIND}" \
  --pprof-port="${PPROF_PORT}" \
  --config=./configs/config.dev.yml &

APP_PID=$!

#
# Ensure application is stopped when script exits
#
trap "echo 'Stopping application...'; kill ${APP_PID}" EXIT

#
# Wait for pprof endpoint to be available
#
echo "Waiting for pprof server to be ready..."
until curl -sf "http://localhost:${PPROF_PORT}/debug/pprof/" > /dev/null; do
  sleep 1
done

echo "pprof server is up!"

#
# Start pprof web UI (CPU profile)
#
go tool pprof \
  -http=":${PPROF_UI_PORT}" \
  "http://localhost:${PPROF_PORT}/debug/pprof/profile"
