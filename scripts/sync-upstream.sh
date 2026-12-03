#!/usr/bin/env bash
#
# Copies the original Medusa JavaScript packages (admin, design-system, js-sdk,
# types, eslint-plugin) and the root JavaScript workspace files from an upstream
# checkout into this repository, 1:1.
#
# Usage:
#   scripts/sync-upstream.sh [--include-enterprise] [UPSTREAM_DIR]
#
# UPSTREAM_DIR defaults to reference/medusa and must be checked out at the tag
# recorded in UPSTREAM_VERSION.
#
# Paths listed in the upstream ENTERPRISE-LICENSE.md are Medusa Enterprise
# Edition materials and are NOT copied unless --include-enterprise is passed.
# Only pass it if you hold a commercial agreement with MedusaJS, Inc.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INCLUDE_ENTERPRISE=0
UPSTREAM=""

for arg in "$@"; do
  case "$arg" in
    --include-enterprise) INCLUDE_ENTERPRISE=1 ;;
    -h|--help) sed -n '2,15p' "$0"; exit 0 ;;
    *) UPSTREAM="$arg" ;;
  esac
done

UPSTREAM="${UPSTREAM:-$ROOT/reference/medusa}"
UPSTREAM="$(cd "$UPSTREAM" && pwd)"
EXPECTED_VERSION="$(tr -d '[:space:]' < "$ROOT/UPSTREAM_VERSION")"

actual_version="$(git -C "$UPSTREAM" describe --tags --exact-match 2>/dev/null || true)"
if [[ "$actual_version" != "$EXPECTED_VERSION" ]]; then
  echo "error: $UPSTREAM is at '${actual_version:-unknown}', expected $EXPECTED_VERSION" >&2
  exit 1
fi

# Packages kept as original JavaScript. @medusajs/types is the TypeScript
# contract of the HTTP API; the dashboard imports its sources directly.
FRONTEND_PATHS=(
  packages/admin/admin-bundler
  packages/admin/admin-sdk
  packages/admin/admin-shared
  packages/admin/admin-vite-plugin
  packages/admin/dashboard
  packages/design-system/icons
  packages/design-system/toolbox
  packages/design-system/ui
  packages/design-system/ui-preset
  packages/core/js-sdk
  packages/core/types
  packages/eslint-plugin
  packages/plugins/draft-order
  packages/plugins/loyalty
)

# Root files of the JavaScript workspace. turbo.json is maintained here: the
# upstream one depends on the JavaScript @medusajs/medusa package, which is Go
# in this repository.
ROOT_FILES=(
  package.json
  yarn.lock
  .yarnrc.yml
  .yarn/releases
  .yarn/patches
  _tsconfig.base.json
  .nvmrc
  .prettierrc
  .prettierignore
  eslint.config.mjs
  eslint.medusa.mjs
  .syncpackrc.json
)
if [[ "$INCLUDE_ENTERPRISE" -eq 1 ]]; then
  ROOT_FILES+=(ENTERPRISE-LICENSE.md)
fi

# Go files placed next to the original sources are never touched.
EXCLUDES=(--filter 'P *.go' --exclude node_modules --exclude dist --exclude .turbo --exclude .medusa --exclude '*.tsbuildinfo')

if [[ "$INCLUDE_ENTERPRISE" -eq 0 ]]; then
  # "- `path`" bullet lines of ENTERPRISE-LICENSE.md.
  while IFS= read -r ee_path; do
    for fp in "${FRONTEND_PATHS[@]}"; do
      if [[ "$ee_path" == "$fp/"* ]]; then
        rel="${ee_path#"$fp"}"
        EXCLUDES+=(--exclude "${rel%/}")
      fi
    done
  done < <(sed -n 's/^- `\(.*\)`$/\1/p' "$UPSTREAM/ENTERPRISE-LICENSE.md")
fi

for fp in "${FRONTEND_PATHS[@]}"; do
  mkdir -p "$ROOT/$fp"
  rsync -a --delete "${EXCLUDES[@]}" "$UPSTREAM/$fp/" "$ROOT/$fp/"
done

# Audit module material (Medusa Enterprise Edition) that lives inside the MIT
# packages: removed after every sync, together with the lines that reference it.
PRUNE_PATHS=(
  packages/core/types/src/audit
  packages/core/types/src/http/audit-log
  packages/core/js-sdk/src/admin/audit-log.ts
  packages/admin/dashboard/src/routes/audit-logs
  packages/admin/dashboard/src/hooks/api/audit-logs.tsx
)
PRUNE_LINES=(
  'packages/core/types/src/index.ts|^export \* from "\./audit"$'
  'packages/core/types/src/bundles.ts|^export \* as AuditTypes from "\./audit"$'
  'packages/core/types/src/http/index.ts|^export \* from "\./audit-log"$'
  'packages/core/js-sdk/src/admin/index.ts|^import \{ AuditLog \} from "\./audit-log\.js"$'
  'packages/core/js-sdk/src/admin/index.ts|^    this\.auditLog = new AuditLog\(client\)$'
  'packages/admin/dashboard/src/hooks/api/index.ts|^export \* from "\./audit-logs"$'
  'packages/admin/dashboard/src/dashboard-app/routes/get-route.map.tsx|^import \{ auditModuleLoader \} from "\.\./\.\./routes/audit-logs/common/audit-module-loader"$'
)
for p in "${PRUNE_PATHS[@]}"; do rm -rf "${ROOT:?}/$p"; done
for entry in "${PRUNE_LINES[@]}"; do
  f="$ROOT/${entry%%|*}"
  tmp="$(mktemp)"
  grep -vE "${entry#*|}" "$f" > "$tmp" || true
  mv "$tmp" "$f"
done
# The auditLog property declaration (doc comment + field) in the JS SDK client.
python3 - "$ROOT/packages/core/js-sdk/src/admin/index.ts" <<'PY'
import re, sys
path = sys.argv[1]
s = open(path).read()
s = re.sub(r"  /\*\*\n   \* @tags audit\n(?:   \* @since [^\n]*\n)?   \*/\n  public auditLog: AuditLog\n", "", s)
if "auditLog" in s or "AuditLog" in s:
    sys.exit("sync-upstream: could not prune the auditLog property of the JS SDK client")
open(path, "w").write(s)
PY
# The audit log routes of the dashboard settings (their pages are pruned above; the settings
# menu entry stays, it only shows when the audit module is installed, which MedusaGo never is).
python3 - "$ROOT/packages/admin/dashboard/src/dashboard-app/routes/get-route.map.tsx" <<'PY'
import re, sys
path = sys.argv[1]
s = open(path).read()
s, n = re.subn(r'\n( +)\{\n\1  path: "audit-logs",\n.*?\n\1\},', "", s, count=1, flags=re.S)
if n != 1 and "audit-logs" in s:
    sys.exit("sync-upstream: could not prune the audit-logs route of the dashboard")
open(path, "w").write(s)
PY

for rf in "${ROOT_FILES[@]}"; do
  if [[ -d "$UPSTREAM/$rf" ]]; then
    mkdir -p "$ROOT/$rf"
    rsync -a --delete "$UPSTREAM/$rf/" "$ROOT/$rf/"
  else
    mkdir -p "$(dirname "$ROOT/$rf")"
    cp "$UPSTREAM/$rf" "$ROOT/$rf"
  fi
done

# Optional local scrub patterns (one extended regex per line, not committed):
# copied files whose name matches are removed, matching lines are removed from
# copied Markdown files, and the sync fails if any copied file still matches.
SCRUB_FILE="$ROOT/.git/info/sync-scrub"
if [[ -s "$SCRUB_FILE" ]]; then
  while IFS= read -r -d '' f; do
    if basename "$f" | grep -qiEf "$SCRUB_FILE"; then
      rm -f "$f"
    fi
  done < <(find "${FRONTEND_PATHS[@]/#/$ROOT/}" -type f -print0)

  while IFS= read -r -d '' md; do
    if grep -qiEf "$SCRUB_FILE" "$md"; then
      tmp="$(mktemp)"
      grep -viEf "$SCRUB_FILE" "$md" > "$tmp" || true
      mv "$tmp" "$md"
    fi
  done < <(find "${FRONTEND_PATHS[@]/#/$ROOT/}" -name '*.md' -print0)

  leftovers="$(grep -rliEf "$SCRUB_FILE" "${FRONTEND_PATHS[@]/#/$ROOT/}" || true)"
  if [[ -n "$leftovers" ]]; then
    echo "error: copied files still match scrub patterns:" >&2
    echo "$leftovers" >&2
    exit 1
  fi
fi

echo "synced ${#FRONTEND_PATHS[@]} frontend packages from $EXPECTED_VERSION (enterprise: $([[ $INCLUDE_ENTERPRISE -eq 1 ]] && echo included || echo excluded))"
