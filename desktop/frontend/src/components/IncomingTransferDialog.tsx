import { useEffect, useId, useState } from 'react';
import { FileText, ShieldAlert, X } from 'lucide-react';
import { formatBytes } from '../lib/format';
import type { ConflictPolicy, TransferRecord } from '../types';

interface IncomingTransferDialogProps {
  transfer: TransferRecord | null;
  defaultPolicy: ConflictPolicy;
  onRespond: (
    transferId: string,
    accept: boolean,
    policy: ConflictPolicy,
    alwaysAccept?: boolean,
  ) => Promise<void>;
  onClose: () => void;
}

export function IncomingTransferDialog({
  transfer,
  defaultPolicy,
  onRespond,
  onClose,
}: IncomingTransferDialogProps) {
  const titleId = useId();
  const policyId = useId();
  const [policy, setPolicy] = useState<ConflictPolicy>(defaultPolicy);
  const [alwaysAccept, setAlwaysAccept] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setPolicy(defaultPolicy);
    setAlwaysAccept(false);
  }, [transfer?.id, defaultPolicy]);

  const handleAction = async (accept: boolean) => {
    if (!transfer) return;
    setBusy(true);
    try {
      await onRespond(transfer.id, accept, policy, accept ? alwaysAccept : false);
      onClose();
    } finally {
      setBusy(false);
    }
  };

  return (
    <dialog
      ref={(el) => {
        if (!el) return;
        if (transfer && !el.open) el.showModal();
        if (!transfer && el.open) el.close();
      }}
      aria-labelledby={titleId}
      onClose={(e) => {
        e.currentTarget.returnValue = '';
        onClose();
      }}
    >
      {transfer && (
        <>
          <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
            <div className="flex items-center gap-2">
              <ShieldAlert className="h-4 w-4 text-[var(--accent-warning)]" aria-hidden="true" />
              <h1 id={titleId} className="text-base font-semibold text-[var(--text-primary)]">
                Incoming Transfer from {transfer.peerName}
              </h1>
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label="Dismiss approval dialog"
              className="flex h-8 w-8 items-center justify-center rounded border border-[var(--border-subtle)] text-[var(--text-secondary)]"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          <div className="space-y-4 p-5 text-xs">
            <div className="flex justify-between text-[var(--text-secondary)]">
              <span>{transfer.totalFiles} item(s) · {transfer.kind}</span>
              <span className="tabular-nums font-medium text-[var(--text-primary)]">
                {formatBytes(transfer.totalBytes)}
              </span>
            </div>

            <ul className="max-h-40 space-y-1.5 overflow-y-auto rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-2.5">
              {(transfer.items ?? []).slice(0, 20).map((it) => (
                <li key={it.id} className="flex items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-1.5 truncate text-[var(--text-primary)]">
                    <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--text-secondary)]" aria-hidden="true" />
                    <span className="truncate">{it.relPath}</span>
                  </span>
                  <span className="tabular-nums shrink-0 text-[var(--text-secondary)]">
                    {formatBytes(it.sizeBytes)}
                  </span>
                </li>
              ))}
            </ul>

            <div>
              <label htmlFor={policyId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
                If filename already exists
              </label>
              <select
                id={policyId}
                value={policy}
                onChange={(e) => setPolicy(e.target.value as ConflictPolicy)}
                className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
              >
                <option value="rename">Rename incoming file</option>
                <option value="skip">Skip existing files</option>
                <option value="keep_both">Keep both (skip identical SHA-256)</option>
                <option value="replace">Replace existing file</option>
              </select>
            </div>

            <label className="flex cursor-pointer items-center gap-2.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2.5 text-xs text-[var(--text-primary)]">
              <input
                type="checkbox"
                checked={alwaysAccept}
                onChange={(e) => setAlwaysAccept(e.target.checked)}
                className="h-3.5 w-3.5 shrink-0 accent-[var(--text-primary)]"
              />
              <span>
                Always auto-accept transfers from <strong>{transfer.peerName}</strong> (don&apos;t ask again)
              </span>
            </label>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                autoFocus
                disabled={busy}
                onClick={() => handleAction(false)}
                className="rounded border border-[var(--border-subtle)] px-4 py-2 text-xs font-medium text-[var(--accent-danger)] hover:bg-[var(--bg-elevated)]"
              >
                Reject
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => handleAction(true)}
                className="rounded bg-[var(--text-primary)] px-4 py-2 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
              >
                {busy ? 'Accepting…' : 'Accept & Verify SHA-256'}
              </button>
            </div>
          </div>
        </>
      )}
    </dialog>
  );
}
