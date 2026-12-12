import { useCallback, useEffect, useId, useState } from 'react';
import { ArrowLeft, Download, FileText, Folder, FolderPlus, RefreshCw, Trash2, X } from 'lucide-react';
import { bridgeApi } from '../lib/bridgeApi';
import { formatBytes } from '../lib/format';
import type { ApprovedFolder, RemoteEntry, RemoteFolderRoot, TrustedDevice } from '../types';

interface RemoteBrowseDialogProps {
  open: boolean;
  onClose: () => void;
  devices: TrustedDevice[];
  initialDeviceId?: string;
  initialTab?: 'browse' | 'my-folders';
  onPulled?: (fileName: string) => void;
}

export function RemoteBrowseDialog({
  open,
  onClose,
  devices,
  initialDeviceId = '',
  initialTab = 'browse',
  onPulled,
}: RemoteBrowseDialogProps) {
  const titleId = useId();
  const deviceSelectId = useId();
  const aliasInputId = useId();

  const [tab, setTab] = useState<'browse' | 'my-folders'>(initialTab);
  const [peerId, setPeerId] = useState(initialDeviceId || devices[0]?.deviceId || '');
  const [roots, setRoots] = useState<RemoteFolderRoot[]>([]);
  const [selectedFolder, setSelectedFolder] = useState<RemoteFolderRoot | null>(null);
  const [subPath, setSubPath] = useState('');
  const [entries, setEntries] = useState<RemoteEntry[]>([]);
  const [myFolders, setMyFolders] = useState<ApprovedFolder[]>([]);
  const [aliasDraft, setAliasDraft] = useState('');

  const [loading, setLoading] = useState(false);
  const [pullingPath, setPullingPath] = useState('');
  const [statusMsg, setStatusMsg] = useState('');
  const [error, setError] = useState('');

  const loadMyFolders = useCallback(async () => {
    try {
      const list = await bridgeApi.listApprovedFolders();
      setMyFolders(list ?? []);
    } catch {
      // Ignore outside Wails runtime
    }
  }, []);

  const loadPeerRoots = useCallback(async (targetId: string) => {
    if (!targetId) return;
    setLoading(true);
    setError('');
    setSelectedFolder(null);
    setSubPath('');
    setEntries([]);
    try {
      const list = await bridgeApi.browsePeerRoots(targetId);
      setRoots(list ?? []);
    } catch (err) {
      setRoots([]);
      setError(err instanceof Error ? err.message : 'Unable to reach peer shared folders');
    } finally {
      setLoading(false);
    }
  }, []);

  const openRemoteFolder = useCallback(
    async (folder: RemoteFolderRoot, nextSubPath: string) => {
      if (!peerId) return;
      setLoading(true);
      setError('');
      try {
        const res = await bridgeApi.browsePeerFolder(peerId, folder.id, nextSubPath);
        setSelectedFolder(folder);
        setSubPath(res.subPath || '');
        setEntries(res.entries ?? []);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Unable to list remote directory');
      } finally {
        setLoading(false);
      }
    },
    [peerId],
  );

  useEffect(() => {
    if (!open) return;
    setTab(initialTab);
    const nextPeer = initialDeviceId || devices[0]?.deviceId || '';
    setPeerId(nextPeer);
    void loadMyFolders();
    if (initialTab === 'browse' && nextPeer) {
      void loadPeerRoots(nextPeer);
    }
  }, [devices, initialDeviceId, initialTab, loadMyFolders, loadPeerRoots, open]);

  const handleAddApprovedFolder = async () => {
    setError('');
    try {
      const added = await bridgeApi.chooseAndApproveFolder(aliasDraft.trim());
      if (added?.id) {
        setAliasDraft('');
        await loadMyFolders();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to share folder');
    }
  };

  const handleRevokeFolder = async (id: string) => {
    setError('');
    try {
      await bridgeApi.removeApprovedFolder(id);
      await loadMyFolders();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to revoke shared folder');
    }
  };

  const handlePullFile = async (entry: RemoteEntry) => {
    if (!peerId || !selectedFolder) return;
    setPullingPath(entry.relPath);
    setError('');
    setStatusMsg('');
    try {
      const item = await bridgeApi.pullPeerFile(peerId, selectedFolder.id, entry.relPath);
      setStatusMsg(`Pulled "${item.title}" to Downloads & Inbox (SHA-256 verified)`);
      onPulled?.(item.title);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'File pull failed');
    } finally {
      setPullingPath('');
    }
  };

  const handleNavigateUp = () => {
    if (!selectedFolder) return;
    if (!subPath) {
      setSelectedFolder(null);
      setEntries([]);
      return;
    }
    const parts = subPath.split('/').filter(Boolean);
    parts.pop();
    void openRemoteFolder(selectedFolder, parts.join('/'));
  };

  return (
    <dialog
      ref={(el) => {
        if (!el) return;
        if (open && !el.open) el.showModal();
        if (!open && el.open) el.close();
      }}
      aria-labelledby={titleId}
      onClose={(e) => {
        e.currentTarget.returnValue = '';
        setError('');
        setStatusMsg('');
        onClose();
      }}
      className="max-w-[620px]"
    >
      <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
        <div>
          <h1 id={titleId} className="text-base font-semibold text-[var(--text-primary)]">
            Approved Remote Folders
          </h1>
          <p className="text-xs text-[var(--text-secondary)]">
            Read-only by default · Strictly bounded to explicitly approved folders over TLS 1.3 mTLS
          </p>
        </div>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close remote folders dialog"
          className="flex h-8 w-8 items-center justify-center rounded border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-elevated)] hover:text-[var(--text-primary)]"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <div className="max-h-[78vh] space-y-4 overflow-y-auto p-5">
        <div className="grid grid-cols-2 gap-2">
          <button
            type="button"
            onClick={() => {
              setTab('browse');
              if (peerId) void loadPeerRoots(peerId);
            }}
            className={`rounded border px-3 py-2 text-xs font-medium ${
              tab === 'browse'
                ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                : 'border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            Browse Paired Device
          </button>
          <button
            type="button"
            onClick={() => {
              setTab('my-folders');
              void loadMyFolders();
            }}
            className={`rounded border px-3 py-2 text-xs font-medium ${
              tab === 'my-folders'
                ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                : 'border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            Folders Shared From This Computer ({myFolders.length})
          </button>
        </div>

        {error && (
          <div role="alert" className="rounded border border-[var(--accent-danger)]/60 bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--accent-danger)]">
            {error}
          </div>
        )}
        {statusMsg && (
          <div role="status" aria-live="polite" className="rounded border border-[var(--accent-success)]/50 bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--accent-success)]">
            {statusMsg}
          </div>
        )}

        {tab === 'my-folders' ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-end gap-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3.5">
              <div className="min-w-[180px] flex-1">
                <label htmlFor={aliasInputId} className="mb-1 block text-xs text-[var(--text-secondary)]">
                  Display name shown to your phone / other devices (optional)
                </label>
                <input
                  id={aliasInputId}
                  type="text"
                  value={aliasDraft}
                  onChange={(e) => setAliasDraft(e.target.value)}
                  placeholder="e.g. Work Documents"
                  className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]"
                />
              </div>
              <button
                type="button"
                onClick={() => void handleAddApprovedFolder()}
                className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3.5 py-1.5 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
              >
                <FolderPlus className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Choose &amp; Share Folder</span>
              </button>
            </div>

            {myFolders.length === 0 ? (
              <div className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-5 text-center text-xs text-[var(--text-secondary)]">
                No folders are shared yet. Your filesystem is completely private until you explicitly approve a folder above.
              </div>
            ) : (
              <ul className="space-y-2">
                {myFolders.map((f) => (
                  <li
                    key={f.id}
                    className="flex items-center justify-between gap-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <Folder className="h-4 w-4 shrink-0 text-[var(--text-secondary)]" aria-hidden="true" />
                        <span className="font-semibold text-[var(--text-primary)]">{f.name}</span>
                        <span className="rounded border border-[var(--border-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]">
                          Read-only
                        </span>
                      </div>
                      <div className="mono mt-1 truncate text-[11px] text-[var(--text-secondary)]">{f.localPath}</div>
                    </div>
                    <button
                      type="button"
                      onClick={() => void handleRevokeFolder(f.id)}
                      className="flex items-center gap-1 rounded border border-[var(--accent-danger)]/50 px-2.5 py-1 text-[11px] text-[var(--accent-danger)] hover:bg-[var(--bg-elevated)]"
                    >
                      <Trash2 className="h-3 w-3" aria-hidden="true" />
                      <span>Revoke</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        ) : (
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <label htmlFor={deviceSelectId} className="text-xs text-[var(--text-secondary)]">
                Device:
              </label>
              <select
                id={deviceSelectId}
                value={peerId}
                onChange={(e) => {
                  setPeerId(e.target.value);
                  void loadPeerRoots(e.target.value);
                }}
                className="flex-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]"
              >
                {devices.length === 0 && <option value="">No paired devices</option>}
                {devices.map((d) => (
                  <option key={d.deviceId} value={d.deviceId}>
                    {d.name} ({d.os})
                  </option>
                ))}
              </select>
              <button
                type="button"
                disabled={!peerId || loading}
                onClick={() => {
                  if (selectedFolder) {
                    void openRemoteFolder(selectedFolder, subPath);
                  } else if (peerId) {
                    void loadPeerRoots(peerId);
                  }
                }}
                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1.5 text-xs text-[var(--text-primary)] hover:bg-[var(--bg-elevated)]"
              >
                <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Refresh</span>
              </button>
            </div>

            {selectedFolder ? (
              <div className="space-y-2">
                <div className="flex items-center justify-between rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs">
                  <div className="mono truncate text-[var(--text-primary)]">
                    {selectedFolder.name}
                    {subPath ? ` / ${subPath}` : ''}
                  </div>
                  <button
                    type="button"
                    onClick={handleNavigateUp}
                    className="flex items-center gap-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  >
                    <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Up</span>
                  </button>
                </div>

                {entries.length === 0 ? (
                  <div className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-6 text-center text-xs text-[var(--text-secondary)]">
                    {loading ? 'Loading directory…' : 'Folder is empty.'}
                  </div>
                ) : (
                  <ul className="max-h-72 space-y-1.5 overflow-y-auto">
                    {entries.map((entry) => (
                      <li
                        key={entry.relPath}
                        className="flex items-center justify-between gap-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs"
                      >
                        <div className="flex min-w-0 flex-1 items-center gap-2.5">
                          {entry.isDir ? (
                            <Folder className="h-4 w-4 shrink-0 text-[var(--text-secondary)]" aria-hidden="true" />
                          ) : (
                            <FileText className="h-4 w-4 shrink-0 text-[var(--text-secondary)]" aria-hidden="true" />
                          )}
                          <div className="min-w-0">
                            <div className="truncate font-medium text-[var(--text-primary)]">{entry.name}</div>
                            {!entry.isDir && (
                              <div className="text-[11px] text-[var(--text-secondary)]">{formatBytes(entry.sizeBytes)}</div>
                            )}
                          </div>
                        </div>
                        {entry.isDir ? (
                          <button
                            type="button"
                            onClick={() => void openRemoteFolder(selectedFolder, entry.relPath)}
                            className="rounded border border-[var(--border-subtle)] px-2.5 py-1 text-[11px] text-[var(--text-primary)] hover:bg-[var(--bg-elevated)]"
                          >
                            Open
                          </button>
                        ) : (
                          <button
                            type="button"
                            disabled={pullingPath === entry.relPath}
                            onClick={() => void handlePullFile(entry)}
                            className="flex items-center gap-1 rounded bg-[var(--text-primary)] px-2.5 py-1 text-[11px] font-semibold text-[var(--bg-canvas)] disabled:opacity-50"
                          >
                            <Download className="h-3 w-3" aria-hidden="true" />
                            <span>{pullingPath === entry.relPath ? 'Pulling…' : 'Pull File'}</span>
                          </button>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            ) : roots.length === 0 ? (
              <div className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-6 text-center text-xs text-[var(--text-secondary)]">
                {loading
                  ? 'Querying paired device over mTLS…'
                  : 'No shared folders found on this device. Open Bridge on the other device → Remote Folders → Choose & Share Folder.'}
              </div>
            ) : (
              <ul className="space-y-2">
                {roots.map((r) => (
                  <li
                    key={r.id}
                    className="flex items-center justify-between rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs"
                  >
                    <div className="flex items-center gap-2.5">
                      <Folder className="h-4 w-4 text-[var(--text-secondary)]" aria-hidden="true" />
                      <span className="font-medium text-[var(--text-primary)]">{r.name}</span>
                    </div>
                    <button
                      type="button"
                      onClick={() => void openRemoteFolder(r, '')}
                      className="rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3 py-1 text-xs text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                    >
                      Browse
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
    </dialog>
  );
}
