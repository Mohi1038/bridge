import { useEffect, useRef, useState } from 'react';
import {
  ArrowRight,
  Clipboard,
  FileUp,
  Inbox,
  Laptop,
  Search,
  Share2,
  X,
} from 'lucide-react';
import { formatRelativeTime } from '../lib/format';
import type { SearchResult, SearchSourceType } from '../types';

interface CommandSearchDialogProps {
  open: boolean;
  onClose: () => void;
  onQuery: (query: string, sourceType: SearchSourceType) => Promise<SearchResult[]>;
  onSelectResult: (result: SearchResult) => void;
}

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
}: CommandSearchDialogProps) {
  const [query, setQuery] = useState('');
  const [sourceType, setSourceType] = useState<SearchSourceType>('all');
  const [results, setResults] = useState<SearchResult[]>([]);
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setTimeout(() => inputRef.current?.focus(), 20);
  }, [open]);

  useEffect(() => {
    if (!open) return;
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
  }, [open, query, sourceType, onQuery]);

  if (!open) return null;

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActiveIndex((idx) => (results.length ? (idx + 1) % results.length : 0));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActiveIndex((idx) => (results.length ? (idx - 1 + results.length) % results.length : 0));
    } else if (e.key === 'Enter' && results[activeIndex]) {
      e.preventDefault();
      onSelectResult(results[activeIndex]);
      onClose();
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/75 pt-20"
      role="dialog"
      aria-modal="true"
      aria-label="Universal Search"
      onKeyDown={handleKeyDown}
    >
      <div className="w-full max-w-2xl overflow-hidden rounded-md border border-[var(--border-strong)] bg-[var(--bg-surface)]">
        <div className="flex items-center gap-2 border-b border-[var(--border-subtle)] px-4 py-3">
          <Search className="h-4 w-4 text-[var(--text-secondary)]" aria-hidden="true" />
          <input
            ref={inputRef}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search Inbox, Handoffs, Transfers, Clipboard, and Devices..."
            aria-label="Universal Search query"
            className="flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:outline-none"
          />
          <button
            type="button"
            onClick={onClose}
            aria-label="Close Universal Search"
            className="rounded p-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-1.5 border-b border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-4 py-2">
          {SOURCE_FILTERS.map((f) => (
            <button
              key={f.id}
              type="button"
              onClick={() => setSourceType(f.id)}
              className={`rounded border px-2 py-0.5 text-[11px] font-medium ${
                sourceType === f.id
                  ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                  : 'border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              {f.label}
            </button>
          ))}
        </div>

        <div className="max-h-96 overflow-y-auto p-2">
          {results.length === 0 ? (
            <div className="px-4 py-8 text-center text-xs text-[var(--text-secondary)]">
              No matching records found in the local FTS5 index.
            </div>
          ) : (
            results.map((hit, idx) => {
              const active = idx === activeIndex;
              return (
                <button
                  key={`${hit.sourceType}:${hit.id}`}
                  type="button"
                  onClick={() => {
                    onSelectResult(hit);
                    onClose();
                  }}
                  onMouseEnter={() => setActiveIndex(idx)}
                  className={`flex w-full items-center justify-between gap-3 rounded px-3 py-2.5 text-left ${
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
            })
          )}
        </div>
      </div>
    </div>
  );
}
