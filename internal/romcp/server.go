// Package romcp exposes the read-only workspace operations as typed MCP tools.
package romcp

import (
	"context"
	"errors"

	"github.com/mktbsh/GemBridge/internal/roworkspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listInput struct {
	Path string `json:"path,omitempty" jsonschema:"Relative directory, defaulting to the workspace root"`
}
type listOutput struct {
	Entries []roworkspace.Entry `json:"entries"`
}
type readInput struct {
	Path string `json:"path" jsonschema:"Relative path to a UTF-8 text file"`
}
type readOutput struct {
	Text string `json:"text"`
}
type searchInput struct {
	Query string `json:"query" jsonschema:"Non-empty case-sensitive literal text"`
}
type searchOutput struct {
	Matches []roworkspace.Match `json:"matches"`
}

func tool(name, description string) *mcp.Tool {
	return &mcp.Tool{
		Name: name, Description: description,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint: true, DestructiveHint: new(false), OpenWorldHint: new(false),
		},
	}
}

// Do not return raw OS errors (which can include absolute host paths) over MCP.
func publicError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return errors.New("workspace operation cancelled or timed out")
	}
	return errors.New("workspace operation unavailable; check the relative path, input and workspace limits")
}

// New binds all tools to the caller-owned workspace; clients cannot change it.
func New(ws *roworkspace.Workspace) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "gembridge-ro", Version: "0.1.0"}, nil)
	mcp.AddTool(server, tool("list", "List one directory. Use slash-separated relative paths."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listOutput, error) {
			if in.Path == "" {
				in.Path = "."
			}
			entries, err := ws.List(ctx, in.Path)
			if entries == nil {
				entries = []roworkspace.Entry{}
			}
			return nil, listOutput{entries}, publicError(err)
		})
	mcp.AddTool(server, tool("read", "Read one permitted UTF-8 text file within the workspace."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in readInput) (*mcp.CallToolResult, readOutput, error) {
			value, err := ws.Read(ctx, in.Path)
			return nil, readOutput{value}, publicError(err)
		})
	mcp.AddTool(server, tool("search", "Search permitted workspace text for a literal string. Line numbers are one-based."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, searchOutput, error) {
			matches, err := ws.Search(ctx, in.Query)
			if matches == nil {
				matches = []roworkspace.Match{}
			}
			return nil, searchOutput{matches}, publicError(err)
		})
	return server
}
