import { useEffect, useId, useState } from 'react';
import { Check, Copy, ExternalLink, FolderOpen, RefreshCw, Shield, X } from 'lucide-react';
import { bridgeApi, isWailsRuntime } from '../lib/bridgeApi';
import { formatRelativeTime } from '../lib/format';
import type {
  AuditLogEntry,
  ConflictPolicy,
  ExtensionConfig,
  LocalIdentityInfo,
  RelayProbeResult,
  RelayStatus,
  Settings,
  UpdateCheckResult,
} from '../types';

interface SettingsDialogProps {
  open: boolean;
  onClose: () => void;
  settings: Settings;
  identity: LocalIdentityInfo | null;
  relayStatus?: RelayStatus | null;
  theme: 'system' | 'dark' | 'light';
  onThemeChange: (t: 'system' | 'dark' | 'light') => void;
  onSaved: (next: Settings) => void;
}

export function SettingsDialog({
  open,
  onClose,
  settings,
  identity,
  relayStatus,
  theme,
  onThemeChange,
  onSaved,
}: SettingsDialogProps) {
  const titleId = useId();
  const aliasId = useId();
  const dirId = useId();
  const conflictId = useId();
  const portId = useId();
  const excludedId = useId();

  const [tab, setTab] = useState<'general' | 'audit'>('general');
  const [form, setForm] = useState<Settings>(settings);
  const [excludedText, setExcludedText] = useState(settings.excludedClipboardApps.join(', '));
  const [auditLogs, setAuditLogs] = useState<AuditLogEntry[]>([]);
  const [extConfig, setExtConfig] = useState<ExtensionConfig | null>(null);
  const [extCopied, setExtCopied] = useState(false);
  const [shellStatus, setShellStatus] = useState<{ installed: boolean; label: string } | null>(null);
  const [shellBusy, setShellBusy] = useState(false);
  const [testingRelay, setTestingRelay] = useState(false);
  const [relayProbe, setRelayProbe] = useState<RelayProbeResult | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updateResult, setUpdateResult] = useState<UpdateCheckResult | null>(null);
  const [updateError, setUpdateError] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    setForm(settings);
    setExcludedText(settings.excludedClipboardApps.join(', '));
    if (open && isWailsRuntime()) {
      void bridgeApi.getExtensionConfig().then((cfg) => setExtConfig(cfg)).catch(() => {});
      void bridgeApi.getShellIntegrationStatus().then((st) => setShellStatus(st)).catch(() => {});
      if (tab === 'audit') {
        void bridgeApi.listAuditLogs(50).then((logs) => setAuditLogs(logs ?? [])).catch(() => {});
      }
    }
  }, [settings, open, tab]);

  const handleBrowseDir = async () => {
    try {
      const dir = await bridgeApi.chooseDownloadDir();
      if (dir) {
        setForm((prev) => ({ ...prev, downloadDir: dir }));
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Unable to select directory');
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError('');
    try {
      const next: Settings = {
        ...form,
        excludedClipboardApps: excludedText
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      };
      await bridgeApi.updateSettings(next);
      onSaved(next);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save settings');
    } finally {
      setSaving(false);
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
        setTab('general');
        onClose();
      }}
    >
      <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
        <div>
          <h1 id={titleId} className="text-base font-semibold text-[var(--text-primary)]">
            Settings
          </h1>
          <p className="text-xs text-[var(--text-secondary)]">
            Device identity, storage, transfer policies &amp; security audit
          </p>
        </div>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close settings"
          className="flex h-8 w-8 items-center justify-center rounded border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-elevated)] hover:text-[var(--text-primary)]"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <div className="flex gap-1 border-b border-[var(--border-subtle)] px-5 pt-2.5">
        {([
          ['general', 'General'],
          ['audit', 'Security Audit Log'],
        ] as const).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => setTab(id)}
            className={`border-b-2 px-3 pb-2 text-xs font-medium transition-colors ${
              tab === id
                ? 'border-[var(--text-primary)] text-[var(--text-primary)]'
                : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'audit' ? (
        <div className="max-h-[68vh] space-y-2 overflow-y-auto p-5 text-xs">
          {auditLogs.length === 0 ? (
            <p className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4 text-[var(--text-secondary)]">
              No security events recorded yet. Pairings, device revocations, transfer decisions, and blocked sensitive clipboard items appear here.
            </p>
          ) : (
            <ul className="space-y-1.5">
              {auditLogs.map((log) => (
                <li
                  key={log.id}
                  className="flex items-start justify-between gap-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2"
                >
                  <div className="min-w-0">
                    <span
                      className={`mr-2 inline-block rounded px-1.5 py-0.5 text-[10px] uppercase ${
                        log.severity === 'critical'
                          ? 'bg-[var(--accent-danger)]/20 text-[var(--accent-danger)]'
                          : log.severity === 'warning'
                            ? 'bg-[var(--accent-warning)]/20 text-[var(--accent-warning)]'
                            : 'bg-[var(--bg-elevated)] text-[var(--text-secondary)]'
                      }`}
                    >
                      {log.eventType}
                    </span>
                    <span className="text-[var(--text-primary)]">{log.summary}</span>
                  </div>
                  <span className="tabular-nums shrink-0 text-[11px] text-[var(--text-secondary)]">
                    {formatRelativeTime(log.createdAt)}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : (
        <form onSubmit={handleSave} className="max-h-[70vh] space-y-4 overflow-y-auto p-5">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label htmlFor={aliasId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
                Device Alias
              </label>
              <input
                id={aliasId}
                type="text"
                required
                value={form.deviceName}
                onChange={(e) => setForm({ ...form, deviceName: e.target.value })}
                className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
              />
            </div>
            <div>
              <label htmlFor={portId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
                Listen Port
              </label>
              <input
                id={portId}
                type="number"
                min={1024}
                max={65535}
                value={form.port}
                onChange={(e) => setForm({ ...form, port: Number(e.target.value) || 53317 })}
                className="mono tabular-nums w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
              />
            </div>
          </div>

          <div>
            <label htmlFor={dirId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
              Download Directory
            </label>
            <div className="flex gap-2">
              <input
                id={dirId}
                type="text"
                required
                value={form.downloadDir}
                onChange={(e) => setForm({ ...form, downloadDir: e.target.value })}
                className="mono flex-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
              />
              <button
                type="button"
                onClick={handleBrowseDir}
                className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
              >
                <FolderOpen className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Browse</span>
              </button>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label htmlFor={conflictId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
                Duplicate File Handling
              </label>
              <select
                id={conflictId}
                value={form.conflictPolicy}
                onChange={(e) => setForm({ ...form, conflictPolicy: e.target.value as ConflictPolicy })}
                className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
              >
                <option value="rename">Rename (report (1).pdf)</option>
                <option value="skip">Skip existing files</option>
                <option value="keep_both">Keep both (dedup identical SHA-256)</option>
                <option value="replace">Replace existing file</option>
              </select>
            </div>

            <div>
              <span className="mb-1 block text-xs font-medium text-[var(--text-primary)]">Appearance</span>
              <div className="flex gap-2">
                {(['system', 'dark', 'light'] as const).map((mode) => (
                  <button
                    key={mode}
                    type="button"
                    onClick={() => onThemeChange(mode)}
                    className={`flex-1 rounded border px-3 py-2 text-xs font-medium capitalize ${
                      theme === mode
                        ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                        : 'border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[var(--text-secondary)]'
                    }`}
                  >
                    {mode === 'system' ? 'System' : mode === 'dark' ? 'Dark' : 'Light'}
                  </button>
                ))}
              </div>
            </div>
          </div>

          <div className="space-y-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Auto-accept transfers from trusted devices</span>
              <input
                type="checkbox"
                checked={form.autoAcceptTrusted}
                onChange={(e) => setForm({ ...form, autoAcceptTrusted: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Enable automatic clipboard sync (opt-in)</span>
              <input
                type="checkbox"
                checked={form.clipboardSync}
                onChange={(e) => setForm({ ...form, clipboardSync: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Auto-sync new screenshots to online paired device</span>
              <input
                type="checkbox"
                checked={Boolean(form.autoSyncScreenshots)}
                onChange={(e) => setForm({ ...form, autoSyncScreenshots: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Mirror Android notifications to this computer</span>
              <input
                type="checkbox"
                checked={Boolean(form.notificationMirrorEnabled)}
                onChange={(e) => setForm({ ...form, notificationMirrorEnabled: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Auto-copy detected 2FA / OTP codes to clipboard</span>
              <input
                type="checkbox"
                checked={Boolean(form.autoCopyOtp)}
                onChange={(e) => setForm({ ...form, autoCopyOtp: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Launch Bridge automatically at OS login</span>
              <input
                type="checkbox"
                checked={form.launchAtStartup}
                onChange={(e) => setForm({ ...form, launchAtStartup: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-3">
              <span>Quiet mode (suppress non-critical alerts)</span>
              <input
                type="checkbox"
                checked={form.quietMode}
                onChange={(e) => setForm({ ...form, quietMode: e.target.checked })}
              />
            </label>
          </div>

          <div>
            <label htmlFor={excludedId} className="mb-1 block text-xs font-medium text-[var(--text-primary)]">
              Excluded Sensitive Applications (Clipboard)
            </label>
            <input
              id={excludedId}
              type="text"
              value={excludedText}
              onChange={(e) => setExcludedText(e.target.value)}
              className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
            />
          </div>

          <div className="space-y-2.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
            <div className="flex items-center justify-between gap-3">
              <div>
                <div className="font-medium text-[var(--text-primary)]">
                  Remote Connectivity (Optional Zero-Knowledge Relay)
                </div>
                <div className="text-[11px] text-[var(--text-secondary)]">
                  Tunnels end-to-end TLS 1.3 mTLS ciphertext when direct LAN or VPN is unreachable
                </div>
              </div>
              <input
                type="checkbox"
                checked={Boolean(form.remoteRelayEnabled)}
                onChange={(e) => setForm({ ...form, remoteRelayEnabled: e.target.checked })}
              />
            </div>
            {form.remoteRelayEnabled && (
              <div className="space-y-2 pt-1">
                <div className="flex gap-2">
                  <input
                    type="url"
                    value={form.relayServerUrl ?? ''}
                    onChange={(e) => {
                      setForm({ ...form, relayServerUrl: e.target.value });
                      setRelayProbe(null);
                    }}
                    placeholder="https://relay.yourdomain.com:8443"
                    aria-label="Zero-Knowledge Relay Server URL"
                    className="mono flex-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
                  />
                  <button
                    type="button"
                    disabled={testingRelay || !(form.relayServerUrl ?? '').trim()}
                    onClick={async () => {
                      setTestingRelay(true);
                      setRelayProbe(null);
                      try {
                        const res = await bridgeApi.testRelayServer((form.relayServerUrl ?? '').trim());
                        setRelayProbe(res);
                      } catch (err) {
                        setRelayProbe({
                          url: form.relayServerUrl ?? '',
                          reachable: false,
                          latencyMs: 0,
                          error: err instanceof Error ? err.message : 'Probe failed',
                        });
                      } finally {
                        setTestingRelay(false);
                      }
                    }}
                    className="shrink-0 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1.5 text-[11px] font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)] disabled:opacity-50"
                  >
                    {testingRelay ? 'Testing…' : 'Test Relay'}
                  </button>
                </div>
                {relayProbe && (
                  <div
                    className={`text-[11px] ${
                      relayProbe.reachable ? 'text-[var(--accent-success)]' : 'text-[var(--accent-danger)]'
                    }`}
                  >
                    {relayProbe.reachable
                      ? `Reachable · ${relayProbe.latencyMs}ms · TLS 1.3 Passthrough`
                      : relayProbe.error || 'Relay unreachable'}
                  </div>
                )}
                {relayStatus && (
                  <div className="flex items-center gap-1.5 text-[11px] text-[var(--text-secondary)]">
                    <span
                      className={`inline-block h-1.5 w-1.5 rounded-full ${
                        relayStatus.connected ? 'bg-[var(--accent-success)]' : 'bg-[var(--accent-warning)]'
                      }`}
                    />
                    <span>
                      {relayStatus.connected
                        ? 'Connected to zero-knowledge relay'
                        : relayStatus.lastError || 'Connecting to relay…'}
                    </span>
                  </div>
                )}
                <p className="text-[10.5px] text-[var(--text-secondary)]">
                  Tip: Direct Tailscale / WireGuard VPN peers connect peer-to-peer with zero relay needed.
                </p>
              </div>
            )}
          </div>

          {shellStatus && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-[var(--text-primary)]">
                  Right-Click Send Integration
                </div>
                <div className="text-[11px] text-[var(--text-secondary)]">
                  {shellStatus.label}
                </div>
              </div>
              <button
                type="button"
                disabled={shellBusy}
                onClick={async () => {
                  setShellBusy(true);
                  setError('');
                  try {
                    if (shellStatus.installed) {
                      await bridgeApi.uninstallShellIntegration();
                    } else {
                      await bridgeApi.installShellIntegration();
                    }
                    const next = await bridgeApi.getShellIntegrationStatus();
                    setShellStatus(next);
                  } catch (e) {
                    setError(e instanceof Error ? e.message : 'Unable to update shell integration');
                  } finally {
                    setShellBusy(false);
                  }
                }}
                className="rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1.5 text-[11px] font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)] disabled:opacity-50"
              >
                {shellBusy ? 'Updating…' : shellStatus.installed ? 'Remove' : 'Install'}
              </button>
            </div>
          )}

          {extConfig?.running && (
            <div className="space-y-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="font-medium text-[var(--text-primary)]">
                    Browser Extension Loopback ({extConfig.endpoint})
                  </div>
                  <div className="text-[11px] text-[var(--text-secondary)]">
                    Copy this local token into the Bridge Chrome/Brave/Edge extension for 1-click Handoff
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={async () => {
                      await navigator.clipboard.writeText(extConfig.token);
                      setExtCopied(true);
                      setTimeout(() => setExtCopied(false), 1800);
                    }}
                    className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    {extCopied ? <Check className="h-3 w-3 text-[var(--accent-success)]" /> : <Copy className="h-3 w-3" />}
                    <span>{extCopied ? 'Copied' : 'Copy Token'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const next = await bridgeApi.rotateExtensionToken();
                      setExtConfig(next);
                    }}
                    title="Rotate extension token"
                    className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2 py-1 text-[11px] text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  >
                    <RefreshCw className="h-3 w-3" aria-hidden="true" />
                    <span>Rotate</span>
                  </button>
                </div>
              </div>
            </div>
          )}

          {identity && (
            <div className="space-y-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] p-3 text-[11px] text-[var(--text-secondary)]">
              <div className="flex items-center gap-1.5 font-medium text-[var(--text-primary)]">
                <Shield className="h-3.5 w-3.5 text-[var(--accent-success)]" aria-hidden="true" />
                <span>Local Cryptographic Identity (ECDSA P-256 + TLS 1.3)</span>
              </div>
              <p className="mono tabular-nums text-[var(--text-primary)]">Fingerprint: {identity.shortFingerprint}</p>
              <p className="mono truncate">Cert Pin: {identity.certSha256}</p>
            </div>
          )}

          <div className="space-y-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
            <div className="flex items-center justify-between gap-2">
              <div>
                <div className="font-medium text-[var(--text-primary)]">
                  Version &amp; Updates (Opt-In)
                </div>
                <div className="text-[11px] text-[var(--text-secondary)]">
                  Bridge v0.2.2 · Checks GitHub Releases only when you click
                </div>
              </div>
              <button
                type="button"
                disabled={checkingUpdate}
                onClick={async () => {
                  setCheckingUpdate(true);
                  setUpdateError('');
                  try {
                    const res = await bridgeApi.checkForUpdates();
                    setUpdateResult(res);
                  } catch (err) {
                    setUpdateError(err instanceof Error ? err.message : 'Unable to check for updates');
                  } finally {
                    setCheckingUpdate(false);
                  }
                }}
                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] text-[var(--text-primary)] hover:border-[var(--border-strong)] disabled:opacity-50"
              >
                <RefreshCw className={`h-3 w-3 ${checkingUpdate ? 'animate-spin' : ''}`} aria-hidden="true" />
                <span>{checkingUpdate ? 'Checking…' : 'Check for Updates'}</span>
              </button>
            </div>
            {updateError && (
              <p className="text-[11px] text-[var(--accent-danger)]">{updateError}</p>
            )}
            {updateResult && (
              <div className="flex items-center justify-between gap-2 pt-0.5 text-[11px]">
                <span className={updateResult.updateAvailable ? 'text-[var(--accent-warning)]' : 'text-[var(--accent-success)]'}>
                  {updateResult.updateAvailable
                    ? `v${updateResult.latestVersion} is available`
                    : `You're on the latest release (v${updateResult.currentVersion}).`}
                </span>
                {updateResult.updateAvailable && (
                  <button
                    type="button"
                    onClick={() => void bridgeApi.openSafeURL(updateResult.releaseUrl)}
                    className="flex items-center gap-1 text-[var(--text-primary)] underline underline-offset-2 hover:opacity-80"
                  >
                    <span>Open Release</span>
                    <ExternalLink className="h-3 w-3" aria-hidden="true" />
                  </button>
                )}
              </div>
            )}
          </div>

          {error && (
            <p role="alert" className="text-xs text-[var(--accent-danger)]">
              {error}
            </p>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded border border-[var(--border-subtle)] px-4 py-2 text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={saving}
              className="rounded bg-[var(--text-primary)] px-4 py-2 text-xs font-semibold text-[var(--bg-canvas)] disabled:opacity-40"
            >
              {saving ? 'Saving…' : 'Save Settings'}
            </button>
          </div>
        </form>
      )}
    </dialog>
  );
}
