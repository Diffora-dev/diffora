<!--
The title appears as is in the release notes, so write it for a user.
Fixing a security problem? Stop and report it privately first (SECURITY.md).
-->

## What and why

<!-- What changes for a user, and the issue it closes (Closes #123). -->

## How it was checked

<!-- Commands run and what you saw. Add a screenshot for page changes. -->

## Checklist

- [ ] `gofmt`, `go vet ./...` and `go test ./...` pass
- [ ] `web/` changed: `npm run typecheck`, `npm test` and `node build.mjs` run, generated files committed
- [ ] Command line or station file format changed: no breaking change, or it was agreed in an issue and noted in `CHANGELOG.md`
- [ ] New language: followed the steps in `CONTRIBUTING.md`
- [ ] Docs updated if behaviour changed
