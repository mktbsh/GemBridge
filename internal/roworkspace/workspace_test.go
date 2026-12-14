package roworkspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) *Workspace {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

func TestOpenRequiresExplicitCheckout(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"", ".", root} {
		if w, err := Open(p); err == nil {
			w.Close()
			t.Fatal("expected checkout validation")
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: unused\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
}

func TestListReadAndSearch(t *testing.T) {
	ctx := t.Context()
	w := fixture(t, map[string]string{
		"README.md":           "hello\n[検索]\r\n",
		"src/main.go":         "// [検索]\npackage main\n",
		"src/empty":           "",
		".editorconfig":       "[検索]",
		"mcp_config.json":     "[検索]",
		"credentials.txt":     "[検索]",
		"node_modules/doc.md": "[検索]",
	})
	for _, dir := range []string{".", ""} {
		got, err := w.List(ctx, dir)
		if err != nil || !slices.Equal(got, []Entry{{"README.md", false}, {"src", true}}) {
			t.Fatalf("list: %v %v", got, err)
		}
	}
	text, err := w.Read(ctx, "src/main.go")
	if err != nil || text != "// [検索]\npackage main\n" {
		t.Fatalf("read: %q %v", text, err)
	}
	got, err := w.Search(ctx, "[検索]")
	if err != nil || !slices.Equal(got, []Match{{"README.md", 2, "[検索]"}, {"src/main.go", 1, "// [検索]"}}) {
		t.Fatalf("search: %v %v", got, err)
	}
	if got, err := w.Search(ctx, "not here"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no match: %v %v", got, err)
	}
}

func TestTextEligibilityAndLimits(t *testing.T) {
	w := fixture(t, map[string]string{
		"binary.dat":    "test\x00",
		"large.log":     strings.Repeat("w", maxFile+1),
		"misplaced.cfg": "PASSWORD=placeholder\n",
		"values.env":    "test",
		"notes.md":      strings.Repeat("ok\n", maxResults+1),
	})
	for _, name := range []string{"binary.dat", "large.log", "misplaced.cfg", "values.env"} {
		if got, err := w.Read(t.Context(), name); err == nil || got != "" {
			t.Errorf("%s returned data or no error", name)
		}
	}
	if got, err := w.Search(t.Context(), "ok"); !errors.Is(err, errLimit) || got != nil {
		t.Errorf("expected no partial results: %v", err)
	}
	if got, err := w.Search(t.Context(), "placeholder"); err != nil || len(got) != 0 {
		t.Errorf("expected filtered text, got %v %v", got, err)
	}
}

func TestCancellation(t *testing.T) {
	w := fixture(t, map[string]string{"readme": "text"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, listErr := w.List(ctx, ".")
	_, readErr := w.Read(ctx, "readme")
	_, searchErr := w.Search(ctx, "text")
	for _, err := range []error{listErr, readErr, searchErr} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context cancellation, got %v", err)
		}
	}
}
