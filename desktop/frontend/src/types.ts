export type ConflictPolicy = 'rename' | 'skip' | 'replace' | 'keep_both';

export type TransferStatus =
  | 'pending_approval'
  | 'queued'
  | 'in_progress'
  | 'paused'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | 'rejected';

export interface LocalIdentityInfo {
  deviceId: string;
  shortFingerprint: string;
  publicKeyB64: string;
  certSha256: string;
  name: string;
  os: string;
  port: number;
  endpoints: string[];
}

export interface Settings {
  deviceName: string;
  downloadDir: string;
  port: number;
  conflictPolicy: ConflictPolicy;
  autoAcceptTrusted: boolean;
  clipboardSync: boolean;
  autoSyncScreenshots?: boolean;
  notificationMirrorEnabled?: boolean;
  autoCopyOtp?: boolean;
  quietMode: boolean;
  launchAtStartup: boolean;
  excludedClipboardApps: string[];
  remoteRelayEnabled?: boolean;
  relayServerUrl?: string;
}

export interface TrustedDevice {
  deviceId: string;
  name: string;
  os: string;
  publicKeyB64: string;
  certSha256: string;
  lastIp: string;
  port: number;
  favorite: boolean;
  autoAccept: boolean;
  allowClipboard: boolean;
  revoked: boolean;
  pairedAt: number;
  lastSeenAt: number;
}

export interface DiscoveredPeer {
  deviceId: string;
  shortId: string;
  name: string;
  os: string;
  publicKeyB64?: string;
  certSha256?: string;
  addresses: string[];
  port: number;
  source: string;
  transport?: 'lan' | 'vpn' | 'relay' | string;
  online: boolean;
  lastSeenAt: number;
  latencyMs?: number;
  batteryLevel?: number;
  charging?: boolean;
}

export interface TransferItem {
  id: string;
  transferId: string;
  itemIndex: number;
  relPath: string;
  sourcePath?: string;
  sizeBytes: number;
  sha256Expected: string;
  sha256Actual?: string;
  chunkSize: number;
  totalChunks: number;
  receivedChunks: number;
  finalPath?: string;
  mimeType?: string;
  textContent?: string;
  status: string;
}

export interface TransferRecord {
  id: string;
  direction: 'send' | 'receive';
  kind: 'file' | 'folder' | 'text' | 'url';
  peerDeviceId: string;
  peerName: string;
  peerAddr?: string;
  status: TransferStatus;
  conflictPolicy: ConflictPolicy;
  totalBytes: number;
  transferredBytes: number;
  totalFiles: number;
  speedBytesPerSec: number;
  errorMsg?: string;
  createdAt: number;
  updatedAt: number;
  completedAt?: number;
  items?: TransferItem[];
}

export interface ClipboardEntry {
  id: string;
  peerDeviceId: string;
  peerName: string;
  direction: 'sent' | 'received' | 'local';
  contentType: 'text' | 'url' | 'code' | 'image';
  content: string;
  sha256: string;
  createdAt: number;
}

export interface QRResult {
  payload: {
    v: number;
    deviceId: string;
    name: string;
    os: string;
    endpoints: string[];
    expiresAt: number;
  };
  uri: string;
}

export interface PairResponse {
  deviceId: string;
  name: string;
  os: string;
  sas: string;
  autoApproved: boolean;
  sessionId: string;
}

export interface PendingSession {
  sessionId: string;
  peer: TrustedDevice;
  sas: string;
  createdAt: number;
  expiresAt: number;
}

export interface DiagnosticReport {
  address: string;
  tcpReachable: boolean;
  tcpLatencyMs: number;
  tls13Verified: boolean;
  peerId?: string;
  peerName?: string;
  certSha256?: string;
  error?: string;
}

export interface AuditLogEntry {
  id: number;
  eventType: string;
  actorDeviceId: string;
  summary: string;
  severity: 'info' | 'warning' | 'critical';
  createdAt: number;
}

export type InboxKind = 'file' | 'folder' | 'image' | 'document' | 'url' | 'text' | 'note' | 'code' | 'clipboard';
export type InboxViewMode = 'all' | 'pinned' | 'archived' | 'trash';

export interface InboxItem {
  id: string;
  kind: InboxKind;
  title: string;
  body: string;
  relPath: string;
  localPath: string;
  sha256: string;
  mimeType: string;
  sizeBytes: number;
  sourceDeviceId: string;
  sourceDeviceName: string;
  sourceApp: string;
  transferId: string;
  tags: string[];
  pinned: boolean;
  archived: boolean;
  deletedAt?: number;
  createdAt: number;
  updatedAt: number;
}

export interface InboxFilter {
  query?: string;
  kind?: string;
  deviceId?: string;
  tag?: string;
  view?: InboxViewMode;
  limit?: number;
}

export interface HandoffPackage {
  id: string;
  direction: 'send' | 'receive';
  contentType: 'url' | 'document' | 'context';
  sourceDeviceId: string;
  sourceDeviceName: string;
  destinationDeviceId: string;
  title: string;
  url: string;
  selectedText: string;
  note: string;
  fileRef: string;
  tags: string[];
  status: 'active' | 'opened' | 'dismissed';
  createdAt: number;
  updatedAt: number;
}

export type SearchSourceType = 'all' | 'inbox' | 'handoff' | 'transfer' | 'clipboard' | 'device';

export interface SearchQuery {
  query: string;
  sourceType?: SearchSourceType;
  deviceId?: string;
  limit?: number;
}

export interface SearchResult {
  id: string;
  sourceType: 'inbox' | 'handoff' | 'transfer' | 'clipboard' | 'device';
  kind: string;
  title: string;
  snippet: string;
  deviceId: string;
  deviceName: string;
  tags: string;
  targetRef: string;
  createdAt: number;
  score: number;
}

export interface AnalysisResult {
  urls: string[];
  emails: string[];
  phones: string[];
  dates: string[];
  suggestedTags: string[];
  summary: string;
}

export type AutomationTrigger = 'inbox_added' | 'transfer_completed' | 'handoff_received' | 'clipboard_received';
export type AutomationAction = 'add_tag' | 'pin_inbox' | 'move_to_subfolder' | 'save_to_inbox' | 'open_url';

export interface AutomationRule {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  requireConfirm: boolean;
  triggerType: AutomationTrigger | string;
  condDeviceId: string;
  condKind: string;
  condContains: string;
  condTag: string;
  actionType: AutomationAction | string;
  actionParam: string;
  createdAt: number;
  updatedAt: number;
}

export interface AutomationRun {
  id: string;
  ruleId: string;
  ruleName: string;
  triggerType: string;
  targetId: string;
  targetRef: string;
  actionType: string;
  actionParam: string;
  status: 'success' | 'skipped' | 'pending_confirm' | 'rejected' | 'failed';
  summary: string;
  errorMsg?: string;
  createdAt: number;
}

export interface MirroredNotification {
  id: string;
  deviceId: string;
  peerName: string;
  appPackage: string;
  appName: string;
  title: string;
  body: string;
  otpCode?: string;
  postedAt: number;
  receivedAt: number;
}

export interface RelayStatus {
  enabled: boolean;
  relayUrl: string;
  connected: boolean;
  lastError?: string;
  connectedAt?: number;
}

export interface RelayProbeResult {
  url: string;
  reachable: boolean;
  latencyMs: number;
  mode?: string;
  onlineDevices?: number;
  error?: string;
}

export interface ShareFileItem {
  index: number;
  name: string;
  sizeBytes: number;
  sha256: string;
  mimeType: string;
}

export interface CreateShareInput {
  mode: 'download' | 'receive';
  title?: string;
  paths?: string[];
  textContent?: string;
  pin?: string;
  ttlMinutes?: number;
  maxUses?: number;
}

export interface ShareLink {
  id: string;
  token: string;
  mode: 'download' | 'receive';
  title: string;
  url: string;
  allUrls: string[];
  hasPin: boolean;
  files: ShareFileItem[];
  textContent?: string;
  maxUses: number;
  usedCount: number;
  expiresAt: number;
  revoked: boolean;
  createdAt: number;
}

export interface ApprovedFolder {
  id: string;
  name: string;
  localPath: string;
  readOnly: boolean;
  allowedDevices: string[];
  createdAt: number;
}

export interface RemoteFolderRoot {
  id: string;
  name: string;
  readOnly: boolean;
}

export interface RemoteEntry {
  name: string;
  relPath: string;
  isDir: boolean;
  sizeBytes: number;
  modifiedAt: number;
}

export interface RemoteFolderListing {
  folderId: string;
  folderName: string;
  subPath: string;
  entries: RemoteEntry[];
}

export interface ExtensionConfig {
  endpoint: string;
  port: number;
  token: string;
  running: boolean;
}

export interface UpdateCheckResult {
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  releaseUrl: string;
  publishedAt: string;
}
