package bridge

import (
	"github.com/bridge-connect/bridge/core/internal/discovery"
	"github.com/bridge-connect/bridge/core/internal/intel"
	"github.com/bridge-connect/bridge/core/internal/pairing"
	"github.com/bridge-connect/bridge/core/internal/relay"
	"github.com/bridge-connect/bridge/core/internal/server"
	"github.com/bridge-connect/bridge/core/internal/storage"
)

// Public re-exported types for external Go consumers (desktop Wails app, CLI, tests).
type (
	Settings         = storage.Settings
	ConflictPolicy   = storage.ConflictPolicy
	TrustedDevice    = storage.TrustedDevice
	TransferRecord   = storage.TransferRecord
	TransferItem     = storage.TransferItem
	TransferStatus   = storage.TransferStatus
	ClipboardEntry   = storage.ClipboardEntry
	DiscoveredPeer   = discovery.DiscoveredPeer
	DiagnosticReport = discovery.DiagnosticReport
	PairResponse     = pairing.PairResponse
	PendingSession   = pairing.PendingSession
	QRPayload        = pairing.QRPayload
	Event            = server.Event
	AuditLogEntry    = storage.AuditLogEntry
	InboxItem        = storage.InboxItem
	InboxFilter      = storage.InboxFilter
	HandoffPackage   = storage.HandoffPackage
	SearchQuery      = storage.SearchQuery
	SearchResult     = storage.SearchResult
	AnalysisResult   = intel.AnalysisResult
	AutomationRule   = storage.AutomationRule
	AutomationRun    = storage.AutomationRun
	RelayStatus      = relay.Status
)
