#!/usr/bin/env bash
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
mode='write'
if [[ "${1:-}" == --check ]]; then mode=check; shift; fi
targets=("$@")
if (($# == 0)); then targets=(x-xi.sh install.sh update.sh); fi
temp=$(mktemp)
next=$(mktemp)
trap 'rm -f "$temp" "$next"' EXIT
for target in "${targets[@]}"; do
    case "$target" in
        x-xi.sh) blocks=("IP SSL:ip-ssl.sh" "BBR:bbr.sh") ;;
        install.sh) blocks=("IP SSL:ip-ssl.sh" "LEGACY INSTALL:legacy-install.sh" "BBR:bbr.sh") ;;
        update.sh) blocks=("LEGACY INSTALL:legacy-install.sh") ;;
        *) printf 'Unknown standalone script: %s\n' "$target" >&2; exit 1 ;;
    esac
    cat "$ROOT/$target" > "$temp"
    for entry in "${blocks[@]}"; do
        awk -v name="${entry%%:*}" -v helper="$ROOT/scripts/lib/${entry#*:}" '
          {sub(/\r$/, "")}
          $0 == "# BEGIN GENERATED " name " HELPERS" {
            found++; print; while ((getline line < helper) > 0) print line; close(helper); block=1; next
          }
          $0 == "# END GENERATED " name " HELPERS" {block=0}
          !block {print}
          END {if(found!=1 || block) exit 1}
        ' "$temp" > "$next"
        cat "$next" > "$temp"
    done
    if [[ "$mode" == check ]]; then
        if ! cmp -s "$temp" "$ROOT/$target"; then
            printf 'Stale generated helpers in %s; run bash scripts/sync-shell-helpers.sh\n' "$target" >&2
            exit 1
        fi
    else
        cat "$temp" > "$ROOT/$target"
    fi
done
