#!/bin/sh
# Read-only acceptance check for an existing HomeLab OS H5000M installation.
# Run with BusyBox ash. No config, credentials, files, or service state are changed.
set -u

usage() {
    printf 'Usage: sh %s http://TAILSCALE-IP:4180\n' "$0" >&2
    printf 'Use the exact address HomeLab OS listens on. No auth tokens are needed.\n' >&2
}
[ "$#" -eq 1 ] || { usage; exit 2; }
case "$1" in
    http://*|https://*) base=${1%/} ;;
    *) usage; exit 2 ;;
esac
# Reject URL credentials and query strings; do not accept authentication arguments.
case "$base" in *'@'*|*'?'*|*'#'*) usage; exit 2 ;; esac

sys=${HOMELAB_SYSFS_ROOT:-/sys}
fail=0
warn=0
pass() { printf 'PASS  %s\n' "$*"; }
warning() { printf 'WARN  %s\n' "$*"; warn=$((warn+1)); }
failure() { printf 'FAIL  %s\n' "$*"; fail=$((fail+1)); }
uint() {
    case "$1" in ''|*[!0-9]*|0[0-9]*) return 1 ;; esac
    [ "${#1}" -le 9 ]
}
readval() { cat "$1" 2>/dev/null || :; }

arch=$(uname -m)
case "$arch" in aarch64|arm64) pass "architecture: $arch" ;; *) warning "unexpected architecture: $arch" ;; esac

cpu=''
pwm=''
for dir in "$sys"/class/hwmon/hwmon*; do
    [ -d "$dir" ] || continue
    name=$(readval "$dir/name")
    case "$name" in
        cpu_thermal)
            val=$(readval "$dir/temp1_input")
            if uint "$val" && [ "$val" -gt 0 ] && [ "$val" -le 150000 ]; then cpu=$val; fi ;;
        pwmfan|pwm-fan)
            val=$(readval "$dir/pwm1")
            if uint "$val" && [ "$val" -le 255 ]; then pwm=$val; fi ;;
    esac
done
if [ -z "$cpu" ]; then
    val=$(readval "$sys/class/thermal/thermal_zone0/temp")
    if uint "$val" && [ "$val" -gt 0 ] && [ "$val" -le 150000 ]; then cpu=$val; fi
fi
if [ -n "$cpu" ]; then pass "CPU temperature: $((cpu / 1000)).$(((cpu % 1000) / 100)) C"; else warning 'CPU temperature unavailable'; fi
if [ -n "$pwm" ]; then
    pass "fan PWM: $pwm/255 ($(((100*pwm+127)/255))%); RPM not measured"
else
    steps=''
    state=''
    for dir in "$sys"/class/thermal/cooling_device*; do
        [ -d "$dir" ] || continue
        case "$(readval "$dir/type")" in
            pwm-fan|pwmfan)
                s=$(readval "$dir/max_state")
                v=$(readval "$dir/cur_state")
                if uint "$s" && uint "$v" && [ "$s" -gt 0 ] && [ "$v" -le "$s" ]; then
                    steps=$s; state=$v; break
                fi ;;
        esac
    done
    if [ -n "$steps" ]; then
        pass "fan cooling level: $state/$steps (step-based; RPM not measured)"
    else warning 'fan PWM/cooling level unavailable'; fi
fi

if [ -d "$sys/class/net/wwan0_1" ] || [ -d "$sys/class/net/wwan0" ]; then
    pass 'cellular interface present'
else warning 'cellular interface absent'; fi

if ! command -v curl >/dev/null 2>&1 || ! command -v jsonfilter >/dev/null 2>&1; then
    failure 'curl and jsonfilter are required for API checks'
else
    if health=$(curl -q -fsS --connect-timeout 3 --max-time 8 "$base/api/v1/health"); then
        h_ok=$(printf '%s' "$health" | jsonfilter -e '@.ok' 2>/dev/null)
        h_mode=$(printf '%s' "$health" | jsonfilter -e '@.mode' 2>/dev/null)
        h_proxy=$(printf '%s' "$health" | jsonfilter -e '@.proxyReadOnly' 2>/dev/null)
        if [ "$h_ok" = true ] && [ "$h_mode" = live ]; then pass 'HomeLab live health'; else failure 'unexpected health response'; fi
        if [ "$h_proxy" = true ]; then pass 'proxy read-only mode'; else failure 'proxy read-only mode not confirmed'; fi
    else failure 'HomeLab health request failed'; fi

    # No credentials, and do not print any telemetry or device identifiers.
    status=$(curl -q -sS -o /dev/null -w '%{http_code}' --connect-timeout 3 --max-time 8 "$base/api/v1/telemetry") || status=''
    case "$status" in
        401|403) pass "unauthenticated telemetry denied (HTTP $status)" ;;
        200) failure 'telemetry is accessible without authentication' ;;
        *) failure "telemetry access control not verified (HTTP ${status:-unavailable})" ;;
    esac
fi

printf '\nSummary: %s failure(s), %s warning(s). Authenticated telemetry and UI rendering are not tested.\n' "$fail" "$warn"
[ "$fail" -eq 0 ]
