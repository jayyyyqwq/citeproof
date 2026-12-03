#!/usr/bin/env bash
# Install everything citeproof needs and make sure it builds.
set -euo pipefail
cd "$(dirname "$0")"

command -v go >/dev/null || { echo "Go 1.24+ is required: https://go.dev/dl/" >&2; exit 1; }
echo "installing dependencies"
go mod download
echo "checking the build"
go build ./...
if [ ! -f .env ]; then cp .env.example .env; echo "created .env (only needed for -judge)"; fi
echo "setup done. next: ./run.sh"
