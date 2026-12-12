import { useState } from 'react';
import {
  ArrowDownLeft,
  ArrowUpRight,
  Copy,
  ExternalLink,
  Inbox,
  Plus,
  Share2,
  X,
} from 'lucide-react';
import { formatRelativeTime } from '../lib/format';
import type { HandoffPackage, TrustedDevice } from '../types';

interface HandoffViewProps {
  handoffs: HandoffPackage[];
  devices: TrustedDevice[];
  defaultDeviceId: string;
  onSend: (
    deviceId: string,
    contentType: string,
    title: string,
    url: string,
    selectedText: string,
    note: string,
    fileRef: string,
    tags: string[],
  ) => Promise<void>;
  onOpen: (id: string) => Promise<void>;
  onSaveToInbox: (id: string) => Promise<void>;
  onDismiss: (id: string) => Promise<void>;
}

export function HandoffView({
  handoffs,
  devices,
  defaultDeviceId,
  onSend,
  onOpen,
  onSaveToInbox,
  onDismiss,
}: HandoffViewProps) {
  const [composerOpen, setComposerOpen] = useState(false);
  const [targetId, setTargetId] = useState(defaultDeviceId || devices[0]?.deviceId || '');
  const [title, setTitle] = useState('');
  const [url, setUrl] = useState('');
  const [selectedText, setSelectedText] = useState('');
  const [note, setNote] = useState('');
  const [tagsRaw, setTagsRaw] = useState('');
  const [error, setError] = useState('');
  const [copiedId, setCopiedId] = useState('');
  const [savedInboxId, setSavedInboxId] = useState('');

  const effectiveTarget = targetId || defaultDeviceId || devices[0]?.deviceId || '';

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (!effectiveTarget) {
      setError('Select a paired target device first.');
      return;
    }
    const trimmedUrl = url.trim();
    if (trimmedUrl && !/^https?:\/\//i.test(trimmedUrl)) {
      setError('Only http:// and https:// URLs are permitted for Handoff.');
      return;
    }
    const tags = tagsRaw
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      await onSend(
        effectiveTarget,
        trimmedUrl ? 'url' : 'context',
        title.trim(),
        trimmedUrl,
        selectedText.trim(),
        note.trim(),
        '',
        tags,
      );
      setTitle('');
      setUrl('');
      setSelectedText('');
      setNote('');
      setTagsRaw('');
      setComposerOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to send handoff');
    }
  };

  const handleCopy = async (pkg: HandoffPackage) => {
    const val = [pkg.title, pkg.url, pkg.selectedText, pkg.note].filter(Boolean).join('\n');
    await navigator.clipboard.writeText(val);
    setCopiedId(pkg.id);
    setTimeout(() => setCopiedId(''), 1500);
  };

  const handleSave = async (pkg: HandoffPackage) => {
    await onSaveToInbox(pkg.id);
    setSavedInboxId(pkg.id);
    setTimeout(() => setSavedInboxId(''), 1800);
  };

  return (
    <div className="mx-auto max-w-4xl space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">Handoff</h1>
          <p className="mt-1 text-xs text-[var(--text-secondary)]">
            Send structured browser links, selected excerpts, and context notes to continue on another device
          </p>
        </div>
        <button
          type="button"
          onClick={() => setComposerOpen((v) => !v)}
          className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
        >
          <Plus className="h-3.5 w-3.5" aria-hidden="true" />
          <span>New Handoff</span>
        </button>
      </div>

      {composerOpen && (
        <form
          onSubmit={(e) => void handleSubmit(e)}
          className="space-y-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4"
        >
          {error && (
            <div className="rounded border border-[var(--accent-danger)]/50 bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--accent-danger)]">
              {error}
            </div>
          )}
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <select
              value={effectiveTarget}
              onChange={(e) => setTargetId(e.target.value)}
              aria-label="Target device"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] focus:border-[var(--border-strong)] focus:outline-none"
            >
              <option value="">Select target device...</option>
              {devices
                .filter((d) => !d.revoked)
                .map((d) => (
                  <option key={d.deviceId} value={d.deviceId}>
                    {d.name} ({d.os})
                  </option>
                ))}
            </select>
            <input
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Title (e.g. Research paper or PR)"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
            />
          </div>
          <input
            type="url"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://... (optional; http/https only)"
            className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
          />
          <textarea
            rows={2}
            value={selectedText}
            onChange={(e) => setSelectedText(e.target.value)}
            placeholder="Selected excerpt or quote (optional)"
            className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
          />
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <input
              type="text"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="Personal note (optional)"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
            />
            <input
              type="text"
              value={tagsRaw}
              onChange={(e) => setTagsRaw(e.target.value)}
              placeholder="Tags (comma separated)"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
            />
          </div>
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setComposerOpen(false)}
              className="rounded border border-[var(--border-subtle)] px-3 py-1.5 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            >
              Cancel
            </button>
            <button
              type="submit"
              className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
            >
              <Share2 className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Send Handoff</span>
            </button>
          </div>
        </form>
      )}

      {handoffs.length === 0 ? (
        <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-8 text-center text-xs text-[var(--text-secondary)]">
          No active handoffs yet. Share a link or context package from Android or click New Handoff above.
        </div>
      ) : (
        <div className="space-y-2.5">
          {handoffs.map((pkg) => (
            <div
              key={pkg.id}
              className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4"
            >
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex items-center gap-2 text-[11px] text-[var(--text-secondary)]">
                    {pkg.direction === 'receive' ? (
                      <ArrowDownLeft className="h-3.5 w-3.5 text-[var(--accent-success)]" aria-hidden="true" />
                    ) : (
                      <ArrowUpRight className="h-3.5 w-3.5 text-[var(--text-secondary)]" aria-hidden="true" />
                    )}
                    <span>{pkg.direction === 'receive' ? `From ${pkg.sourceDeviceName}` : 'Sent from this device'}</span>
                    <span>·</span>
                    <span className="tabular-nums">{formatRelativeTime(pkg.updatedAt)}</span>
                    {pkg.status === 'opened' && (
                      <span className="rounded border border-[var(--border-subtle)] px-1.5 py-0.5 text-[10px]">
                        Opened
                      </span>
                    )}
                  </div>
                  <h2 className="break-words text-sm font-semibold text-[var(--text-primary)]">{pkg.title}</h2>
                </div>
                <button
                  type="button"
                  onClick={() => void onDismiss(pkg.id)}
                  title="Dismiss handoff"
                  className="rounded p-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                >
                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </div>

              {pkg.url && (
                <div className="mono mt-2 truncate text-xs text-[var(--text-secondary)]">{pkg.url}</div>
              )}
              {pkg.selectedText && (
                <blockquote className="mt-2 border-l-2 border-[var(--border-strong)] pl-3 text-xs text-[var(--text-primary)]">
                  {pkg.selectedText}
                </blockquote>
              )}
              {pkg.note && <p className="mt-2 text-xs text-[var(--text-secondary)]">Note: {pkg.note}</p>}

              <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] pt-3">
                <div className="flex flex-wrap gap-1">
                  {pkg.tags.map((t) => (
                    <span
                      key={t}
                      className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]"
                    >
                      #{t}
                    </span>
                  ))}
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => void handleCopy(pkg)}
                    className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <Copy className="h-3 w-3" aria-hidden="true" />
                    <span>{copiedId === pkg.id ? 'Copied' : 'Copy'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleSave(pkg)}
                    className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <Inbox className="h-3 w-3" aria-hidden="true" />
                    <span>{savedInboxId === pkg.id ? 'Saved' : 'Save to Inbox'}</span>
                  </button>
                  {(pkg.url || pkg.fileRef) && (
                    <button
                      type="button"
                      onClick={() => void onOpen(pkg.id)}
                      className="flex items-center gap-1 rounded bg-[var(--text-primary)] px-2.5 py-1 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
                    >
                      <ExternalLink className="h-3 w-3" aria-hidden="true" />
                      <span>{pkg.url ? 'Open in Browser' : 'Reveal File'}</span>
                    </button>
                  )}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
