import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowDownLeft,
  ArrowUpRight,
  Battery,
  BatteryCharging,
  BellRing,
  Check,
  Clipboard as ClipboardIcon,
  Copy,
  FileUp,
  FolderOpen,
  FolderUp,
  Home,
  Inbox,
  Laptop,
  Pause,
  Play,
  Plus,
  QrCode,
  RefreshCw,
  Search,
  Send,
  Settings as SettingsIcon,
  Share2,
  ShieldCheck,
  Smartphone,
  Star,
  Trash2,
  X,
  Zap,
} from 'lucide-react';
import { AutomateView } from './components/AutomateView';
import { BridgeLogo } from './components/BridgeLogo';
import { CommandSearchDialog, type CommandAction } from './components/CommandSearchDialog';
import { HandoffView } from './components/HandoffView';
import { InboxView } from './components/InboxView';
import { IncomingTransferDialog } from './components/IncomingTransferDialog';
import { PairingDialog } from './components/PairingDialog';
import { RemoteBrowseDialog } from './components/RemoteBrowseDialog';
import { SendTextDialog } from './components/SendTextDialog';
import { SettingsDialog } from './components/SettingsDialog';
import { ToastStack, type ToastItem } from './components/ToastStack';
import { WebShareDialog } from './components/WebShareDialog';
import { bridgeApi, isWailsRuntime } from './lib/bridgeApi';
import { formatBytes, formatEta, formatRelativeTime, formatSpeed, osDisplay } from './lib/format';
import type {
  AutomationRule,
  AutomationRun,
  ClipboardEntry,
  ConflictPolicy,
  DiagnosticReport,
  DiscoveredPeer,
  HandoffPackage,
  InboxItem,
  InboxViewMode,
  LocalIdentityInfo,
  MirroredNotification,
  PendingSession,
  RelayStatus,
  SearchResult,
  Settings,
  TransferRecord,
  TrustedDevice,
} from './types';

type NavSection = 'home' | 'inbox' | 'handoff' | 'transfers' | 'clipboard' | 'devices' | 'automate';

const DEFAULT_SETTINGS: Settings = {
  deviceName: 'MacBook',
  downloadDir: '~/Downloads/Bridge',
  port: 53317,
  conflictPolicy: 'rename',
  autoAcceptTrusted: false,
  clipboardSync: false,
  autoSyncScreenshots: false,
  notificationMirrorEnabled: false,
  autoCopyOtp: false,
  quietMode: false,
  launchAtStartup: false,
  excludedClipboardApps: ['1Password', 'Bitwarden', 'Keychain Access', 'KeePassXC'],
  remoteRelayEnabled: false,
  relayServerUrl: '',
};

function DeviceIcon({ os }: { os: string }) {
  const lower = os.toLowerCase();
  if (lower.includes('android') || lower.includes('ios')) {
    return <Smartphone className="h-4 w-4 text-[var(--text-secondary)]" aria-hidden="true" />;
  }
  return <Laptop className="h-4 w-4 text-[var(--text-secondary)]" aria-hidden="true" />;
}

export type ThemeMode = 'system' | 'dark' | 'light';

function readStoredTheme(): ThemeMode {
  try {
    const saved = localStorage.getItem('bridge-theme');
    if (saved === 'system' || saved === 'dark' || saved === 'light') return saved;
  } catch {
    // Ignore storage access errors in restricted webviews.
  }
  return 'system';
}

function readInboxLastSeenAt(): number {
  try {
    const raw = localStorage.getItem('bridge-inbox-last-seen-at');
    const parsed = raw ? Number(raw) : 0;
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  } catch {
    return 0;
  }
}

export function App() {
  const [section, setSection] = useState<NavSection>('home');
  const [theme, setTheme] = useState<ThemeMode>(readStoredTheme);

  const [identity, setIdentity] = useState<LocalIdentityInfo | null>(null);
  const [settings, setSettings] = useState<Settings>(DEFAULT_SETTINGS);
  const [trustedDevices, setTrustedDevices] = useState<TrustedDevice[]>([]);
  const [discoveredPeers, setDiscoveredPeers] = useState<DiscoveredPeer[]>([]);
  const [pendingPairings, setPendingPairings] = useState<PendingSession[]>([]);
  const [transfers, setTransfers] = useState<TransferRecord[]>([]);
  const [clipboardHistory, setClipboardHistory] = useState<ClipboardEntry[]>([]);
  const [clipboardPaused, setClipboardPaused] = useState(false);
  const [inboxItems, setInboxItems] = useState<InboxItem[]>([]);
  const [allActiveInbox, setAllActiveInbox] = useState<InboxItem[]>([]);
  const [inboxLastSeenAt, setInboxLastSeenAt] = useState<number>(readInboxLastSeenAt);
  const recentInbox = useMemo(() => allActiveInbox.slice(0, 3), [allActiveInbox]);
  const [inboxView, setInboxView] = useState<InboxViewMode>('all');
  const [inboxKind, setInboxKind] = useState('all');
  const [inboxDevice, setInboxDevice] = useState('');
  const [inboxQuery, setInboxQuery] = useState('');
  const [handoffs, setHandoffs] = useState<HandoffPackage[]>([]);
  const [automationRules, setAutomationRules] = useState<AutomationRule[]>([]);
  const [automationRuns, setAutomationRuns] = useState<AutomationRun[]>([]);
  const [relayStatus, setRelayStatus] = useState<RelayStatus | null>(null);
  const [mirroredNotifs, setMirroredNotifs] = useState<MirroredNotification[]>([]);
  const [activeOtp, setActiveOtp] = useState<MirroredNotification | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);

  const [selectedDeviceId, setSelectedDeviceId] = useState('');
  const [transferQuery, setTransferQuery] = useState('');
  const [transferFilter, setTransferFilter] = useState<'all' | 'active' | 'completed'>('all');
  const [clipboardDraft, setClipboardDraft] = useState('');
  const [editingAliasId, setEditingAliasId] = useState<string | null>(null);
  const [editingAliasValue, setEditingAliasValue] = useState('');
  const [probingDeviceId, setProbingDeviceId] = useState<string | null>(null);
  const [probeResults, setProbeResults] = useState<Record<string, DiagnosticReport>>({});
  const [cleaningDuplicates, setCleaningDuplicates] = useState(false);

  const [pairDialogOpen, setPairDialogOpen] = useState(false);
  const [pairInitialAddr, setPairInitialAddr] = useState('');
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [sendTextOpen, setSendTextOpen] = useState(false);
  const [webShareOpen, setWebShareOpen] = useState(false);
  const [webShareMode, setWebShareMode] = useState<'download' | 'receive'>('download');
  const [remoteBrowseOpen, setRemoteBrowseOpen] = useState(false);
  const [remoteBrowseDeviceId, setRemoteBrowseDeviceId] = useState('');
  const [remoteBrowseTab, setRemoteBrowseTab] = useState<'browse' | 'my-folders'>('browse');
  const [approvalTransfer, setApprovalTransfer] = useState<TransferRecord | null>(null);

  const [dragActive, setDragActive] = useState(false);
  const [windowDragActive, setWindowDragActive] = useState(false);
  const windowDragDepth = useRef(0);
  const [pastedDraft, setPastedDraft] = useState('');
  const [announcement, setAnnouncement] = useState('');
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [bannerError, setBannerError] = useState('');
  const [copiedClipId, setCopiedClipId] = useState('');

  const dismissToast = useCallback((id: string) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const notify = useCallback((message: string, tone: ToastItem['tone'] = 'info') => {
    setAnnouncement(message);
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    setToasts((prev) => [...prev.slice(-3), { id, message, tone }]);
    setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 3400);
  }, []);

  const wailsReady = isWailsRuntime();

  useEffect(() => {
    try {
      localStorage.setItem('bridge-theme', theme);
    } catch {
      // Ignore storage access errors.
    }
    const mq = window.matchMedia?.('(prefers-color-scheme: dark)');
    const apply = () => {
      const resolved = theme === 'system' ? (mq?.matches ? 'dark' : 'light') : theme;
      document.documentElement.setAttribute('data-theme', resolved);
    };
    apply();
    if (theme !== 'system' || !mq) return;
    mq.addEventListener('change', apply);
    return () => mq.removeEventListener('change', apply);
  }, [theme]);

  const refreshInbox = useCallback(async () => {
    if (!isWailsRuntime()) return;
    try {
      const [filtered, homeRecent] = await Promise.all([
        bridgeApi.listInboxItems({
          view: inboxView,
          kind: inboxKind,
          deviceId: inboxDevice,
          query: inboxQuery,
          limit: 200,
        }),
        bridgeApi.listInboxItems({ view: 'all', limit: 50 }),
      ]);
      setInboxItems(filtered ?? []);
      setAllActiveInbox(homeRecent ?? []);
    } catch {
      // Ignore transient refresh errors; primary sync reports banner errors.
    }
  }, [inboxDevice, inboxKind, inboxQuery, inboxView]);

  const refreshHandoffs = useCallback(async () => {
    if (!isWailsRuntime()) return;
    try {
      const list = await bridgeApi.listHandoffs('all', 100);
      setHandoffs(list ?? []);
    } catch {
      // Ignore transient errors.
    }
  }, []);

  const refreshAutomate = useCallback(async () => {
    if (!isWailsRuntime()) return;
    try {
      const [rules, runs] = await Promise.all([
        bridgeApi.listAutomationRules(),
        bridgeApi.listAutomationRuns(50),
      ]);
      setAutomationRules(rules ?? []);
      setAutomationRuns(runs ?? []);
    } catch {
      // Ignore transient errors.
    }
  }, []);

  const refreshAll = useCallback(async () => {
    if (!isWailsRuntime()) return;
    try {
      const [id, cfg, trusted, peers, pending, trs, clipHist, paused, filteredInbox, homeInbox, hList, rulesList, runsList, relStat, notifList] = await Promise.all([
        bridgeApi.getIdentity(),
        bridgeApi.getSettings(),
        bridgeApi.listTrustedDevices(false),
        bridgeApi.listDiscoveredPeers(),
        bridgeApi.listPendingPairings(),
        bridgeApi.listTransfers('', 100),
        bridgeApi.listClipboardHistory(50),
        bridgeApi.isClipboardPaused(),
        bridgeApi.listInboxItems({
          view: inboxView,
          kind: inboxKind,
          deviceId: inboxDevice,
          query: inboxQuery,
          limit: 200,
        }),
        bridgeApi.listInboxItems({ view: 'all', limit: 50 }),
        bridgeApi.listHandoffs('all', 100),
        bridgeApi.listAutomationRules(),
        bridgeApi.listAutomationRuns(50),
        bridgeApi.getRelayStatus(),
        bridgeApi.listMirroredNotifications(),
      ]);
      setIdentity(id);
      setSettings(cfg);
      setTrustedDevices(trusted ?? []);
      setDiscoveredPeers(peers ?? []);
      setPendingPairings(pending ?? []);
      setTransfers(trs ?? []);
      setClipboardHistory(clipHist ?? []);
      setClipboardPaused(paused);
      setInboxItems(filteredInbox ?? []);
      setAllActiveInbox(homeInbox ?? []);
      setHandoffs(hList ?? []);
      setAutomationRules(rulesList ?? []);
      setAutomationRuns(runsList ?? []);
      setRelayStatus(relStat);
      setMirroredNotifs(notifList ?? []);

      if (!selectedDeviceId && trusted && trusted.length > 0) {
        setSelectedDeviceId(trusted[0].deviceId);
      }
      const pendingApproval = (trs ?? []).find((t) => t.status === 'pending_approval' && t.direction === 'receive');
      if (pendingApproval) {
        setApprovalTransfer(pendingApproval);
      }
    } catch (e) {
      setBannerError(e instanceof Error ? e.message : 'Unable to sync Bridge engine state');
    }
  }, [inboxDevice, inboxKind, inboxQuery, inboxView, selectedDeviceId]);

  useEffect(() => {
    void refreshAll();
    const timer = setInterval(() => {
      void refreshAll();
    }, 5000);
    return () => clearInterval(timer);
  }, [refreshAll]);

  // Subscribe to Wails live events & OS drag-and-drop.
  useEffect(() => {
    const rt = window.runtime;
    if (!rt) return;

    const unsubs = [
      rt.EventsOn('discovery:updated', (data) => {
        if (Array.isArray(data)) setDiscoveredPeers(data as DiscoveredPeer[]);
      }),
      rt.EventsOn('device:paired', () => {
        void refreshAll();
        notify('New device paired and verified.', 'success');
      }),
      rt.EventsOn('pair:pending', (data) => {
        if (data) {
          setPendingPairings((prev) => [...prev.filter((p) => p.sessionId !== (data as PendingSession).sessionId), data as PendingSession]);
          setSection('devices');
          notify('Incoming pairing request awaiting SAS verification.', 'warning');
        }
      }),
      rt.EventsOn('transfer:updated', (data) => {
        const updated = data as TransferRecord;
        if (!updated?.id) return;
        setTransfers((prev) => {
          const idx = prev.findIndex((t) => t.id === updated.id);
          if (idx === -1) return [updated, ...prev];
          const copy = [...prev];
          copy[idx] = updated;
          return copy;
        });
      }),
      rt.EventsOn('transfer:incoming_approval', (data) => {
        const tr = data as TransferRecord;
        if (tr?.id) {
          setApprovalTransfer(tr);
          notify(`Incoming transfer from ${tr.peerName}`, 'info');
        }
      }),
      rt.EventsOn('clipboard:received', (data) => {
        const entry = data as ClipboardEntry;
        if (entry?.id) {
          setClipboardHistory((prev) => [entry, ...prev.filter((c) => c.id !== entry.id)]);
          notify(`Clipboard item received from ${entry.peerName}`, 'info');
        }
      }),
      rt.EventsOn('inbox:updated', () => {
        void refreshInbox();
      }),
      rt.EventsOn('webshare:received', (data) => {
        void refreshInbox();
        const msg = (data as { title?: string })?.title;
        if (msg) notify(msg, 'success');
      }),
      rt.EventsOn('handoff:received', (data) => {
        const pkg = data as HandoffPackage;
        void refreshHandoffs();
        if (pkg?.title) {
          notify(`Handoff received: ${pkg.title}`, 'success');
        }
      }),
      rt.EventsOn('handoff:updated', () => {
        void refreshHandoffs();
      }),
      rt.EventsOn('automation:run', () => {
        void refreshAutomate();
      }),
      rt.EventsOn('automation:confirm', () => {
        void refreshAutomate();
        notify('Automation rule requires your confirmation.', 'warning');
      }),
      rt.EventsOn('automation:open_url', (data) => {
        if (typeof data === 'string' && data) {
          void bridgeApi.openSafeURL(data);
        }
      }),
      rt.EventsOn('ui:select_device', (data) => {
        if (typeof data === 'string' && data) {
          setSelectedDeviceId(data);
          setSection('home');
        }
      }),
      rt.EventsOn('device:ping', (data) => {
        const peerName = (data as { peerName?: string })?.peerName || 'Paired device';
        notify(`Ping received from ${peerName}`, 'info');
      }),
      rt.EventsOn('notification:received', (data) => {
        const notif = data as MirroredNotification;
        if (!notif?.id) return;
        setMirroredNotifs((prev) => [notif, ...prev.filter((n) => n.id !== notif.id)].slice(0, 50));
        if (notif.otpCode) {
          setActiveOtp(notif);
          notify(`2FA code ${notif.otpCode} from ${notif.appName}`, 'success');
        }
      }),
    ];

    if (rt.OnFileDrop) {
      rt.OnFileDrop((_x, _y, paths) => {
        setDragActive(false);
        setWindowDragActive(false);
        windowDragDepth.current = 0;
        if (!paths?.length) return;
        const target = selectedDeviceId || trustedDevices[0]?.deviceId;
        if (!target) {
          setBannerError('Pair or select a device before dropping files.');
          return;
        }
        void bridgeApi.sendPaths(target, paths).then(() => {
          setSection('transfers');
          notify(`Started sending ${paths.length} item(s).`, 'success');
        }).catch((err: unknown) => {
          setBannerError(err instanceof Error ? err.message : 'File send failed');
        });
      }, false);
    }

    return () => {
      for (const off of unsubs) off?.();
    };
  }, [notify, refreshAll, refreshAutomate, refreshHandoffs, refreshInbox, selectedDeviceId, trustedDevices]);

  // Global keyboard shortcuts.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey)) return;
      if (e.key === '1') { e.preventDefault(); setSection('home'); }
      else if (e.key === '2') { e.preventDefault(); setSection('inbox'); }
      else if (e.key === '3') { e.preventDefault(); setSection('handoff'); }
      else if (e.key === '4') { e.preventDefault(); setSection('transfers'); }
      else if (e.key === '5') { e.preventDefault(); setSection('clipboard'); }
      else if (e.key === '6') { e.preventDefault(); setSection('devices'); }
      else if (e.key === '7') { e.preventDefault(); setSection('automate'); }
      else if (e.key === ',') { e.preventDefault(); setSettingsOpen(true); }
      else if (e.key.toLowerCase() === 'k') { e.preventDefault(); setSearchOpen((prev) => !prev); }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const peerMap = useMemo(() => {
    const m = new Map<string, DiscoveredPeer>();
    for (const p of discoveredPeers) m.set(p.deviceId, p);
    return m;
  }, [discoveredPeers]);

  const onlineTrustedCount = useMemo(() => {
    return trustedDevices.filter((d) => peerMap.get(d.deviceId)?.online).length;
  }, [trustedDevices, peerMap]);

  const unpairedPeers = useMemo(() => {
    const trustedIds = new Set(trustedDevices.map((d) => d.deviceId));
    const trustedEndpoints = new Set(
      trustedDevices.filter((d) => d.lastIp && d.port).map((d) => `${d.lastIp}:${d.port}`)
    );
    return discoveredPeers.filter((p) => {
      if (trustedIds.has(p.deviceId)) return false;
      if (p.addresses?.some((ip) => trustedEndpoints.has(`${ip}:${p.port}`))) return false;
      return true;
    });
  }, [discoveredPeers, trustedDevices]);

  const activeTransfers = useMemo(
    () => transfers.filter((t) => ['in_progress', 'queued', 'paused', 'pending_approval'].includes(t.status)),
    [transfers]
  );

  const filteredTransfers = useMemo(() => {
    const q = transferQuery.trim().toLowerCase();
    return transfers.filter((t) => {
      if (transferFilter === 'active' && !['in_progress', 'queued', 'paused', 'pending_approval'].includes(t.status)) {
        return false;
      }
      if (transferFilter === 'completed' && t.status !== 'completed') {
        return false;
      }
      if (!q) return true;
      return (
        t.peerName.toLowerCase().includes(q) ||
        t.id.toLowerCase().includes(q) ||
        (t.items ?? []).some((i) => i.relPath.toLowerCase().includes(q))
      );
    });
  }, [transfers, transferFilter, transferQuery]);

  const activeTargetId = selectedDeviceId || trustedDevices[0]?.deviceId || '';
  const activeTargetDevice = useMemo(
    () => trustedDevices.find((d) => d.deviceId === activeTargetId) ?? null,
    [trustedDevices, activeTargetId],
  );

  // Paste-to-send (Cmd/Ctrl+V) on Home when focus is not in an input field.
  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      if (section !== 'home' || !activeTargetId) return;
      if (pairDialogOpen || settingsOpen || sendTextOpen || webShareOpen || remoteBrowseOpen || searchOpen || approvalTransfer) {
        return;
      }
      const el = document.activeElement as HTMLElement | null;
      if (el && (['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable)) {
        return;
      }
      const text = e.clipboardData?.getData('text/plain')?.trim();
      if (!text) return;
      e.preventDefault();
      setPastedDraft(text);
    };
    window.addEventListener('paste', onPaste);
    return () => window.removeEventListener('paste', onPaste);
  }, [section, activeTargetId, pairDialogOpen, settingsOpen, sendTextOpen, webShareOpen, remoteBrowseOpen, searchOpen, approvalTransfer]);

  const handleSelectFiles = async () => {
    if (!activeTargetId) {
      setPairDialogOpen(true);
      return;
    }
    setBannerError('');
    try {
      const tr = await bridgeApi.selectFilesAndSend(activeTargetId);
      if (tr) {
        setSection('transfers');
        notify(`Sending ${tr.totalFiles} file(s) to ${tr.peerName}.`, 'success');
      }
    } catch (e) {
      setBannerError(e instanceof Error ? e.message : 'Unable to send files');
    }
  };

  const handleSelectFolder = async () => {
    if (!activeTargetId) {
      setPairDialogOpen(true);
      return;
    }
    setBannerError('');
    try {
      const tr = await bridgeApi.selectFolderAndSend(activeTargetId);
      if (tr) {
        setSection('transfers');
        notify(`Sending folder (${tr.totalFiles} files) to ${tr.peerName}.`, 'success');
      }
    } catch (e) {
      setBannerError(e instanceof Error ? e.message : 'Unable to send folder');
    }
  };

  const handleSendText = async (deviceId: string, text: string) => {
    const tr = await bridgeApi.sendText(deviceId, text);
    if (tr) {
      setTransfers((prev) => [tr, ...prev.filter((x) => x.id !== tr.id)]);
      notify(`Sent text to ${tr.peerName}.`, 'success');
    }
  };

  const handleRespondApproval = async (
    transferId: string,
    accept: boolean,
    policy: ConflictPolicy,
    alwaysAccept = false,
  ) => {
    const peerId = approvalTransfer?.peerDeviceId;
    if (accept && alwaysAccept && peerId) {
      const dev = trustedDevices.find((d) => d.deviceId === peerId);
      if (dev && !dev.autoAccept) {
        await bridgeApi.updateTrustedDevice({ ...dev, autoAccept: true });
        notify(`Auto-accept enabled for ${dev.name} — future transfers arrive automatically.`, 'success');
      }
    }
    await bridgeApi.respondIncomingTransfer(transferId, accept, policy);
    setApprovalTransfer(null);
    void refreshAll();
  };

  const handlePushClipboard = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeTargetId || !clipboardDraft.trim()) return;
    setBannerError('');
    try {
      const entry = await bridgeApi.pushClipboard(activeTargetId, clipboardDraft);
      setClipboardHistory((prev) => [entry, ...prev]);
      setClipboardDraft('');
      notify('Clipboard item pushed securely.', 'success');
    } catch (err) {
      setBannerError(err instanceof Error ? err.message : 'Clipboard push blocked');
    }
  };

  const handleToggleClipboardPaused = async () => {
    const next = !clipboardPaused;
    await bridgeApi.setClipboardPaused(next);
    setClipboardPaused(next);
    notify(next ? 'Clipboard sync paused.' : 'Clipboard sync resumed.', 'info');
  };

  const handleCopyClipboardEntry = async (entry: ClipboardEntry) => {
    await navigator.clipboard.writeText(entry.content);
    setCopiedClipId(entry.id);
    notify('Copied to clipboard.', 'success');
    setTimeout(() => setCopiedClipId(''), 1500);
  };

  const handleSaveAlias = async (dev: TrustedDevice) => {
    if (!editingAliasValue.trim()) return;
    await bridgeApi.updateTrustedDevice({ ...dev, name: editingAliasValue.trim() });
    setEditingAliasId(null);
    notify(`Renamed device to ${editingAliasValue.trim()}.`, 'success');
    void refreshAll();
  };

  const staleDuplicates = useMemo(() => {
    const isOnline = (d: TrustedDevice) => Boolean(peerMap.get(d.deviceId)?.online);
    const freshness = (d: TrustedDevice) => Math.max(d.lastSeenAt || 0, d.pairedAt || 0);
    const outranks = (a: TrustedDevice, b: TrustedDevice) => {
      const aOn = isOnline(a);
      const bOn = isOnline(b);
      if (aOn !== bOn) return aOn;
      const aTime = freshness(a);
      const bTime = freshness(b);
      if (aTime !== bTime) return aTime > bTime;
      return a.deviceId < b.deviceId;
    };
    return trustedDevices.filter((dev) => {
      if (isOnline(dev)) return false;
      const normName = dev.name.trim().toLowerCase();
      const endpoint = dev.lastIp && dev.port > 0 ? `${dev.lastIp}:${dev.port}` : '';
      return trustedDevices.some((other) => {
        if (other.deviceId === dev.deviceId) return false;
        const otherName = other.name.trim().toLowerCase();
        const otherEndpoint = other.lastIp && other.port > 0 ? `${other.lastIp}:${other.port}` : '';
        const sameName = Boolean(normName && otherName && normName === otherName);
        const sameEndpoint = Boolean(endpoint && otherEndpoint && endpoint === otherEndpoint);
        return (sameName || sameEndpoint) && outranks(other, dev);
      });
    });
  }, [trustedDevices, peerMap]);

  const handleProbeDevice = async (dev: TrustedDevice) => {
    const addr = dev.lastIp && dev.port > 0 ? `${dev.lastIp}:${dev.port}` : '';
    if (!addr) {
      setProbeResults((prev) => ({
        ...prev,
        [dev.deviceId]: {
          address: '',
          tcpReachable: false,
          tcpLatencyMs: 0,
          tls13Verified: false,
          error: 'No saved IP address for this device yet.',
        },
      }));
      return;
    }
    setProbingDeviceId(dev.deviceId);
    try {
      const report = await bridgeApi.probeEndpoint(addr);
      setProbeResults((prev) => ({ ...prev, [dev.deviceId]: report }));
    } catch (e) {
      setProbeResults((prev) => ({
        ...prev,
        [dev.deviceId]: {
          address: addr,
          tcpReachable: false,
          tcpLatencyMs: 0,
          tls13Verified: false,
          error: e instanceof Error ? e.message : 'Connection probe failed',
        },
      }));
    } finally {
      setProbingDeviceId((cur) => (cur === dev.deviceId ? null : cur));
    }
  };

  const handleCleanDuplicates = async () => {
    if (staleDuplicates.length === 0 || cleaningDuplicates) return;
    setCleaningDuplicates(true);
    try {
      let removed = 0;
      for (const dev of staleDuplicates) {
        await bridgeApi.deleteDevice(dev.deviceId);
        removed += 1;
      }
      setProbeResults((prev) => {
        const next = { ...prev };
        for (const dev of staleDuplicates) delete next[dev.deviceId];
        return next;
      });
      notify(`Removed ${removed} offline duplicate device${removed === 1 ? '' : 's'}.`, 'success');
      await refreshAll();
    } catch (e) {
      setBannerError(e instanceof Error ? e.message : 'Failed to clean duplicate devices');
    } finally {
      setCleaningDuplicates(false);
    }
  };

  useEffect(() => {
    if (!activeOtp) return;
    const t = setTimeout(() => setActiveOtp(null), 90_000);
    return () => clearTimeout(t);
  }, [activeOtp]);

  const handleDismissNotif = async (id: string) => {
    setMirroredNotifs((prev) => prev.filter((n) => n.id !== id));
    if (activeOtp?.id === id) setActiveOtp(null);
    if (isWailsRuntime()) {
      await bridgeApi.dismissMirroredNotification(id).catch(() => {});
    }
  };

  const handleCopyOtp = async (code: string) => {
    if (isWailsRuntime()) {
      await bridgeApi.copyTextToClipboard(code).catch(() => navigator.clipboard.writeText(code));
    } else {
      await navigator.clipboard.writeText(code);
    }
    notify(`Copied OTP ${code}.`, 'success');
  };

  const activeHandoffsCount = useMemo(
    () => handoffs.filter((h) => h.status === 'active').length,
    [handoffs],
  );

  const pendingConfirmCount = useMemo(
    () => automationRuns.filter((r) => r.status === 'pending_confirm').length,
    [automationRuns],
  );

  useEffect(() => {
    if (section !== 'inbox') return;
    const latest = Math.max(Date.now(), ...allActiveInbox.map((it) => it.createdAt || 0));
    setInboxLastSeenAt((prev) => {
      if (latest <= prev) return prev;
      try {
        localStorage.setItem('bridge-inbox-last-seen-at', String(latest));
      } catch {
        // Ignore storage access errors.
      }
      return latest;
    });
  }, [section, allActiveInbox]);

  const unreadInboxCount = useMemo(() => {
    if (section === 'inbox') return 0;
    return allActiveInbox.filter((it) => (it.createdAt || 0) > inboxLastSeenAt).length;
  }, [allActiveInbox, inboxLastSeenAt, section]);

  const navItems: { id: NavSection; label: string; icon: typeof Home; badge?: number }[] = [
    { id: 'home', label: 'Home', icon: Home },
    { id: 'inbox', label: 'Inbox', icon: Inbox, badge: unreadInboxCount },
    { id: 'handoff', label: 'Handoff', icon: Share2, badge: activeHandoffsCount },
    { id: 'transfers', label: 'Transfers', icon: FileUp, badge: activeTransfers.length },
    { id: 'clipboard', label: 'Clipboard', icon: ClipboardIcon },
    { id: 'devices', label: 'Devices', icon: Laptop, badge: pendingPairings.length },
    { id: 'automate', label: 'Automate', icon: Zap, badge: pendingConfirmCount },
  ];

  const handleSelectSearchHit = (hit: SearchResult) => {
    if (hit.sourceType === 'inbox') {
      setInboxQuery(hit.title);
      setSection('inbox');
    } else if (hit.sourceType === 'handoff') {
      setSection('handoff');
    } else if (hit.sourceType === 'transfer') {
      setTransferQuery(hit.title);
      setSection('transfers');
    } else if (hit.sourceType === 'clipboard') {
      setSection('clipboard');
    } else if (hit.sourceType === 'device') {
      setSection('devices');
    }
  };

  const isMac = (identity?.os ?? '').toLowerCase() === 'darwin' || navigator.platform.toLowerCase().includes('mac');

  const cycleTheme = useCallback(() => {
    setTheme((prev) => {
      const next: ThemeMode = prev === 'system' ? 'dark' : prev === 'dark' ? 'light' : 'system';
      const label = next === 'system' ? 'System' : next === 'dark' ? 'Dark' : 'Light';
      notify(`Theme switched to ${label}.`, 'info');
      return next;
    });
  }, [notify]);

  const commandActions = useMemo<CommandAction[]>(() => {
    const mod = isMac ? '⌘' : 'Ctrl+';
    const nextThemeLabel = theme === 'system' ? 'Dark' : theme === 'dark' ? 'Light' : 'System';
    return [
      {
        id: 'pair',
        label: 'Pair Device',
        subtitle: 'Scan QR or connect by IP with SAS verification',
        keywords: ['connect', 'qr', 'ip', 'add'],
        icon: <Plus className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => {
          setPairInitialAddr('');
          setPairDialogOpen(true);
        },
      },
      {
        id: 'send-files',
        label: 'Send Files',
        subtitle: activeTargetDevice ? `To ${activeTargetDevice.name}` : 'Pick a trusted device first',
        keywords: ['upload', 'transfer', 'file'],
        icon: <FileUp className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => void handleSelectFiles(),
      },
      {
        id: 'send-folder',
        label: 'Send Folder',
        subtitle: activeTargetDevice ? `To ${activeTargetDevice.name}` : 'Pick a trusted device first',
        keywords: ['directory', 'transfer', 'folder'],
        icon: <FolderUp className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => void handleSelectFolder(),
      },
      {
        id: 'send-text',
        label: 'Send Text / Link',
        subtitle: 'Send a note or URL directly to a peer',
        keywords: ['note', 'url', 'message', 'paste'],
        icon: <Send className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSendTextOpen(true),
      },
      {
        id: 'qr-share',
        label: 'Create Temporary QR Share',
        subtitle: 'Share files with any browser on local Wi-Fi',
        keywords: ['webshare', 'browser', 'link', 'qr'],
        icon: <QrCode className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => {
          setWebShareMode('download');
          setWebShareOpen(true);
        },
      },
      {
        id: 'cycle-theme',
        label: `Switch Theme to ${nextThemeLabel}`,
        subtitle: `Current: ${theme} (System → Dark → Light)`,
        keywords: ['theme', 'appearance', 'dark', 'light', 'system'],
        icon: <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: cycleTheme,
      },
      {
        id: 'settings',
        label: 'Open Settings',
        subtitle: 'Identity, theme, relay, conflict policy',
        shortcut: `${mod},`,
        keywords: ['preferences', 'config', 'relay'],
        icon: <SettingsIcon className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSettingsOpen(true),
      },
      {
        id: 'nav-inbox',
        label: 'Go to Inbox',
        shortcut: `${mod}2`,
        keywords: ['navigate', 'jump', 'ocr', 'notes'],
        icon: <Inbox className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSection('inbox'),
      },
      {
        id: 'nav-handoff',
        label: 'Go to Handoff',
        shortcut: `${mod}3`,
        keywords: ['navigate', 'jump', 'resume'],
        icon: <Share2 className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSection('handoff'),
      },
      {
        id: 'nav-transfers',
        label: 'Go to Transfers',
        shortcut: `${mod}4`,
        keywords: ['navigate', 'jump', 'history', 'progress'],
        icon: <FileUp className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSection('transfers'),
      },
      {
        id: 'nav-clipboard',
        label: 'Go to Clipboard',
        shortcut: `${mod}5`,
        keywords: ['navigate', 'jump', 'copy'],
        icon: <ClipboardIcon className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSection('clipboard'),
      },
      {
        id: 'nav-devices',
        label: 'Go to Devices',
        shortcut: `${mod}6`,
        keywords: ['navigate', 'jump', 'peers', 'diagnose'],
        icon: <Laptop className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSection('devices'),
      },
      {
        id: 'nav-automate',
        label: 'Go to Automate',
        shortcut: `${mod}7`,
        keywords: ['navigate', 'jump', 'rules'],
        icon: <Zap className="h-3.5 w-3.5" aria-hidden="true" />,
        onSelect: () => setSection('automate'),
      },
    ];
  }, [activeTargetDevice, cycleTheme, handleSelectFiles, handleSelectFolder, isMac, theme]);

  return (
    <div
      className="relative flex h-screen w-screen overflow-hidden bg-[var(--bg-canvas)] text-[var(--text-primary)]"
      onDragEnter={(e) => {
        if (!e.dataTransfer?.types?.includes('Files')) return;
        e.preventDefault();
        windowDragDepth.current += 1;
        setWindowDragActive(true);
      }}
      onDragOver={(e) => {
        if (!e.dataTransfer?.types?.includes('Files')) return;
        e.preventDefault();
      }}
      onDragLeave={(e) => {
        if (!e.dataTransfer?.types?.includes('Files')) return;
        windowDragDepth.current = Math.max(0, windowDragDepth.current - 1);
        if (windowDragDepth.current === 0) {
          setWindowDragActive(false);
        }
      }}
      onDrop={() => {
        windowDragDepth.current = 0;
        setWindowDragActive(false);
        setDragActive(false);
      }}
    >
      {/* Full-window drag-and-drop overlay */}
      {windowDragActive && (
        <div
          className="pointer-events-none fixed inset-0 z-40 flex items-center justify-center bg-[var(--bg-canvas)]/85 backdrop-blur-sm"
          aria-hidden="true"
        >
          <div className="flex flex-col items-center gap-3 rounded-xl border-2 border-dashed border-[var(--text-primary)] bg-[var(--bg-surface)] px-12 py-10 text-center shadow-xl">
            <FileUp className="h-8 w-8 text-[var(--text-primary)]" />
            <p className="text-base font-semibold text-[var(--text-primary)]">
              {activeTargetDevice ? `Drop to send to ${activeTargetDevice.name}` : 'Pair a device to send files'}
            </p>
            <p className="text-xs text-[var(--text-secondary)]">
              Direct TLS 1.3 transfer · SHA-256 verified
            </p>
          </div>
        </div>
      )}

      {/* Live screen-reader status announcer */}
      <div className="visually-hidden" aria-live="polite" aria-atomic="true">
        {announcement}
      </div>

      {/* Minimal Left Navigation Rail */}
      <aside className="flex w-56 shrink-0 flex-col border-r border-[var(--border-subtle)] bg-[var(--bg-canvas)]">
        <div className={`wails-drag px-5 pb-4 ${isMac ? 'pt-9' : 'pt-5'}`}>
          <div className="wails-nodrag flex items-center gap-2.5">
            <BridgeLogo size={24} />
            <div className="text-base font-semibold leading-none tracking-tight text-[var(--text-primary)]">bridge</div>
          </div>
        </div>

        <nav aria-label="Primary" className="flex-1 space-y-1 px-3 py-2">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = section === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => setSection(item.id)}
                aria-current={active ? 'page' : undefined}
                className={`flex w-full items-center justify-between rounded-md px-3 py-2 text-xs font-medium transition-colors ${
                  active
                    ? 'bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-surface)] hover:text-[var(--text-primary)]'
                }`}
              >
                <span className="flex items-center gap-2.5">
                  <Icon className="h-4 w-4" aria-hidden="true" />
                  <span>{item.label}</span>
                </span>
                {item.badge !== undefined && item.badge > 0 && (
                  <span className="tabular-nums rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-1.5 py-0.5 text-[10px] text-[var(--text-primary)]">
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="space-y-2 border-t border-[var(--border-subtle)] p-3">
          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="flex w-full items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--bg-surface)] hover:text-[var(--text-primary)]"
          >
            <SettingsIcon className="h-4 w-4" aria-hidden="true" />
            <span>Settings</span>
          </button>
          <div className="px-3 text-[11px] text-[var(--text-secondary)]">
            <div className="flex items-center gap-1.5">
              <span className="inline-block h-1.5 w-1.5 rounded-full bg-[var(--accent-success)]" aria-hidden="true" />
              <span>
                TLS 1.3 · {relayStatus?.enabled && relayStatus?.connected ? 'LAN + Encrypted Relay' : 'Local-first'}
              </span>
            </div>
            {identity && (
              <div className="mono tabular-nums mt-1 truncate text-[10px] opacity-80">
                {identity.shortFingerprint}
              </div>
            )}
          </div>
        </div>
      </aside>

      {/* Main Content Canvas */}
      <main className="flex flex-1 flex-col overflow-hidden bg-[var(--bg-canvas)]">
        <header className="wails-drag flex h-12 shrink-0 items-center justify-between border-b border-[var(--border-subtle)] px-6">
          <div className="wails-nodrag flex items-center gap-2 text-xs text-[var(--text-secondary)]">
            <span className="font-medium text-[var(--text-primary)]">{settings.deviceName}</span>
            <span>·</span>
            <span className="tabular-nums">Port {identity?.port ?? settings.port}</span>
            {!wailsReady && (
              <span className="rounded border border-[var(--accent-warning)]/50 px-1.5 py-0.5 text-[10px] text-[var(--accent-warning)]">
                Preview Shell
              </span>
            )}
          </div>
          <div className="wails-nodrag flex items-center gap-2">
            <button
              type="button"
              onClick={() => setSearchOpen(true)}
              className="flex items-center gap-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-xs text-[var(--text-secondary)] hover:border-[var(--border-strong)] hover:text-[var(--text-primary)]"
            >
              <Search className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Search…</span>
              <kbd className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1 text-[10px]">
                {isMac ? '⌘K' : 'Ctrl+K'}
              </kbd>
            </button>
            <button
              type="button"
              onClick={() => {
                setWebShareMode('download');
                setWebShareOpen(true);
              }}
              className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
            >
              <QrCode className="h-3.5 w-3.5" aria-hidden="true" />
              <span>QR Share</span>
            </button>
            <button
              type="button"
              onClick={() => setSendTextOpen(true)}
              className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
            >
              <Send className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Send Text</span>
            </button>
            <button
              type="button"
              onClick={() => {
                setPairInitialAddr('');
                setPairDialogOpen(true);
              }}
              className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-2.5 py-1 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
            >
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Pair Device</span>
            </button>
          </div>
        </header>

        {activeOtp && activeOtp.otpCode && (
          <div
            role="status"
            className="mx-6 mt-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[var(--accent-success)]/60 bg-[var(--bg-surface)] px-4 py-3 text-xs"
          >
            <div className="flex flex-wrap items-center gap-2.5">
              <ShieldCheck className="h-4 w-4 text-[var(--accent-success)]" aria-hidden="true" />
              <span className="font-medium text-[var(--text-primary)]">
                {activeOtp.appName} · {activeOtp.peerName}
              </span>
              <span className="mono tabular-nums rounded border border-[var(--border-strong)] bg-[var(--bg-elevated)] px-2.5 py-0.5 text-sm font-semibold tracking-widest text-[var(--text-primary)]">
                {activeOtp.otpCode}
              </span>
              {settings.autoCopyOtp && (
                <span className="rounded bg-[var(--accent-success)]/15 px-2 py-0.5 text-[10px] font-medium text-[var(--accent-success)]">
                  Auto-copied
                </span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => void handleCopyOtp(activeOtp.otpCode ?? '')}
                className="flex items-center gap-1 rounded bg-[var(--text-primary)] px-3 py-1 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
              >
                <Copy className="h-3 w-3" aria-hidden="true" />
                <span>Copy Code</span>
              </button>
              <button
                type="button"
                onClick={() => setActiveOtp(null)}
                aria-label="Dismiss OTP banner"
                className="rounded p-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              >
                <X className="h-3.5 w-3.5" aria-hidden="true" />
              </button>
            </div>
          </div>
        )}

        {bannerError && (
          <div
            role="alert"
            className="mx-6 mt-4 flex items-center justify-between rounded border border-[var(--accent-danger)]/50 bg-[var(--bg-surface)] px-4 py-2.5 text-xs text-[var(--accent-danger)]"
          >
            <span>{bannerError}</span>
            <button type="button" onClick={() => setBannerError('')} aria-label="Dismiss error">
              <X className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          </div>
        )}

        <div className="flex-1 overflow-y-auto px-6 py-6">
          {/* HOME VIEW */}
          {section === 'home' && (
            <div className="mx-auto max-w-4xl space-y-6">
              <div>
                <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">
                  Everything, connected.
                </h1>
                <p className="mt-1 text-xs text-[var(--text-secondary)]">
                  Send files. Share text. Connect your devices. Privately.
                </p>
              </div>

              {/* Your Devices Strip */}
              <section aria-label="Your devices" className="space-y-3">
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2.5">
                    <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
                      Your devices
                    </h2>
                    <span className="tabular-nums flex items-center gap-1.5 text-xs text-[var(--text-primary)]">
                      <span
                        className={`inline-block h-2 w-2 rounded-full ${
                          onlineTrustedCount > 0 ? 'bg-[var(--accent-success)]' : 'bg-[var(--text-secondary)]'
                        }`}
                        aria-hidden="true"
                      />
                      <span>{onlineTrustedCount} connected</span>
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => void refreshAll()}
                    className="flex items-center gap-1 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  >
                    <RefreshCw className="h-3 w-3" aria-hidden="true" />
                    <span>Refresh</span>
                  </button>
                </div>

                {trustedDevices.length === 0 && unpairedPeers.length === 0 ? (
                  <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-6">
                    <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                      <div className="space-y-1.5">
                        <span className="inline-flex h-6 w-6 items-center justify-center rounded-full border border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[11px] font-semibold text-[var(--text-primary)]">
                          1
                        </span>
                        <p className="text-xs font-medium text-[var(--text-primary)]">Install Bridge on your phone</p>
                        <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                          Open Bridge on Android or another desktop on the same Wi-Fi network.
                        </p>
                      </div>
                      <div className="space-y-1.5">
                        <span className="inline-flex h-6 w-6 items-center justify-center rounded-full border border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[11px] font-semibold text-[var(--text-primary)]">
                          2
                        </span>
                        <p className="text-xs font-medium text-[var(--text-primary)]">Scan the single-use QR</p>
                        <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                          Pairs with mutual TLS 1.3 and ECDSA P-256 key pinning — zero accounts or cloud.
                        </p>
                      </div>
                      <div className="space-y-1.5">
                        <span className="inline-flex h-6 w-6 items-center justify-center rounded-full border border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[11px] font-semibold text-[var(--text-primary)]">
                          3
                        </span>
                        <p className="text-xs font-medium text-[var(--text-primary)]">Drop files, folders, or text</p>
                        <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                          Drag anywhere onto this window or press {isMac ? '⌘V' : 'Ctrl+V'} to send clipboard text instantly.
                        </p>
                      </div>
                    </div>
                    <div className="mt-5 flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] pt-4">
                      <button
                        type="button"
                        onClick={() => {
                          setPairInitialAddr('');
                          setPairDialogOpen(true);
                        }}
                        className="flex items-center gap-1.5 rounded-md bg-[var(--text-primary)] px-3.5 py-2 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
                      >
                        <QrCode className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>Show Pairing QR</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          setPairInitialAddr('192.168.');
                          setPairDialogOpen(true);
                        }}
                        className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3.5 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                      >
                        Enter LAN IP
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    {trustedDevices.map((dev) => {
                      const live = peerMap.get(dev.deviceId);
                      const isOnline = Boolean(live?.online);
                      const selected = activeTargetId === dev.deviceId;
                      return (
                        <button
                          key={dev.deviceId}
                          type="button"
                          onClick={() => setSelectedDeviceId(dev.deviceId)}
                          onDragOver={(e) => {
                            e.preventDefault();
                            setSelectedDeviceId(dev.deviceId);
                          }}
                          onDrop={(e) => {
                            e.preventDefault();
                            const txt = e.dataTransfer.getData('text/plain');
                            if (txt) void handleSendText(dev.deviceId, txt);
                          }}
                          className={`flex flex-col justify-between rounded-md border p-4 text-left transition-colors ${
                            selected
                              ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)]'
                              : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-strong)]'
                          }`}
                        >
                          <div className="flex items-start justify-between gap-2">
                            <div className="flex items-center gap-2">
                              <DeviceIcon os={dev.os} />
                              <span className="text-sm font-medium text-[var(--text-primary)]">{dev.name}</span>
                            </div>
                            {dev.favorite && (
                              <Star className="h-3.5 w-3.5 fill-current text-[var(--accent-warning)]" aria-label="Favorite" />
                            )}
                          </div>
                          <div className="mt-1.5 flex items-center justify-between gap-2 mono tabular-nums text-[10px] text-[var(--text-secondary)]">
                            <span>
                              {dev.deviceId.slice(0, 4).toUpperCase()} · {dev.deviceId.slice(4, 8).toUpperCase()}
                              {isOnline && live?.latencyMs ? ` · ${live.latencyMs}ms` : ''}
                            </span>
                            {live?.batteryLevel !== undefined && (
                              <span
                                className="inline-flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1.5 py-0.5 text-[10px] text-[var(--text-primary)]"
                                title={live.charging ? 'Charging' : 'Battery level'}
                              >
                                {live.charging ? (
                                  <BatteryCharging className="h-3 w-3 text-[var(--accent-success)]" aria-hidden="true" />
                                ) : (
                                  <Battery className="h-3 w-3" aria-hidden="true" />
                                )}
                                <span>{live.batteryLevel}%</span>
                              </span>
                            )}
                          </div>
                          <div className="mt-2.5 flex items-center justify-between text-xs text-[var(--text-secondary)]">
                            <span className="flex items-center gap-1.5">
                              <span
                                className={`inline-block h-1.5 w-1.5 rounded-full ${
                                  isOnline ? 'bg-[var(--accent-success)]' : 'bg-[var(--text-secondary)]'
                                }`}
                                aria-hidden="true"
                              />
                              <span>
                                {isOnline
                                  ? `Online (${live?.transport === 'relay' ? 'Encrypted Relay' : live?.transport === 'vpn' ? 'VPN' : 'LAN'})`
                                  : 'Offline'}{' '}
                                · {osDisplay(dev.os)}
                              </span>
                            </span>
                            <span className="text-[11px]">{selected ? 'Selected' : 'Select'}</span>
                          </div>
                        </button>
                      );
                    })}

                    {unpairedPeers.map((peer) => (
                      <div
                        key={peer.deviceId}
                        className="flex flex-col justify-between rounded-md border border-dashed border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4"
                      >
                        <div className="flex items-center justify-between">
                          <div className="flex items-center gap-2">
                            <DeviceIcon os={peer.os} />
                            <span className="text-sm font-medium text-[var(--text-primary)]">{peer.name}</span>
                          </div>
                          <span className="text-[11px] text-[var(--accent-warning)]">Nearby</span>
                        </div>
                        <div className="mt-3 flex items-center justify-between text-xs">
                          <span className="text-[var(--text-secondary)]">{osDisplay(peer.os)}</span>
                          <button
                            type="button"
                            onClick={() => {
                              const addr = peer.addresses[0] ? `${peer.addresses[0]}:${peer.port}` : '';
                              setPairInitialAddr(addr);
                              setPairDialogOpen(true);
                            }}
                            className="rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-[11px] font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                          >
                            Pair
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </section>

              {/* Paste-to-send confirmation strip */}
              {pastedDraft && activeTargetDevice && (
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[var(--border-strong)] bg-[var(--bg-surface)] px-4 py-3 text-xs">
                  <div className="min-w-0 flex-1">
                    <p className="font-medium text-[var(--text-primary)]">
                      Pasted text ready for {activeTargetDevice.name}
                    </p>
                    <p className="mono mt-0.5 truncate text-[11px] text-[var(--text-secondary)]">
                      {pastedDraft.slice(0, 140)}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <button
                      type="button"
                      onClick={() => setPastedDraft('')}
                      className="rounded border border-[var(--border-subtle)] px-2.5 py-1.5 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                    >
                      Dismiss
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        const txt = pastedDraft;
                        setPastedDraft('');
                        void handleSendText(activeTargetDevice.deviceId, txt);
                      }}
                      className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 font-semibold text-[var(--bg-canvas)] hover:opacity-90"
                    >
                      <Send className="h-3 w-3" aria-hidden="true" />
                      <span>Send</span>
                    </button>
                  </div>
                </div>
              )}

              {/* Dropzone */}
              <div
                onDragOver={(e) => {
                  e.preventDefault();
                  setDragActive(true);
                }}
                onDragLeave={() => setDragActive(false)}
                onDrop={(e) => {
                  e.preventDefault();
                  setDragActive(false);
                  const droppedText = e.dataTransfer.getData('text/plain');
                  if (droppedText && activeTargetId) {
                    void handleSendText(activeTargetId, droppedText);
                  }
                }}
                className={`flex flex-col items-center justify-center rounded-md border px-6 py-12 text-center transition-colors ${
                  dragActive
                    ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)]'
                    : 'border-dashed border-[var(--border-subtle)] bg-[var(--bg-surface)]'
                }`}
              >
                <p className="text-sm font-medium text-[var(--text-primary)]">Drop anything here</p>
                <p className="mt-1 text-xs text-[var(--text-secondary)]">
                  Files, folders, images, documents or text
                </p>

                <div className="mt-5 flex flex-wrap items-center justify-center gap-2">
                  <button
                    type="button"
                    onClick={handleSelectFiles}
                    className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3.5 py-2 text-xs font-semibold text-[var(--bg-canvas)] hover:opacity-90"
                  >
                    <FileUp className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Select Files</span>
                  </button>
                  <button
                    type="button"
                    onClick={handleSelectFolder}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3.5 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <FolderUp className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Select Folder</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setSendTextOpen(true)}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3.5 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <Send className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Send Text</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setWebShareMode('receive');
                      setWebShareOpen(true);
                    }}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3.5 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <QrCode className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Browser Drop QR</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setRemoteBrowseDeviceId(activeTargetId);
                      setRemoteBrowseTab('browse');
                      setRemoteBrowseOpen(true);
                    }}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3.5 py-2 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <FolderOpen className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Remote Folders</span>
                  </button>
                </div>

                <p className="mt-6 text-[11px] text-[var(--text-secondary)]">
                  Private by design · No cloud required · Resumable SHA-256 chunks
                </p>
              </div>

              {/* Recent Inbox Preview */}
              {recentInbox.length > 0 && (
                <section aria-label="Recent inbox" className="space-y-2">
                  <div className="flex items-center justify-between">
                    <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
                      Recent Inbox
                    </h2>
                    <button
                      type="button"
                      onClick={() => setSection('inbox')}
                      className="text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                    >
                      Open Inbox
                    </button>
                  </div>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                    {recentInbox.map((item) => (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => setSection('inbox')}
                        className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 text-left hover:border-[var(--border-strong)]"
                      >
                        <div className="truncate text-xs font-medium text-[var(--text-primary)]">{item.title}</div>
                        <div className="mt-1 truncate text-[11px] text-[var(--text-secondary)]">
                          {item.kind} · {item.sourceDeviceName || 'Local'} · {formatRelativeTime(item.updatedAt)}
                        </div>
                      </button>
                    ))}
                  </div>
                </section>
              )}

              {/* Phone Notifications Preview */}
              {mirroredNotifs.length > 0 && (
                <section aria-label="Phone notifications" className="space-y-2">
                  <div className="flex items-center justify-between">
                    <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
                      Phone Notifications
                    </h2>
                    <span className="text-[11px] text-[var(--text-secondary)]">
                      {mirroredNotifs.length} mirrored
                    </span>
                  </div>
                  <div className="space-y-2">
                    {mirroredNotifs.slice(0, 4).map((n) => (
                      <div
                        key={n.id}
                        className="flex items-start justify-between gap-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3.5 py-2.5 text-xs"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-medium text-[var(--text-primary)]">{n.appName}</span>
                            <span className="text-[11px] text-[var(--text-secondary)]">
                              {n.peerName} · {formatRelativeTime(n.receivedAt)}
                            </span>
                            {n.otpCode && (
                              <span className="mono rounded border border-[var(--accent-success)]/50 bg-[var(--accent-success)]/10 px-1.5 py-0.5 text-[10px] font-semibold text-[var(--accent-success)]">
                                OTP {n.otpCode}
                              </span>
                            )}
                          </div>
                          <div className="mt-0.5 truncate text-[var(--text-primary)]">{n.title}</div>
                          {n.body && (
                            <div className="mt-0.5 truncate text-[11px] text-[var(--text-secondary)]">{n.body}</div>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          {n.otpCode && (
                            <button
                              type="button"
                              onClick={() => void handleCopyOtp(n.otpCode ?? '')}
                              className="rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2 py-1 text-[11px] text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                            >
                              Copy OTP
                            </button>
                          )}
                          <button
                            type="button"
                            aria-label="Dismiss notification"
                            onClick={() => void handleDismissNotif(n.id)}
                            className="rounded p-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                          >
                            <X className="h-3.5 w-3.5" aria-hidden="true" />
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                </section>
              )}

              {/* Active Transfers Preview */}
              {activeTransfers.length > 0 && (
                <section aria-label="Active transfers" className="space-y-2">
                  <div className="flex items-center justify-between">
                    <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
                      Active transfers
                    </h2>
                    <button
                      type="button"
                      onClick={() => setSection('transfers')}
                      className="text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                    >
                      View all
                    </button>
                  </div>
                  <div className="space-y-2">
                    {activeTransfers.slice(0, 3).map((tr) => {
                      const pct = tr.totalBytes > 0 ? Math.min(100, Math.round((tr.transferredBytes / tr.totalBytes) * 100)) : 0;
                      return (
                        <div key={tr.id} className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3.5">
                          <div className="flex items-center justify-between text-xs">
                            <span className="font-medium text-[var(--text-primary)]">
                              {tr.direction === 'send' ? 'Sending to' : 'Receiving from'} {tr.peerName} ({tr.totalFiles} item{tr.totalFiles === 1 ? '' : 's'})
                            </span>
                            <span className="tabular-nums text-[var(--text-secondary)]">
                              {pct}% · {formatSpeed(tr.speedBytesPerSec)}
                            </span>
                          </div>
                          <progress className="bridge-progress mt-2.5" value={tr.transferredBytes} max={Math.max(1, tr.totalBytes)} aria-label={`Transfer progress with ${tr.peerName}`} />
                        </div>
                      );
                    })}
                  </div>
                </section>
              )}
            </div>
          )}

          {/* INBOX VIEW */}
          {section === 'inbox' && (
            <InboxView
              items={inboxItems}
              devices={trustedDevices}
              viewMode={inboxView}
              kindFilter={inboxKind}
              deviceFilter={inboxDevice}
              query={inboxQuery}
              onChangeView={setInboxView}
              onChangeKind={setInboxKind}
              onChangeDevice={setInboxDevice}
              onChangeQuery={setInboxQuery}
              onCreateNote={async (title, body, tags) => {
                await bridgeApi.createInboxNote(title, body, tags);
                await refreshInbox();
              }}
              onTogglePin={async (item) => {
                await bridgeApi.toggleInboxPin(item.id, !item.pinned);
                await refreshInbox();
              }}
              onToggleArchive={async (item) => {
                await bridgeApi.setInboxArchived(item.id, !item.archived);
                await refreshInbox();
              }}
              onUpdateTags={async (item, tags) => {
                await bridgeApi.updateInboxTags(item.id, tags);
                await refreshInbox();
              }}
              onTrash={async (item) => {
                await bridgeApi.trashInboxItem(item.id);
                await refreshInbox();
              }}
              onRestore={async (item) => {
                await bridgeApi.restoreInboxItem(item.id);
                await refreshInbox();
              }}
              onEmptyTrash={async () => {
                await bridgeApi.emptyInboxTrash();
                await refreshInbox();
              }}
              onRevealFile={async (path) => {
                await bridgeApi.openTransferLocation(path);
              }}
              onAnalyzeItem={async (id) => {
                if (!isWailsRuntime()) return null;
                return await bridgeApi.analyzeInboxItem(id);
              }}
              onFindRelated={async (id) => {
                if (!isWailsRuntime()) return [];
                return await bridgeApi.findRelatedInboxItems(id, 4);
              }}
            />
          )}

          {/* HANDOFF VIEW */}
          {section === 'handoff' && (
            <HandoffView
              handoffs={handoffs}
              devices={trustedDevices}
              defaultDeviceId={activeTargetId}
              onSend={async (deviceId, contentType, title, url, selectedText, note, fileRef, tags) => {
                await bridgeApi.sendHandoff(deviceId, contentType, title, url, selectedText, note, fileRef, tags);
                await refreshHandoffs();
              }}
              onOpen={async (id) => {
                await bridgeApi.openHandoff(id);
                await refreshHandoffs();
              }}
              onSaveToInbox={async (id) => {
                await bridgeApi.saveHandoffToInbox(id);
                await refreshInbox();
              }}
              onDismiss={async (id) => {
                await bridgeApi.dismissHandoff(id);
                await refreshHandoffs();
              }}
            />
          )}

          {/* AUTOMATE VIEW */}
          {section === 'automate' && (
            <AutomateView
              rules={automationRules}
              runs={automationRuns}
              devices={trustedDevices}
              onSaveRule={async (rule) => {
                await bridgeApi.saveAutomationRule(rule);
                await refreshAutomate();
              }}
              onToggleRule={async (id, enabled) => {
                await bridgeApi.toggleAutomationRule(id, enabled);
                await refreshAutomate();
              }}
              onDeleteRule={async (id) => {
                await bridgeApi.deleteAutomationRule(id);
                await refreshAutomate();
              }}
              onRespondRun={async (runId, approve) => {
                await bridgeApi.respondAutomationRun(runId, approve);
                await refreshAutomate();
                await refreshInbox();
              }}
            />
          )}

          {/* TRANSFERS VIEW */}
          {section === 'transfers' && (
            <div className="mx-auto max-w-4xl space-y-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h1 className="text-xl font-semibold tracking-tight">Transfers</h1>
                  <p className="mt-0.5 text-xs text-[var(--text-secondary)]">
                    Resumable chunked queue &amp; SHA-256 verified transfer history
                  </p>
                </div>

                <div className="flex items-center gap-2">
                  {(['all', 'active', 'completed'] as const).map((f) => (
                    <button
                      key={f}
                      type="button"
                      onClick={() => setTransferFilter(f)}
                      className={`rounded border px-2.5 py-1 text-xs font-medium capitalize ${
                        transferFilter === f
                          ? 'border-[var(--text-primary)] bg-[var(--bg-elevated)] text-[var(--text-primary)]'
                          : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)]'
                      }`}
                    >
                      {f}
                    </button>
                  ))}
                </div>
              </div>

              <div className="relative">
                <label htmlFor="transfer-search" className="visually-hidden">
                  Search transfer history
                </label>
                <Search className="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-[var(--text-secondary)]" aria-hidden="true" />
                <input
                  id="transfer-search"
                  type="search"
                  value={transferQuery}
                  onChange={(e) => setTransferQuery(e.target.value)}
                  placeholder="Filter by filename, device name, or transfer ID…"
                  className="w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] py-2 pl-9 pr-3 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
                />
              </div>

              {filteredTransfers.length === 0 ? (
                <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-8 text-center text-xs text-[var(--text-secondary)]">
                  No matching transfers recorded.
                </div>
              ) : (
                <ul className="space-y-2.5">
                  {filteredTransfers.map((tr) => {
                    const pct = tr.totalBytes > 0 ? Math.min(100, Math.round((tr.transferredBytes / tr.totalBytes) * 100)) : 100;
                    const firstItem = tr.items?.[0];
                    const title =
                      tr.totalFiles === 1 && firstItem
                        ? firstItem.relPath
                        : `${tr.totalFiles} files (${tr.kind})`;
                    const remaining = Math.max(0, tr.totalBytes - tr.transferredBytes);

                    return (
                      <li key={tr.id} className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4">
                        <div className="flex flex-wrap items-start justify-between gap-3">
                          <div className="flex min-w-0 items-start gap-2.5">
                            {tr.direction === 'send' ? (
                              <ArrowUpRight className="mt-0.5 h-4 w-4 shrink-0 text-[var(--text-secondary)]" aria-hidden="true" />
                            ) : (
                              <ArrowDownLeft className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent-success)]" aria-hidden="true" />
                            )}
                            <div className="min-w-0">
                              <div className="truncate text-sm font-medium text-[var(--text-primary)]">{title}</div>
                              <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-[var(--text-secondary)]">
                                <span>{tr.direction === 'send' ? 'To' : 'From'} {tr.peerName}</span>
                                <span>·</span>
                                <span className="tabular-nums">{formatBytes(tr.totalBytes)}</span>
                                <span>·</span>
                                <span>{formatRelativeTime(tr.createdAt)}</span>
                                {tr.status === 'completed' && (
                                  <>
                                    <span>·</span>
                                    <span className="inline-flex items-center gap-1 text-[var(--accent-success)]">
                                      <ShieldCheck className="h-3 w-3" aria-hidden="true" />
                                      <span>SHA-256 Verified</span>
                                    </span>
                                  </>
                                )}
                              </div>
                            </div>
                          </div>

                          <div className="flex items-center gap-1.5">
                            {tr.status === 'pending_approval' && tr.direction === 'receive' && (
                              <button
                                type="button"
                                onClick={() => setApprovalTransfer(tr)}
                                className="rounded bg-[var(--text-primary)] px-2.5 py-1 text-xs font-semibold text-[var(--bg-canvas)]"
                              >
                                Review
                              </button>
                            )}
                            {tr.status === 'in_progress' && tr.direction === 'send' && (
                              <button
                                type="button"
                                onClick={() => void bridgeApi.pauseTransfer(tr.id)}
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-xs text-[var(--text-primary)]"
                              >
                                <Pause className="h-3 w-3" aria-hidden="true" />
                                <span>Pause</span>
                              </button>
                            )}
                            {(tr.status === 'paused' || tr.status === 'failed') && tr.direction === 'send' && (
                              <button
                                type="button"
                                onClick={() => void bridgeApi.resumeTransfer(tr.id)}
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-xs text-[var(--text-primary)]"
                              >
                                <Play className="h-3 w-3" aria-hidden="true" />
                                <span>Resume</span>
                              </button>
                            )}
                            {['in_progress', 'paused', 'queued'].includes(tr.status) && tr.direction === 'send' && (
                              <button
                                type="button"
                                onClick={() => void bridgeApi.cancelTransfer(tr.id)}
                                className="rounded border border-[var(--border-subtle)] px-2.5 py-1 text-xs text-[var(--accent-danger)]"
                              >
                                Cancel
                              </button>
                            )}
                            {tr.status === 'completed' && firstItem?.finalPath && (
                              <button
                                type="button"
                                onClick={() => void bridgeApi.openTransferLocation(firstItem.finalPath ?? '')}
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-xs text-[var(--text-primary)]"
                              >
                                <FolderOpen className="h-3 w-3" aria-hidden="true" />
                                <span>Reveal</span>
                              </button>
                            )}
                          </div>
                        </div>

                        {tr.status !== 'completed' && (
                          <div className="mt-3 space-y-1.5">
                            <progress className="bridge-progress" value={tr.transferredBytes} max={Math.max(1, tr.totalBytes)} aria-label={`Progress for ${title}`} />
                            <div className="flex justify-between text-[11px] text-[var(--text-secondary)] tabular-nums">
                              <span className="capitalize">{tr.status.replace('_', ' ')}</span>
                              <span>
                                {pct}% · {formatBytes(tr.transferredBytes)} / {formatBytes(tr.totalBytes)} · {formatSpeed(tr.speedBytesPerSec)} · ETA {formatEta(remaining, tr.speedBytesPerSec)}
                              </span>
                            </div>
                          </div>
                        )}

                        {tr.errorMsg && (
                          <p className="mt-2 text-xs text-[var(--accent-danger)]">{tr.errorMsg}</p>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          )}

          {/* CLIPBOARD VIEW */}
          {section === 'clipboard' && (
            <div className="mx-auto max-w-4xl space-y-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h1 className="text-xl font-semibold tracking-tight">Clipboard</h1>
                  <p className="mt-0.5 text-xs text-[var(--text-secondary)]">
                    Opt-in synchronization with sensitive-content &amp; loop protection
                  </p>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={handleToggleClipboardPaused}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1.5 text-xs font-medium text-[var(--text-primary)]"
                  >
                    {clipboardPaused ? <Play className="h-3.5 w-3.5 text-[var(--accent-success)]" aria-hidden="true" /> : <Pause className="h-3.5 w-3.5 text-[var(--accent-warning)]" aria-hidden="true" />}
                    <span>{clipboardPaused ? 'Resume Sync' : 'Pause Sync'}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setSettingsOpen(true)}
                    className="rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-3 py-1.5 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  >
                    {settings.clipboardSync ? 'Auto-Sync: On' : 'Auto-Sync: Off (Opt-in)'}
                  </button>
                </div>
              </div>

              <form onSubmit={handlePushClipboard} className="space-y-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4">
                <label htmlFor="manual-clipboard-input" className="block text-xs font-medium text-[var(--text-primary)]">
                  Manual Clipboard Push {activeTargetId ? `→ ${trustedDevices.find((d) => d.deviceId === activeTargetId)?.name ?? 'Selected Device'}` : ''}
                </label>
                <textarea
                  id="manual-clipboard-input"
                  rows={3}
                  value={clipboardDraft}
                  onChange={(e) => setClipboardDraft(e.target.value)}
                  placeholder="Paste text, code snippet, or URL to push directly to your selected device…"
                  className="mono w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs text-[var(--text-primary)]"
                />
                <div className="flex items-center justify-between text-[11px] text-[var(--text-secondary)]">
                  <span>Passwords, OTPs, private keys &amp; API tokens are automatically blocked.</span>
                  <button
                    type="submit"
                    disabled={!activeTargetId || !clipboardDraft.trim()}
                    className="rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-semibold text-[var(--bg-canvas)] disabled:opacity-40"
                  >
                    Push to Device
                  </button>
                </div>
              </form>

              <ul className="space-y-2">
                {clipboardHistory.length === 0 ? (
                  <li className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-6 text-center text-xs text-[var(--text-secondary)]">
                    No clipboard items synced yet.
                  </li>
                ) : (
                  clipboardHistory.map((entry) => (
                    <li key={entry.id} className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3.5">
                      <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--text-secondary)]">
                        <div className="flex items-center gap-2">
                          <span className="rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-1.5 py-0.5 uppercase text-[var(--text-primary)]">
                            {entry.contentType}
                          </span>
                          <span>{entry.direction === 'sent' ? 'Sent to' : 'From'} {entry.peerName}</span>
                          <span>·</span>
                          <span>{formatRelativeTime(entry.createdAt)}</span>
                        </div>
                        {entry.contentType === 'image' ? (
                          <button
                            type="button"
                            onClick={() => void bridgeApi.openTransferLocation(entry.content)}
                            className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2 py-1 text-[var(--text-primary)]"
                          >
                            <FolderOpen className="h-3 w-3" aria-hidden="true" />
                            <span>Reveal Image</span>
                          </button>
                        ) : (
                          <button
                            type="button"
                            onClick={() => void handleCopyClipboardEntry(entry)}
                            className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2 py-1 text-[var(--text-primary)]"
                          >
                            {copiedClipId === entry.id ? <Check className="h-3 w-3 text-[var(--accent-success)]" aria-hidden="true" /> : <Copy className="h-3 w-3" aria-hidden="true" />}
                            <span>{copiedClipId === entry.id ? 'Copied' : 'Copy'}</span>
                          </button>
                        )}
                      </div>
                      <pre className="mono mt-2 max-h-32 overflow-x-auto whitespace-pre-wrap break-all rounded bg-[var(--bg-canvas)] p-2.5 text-xs text-[var(--text-primary)]">
                        {entry.content}
                      </pre>
                    </li>
                  ))
                )}
              </ul>
            </div>
          )}

          {/* DEVICES VIEW */}
          {section === 'devices' && (
            <div className="mx-auto max-w-4xl space-y-6">
              <div className="flex items-center justify-between">
                <div>
                  <h1 className="text-xl font-semibold tracking-tight">Devices</h1>
                  <p className="mt-0.5 text-xs text-[var(--text-secondary)]">
                    Manage trusted identities, permissions, and LAN discovery
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setRemoteBrowseTab('my-folders');
                      setRemoteBrowseOpen(true);
                    }}
                    className="flex items-center gap-1.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1.5 text-xs font-medium text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                  >
                    <FolderOpen className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Shared Folders</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setPairInitialAddr('');
                      setPairDialogOpen(true);
                    }}
                    className="flex items-center gap-1.5 rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-semibold text-[var(--bg-canvas)]"
                  >
                    <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Pair or Diagnose IP</span>
                  </button>
                </div>
              </div>

              {pendingPairings.length > 0 && (
                <section aria-label="Pending pairing approvals" className="space-y-2">
                  <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--accent-warning)]">
                    Pending SAS Verification
                  </h2>
                  {pendingPairings.map((sess) => (
                    <div key={sess.sessionId} className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[var(--accent-warning)]/60 bg-[var(--bg-surface)] p-4">
                      <div>
                        <div className="text-sm font-medium text-[var(--text-primary)]">
                          {sess.peer.name} ({osDisplay(sess.peer.os)})
                        </div>
                        <div className="mt-1 text-xs text-[var(--text-secondary)]">
                          Confirm 6-digit SAS matches peer:{' '}
                          <span className="mono tabular-nums font-semibold text-[var(--text-primary)]">
                            {sess.sas.slice(0, 3)} {sess.sas.slice(3)}
                          </span>
                        </div>
                      </div>
                      <div className="flex flex-wrap gap-2">
                        <button
                          type="button"
                          onClick={() => void bridgeApi.rejectPendingPairing(sess.sessionId).then(refreshAll)}
                          className="rounded border border-[var(--border-subtle)] px-3 py-1.5 text-xs text-[var(--accent-danger)]"
                        >
                          Reject
                        </button>
                        <button
                          type="button"
                          onClick={() => void bridgeApi.confirmPendingPairing(sess.sessionId).then(refreshAll)}
                          className="rounded border border-[var(--border-subtle)] px-3 py-1.5 text-xs text-[var(--text-primary)] hover:bg-[var(--bg-elevated)]"
                        >
                          Confirm (Ask Each Time)
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            void bridgeApi.confirmPendingPairing(sess.sessionId).then(async (dev) => {
                              if (dev && !dev.autoAccept) {
                                await bridgeApi.updateTrustedDevice({ ...dev, autoAccept: true });
                              }
                              notify(`Paired with ${dev?.name ?? sess.peer.name} (auto-accept on).`, 'success');
                              return refreshAll();
                            })
                          }
                          className="rounded bg-[var(--text-primary)] px-3 py-1.5 text-xs font-semibold text-[var(--bg-canvas)]"
                        >
                          Confirm &amp; Auto-Accept
                        </button>
                      </div>
                    </div>
                  ))}
                </section>
              )}

              <section aria-label="Trusted devices" className="space-y-2.5">
                <h2 className="text-xs font-medium uppercase tracking-wider text-[var(--text-secondary)]">
                  Trusted Devices
                </h2>
                {staleDuplicates.length > 0 && (
                  <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[var(--accent-warning)]/50 bg-[var(--bg-surface)] px-4 py-3 text-xs">
                    <div className="flex items-start gap-2.5 text-[var(--accent-warning)]">
                      <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
                      <div>
                        <div className="font-medium">
                          {staleDuplicates.length} offline duplicate device{staleDuplicates.length === 1 ? '' : 's'} detected
                        </div>
                        <div className="mt-0.5 text-[11px] text-[var(--text-secondary)]">
                          Older offline entries share the same name or IP:port as an active device.
                        </div>
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={cleaningDuplicates}
                      onClick={() => void handleCleanDuplicates()}
                      className="rounded border border-[var(--accent-warning)]/60 bg-[var(--bg-elevated)] px-3 py-1.5 text-xs font-medium text-[var(--accent-warning)] hover:border-[var(--accent-warning)] disabled:opacity-60"
                    >
                      {cleaningDuplicates ? 'Cleaning…' : 'Clean Offline Duplicates'}
                    </button>
                  </div>
                )}
                {trustedDevices.length === 0 ? (
                  <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-6 text-xs text-[var(--text-secondary)]">
                    No trusted devices paired yet.
                  </div>
                ) : (
                  <ul className="space-y-2.5">
                    {trustedDevices.map((dev) => {
                      const live = peerMap.get(dev.deviceId);
                      const probe = probeResults[dev.deviceId];
                      const isProbing = probingDeviceId === dev.deviceId;
                      const idMatch = Boolean(probe?.peerId && probe.peerId === dev.deviceId);
                      const idMismatch = Boolean(probe?.peerId && probe.peerId !== dev.deviceId);
                      const probeFailed = Boolean(probe && (!probe.tcpReachable || !probe.tls13Verified || probe.error));
                      return (
                        <li key={dev.deviceId} className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4">
                          <div className="flex flex-wrap items-start justify-between gap-3">
                            <div>
                              <div className="flex items-center gap-2">
                                <DeviceIcon os={dev.os} />
                                {editingAliasId === dev.deviceId ? (
                                  <form
                                    onSubmit={(e) => {
                                      e.preventDefault();
                                      void handleSaveAlias(dev);
                                    }}
                                    className="flex items-center gap-1.5"
                                  >
                                    <input
                                      type="text"
                                      value={editingAliasValue}
                                      onChange={(e) => setEditingAliasValue(e.target.value)}
                                      className="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-2 py-0.5 text-xs"
                                    />
                                    <button type="submit" className="text-xs text-[var(--accent-success)]">Save</button>
                                  </form>
                                ) : (
                                  <button
                                    type="button"
                                    onClick={() => {
                                      setEditingAliasId(dev.deviceId);
                                      setEditingAliasValue(dev.name);
                                    }}
                                    className="text-sm font-medium text-[var(--text-primary)] hover:underline"
                                  >
                                    {dev.name}
                                  </button>
                                )}
                                <span
                                  className={`inline-block h-2 w-2 rounded-full ${
                                    live?.online ? 'bg-[var(--accent-success)]' : 'bg-[var(--text-secondary)]'
                                  }`}
                                  aria-hidden="true"
                                />
                                <span className="text-xs text-[var(--text-secondary)]">
                                  {live?.online ? 'Online' : 'Offline'}
                                </span>
                                {live?.batteryLevel !== undefined && (
                                  <span
                                    className="mono tabular-nums inline-flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-1.5 py-0.5 text-[10px] text-[var(--text-primary)]"
                                    title={live.charging ? 'Charging' : 'Battery level'}
                                  >
                                    {live.charging ? (
                                      <BatteryCharging className="h-3 w-3 text-[var(--accent-success)]" aria-hidden="true" />
                                    ) : (
                                      <Battery className="h-3 w-3" aria-hidden="true" />
                                    )}
                                    <span>{live.batteryLevel}%</span>
                                  </span>
                                )}
                              </div>
                              <p className="mono tabular-nums mt-1 text-[11px] text-[var(--text-secondary)]">
                                Pin: {dev.certSha256.slice(0, 16)}… · {dev.lastIp || 'No IP'}:{dev.port}
                              </p>
                            </div>

                            <div className="flex flex-wrap items-center gap-2 text-xs">
                              <button
                                type="button"
                                onClick={() =>
                                  void bridgeApi
                                    .pingDevice(dev.deviceId, 'ring')
                                    .then(() => notify(`Ringing ${dev.name}…`, 'success'))
                                    .catch((err: unknown) =>
                                      setBannerError(err instanceof Error ? err.message : 'Ping failed'),
                                    )
                                }
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                              >
                                <BellRing className="h-3 w-3" aria-hidden="true" />
                                <span>Ping</span>
                              </button>
                              <button
                                type="button"
                                disabled={isProbing}
                                onClick={() => void handleProbeDevice(dev)}
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-[var(--text-primary)] hover:border-[var(--border-strong)] disabled:opacity-60"
                              >
                                <Activity className={`h-3 w-3 ${isProbing ? 'animate-pulse' : ''}`} aria-hidden="true" />
                                <span>{isProbing ? 'Testing…' : 'Test Connection'}</span>
                              </button>
                              <button
                                type="button"
                                onClick={() => {
                                  setRemoteBrowseDeviceId(dev.deviceId);
                                  setRemoteBrowseTab('browse');
                                  setRemoteBrowseOpen(true);
                                }}
                                className="rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] px-2.5 py-1 text-[var(--text-primary)] hover:border-[var(--border-strong)]"
                              >
                                Browse Files
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  void bridgeApi.updateTrustedDevice({ ...dev, favorite: !dev.favorite }).then(refreshAll)
                                }
                                className={`rounded border px-2.5 py-1 ${
                                  dev.favorite
                                    ? 'border-[var(--accent-warning)]/60 text-[var(--accent-warning)]'
                                    : 'border-[var(--border-subtle)] text-[var(--text-secondary)]'
                                }`}
                              >
                                {dev.favorite ? 'Favorited' : 'Favorite'}
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  void bridgeApi.updateTrustedDevice({ ...dev, autoAccept: !dev.autoAccept }).then(refreshAll)
                                }
                                className={`rounded border px-2.5 py-1 ${
                                  dev.autoAccept
                                    ? 'border-[var(--accent-success)]/60 text-[var(--accent-success)]'
                                    : 'border-[var(--border-subtle)] text-[var(--text-secondary)]'
                                }`}
                              >
                                Auto-accept: {dev.autoAccept ? 'On' : 'Off'}
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  void bridgeApi.updateTrustedDevice({ ...dev, allowClipboard: !dev.allowClipboard }).then(refreshAll)
                                }
                                className={`rounded border px-2.5 py-1 ${
                                  dev.allowClipboard
                                    ? 'border-[var(--accent-success)]/60 text-[var(--accent-success)]'
                                    : 'border-[var(--border-subtle)] text-[var(--text-secondary)]'
                                }`}
                              >
                                Clipboard: {dev.allowClipboard ? 'On' : 'Off'}
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  void bridgeApi.revokeDevice(dev.deviceId).then(() => {
                                    notify(`Revoked ${dev.name}.`, 'warning');
                                    return refreshAll();
                                  })
                                }
                                aria-label={`Revoke ${dev.name}`}
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-[var(--accent-warning)] hover:bg-[var(--bg-elevated)]"
                              >
                                <ShieldCheck className="h-3 w-3" aria-hidden="true" />
                                <span>Revoke</span>
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  void bridgeApi.deleteDevice(dev.deviceId).then(() => {
                                    notify(`Removed ${dev.name}.`, 'info');
                                    return refreshAll();
                                  })
                                }
                                aria-label={`Remove ${dev.name}`}
                                className="flex items-center gap-1 rounded border border-[var(--border-subtle)] px-2.5 py-1 text-[var(--accent-danger)] hover:bg-[var(--bg-elevated)]"
                              >
                                <Trash2 className="h-3 w-3" aria-hidden="true" />
                                <span>Remove</span>
                              </button>
                            </div>
                          </div>
                          {probe && (
                            <div
                              className={`mt-3 flex flex-wrap items-start justify-between gap-2 rounded border px-3 py-2 text-[11px] ${
                                idMatch && !probeFailed
                                  ? 'border-[var(--accent-success)]/45 bg-[var(--bg-canvas)] text-[var(--accent-success)]'
                                  : idMismatch
                                    ? 'border-[var(--accent-warning)]/50 bg-[var(--bg-canvas)] text-[var(--accent-warning)]'
                                    : 'border-[var(--accent-danger)]/45 bg-[var(--bg-canvas)] text-[var(--accent-danger)]'
                              }`}
                            >
                              <div className="space-y-0.5">
                                <div className="flex flex-wrap items-center gap-2 font-medium">
                                  <span className="mono tabular-nums">
                                    {probe.tcpReachable ? `TCP ${probe.tcpLatencyMs}ms` : 'TCP unreachable'}
                                  </span>
                                  <span>·</span>
                                  <span>{probe.tls13Verified ? 'TLS 1.3 Verified' : 'TLS not verified'}</span>
                                  {idMatch && (
                                    <>
                                      <span>·</span>
                                      <span>Identity matches</span>
                                    </>
                                  )}
                                  {idMismatch && (
                                    <>
                                      <span>·</span>
                                      <span>Different device ID at this IP — phone may have been reinstalled</span>
                                    </>
                                  )}
                                </div>
                                {probeFailed && (
                                  <div className="text-[var(--text-secondary)]">
                                    {probe.error ? `${probe.error} · ` : ''}
                                    {isMac
                                      ? 'Check macOS Local Network permission and ensure both devices share the same Wi-Fi.'
                                      : 'Ensure both devices share the same Wi-Fi and firewall allows the Bridge port.'}
                                  </div>
                                )}
                              </div>
                              <button
                                type="button"
                                aria-label={`Dismiss diagnostics for ${dev.name}`}
                                onClick={() =>
                                  setProbeResults((prev) => {
                                    const next = { ...prev };
                                    delete next[dev.deviceId];
                                    return next;
                                  })
                                }
                                className="rounded p-0.5 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                              >
                                <X className="h-3.5 w-3.5" aria-hidden="true" />
                              </button>
                            </div>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                )}
              </section>
            </div>
          )}
        </div>
      </main>

      <PairingDialog
        open={pairDialogOpen}
        initialAddress={pairInitialAddr}
        onClose={() => setPairDialogOpen(false)}
        onPaired={() => void refreshAll()}
      />

      <SettingsDialog
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        settings={settings}
        identity={identity}
        relayStatus={relayStatus}
        theme={theme}
        onThemeChange={setTheme}
        onSaved={(next) => {
          setSettings(next);
          void refreshAll();
        }}
      />

      <IncomingTransferDialog
        transfer={approvalTransfer}
        defaultPolicy={settings.conflictPolicy}
        onRespond={handleRespondApproval}
        onClose={() => setApprovalTransfer(null)}
      />

      <SendTextDialog
        open={sendTextOpen}
        devices={trustedDevices}
        selectedDeviceId={activeTargetId}
        onSend={handleSendText}
        onClose={() => setSendTextOpen(false)}
      />

      <WebShareDialog
        open={webShareOpen}
        initialMode={webShareMode}
        onClose={() => setWebShareOpen(false)}
      />

      <RemoteBrowseDialog
        open={remoteBrowseOpen}
        onClose={() => setRemoteBrowseOpen(false)}
        devices={trustedDevices}
        initialDeviceId={remoteBrowseDeviceId || activeTargetId}
        initialTab={remoteBrowseTab}
        onPulled={() => void refreshInbox()}
      />

      <CommandSearchDialog
        open={searchOpen}
        onClose={() => setSearchOpen(false)}
        onQuery={async (q, sourceType) => {
          if (!isWailsRuntime()) return [];
          return await bridgeApi.searchUniversal({ query: q, sourceType, limit: 35 });
        }}
        onSelectResult={handleSelectSearchHit}
        actions={commandActions}
      />

      <ToastStack toasts={toasts} onDismiss={dismissToast} />
    </div>
  );
}

export default App;
