import { useId, useState } from 'react';
import { Send, X } from 'lucide-react';
import type { TrustedDevice } from '../types';

interface SendTextDialogProps {
  open: boolean;
  devices: TrustedDevice[];
  selectedDeviceId: string;
  onSend: (deviceId: string, text: string) => Promise<void>;
  onClose: () => void;
}

export function SendTextDialog({
  open,
  devices,
  selectedDeviceId,
  onSend,
  onClose,
}: SendTextDialogProps) {
  const titleId = useId();
  const devSelectId = useId();
  const textAreaId = useId();

  const [targetId, setTargetId] = useState(selectedDeviceId || devices[0]?.deviceId || '');
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const effectiveTarget = targetId || selectedDeviceId || devices[0]?.deviceId || '';

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!effectiveTarget || !text.trim()) return;
    setBusy(true);
    setError('');
    try {
      await onSend(effectiveTarget, text);
      setText('');
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to send text');
    } finally {
      setBusy(false);
    }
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
        onClose();
      }}
    >
      <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
        <h1 id={titleId} className="text-base font-semibold text-[var(--text-primary)]">
          Send Text or URL
        </h1>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close send text dialog"
          className="flex h-8 w-8 items-center justify-center rounded border border-[var(--border-subtle)] text-[var(--text-secondary)]"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <form onSubmit={handleSubmit} className="space-y-4 p-5">
        <div>
          <label htmlFor={devSelectId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
            Destination Device
          </label>
          <select
            id={devSelectId}
            value={effectiveTarget}
            onChange={(e) => setTargetId(e.target.value)}
            required
            className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
          >
            {devices.length === 0 && <option value="">No paired devices available</option>}
            {devices.map((d) => (
              <option key={d.deviceId} value={d.deviceId}>
                {d.name} ({d.os})
              </option>
            ))}
          </select>
        </div>

        <div>
          <label htmlFor={textAreaId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
            Message, Code Snippet, or URL
          </label>
          <textarea
            id={textAreaId}
            rows={5}
            autoFocus
            required
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="Paste a URL, note, or code snippet to send privately over TLS 1.3…"
            className="mono w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
          />
        </div>

        {error && (
          <p role="alert" className="text-xs text-[var(--accent-danger)]">
            {error}
          </p>
        )}

        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="rounded border border-[var(--border-subtle)] px-4 py-2 text-xs font-medium text-[var(--text-secondary)]"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={busy || !effectiveTarget || !text.trim()}
            className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-4 py-2 text-xs font-semibold text-[var(--bg-canvas)] disabled:opacity-40"
          >
            <Send className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{busy ? 'Sending…' : 'Send Privately'}</span>
          </button>
        </div>
      </form>
    </dialog>
  );
}
