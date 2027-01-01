package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/bridge-connect/bridge/core/internal/storage"
)

const (
	// DefaultChunkSize is 4 MiB per resumable chunk.
	DefaultChunkSize int64 = 4 * 1024 * 1024
	// MaxManifestFiles caps a single transfer batch to prevent memory exhaustion.
	MaxManifestFiles = 50000
)

// ItemManifest describes one file or text entry in a transfer initiation request.
type ItemManifest struct {
	ItemIndex      int    `json:"itemIndex"`
	RelPath        string `json:"relPath"`
	SizeBytes      int64  `json:"sizeBytes"`
	SHA256Expected string `json:"sha256Expected"`
	ChunkSize      int64  `json:"chunkSize"`
	TotalChunks    int    `json:"totalChunks"`
	MimeType       string `json:"mimeType,omitempty"`
	TextContent    string `json:"textContent,omitempty"`
}

// InitRequest is sent by a sender to POST /v1/transfers/init.
type InitRequest struct {
	TransferID     string                 `json:"transferId"`
	SenderDeviceID string                 `json:"senderDeviceId"`
	SenderName     string                 `json:"senderName"`
	Kind           string                 `json:"kind"` // "file" | "folder" | "text" | "url"
	ConflictPolicy storage.ConflictPolicy `json:"conflictPolicy,omitempty"`
	Items          []ItemManifest         `json:"items"`
}

// ItemStatus reports which chunks are already committed on the receiver for resume.
type ItemStatus struct {
	ItemIndex     int    `json:"itemIndex"`
	Status        string `json:"status"`
	MissingChunks []int  `json:"missingChunks"`
	ReceivedCount int    `json:"receivedCount"`
	TotalChunks   int    `json:"totalChunks"`
}

// InitResponse is returned by POST /v1/transfers/init.
type InitResponse struct {
	TransferID string                 `json:"transferId"`
	Status     storage.TransferStatus `json:"status"`
	Items      []ItemStatus           `json:"items"`
}

// StatusResponse is returned by GET /v1/transfers/{id}/status.
type StatusResponse struct {
	TransferID       string                 `json:"transferId"`
	Status           storage.TransferStatus `json:"status"`
	TransferredBytes int64                  `json:"transferredBytes"`
	TotalBytes       int64                  `json:"totalBytes"`
	ErrorMsg         string                 `json:"errorMsg,omitempty"`
	Items            []ItemStatus           `json:"items"`
}

// CommitItemDigest reports a whole-file SHA-256 computed during streaming upload.
type CommitItemDigest struct {
	ItemIndex int    `json:"itemIndex"`
	SHA256    string `json:"sha256"`
}

// CommitRequest optionally supplies whole-file digests calculated while streaming chunks.
type CommitRequest struct {
	ItemDigests []CommitItemDigest `json:"itemDigests,omitempty"`
}

// CommitResponse is returned by POST /v1/transfers/{id}/commit.
type CommitResponse struct {
	TransferID string                 `json:"transferId"`
	Status     storage.TransferStatus `json:"status"`
	SavedPaths []string               `json:"savedPaths"`
}

// DecisionRequest allows accepting or rejecting a pending transfer.
type DecisionRequest struct {
	Accept         bool                   `json:"accept"`
	ConflictPolicy storage.ConflictPolicy `json:"conflictPolicy,omitempty"`
}

// MissingChunksFromBitmap returns the ordered list of missing chunk indices for an item.
func MissingChunksFromBitmap(bitmap []byte, totalChunks int) []int {
	missing := make([]int, 0)
	for i := 0; i < totalChunks; i++ {
		byteIdx := i / 8
		bitMask := byte(1 << uint(i%8))
		if byteIdx >= len(bitmap) || (bitmap[byteIdx]&bitMask) == 0 {
			missing = append(missing, i)
		}
	}
	return missing
}

// LocalFileSpec captures a local file to be sent and its sanitized relative destination path.
type LocalFileSpec struct {
	SourcePath string
	RelPath    string
	SizeBytes  int64
	SHA256     string
	MimeType   string
}

// ScanLocalPaths expands files and directories recursively into sanitized LocalFileSpecs.
func ScanLocalPaths(paths []string) (specs []LocalFileSpec, kind string, err error) {
	return scanLocalPaths(paths, true)
}

// ScanLocalPathsFast expands files and directories recursively without pre-hashing
// their contents so large transfers start streaming immediately.
func ScanLocalPathsFast(paths []string) (specs []LocalFileSpec, kind string, err error) {
	return scanLocalPaths(paths, false)
}

func scanLocalPaths(paths []string, preHash bool) (specs []LocalFileSpec, kind string, err error) {
	kind = "file"
	seenRel := make(map[string]struct{})
	for _, rawPath := range paths {
		cleanAbs, err := filepath.Abs(rawPath)
		if err != nil {
			return nil, "", err
		}
		info, err := os.Stat(cleanAbs)
		if err != nil {
			return nil, "", err
		}
		if info.IsDir() {
			kind = "folder"
			rootName := filepath.Base(cleanAbs)
			err = filepath.WalkDir(cleanAbs, func(p string, d os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() {
					return nil
				}
				// Skip symlinks that might point outside the folder.
				if d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				relInside, err := filepath.Rel(cleanAbs, p)
				if err != nil {
					return err
				}
				rel := filepath.ToSlash(filepath.Join(rootName, relInside))
				sanitized, err := SanitizeRelativePath(rel)
				if err != nil {
					return err
				}
				fi, err := d.Info()
				if err != nil {
					return err
				}
				var digest string
				if preHash {
					digest, err = FileSHA256(p)
					if err != nil {
						return err
					}
				}
				if _, dup := seenRel[sanitized]; !dup {
					seenRel[sanitized] = struct{}{}
					specs = append(specs, LocalFileSpec{
						SourcePath: p,
						RelPath:    filepath.ToSlash(sanitized),
						SizeBytes:  fi.Size(),
						SHA256:     digest,
						MimeType:   detectMime(p),
					})
				}
				return nil
			})
			if err != nil {
				return nil, "", err
			}
		} else {
			sanitized, err := SanitizeRelativePath(filepath.Base(cleanAbs))
			if err != nil {
				return nil, "", err
			}
			var digest string
			if preHash {
				digest, err = FileSHA256(cleanAbs)
				if err != nil {
					return nil, "", err
				}
			}
			specs = append(specs, LocalFileSpec{
				SourcePath: cleanAbs,
				RelPath:    filepath.ToSlash(sanitized),
				SizeBytes:  info.Size(),
				SHA256:     digest,
				MimeType:   detectMime(cleanAbs),
			})
		}
		if len(specs) > MaxManifestFiles {
			return nil, "", fmt.Errorf("transfer exceeds max file count (%d)", MaxManifestFiles)
		}
	}
	return specs, kind, nil
}

// ComputeChunkCount computes the number of chunks for a file of sizeBytes (at least 1 for empty files).
func ComputeChunkCount(sizeBytes, chunkSize int64) int {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	if sizeBytes == 0 {
		return 1
	}
	return int((sizeBytes + chunkSize - 1) / chunkSize)
}

// HashBytes returns lowercase hex SHA-256 of data.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ReadFileChunk reads chunkIndex from path and returns the chunk slice and its SHA-256 hex digest.
func ReadFileChunk(path string, chunkIndex int, chunkSize, fileSize int64) ([]byte, string, error) {
	if fileSize == 0 {
		return []byte{}, HashBytes([]byte{}), nil
	}
	offset := int64(chunkIndex) * chunkSize
	if offset >= fileSize {
		return nil, "", io.EOF
	}
	toRead := chunkSize
	if offset+toRead > fileSize {
		toRead = fileSize - offset
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()

	buf := make([]byte, toRead)
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, "", err
	}
	if _, err := io.ReadFull(f, buf); err != nil {
		return nil, "", err
	}
	return buf, HashBytes(buf), nil
}

func detectMime(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return "application/octet-stream"
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}
