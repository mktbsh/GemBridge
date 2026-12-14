# Go migration preview: read-only MCP

This preview is a separate local stdio server. It does not use Python or start an HTTP listener. Keep the Python gateway for existing deployments and cloud web clients.

## Verify a checkout

Run the same command locally, in an agent workspace, or on a CI runner from the repository root:

```bash
bash scripts/check-go.sh
```

- Use Bash 3.2+ (Git Bash on Windows) and Go. Install the exact Go release in [`.go-version`](../.go-version) to avoid an extra toolchain download. A cold cache needs network access to fetch Go modules and, if needed, the selected toolchain. Allow writes to the Go caches and temporary directory, and permit local subprocesses.
- The script checks formatting, module metadata and checksums, and `go vet`. Its uncached test suite runs `TestStdio` against a helper process. It then builds a temporary binary and reruns `TestStdio` against **that binary**, checking `list`, `read`, and `search` in a disposable fixture. No live project, OAuth credentials, Python installation, public URL, or tunnel is required.
- [Go CI](../.github/workflows/go-readonly.yml) covers Linux, macOS, and Windows. To include Linux's race check locally, run `bash scripts/check-go.sh --race` with cgo enabled and a working C compiler. A default run does not establish race-test coverage.
- Record the commit (`git rev-parse HEAD`), any uncommitted changes, the command and exit code, and the logged Go version, OS, architecture, Go build ID (when built), and `[FAIL]` or `[SKIP]` stages. A zero exit code means the requested checks passed. On failure, later stages may not have run; repeat the full command after fixing the reported step.

For faster iteration, use `go test -count=1 ./internal/roworkspace` for filesystem behavior or `go test -count=1 -run '^TestStdio$' ./cmd/gembridge-ro` for the helper-based stdio contract with no test overrides set. Neither replaces testing the built binary.

The [Python gateway workflow](../.github/workflows/ci.yml) remains separate. A successful Go check does not verify the Python gateway or a remote cloud integration.

## Build and connect

From the repository root, with the Go version declared in `go.mod` or newer:

```bash
go build -trimpath -o ./bin/gembridge-ro ./cmd/gembridge-ro
```

On Windows, name the binary `gembridge-ro.exe`. Configure a local MCP client to launch the binary over stdio, substituting real absolute paths:

```json
{
  "mcpServers": {
    "gembridge-ro": {
      "command": "/absolute/path/to/gembridge-ro",
      "args": ["--workspace", "/absolute/path/to/one/trusted/checkout"]
    }
  }
}
```

Use one trusted Git checkout or worktree. The server exposes three tools:

| Tool | Input | Output |
| --- | --- | --- |
| `list` | Optional workspace-relative directory; defaults to `.` | Immediate visible entries |
| `read` | Workspace-relative file path | Bounded UTF-8 text |
| `search` | Case-sensitive literal query | Bounded path, line number, and text matches |

Use forward slashes in tool paths, including on Windows. Hidden paths and common sensitive filenames are excluded. Recognized secret patterns also cause a file to be omitted from read and search. This is not a complete secret scanner: an ordinary source file can still contain credentials or other confidential data. Give access only to a trusted client and a workspace whose readable contents may be sent to that client's model provider. It is not an OS sandbox for hostile or concurrently manipulated workspaces.

A read is limited to 256 KiB; a scan is limited to 4,096 directory entries and 16 MiB, with up to 100 matches and 2 KiB per returned line. Limits and cancellations return a tool error rather than silent partial results.

## Not migrated

Remote Streamable HTTP, OAuth and pairing, hosted AI web clients, tunnel startup, UI, writes, shell and background jobs, checkpoints, and MCP Hub are not included. There is no shared state or automatic upgrade. A later remote version needs its own authentication and least-privilege review before exposure.
