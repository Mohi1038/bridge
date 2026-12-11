package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

// CommitResult describes the outcome of promoting a verified staging file.
type CommitResult struct {
	FinalPath string
	Status    string // "completed" | "skipped"
}

// PromoteStagedFile verifies the full SHA-256 of stagingPath against expectedSHA256,
// applies the ConflictPolicy if targetPath already exists, and atomically moves the file into place.
func PromoteStagedFile(stagingPath, targetPath, expectedSHA256 string, policy storage.ConflictPolicy) (CommitResult, error) {
	actualSHA, err := FileSHA256(stagingPath)
	if err != nil {
		return CommitResult{}, fmt.Errorf("hash staged file: %w", err)
	}
	if expectedSHA256 != "" && !strings.EqualFold(actualSHA, expectedSHA256) {
		return CommitResult{}, fmt.Errorf("sha256 integrity mismatch: got %s, want %s", actualSHA, expectedSHA256)
	}

	_, statErr := os.Lstat(targetPath)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return CommitResult{}, statErr
	}

	exists := statErr == nil
	finalTarget := targetPath
	if exists {
		switch policy {
		case storage.ConflictSkip:
			_ = os.Remove(stagingPath)
			return CommitResult{FinalPath: targetPath, Status: "skipped"}, nil

		case storage.ConflictReplace:
			if err := os.Remove(targetPath); err != nil {
				return CommitResult{}, fmt.Errorf("remove existing target for replace: %w", err)
			}

		case storage.ConflictKeepBoth:
			// If existing file is byte-for-byte identical, skip transferring duplicates.
			if existingHash, err := FileSHA256(targetPath); err == nil && strings.EqualFold(existingHash, actualSHA) {
				_ = os.Remove(stagingPath)
				return CommitResult{FinalPath: targetPath, Status: "skipped"}, nil
			}
			finalTarget = timestampedConflictName(targetPath)

		case storage.ConflictRename, "":
			finalTarget = uniqueRenameTarget(targetPath)

		default:
			finalTarget = uniqueRenameTarget(targetPath)
		}
	}

	if err := os.MkdirAll(filepath.Dir(finalTarget), 0o755); err != nil {
		return CommitResult{}, err
	}
	if err := moveFileAtomic(stagingPath, finalTarget); err != nil {
		return CommitResult{}, fmt.Errorf("promote staged file: %w", err)
	}
	return CommitResult{FinalPath: finalTarget, Status: "completed"}, nil
}

// FileSHA256 streams a file and returns its lowercase SHA-256 hex digest.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, make([]byte, 256*1024)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func uniqueRenameTarget(target string) string {
	dir := filepath.Dir(target)
	base := filepath.Base(target)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return timestampedConflictName(target)
}

func timestampedConflictName(target string) string {
	dir := filepath.Dir(target)
	base := filepath.Base(target)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stamp := time.Now().Format("20060102-150405")
	candidate := filepath.Join(dir, fmt.Sprintf("%s (bridge-%s)%s", stem, stamp, ext))
	if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	return filepath.Join(dir, fmt.Sprintf("%s (bridge-%s-%d)%s", stem, stamp, time.Now().UnixNano()%1000, ext))
}

func moveFileAtomic(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-device fallback: copy to temporary sibling, fsync, rename, remove source.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmpDst := dst + ".tmp"
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.CopyBuffer(out, in, make([]byte, 256*1024)); err != nil {
		out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	return os.Remove(src)
}
