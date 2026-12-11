# pieter-lazzaro/webrpc fork

Upstream [webrpc/webrpc](https://github.com/webrpc/webrpc) plus a few RIDL
features that dataflex's schema relies on. Keep this fork small: everything it
adds lives in `fork_*` files, with one-line hooks (marked `// fork:`) in
upstream files, so syncing with upstream conflicts as little as possible.

## Features

| Feature | Example | Code |
|---|---|---|
| Empty-string enum values | `- Undefined = ""` | `schema/ridl/fork_parser.go`, `schema/type.go` |
| One enum declared across several files; values merge into one type | `enum DocType: string` in many files | `schema/ridl/fork_enums.go` |
| Struct-level meta | `struct User` then `+ ts.form = true` before the fields | `schema/ridl/fork_parser.go` |
| Services imported through several files appear once | diamond imports of a file with a `service` | `schema/ridl/ridl.go` |
| `typeName` template function | `{{ typeName (listElemType .Type) }}` | `gen/funcmap.go` |

Rules for enums declared more than once: every declaration must use the same
type, a value declared twice must have the same value, and integer enums must
give every value explicitly. Errors name the files involved, relative to the
root schema's folder, e.g. `value Stock is "stock" in stock.ridl but "stk" in
batches.ridl`. File paths are tracked only while parsing and never reach the
schema JSON, so the schema hash does not depend on where the files live.

Tests: `schema/ridl/fork_features_test.go` and `gen/fork_funcmap_test.go`.
Two upstream tests that expect repeated enum declarations to fail are skipped
in `schema/ridl/ridl_test.go`.

## Syncing with upstream

```bash
git fetch upstream
git merge upstream/master   # resolve conflicts at the `// fork:` hooks
go test ./...
```

Then regenerate dataflex with the new build and check that only the schema
hash and header change.
