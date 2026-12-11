#!/usr/bin/env bash
set -e
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
root=$(mktemp -d)
trap '/bin/rm -rf -- "$root"' EXIT
FontRed='' FontSuffix='' RELEASE_LATEST=test
systemctl() { return 0; }
rc-service() { return 0; }
rc-update() { return 0; }
pidof() { return 1; }
exit() { return "$1"; }
# Delete only what lies under $root; anything else remove_nginx_ui lists
# (such as /usr/local/bin/nginx-ui) is recorded and left alone.
rm() {
  shift
  for item in "$@"; do
    [[ "$item" == /* ]] || item="$PWD/$item"
    if [[ "$item" == "$root"/* ]]; then
      if [[ -e "$item" ]]; then /bin/rm -rf -- "$item"; fi
    else
      printf '%s\n' "$item" >> "$root/outside"
    fi
  done
}
# Replace only host-level init registration commands in the extracted function.
# This keeps the test isolated if it runs on a host with those tools installed.
cat > "$root/lifecycle-stub" <<'STUB'
#!/usr/bin/env bash
exit 0
STUB
chmod +x "$root/lifecycle-stub"
source <(sed -n '/^remove_nginx_ui() {/,/^}/p' "$ROOT_DIR/install.sh" \
  | sed -e "s|/sbin/chkconfig|$root/lifecycle-stub|g" \
        -e "s|/usr/sbin/update-rc.d|$root/lifecycle-stub|g")

for service in systemd openrc openwrt initd; do
  case_root="$root/$service"
  mkdir -p "$case_root/data" "$case_root/data archive" "$case_root/work/archive" \
    "$case_root/etc/init.d"
  printf x > "$case_root/data/decoy"
  printf x > "$case_root/data archive/owned"
  printf x > "$case_root/work/archive/decoy"
  printf x > "$case_root/nginx-ui"
  BinaryPath="$case_root/nginx-ui"
  DataPath="$case_root/data archive"
  OpenRCPath="$case_root/etc/init.d/nginx-ui"
  OpenWrtPath="$OpenRCPath"
  InitPath="$OpenRCPath"
  SERVICE_TYPE="$service"
  PURGE=1
  if [[ "$service" == openwrt ]]; then
    cat > "$OpenWrtPath" <<'OPENWRT'
#!/usr/bin/env bash
[[ "$1" != status ]]
OPENWRT
    chmod +x "$OpenWrtPath"
  else
    printf x > "$OpenRCPath"
  fi
  cd "$case_root/work"
  remove_nginx_ui >/dev/null
  if [[ ! -e archive/decoy ]]; then
    echo 'FAIL remove --purge with DATA_PATH containing spaces deleted unrelated ./archive/decoy'
    builtin exit 1
  fi
  if [[ -e "$DataPath/owned" ]]; then
    echo "FAIL remove --purge left the data path behind ($service)"
    builtin exit 1
  fi
  echo "PASS unrelated decoy survived ($service)"
done
