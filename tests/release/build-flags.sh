#!/usr/bin/env bash

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"

grep -q "go build -trimpath" "$ROOT_DIR/build.sh"
grep -q "go build -trimpath" "$ROOT_DIR/scripts/build-release-assets.sh"
grep -q "go build -trimpath" "$ROOT_DIR/tests/cli_e2e/smoke.sh"
grep -q "go build" "$ROOT_DIR/tests/release/local-install.sh"
grep -q -- "-trimpath" "$ROOT_DIR/tests/release/local-install.sh"
grep -q "go install -trimpath" "$ROOT_DIR/Makefile"

# 四环境是源码能力，默认构建、旧链接参数和 dev 标签应提供相同入口。
DEFAULT_HELP_OUTPUT="$(cd "$ROOT_DIR" && go run ./cmd/contract-cli config add --help)"
LEGACY_HELP_OUTPUT="$(cd "$ROOT_DIR" && go run -ldflags '-X cn.qfei/contract-cli/internal/cli.testBuild=true' ./cmd/contract-cli config add --help)"
if [[ "$DEFAULT_HELP_OUTPUT" != *"--env <prod|dev|test|blue>"* || "$DEFAULT_HELP_OUTPUT" != *"默认 prod"* || "$LEGACY_HELP_OUTPUT" != "$DEFAULT_HELP_OUTPUT" ]]; then
  echo "default and legacy builds must expose all four environments with prod as default" >&2
  exit 1
fi

DEV_TAG_HELP_OUTPUT="$(cd "$ROOT_DIR" && go run -tags dev ./cmd/contract-cli config add --help)"
if [[ "$DEV_TAG_HELP_OUTPUT" != "$DEFAULT_HELP_OUTPUT" ]]; then
  echo "dev build tag changed the supported environment presets" >&2
  exit 1
fi

echo "build flags ok"
