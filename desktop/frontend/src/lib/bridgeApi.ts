import type {
  AnalysisResult,
  ApprovedFolder,
  AuditLogEntry,
  AutomationRule,
  AutomationRun,
  ClipboardEntry,
  CreateShareInput,
  DiagnosticReport,
  DiscoveredPeer,
  ExtensionConfig,
  HandoffPackage,
  InboxFilter,
  InboxItem,
  LocalIdentityInfo,
  MirroredNotification,
  PairResponse,
  PendingSession,
  QRResult,
  RelayProbeResult,
  RelayStatus,
  RemoteFolderListing,
  RemoteFolderRoot,
  SearchQuery,
  SearchResult,
  Settings,
  ShareLink,
  TransferRecord,
  TrustedDevice,
  UpdateCheckResult,
} from '../types';

declare global {
  interface Window {
    go?: {
      main?: {
        App?: Record<string, (...args: unknown[]) => Promise<unknown>>;
      };
    };
    runtime?: {
      EventsOn: (eventName: string, callback: (data: unknown) => void) => () => void;
      OnFileDrop?: (callback: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean) => void;
    };
  }
}

export const isWailsRuntime = (): boolean => Boolean(window.go?.main?.App);

async function invoke<T>(method: string, ...args: unknown[]): Promise<T> {
  const fn = window.go?.main?.App?.[method];
  if (!fn) {
    throw new Error(`Wails backend unavailable (${method})`);
  }
  return (await fn(...args)) as T;
}

export const bridgeApi = {
  getIdentity: () => invoke<LocalIdentityInfo>('GetIdentity'),
  getSettings: () => invoke<Settings>('GetSettings'),
  updateSettings: (s: Settings) => invoke<void>('UpdateSettings', s),
  chooseDownloadDir: () => invoke<string>('ChooseDownloadDir'),
  generateQR: () => invoke<QRResult>('GenerateQR'),
  pairByQR: (rawUri: string) => invoke<PairResponse>('PairByQR', rawUri),
  pairManual: (addr: string, pin: string) => invoke<PairResponse>('PairManual', addr, pin),
  confirmPendingPairing: (sessionId: string) => invoke<TrustedDevice>('ConfirmPendingPairing', sessionId),
  rejectPendingPairing: (sessionId: string) => invoke<void>('RejectPendingPairing', sessionId),
  listPendingPairings: () => invoke<PendingSession[]>('ListPendingPairings'),
  listDiscoveredPeers: () => invoke<DiscoveredPeer[]>('ListDiscoveredPeers'),
  probeEndpoint: (addr: string) => invoke<DiagnosticReport>('ProbeEndpoint', addr),
  listTrustedDevices: (includeRevoked = false) => invoke<TrustedDevice[]>('ListTrustedDevices', includeRevoked),
  updateTrustedDevice: (d: TrustedDevice) => invoke<void>('UpdateTrustedDevice', d),
  revokeDevice: (deviceId: string) => invoke<void>('RevokeDevice', deviceId),
  deleteDevice: (deviceId: string) => invoke<void>('DeleteDevice', deviceId),
  selectFilesAndSend: (deviceId: string) => invoke<TransferRecord | null>('SelectFilesAndSend', deviceId),
  selectFolderAndSend: (deviceId: string) => invoke<TransferRecord | null>('SelectFolderAndSend', deviceId),
  sendPaths: (deviceId: string, paths: string[]) => invoke<TransferRecord>('SendPaths', deviceId, paths),
  sendText: (deviceId: string, text: string) => invoke<TransferRecord>('SendText', deviceId, text),
  respondIncomingTransfer: (transferId: string, accept: boolean, policy: string) =>
    invoke<TransferRecord>('RespondIncomingTransfer', transferId, accept, policy),
  pauseTransfer: (transferId: string) => invoke<void>('PauseTransfer', transferId),
  resumeTransfer: (transferId: string) => invoke<void>('ResumeTransfer', transferId),
  cancelTransfer: (transferId: string) => invoke<void>('CancelTransfer', transferId),
  listTransfers: (query = '', limit = 100) => invoke<TransferRecord[]>('ListTransfers', query, limit),
  pushClipboard: (deviceId: string, content: string) => invoke<ClipboardEntry>('PushClipboard', deviceId, content),
  setClipboardPaused: (paused: boolean) => invoke<void>('SetClipboardPaused', paused),
  isClipboardPaused: () => invoke<boolean>('IsClipboardPaused'),
  listClipboardHistory: (limit = 50) => invoke<ClipboardEntry[]>('ListClipboardHistory', limit),
  listAuditLogs: (limit = 50) => invoke<AuditLogEntry[]>('ListAuditLogs', limit),
  listInboxItems: (filter: InboxFilter) => invoke<InboxItem[]>('ListInboxItems', filter),
  createInboxNote: (title: string, body: string, tags: string[]) =>
    invoke<InboxItem>('CreateInboxNote', title, body, tags),
  toggleInboxPin: (id: string, pinned: boolean) => invoke<void>('ToggleInboxPin', id, pinned),
  setInboxArchived: (id: string, archived: boolean) => invoke<void>('SetInboxArchived', id, archived),
  updateInboxTags: (id: string, tags: string[]) => invoke<void>('UpdateInboxTags', id, tags),
  trashInboxItem: (id: string) => invoke<void>('TrashInboxItem', id),
  restoreInboxItem: (id: string) => invoke<void>('RestoreInboxItem', id),
  emptyInboxTrash: () => invoke<number>('EmptyInboxTrash'),
  sendHandoff: (
    deviceID: string,
    contentType: string,
    title: string,
    url: string,
    selectedText: string,
    note: string,
    fileRef: string,
    tags: string[],
  ) => invoke<HandoffPackage>('SendHandoff', deviceID, contentType, title, url, selectedText, note, fileRef, tags),
  listHandoffs: (status = 'all', limit = 100) => invoke<HandoffPackage[]>('ListHandoffs', status, limit),
  openHandoff: (id: string) => invoke<HandoffPackage | null>('OpenHandoff', id),
  dismissHandoff: (id: string) => invoke<void>('DismissHandoff', id),
  saveHandoffToInbox: (id: string) => invoke<InboxItem>('SaveHandoffToInbox', id),
  searchUniversal: (q: SearchQuery) => invoke<SearchResult[]>('SearchUniversal', q),
  reindexUniversalSearch: () => invoke<void>('ReindexUniversalSearch'),
  analyzeInboxItem: (id: string) => invoke<AnalysisResult>('AnalyzeInboxItem', id),
  findRelatedInboxItems: (id: string, limit = 5) => invoke<InboxItem[]>('FindRelatedInboxItems', id, limit),
  listAutomationRules: () => invoke<AutomationRule[]>('ListAutomationRules'),
  saveAutomationRule: (rule: AutomationRule) => invoke<AutomationRule>('SaveAutomationRule', rule),
  toggleAutomationRule: (id: string, enabled: boolean) => invoke<void>('ToggleAutomationRule', id, enabled),
  deleteAutomationRule: (id: string) => invoke<void>('DeleteAutomationRule', id),
  listAutomationRuns: (limit = 50) => invoke<AutomationRun[]>('ListAutomationRuns', limit),
  respondAutomationRun: (runID: string, approve: boolean) => invoke<AutomationRun | null>('RespondAutomationRun', runID, approve),
  getRelayStatus: () => invoke<RelayStatus>('GetRelayStatus'),
  pickShareFiles: () => invoke<string[]>('PickShareFiles'),
  createShareLink: (input: CreateShareInput) => invoke<ShareLink>('CreateShareLink', input),
  listShareLinks: () => invoke<ShareLink[]>('ListShareLinks'),
  revokeShareLink: (id: string) => invoke<void>('RevokeShareLink', id),
  chooseAndApproveFolder: (alias = '') => invoke<ApprovedFolder>('ChooseAndApproveFolder', alias),
  listApprovedFolders: () => invoke<ApprovedFolder[]>('ListApprovedFolders'),
  removeApprovedFolder: (id: string) => invoke<void>('RemoveApprovedFolder', id),
  browsePeerRoots: (deviceId: string) => invoke<RemoteFolderRoot[]>('BrowsePeerRoots', deviceId),
  browsePeerFolder: (deviceId: string, folderId: string, subPath = '') =>
    invoke<RemoteFolderListing>('BrowsePeerFolder', deviceId, folderId, subPath),
  pullPeerFile: (deviceId: string, folderId: string, relPath: string) =>
    invoke<InboxItem>('PullPeerFile', deviceId, folderId, relPath),
  getExtensionConfig: () => invoke<ExtensionConfig>('GetExtensionConfig'),
  rotateExtensionToken: () => invoke<ExtensionConfig>('RotateExtensionToken'),
  checkForUpdates: () => invoke<UpdateCheckResult>('CheckForUpdates'),
  openSafeURL: (rawUrl: string) => invoke<void>('OpenSafeURL', rawUrl),
  openTransferLocation: (targetPath: string) => invoke<void>('OpenTransferLocation', targetPath),
  pingDevice: (deviceId: string, reason = 'ring') => invoke<void>('PingDevice', deviceId, reason),
  listMirroredNotifications: () => invoke<MirroredNotification[]>('ListMirroredNotifications'),
  dismissMirroredNotification: (id: string) => invoke<void>('DismissMirroredNotification', id),
  copyTextToClipboard: (text: string) => invoke<void>('CopyTextToClipboard', text),
  getShellIntegrationStatus: () =>
    invoke<{ installed: boolean; label: string }>('GetShellIntegrationStatus'),
  installShellIntegration: () => invoke<void>('InstallShellIntegration'),
  uninstallShellIntegration: () => invoke<void>('UninstallShellIntegration'),
  testRelayServer: (rawUrl: string) => invoke<RelayProbeResult>('TestRelayServer', rawUrl),
};
