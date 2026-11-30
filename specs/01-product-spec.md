# Product Specification: tfq

## 1. Vision & Positioning
`tfq` (Terraform Query) is a lightweight, zero-runtime-dependency command-line processor for **Terraform HCL `.tfvars` files** written in Go. It brings `jq`-style filtering, querying, reshaping, and JSON/HCL output conversion to Terraform variable definitions (`.tfvars`) for DevOps engineers, SREs, and CI/CD pipelines.

## 2. Goals (v1)
- **Lightweight:** Keep external Go dependencies minimal (only `github.com/hashicorp/hcl/v2` and `github.com/zclconf/go-cty` if needed, or a lean pure-Go HCL2 parser) and strip debug symbols (`-s -w`) with `CGO_ENABLED=0` for small, static binaries.
- **Native `.tfvars` Support:** Parse valid HCL2 `.tfvars` syntax (top-level `key = value` attributes, strings, heredocs, numbers, booleans, `null`, lists/tuples `[...]`, maps/objects `{...}`, and `#` / `//` / `/* */` comments) into a queryable data model.
- **Flexible Output Modes:** Emit results as JSON (pretty or compact), raw unquoted strings (`-r`), or valid HCL `.tfvars` snippets (`--hcl` / `-H`) for downstream Terraform runs or pipeline scripts.
- **Ergonomic CLI:** Match core `jq` flags and exit codes so existing shell scripts and CI pipelines feel natural.
- **Automated Multi-Manager Releases:** Publish signed checksums and prebuilt cross-platform binaries automatically on semver tags.

## 3. Non-Goals (v1)
- Evaluating full Terraform resource/module blocks, remote state, or dynamic provider functions (`cidrsubnet`, `file`, `templatefile`, etc.).
- 100% feature parity with every `jq` builtin in v1.
- Complex interactive TUI browsers.

## 4. Success Metrics
- Static binary size target: < 8 MB (compressed archive < 3.5 MB) for `linux/amd64` and `darwin/arm64`.
- Fast startup (< 15 ms) for extracting variables in CI/CD pipelines (e.g., GitHub Actions, GitLab CI).
- Installable via `go install`, Homebrew tap, Scoop, and `npx`/`npm` without manual binary hunting.
