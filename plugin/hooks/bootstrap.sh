#!/usr/bin/env sh
# anthropic-tools SessionStart bootstrap: provisions every binary this plugin
# ships -- the Anthropic surface, the cost-watcher, and the 3-phase
# plugin-validation binaries (validate-conform/validate-behavioral/
# validate-characterize) -- through download-script.sh's PF_* env contract
# (see its own header), once per binary since each is a distinct PF_CLI_NAME
# under the one pinned plugin version and release tag.
#
# PF_RELEASE_BASE_URL points at this repo's GitHub Releases download root
# (bare "vX.Y.Z" tags per SC-VERSIONING); download-script.sh resolves the
# rest of the URL against release.yml's actual archive + checksums.txt shape.
set -eu

if [ -z "${CLAUDE_PLUGIN_ROOT:-}" ] || [ -z "${CLAUDE_PLUGIN_DATA:-}" ]; then
  echo "anthropic-tools bootstrap: CLAUDE_PLUGIN_ROOT/CLAUDE_PLUGIN_DATA not set -- skipping (not running under the plugin runtime?)" >&2
  exit 0
fi

release_base_url="${ANTHROPIC_TOOLS_RELEASE_BASE_URL:-https://github.com/johnrichter/anthropic-tools/releases/download}"

# provision CLI_NAME BIN_ENV -- a soft failure (unreachable host, unsupported
# arch) for one binary must never block provisioning the rest: an
# unprovisioned binary just means its surface fails open later, the same
# posture download-script.sh itself takes.
provision() {
  PF_CLI_NAME="$1" \
    PF_BIN_ENV="$2" \
    PF_PLUGIN_DATA="${CLAUDE_PLUGIN_DATA}" \
    PF_VERSION_FILE="${CLAUDE_PLUGIN_ROOT}/.claude-plugin/plugin.json" \
    PF_RELEASE_BASE_URL="${release_base_url}" \
    PF_ENV_FILE="${CLAUDE_ENV_FILE:-}" \
    "${CLAUDE_PLUGIN_ROOT}/hooks/download-script.sh" >/dev/null || true
}

provision "anthropic" "ANTHROPIC_TOOLS_BIN"
provision "watch" "ANTHROPIC_TOOLS_WATCH_BIN"
provision "validate-conform" "ANTHROPIC_TOOLS_VALIDATE_CONFORM_BIN"
provision "validate-behavioral" "ANTHROPIC_TOOLS_VALIDATE_BEHAVIORAL_BIN"
provision "validate-characterize" "ANTHROPIC_TOOLS_VALIDATE_CHARACTERIZE_BIN"

exit 0
