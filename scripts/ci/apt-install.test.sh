#!/usr/bin/env bash
set -Eeuo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/bin"

# Stub sudo: logs every call; `update` exits with $UPDATE_RC, `install`
# fails $FAIL_INSTALLS times before it works. Stub sleep: no real waiting.
cat >"$tmp/bin/sudo" <<'EOF'
#!/usr/bin/env bash
echo "$*" >>"$LOG"
case "$1 $2" in
  "apt-get update") exit "${UPDATE_RC:-0}" ;;
  "apt-get install") (( $(grep -c '^apt-get install' "$LOG") > ${FAIL_INSTALLS:-0} )) || exit 100 ;;
  "rm -rf") [[ "$3" == /var/lib/apt/lists && $# -eq 3 ]] || exit 99 ;;
  *) exit 99 ;;
esac
EOF
printf '#!/usr/bin/env bash\n' >"$tmp/bin/sleep"
chmod +x "$tmp/bin/sudo" "$tmp/bin/sleep"
export PATH="$tmp/bin:$PATH" LOG="$tmp/log"

fail() { echo "FAIL: $*" >&2; [[ ! -f "$LOG" ]] || cat "$LOG" >&2; exit 1; }
# expect <name> <exit code> <installs> <list resets> [package...]
expect() {
  local name="$1" want_rc="$2" installs="$3" resets="$4" rc=0
  shift 4
  : >"$LOG"
  "$script_dir/apt-install.sh" "$@" >/dev/null 2>&1 || rc=$?
  (( rc == want_rc )) || fail "${name}: exit ${rc}, want ${want_rc}"
  [[ "$(grep -c '^apt-get install' "$LOG" || true)" == "$installs" ]] || fail "${name}: want ${installs} install(s)"
  [[ "$(grep -c '^rm -rf' "$LOG" || true)" == "$resets" ]] || fail "${name}: want ${resets} list reset(s)"
}

expect "works at once" 0 1 0 nsd ldnsutils
grep -qx 'apt-get install -y -qq nsd ldnsutils' "$LOG" || fail "packages must be passed on unchanged"
FAIL_INSTALLS=1 expect "incomplete index once" 0 2 1 nsd
FAIL_INSTALLS=2 expect "incomplete index twice" 0 3 2 nsd
FAIL_INSTALLS=9 expect "never installable" 1 3 2 nsd
UPDATE_RC=100 expect "unrelated repository down" 0 1 0 dnsutils
UPDATE_RC=100 FAIL_INSTALLS=9 expect "everything down" 1 3 2 dnsutils
expect "no package given" 2 0 0

echo "All apt-install.sh tests passed."
