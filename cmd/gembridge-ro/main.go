// Command gembridge-ro serves one explicitly selected local workspace over MCP stdio.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/mktbsh/GemBridge/internal/romcp"
	"github.com/mktbsh/GemBridge/internal/roworkspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "gembridge-ro:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("gembridge-ro", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "absolute path to the single project directory (required)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || !filepath.IsAbs(*root) {
		return errors.New("expected --workspace <absolute project directory>")
	}
	ws, err := roworkspace.Open(*root)
	if err != nil {
		return fmt.Errorf("open workspace: %w", err)
	}
	defer ws.Close()
	return romcp.New(ws).Run(ctx, &mcp.StdioTransport{MaxLineLength: 1 << 20})
}
