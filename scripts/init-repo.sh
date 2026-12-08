#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
git config user.name >/dev/null 2>&1 || true
if [ ! -d .git ]; then
  git init -b snapshot/20261208-initial
fi
git config user.name TonkaGo
git config user.email dev@tonkago.dev
git add -A
git commit -m "Newsletter bundle scaffold: manifest, admin status page, roadmap (Shop pattern)" --quiet
git log --oneline -1
