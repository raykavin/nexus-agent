#!/bin/sh

# Configuration
HEALTH_ENDPOINT="${HEALTH_ENDPOINT:-https://localhost:3000/health}"
MAX_TIME="${HEALTH_CHECK_TIMEOUT:-10}"
APP_NAME="${APP_NAME:-nexus_agent}"
LOG_FILE="${LOG_DIR:-/var/log/${APP_NAME}}/healthcheck.log"
HEALTH_SSL_VERIFY="${HEALTH_SSL_VERIFY:-false}"

if [ "$HEALTH_SSL_VERIFY" = "false" ]; then
    TLS_FLAG="--insecure"
else
    TLS_FLAG=""
fi

log_message() {
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] $1" | tee -a "$LOG_FILE" 2>/dev/null || echo "$1"
}

parse_json_string() {
    echo "$1" | grep -o "\"$2\":\"[^\"]*\"" | sed "s/\"$2\":\"\([^\"]*\)\"/\1/" | head -1
}

parse_json_value() {
    echo "$1" | grep -o "\"$2\":[^,}]*" | sed "s/\"$2\":\([^,}]*\)/\1/" | head -1
}

check_database_health() {
    local db_name="$1"
    local response="$2"

    local db_section=$(echo "$response" | grep -o "\"$db_name\":{[^}]*}")

    if [ -z "$db_section" ]; then
        log_message "WARNING: Database $db_name not found in response"
        return 1
    fi

    local db_status=$(parse_json_string "$db_section" "status")

    if [ "$db_status" = "healthy" ]; then
        log_message "Database $db_name: status=$db_status"
        return 0
    else
        log_message "ERROR: Database $db_name unhealthy - status=$db_status"
        return 1
    fi
}

validate_runtime_metrics() {
    local response="$1"

    local goroutines=$(parse_json_value "$response" "num_goroutine")
    local uptime=$(parse_json_string "$response" "uptime")
    local mem_allocated=$(parse_json_value "$response" "mem_allocated")

    log_message "Runtime - goroutines: $goroutines, uptime: $uptime, mem_allocated: $mem_allocated"

    if [ -n "$goroutines" ] && [ "$goroutines" -gt 0 ]; then
        return 0
    else
        log_message "ERROR: Invalid runtime metrics - num_goroutine: $goroutines"
        return 1
    fi
}

run_checks() {
    local body="$1"
    local client="$2"

    local success=$(parse_json_value "$body" "success")
    local message=$(parse_json_string "$body" "message")

    log_message "Response received ($client) - success: $success, message: $message"

    if [ "$success" != "true" ]; then
        log_message "ERROR: Response indicates failure - success=$success"
        return 1
    fi

    if ! validate_runtime_metrics "$body"; then
        log_message "ERROR: Runtime metrics validation failed"
        return 1
    fi

    local db_failed=0
    for db in auditor erp radius; do
        if ! check_database_health "$db" "$body"; then
            db_failed=1
        fi
    done

    if [ "$db_failed" -eq 1 ]; then
        log_message "ERROR: One or more databases failed health check"
        return 1
    fi

    log_message "Health check passed ($client)"
    return 0
}

if command -v curl >/dev/null 2>&1; then
    log_message "Starting healthcheck for ${HEALTH_ENDPOINT}"

    RESPONSE=$(curl $TLS_FLAG --fail --silent --max-time "$MAX_TIME" \
        --write-out "\n%{http_code}" \
        --header "Accept: application/json" \
        "$HEALTH_ENDPOINT" 2>/dev/null)

    HTTP_CODE=$(echo "$RESPONSE" | tail -n1)
    BODY=$(echo "$RESPONSE" | sed '$d')

    if [ "$HTTP_CODE" != "200" ]; then
        log_message "ERROR: Health endpoint returned HTTP $HTTP_CODE"
        exit 1
    fi

    if [ -z "$BODY" ]; then
        log_message "ERROR: Empty response from health endpoint"
        exit 1
    fi

    run_checks "$BODY" "curl" || exit 1
    exit 0

else
    log_message "No HTTP client available, checking process"

    if pgrep -x "$APP_NAME" >/dev/null; then
        log_message "Process $APP_NAME is running"
        exit 0
    else
        log_message "ERROR: Process $APP_NAME not found"
        exit 1
    fi
fi