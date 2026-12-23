# shellcheck shell=bash
bbr_conf=/etc/sysctl.d/99-bbr-x-xi.conf
bbr_main_conf=/etc/sysctl.conf

bbr_active() {
    [[ $(sysctl -n net.ipv4.tcp_congestion_control 2> /dev/null) == "bbr" ]] &&
        [[ $(sysctl -n net.core.default_qdisc 2> /dev/null) =~ ^(fq|cake)$ ]]
}

# Applies the live values first and writes the files only when the kernel took them, so a
# container or an old kernel is left untouched. The first line keeps what disabling restores.
bbr_enable() {
    local old_qdisc old_cc
    old_qdisc=$(sysctl -n net.core.default_qdisc 2> /dev/null) || return 1
    old_cc=$(sysctl -n net.ipv4.tcp_congestion_control 2> /dev/null) || return 1
    modprobe tcp_bbr 2> /dev/null || true
    [[ " $(sysctl -n net.ipv4.tcp_available_congestion_control 2> /dev/null) " == *" bbr "* ]] || return 1
    sysctl -w net.ipv4.tcp_congestion_control=bbr > /dev/null 2>&1 || return 1
    if ! sysctl -w net.core.default_qdisc=fq > /dev/null 2>&1; then
        sysctl -w net.ipv4.tcp_congestion_control="$old_cc" > /dev/null 2>&1
        return 1
    fi
    if [[ -f "$bbr_main_conf" ]]; then
        sed -i -e 's/^net.core.default_qdisc/# &/' -e 's/^net.ipv4.tcp_congestion_control/# &/' "$bbr_main_conf"
    fi
    if [[ -d "$(dirname "$bbr_conf")" ]]; then
        printf '%s\n' "#${old_qdisc}:${old_cc}" "net.core.default_qdisc = fq" \
            "net.ipv4.tcp_congestion_control = bbr" > "$bbr_conf"
    else
        printf '%s\n' "net.core.default_qdisc=fq" "net.ipv4.tcp_congestion_control=bbr" >> "$bbr_main_conf"
    fi
}

# A new server gets BBR unless its admin already chose something other than the stock algorithms.
bbr_enable_on_install() {
    [[ $(sysctl -n net.ipv4.tcp_congestion_control 2> /dev/null) =~ ^(cubic|reno)$ ]] || return 0
    if bbr_enable; then
        echo -e "${green:-}BBR is enabled for faster downloads. To undo it, run x-xi and choose BBR.${plain:-}"
    else
        echo -e "${yellow:-}This server does not allow BBR; downloads on lossy links stay slower.${plain:-}"
    fi
}
