#!/bin/bash
# Creates ~/tsproxy/secrets (0600) with random SOCKS credentials, FlareSolverr token and rutracker-proxy path token.
# Does nothing if the file already exists. Run on the seedbox.
set -euo pipefail
umask 077
mkdir -p "$HOME/tsproxy"
F="$HOME/tsproxy/secrets"
[ -e "$F" ] && { echo "$F exists, not touching it"; exit 0; }
rnd() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }
{
  echo "socks_user=u$(rnd 6)"
  echo "socks_pass=$(rnd 24)"
  echo "fs_token=$(rnd 24)"
  echo "rt_token=$(rnd 24)"   # optional: a spare token, e.g. for rutracker-cf-proxy PATH_PREFIX
} > "$F"
chmod 600 "$F"
echo "written $F"
