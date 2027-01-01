import { useEffect, useId, useState } from 'react';
import { Check, Copy, RefreshCw, ShieldCheck, Wifi, X } from 'lucide-react';
import { bridgeApi } from '../lib/bridgeApi';
import type { DiagnosticReport, PairResponse, QRResult } from '../types';
import { QrPreview } from './QrPreview';

interface PairingDialogProps {
  open: boolean;
  onClose: () => void;
  onPaired: () => void;
  initialAddress?: string;
}

export function PairingDialog({ open, onClose, onPaired, initialAddress = '' }: PairingDialogProps) {
  const titleId = useId();
  const qrInputId = useId();
  const ipInputId = useId();
  const pinInputId = useId();

  const [tab, setTab] = useState<'show-qr' | 'scan-qr' | 'manual'>('show-qr');
  const [qr, setQr] = useState<QRResult | null>(null);
  const [qrInput, setQrInput] = useState('');
  const [manualAddr, setManualAddr] = useState(initialAddress);
  const [pin, setPin] = useState('');
  const [diag, setDiag] = useState<DiagnosticReport | null>(null);
  const [pairResult, setPairResult] = useState<PairResponse | null>(null);
  const [copied, setCopied] = useState(false);
  const [autoAcceptOnPair, setAutoAcceptOnPair] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const enableAutoAcceptIfSelected = async (deviceId: string) => {
    if (!autoAcceptOnPair || !deviceId) return;
    const devices = await bridgeApi.listTrustedDevices(false);
    const dev = devices.find((d) => d.deviceId === deviceId);
    if (dev && !dev.autoAccept) {
      await bridgeApi.updateTrustedDevice({ ...dev, autoAccept: true });
    }
  };

  useEffect(() => {
    if (initialAddress) {
      setManualAddr(initialAddress);
      setTab('manual');
    }
  }, [initialAddress]);

  const loadQr = async () => {
    setError('');
    try {
      const res = await bridgeApi.generateQR();
      setQr(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Unable to generate pairing QR');
    }
  };

  useEffect(() => {
    if (open && tab === 'show-qr') {
      void loadQr();
    }
  }, [open, tab]);

  const handleCopyUri = async () => {
    if (!qr?.uri) return;
    await navigator.clipboard.writeText(qr.uri);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  const handlePairByUri = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const res = await bridgeApi.pairByQR(qrInput);
      await enableAutoAcceptIfSelected(res.deviceId);
      setPairResult(res);
      onPaired();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'QR pairing failed');
    } finally {
      setBusy(false);
    }
  };

  const handleProbe = async () => {
    if (!manualAddr.trim()) return;
    setBusy(true);
    setError('');
    setDiag(null);
    try {
      const report = await bridgeApi.probeEndpoint(manualAddr.trim());
      setDiag(report);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Connection probe failed');
    } finally {
      setBusy(false);
    }
  };

  const handlePairManual = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const res = await bridgeApi.pairManual(manualAddr.trim(), pin.trim());
      if (res.autoApproved) {
        await enableAutoAcceptIfSelected(res.deviceId);
      }
      setPairResult(res);
      if (res.autoApproved) {
        onPaired();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Manual pairing failed');
    } finally {
      setBusy(false);
    }
  };

  const handleConfirmPendingSAS = async () => {
    if (!pairResult?.sessionId) return;
    setBusy(true);
    setError('');
    try {
      await bridgeApi.confirmPendingPairing(pairResult.sessionId);
      await enableAutoAcceptIfSelected(pairResult.deviceId);
      setPairResult({ ...pairResult, autoApproved: true });
      onPaired();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to confirm pairing');
    } finally {
      setBusy(false);
    }
  };

  const handleRejectPendingSAS = async () => {
    if (pairResult?.sessionId) {
      try {
        await bridgeApi.rejectPendingPairing(pairResult.sessionId);
      } catch {
        // Ignore cleanup errors when cancelling.
      }
    }
    setPairResult(null);
    setError('');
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
        setPairResult(null);
        setError('');
        onClose();
      }}
    >
      <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
        <div>
          <h1 id={titleId} className="text-base font-semibold text-[var(--text-primary)]">
            Pair a Device
          </h1>
          <p className="text-xs text-[var(--text-secondary)]">
            ECDSA P-256 identity + TLS 1.3 certificate pinning
          </p>
        </div>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close pairing dialog"
          className="flex h-8 w-8 items-center justify-center rounded border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-elevated)] hover:text-[var(--text-primary)]"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <div className="flex gap-1 border-b border-[var(--border-subtle)] px-5 pt-3">
        {(
          [
            ['show-qr', 'Show QR Code'],
            ['scan-qr', 'Enter QR URI'],
            ['manual', 'Manual IP & Diagnostics'],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => {
              setTab(id);
              setError('');
              setPairResult(null);
            }}
            className={`border-b-2 px-3 pb-2.5 text-xs font-medium transition-colors ${
              tab === id
                ? 'border-[var(--text-primary)] text-[var(--text-primary)]'
                : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      <div className="p-5">
        {pairResult ? (
          <div className="space-y-4 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] p-4">
            <div className={`flex items-center gap-2 text-sm font-medium ${pairResult.autoApproved ? 'text-[var(--accent-success)]' : 'text-[var(--text-primary)]'}`}>
              <ShieldCheck className="h-4 w-4" aria-hidden="true" />
              <span>
                {pairResult.autoApproved
                  ? `Paired with ${pairResult.name}`
                  : `Confirm SAS Code with ${pairResult.name}`}
              </span>
            </div>
            <div className="space-y-1 text-xs text-[var(--text-secondary)]">
              <p>
                {pairResult.autoApproved
                  ? 'Verification SAS code (confirm both devices match):'
                  : 'Verify this 6-digit code matches the screen on the other device before trusting it:'}
              </p>
              <p className="mono tabular-nums text-2xl font-semibold tracking-widest text-[var(--text-primary)]">
                {pairResult.sas.slice(0, 3)} {pairResult.sas.slice(3)}
              </p>
            </div>
            {error && (
              <p role="alert" className="text-xs text-[var(--accent-danger)]">
                {error}
              </p>
            )}
            {pairResult.autoApproved ? (
              <button
                type="button"
                onClick={onClose}
                className="w-full rounded bg-[var(--text-primary)] px-3 py-2 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
              >
                Done
              </button>
            ) : (
              <div className="flex gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleRejectPendingSAS}
                  className="flex-1 rounded border border-[var(--border-subtle)] px-3 py-2 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--bg-surface)] hover:text-[var(--text-primary)] disabled:opacity-50"
                >
                  Reject / Cancel
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleConfirmPendingSAS}
                  className="flex-1 rounded bg-[var(--text-primary)] px-3 py-2 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90 disabled:opacity-50"
                >
                  {busy ? 'Trusting…' : 'Confirm SAS & Trust'}
                </button>
              </div>
            )}
          </div>
        ) : (
          <>
            <label className="mb-4 flex cursor-pointer items-center gap-2.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]">
              <input
                type="checkbox"
                checked={autoAcceptOnPair}
                onChange={(e) => setAutoAcceptOnPair(e.target.checked)}
                className="h-3.5 w-3.5 shrink-0 accent-[var(--text-primary)]"
              />
              <span>Auto-accept transfers from newly paired device (skip per-file approval)</span>
            </label>
            {tab === 'show-qr' && (
              <div className="flex flex-col items-center gap-4 text-center">
                <QrPreview value={qr?.uri ?? ''} size={184} />
                <p className="max-w-sm text-xs text-[var(--text-secondary)]">
                  Scan this QR code from Bridge on Android or another device. The pairing token expires in 5 minutes and is single-use.
                </p>
                {qr?.payload?.endpoints && (
                  <p className="mono tabular-nums text-[11px] text-[var(--text-secondary)]">
                    Endpoints: {qr.payload.endpoints.join(' · ')}
                  </p>
                )}
                <div className="flex w-full gap-2">
                  <button
                    type="button"
                    onClick={handleCopyUri}
                    className="flex flex-1 items-center justify-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    {copied ? <Check className="h-3.5 w-3.5 text-[var(--accent-success)]" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
                    <span>{copied ? 'Copied URI' : 'Copy Pairing URI'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={loadQr}
                    className="flex items-center justify-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Rotate</span>
                  </button>
                </div>
              </div>
            )}

            {tab === 'scan-qr' && (
              <form onSubmit={handlePairByUri} className="space-y-4">
                <div>
                  <label htmlFor={qrInputId} className="mb-1.5 block text-xs font-medium text-[var(--text-primary)]">
                    Bridge Pairing URI
                  </label>
                  <textarea
                    id={qrInputId}
                    rows={3}
                    value={qrInput}
                    onChange={(e) => setQrInput(e.target.value)}
                    placeholder="bridge://pair?v=1&id=..."
                    required
                    className="mono w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
                  />
                </div>
                <button
                  type="submit"
                  disabled={busy || !qrInput.trim()}
                  className="w-full rounded bg-[var(--text-primary)] px-3 py-2 text-xs font-semibold text-[var(--bg-canvas)] disabled:opacity-40"
                >
                  {busy ? 'Verifying TLS Pin…' : 'Verify & Pair Device'}
                </button>
              </form>
            )}

            {tab === 'manual' && (
              <form onSubmit={handlePairManual} className="space-y-4">
                <div>
                  <label htmlFor={ipInputId} className="mb-1.5 block text-xs font-medium text-[var(--text-primary)]">
                    Device IP &amp; Port
                  </label>
                  <div className="flex gap-2">
                    <input
                      id={ipInputId}
                      type="text"
                      value={manualAddr}
                      onChange={(e) => setManualAddr(e.target.value)}
                      placeholder="192.168.1.42:53317"
                      required
                      className="mono flex-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
                    />
                    <button
                      type="button"
                      onClick={handleProbe}
                      disabled={busy || !manualAddr.trim()}
                      className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)] disabled:opacity-40"
                    >
                      <Wifi className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Diagnose</span>
                    </button>
                  </div>
                </div>

                <div>
                  <label htmlFor={pinInputId} className="mb-1.5 block text-xs font-medium text-[var(--text-primary)]">
                    Pairing PIN (optional)
                  </label>
                  <input
                    id={pinInputId}
                    type="text"
                    value={pin}
                    onChange={(e) => setPin(e.target.value)}
                    placeholder="Leave blank to use 6-digit SAS approval"
                    className="mono w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
                  />
                </div>

                {diag && (
                  <div className="space-y-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
                    <div className="flex justify-between">
                      <span className="text-[var(--text-secondary)]">TCP Reachable</span>
                      <span className={diag.tcpReachable ? 'text-[var(--accent-success)]' : 'text-[var(--accent-danger)]'}>
                        {diag.tcpReachable ? `Yes (${diag.tcpLatencyMs} ms)` : 'No'}
                      </span>
                    </div>
                    <div className="flex justify-between">
                      <span className="text-[var(--text-secondary)]">TLS 1.3 Identity</span>
                      <span className={diag.tls13Verified ? 'text-[var(--accent-success)]' : 'text-[var(--accent-danger)]'}>
                        {diag.tls13Verified ? `${diag.peerName} (Verified)` : 'Unverified'}
                      </span>
                    </div>
                    {diag.certSha256 && (
                      <p className="mono truncate pt-1 text-[11px] text-[var(--text-secondary)]">
                        Cert SHA-256: {diag.certSha256}
                      </p>
                    )}
                    {diag.error && <p className="text-[var(--accent-danger)]">{diag.error}</p>}
                  </div>
                )}

                <button
                  type="submit"
                  disabled={busy || !manualAddr.trim()}
                  className="w-full rounded bg-[var(--text-primary)] px-3 py-2 text-xs font-semibold text-[var(--bg-canvas)] disabled:opacity-40"
                >
                  {busy ? 'Handshaking…' : 'Send Pairing Request'}
                </button>
              </form>
            )}
          </>
        )}

        {error && (
          <p role="alert" className="mt-3 rounded border border-[var(--accent-danger)]/40 bg-[var(--accent-danger)]/10 px-3 py-2 text-xs text-[var(--accent-danger)]">
            {error}
          </p>
        )}
      </div>
    </dialog>
  );
}
