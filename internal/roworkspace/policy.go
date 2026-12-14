package roworkspace

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Apply the same policy during listing, direct reads and recursive search.
// This intentionally also hides dotfiles and sensitive-looking source names.
func allowedName(name string) bool {
	if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.HasPrefix(name, ".") || strings.TrimRight(name, ". ") != name ||
		strings.ContainsAny(name, "/:\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	low := strings.ToLower(name)
	switch low {
	case "_netrc", "hosts.yml", "config.local.json", "mcp_config.json", "lsm-gateway", "node_modules", "vendor", "target", "__pycache__":
		return false
	}
	for _, prefix := range []string{"id_rsa", "id_ecdsa", "id_ed25519", "id_dsa"} {
		if strings.HasPrefix(low, prefix) {
			return false
		}
	}
	for _, tok := range []string{"secret", "credential", "password", "passwd", "apikey", "api_key", "api-key", "token", ".env", ".pem", ".key", ".ppk", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".cred"} {
		if strings.Contains(low, tok) {
			return false
		}
	}
	return true
}

func validPath(p string) bool {
	if p == "." {
		return true
	}
	if !fs.ValidPath(p) || len(p) > 1024 || strings.Count(p, "/") >= maxDepth {
		return false
	}
	for name := range strings.SplitSeq(p, "/") {
		if !allowedName(name) {
			return false
		}
	}
	return true
}

// Conservative whole-file suppression, not a general-purpose secret scanner.
// An operator must choose a project whose contents may be shared with the client.
var sensitive = regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|\b(?:gh[pousr]_|github_pat_|sk-|AKIA|ASIA|xox[baprs]-)[a-z0-9_-]{12,}|\bbearer[ \t]+[a-z0-9._~-]{8,}|[a-z][a-z0-9+.-]*://[^\s/@]+@|(?:api[_-]?key|secret|passwd|password|token|private[_-]?key)["']?\s*[:=]\s*["']?[^\s"']+`)
