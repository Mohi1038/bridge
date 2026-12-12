import { useState } from 'react';
import { Check, Plus, ShieldAlert, Trash2, X, Zap } from 'lucide-react';
import { formatRelativeTime } from '../lib/format';
import type { AutomationRule, AutomationRun, TrustedDevice } from '../types';

interface AutomateViewProps {
  rules: AutomationRule[];
  runs: AutomationRun[];
  devices: TrustedDevice[];
  onSaveRule: (rule: AutomationRule) => Promise<void>;
  onToggleRule: (id: string, enabled: boolean) => Promise<void>;
  onDeleteRule: (id: string) => Promise<void>;
  onRespondRun: (runId: string, approve: boolean) => Promise<void>;
}

const TRIGGERS = [
  { id: 'inbox_added', label: 'When Inbox item arrives' },
  { id: 'transfer_completed', label: 'When file transfer finishes' },
  { id: 'handoff_received', label: 'When Handoff arrives' },
  { id: 'clipboard_received', label: 'When Clipboard item arrives' },
];

const ACTIONS = [
  { id: 'add_tag', label: 'Add Inbox Tag' },
  { id: 'pin_inbox', label: 'Pin Inbox Item' },
  { id: 'move_to_subfolder', label: 'Move File into Bridge Subfolder' },
  { id: 'save_to_inbox', label: 'Save Handoff to Inbox' },
  { id: 'open_url', label: 'Open Link in Browser' },
];

export function AutomateView({
  rules,
  runs,
  devices,
  onSaveRule,
  onToggleRule,
  onDeleteRule,
  onRespondRun,
}: AutomateViewProps) {
  const [composerOpen, setComposerOpen] = useState(false);
  const [name, setName] = useState('');
  const [triggerType, setTriggerType] = useState('inbox_added');
  const [condDeviceId, setCondDeviceId] = useState('');
  const [condKind, setCondKind] = useState('');
  const [condContains, setCondContains] = useState('');
  const [actionType, setActionType] = useState('add_tag');
  const [actionParam, setActionParam] = useState('');
  const [requireConfirm, setRequireConfirm] = useState(false);
  const [error, setError] = useState('');

  const pendingConfirms = runs.filter((r) => r.status === 'pending_confirm');

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (!name.trim()) {
      setError('Rule name is required.');
      return;
    }
    try {
      await onSaveRule({
        id: '',
        name: name.trim(),
        description: `${triggerType} → ${actionType}${actionParam ? ` (${actionParam})` : ''}`,
        enabled: true,
        requireConfirm,
        triggerType,
        condDeviceId,
        condKind,
        condContains: condContains.trim(),
        condTag: '',
        actionType,
        actionParam: actionParam.trim(),
        createdAt: Date.now(),
        updatedAt: Date.now(),
      });
      setName('');
      setCondContains('');
      setActionParam('');
      setRequireConfirm(false);
      setComposerOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save rule');
    }
  };

  return (
    <div className="mx-auto max-w-4xl space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">Automate</h1>
          <p className="mt-1 text-xs text-[var(--text-secondary)]">
            Safe local Trigger → Condition → Action workflows with loop guards and explicit permissions
          </p>
        </div>
        <button
          type="button"
          onClick={() => setComposerOpen((v) => !v)}
          className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
        >
          <Plus className="h-3.5 w-3.5" aria-hidden="true" />
          <span>New Rule</span>
        </button>
      </div>

      {pendingConfirms.length > 0 && (
        <section aria-label="Pending automation confirmations" className="space-y-2">
          <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--accent-warning)]">
            Awaiting Confirmation
          </h2>
          {pendingConfirms.map((run) => (
            <div
              key={run.id}
              className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[var(--accent-warning)]/60 bg-[var(--bg-surface)] p-3.5"
            >
              <div className="min-w-0">
                <div className="text-xs font-medium text-[var(--text-primary)]">{run.ruleName}</div>
                <div className="mono mt-0.5 truncate text-[11px] text-[var(--text-secondary)]">
                  {run.actionType}: {run.targetRef || run.targetId}
                </div>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void onRespondRun(run.id, true)}
                  className="flex items-center gap-1 rounded bg-[var(--text-primary)] px-2.5 py-1 text-xs font-medium text-[var(--bg-canvas)] hover:opacity-90"
                >
                  <Check className="h-3 w-3" aria-hidden="true" />
                  <span>Approve</span>
                </button>
                <button
                  type="button"
                  onClick={() => void onRespondRun(run.id, false)}
                  className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--accent-danger)] hover:border-[var(--accent-danger)]"
                >
                  <X className="h-3 w-3" aria-hidden="true" />
                  <span>Reject</span>
                </button>
              </div>
            </div>
          ))}
        </section>
      )}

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
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Rule name (e.g. Auto-tag finance PDFs)"
            className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)] focus:border-[var(--border-strong)] focus:outline-none"
          />
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <select
              value={triggerType}
              onChange={(e) => setTriggerType(e.target.value)}
              aria-label="Trigger"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)]"
            >
              {TRIGGERS.map((t) => (
                <option key={t.id} value={t.id}>{t.label}</option>
              ))}
            </select>
            <select
              value={actionType}
              onChange={(e) => setActionType(e.target.value)}
              aria-label="Action"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)]"
            >
              {ACTIONS.map((a) => (
                <option key={a.id} value={a.id}>{a.label}</option>
              ))}
            </select>
          </div>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <select
              value={condDeviceId}
              onChange={(e) => setCondDeviceId(e.target.value)}
              aria-label="Source device condition"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)]"
            >
              <option value="">Any paired device</option>
              {devices.filter((d) => !d.revoked).map((d) => (
                <option key={d.deviceId} value={d.deviceId}>{d.name}</option>
              ))}
            </select>
            <input
              type="text"
              value={condKind}
              onChange={(e) => setCondKind(e.target.value)}
              placeholder="Kind filter (url, image, document)"
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
            />
            <input
              type="text"
              value={condContains}
              onChange={(e) => setCondContains(e.target.value)}
              placeholder="Text or filename contains..."
              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
            />
          </div>
          {(actionType === 'add_tag' || actionType === 'move_to_subfolder') && (
            <input
              type="text"
              value={actionParam}
              onChange={(e) => setActionParam(e.target.value)}
              placeholder={
                actionType === 'add_tag'
                  ? 'Tag to add (e.g. reading)'
                  : 'Relative subfolder under Downloads/Bridge (e.g. Screenshots)'
              }
              className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
            />
          )}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label className="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
              <input
                type="checkbox"
                checked={requireConfirm}
                onChange={(e) => setRequireConfirm(e.target.checked)}
              />
              <span>Require user confirmation before running</span>
            </label>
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
                Save Rule
              </button>
            </div>
          </div>
        </form>
      )}

      {/* Rules List */}
      <section aria-label="Automation rules" className="space-y-2">
        <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
          Rules &amp; Built-in Templates
        </h2>
        <div className="space-y-2">
          {rules.map((r) => (
            <div
              key={r.id}
              className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4"
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <Zap className={`h-3.5 w-3.5 ${r.enabled ? 'text-[var(--accent-success)]' : 'text-[var(--text-secondary)]'}`} aria-hidden="true" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">{r.name}</span>
                  {r.requireConfirm && (
                    <span className="inline-flex items-center gap-1 rounded border border-[var(--border-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--accent-warning)]">
                      <ShieldAlert className="h-2.5 w-2.5" aria-hidden="true" />
                      Confirm
                    </span>
                  )}
                </div>
                <p className="mt-1 text-[11px] text-[var(--text-secondary)]">
                  {r.description || `${r.triggerType} → ${r.actionType}`}
                </p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void onToggleRule(r.id, !r.enabled)}
                  className={`rounded border px-2.5 py-1 text-xs font-medium ${
                    r.enabled
                      ? 'border-[var(--accent-success)]/60 bg-[var(--bg-elevated)] text-[var(--accent-success)]'
                      : 'border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  {r.enabled ? 'Enabled' : 'Disabled'}
                </button>
                {!r.id.startsWith('tpl-') && (
                  <button
                    type="button"
                    onClick={() => void onDeleteRule(r.id)}
                    aria-label={`Delete rule ${r.name}`}
                    className="rounded border border-[var(--border-subtle)] p-1.5 text-[var(--text-secondary)] hover:border-[var(--accent-danger)] hover:text-[var(--accent-danger)]"
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* Execution History */}
      <section aria-label="Execution history" className="space-y-2">
        <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
          Recent Executions
        </h2>
        {runs.length === 0 ? (
          <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-5 text-xs text-[var(--text-secondary)]">
            No automation runs yet. Enable a template above or add a custom workflow.
          </div>
        ) : (
          <div className="space-y-1.5">
            {runs.slice(0, 20).map((run) => (
              <div
                key={run.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3.5 py-2.5 text-xs"
              >
                <div className="min-w-0">
                  <span className="font-medium text-[var(--text-primary)]">{run.ruleName}</span>
                  <span className="mx-1.5 text-[var(--text-secondary)]">·</span>
                  <span className="text-[var(--text-secondary)]">{run.summary}</span>
                </div>
                <div className="flex items-center gap-2 text-[11px]">
                  <span
                    className={
                      run.status === 'success'
                        ? 'text-[var(--accent-success)]'
                        : run.status === 'failed' || run.status === 'rejected'
                          ? 'text-[var(--accent-danger)]'
                          : 'text-[var(--accent-warning)]'
                    }
                  >
                    {run.status}
                  </span>
                  <span className="tabular-nums text-[var(--text-secondary)]">{formatRelativeTime(run.createdAt)}</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
