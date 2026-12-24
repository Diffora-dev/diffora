#!/usr/bin/env bash
# The checks a change must pass before it merges. CI, foreman and people all run
# this one script, so a new check goes here and nowhere else.
#
#   scripts/verify.sh              run every check
#   scripts/verify.sh go web       run only the named groups
#
# Groups: go, web, template. CI runs each group as its own job.
set -euo pipefail

cd "$(dirname "$0")/.."

step() { printf '\n==> %s\n' "$*"; }

check_go() {
	step "go vet"
	go vet ./...
	step "go test"
	go test ./...
	step "diffora check (.diffora/stations.yaml)"
	go run ./cmd/diffora check
	# The build without tree-sitter (no cgo) must keep working too.
	step "go vet (notreesitter)"
	go vet -tags notreesitter ./...
	step "go build (notreesitter)"
	go build -tags notreesitter ./...
	step "go test (notreesitter)"
	go test -tags notreesitter ./...
}

check_web() {
	step "web: npm ci"
	(cd web && npm ci)
	step "web: typecheck"
	(cd web && npm run typecheck)
	step "web: test"
	(cd web && npm test)
}

check_template() {
	step "template: web/page/template.html matches web/dist/template.html"
	if ! cmp web/page/template.html web/dist/template.html; then
		echo "The two template.html copies differ. Run 'npm run build' in web/ and commit both." >&2
		return 1
	fi
}

groups=("$@")
if [ ${#groups[@]} -eq 0 ]; then
	groups=(go web template)
fi

for g in "${groups[@]}"; do
	case "$g" in
	go) check_go ;;
	web) check_web ;;
	template) check_template ;;
	*)
		echo "verify.sh: unknown group '$g' (expected go, web or template)" >&2
		exit 2
		;;
	esac
done

step "verify: all passed (${groups[*]})"
