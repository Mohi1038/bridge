import { useEffect, useMemo, useState } from 'react';
import {
  Archive,
  Code2,
  Copy,
  ExternalLink,
  FileText,
  FolderOpen,
  Image as ImageIcon,
  Inbox,
  Link2,
  Pin,
  Plus,
  RotateCcw,
  Search,
  StickyNote,
  Tag,
  Trash2,
} from 'lucide-react';
import { formatBytes, formatRelativeTime } from '../lib/format';
import type { AnalysisResult, InboxItem, InboxViewMode, TrustedDevice } from '../types';

interface InboxViewProps {
  items: InboxItem[];
  devices: TrustedDevice[];
  viewMode: InboxViewMode;
  kindFilter: string;
  deviceFilter: string;
  query: string;
  onChangeView: (view: InboxViewMode) => void;
  onChangeKind: (kind: string) => void;
  onChangeDevice: (deviceId: string) => void;
  onChangeQuery: (q: string) => void;
  onCreateNote: (title: string, body: string, tags: string[]) => Promise<void>;
  onTogglePin: (item: InboxItem) => Promise<void>;
  onToggleArchive: (item: InboxItem) => Promise<void>;
  onUpdateTags: (item: InboxItem, tags: string[]) => Promise<void>;
  onTrash: (item: InboxItem) => Promise<void>;
  onRestore: (item: InboxItem) => Promise<void>;
  onEmptyTrash: () => Promise<void>;
  onRevealFile: (path: string) => Promise<void>;
  onAnalyzeItem: (id: string) => Promise<AnalysisResult | null>;
  onFindRelated: (id: string) => Promise<InboxItem[]>;
}

const KIND_FILTERS = [
  { id: 'all', label: 'All' },
  { id: 'file', label: 'Files' },
  { id: 'image', label: 'Images' },
  { id: 'document', label: 'Docs' },
  { id: 'url', label: 'Links' },
  { id: 'note', label: 'Notes' },
  { id: 'code', label: 'Code' },
  { id: 'clipboard', label: 'Clips' },
];

const VIEW_TABS: { id: InboxViewMode; label: string }[] = [
  { id: 'all', label: 'Inbox' },
  { id: 'pinned', label: 'Pinned' },
  { id: 'archived', label: 'Archived' },
  { id: 'trash', label: 'Trash' },
];

function KindIcon({ kind }: { kind: string }) {
  const cls = 'h-3.5 w-3.5 shrink-0 text-[var(--text-secondary)]';
  switch (kind) {
    case 'image':
      return <ImageIcon className={cls} aria-hidden="true" />;
    case 'url':
      return <Link2 className={cls} aria-hidden="true" />;
    case 'code':
      return <Code2 className={cls} aria-hidden="true" />;
    case 'note':
      return <StickyNote className={cls} aria-hidden="true" />;
    case 'document':
    case 'text':
      return <FileText className={cls} aria-hidden="true" />;
    default:
      return <Inbox className={cls} aria-hidden="true" />;
  }
}

function isSafeHttpUrl(raw: string): boolean {
  try {
    const u = new URL(raw.trim());
    return u.protocol === 'http:' || u.protocol === 'https:';
  } catch {
    return false;
  }
}

export function InboxView({
  items,
  devices,
  viewMode,
  kindFilter,
  deviceFilter,
  query,
  onChangeView,
  onChangeKind,
  onChangeDevice,
  onChangeQuery,
  onCreateNote,
  onTogglePin,
  onToggleArchive,
  onUpdateTags,
  onTrash,
  onRestore,
  onEmptyTrash,
  onRevealFile,
  onAnalyzeItem,
  onFindRelated,
}: InboxViewProps) {
  const [selectedId, setSelectedId] = useState<string>('');
  const [composerOpen, setComposerOpen] = useState(false);
  const [noteTitle, setNoteTitle] = useState('');
  const [noteBody, setNoteBody] = useState('');
  const [noteTagsRaw, setNoteTagsRaw] = useState('');
  const [tagDraft, setTagDraft] = useState('');
  const [copiedId, setCopiedId] = useState('');
  const [analysis, setAnalysis] = useState<AnalysisResult | null>(null);
  const [related, setRelated] = useState<InboxItem[]>([]);

  const selected = useMemo(() => {
    if (!items.length) return null;
    return items.find((i) => i.id === selectedId) ?? items[0];
  }, [items, selectedId]);

  useEffect(() => {
    if (!selected?.id) {
      setAnalysis(null);
      setRelated([]);
      return;
    }
    let cancelled = false;
    void Promise.all([onAnalyzeItem(selected.id), onFindRelated(selected.id)]).then(([a, r]) => {
      if (!cancelled) {
        setAnalysis(a);
        setRelated(r ?? []);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [onAnalyzeItem, onFindRelated, selected?.id]);

  const handleSaveNote = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!noteBody.trim() && !noteTitle.trim()) return;
    const tags = noteTagsRaw
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    await onCreateNote(noteTitle, noteBody, tags);
    setNoteTitle('');
    setNoteBody('');
    setNoteTagsRaw('');
    setComposerOpen(false);
  };

  const handleAddTag = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected || !tagDraft.trim()) return;
    const next = Array.from(new Set([...selected.tags, tagDraft.trim().toLowerCase()]));
    await onUpdateTags(selected, next);
    setTagDraft('');
  };

  const handleRemoveTag = async (tag: string) => {
    if (!selected) return;
    await onUpdateTags(
      selected,
      selected.tags.filter((t) => t !== tag),
    );
  };

  const handleCopy = async (item: InboxItem) => {
    const val = item.body || item.localPath || item.title;
    await navigator.clipboard.writeText(val);
    setCopiedId(item.id);
    setTimeout(() => setCopiedId(''), 1500);
  };

  return (
    <div className="mx-auto flex h-full max-w-5xl flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">Inbox</h1>
          <p className="mt-1 text-xs text-[var(--text-secondary)]">
            Unified local collection across received files, links, notes, and shared clips
          </p>
        </div>

        <div className="flex items-center gap-2">
          <div className="flex rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-0.5">
            {VIEW_TABS.map((t) => (
              <button
                key={t.id}
                type="button"
                onClick={() => onChangeView(t.id)}
                className={`rounded px-2.5 py-1 text-xs font-medium ${
                  viewMode === t.id
                    ? 'bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                    : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                }`}
              >
                {t.label}
              </button>
            ))}
          </div>

          {viewMode === 'trash' ? (
            <button
              type="button"
              onClick={() => void onEmptyTrash()}
              disabled={items.length === 0}
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1.5 text-xs text-[var(--accent-danger)] hover:border-[var(--accent-danger)] disabled:opacity-40"
            >
              Empty Trash
            </button>
          ) : (
            <button
              type="button"
              onClick={() => setComposerOpen((v) => !v)}
              className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
            >
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              <span>New Note</span>
            </button>
          )}
        </div>
      </div>

      {composerOpen && (
        <form
          onSubmit={(e) => void handleSaveNote(e)}
          className="space-y-2.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4"
        >
          <input
            type="text"
            value={noteTitle}
            onChange={(e) => setNoteTitle(e.target.value)}
            placeholder="Title (optional — inferred from first line if empty)"
            className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
          />
          <textarea
            rows={3}
            value={noteBody}
            onChange={(e) => setNoteBody(e.target.value)}
            placeholder="Write a note, paste a URL, or store a snippet locally in Bridge Inbox..."
            className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
          />
          <div className="flex flex-wrap items-center justify-between gap-2">
            <input
              type="text"
              value={noteTagsRaw}
              onChange={(e) => setNoteTagsRaw(e.target.value)}
              placeholder="Tags (comma separated, e.g. reading, research)"
              className="min-w-56 flex-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
            />
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setComposerOpen(false)}
                className="rounded border border-[var(--border-subtle)] px-3 py-1.5 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              >
                Cancel
              </button>
              <button
                type="submit"
                className="rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
              >
                Save to Inbox
              </button>
            </div>
          </div>
        </form>
      )}

      {/* Search & Filters */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-52 flex-1">
          <Search
            className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--text-secondary)]"
            aria-hidden="true"
          />
          <input
            type="search"
            value={query}
            onChange={(e) => onChangeQuery(e.target.value)}
            placeholder="Search inbox titles, content, paths, or tags..."
            aria-label="Search inbox"
            className="w-full rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] py-1.5 pl-9 pr-3 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
          />
        </div>

        <select
          value={deviceFilter}
          onChange={(e) => onChangeDevice(e.target.value)}
          aria-label="Filter by source device"
          className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-xs text-[var(--text-primary)] focus:border-[var(--border-strong)] focus:outline-none"
        >
          <option value="">All devices</option>
          {devices
            .filter((d) => !d.revoked)
            .map((d) => (
              <option key={d.deviceId} value={d.deviceId}>
                {d.name}
              </option>
            ))}
        </select>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        {KIND_FILTERS.map((k) => (
          <button
            key={k.id}
            type="button"
            onClick={() => onChangeKind(k.id)}
            className={`rounded border px-2.5 py-1 text-[11px] font-medium ${
              kindFilter === k.id
                ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            {k.label}
          </button>
        ))}
      </div>

      {/* Master-Detail Workspace */}
      {items.length === 0 ? (
        <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-8 text-center text-xs text-[var(--text-secondary)]">
          {viewMode === 'trash'
            ? 'Trash is empty. Soft-deleted items stay here for 30 days before cleanup.'
            : 'No inbox items match the current view. Shared files, links, notes, and received clips appear here automatically.'}
        </div>
      ) : (
        <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 lg:grid-cols-12">
          {/* Timeline List */}
          <div className="space-y-1.5 overflow-y-auto pr-1 lg:col-span-5">
            {items.map((item) => {
              const isSelected = selected?.id === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setSelectedId(item.id)}
                  className={`flex w-full flex-col gap-1.5 rounded-md border p-3 text-left transition-colors ${
                    isSelected
                      ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)]'
                      : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-strong)]'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <KindIcon kind={item.kind} />
                      <span className="truncate text-xs font-medium text-[var(--text-primary)]">
                        {item.title}
                      </span>
                    </div>
                    {item.pinned && (
                      <Pin className="h-3 w-3 shrink-0 text-[var(--accent-warning)]" aria-label="Pinned" />
                    )}
                  </div>
                  <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--text-secondary)]">
                    <span className="truncate">
                      {item.sourceDeviceName || 'Local'} · {item.kind}
                    </span>
                    <span className="tabular-nums shrink-0">{formatRelativeTime(item.updatedAt)}</span>
                  </div>
                  {item.tags.length > 0 && (
                    <div className="flex flex-wrap gap-1 pt-0.5">
                      {item.tags.slice(0, 4).map((t) => (
                        <span
                          key={t}
                          className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]"
                        >
                          #{t}
                        </span>
                      ))}
                    </div>
                  )}
                </button>
              );
            })}
          </div>

          {/* Detail & Preview Pane */}
          {selected && (
            <div className="flex flex-col justify-between gap-4 overflow-y-auto rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-5 lg:col-span-7">
              <div className="space-y-4">
                <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--border-subtle)] pb-3">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex items-center gap-2 text-[11px] uppercase tracking-wider text-[var(--text-secondary)]">
                      <KindIcon kind={selected.kind} />
                      <span>{selected.kind}</span>
                      <span>·</span>
                      <span>{selected.sourceDeviceName || 'Local'}</span>
                    </div>
                    <h2 className="break-words text-sm font-semibold text-[var(--text-primary)]">
                      {selected.title}
                    </h2>
                  </div>

                  <div className="flex items-center gap-1.5">
                    {viewMode !== 'trash' && (
                      <>
                        <button
                          type="button"
                          onClick={() => void onTogglePin(selected)}
                          title={selected.pinned ? 'Unpin' : 'Pin'}
                          className={`rounded border p-1.5 text-xs ${
                            selected.pinned
                              ? 'border-[var(--accent-warning)] text-[var(--accent-warning)]'
                              : 'border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                          }`}
                        >
                          <Pin className="h-3.5 w-3.5" aria-hidden="true" />
                        </button>
                        <button
                          type="button"
                          onClick={() => void onToggleArchive(selected)}
                          title={selected.archived ? 'Unarchive' : 'Archive'}
                          className="rounded border border-[var(--border-subtle)] p-1.5 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                        >
                          <Archive className="h-3.5 w-3.5" aria-hidden="true" />
                        </button>
                        <button
                          type="button"
                          onClick={() => void onTrash(selected)}
                          title="Move to Trash"
                          className="rounded border border-[var(--border-subtle)] p-1.5 text-xs text-[var(--text-secondary)] hover:border-[var(--accent-danger)] hover:text-[var(--accent-danger)]"
                        >
                          <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                        </button>
                      </>
                    )}
                    {viewMode === 'trash' && (
                      <button
                        type="button"
                        onClick={() => void onRestore(selected)}
                        className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                      >
                        <RotateCcw className="h-3 w-3" aria-hidden="true" />
                        <span>Restore</span>
                      </button>
                    )}
                  </div>
                </div>

                {/* Body or File Preview */}
                {selected.body ? (
                  <pre
                    className={`max-h-72 overflow-auto whitespace-pre-wrap break-words rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs text-[var(--text-primary)] ${
                      selected.kind === 'code' ? 'mono' : ''
                    }`}
                  >
                    {selected.body}
                  </pre>
                ) : (
                  <div className="space-y-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
                    <div className="text-[var(--text-secondary)]">
                      Relative path:{' '}
                      <span className="mono text-[var(--text-primary)]">{selected.relPath || selected.title}</span>
                    </div>
                    {selected.localPath && (
                      <div className="text-[var(--text-secondary)]">
                        Saved path:{' '}
                        <span className="mono break-all text-[var(--text-primary)]">{selected.localPath}</span>
                      </div>
                    )}
                    <div className="text-[var(--text-secondary)]">
                      Size: <span className="tabular-nums text-[var(--text-primary)]">{formatBytes(selected.sizeBytes)}</span>
                      {selected.sha256 ? (
                        <>
                          {' · '}SHA-256:{' '}
                          <span className="mono text-[var(--text-primary)]">{selected.sha256.slice(0, 16)}…</span>
                        </>
                      ) : null}
                    </div>
                  </div>
                )}

                {/* Tags Editor */}
                <div className="space-y-2">
                  <div className="flex items-center gap-1.5 text-[11px] font-medium text-[var(--text-secondary)]">
                    <Tag className="h-3 w-3" aria-hidden="true" />
                    <span>Tags</span>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {selected.tags.map((t) => (
                      <span
                        key={t}
                        className="inline-flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-2 py-0.5 text-[11px] text-[var(--text-primary)]"
                      >
                        <span>#{t}</span>
                        <button
                          type="button"
                          onClick={() => void handleRemoveTag(t)}
                          aria-label={`Remove tag ${t}`}
                          className="text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                        >
                          ×
                        </button>
                      </span>
                    ))}
                    {viewMode !== 'trash' && (
                      <form onSubmit={(e) => void handleAddTag(e)} className="inline-flex items-center gap-1">
                        <input
                          type="text"
                          value={tagDraft}
                          onChange={(e) => setTagDraft(e.target.value)}
                          placeholder="+ tag"
                          className="w-24 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-2 py-0.5 text-[11px] text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
                        />
                      </form>
                    )}
                  </div>
                </div>

                {/* Local Entity Recognition & Suggested Tags */}
                {analysis &&
                  (analysis.emails.length > 0 ||
                    analysis.phones.length > 0 ||
                    analysis.dates.length > 0 ||
                    analysis.suggestedTags.some((t) => !selected.tags.includes(t))) && (
                    <div className="space-y-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
                      <div className="text-[11px] font-medium text-[var(--text-secondary)]">
                        Detected Locally
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {analysis.emails.map((em) => (
                          <button
                            key={em}
                            type="button"
                            onClick={() => void navigator.clipboard.writeText(em)}
                            className="rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2 py-0.5 text-[11px] text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                            title="Copy email"
                          >
                            {em}
                          </button>
                        ))}
                        {analysis.phones.map((ph) => (
                          <button
                            key={ph}
                            type="button"
                            onClick={() => void navigator.clipboard.writeText(ph)}
                            className="rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2 py-0.5 text-[11px] text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                            title="Copy phone"
                          >
                            {ph}
                          </button>
                        ))}
                        {analysis.dates.map((dt) => (
                          <span
                            key={dt}
                            className="rounded border border-[var(--border-subtle)] px-2 py-0.5 text-[11px] text-[var(--text-secondary)]"
                          >
                            {dt}
                          </span>
                        ))}
                        {analysis.suggestedTags
                          .filter((t) => !selected.tags.includes(t))
                          .map((t) => (
                            <button
                              key={t}
                              type="button"
                              onClick={() => void onUpdateTags(selected, [...selected.tags, t])}
                              className="rounded border border-dashed border-[var(--border-subtle)] px-2 py-0.5 text-[11px] text-[var(--accent-success)] hover:border-[var(--accent-success)]"
                            >
                              + #{t}
                            </button>
                          ))}
                      </div>
                    </div>
                  )}

                {/* Related Items */}
                {related.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="text-[11px] font-medium text-[var(--text-secondary)]">
                      Related in Inbox
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {related.map((rel) => (
                        <button
                          key={rel.id}
                          type="button"
                          onClick={() => setSelectedId(rel.id)}
                          className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-2 py-1 text-[11px] text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                        >
                          {rel.title}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>

              {/* Action Footer */}
              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] pt-3">
                <span className="tabular-nums text-[11px] text-[var(--text-secondary)]">
                  Updated {formatRelativeTime(selected.updatedAt)}
                </span>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => void handleCopy(selected)}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <Copy className="h-3 w-3" aria-hidden="true" />
                    <span>{copiedId === selected.id ? 'Copied' : 'Copy'}</span>
                  </button>
                  {selected.kind === 'url' && isSafeHttpUrl(selected.body) && (
                    <a
                      href={selected.body.trim()}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                    >
                      <ExternalLink className="h-3 w-3" aria-hidden="true" />
                      <span>Open Link</span>
                    </a>
                  )}
                  {selected.localPath && (
                    <button
                      type="button"
                      onClick={() => void onRevealFile(selected.localPath)}
                      className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-2.5 py-1 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
                    >
                      <FolderOpen className="h-3 w-3" aria-hidden="true" />
                      <span>Reveal File</span>
                    </button>
                  )}
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
