# shellcheck shell=bash
# shellcheck disable=SC2034,SC2154 # the embedding script sets release, folders and colors, and reads legacy_was_active
# Moves a 3x-ui installation to the x-xi names, embedded into install.sh and
# update.sh. The unit moves last, so an interrupted run is picked up again.
legacy_fs_root=""
legacy_undo=()
legacy_was_active=false

legacy_unit_path() {
    if [[ "$release" == "alpine" ]]; then
        printf '%s/etc/init.d/%s\n' "$legacy_fs_root" "$1"
    else
        printf '%s/%s.service\n' "$xui_service" "$1"
    fi
}

legacy_env_path() {
    local dir
    case "$release" in
        ubuntu | debian | armbian) dir=default ;;
        arch | manjaro | parch | alpine) dir=conf.d ;;
        *) dir=sysconfig ;;
    esac
    printf '%s/etc/%s/%s\n' "$legacy_fs_root" "$dir" "$1"
}

legacy_install_present() {
    local old new
    old="$(legacy_unit_path x-ui)"
    new="$(legacy_unit_path x-xi)"
    [[ -f "$old" && ! -e "$new" ]]
}

# Settings that spell out a legacy default have to follow the folders.
legacy_load_env() {
    local env_file name
    env_file="$(legacy_env_path x-ui)"
    [[ -r "$env_file" ]] || env_file="$(legacy_env_path x-xi)"
    if [[ -r "$env_file" ]]; then
        set -a
        # shellcheck disable=SC1090
        source "$env_file"
        set +a
    fi
    for name in XUI_MAIN_FOLDER XUI_DB_FOLDER XUI_LOG_FOLDER XUI_BIN_FOLDER; do
        case "${!name:-}" in
            /usr/local/x-ui | /usr/local/x-ui/* | /etc/x-ui | /etc/x-ui/* | /var/log/x-ui | /var/log/x-ui/*)
                printf -v "$name" '%s' "${!name/\/x-ui/\/x-xi}"
                ;;
        esac
    done
}

legacy_record_undo() {
    local quoted
    printf -v quoted '%q ' "$@"
    legacy_undo+=("$quoted")
}

legacy_rollback() {
    local i failed=0
    for ((i = ${#legacy_undo[@]} - 1; i >= 0; i--)); do
        eval "${legacy_undo[i]}" && continue
        failed=1
        echo -e "${red}Rollback step failed: ${legacy_undo[i]}${plain}" >&2
    done
    legacy_undo=()
    return "$failed"
}

legacy_move() {
    local src="$1" dst="$2"
    [[ -e "$src" || -L "$src" ]] || return 0
    [[ "$src" -ef "$dst" || "$(readlink -- "$src")" == "${dst#"$legacy_fs_root"}" ]] && return 0
    [[ ! -d "$dst" || -L "$dst" ]] || rmdir -- "$dst" 2> /dev/null || true
    if [[ -e "$dst" || -L "$dst" ]]; then
        echo -e "${red}Both ${src} and ${dst} exist. Remove the one you do not need, then run this again.${plain}" >&2
        return 1
    fi
    if mountpoint -q -- "$src" 2> /dev/null; then
        # A mount cannot be renamed, so the new name points at it instead.
        ln -s -- "$src" "$dst" || return 1
        legacy_record_undo rm -f -- "$dst"
        return 0
    fi
    mv -T -- "$src" "$dst" || return 1
    legacy_record_undo mv -T -- "$dst" "$src"
}

# Certificates, acme.sh hooks and cron jobs outside the panel keep old paths.
legacy_link() {
    local target="$1" link="$2"
    [[ -e "$target" && ! -e "$link" && ! -L "$link" ]] || return 0
    ln -s -- "${target#"$legacy_fs_root"}" "$link" || return 1
    legacy_record_undo rm -f -- "$link"
}

legacy_rewrite_paths() {
    local file="$1" saved
    [[ -f "$file" ]] || return 0
    saved="$(mktemp "${legacy_backup}/rewritten.XXXXXX")" && cp -p -- "$file" "$saved" || return 1
    legacy_record_undo cp -p -- "$saved" "$file"
    sed -E -i \
        -e 's#(/usr/local|/etc|/etc/default|/etc/conf\.d|/etc/sysconfig|/var/log)/x-ui([^A-Za-z0-9._-]|$)#\1/x-xi\2#g' \
        -e 's#/x-xi/x-ui([^A-Za-z0-9._-]|$)#/x-xi/x-xi\1#g' "$file"
}

legacy_backup_data() {
    local data="$1" path
    mkdir -p -- "${legacy_fs_root}/var/backups" || return 1
    legacy_backup="$(mktemp -d "${legacy_fs_root}/var/backups/x-ui-before-x-xi-$(date +%Y%m%d%H%M%S).XXXXXX")" || return 1
    for path in "$data" "$(legacy_env_path x-ui)" "$(legacy_unit_path x-ui)"; do
        [[ -e "$path" ]] || continue
        if [[ -d "$path" ]]; then
            mkdir -p -- "${legacy_backup}/files${path}" &&
                cp -a -- "$path/." "${legacy_backup}/files${path}/" || return 1
        else
            mkdir -p -- "${legacy_backup}/files$(dirname "$path")" &&
                cp -a -- "$path" "${legacy_backup}/files${path}" || return 1
        fi
    done
}

legacy_stop_service() {
    if [[ "$release" == "alpine" ]]; then
        if rc-service x-ui status > /dev/null 2>&1; then
            legacy_was_active=true
            legacy_record_undo rc-service x-ui start
            rc-service x-ui stop || return 1
        fi
    elif systemctl is-active --quiet x-ui; then
        legacy_was_active=true
        legacy_record_undo systemctl start x-ui
        systemctl stop x-ui || return 1
    fi
}

legacy_move_unit() {
    local old new file
    old="$(legacy_unit_path x-ui)"
    new="$(legacy_unit_path x-xi)"
    if [[ "$release" == "alpine" ]]; then
        legacy_record_undo rc-update add x-ui
        rc-update del x-ui > /dev/null 2>&1
    else
        legacy_record_undo systemctl enable x-ui
        legacy_record_undo systemctl daemon-reload
        systemctl disable x-ui > /dev/null 2>&1
        legacy_move "${old}.d" "${new}.d" || return 1
        for file in "${new}.d"/*.conf; do
            legacy_rewrite_paths "$file" || return 1
        done
    fi
    legacy_move "$old" "$new" && legacy_rewrite_paths "$new"
}

legacy_move_files() {
    local main="${xui_folder}" root="$legacy_fs_root" file
    if [[ "$main" == "${root}/usr/local/x-xi" ]]; then
        legacy_move "${root}/usr/local/x-ui" "$main" &&
            legacy_link "$main" "${root}/usr/local/x-ui" || return 1
    fi
    for file in x-ui x-ui.sh; do
        legacy_move "${main}/${file}" "${main}/${file/x-ui/x-xi}" || return 1
    done
    legacy_move "${root}/etc/x-ui" "${root}/etc/x-xi" &&
        legacy_link "${root}/etc/x-xi" "${root}/etc/x-ui" &&
        legacy_move "${root}/var/log/x-ui" "${root}/var/log/x-xi" &&
        legacy_link "${root}/var/log/x-xi" "${root}/var/log/x-ui" &&
        legacy_move "$(legacy_env_path x-ui)" "$(legacy_env_path x-xi)" &&
        legacy_rewrite_paths "$(legacy_env_path x-xi)" &&
        legacy_move "${root}/usr/bin/x-ui" "${root}/usr/bin/x-xi" &&
        legacy_link "${root}/usr/bin/x-xi" "${root}/usr/bin/x-ui" &&
        legacy_move "${root}/etc/sysctl.d/99-bbr-x-ui.conf" "${root}/etc/sysctl.d/99-bbr-x-xi.conf" &&
        legacy_rewrite_paths "${root}/etc/fail2ban/jail.d/3x-ipl.conf" &&
        legacy_rewrite_paths "${root}/etc/fail2ban/action.d/3x-ipl.conf"
}

migrate_legacy_install() {
    legacy_install_present || return 0
    local legacy_backup="" data="${XUI_DB_FOLDER:-/etc/x-ui}"
    data="${data/#\/etc\/x-xi/\/etc\/x-ui}"
    [[ "$data" != /etc/x-ui* ]] || data="${legacy_fs_root}${data}"
    legacy_undo=()
    echo -e "${green}Moving the existing x-ui installation to x-xi...${plain}"
    if legacy_stop_service && legacy_backup_data "$data" && legacy_move_files && legacy_move_unit; then
        legacy_undo=()
        legacy_keep_service_name
        echo -e "${green}Moved to x-xi. A backup of the previous data is in ${legacy_backup}${plain}"
        return 0
    fi
    echo -e "${red}Could not move the x-ui installation. Restoring it...${plain}" >&2
    if legacy_rollback; then
        [[ -z "$legacy_backup" ]] || rm -rf -- "$legacy_backup"
    else
        echo -e "${red}The previous data is still in ${legacy_backup}${plain}" >&2
    fi
    return 1
}

# "systemctl disable" drops the alias, so this runs again after every enable.
legacy_keep_service_name() {
    [[ -L "${legacy_fs_root}/usr/bin/x-ui" ]] || return 0
    local alias
    alias="$(legacy_unit_path x-ui)"
    if [[ "$release" == "alpine" ]]; then
        printf '#!/bin/sh\nexec rc-service x-xi "$@"\n' > "$alias" && chmod 755 "$alias"
    else
        ln -sfn x-xi.service "$alias"
        systemctl daemon-reload > /dev/null 2>&1
    fi
    return 0
}
