#!/usr/bin/env bash
# Drives the embedded BBR helpers against a fake sysctl, so the host is never changed.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

check() {
    if [[ "$2" != "$3" ]]; then
        printf 'FAIL %s: got "%s", want "%s"\n' "$1" "$2" "$3" >&2
        exit 1
    fi
    printf 'ok   %s\n' "$1"
}

modprobe() { return 0; }
sysctl() {
    if [[ "$1" == -n ]]; then
        cat "$work/${2##*.}"
    elif [[ -e "$work/readonly" ]]; then
        return 1
    else
        printf '%s\n' "${2#*=}" > "$work/$(basename "${2%%=*}" | sed 's/.*\.//')"
    fi
}
host() {
    rm -rf "${work:?}"/*
    mkdir -p "$work/etc/sysctl.d"
    printf '%s\n' "$1" > "$work/tcp_congestion_control"
    printf '%s\n' "$2" > "$work/tcp_available_congestion_control"
    printf 'fq_codel\n' > "$work/default_qdisc"
    bbr_conf="$work/etc/sysctl.d/99-bbr-x-xi.conf"
    bbr_main_conf="$work/etc/sysctl.conf"
}

for script in install.sh x-xi.sh; do
    # shellcheck disable=SC1090
    source <(sed -n '/^# BEGIN GENERATED BBR HELPERS/,/^# END GENERATED BBR HELPERS/p' "$ROOT/$script")

    host cubic 'reno cubic bbr'
    bbr_enable
    check "$script turns BBR on" "$(cat "$work/tcp_congestion_control")/$(cat "$work/default_qdisc")" bbr/fq
    check "$script remembers the old values" "$(head -1 "$bbr_conf")" '#fq_codel:cubic'

    host cubic 'reno cubic'
    bbr_enable && status=0 || status=$?
    check "$script refuses a kernel without BBR" "$status/$(cat "$work/tcp_congestion_control")" 1/cubic
    check "$script leaves no file behind there" "$(ls "$work/etc/sysctl.d")" ''

    host cubic 'reno cubic bbr'
    touch "$work/readonly"
    bbr_enable && status=0 || status=$?
    check "$script reports a read-only sysctl" "$status" 1
    check "$script leaves no file behind then" "$(ls "$work/etc/sysctl.d")" ''

    host cubic 'reno cubic bbr'
    printf 'net.ipv4.tcp_congestion_control=cubic\n' > "$bbr_main_conf"
    bbr_enable
    check "$script disarms sysctl.conf, which boots later" "$(cat "$bbr_main_conf")" '# net.ipv4.tcp_congestion_control=cubic'

    host cubic 'reno cubic bbr'
    bbr_enable_on_install
    check "$script picks BBR on a stock host" "$(cat "$work/tcp_congestion_control")" bbr

    host htcp 'reno cubic bbr htcp'
    bbr_enable_on_install
    check "$script respects the admin's own algorithm" "$(cat "$work/tcp_congestion_control")" htcp
done
