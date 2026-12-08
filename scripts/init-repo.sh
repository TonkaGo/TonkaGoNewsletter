#!/usr/bin/env bash
# Initialises the repository (first run only) and commits the current state
# with the neutral TonkaGo identity.
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
if [ ! -d .git ]; then
  git init -b snapshot/20261208-initial
fi
git config user.name TonkaGo
git config user.email dev@tonkago.dev
git add -A
git commit -m "Save newsletter bundle development snapshot" || true
git log --oneline -1
