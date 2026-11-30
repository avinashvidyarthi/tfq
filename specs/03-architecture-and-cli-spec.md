# CLI & Architecture Specification

## 1. CLI Invocation & Flags
Usage:
  tfq [OPTIONS] <filter> [TFVARS_FILE...]

Supported v1 Flags:
- `-r`, `--raw-output`: Output strings without surrounding quotes; non-strings print as JSON (or HCL if `-H` is set).
- `-c`, `--compact-output`: Compact single-line JSON instead of pretty-printed output.
- `-H`, `--hcl`: Format output as valid HCL `.tfvars` syntax (requires top-level object/map output; errors with exit code `3` if root output is not a map/object).
- `-n`, `--null-input`: Do not read input; run `<filter>` once with `null` as input.
- `--no-merge`: Evaluate each `.tfvars` file independently instead of merging top-level variables across files.
- `-e`, `--exit-status`: Set exit code based on last output value (`4` if `false` or `null`, `5` if no outputs emitted, `0` otherwise).
- `--arg name value`: Bind string variable `$name` to `value`.
- `--argjson name json`: Parse `json` and bind variable `$name`.
- `-f`, `--from-file`: Read filter expression from a file rather than CLI argument.
- `-v`, `--version`: Print version, commit, and build date, then exit `0`.
- `-h`, `--help`: Print usage help and exit `0`.

## 2. Exit Codes
- `0`: Success (subject to `-e` rules).
- `1`: System/I/O error (unreadable `.tfvars` file, write error) or HCL syntax error in input `.tfvars`.
- `2`: Invalid CLI flags or query filter syntax/parse error.
- `3`: Runtime evaluation error (`error(...)`, invalid type operation, non-object output with `--hcl`).
- `4`: `--exit-status` set and last output was `null` or `false`.
- `5`: `--exit-status` set and filter produced zero outputs.

## 3. Execution Pipeline
1. **Flag & Input Resolution:** Parse flags, variables (`$var`), and filter string/file. Determine input stream (`os.Stdin` when no files given or `-` is passed; otherwise read `.tfvars` files in order).
2. **HCL `.tfvars` Decode:**
   - Parse HCL2 body attributes (`hclsyntax.ParseConfig` or custom lightweight HCL `.tfvars` lexer/parser) into Go values (`nil`, `bool`, `float64`/`int64`, `string`, `[]any`, `map[string]any`).
   - If multiple files are passed (and `--no-merge` is not set), shallow-merge top-level variable keys left-to-right to mirror Terraform CLI `-var-file` override behavior.
3. **Query Lex & Parse:** Convert filter text into tokens and an immutable AST. Fail fast with exit code `2` with line/column diagnostics on syntax error.
4. **Evaluate:** Execute AST nodes over the decoded `.tfvars` root map, supporting multi-output streams (`,`, `.[]`, `select`, etc.).
5. **Encode & Write:** Format outputs as pretty JSON (default), compact JSON (`-c`), raw strings (`-r`), or HCL `.tfvars` (`-H`) to `os.Stdout` via `bufio.Writer`.
