const DEFAULT_ENDPOINT = 'http://127.0.0.1:53318';

const setupPanel = document.getElementById('setup-panel');
const handoffForm = document.getElementById('handoff-form');
const toggleConfigBtn = document.getElementById('toggle-config-btn');
const endpointInput = document.getElementById('endpoint-input');
const tokenInput = document.getElementById('token-input');
const saveConfigBtn = document.getElementById('save-config-btn');
const targetSelect = document.getElementById('target-select');
const titleInput = document.getElementById('title-input');
const urlInput = document.getElementById('url-input');
const selectionInput = document.getElementById('selection-input');
const noteInput = document.getElementById('note-input');
const sendBtn = document.getElementById('send-btn');
const statusMsg = document.getElementById('status-msg');

function setStatus(text, isError = false) {
  statusMsg.textContent = text;
  statusMsg.style.color = isError ? '#C85A5A' : '#2E9E6B';
}

function showSetup(openSetup) {
  setupPanel.hidden = !openSetup;
  handoffForm.hidden = openSetup;
}

function normalizeLoopbackEndpoint(raw) {
  const candidate = (raw || DEFAULT_ENDPOINT).trim().replace(/\/+$/, '');
  let parsed;
  try {
    parsed = new URL(candidate);
  } catch {
    throw new Error('Endpoint must be a valid http://127.0.0.1:<port> URL.');
  }
  if (
    parsed.protocol !== 'http:' ||
    parsed.hostname !== '127.0.0.1' ||
    parsed.username !== '' ||
    parsed.password !== '' ||
    (parsed.pathname !== '/' && parsed.pathname !== '') ||
    parsed.search !== '' ||
    parsed.hash !== ''
  ) {
    throw new Error('For security, endpoint must be http://127.0.0.1:<port> only.');
  }
  return parsed.origin;
}

async function getConfig() {
  const stored = await chrome.storage.local.get(['endpoint', 'token', 'defaultDeviceId']);
  return {
    endpoint: normalizeLoopbackEndpoint(stored.endpoint || DEFAULT_ENDPOINT),
    token: (stored.token || '').trim(),
    defaultDeviceId: stored.defaultDeviceId || '',
  };
}

async function populateActiveTab() {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if (!tab) return;
  titleInput.value = tab.title || '';
  if (tab.url && (tab.url.startsWith('http://') || tab.url.startsWith('https://'))) {
    urlInput.value = tab.url;
  }
  if (tab.id && tab.url && (tab.url.startsWith('http://') || tab.url.startsWith('https://'))) {
    try {
      const results = await chrome.scripting.executeScript({
        target: { tabId: tab.id },
        func: () => window.getSelection()?.toString() || '',
      });
      const sel = (results?.[0]?.result || '').trim();
      if (sel) selectionInput.value = sel;
    } catch {
      // Restricted browser page; leave selection optional.
    }
  }
}

async function loadDevices() {
  const cfg = await getConfig();
  endpointInput.value = cfg.endpoint;
  tokenInput.value = cfg.token;

  if (!cfg.token) {
    showSetup(true);
    return;
  }

  try {
    const res = await fetch(`${cfg.endpoint}/v1/ext/status`, {
      headers: { Authorization: `Bearer ${cfg.token}` },
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      showSetup(true);
      setStatus(data.error || 'Token rejected by local Bridge', true);
      return;
    }

    showSetup(false);
    targetSelect.replaceChildren();
    const devices = Array.isArray(data.devices) ? data.devices : [];
    for (const dev of devices) {
      const opt = document.createElement('option');
      opt.value = dev.deviceId;
      opt.textContent = `${dev.name} (${dev.os})`;
      if (dev.deviceId === cfg.defaultDeviceId) opt.selected = true;
      targetSelect.appendChild(opt);
    }
    const inboxOpt = document.createElement('option');
    inboxOpt.value = '__local_inbox__';
    inboxOpt.textContent = `Save to Local Inbox (${data.deviceName || 'This Computer'})`;
    if (devices.length === 0 || cfg.defaultDeviceId === '__local_inbox__') {
      inboxOpt.selected = true;
    }
    targetSelect.appendChild(inboxOpt);
  } catch {
    showSetup(true);
    setStatus('Bridge desktop app is not running on 127.0.0.1.', true);
  }
}

toggleConfigBtn.addEventListener('click', () => {
  showSetup(setupPanel.hidden);
});

saveConfigBtn.addEventListener('click', async () => {
  let endpoint;
  try {
    endpoint = normalizeLoopbackEndpoint(endpointInput.value || DEFAULT_ENDPOINT);
  } catch (err) {
    setStatus(err instanceof Error ? err.message : 'Invalid loopback endpoint.', true);
    return;
  }
  const token = tokenInput.value.trim();
  if (!token) {
    setStatus('Paste your 64-character token first.', true);
    return;
  }
  endpointInput.value = endpoint;
  await chrome.storage.local.set({ endpoint, token });
  setStatus('Connected to local Bridge.');
  await loadDevices();
});

function splitNoteAndTags(raw) {
  const tags = [];
  const words = [];
  for (const part of raw.split(/\s+/)) {
    if (part.startsWith('#') && part.length > 1) {
      tags.push(part.slice(1).toLowerCase());
    } else if (part) {
      words.push(part);
    }
  }
  return { note: words.join(' '), tags };
}

handoffForm.addEventListener('submit', async (e) => {
  e.preventDefault();
  sendBtn.disabled = true;
  setStatus('Sending…');
  try {
    const cfg = await getConfig();
    const target = targetSelect.value;
    await chrome.storage.local.set({ defaultDeviceId: target });

    const { note, tags } = splitNoteAndTags(noteInput.value.trim());
    const payload = {
      targetDeviceId: target === '__local_inbox__' ? '' : target,
      title: titleInput.value.trim(),
      url: urlInput.value.trim(),
      selectedText: selectionInput.value.trim(),
      note,
      tags,
    };
    const path = target === '__local_inbox__' ? '/v1/ext/inbox' : '/v1/ext/handoff';
    const res = await fetch(`${cfg.endpoint}${path}`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${cfg.token}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    setStatus(target === '__local_inbox__' ? 'Saved to Bridge Inbox.' : 'Delivered via TLS 1.3 Handoff.');
  } catch (err) {
    setStatus(err instanceof Error ? err.message : 'Handoff failed', true);
  } finally {
    sendBtn.disabled = false;
  }
});

document.addEventListener('DOMContentLoaded', async () => {
  await populateActiveTab();
  await loadDevices();
});
