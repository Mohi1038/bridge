package browse

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
	"github.com/google/uuid"
)

const maxDirEntries = 500

// RemoteFolderRoot is the sanitized metadata of an approved folder exposed to authorized peers.
// Notice LocalPath is intentionally omitted so host filesystem layout never leaks to peers.
type RemoteFolderRoot struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

// RemoteEntry describes a single file or subdirectory inside an approved remote folder.
type RemoteEntry struct {
	Name       string `json:"name"`
	RelPath    string `json:"relPath"`
	IsDir      bool   `json:"isDir"`
	SizeBytes  int64  `json:"sizeBytes"`
	ModifiedAt int64  `json:"modifiedAt"`
}

// RemoteFolderListing is the directory listing returned by /v1/browse/{folderId}/list.
type RemoteFolderListing struct {
	FolderID   string        `json:"folderId"`
	FolderName string        `json:"folderName"`
	SubPath    string        `json:"subPath"`
	Entries    []RemoteEntry `json:"entries"`
}

// Service enforces opt-in, symlink-safe, read-only remote folder browsing for paired peers.
type Service struct {
	store *storage.Store
}

// NewService constructs an approved-folder browsing service.
func NewService(store *storage.Store) *Service {
	return &Service{store: store}
}

// AddFolder registers a verified existing directory for read-only remote browsing.
func (s *Service) AddFolder(name, localPath string, allowedDevices []string) (storage.ApprovedFolder, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(localPath))
	if cleanPath == "" || cleanPath == "." {
		return storage.ApprovedFolder{}, errors.New("folder path is required")
	}
	info, err := os.Lstat(cleanPath)
	if err != nil {
		return storage.ApprovedFolder{}, fmt.Errorf("stat folder: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return storage.ApprovedFolder{}, errors.New("symlink directories cannot be shared")
	}
	if !info.IsDir() {
		return storage.ApprovedFolder{}, errors.New("selected path is not a directory")
	}
	canon, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return storage.ApprovedFolder{}, fmt.Errorf("resolve canonical folder: %w", err)
	}

	alias := strings.TrimSpace(name)
	if alias == "" {
		alias = filepath.Base(canon)
	}
	var allowed []string
	for _, id := range allowedDevices {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			allowed = append(allowed, trimmed)
		}
	}
	if allowed == nil {
		allowed = []string{}
	}

	folder := storage.ApprovedFolder{
		ID:             uuid.NewString(),
		Name:           alias,
		LocalPath:      canon,
		ReadOnly:       true,
		AllowedDevices: allowed,
		CreatedAt:      time.Now().UnixMilli(),
	}
	if err := s.store.UpsertApprovedFolder(folder); err != nil {
		return storage.ApprovedFolder{}, err
	}
	_ = s.store.RecordAuditLog("approved_folder_added", "local", fmt.Sprintf("Shared read-only folder %q", alias), "info")
	return folder, nil
}

// ListLocal returns all locally configured approved folders.
func (s *Service) ListLocal() ([]storage.ApprovedFolder, error) {
	return s.store.ListApprovedFolders()
}

// RemoveFolder revokes remote access to an approved folder immediately.
func (s *Service) RemoveFolder(id string) error {
	existing, err := s.store.GetApprovedFolder(id)
	if err != nil {
		return err
	}
	if err := s.store.DeleteApprovedFolder(id); err != nil {
		return err
	}
	if existing != nil {
		_ = s.store.RecordAuditLog("approved_folder_revoked", "local", fmt.Sprintf("Revoked shared folder %q", existing.Name), "info")
	}
	return nil
}

// RootsForPeer returns the sanitized list of approved folders accessible to peerDeviceID.
func (s *Service) RootsForPeer(peerDeviceID string) ([]RemoteFolderRoot, error) {
	all, err := s.store.ListApprovedFolders()
	if err != nil {
		return nil, err
	}
	out := make([]RemoteFolderRoot, 0, len(all))
	for _, f := range all {
		if f.AllowsPeer(peerDeviceID) {
			out = append(out, RemoteFolderRoot{
				ID:       f.ID,
				Name:     f.Name,
				ReadOnly: f.ReadOnly,
			})
		}
	}
	return out, nil
}

// ListDirectory lists regular files and non-symlink subdirectories within an approved folder for peerDeviceID.
func (s *Service) ListDirectory(peerDeviceID, folderID, rawSubPath string) (RemoteFolderListing, error) {
	folder, canonRoot, canonTarget, cleanSub, err := s.resolveAuthorizedPath(peerDeviceID, folderID, rawSubPath, true)
	if err != nil {
		return RemoteFolderListing{}, err
	}
	_ = canonRoot

	dirEntries, err := os.ReadDir(canonTarget)
	if err != nil {
		return RemoteFolderListing{}, fmt.Errorf("read directory: %w", err)
	}

	entries := make([]RemoteEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".bridgepart") {
			continue
		}
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, iErr := de.Info()
		if iErr != nil {
			continue
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		rel := name
		if cleanSub != "" {
			rel = filepath.ToSlash(filepath.Join(cleanSub, name))
		}
		size := info.Size()
		if info.IsDir() {
			size = 0
		}
		entries = append(entries, RemoteEntry{
			Name:       name,
			RelPath:    rel,
			IsDir:      info.IsDir(),
			SizeBytes:  size,
			ModifiedAt: info.ModTime().UnixMilli(),
		})
		if len(entries) >= maxDirEntries {
			break
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return RemoteFolderListing{
		FolderID:   folder.ID,
		FolderName: folder.Name,
		SubPath:    cleanSub,
		Entries:    entries,
	}, nil
}

// ResolveFileForPull validates that peerDeviceID is authorized to pull rawRelPath and returns its canonical regular file path.
func (s *Service) ResolveFileForPull(peerDeviceID, folderID, rawRelPath string) (canonFile string, displayName string, sizeBytes int64, err error) {
	if strings.TrimSpace(rawRelPath) == "" {
		return "", "", 0, errors.New("file relative path is required")
	}
	folder, _, canonTarget, _, err := s.resolveAuthorizedPath(peerDeviceID, folderID, rawRelPath, false)
	if err != nil {
		return "", "", 0, err
	}
	info, err := os.Lstat(canonTarget)
	if err != nil {
		return "", "", 0, errors.New("file not found")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", "", 0, errors.New("target is not a regular file")
	}
	_ = s.store.RecordAuditLog("remote_file_served", peerDeviceID, fmt.Sprintf("Served %q from shared folder %q", filepath.Base(canonTarget), folder.Name), "info")
	return canonTarget, filepath.Base(canonTarget), info.Size(), nil
}

func (s *Service) resolveAuthorizedPath(peerDeviceID, folderID, rawRel string, allowRoot bool) (*storage.ApprovedFolder, string, string, string, error) {
	folder, err := s.store.GetApprovedFolder(strings.TrimSpace(folderID))
	if err != nil {
		return nil, "", "", "", err
	}
	if folder == nil || !folder.AllowsPeer(peerDeviceID) {
		return nil, "", "", "", errors.New("folder not shared with this device")
	}

	canonRoot, err := filepath.EvalSymlinks(folder.LocalPath)
	if err != nil {
		return nil, "", "", "", errors.New("shared folder unavailable")
	}

	trimmed := strings.TrimSpace(rawRel)
	cleanRel := ""
	if trimmed != "" && trimmed != "." && trimmed != "/" {
		cleanRel, err = transfer.SanitizeRelativePath(trimmed)
		if err != nil {
			return nil, "", "", "", fmt.Errorf("invalid relative path: %w", err)
		}
		cleanRel = filepath.ToSlash(cleanRel)
	} else if !allowRoot {
		return nil, "", "", "", errors.New("relative file path required")
	}

	joined := canonRoot
	if cleanRel != "" {
		joined = filepath.Join(canonRoot, filepath.FromSlash(cleanRel))
	}

	linfo, err := os.Lstat(joined)
	if err != nil {
		return nil, "", "", "", errors.New("target not found")
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, "", "", "", errors.New("symlinks are disallowed in shared folders")
	}

	canonTarget, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return nil, "", "", "", errors.New("target unavailable")
	}
	if canonTarget != canonRoot && !strings.HasPrefix(canonTarget, canonRoot+string(filepath.Separator)) {
		return nil, "", "", "", errors.New("path escaped shared folder boundary")
	}

	return folder, canonRoot, canonTarget, cleanRel, nil
}
