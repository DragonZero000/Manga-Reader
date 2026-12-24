// Юнит-тесты логики общего content-скрипта (node --test).
"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const core = require("../ext/availability-core.js");

test("normalizeURL: эквивалентность схем, слешей, якоря и utm", () => {
  const cases = [
    ["https://site.example/g/535147/", "site.example/g/535147"],
    ["http://Site.Example/g/1/", "site.example/g/1"],
    ["HTTPS://SITE.EXAMPLE/g/1", "site.example/g/1"],
    ["https://site.example/", "site.example/"],
    ["https://site.example", "site.example/"],
    ["https://site.example/g/1/?utm_source=ads&utm_medium=x#top", "site.example/g/1"],
    ["https://site.example/g?id=2&b=1&a=1", "site.example/g?a=1&b=1&id=2"],
    ["https://site.example:443/g/1/", "site.example/g/1"],
    ["http://site.example:80/g/1/", "site.example/g/1"],
    ["https://site.example:8443/g/1/", "site.example:8443/g/1"],
    ["https://site.example/g?id=1", "site.example/g?id=1"],
    ["https://site.example/g?id=2", "site.example/g?id=2"],
    ["https://sub.site.example/g/1/", "sub.site.example/g/1"],
    ["ftp://site.example/g/1", ""],
    ["javascript:alert(1)", ""],
    ["not a url", ""],
    ["", ""],
  ];
  for (const [raw, want] of cases) {
    assert.equal(core.normalizeURL(raw), want, raw);
  }
  assert.equal(core.normalizeURL("http://site.example/g/1/"), core.normalizeURL("https://site.example/g/1"));
});

test("normalizeTitle: регистр, пунктуация, пробелы, минимум 3 руны", () => {
  assert.equal(core.normalizeTitle("Ашенная Корона!"), "ашенная корона");
  assert.equal(core.normalizeTitle("  Ашенная   корона  "), "ашенная корона");
  assert.equal(core.normalizeTitle("Re:Zero — Том 1"), "re zero том 1");
  assert.equal(core.normalizeTitle("ab"), "");
  assert.equal(core.normalizeTitle("!!!"), "");
  assert.notEqual(core.normalizeTitle("Корона"), core.normalizeTitle("Корона — Том 1"));
});

test("blockedHost: домены, поддомены, чёрный список", () => {
  const settings = { blacklist: "Site.Example\n*.example.org https://foo.bar/x" };
  assert.equal(core.blockedHost("site.example", settings), true);
  assert.equal(core.blockedHost("manga.site.example", settings), true);
  assert.equal(core.blockedHost("example.org", settings), true);
  assert.equal(core.blockedHost("a.example.org", settings), true);
  assert.equal(core.blockedHost("foo.bar", settings), true);
  assert.equal(core.blockedHost("other.example", settings), false);
  const fromGo = { domains: ["site.example"] };
  assert.equal(core.blockedHost("sub.site.example", fromGo), true);
  assert.equal(core.blockedHost("notsite.example", fromGo), false);
});

test("pageMatchKey и actionFor", () => {
  const works = { version: 1, urls: { "site.example/g/1": "local:a.zip" }, titles: { "ашенная корона": "local:a.zip" } };
  assert.equal(core.pageMatchKey("https://site.example/g/1/?utm_source=x#top", works), "local:a.zip");
  assert.equal(core.pageMatchKey("https://site.example/g/2/", works), "");
  assert.equal(core.actionFor({ click: "app" }), "show");
  assert.equal(core.actionFor({ click: "card" }), "open");
  assert.equal(core.actionFor({}), "open");
});

// --- минимальный фейковый DOM для проверки content-скрипта в Node ---

class FakeElement {
  constructor(tag, doc) {
    this.tagName = tag.toUpperCase();
    this.ownerDocument = doc;
    this.attributes = new Map();
    this.children = [];
    this.parentElement = null;
    this.style = { position: "", cssText: "" };
    this._text = "";
    this.shadowRoot = null;
    this.listeners = new Map();
    this.className = "";
    this.innerHTML = "";
  }
  get textContent() {
    let out = this._text;
    for (const c of this.children) out += c.textContent;
    return out;
  }
  set textContent(v) {
    this._text = String(v == null ? "" : v);
    this.children = [];
  }
  setAttribute(k, v) {
    this.attributes.set(k, String(v));
  }
  getAttribute(k) {
    return this.attributes.has(k) ? this.attributes.get(k) : null;
  }
  hasAttribute(k) {
    return this.attributes.has(k);
  }
  appendChild(c) {
    if (c.parentElement) c.remove();
    c.parentElement = this;
    this.children.push(c);
    return c;
  }
  remove() {
    if (!this.parentElement) return;
    const p = this.parentElement;
    p.children = p.children.filter((x) => x !== this);
    this.parentElement = null;
  }
  attachShadow() {
    this.shadowRoot = new FakeElement("#shadow-root", this.ownerDocument);
    return this.shadowRoot;
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const a = this.listeners.get(type) || [];
    this.listeners.set(type, a.filter((x) => x !== fn));
  }
  dispatch(type, ev) {
    for (const fn of this.listeners.get(type) || []) fn(ev || {});
  }
  matches(selector) {
    for (const part of selector.split(",")) {
      const s = part.trim();
      if (!s) continue;
      if (s.startsWith(".")) {
        if (this.className.split(/\s+/).includes(s.slice(1))) return true;
        continue;
      }
      if (s.startsWith("[")) {
        const m = s.match(/^\[([\w-]+)(?:(\*)?=(?:"([^"]*)"|'([^']*)'))?\]$/);
        if (!m) continue;
        if (!this.hasAttribute(m[1])) continue;
        if (m[2] === "*") {
          const want = m[3] || m[4] || "";
          const val = this.getAttribute(m[1]) || "";
          if (!val.includes(want)) continue;
        }
        return true;
      }
      const m = s.match(/^([a-z0-9]+)(?:\[([\w-]+)(?:="([^"]*)")?\])?$/i);
      if (m) {
        if (this.tagName !== m[1].toUpperCase()) continue;
        if (m[2] && (!this.hasAttribute(m[2]) || (m[3] !== undefined && this.getAttribute(m[2]) !== m[3]))) continue;
        return true;
      }
    }
    return false;
  }
  closest(selector) {
    let p = this;
    while (p) {
      if (p.matches(selector)) return p;
      p = p.parentElement;
    }
    return null;
  }
  querySelectorAll(selector) {
    const out = [];
    const walk = (el) => {
      for (const c of el.children) {
        if (c.matches(selector)) out.push(c);
        walk(c);
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
}

class FakeDocument extends FakeElement {
  constructor() {
    super("#document", null);
    this.ownerDocument = this;
    this.documentElement = this.createElement("html");
    this.body = this.createElement("body");
    this.documentElement.appendChild(this.body);
    this.children = [this.documentElement];
    this.documentElement.parentElement = this;
    this.hidden = false;
    this.listeners = new Map();
  }
  createElement(tag) {
    return new FakeElement(tag, this);
  }
  querySelectorAll(selector) {
    return this.documentElement.querySelectorAll(selector);
  }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const a = this.listeners.get(type) || [];
    this.listeners.set(type, a.filter((x) => x !== fn));
  }
  dispatch(type, ev) {
    for (const fn of this.listeners.get(type) || []) fn(ev || {});
  }
}

function fakeEnv(doc, loc, send) {
  const timers = [];
  let observerObj = null;
  const win = {
    addEventListener() {},
    removeEventListener() {},
    setTimeout(fn) {
      fn();
      return 1;
    },
    getComputedStyle(el) {
      return { position: el.style.position || "static" };
    },
    MutationObserver: class {
      constructor(cb) {
        this.cb = cb;
        this.connected = false;
        observerObj = this;
      }
      observe() {
        this.connected = true;
      }
      disconnect() {
        this.connected = false;
      }
    },
    triggerMutation() {
      if (observerObj && observerObj.connected) observerObj.cb([]);
    },
  };
  global.setInterval = (fn) => {
    timers.push(fn);
    return timers.length;
  };
  global.clearInterval = (id) => {
    timers[id - 1] = null;
  };
  const env = { document: doc, window: win, location: loc, send, interval: 1000, renderDelay: 0 };
  return { env, win, timers };
}

test("content script: метки, плашка, клик, title_match, чёрный список, скрытая вкладка", async () => {
  const doc = new FakeDocument();
  const loc = { href: "https://site.example/g/1/", hostname: "site.example", protocol: "https:" };
  const link = doc.createElement("a");
  link.setAttribute("href", "https://site.example/g/1/");
  link.textContent = "Work one";
  doc.body.appendChild(link);
  const imgLink = doc.createElement("a");
  imgLink.setAttribute("href", "https://site.example/g/1/");
  const img = doc.createElement("img");
  img.setAttribute("alt", "");
  imgLink.appendChild(img);
  doc.body.appendChild(imgLink);
  const heading = doc.createElement("h2");
  heading.textContent = "Ашенная Корона!";
  doc.body.appendChild(heading);
  const other = doc.createElement("a");
  other.setAttribute("href", "https://other.example/");
  other.textContent = "Other";
  doc.body.appendChild(other);

  let settings = {
    show: true,
    style: "icon_text",
    current_page: true,
    title_match: false,
    click: "card",
    label: "В библиотеке",
    domains: [],
  };
  const works = {
    version: 1,
    urls: { "site.example/g/1": "local:a.zip" },
    titles: { "ашенная корона": "local:b.zip" },
    keys: { "local:a.zip": "Work one", "local:b.zip": "Ашенная Корона" },
  };
  const calls = [];
  const send = async (msg) => {
    calls.push(msg);
    if (msg.op === "state") return { version: 1, settings: JSON.parse(JSON.stringify(settings)), pagePlate: true };
    if (msg.op === "works") return works;
    return { ok: true };
  };
  const { env, win, timers } = fakeEnv(doc, loc, send);
  const ctrl = core.startContentScript(env);
  await ctrl.tick();
  await new Promise((r) => setImmediate(r));

  // обычная текстовая ссылка помечена значком и подписью
  assert.equal(link.children.length, 1);
  const mark = link.children[0];
  assert.equal(mark.getAttribute("data-mr-avail"), "mark");
  assert.equal(mark.getAttribute("data-mr-key"), "local:a.zip");
  assert.ok(mark.shadowRoot.children.length >= 2);
  assert.equal(mark.shadowRoot.children[1].children[1].textContent, "В библиотеке");
  // ссылка-картинка без текста — компактный значок в углу
  assert.equal(imgLink.children.length, 2);
  const imgMark = imgLink.children[1];
  assert.equal(imgMark.getAttribute("data-mr-avail"), "mark");
  assert.match(imgMark.style.cssText, /position: absolute/);
  assert.equal(imgMark.shadowRoot.children[1].className, "mr-badge compact");
  // карточка/заголовок без ссылки и при выключенном title_match не помечается
  assert.equal(heading.children.length, 0);
  // несвязанная ссылка не помечена
  assert.equal(other.children.length, 0);
  // плашка текущей страницы
  const plate = doc.documentElement.children.find((c) => c.getAttribute && c.getAttribute("data-mr-avail") === "page");
  assert.ok(plate, "плашка текущей страницы должна быть");
  assert.equal(plate.getAttribute("data-mr-key"), "local:a.zip");

  // клик по метке не переходит по ссылке и открывает карточку
  let prevented = false;
  let stopped = false;
  mark.dispatch("click", {
    preventDefault() {
      prevented = true;
    },
    stopPropagation() {
      stopped = true;
    },
    stopImmediatePropagation() {},
  });
  assert.ok(prevented && stopped);
  assert.ok(calls.some((c) => c.op === "open" && c.key === "local:a.zip"));

  // смена вида обозначения: «только значок» убирает подпись у меток и плашки
  settings.style = "icon";
  await ctrl.tick();
  assert.equal(link.children.length, 1);
  assert.match(link.children[0].shadowRoot.children[1].className, /icon-only/);
  assert.equal(link.children[0].shadowRoot.children[1].children.length, 1);
  const plateIcon = doc.documentElement.children.find((c) => c.getAttribute && c.getAttribute("data-mr-avail") === "page");
  assert.ok(plateIcon);
  assert.match(plateIcon.shadowRoot.children[1].className, /icon-only/);
  assert.equal(plateIcon.shadowRoot.children[1].children.length, 1);
  settings.style = "icon_text";
  await ctrl.tick();
  assert.equal(link.children[0].shadowRoot.children[1].children.length, 2);
  const plateText = doc.documentElement.children.find((c) => c.getAttribute && c.getAttribute("data-mr-avail") === "page");
  assert.equal(plateText.shadowRoot.children[1].children.length, 2);
  assert.equal(plateText.shadowRoot.children[1].children[1].textContent, "В библиотеке");

  // title_match: заголовок помечается, приоритет URL сохраняется
  calls.length = 0;
  settings.title_match = true;
  await ctrl.tick();
  assert.equal(heading.children.length, 1);
  assert.equal(heading.children[0].getAttribute("data-mr-key"), "local:b.zip");
  assert.equal(link.children.length, 1);
  assert.equal(link.children[0].getAttribute("data-mr-key"), "local:a.zip");

  // замена DOM после загрузки (React/SPA): метка возвращается на новый элемент
  const heading2 = doc.createElement("h2");
  heading2.textContent = "Ашенная Корона!";
  heading.remove();
  doc.body.appendChild(heading2);
  win.triggerMutation();
  assert.equal(heading2.children.length, 1, "MutationObserver должен переподключаться после рендера");
  assert.equal(heading2.children[0].getAttribute("data-mr-key"), "local:b.zip");

  // смена клика на "app" — вызов show вместо open
  settings.click = "app";
  await ctrl.tick();
  calls.length = 0;
  link.children[0].dispatch("click", { preventDefault() {}, stopPropagation() {}, stopImmediatePropagation() {} });
  assert.ok(calls.some((c) => c.op === "show" && c.key === "local:a.zip"));
  assert.ok(!calls.some((c) => c.op === "open"));

  // чёрный список убирает все обозначения
  settings.domains = ["site.example"];
  settings.blacklist = "site.example";
  await ctrl.tick();
  assert.equal(link.children.length, 0);
  assert.equal(heading.children.length, 0);
  const plate2 = doc.documentElement.children.find((c) => c.getAttribute && c.getAttribute("data-mr-avail") === "page");
  assert.equal(plate2, undefined);

  // возврат настроек и скрытая вкладка: опрос приостанавливается
  settings.domains = [];
  settings.blacklist = "";
  settings.click = "card";
  loc.href = "https://site.example/g/1/";
  await ctrl.tick();
  assert.equal(link.children.length, 1);
  // динамическая подгрузка: новый элемент и MutationObserver
  doc.hidden = true;
  doc.dispatch("visibilitychange");
  const before = calls.length;
  timers.forEach((fn) => fn && fn());
  await ctrl.tick();
  assert.equal(calls.length, before, "скрытая вкладка не должна опрашивать состояние");
  doc.hidden = false;
  const added = doc.createElement("a");
  added.setAttribute("href", "https://site.example/g/1/");
  added.textContent = "Dynamic";
  doc.body.appendChild(added);
  win.triggerMutation();
  await ctrl.tick();
  assert.equal(added.children.length, 1);
  ctrl.stop();
  delete global.setInterval;
  delete global.clearInterval;
});
