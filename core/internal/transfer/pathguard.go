package transfer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ValidateTransferID ensures a transfer identifier is safe for use as a single path
// component inside staging directories (8-64 chars from [A-Za-z0-9_-]).
func ValidateTransferID(id string) error {
	if len(id) < 8 || len(id) > 64 {
		return errors.New("transfer ID length must be between 8 and 64 characters")
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return errors.New("transfer ID contains invalid characters")
		}
	}
	return nil
}

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// SanitizeRelativePath validates and normalizes an incoming relative file path from a peer.
// It rejects null bytes, absolute paths, drive prefixes, parent directory traversal (`..`),
// empty segments, control characters, and reserved OS filenames.
func SanitizeRelativePath(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("empty relative path")
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("path contains null byte")
	}

	// Normalize Windows-style separators before splitting.
	normalized := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", errors.New("absolute paths are forbidden")
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", errors.New("drive-prefixed paths are forbidden")
	}

	parts := strings.Split(normalized, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", errors.New("path traversal ('..') is forbidden")
		}
		for _, r := range p {
			if r < 32 {
				return "", errors.New("path contains control character")
			}
		}
		baseUpper := strings.ToUpper(strings.TrimSuffix(p, filepath.Ext(p)))
		if _, reserved := windowsReservedNames[baseUpper]; reserved {
			return "", fmt.Errorf("reserved filename %q is forbidden", p)
		}
		cleanParts = append(cleanParts, p)
	}
	if len(cleanParts) == 0 {
		return "", errors.New("path resolves to empty")
	}
	return filepath.Join(cleanParts...), nil
}

// ResolveSafeDestination resolves relPath strictly inside destRoot, creating parent directories
// only after verifying no existing symlink component escapes destRoot.
func ResolveSafeDestination(destRoot, relPath string) (string, error) {
	cleanRel, err := SanitizeRelativePath(relPath)
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(destRoot)
	if err != nil {
		return "", fmt.Errorf("resolve dest root: %w", err)
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return "", fmt.Errorf("ensure dest root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("eval dest root symlinks: %w", err)
	}

	candidate := filepath.Join(realRoot, cleanRel)
	relCheck, err := filepath.Rel(realRoot, candidate)
	if err != nil {
		return "", fmt.Errorf("compute relative path: %w", err)
	}
	if relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errors.New("destination escapes root directory")
	}

	// Verify that no existing directory prefix is a symlink pointing outside realRoot.
	cur := realRoot
	segs := strings.Split(cleanRel, string(filepath.Separator))
	for i := 0; i < len(segs)-1; i++ {
		cur = filepath.Join(cur, segs[i])
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", fmt.Errorf("unsafe symlink in destination path: %w", err)
			}
			relSym, err := filepath.Rel(realRoot, resolved)
			if err != nil || relSym == ".." || strings.HasPrefix(relSym, ".."+string(filepath.Separator)) {
				return "", errors.New("symlink escapes destination root")
			}
		}
	}

	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		return "", fmt.Errorf("create destination parent dirs: %w", err)
	}
	return candidate, nil
}
