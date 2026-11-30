# Packaging & Package Manager Specification

## 1. Binary Build Standards
- Build with `CGO_ENABLED=0` and `-ldflags="-s -w -X main.version={{.Version}} -X main.commit={{.Commit}} -X main.date={{.Date}}"`.
- Target matrix:
  - `GOOS=darwin`, `GOARCH=arm64` & `amd64`
  - `GOOS=linux`, `GOARCH=arm64` & `amd64`
  - `GOOS=windows`, `GOARCH=arm64` & `amd64` (`.exe`)
- Publish `checksums.txt` (SHA-256) alongside release archives on GitHub Releases.

## 2. Package Manager Channels

### A. Go Native (`go install`)
- Module path: `github.com/<owner>/tfq` with entrypoint at `./cmd/tfq`.
- Users install with: `go install github.com/<owner>/tfq/cmd/tfq@v0.1.0`.
- Tag releases with `vX.Y.Z` so the Go module proxy caches versions cleanly.

### B. Homebrew (Custom Tap First, Core Formula Later)
- Create a tap repo: `github.com/<owner>/homebrew-tap` containing `Formula/tfq.rb`.
- Automate formula updates on every tag using **GoReleaser** (`brews` section).
- Users install with: `brew install <owner>/tap/tfq`.

### C. Scoop (Windows)
- Create a bucket repo: `github.com/<owner>/scoop-bucket` with `bucket/tfq.json`.
- Automate manifest updates via GoReleaser (`scoops` section).
- Users install with: `scoop bucket add <owner> <url> && scoop install tfq`.

### D. npm / npx Wrapper Package (Optional)
- Publish a tiny scoped npm package (for example `@<scope>/tfq`) with a `postinstall` script that downloads the matching GitHub Release binary for `process.platform` + `process.arch` and exposes the `tfq` `bin` entry.

### E. Linux Packages (.deb / .rpm / AUR)
- Generate `.deb` and `.rpm` artifacts via GoReleaser (`nfpms` section) attached to GitHub Releases.
- Maintain a `tfq-bin` PKGBUILD in the AUR for Arch Linux users.

## 3. Release Automation Workflow
- Trigger a GitHub Actions workflow on `v*` tag push.
- Run `go test ./...` and `go vet ./...` first.
- Run `goreleaser release --clean` with `GITHUB_TOKEN` (and tap/bucket deploy tokens) to build archives, generate checksums, create the GitHub Release, and push package manager updates.
