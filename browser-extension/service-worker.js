const DEFAULT_ENDPOINT = 'http://127.0.0.1:53318';
const BADGE_CLEAR_ALARM = 'bridge-clear-badge';

async function setupContextMenus() {
  await chrome.contextMenus.removeAll();
  chrome.contextMenus.create({
    id: 'bridge-handoff-page',
    title: 'Send Page to Bridge Device',
    contexts: ['page'],
  });
  chrome.contextMenus.create({
    id: 'bridge-handoff-selection',
    title: 'Send Selection to Bridge',
    contexts: ['selection'],
  });
  chrome.contextMenus.create({
    id: 'bridge-handoff-link',
    title: 'Send Link to Bridge',
    contexts: ['link'],
  });
  chrome.contextMenus.create({
    id: 'bridge-save-inbox',
    title: 'Save to Local Bridge Inbox',
    contexts: ['page', 'selection', 'link'],
  });
}

chrome.runtime.onInstalled.addListener(() => {
  void setupContextMenus();
});

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name === BADGE_CLEAR_ALARM) {
    await chrome.action.setBadgeText({ text: '' });
  }
});

async function notifyUser(title, message, ok) {
  await chrome.action.setBadgeBackgroundColor({ color: ok ? '#2E9E6B' : '#C85A5A' });
  await chrome.action.setBadgeText({ text: ok ? 'OK' : 'ERR' });
  await chrome.alarms.create(BADGE_CLEAR_ALARM, { delayInMinutes: 0.06 });

  try {
    await chrome.notifications.create({
      type: 'basic',
      iconUrl: chrome.runtime.getURL('icons/icon-128.png'),
      title,
      message,
    });
  } catch {
    // Badge flash still confirms the action if OS notifications are muted.
  }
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

async function getStoredConfig() {
  const stored = await chrome.storage.local.get(['endpoint', 'token', 'defaultDeviceId']);
  return {
    endpoint: normalizeLoopbackEndpoint(stored.endpoint || DEFAULT_ENDPOINT),
    token: (stored.token || '').trim(),
    defaultDeviceId: stored.defaultDeviceId || '',
  };
}

async function callBridge(path, method, bodyObj) {
  const { endpoint, token } = await getStoredConfig();
  if (!token) {
    throw new Error('Open the Bridge extension icon and paste your local token from Bridge Settings.');
  }
  const res = await fetch(`${endpoint}${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'application/json',
    },
    body: bodyObj ? JSON.stringify(bodyObj) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || `Bridge returned HTTP ${res.status}`);
  }
  return data;
}

chrome.contextMenus.onClicked.addListener(async (info, tab) => {
  try {
    const cfg = await getStoredConfig();
    const targetUrl = info.linkUrl || tab?.url || '';
    const title = tab?.title || targetUrl || 'Browser Capture';
    const selectedText = info.selectionText || '';

    if (info.menuItemId === 'bridge-save-inbox') {
      await callBridge('/v1/ext/inbox', 'POST', {
        title,
        url: targetUrl.startsWith('http') ? targetUrl : '',
        selectedText,
      });
      await notifyUser('Saved to Bridge Inbox', title, true);
      return;
    }

    let deviceId = cfg.defaultDeviceId;
    if (!deviceId) {
      const status = await callBridge('/v1/ext/status', 'GET');
      deviceId = status.devices?.[0]?.deviceId || '';
      if (deviceId) {
        await chrome.storage.local.set({ defaultDeviceId: deviceId });
      }
    }
    if (!deviceId) {
      throw new Error('Pair a phone or computer in Bridge first, or choose "Save to Local Bridge Inbox".');
    }

    await callBridge('/v1/ext/handoff', 'POST', {
      targetDeviceId: deviceId,
      title,
      url: targetUrl.startsWith('http') ? targetUrl : '',
      selectedText,
    });
    await notifyUser('Sent via Bridge Handoff', title, true);
  } catch (err) {
    await notifyUser('Bridge Handoff Failed', err instanceof Error ? err.message : 'Unable to reach local Bridge app', false);
  }
});

chrome.action.onClicked.addListener(async (tab) => {
  try {
    const cfg = await getStoredConfig();
    if (!cfg.token) {
      await chrome.runtime.openOptionsPage();
      return;
    }

    const targetUrl = tab?.url || '';
    if (!targetUrl.startsWith('http://') && !targetUrl.startsWith('https://')) {
      throw new Error('Open a web page before sending it to Bridge.');
    }

    let selectedText = '';
    if (tab.id) {
      try {
        const results = await chrome.scripting.executeScript({
          target: { tabId: tab.id },
          func: () => window.getSelection()?.toString() || '',
        });
        selectedText = (results?.[0]?.result || '').trim();
      } catch {
        // Restricted pages still hand off their URL and title.
      }
    }

    let deviceId = cfg.defaultDeviceId;
    if (!deviceId) {
      const status = await callBridge('/v1/ext/status', 'GET');
      deviceId = status.devices?.[0]?.deviceId || '';
      if (deviceId) {
        await chrome.storage.local.set({ defaultDeviceId: deviceId });
      }
    }

    const title = tab.title || targetUrl;
    if (deviceId === '__local_inbox__') {
      await callBridge('/v1/ext/inbox', 'POST', { title, url: targetUrl, selectedText });
      await notifyUser('Saved to Bridge Inbox', title, true);
      return;
    }
    if (!deviceId) {
      await chrome.runtime.openOptionsPage();
      return;
    }

    await callBridge('/v1/ext/handoff', 'POST', {
      targetDeviceId: deviceId,
      title,
      url: targetUrl,
      selectedText,
    });
    await notifyUser('Sent via Bridge Handoff', title, true);
  } catch (err) {
    await notifyUser('Bridge Handoff Failed', err instanceof Error ? err.message : 'Unable to reach local Bridge app', false);
  }
});
