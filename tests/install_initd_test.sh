#!/usr/bin/env bash

# Keeps the non-OpenWrt service definitions in sync with the binary path that
# install.sh installs to. Everything runs against a throwaway sandbox root and
# the files in this repository, so it never touches real system paths and is
# safe to run as root.

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL_SCRIPT="$ROOT_DIR/install.sh"
INITD_SERVICE="$ROOT_DIR/resources/services/nginx-ui.init"
OPENRC_SERVICE="$ROOT_DIR/resources/services/nginx-ui.rc"
SYSTEMD_SERVICE="$ROOT_DIR/resources/services/nginx-ui.service"

fail() {
    echo "not ok - $1"
    shift
    local line
    for line in "$@"; do
        echo "$line"
    done
    exit 1
}

assert_contains() {
    local haystack="$1"
    local needle="$2"
    local message="$3"

    if [[ "$haystack" != *"$needle"* ]]; then
        fail "$message" "expected to find: $needle" "actual output:" "$haystack"
    fi
}

assert_equals() {
    local expected="$1"
    local actual="$2"
    local message="$3"

    if [[ "$expected" != "$actual" ]]; then
        fail "$message" "expected: $expected" "actual:   $actual"
    fi
}

# Prints the value of a KEY=value line from install.sh's __test_detect output.
detect_value() {
    local output="$1"
    local key="$2"

    printf '%s\n' "$output" | sed -n "s/^${key}=//p" | head -n 1
}

# Builds a Debian-like sandbox root with no systemd and no OpenRC, so
# install.sh falls back to the init.d service type.
detect_initd_host() {
    local sandbox="$1"

    mkdir -p "$sandbox/bin" "$sandbox/etc" "$sandbox/proc/1" "$sandbox/usr/bin"
    cat > "$sandbox/bin/uname" <<'EOF'
#!/usr/bin/env bash

if [[ "${1:-}" == "-m" ]]; then
    echo 'x86_64'
else
    echo 'Linux'
fi
EOF
    chmod +x "$sandbox/bin/uname"

    cat > "$sandbox/etc/os-release" <<'EOF'
NAME="Debian GNU/Linux"
ID=debian
VERSION_ID="12"
EOF
    : > "$sandbox/proc/cpuinfo"
    : > "$sandbox/proc/1/cgroup"
    cat > "$sandbox/usr/bin/apt" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
    chmod +x "$sandbox/usr/bin/apt"

    PATH="$sandbox/bin:$PATH" NGINX_UI_INSTALL_TESTING=1 bash "$INSTALL_SCRIPT" __test_detect "$sandbox" v2.6.0 2>&1
}

# Resolves DAEMON in the init.d script without executing it: the script exits
# at load time when the binary is missing, so it must not be sourced.
initd_daemon_path() {
    local name daemon
    name="$(sed -n 's/^NAME="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' "$INITD_SERVICE" | head -n 1)"
    daemon="$(sed -n 's/^DAEMON="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' "$INITD_SERVICE" | head -n 1)"
    daemon="${daemon//\$\{NAME\}/$name}"
    daemon="${daemon//\$NAME/$name}"
    echo "$daemon"
}

initd_config_path() {
    sed -n 's/^CONFIG="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' "$INITD_SERVICE" | head -n 1
}

openrc_command_path() {
    sed -n 's/^command="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' "$OPENRC_SERVICE" | head -n 1
}

systemd_exec_path() {
    sed -n 's/^ExecStart=\([^[:space:]]*\).*$/\1/p' "$SYSTEMD_SERVICE" | head -n 1
}

test_initd_fallback_detection() {
    local sandbox output
    sandbox="$(mktemp -d)"
    trap 'rm -rf "$sandbox"' RETURN

    output="$(detect_initd_host "$sandbox")"

    assert_contains "$output" "SERVICE_TYPE=initd" "a host without systemd or OpenRC should fall back to init.d"
    assert_contains "$output" "BINARY_PATH=/usr/local/bin/nginx-ui" "init.d installs should place the binary under /usr/local/bin"
}

test_initd_service_matches_install_paths() {
    local sandbox output binary_path data_path
    sandbox="$(mktemp -d)"
    trap 'rm -rf "$sandbox"' RETURN

    output="$(detect_initd_host "$sandbox")"
    binary_path="$(detect_value "$output" BINARY_PATH)"
    data_path="$(detect_value "$output" DATA_PATH)"

    [[ -n "$binary_path" ]] || fail "install.sh should report BINARY_PATH" "actual output:" "$output"
    [[ -n "$data_path" ]] || fail "install.sh should report DATA_PATH" "actual output:" "$output"

    assert_equals "$binary_path" "$(initd_daemon_path)" "nginx-ui.init DAEMON should be the binary install.sh installs for init.d"
    assert_equals "$data_path/app.ini" "$(initd_config_path)" "nginx-ui.init CONFIG should be the configuration install.sh writes for init.d"
}

test_other_services_match_install_paths() {
    local sandbox output binary_path
    sandbox="$(mktemp -d)"
    trap 'rm -rf "$sandbox"' RETURN

    output="$(detect_initd_host "$sandbox")"
    binary_path="$(detect_value "$output" BINARY_PATH)"

    assert_equals "$binary_path" "$(openrc_command_path)" "nginx-ui.rc command should be the non-OpenWrt binary path"
    assert_equals "$binary_path" "$(systemd_exec_path)" "nginx-ui.service ExecStart should be the non-OpenWrt binary path"
}

test_initd_fallback_detection
echo "ok - install.sh falls back to init.d with the /usr/local/bin binary"

test_initd_service_matches_install_paths
echo "ok - nginx-ui.init uses the binary and configuration paths from install.sh"

test_other_services_match_install_paths
echo "ok - nginx-ui.rc and nginx-ui.service use the same binary path"
