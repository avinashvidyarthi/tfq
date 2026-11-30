# tfq — jq for Terraform `.tfvars`

`tfq` (Terraform Query) is a lightweight, zero-runtime-dependency CLI that brings `jq`-style filtering, querying, reshaping, and in-place editing to Terraform HCL `.tfvars` files. It's a single static Go binary built for DevOps engineers, SREs, and CI/CD pipelines.

```bash
$ tfq '.region' prod.tfvars
"ap-south-1"

$ tfq -i '.env = "staging"' prod.tfvars   # in-place edit

$ tfq '.cidrs | length' infra.tfvars
3
```

---

## Table of Contents

- [Why tfq](#why-tfq)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [CLI Reference](#cli-reference)
- [Exit Codes](#exit-codes)
- [Query Language](#query-language)
  - [Identity & Accessors](#identity--accessors)
  - [Composition & Generators](#composition--generators)
  - [Constructors](#constructors)
  - [Selection & Conditionals](#selection--conditionals)
  - [Builtins](#builtins)
- [In-Place Editing](#in-place-editing)
- [Multi-File Merging](#multi-file-merging)
- [Output Modes](#output-modes)
- [What tfq Does Not Do](#what-tfq-does-not-do)
- [Development](#development)
- [License](#license)

---

## Why tfq

`.tfvars` files are just data — yet reading, filtering, or transforming them usually means writing throwaway Python, or worse, hand-editing in CI. `tfq` treats them as what they are: a queryable document.

- **Fast startup** (< 15 ms) — no runtime, no JVM, no Python interpreter
- **Single static binary** — `CGO_ENABLED=0`, stripped, cross-platform, under 8 MB
- **jq muscle memory** — core jq syntax, flags, and exit codes carry over
- **HCL-native round-trip** — parse `.tfvars`, emit `.tfvars` back
- **Pipeline-friendly** — JSON output by default, raw strings with `-r`

## Installation

### go install (any platform with a Go toolchain)

```bash
go install github.com/avinashvidyarthi/tfq/cmd/tfq@latest
```

### Homebrew (macOS / Linux)

```bash
brew install avinashvidyarthi/tap/tfq
```

### Scoop (Windows)

```bash
scoop bucket add avinashvidyarthi https://github.com/avinashvidyarthi/scoop-bucket
scoop install tfq
```

### Download a binary

Grab a prebuilt archive + `checksums.txt` from [GitHub Releases](https://github.com/avinashvidyarthi/tfq/releases) for your platform: `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`.

## Quick Start

Given `infra.tfvars`:

```hcl
region  = "ap-south-1"
env     = "prod"
count   = 3
enabled = true

tags = {
  team        = "platform"
  cost_center = "eng-123"
}

cidrs = ["10.0.0.0/16", "10.1.0.0/16"]
```

```bash
# Whole file as JSON
tfq '.' infra.tfvars

# Single value
tfq '.region' infra.tfvars
# "ap-south-1"

# Unquoted string
tfq -r '.region' infra.tfvars
# ap-south-1

# Nested map value
tfq '.tags.team' infra.tfvars
# "platform"

# First list element
tfq '.cidrs[0]' infra.tfvars
# "10.0.0.0/16"

# All CIDRs matching a prefix
tfq '.cidrs | map(select(startswith("10.0")))' infra.tfvars

# Read from stdin
cat infra.tfvars | tfq '.env'
```

## CLI Reference

```
tfq [OPTIONS] <filter> [TFVARS_FILE...]
```

With no file arguments (or `-`), `tfq` reads HCL `.tfvars` from stdin.

| Flag | Long form | Description |
|------|-----------|-------------|
| `-r` | `--raw-output` | Print strings without quotes; non-strings print as JSON |
| `-c` | `--compact-output` | Single-line JSON instead of pretty-printed |
| `-H` | `--hcl` | Output valid HCL `.tfvars` (root output must be an object) |
| `-i` | `--in-place` | Rewrite file(s) in place; implies `--hcl` |
| `-n` | `--null-input` | Run the filter once with `null` as input |
| | `--no-merge` | Evaluate each file independently instead of merging |
| `-e` | `--exit-status` | Exit 4 if last output is `false`/`null`, 5 if no output |
| | `--arg name value` | Bind `$name` as a string |
| | `--argjson name json` | Bind `$name` from a JSON string |
| `-f` | `--from-file FILE` | Read the filter from a file |
| `-v` | `--version` | Print version, commit, build date |
| `-h` | `--help` | Usage help |

## Exit Codes

| Code | Meaning |
|------|---------|
| `0` | Success |
| `1` | I/O error or HCL syntax error in the input file |
| `2` | Invalid flags or filter syntax/parse error |
| `3` | Runtime evaluation error (incl. non-object output with `--hcl`) |
| `4` | `-e` set and last output was `null` or `false` |
| `5` | `-e` set and the filter produced zero outputs |

These match `jq`'s conventions so existing pipeline logic ports directly.

## Query Language

`tfq` parses `.tfvars` into a value tree (`null`, `bool`, `number`, `string`, list, map) and evaluates jq-style filters over it. Truthiness follows jq: only `false` and `null` are falsy.

### Identity & Accessors

```bash
.                     # the root object
.region               # field access
."region-name"        # quoted field name (dashes, dots, etc.)
.tags.team            # chained access
.cidrs[0]             # list index
.cidrs[-1]            # negative index (last element)
.cidrs[1:3]           # slice (lists and strings)
.cidrs[1:]            # open-ended slices
.cidrs[:2]
.[]                   # iterate list elements / map values
.[0]                  # index as a standalone suffix
```

Missing keys yield `null`, mirroring jq.

### Composition & Generators

```bash
.tags | keys                  # pipe: feed left's output into right
.region, .env                # comma: emit both results
..                            # recursive descent (all values in the tree)
[.cidrs[]]                    # collect a stream into a list
```

### Constructors

```bash
[.cidrs[] | select(startswith("10.0"))]     # array construction

{ region: .region, env: .env }              # object construction
{ region, env }                              # shorthand
{ (.key): .value }                          # computed keys
```

### Selection & Conditionals

```bash
.cidrs[] | select(startswith("10.0"))       # keep matching values
.count > 2                                   # comparisons: == != < <= > >=
if .enabled then "on" else "off" end         # conditionals (elif supported)
.env // "fallback"                           # alternative: fallback for null/false
.enabled and .debug                         # boolean: and or not
```

### Builtins

**Types & inspection:**

```bash
type, length, keys, keys_unsorted, values, has(k), in, contains(v), inside
```

**Conversion & strings:**

```bash
tostring, tonumber, tojson, fromjson
split(sep), join(sep), startswith(s), endswith(s)
ltrimstr(s), rtrimstr(s), trim, ascii_downcase, ascii_upcase
sub(s; r), gsub(s; r), test(s), explode, implode
```

**Streams & collections:**

```bash
map(f), map_values(f), first, last, nth(n)
to_entries, from_entries, with_entries(f)
flatten, unique, unique_by(f), group_by(f), sort, sort_by(f)
min, max, min_by(f), max_by(f), add, any, all
range(n), range(m; n), range(m; n; step), reverse, limit(n; f)
```

**Type filters:**

```bash
strings, numbers, booleans, nulls, arrays, objects, values, scalars
```

Example — find every string in the file that looks like a CIDR:

```bash
tfq '[.. | strings | select(contains("/"))]' infra.tfvars
```

**Control & paths:**

```bash
reduce .cidrs[] as $c (0; . + 1)     # reduce
error(msg)                            # raise an eval error (exit 3)
empty                                # emit nothing
del(.deprecated_var)                 # path deletion (see below)
getpath, setpath, delpaths, paths    # explicit path manipulation
```

**Variables:** `--arg`/`--argjson` bind `$name` for use in filters:

```bash
tfq --arg target_env staging '.env == $target_env' infra.tfvars
tfq --argjson threshold 5 '.count > $threshold' infra.tfvars
```

## In-Place Editing

`-i` (or `--in-place`) rewrites the file with the filter's result — like `sed -i` for `.tfvars`. It implies `--hcl` output, decodes the file, applies the filter, and writes the result back **atomically** (temp file + rename, permissions preserved).

```bash
# Delete a variable
tfq -i 'del(.deprecated_var)' prod.tfvars

# Set / add a top-level variable
tfq -i '.env = "staging"' prod.tfvars
tfq -i '. + {debug: true}' prod.tfvars

# Add a key to a nested map
tfq -i '.tags.owner = "alice"' prod.tfvars

# Merge into a nested map
tfq -i '.tags += {owner: "alice", cost_center: "eng-42"}' prod.tfvars

# Append to / remove from a list
tfq -i '.cidrs += ["10.2.0.0/16"]' prod.tfvars
tfq -i '.cidrs -= ["10.1.0.0/16"]' prod.tfvars

# Replace a list element
tfq -i '.cidrs[0] = "192.168.0.0/16"' prod.tfvars

# Update every value in a map
tfq -i '.tags |= map_values(ascii_upcase)' prod.tfvars
```

**Rules:**

- The filter must produce exactly **one** output, and it must be an **object** (exit 3 otherwise)
- With **multiple files**, `--no-merge` is required — each file is transformed independently:

  ```bash
  tfq -i --no-merge '.debug = false' a.tfvars b.tfvars
  ```

**Known limitation:** comments and original key ordering/alignment are not preserved on round-trip (comment preservation is deliberately deferred; see [What tfq Does Not Do](#what-tfq-does-not-do)). Keep your `.tfvars` in version control.

## Multi-File Merging

Passing several files merges them left-to-right, with later files overriding earlier top-level keys — the same precedence Terraform uses for `-var-file`:

```bash
tfq '.vpc_cidr' common.tfvars prod.tfvars
```

Pass `--no-merge` to run the filter against each file independently (one JSON document emitted per file):

```bash
tfq -c '.region' --no-merge common.tfvars prod.tfvars
# "us-east-1"
# "ap-south-1"
```

## Output Modes

```bash
# Pretty JSON (default)
tfq '.' infra.tfvars

# Compact
tfq -c '.tags' infra.tfvars
# {"cost_center":"eng-123","team":"platform"}

# Raw strings (great for shell scripting)
tfq -r '.region' infra.tfvars
REGION=$(tfq -r '.region' prod.tfvars)

# HCL back out
tfq -H '. + {owner: "platform-team"}' infra.tfvars
# region = "ap-south-1"
# ...
# owner = "platform-team"
```

Combine with jq-style patterns for pipelines:

```bash
# Fail CI if prod count exceeds a limit
tfq -e --argjson max 5 '.count <= $max' prod.tfvars || exit 1

# Extract all tag keys
tfq -r '.tags | keys[]' infra.tfvars

# Extract all tag values as a list
tfq -r '.tags | to_entries[] | .value' infra.tfvars
```

## What tfq Does Not Do

- **Full Terraform evaluation** — no resource blocks, provider functions (`cidrsubnet`, `file`, `templatefile`), interpolation, `for` expressions, or remote state. `tfq` operates purely on `.tfvars` data.
- **Complete jq parity** — no regex support in `test`/`sub`/`gsub` (plain substring matching), no user-defined functions (`def`), no `input`/`inputs`, no arbitrary-precision math.
- **Comment/alignment preservation** when re-serializing to HCL.
- **Interactive browsing** — no TUI.

## Development

```bash
git clone https://github.com/avinashvidyarthi/tfq
cd tfq

go build ./...         # compile all packages
go vet ./...           # lint
go test ./...          # run tests

# Build a release binary for your platform
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w \
  -X main.version=dev" -o tfq ./cmd/tfq
```

Package layout:

```
cmd/tfq/            entrypoint: flags, I/O, exit codes
internal/value/     core value model (null/bool/number/string/list/map)
internal/hcldecode/  HCL .tfvars → value tree, multi-file merge
internal/query/      lexer + Pratt parser + AST for the filter language
internal/eval/       stream-based evaluator and builtins
internal/encode/     pretty/compact JSON, raw, and HCL encoders
```

Releases are cut by tagging `vX.Y.Z` — GoReleaser builds the 6-platform matrix, `checksums.txt`, and pushes Homebrew tap / Scoop bucket / `.deb` / `.rpm` updates automatically.

## License

MIT
