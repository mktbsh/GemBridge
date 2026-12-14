package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWorkspaceFlag(t *testing.T) {
	for _, args := range [][]string{nil, {"--workspace", "."}, {"--workspace", t.TempDir(), "extra"}} {
		if err := run(t.Context(), args, io.Discard); err == nil {
			t.Errorf("accepted invalid invocation %q", args)
		}
	}
	if err := run(t.Context(), []string{"--help"}, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// Run the real entry point in a child so a test client can use its stdin and stdout.
func TestStdioHelper(t *testing.T) {
	root := os.Getenv("GEMBRIDGE_TEST_STDIO_ROOT")
	if root == "" {
		return
	}
	os.Args = []string{"gembridge-ro", "--workspace", root}
	main()
	os.Exit(0) // Do not write the test harness PASS line to the protocol stream.
}

func TestStdio(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("hello\nworld"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if binary := os.Getenv("GEMBRIDGE_TEST_BINARY"); binary != "" {
		t.Log("testing built gembridge-ro over stdio")
		cmd = exec.CommandContext(ctx, binary, "--workspace", root)
	} else {
		cmd = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioHelper$")
		cmd.Env = append(os.Environ(), "GEMBRIDGE_TEST_STDIO_ROOT="+root)
	}
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "gembridge-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Errorf("close stdio: %v", err)
		}
	}()
	available, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(available.Tools) != 3 {
		t.Fatalf("got %d tools, want 3", len(available.Tools))
	}
	for _, tool := range available.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("missing read-only hint for %q", tool.Name)
		}
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list", map[string]any{}, `{"entries":[{"isDir":false,"name":"notes.md"}]}`},
		{"read", map[string]any{"path": "notes.md"}, `{"text":"hello\nworld"}`},
		{"search", map[string]any{"query": "world"}, `{"matches":[{"line":2,"path":"notes.md","text":"world"}]}`},
		{"search", map[string]any{"query": "absent"}, `{"matches":[]}`},
	} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(result.StructuredContent)
		if err != nil || result.IsError || string(got) != tc.want {
			t.Errorf("%s: got %s (tool error %v, marshal error %v), want %s", tc.tool, got, result.IsError, err, tc.want)
		}
	}
	failed, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "read", Arguments: map[string]any{"path": "missing.md"}})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(failed.Content)
	if err != nil || !failed.IsError || strings.Contains(string(payload), root) {
		t.Error("expected a sanitized tool error")
	}
}
