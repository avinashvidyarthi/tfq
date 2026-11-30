# Contributing to tfq

Thanks for your interest in contributing!

## Development setup

```bash
git clone https://github.com/avinashvidyarthi/tfq
cd tfq
go build ./...
go vet ./...
go test ./...
```

## Branch naming

- Feature branches: `feat/<short-description>`
- Bug fixes: `fix/<short-description>`
- Docs: `docs/<short-description>`

## Commits

This project uses [Conventional Commits](https://www.conventionalcommits.org/):

```
feat: add string interpolation
fix: parser panics on nested slices
docs: expand builtin reference
```

## Pull requests

1. Fork/clone, create a branch off `main`
2. Make your change, add tests if applicable
3. Ensure `go vet ./...` and `go test ./...` pass
4. Open a PR — CI runs build, vet, test, and a GoReleaser config check

## Architecture notes

- `internal/value/` — the core value model; keep it dependency-free
- `internal/hcldecode/` — HCL input; only place that touches `hashicorp/hcl/v2`
- `internal/query/` — lexer/parser/AST; no evaluation logic here
- `internal/eval/` — evaluator and builtins
- `internal/encode/` — output formatters

Keep external dependencies minimal — this project is deliberately lightweight (see `specs/01-product-spec.md`). Any new dependency needs a strong justification.

## Releasing (maintainers)

```bash
git tag vX.Y.Z && git push origin vX.Y.Z
```

Tagging triggers the Release workflow: GoReleaser builds the 6-platform matrix, uploads archives + `checksums.txt`, and updates the Homebrew tap and Scoop bucket.
