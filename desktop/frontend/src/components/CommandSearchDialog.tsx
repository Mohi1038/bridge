import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  ArrowRight,
  Clipboard,
  FileUp,
  Inbox,
  Laptop,
  Search,
  Share2,
  X,
  Zap,
} from 'lucide-react';
import { formatRelativeTime } from '../lib/format';
import type { SearchResult, SearchSourceType } from '../types';

export interface CommandAction {
  id: string;
  label: string;
  subtitle?: string;
  shortcut?: string;
  keywords?: string[];
  icon?: ReactNode;
  onSelect: () => void;
}

interface CommandSearchDialogProps {
  open: boolean;
  onClose: () => void;
  onQuery: (query: string, sourceType: SearchSourceType) => Promise<SearchResult[]>;
  onSelectResult: (result: SearchResult) => void;
  actions?: CommandAction[];
}

type PaletteEntry =
  | { kind: 'action'; action: CommandAction }
  | { kind: 'result'; hit: SearchResult };

const SOURCE_FILTERS: { id: SearchSourceType; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'inbox', label: 'Inbox' },
  { id: 'handoff', label: 'Handoff' },
  { id: 'transfer', label: 'Transfers' },
  { id: 'clipboard', label: 'Clipboard' },
  { id: 'device', label: 'Devices' },
];

function SourceIcon({ source }: { source: string }) {
  const cls = 'h-3.5 w-3.5 shrink-0 text-[var(--text-secondary)]';
  switch (source) {
    case 'inbox':
      return <Inbox className={cls} aria-hidden="true" />;
    case 'handoff':
      return <Share2 className={cls} aria-hidden="true" />;
    case 'transfer':
      return <FileUp className={cls} aria-hidden="true" />;
    case 'clipboard':
      return <Clipboard className={cls} aria-hidden="true" />;
    default:
      return <Laptop className={cls} aria-hidden="true" />;
  }
}

export function CommandSearchDialog({
  open,
  onClose,
  onQuery,
  onSelectResult,
  actions = [],
}: CommandSearchDialogProps) {
  const [query, setQuery] = useState('');
  const [sourceType, setSourceType] = useState<SearchSourceType>('all');
  const [results, setResults] = useState<SearchResult[]>([]);
  const [activeIndex, setActiveIndex] = useState(0);
  const dialogRef = useRef<HTMLDialogElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const isCommandMode = query.trimStart().startsWith('>');
  const normalizedQuery = query.trimStart().replace(/^>\s*/, '').trim().toLowerCase();

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open) {
      if (!dialog.open) {
        dialog.showModal();
      }
      setQuery('');
      setActiveIndex(0);
      requestAnimationFrame(() => inputRef.current?.focus());
    } else if (dialog.open) {
      dialog.close();
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    if (isCommandMode) {
      setResults([]);
      setActiveIndex(0);
      return;
    }
    let cancelled = false;
    void onQuery(query, sourceType).then((hits) => {
      if (!cancelled) {
        setResults(hits ?? []);
        setActiveIndex(0);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [open, query, sourceType, isCommandMode, onQuery]);

  const filteredActions = useMemo(() => {
    if (!isCommandMode && sourceType !== 'all') return [];
    if (!normalizedQuery) return actions;
    return actions.filter((action) => {
      const hay = [
        action.label,
        action.subtitle ?? '',
        action.shortcut ?? '',
        ...(action.keywords ?? []),
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(normalizedQuery);
    });
  }, [actions, isCommandMode, normalizedQuery, sourceType]);

  const combinedEntries = useMemo<PaletteEntry[]>(() => {
    const actionEntries: PaletteEntry[] = filteredActions.map((action) => ({
      kind: 'action',
      action,
    }));
    if (isCommandMode) return actionEntries;
    const hitEntries: PaletteEntry[] = results.map((hit) => ({
      kind: 'result',
      hit,
    }));
    return [...actionEntries, ...hitEntries];
  }, [filteredActions, isCommandMode, results]);

  useEffect(() => {
    setActiveIndex((idx) => {
      if (combinedEntries.length === 0) return 0;
      return idx >= combinedEntries.length ? 0 : idx;
    });
  }, [combinedEntries.length]);

  const activateEntry = (entry: PaletteEntry) => {
    if (entry.kind === 'action') {
      onClose();
      entry.action.onSelect();
    } else {
      onSelectResult(entry.hit);
      onClose();
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActiveIndex((idx) =>
        combinedEntries.length ? (idx + 1) % combinedEntries.length : 0,
      );
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActiveIndex((idx) =>
        combinedEntries.length ? (idx - 1 + combinedEntries.length) % combinedEntries.length : 0,
      );
    } else if (e.key === 'Enter' && combinedEntries[activeIndex]) {
      e.preventDefault();
      activateEntry(combinedEntries[activeIndex]);
    }
  };

  const handleDialogClick = (e: React.MouseEvent<HTMLDialogElement>) => {
    const dialog = dialogRef.current;
    if (!dialog || e.target !== dialog) return;
    const rect = dialog.getBoundingClientRect();
    const inside =
      e.clientX >= rect.left &&
      e.clientX <= rect.right &&
      e.clientY >= rect.top &&
      e.clientY <= rect.bottom;
    if (!inside) {
      onClose();
    }
  };

  const actionCount = filteredActions.length;

  return (
    <dialog
      ref={dialogRef}
      aria-label="Universal Search and Command Palette"
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={handleDialogClick}
      onKeyDown={handleKeyDown}
      className="mx-auto mt-20 w-[calc(100%-2rem)] max-w-2xl overflow-hidden rounded-lg border border-[var(--border-strong)] bg-[var(--bg-surface)] p-0 text-[var(--text-primary)] shadow-2xl backdrop:bg-black/70 backdrop:backdrop-blur-[2px]"
    >
      <div className="flex items-center gap-2 border-b border-[var(--border-subtle)] px-4 py-3">
        <Search className="h-4 w-4 text-[var(--text-secondary)]" aria-hidden="true" />
        <input
          ref={inputRef}
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search or type > for commands..."
          aria-label="Universal Search or command query"
          className="flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:outline-none"
        />
        <kbd className="hidden rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)] sm:inline">
          ESC
        </kbd>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close Command Palette"
          className="rounded p-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-4 py-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {SOURCE_FILTERS.map((f) => (
            <button
              key={f.id}
              type="button"
              onClick={() => setSourceType(f.id)}
              className={`rounded border px-2 py-0.5 text-[11px] font-medium ${
                sourceType === f.id && !isCommandMode
                  ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                  : 'border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              {f.label}
            </button>
          ))}
        </div>
        <span className="text-[10px] text-[var(--text-secondary)]">
          ↑↓ navigate · ↵ run · &gt; commands
        </span>
      </div>

      <div className="max-h-96 overflow-y-auto p-2">
        {combinedEntries.length === 0 ? (
          <div className="px-4 py-8 text-center text-xs text-[var(--text-secondary)]">
            {isCommandMode
              ? 'No matching commands.'
              : 'No matching commands or records in the local FTS5 index.'}
          </div>
        ) : (
          <div className="space-y-2">
            {filteredActions.length > 0 && (
              <div>
                <div className="px-3 pb-1 pt-1 text-[10px] font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                  Quick Actions
                </div>
                {filteredActions.map((action, idx) => {
                  const active = idx === activeIndex;
                  return (
                    <button
                      key={`action:${action.id}`}
                      type="button"
                      onClick={() => activateEntry({ kind: 'action', action })}
                      onMouseEnter={() => setActiveIndex(idx)}
                      className={`flex w-full items-center justify-between gap-3 rounded-md px-3 py-2 text-left ${
                        active ? 'bg-[var(--bg-elevated)]' : 'hover:bg-[var(--bg-canvas)]'
                      }`}
                    >
                      <div className="flex min-w-0 items-center gap-2.5">
                        <span className="shrink-0 text-[var(--text-secondary)]">
                          {action.icon ?? <Zap className="h-3.5 w-3.5" aria-hidden="true" />}
                        </span>
                        <div className="min-w-0">
                          <div className="truncate text-xs font-medium text-[var(--text-primary)]">
                            {action.label}
                          </div>
                          {action.subtitle && (
                            <div className="truncate text-[11px] text-[var(--text-secondary)]">
                              {action.subtitle}
                            </div>
                          )}
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-2 text-[11px] text-[var(--text-secondary)]">
                        {action.shortcut && (
                          <kbd className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]">
                            {action.shortcut}
                          </kbd>
                        )}
                        <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
                      </div>
                    </button>
                  );
                })}
              </div>
            )}

            {!isCommandMode && results.length > 0 && (
              <div>
                <div className="px-3 pb-1 pt-1 text-[10px] font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                  Search Results
                </div>
                {results.map((hit, hitIdx) => {
                  const idx = actionCount + hitIdx;
                  const active = idx === activeIndex;
                  return (
                    <button
                      key={`${hit.sourceType}:${hit.id}`}
                      type="button"
                      onClick={() => activateEntry({ kind: 'result', hit })}
                      onMouseEnter={() => setActiveIndex(idx)}
                      className={`flex w-full items-center justify-between gap-3 rounded-md px-3 py-2.5 text-left ${
                        active ? 'bg-[var(--bg-elevated)]' : 'hover:bg-[var(--bg-canvas)]'
                      }`}
                    >
                      <div className="flex min-w-0 items-start gap-2.5">
                        <div className="mt-0.5">
                          <SourceIcon source={hit.sourceType} />
                        </div>
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="truncate text-xs font-medium text-[var(--text-primary)]">
                              {hit.title}
                            </span>
                            <span className="rounded border border-[var(--border-subtle)] px-1.5 py-0.5 text-[10px] uppercase text-[var(--text-secondary)]">
                              {hit.sourceType}
                            </span>
                          </div>
                          {hit.snippet && (
                            <div className="mt-0.5 truncate text-[11px] text-[var(--text-secondary)]">
                              {hit.snippet}
                            </div>
                          )}
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-2 text-[11px] text-[var(--text-secondary)]">
                        <span className="tabular-nums">{formatRelativeTime(hit.createdAt)}</span>
                        <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
                      </div>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </div>
    </dialog>
  );
}
