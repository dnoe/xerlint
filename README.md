# `xerlint`

Zero-dependency Go library, CLI, golden conformance suite, and stdio MCP server for **Primavera P6 `.xer`** and **MS Project MSPDI `.xml`** construction schedules.

Zero third-party dependencies. Zero `float32`/`float64` arithmetic anywhere in non-test Go code (enforced by `nofloat_test.go`).

**[xerhook.dev](https://xerhook.dev)** (Live DCMA 14-Point & Diff Workbench) · **[Protocol Docs](https://xerhook.dev/docs)** · **[LLMs.txt](https://xerhook.dev/llms.txt)**

## Installation

```bash
brew install dnoe/tap/xerlint
# or
go install github.com/dnoe/xerlint/cmd/xerlint@latest
go install github.com/dnoe/xerlint/cmd/xerconform@latest
```

## Subcommands (`xerlint`)

```bash
# Structural, FK, cycle, POBS bloat, CP1252 encoding & XML DTD validation
xerlint check --json schedule.xer

# Full pure-int64 DCMA 14-Point Assessment + CPM Critical Path Test
xerlint dcma --json schedule.xer

# Strip %T POBS bloat & repair Windows-1252 mojibake cleanly
xerlint clean -o clean.xer bloated.xer

# Deterministically anonymize project/WBS/task/resource names & optionally zero costs
# while keeping all IDs, logic, calendars, durations & DCMA scores 100% invariant
xerlint redact --salt "project-x" --scrub-costs -o anonymized.xer schedule.xer

# Offline P6 table, constraint, task type & DCMA metric encyclopedia
xerlint explain CS_MSO

# Start JSON-RPC 2.0 stdio MCP server for AI agents
xerlint mcp
```

## Offline CLI vs. Hosted Service (`xerhook.dev`)

| Capability | `xerlint` (MIT OSS) | `xerhook.dev` (Hosted API) |
| :--- | :--- | :--- |
| `.xer` & MSPDI `.xml` framing, FK & cycle check | Free offline | Included |
| `%T POBS` bloat scrubber & CP1252 repair | Free offline | Included |
| Pure-`int64` DCMA 14-Point assessment | Free offline | Included + USACE / DOT / Owner profiles |
| Schedule-safe anonymizer (`redact`) | Free offline | — |
| Canonical `xerhook.schedule/v1` Domain JSON | — | `POST /v1/parse` |
| Baseline-vs-Update Schedule Diff (`xerhook.diff/v1`) | — | `POST /v1/diff` |
| `.xer` ↔ MSPDI `.xml` ↔ JSON conversion | — | `POST /v1/convert` & `/v1/generate` |
| Zero-disk `@in.xerhook.dev` email-to-webhook intake | — | Included (`$0` sandbox, `$59/mo` Pro) |

## License

MIT — see [LICENSE](LICENSE).

## GitHub Action

Validate Primavera P6 `.xer` and MS Project MSPDI `.xml` schedules (or run DCMA 14-point audits) offline in CI:

```yaml
- uses: dnoe/xerlint@main
  with:
    files: "schedules/*.xer"
    command: check
```
