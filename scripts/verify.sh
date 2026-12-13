#!/usr/bin/env bash
# The checks a change must pass before it merges. CI, foreman and people all run
# this one script, so a new check goes here and nowhere else.
#
#   scripts/verify.sh              run the go, web and template checks
#   scripts/verify.sh go web       run only the named groups
#
# Groups: go, web, template, docker. CI runs each group as its own job. docker
# needs Docker and port 8080 free, so it runs only when named.
set -euo pipefail

cd "$(dirname "$0")/.."

step() { printf '\n==> %s\n' "$*"; }

check_go() {
	step "go vet"
	go vet ./...
	step "go test"
	go test ./...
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

check_docker() {
	step "docker: build the image and start it with docker compose"
	# Stand-in credentials: the smoke test never reaches GitHub or an LLM. Only
	# the subscription token, so -backend auto must pick Claude Code.
	export GH_TOKEN=smoke CLAUDE_CODE_OAUTH_TOKEN=smoke
	unset ANTHROPIC_API_KEY
	trap 'docker compose -p diffora-smoke down -v' EXIT
	docker compose -p diffora-smoke up -d --build
	step "docker: GET / at localhost:8080 answers 200"
	local code=000
	for _ in $(seq 30); do
		code=$(curl -s -o /dev/null -w '%{http_code}' http://localhost:8080/) && break
		sleep 1
	done
	[ "$code" = 200 ] || { echo "GET /: got $code, want 200" >&2; docker compose -p diffora-smoke logs; return 1; }
	step "docker: a foreign Host is refused"
	code=$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: evil.test:8080' http://localhost:8080/)
	[ "$code" = 421 ] || { echo "foreign Host: got $code, want 421" >&2; return 1; }
	step "docker: Claude Code runs and serve uses it"
	docker compose -p diffora-smoke exec -T diffora claude --version
	docker compose -p diffora-smoke logs | grep -q 'backend="claude CLI"' ||
		{ echo "serve did not pick Claude Code" >&2; docker compose -p diffora-smoke logs; return 1; }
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
	docker) check_docker ;;
	*)
		echo "verify.sh: unknown group '$g' (expected go, web, template or docker)" >&2
		exit 2
		;;
	esac
done

step "verify: all passed (${groups[*]})"
