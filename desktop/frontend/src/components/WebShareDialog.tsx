import { useCallback, useEffect, useId, useState } from 'react';
import { Check, Copy, ExternalLink, FileUp, Lock, QrCode, Trash2, Upload, X } from 'lucide-react';
import { bridgeApi } from '../lib/bridgeApi';
import { formatBytes } from '../lib/format';
import type { ShareLink } from '../types';
import { QrPreview } from './QrPreview';

interface WebShareDialogProps {
  open: boolean;
  onClose: () => void;
  initialMode?: 'download' | 'receive';
  initialPaths?: string[];
}

export function WebShareDialog({
  open,
  onClose,
  initialMode = 'download',
  initialPaths = [],
}: WebShareDialogProps) {
  const titleId = useId();
  const titleInputId = useId();
  const pinInputId = useId();
  const ttlSelectId = useId();
  const maxUsesSelectId = useId();
  const noteInputId = useId();

  const [mode, setMode] = useState<'download' | 'receive'>(initialMode);
  const [paths, setPaths] = useState<string[]>(initialPaths);
  const [textContent, setTextContent] = useState('');
  const [customTitle, setCustomTitle] = useState('');
  const [pin, setPin] = useState('');
  const [ttlMinutes, setTtlMinutes] = useState(30);
  const [maxUses, setMaxUses] = useState(0);

  const [links, setLinks] = useState<ShareLink[]>([]);
  const [activeLink, setActiveLink] = useState<ShareLink | null>(null);
  const [copiedId, setCopiedId] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const loadLinks = useCallback(async () => {
    try {
      const list = await bridgeApi.listShareLinks();
      setLinks(list ?? []);
    } catch {
      // Ignore preview-mode absence
    }
  }, []);

  useEffect(() => {
    if (open) {
      setMode(initialMode);
      if (initialPaths.length > 0) setPaths(initialPaths);
      void loadLinks();
    }
  }, [initialMode, initialPaths, loadLinks, open]);

  useEffect(() => {
    const rt = window.runtime;
    if (!rt || !open) return;
    return rt.EventsOn('webshare:updated', () => {
      void loadLinks();
    });
  }, [loadLinks, open]);

  const handlePickFiles = async () => {
    setError('');
    try {
      const picked = await bridgeApi.pickShareFiles();
      if (picked && picked.length > 0) {
        setPaths((prev) => Array.from(new Set([...prev, ...picked])));
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to select files');
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const created = await bridgeApi.createShareLink({
        mode,
        title: customTitle.trim(),
        paths: mode === 'download' ? paths : [],
        textContent: mode === 'download' ? textContent : '',
        pin: pin.trim(),
        ttlMinutes,
        maxUses,
      });
      setActiveLink(created);
      setPaths([]);
      setTextContent('');
      setCustomTitle('');
      setPin('');
      await loadLinks();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create temporary link');
    } finally {
      setBusy(false);
    }
  };

  const handleRevoke = async (id: string) => {
    setError('');
    try {
      await bridgeApi.revokeShareLink(id);
      if (activeLink?.id === id) {
        setActiveLink(null);
      }
      await loadLinks();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to revoke link');
    }
  };

  const handleCopyUrl = async (id: string, url: string) => {
    await navigator.clipboard.writeText(url);
    setCopiedId(id);
    setTimeout(() => setCopiedId(''), 1800);
  };

  const now = Date.now();
  const activeLinks = links.filter((l) => !l.revoked && l.expiresAt > now && (l.maxUses === 0 || l.usedCount < l.maxUses));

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
        onClose();
      }}
      className="max-w-[600px]"
    >
      <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
        <div>
          <h1 id={titleId} className="text-base font-semibold text-[var(--text-primary)]">
            Temporary LAN Share &amp; Browser Drop
          </h1>
          <p className="text-xs text-[var(--text-secondary)]">
            Share with iPhones, iPads, or guests on your Wi-Fi—no app required. Listener closes automatically when links expire.
          </p>
        </div>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close temporary share dialog"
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
              setMode('download');
              setActiveLink(null);
            }}
            className={`flex items-center justify-center gap-2 rounded border px-3 py-2 text-xs font-medium ${
              mode === 'download'
                ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                : 'border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            <QrCode className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Share Files / Note via QR</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setMode('receive');
              setActiveLink(null);
            }}
            className={`flex items-center justify-center gap-2 rounded border px-3 py-2 text-xs font-medium ${
              mode === 'receive'
                ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                : 'border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            <Upload className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Browser Receiver (Drop to Me)</span>
          </button>
        </div>

        {error && (
          <div role="alert" className="rounded border border-[var(--accent-danger)]/60 bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--accent-danger)]">
            {error}
          </div>
        )}

        {activeLink ? (
          <div className="space-y-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4">
            <div className="flex flex-col items-center gap-3 sm:flex-row sm:items-start">
              <QrPreview value={activeLink.url} size={164} />
              <div className="min-w-0 flex-1 space-y-2">
                <div className="flex items-center gap-2">
                  <span className="rounded border border-[var(--accent-success)]/50 px-1.5 py-0.5 text-[10px] font-medium text-[var(--accent-success)]">
                    {activeLink.mode === 'receive' ? 'BROWSER RECEIVER' : 'DOWNLOAD LINK'}
                  </span>
                  {activeLink.hasPin && (
                    <span className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]">
                      <Lock className="h-2.5 w-2.5" aria-hidden="true" />
                      PIN Protected
                    </span>
                  )}
                </div>
                <div className="truncate text-sm font-semibold text-[var(--text-primary)]">{activeLink.title}</div>
                <div className="mono break-all rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]">
                  {activeLink.url}
                </div>
                <div className="flex flex-wrap items-center gap-2 pt-1">
                  <button
                    type="button"
                    onClick={() => void handleCopyUrl(activeLink.id, activeLink.url)}
                    className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-semibold text-[var(--bg-canvas)]"
                  >
                    {copiedId === activeLink.id ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                    <span>{copiedId === activeLink.id ? 'Copied' : 'Copy Link'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => void bridgeApi.openSafeURL(activeLink.url)}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] px-2.5 py-1.5 text-xs text-[var(--text-primary)] hover:bg-[var(--bg-elevated)]"
                  >
                    <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Preview</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleRevoke(activeLink.id)}
                    className="flex items-center gap-1.5 rounded border border-[var(--accent-danger)]/50 px-2.5 py-1.5 text-xs text-[var(--accent-danger)] hover:bg-[var(--bg-elevated)]"
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Revoke</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setActiveLink(null)}
                    className="ml-auto text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  >
                    + Create Another
                  </button>
                </div>
              </div>
            </div>
          </div>
        ) : (
          <form onSubmit={handleCreate} className="space-y-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4">
            {mode === 'download' && (
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium text-[var(--text-primary)]">Files to share</span>
                  <button
                    type="button"
                    onClick={() => void handlePickFiles()}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <FileUp className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Select Files</span>
                  </button>
                </div>
                {paths.length > 0 && (
                  <ul className="max-h-28 space-y-1 overflow-y-auto rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-2 text-xs">
                    {paths.map((p) => (
                      <li key={p} className="flex items-center justify-between gap-2">
                        <span className="mono truncate text-[var(--text-primary)]">{p.split(/[\\/]/).pop()}</span>
                        <button
                          type="button"
                          onClick={() => setPaths((prev) => prev.filter((x) => x !== p))}
                          className="text-[var(--text-secondary)] hover:text-[var(--accent-danger)]"
                        >
                          Remove
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
                <div>
                  <label htmlFor={noteInputId} className="mb-1 block text-xs text-[var(--text-secondary)]">
                    Optional note or link text
                  </label>
                  <textarea
                    id={noteInputId}
                    rows={2}
                    value={textContent}
                    onChange={(e) => setTextContent(e.target.value)}
                    placeholder="Include text or a URL alongside shared files…"
                    className="w-full resize-y rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 text-xs text-[var(--text-primary)]"
                  />
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label htmlFor={titleInputId} className="mb-1 block text-xs text-[var(--text-secondary)]">
                  Link label (optional)
                </label>
                <input
                  id={titleInputId}
                  type="text"
                  value={customTitle}
                  onChange={(e) => setCustomTitle(e.target.value)}
                  placeholder={mode === 'receive' ? 'iPhone Photo Drop' : 'Auto from filename'}
                  className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]"
                />
              </div>
              <div>
                <label htmlFor={pinInputId} className="mb-1 block text-xs text-[var(--text-secondary)]">
                  Optional PIN protection
                </label>
                <input
                  id={pinInputId}
                  type="password"
                  value={pin}
                  onChange={(e) => setPin(e.target.value)}
                  placeholder="Leave blank for instant QR open"
                  className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]"
                />
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label htmlFor={ttlSelectId} className="mb-1 block text-xs text-[var(--text-secondary)]">
                  Expires after
                </label>
                <select
                  id={ttlSelectId}
                  value={ttlMinutes}
                  onChange={(e) => setTtlMinutes(Number(e.target.value))}
                  className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]"
                >
                  <option value={15}>15 minutes</option>
                  <option value={30}>30 minutes</option>
                  <option value={60}>1 hour</option>
                  <option value={1440}>24 hours</option>
                </select>
              </div>
              <div>
                <label htmlFor={maxUsesSelectId} className="mb-1 block text-xs text-[var(--text-secondary)]">
                  {mode === 'receive' ? 'Max uploads' : 'Max downloads'}
                </label>
                <select
                  id={maxUsesSelectId}
                  value={maxUses}
                  onChange={(e) => setMaxUses(Number(e.target.value))}
                  className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)]"
                >
                  <option value={0}>Unlimited until expiry</option>
                  <option value={1}>1 (Burn after first use)</option>
                  <option value={5}>5 uses</option>
                  <option value={10}>10 uses</option>
                </select>
              </div>
            </div>

            <div className="flex justify-end pt-1">
              <button
                type="submit"
                disabled={busy}
                className="rounded bg-[var(--text-primary)] px-4 py-1.5 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90 disabled:opacity-50"
              >
                {busy ? 'Generating…' : mode === 'receive' ? 'Start Browser Receiver QR' : 'Create Expiring QR Link'}
              </button>
            </div>
          </form>
        )}

        {activeLinks.length > 0 && (
          <div className="space-y-2">
            <div className="text-[11px] font-medium uppercase tracking-wider text-[var(--text-secondary)]">
              Active LAN Links ({activeLinks.length})
            </div>
            <div className="space-y-1.5">
              {activeLinks.map((l) => {
                const remMin = Math.max(1, Math.ceil((l.expiresAt - now) / 60000));
                const totalSize = (l.files ?? []).reduce((acc, f) => acc + f.sizeBytes, 0);
                return (
                  <div
                    key={l.id}
                    className="flex items-center justify-between gap-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={() => setActiveLink(l)}
                          className="truncate font-medium text-[var(--text-primary)] hover:underline"
                        >
                          {l.title}
                        </button>
                        {l.hasPin && <Lock className="h-3 w-3 shrink-0 text-[var(--text-secondary)]" aria-hidden="true" />}
                      </div>
                      <div className="text-[11px] text-[var(--text-secondary)]">
                        {l.mode === 'receive' ? 'Receiver' : `${l.files?.length ?? 0} file(s) · ${formatBytes(totalSize)}`}
                        {' · '}
                        {l.usedCount}
                        {l.maxUses > 0 ? `/${l.maxUses}` : ''} used · {remMin}m left
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => setActiveLink(l)}
                        className="rounded border border-[var(--border-subtle)] px-2 py-1 text-[11px] text-[var(--text-primary)] hover:bg-[var(--bg-elevated)]"
                      >
                        QR
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleCopyUrl(l.id, l.url)}
                        className="rounded border border-[var(--border-subtle)] px-2 py-1 text-[11px] text-[var(--text-primary)] hover:bg-[var(--bg-elevated)]"
                      >
                        {copiedId === l.id ? 'Copied' : 'Copy'}
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleRevoke(l.id)}
                        className="rounded border border-[var(--accent-danger)]/50 px-2 py-1 text-[11px] text-[var(--accent-danger)] hover:bg-[var(--bg-elevated)]"
                      >
                        Revoke
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </dialog>
  );
}
