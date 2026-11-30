# HCL `.tfvars` & Query Feature Matrix

`tfq` parses HCL `.tfvars` files into an internal value tree (`null`, `bool`, `number`, `string`, `list/tuple`, `map/object`) and evaluates `jq`-style filter expressions over them.

## 1. HCL `.tfvars` Input Support (v1)
- **Top-Level Attributes:** `region = "ap-south-1"` treated as root object keys (`.region`).
- **Primitive Types:** Strings (quoted & heredocs `<<EOF`), numbers (integers & floats), booleans (`true`, `false`), `null`.
- **Collection Types:** Lists/tuples (`["a", "b"]`) and maps/objects (`{ env = "prod", count = 2 }` with `=` or `:` separators and optional trailing commas).
- **Comments:** Line comments (`#`, `//`) and block comments (`/* ... */`) ignored cleanly during parsing (with line/column tracking for errors).
- **Multiple `.tfvars` Files:** Merging/overriding across multiple input files (`tfq '.vpc_cidr' common.tfvars prod.tfvars`), matching Terraform's variable precedence (later files override earlier top-level keys) unless `--no-merge` is passed.

## 2. Query Language v1 Core (Must Have)
- **Identity & Accessors:**
  - `.` (root `.tfvars` map)
  - `.foo`, `.foo.bar`, `."foo-bar"` (attribute/map lookup; missing key yields `null`)
  - `.[0]`, `.[-1]` (list/tuple indexing, including negative indices)
  - `.[1:3]`, `.[1:]`, `.[:2]` (list & string slicing)
  - `.[]` (iterate list elements or map/object values)
- **Composition & Generators:**
  - `|` (pipe output of left filter into right filter)
  - `,` (comma generator—emit multiple outputs sequentially)
  - `..` (recursive descent with recursion depth guard)
- **Constructors:**
  - `[ expr ]` (collect stream outputs into a list)
  - `{ a: .x, (.k): .v }` (object construction with literal, shorthand, and computed keys)
- **Selection, Booleans & Conditionals:**
  - `select(cond)` (emit input only when `cond` is truthy; only `false` and `null` are falsy)
  - `==`, `!=`, `<`, `<=`, `>`, `>=`, `and`, `or`, `not`
  - `if COND then A elif COND2 then B else C end`
  - `//` (alternative operator: fallback when left evaluates to `false` or `null`)
- **Core Builtins:**
  - `keys`, `length`, `type`, `has(k)`, `in`
  - `map(f)`, `first`, `last`, `nth(n)`
  - `tostring`, `tonumber`, `split(sep)`, `join(sep)`, `startswith(s)`, `endswith(s)`, `contains(v)`
  - `to_entries`, `from_entries`, `with_entries(f)` (essential for inspecting/filtering `.tfvars` maps)
  - `empty`, `null`, `true`, `false`, `error(msg)`

## 3. v1.1 High-Value Additions
- **In-Place `.tfvars` Mutation / Filtering:** `del(.deprecated_var)` or `.env |= "staging"` combined with `--hcl` output to generate modified `.tfvars` files.
- `group_by(f)`, `sort_by(f)`, `unique`, `unique_by(f)`, `flatten`, `min`, `max`, `add`.
- Support for `.tfvars.json` files seamlessly alongside HCL `.tfvars`.

## 4. Deliberately Deferred (Keep v1 Lightweight)
- Full Terraform HCL expressions requiring evaluation context (resource references `aws_vpc.main.id`, interpolation functions, `for` expressions, dynamic blocks).
- Arbitrary-precision decimal/bignum math parity.
- Comment preservation when re-serializing back to HCL `--hcl`.
