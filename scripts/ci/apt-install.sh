#!/usr/bin/env bash
# Installs apt packages on a GitHub runner, riding out mirror trouble.
#
# Two runs failed on nothing but that (#865), and `apt-get update` gave the
# wrong answer both times: on 2026-12-09 it succeeded, but the mirror had
# served an incomplete index ("Unable to locate package nsd"); on
# 2026-12-11 it failed because packages.microsoft.com, preconfigured on the
# runner and not needed here, answered 403, while Ubuntu's own index was
# fine. So the install alone decides. A failed attempt drops the downloaded
# lists first - apt would otherwise keep them as unchanged - and retries.
# Skipping a failed update is safe: apt still only installs packages that
# match the signed index it has.
#
# Usage: apt-install.sh <package>...
set -Eeuo pipefail

if (( $# == 0 )); then
  echo "usage: apt-install.sh <package>..." >&2
  exit 2
fi

attempts=3
for (( attempt = 1; attempt <= attempts; attempt++ )); do
  if ! sudo apt-get update -qq; then
    echo "::warning::apt-get update reported errors (attempt ${attempt}/${attempts}), trying the install anyway" >&2
  fi
  if sudo apt-get install -y -qq "$@"; then
    exit 0
  fi
  if (( attempt < attempts )); then
    echo "::warning::Installing $* failed (attempt ${attempt}/${attempts}), retrying with fresh package lists" >&2
    sudo rm -rf /var/lib/apt/lists
    sleep $((attempt * 15))
  fi
done

echo "::error::Could not install $* after ${attempts} attempts" >&2
exit 1
