// Встроенное расширение MangaReader (Windows, Firefox ESR).
// BRIDGE (config.js) — порт и токен локального моста приложения; config.js
// записывается при запуске браузера. MRAvailability — availability-core.js.

// id загрузки → промис адреса страницы, открытой в активной вкладке в момент
// начала загрузки. Referer сайта не подходит: его обрезают до адреса сайта.
const pages = new Map();

browser.downloads.onCreated.addListener((item) => {
  pages.set(item.id, browser.tabs.query({ active: true, lastFocusedWindow: true })
    .then(([tab]) => (tab && /^https?:/i.test(tab.url) ? tab.url : ""))
    .catch(() => ""));
});

function bridgeURL(path) {
  return `http://127.0.0.1:${BRIDGE.port}${path}`;
}

function authHeaders(extra) {
  return Object.assign({ "X-MangaReader-Token": BRIDGE.token }, extra || {});
}

function post(path, body) {
  return fetch(bridgeURL(path), {
    method: "POST",
    headers: authHeaders({ "Content-Type": "application/json" }),
    body: JSON.stringify(body || {}),
  }).catch(() => null);
}

async function getJSON(path) {
  try {
    const resp = await fetch(bridgeURL(path), { headers: authHeaders() });
    if (!resp.ok) return null;
    return await resp.json();
  } catch (e) {
    return null;
  }
}

// --- состояние и индекс наличия (кэш по версии) ---

const STATE_MAX_AGE = 400;
let stateCache = null;
let stateAt = 0;
let worksCache = null; // {version, urls, titles, keys}
let stateInflight = null;

async function fetchState() {
  const st = await getJSON("/availability/state");
  if (!st) return null;
  // pagePlate: на Windows плашку текущей страницы рисует content script
  st.pagePlate = true;
  stateCache = st;
  stateAt = Date.now();
  return st;
}

async function getState(maxAge) {
  if (stateCache && Date.now() - stateAt <= (maxAge == null ? STATE_MAX_AGE : maxAge)) return stateCache;
  if (stateInflight) return stateInflight;
  stateInflight = fetchState().finally(() => { stateInflight = null; });
  return stateInflight;
}

async function getWorks(version) {
  if (worksCache && (version == null || worksCache.version === version)) return worksCache;
  const w = await getJSON("/availability/works");
  if (!w) return null;
  worksCache = w;
  return w;
}

// --- бейдж кнопки расширения для активной вкладки ---

async function activeTab() {
  try {
    const tabs = await browser.tabs.query({ active: true, lastFocusedWindow: true });
    return tabs && tabs[0] ? tabs[0] : null;
  } catch (e) {
    return null;
  }
}

let lastBadge = "";

async function setBadgeShown(shown) {
  const text = shown ? "✓" : "";
  if (text === lastBadge) return;
  lastBadge = text;
  try {
    if (shown) await browser.browserAction.setBadgeBackgroundColor({ color: "#16a34a" });
    await browser.browserAction.setBadgeText({ text });
  } catch (e) {
    // браузер закрывается или вкладка недоступна
  }
}

async function updateBadge() {
  const tab = await activeTab();
  const st = await getState();
  if (!tab || !st || !st.settings) {
    await setBadgeShown(false);
    return;
  }
  const s = st.settings;
  if (!s.show || !s.current_page) {
    await setBadgeShown(false);
    return;
  }
  let key = "";
  if (tab.url) {
    try {
      key = MRAvailability.pageMatchKey(tab.url, await getWorks(st.version), s);
    } catch (e) {
      key = "";
    }
  }
  await setBadgeShown(!!key);
}

// --- клик по обозначению и кнопке расширения ---

async function openWork(key, windowId) {
  try {
    await browser.windows.update(windowId, { state: "minimized" });
  } catch (e) {}
  await post("/availability/open", { key });
}

async function showApp(windowId) {
  try {
    await browser.windows.update(windowId, { state: "minimized" });
  } catch (e) {}
  await post("/show", {});
}

async function handleActionClick(tab) {
  const st = await getState(0);
  const t = tab || (await activeTab());
  const windowId = t ? t.windowId : undefined;
  let key = "";
  if (t && t.url && st && st.settings) {
    const w = await getWorks(st.version);
    key = MRAvailability.pageMatchKey(t.url, w, st.settings);
  }
  if (key && st.settings.click !== "app") {
    await openWork(key, windowId);
  } else {
    await showApp(windowId);
  }
}

browser.browserAction.onClicked.addListener((tab) => {
  handleActionClick(tab).catch(() => {});
});

// --- сообщения content-скрипта ---

browser.runtime.onMessage.addListener((msg, sender) => {
  if (!msg || msg.type !== "mr-availability") return undefined;
  const windowId = sender && sender.tab ? sender.tab.windowId : undefined;
  switch (msg.op) {
    case "state":
      return getState();
    case "works":
      return (async () => {
        const st = await getState();
        return getWorks(st ? st.version : msg.version);
      })();
    case "open":
      return (async () => {
        if (!msg.key) return { ok: false };
        await openWork(msg.key, windowId);
        return { ok: true };
      })();
    case "show":
      return (async () => {
        await showApp(windowId);
        return { ok: true };
      })();
    default:
      return undefined;
  }
});

// --- опрос состояния и обновление бейджа ---

browser.tabs.onActivated.addListener(() => { updateBadge().catch(() => {}); });
browser.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
  if (changeInfo.url || changeInfo.status === "complete") updateBadge().catch(() => {});
});

setInterval(() => {
  getState(0).then(() => updateBadge()).catch(() => {});
}, 1000);
updateBadge().catch(() => {});

// --- загрузки: адрес страницы, с которой скачан файл ---

browser.downloads.onChanged.addListener(async (delta) => {
  if (!delta.state || delta.state.current === "in_progress") return;
  const page = await (pages.get(delta.id) || Promise.resolve(""));
  pages.delete(delta.id);
  if (delta.state.current !== "complete" || !page) return;
  const [item] = await browser.downloads.search({ id: delta.id });
  if (item) post("/download", { file: item.filename, page, url: item.url });
});
