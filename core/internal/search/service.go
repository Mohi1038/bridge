package search

import (
	"github.com/bridge-connect/bridge/core/internal/storage"
)

// Service provides local FTS5 Universal Search across Inbox, Handoffs, Transfers, Clipboard, and Devices.
type Service struct {
	store *storage.Store
}

// NewService constructs a Universal Search service backed by Store's FTS5 table.
func NewService(store *storage.Store) *Service {
	return &Service{store: store}
}

// Search queries the FTS5 index (returning recent indexed items if query is empty).
func (s *Service) Search(q storage.SearchQuery) ([]storage.SearchResult, error) {
	return s.store.SearchUniversalFTS(q)
}

// Reindex rebuilds the FTS5 table from all persistent SQLite entities.
func (s *Service) Reindex() error {
	return s.store.ReindexUniversalFTS()
}
