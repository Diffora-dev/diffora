#!/usr/bin/env bash
# Checks that a release archive unpacks to a binary that runs and can read code
# with tree-sitter. Usage: packaging/smoke.sh dist/diffora-<os>-<arch>.tar.gz
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -xzf "$1" -C "$work"
bin="$work/diffora"

repo="$work/repo"
mkdir -p "$repo/.diffora" "$repo/web" "$repo/emails"
cat > "$repo/.diffora/stations.yaml" <<'YAML'
stations:
  - {id: web,    name: Web,    files: ["web/**"]}
  - {id: emails, name: Emails, files: ["emails/**"]}
edges:
  - {from: web, to: emails, label: sends receipt}
YAML
echo 'export function send() {}' > "$repo/emails/send.ts"
printf 'import { send } from "../emails/send";\nsend();\n' > "$repo/web/page.ts"
git -C "$repo" init -q
git -C "$repo" add -A
git -C "$repo" -c user.name=smoke -c user.email=smoke@example.com commit -qm smoke

"$bin" check -C "$repo"
out=$("$bin" scan -C "$repo")
echo "$out"
grep -q 'web -> emails' <<<"$out"
