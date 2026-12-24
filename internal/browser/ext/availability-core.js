// Общая логика обозначения наличия произведений библиотеки в браузере.
// Файл используется расширением Windows (Firefox) и встроенным расширением
// Android (GeckoView); транспорт передаётся снаружи (content.js).
// Чистые функции (normalizeURL, normalizeTitle, blockedHost) не зависят от DOM
// и покрыты тестами availability-core.test.js.
(function (root, factory) {
  var api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  if (root) root.MRAvailability = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";

  // NormalizeURL — канонический ключ адреса: схема http/https не входит в
  // ключ, хост в нижнем регистре, порт по умолчанию, якорь, завершающий слеш
  // пути (кроме корня) и параметры utm_* отбрасываются, остальные query-
  // параметры сортируются. Невалидный или не http(s) адрес даёт "".
  function normalizeURL(raw) {
    if (raw == null) return "";
    raw = String(raw).trim();
    if (!raw) return "";
    var u;
    try {
      u = new URL(raw);
    } catch (e) {
      return "";
    }
    var scheme = u.protocol.slice(0, -1).toLowerCase();
    if (scheme !== "http" && scheme !== "https") return "";
    var host = (u.hostname || "").toLowerCase();
    if (!host) return "";
    var port = u.port;
    if ((scheme === "http" && port === "80") || (scheme === "https" && port === "443")) port = "";
    var hostPort = host;
    if (port) {
      if (host.indexOf(":") >= 0 && host.charAt(0) !== "[") host = "[" + host + "]";
      hostPort = host + ":" + port;
    }
    var p = u.pathname || "/";
    if (p.length > 1 && p.charAt(p.length - 1) === "/") p = p.slice(0, -1);
    var kept = [];
    if (u.search) {
      var params = new URLSearchParams(u.search);
      params.forEach(function (value, key) {
        if (key.toLowerCase().indexOf("utm_") !== 0) kept.push([key, value]);
      });
    }
    kept.sort(function (a, b) {
      if (a[0] !== b[0]) return a[0] < b[0] ? -1 : 1;
      if (a[1] !== b[1]) return a[1] < b[1] ? -1 : 1;
      return 0;
    });
    var query = "";
    if (kept.length) {
      var usp = new URLSearchParams();
      for (var i = 0; i < kept.length; i++) usp.append(kept[i][0], kept[i][1]);
      query = "?" + usp.toString();
    }
    return hostPort + p + query;
  }

  // NormalizeTitle — Unicode-нижний регистр, пунктуация и лишние пробелы
  // отбрасываются; результат короче 3 рун не участвует в сравнении.
  function normalizeTitle(raw) {
    if (raw == null) return "";
    var s = String(raw).toLowerCase().trim();
    if (!s) return "";
    var out = s.replace(/[^\p{L}\p{N}\p{M}]+/gu, " ").trim();
    if (!out) return "";
    var count = 0;
    for (var _ of out) count++;
    if (count < 3) return "";
    return out;
  }

  // normalizeHost — хост без регистра, порта и завершающей точки.
  function normalizeHost(host) {
    host = String(host || "").trim().toLowerCase();
    if (host.charAt(0) === "[" && host.charAt(host.length - 1) === "]") host = host.slice(1, -1);
    if (host.charAt(host.length - 1) === ".") host = host.slice(0, -1);
    return host;
  }

  // parseBlacklist — запасной разбор строки чёрного списка, если клиент не
  // получил готовый список доменов от Go.
  function parseBlacklist(text) {
    var out = [];
    var seen = {};
    var tokens = String(text || "").split(/\s+/);
    for (var i = 0; i < tokens.length; i++) {
      var t = tokens[i].trim().toLowerCase();
      if (!t) continue;
      var h;
      if (t.indexOf("://") >= 0) {
        try {
          h = new URL(t).hostname;
        } catch (e) {
          continue;
        }
      } else {
        var cut = t.search(/[\/?#]/);
        if (cut >= 0) t = t.slice(0, cut);
        h = t;
      }
      if (h.indexOf("*.") === 0) h = h.slice(2);
      h = normalizeHost(h);
      // простая проверка домена: минимум две метки
      if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(h)) continue;
      if (seen[h]) continue;
      seen[h] = true;
      out.push(h);
    }
    return out;
  }

  // blockedHost — входит ли хост в чёрный список (сам домен или поддомен).
  function blockedHost(host, settings) {
    host = normalizeHost(host);
    if (!host) return false;
    var domains;
    if (settings && Array.isArray(settings.domains)) domains = settings.domains;
    else domains = parseBlacklist(settings && settings.blacklist);
    for (var i = 0; i < domains.length; i++) {
      var d = normalizeHost(domains[i]);
      if (!d) continue;
      if (host === d || host.slice(-(d.length + 1)) === "." + d) return true;
    }
    return false;
  }

  // actionFor — действие клика по обозначению: "open" (карточка) или "show"
  // (переключение в приложение).
  function actionFor(settings) {
    return settings && settings.click === "app" ? "show" : "open";
  }

  function pageMatchKey(locationHref, works, settings) {
    if (!works || !works.urls || !locationHref) return "";
    var norm = normalizeURL(locationHref);
    return norm ? lookupKey(works.urls, norm) : "";
  }

  function lookupKey(map, key) {
    return map && Object.prototype.hasOwnProperty.call(map, key) ? map[key] : "";
  }

  // --- DOM и опрос ---

  var ICON_SVG =
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">' +
    '<path fill="currentColor" d="M11.2 6.6C8.7 5 5.9 4.9 3.5 6.1v12.4c2.4-1 5.2-1 7.7.5V6.6zM12.8 6.6c2.5-1.6 5.3-1.7 7.7-.5v12.4c-2.4-1-5.2-1-7.7.5V6.6z"/>' +
    "</svg>";

  var BADGE_CSS =
    ".mr-badge{display:inline-flex;align-items:center;gap:4px;box-sizing:border-box;margin:0;padding:2px 7px;" +
    "border:0;border-radius:999px;background:rgba(22,163,74,.95);color:#fff;font:600 12px/1.2 system-ui,-apple-system," +
    "'Segoe UI',Roboto,Arial,sans-serif;white-space:nowrap;cursor:pointer;user-select:none;box-shadow:0 1px 4px rgba(0,0,0,.35);}" +
    ".mr-badge:hover{background:rgba(21,128,61,.98);}" +
    ".mr-badge .mr-icon{display:inline-flex;line-height:0;}" +
    ".mr-badge.icon-only{color:#16a34a;background:transparent;box-shadow:none;padding:0;}" +
    ".mr-badge.icon-only .mr-icon{color:#16a34a;filter:drop-shadow(0 1px 2px rgba(0,0,0,.35));}" +
    ".mr-badge.compact{padding:3px;border-radius:999px;}" +
    ".mr-badge.compact.icon-only{padding:0;}" +
    ".mr-badge.icon-only .mr-text{display:none;}" +
    ".mr-badge:focus-visible{outline:2px solid #fff;outline-offset:2px;}" +
    ".mr-plate{display:inline-flex;align-items:center;gap:6px;box-sizing:border-box;padding:8px 12px;border-radius:10px;" +
    "background:rgba(22,163,74,.96);color:#fff;font:600 13px/1.2 system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;" +
    "white-space:nowrap;cursor:pointer;user-select:none;box-shadow:0 4px 16px rgba(0,0,0,.35);}" +
    ".mr-plate.icon-only{padding:0;border-radius:0;color:#16a34a;background:transparent;box-shadow:none;}" +
    ".mr-plate.icon-only .mr-icon{color:#16a34a;filter:drop-shadow(0 1px 2px rgba(0,0,0,.35));}" +
    ".mr-plate.icon-only .mr-text{display:none;}" +
    ".mr-plate .mr-icon{display:inline-flex;line-height:0;}";

  function defaultLabel(settings) {
    return (settings && settings.label) || "In library";
  }

  function startContentScript(env) {
    env = env || {};
    var doc = env.document || (typeof document !== "undefined" ? document : null);
    var win = env.window || (typeof window !== "undefined" ? window : null);
    var loc = env.location || (win && win.location) || null;
    var send = env.send;
    if (!doc || !win || !loc || typeof send !== "function") return null;
    var interval = env.interval || 1000;

    var state = null;
    var works = null;
    var marks = [];
    var plateHost = null;
    var plateSig = "";
    var observer = null;
    var timer = null;
    var stopped = false;
    var syncing = false;
    var dirty = false;
    var lastHref = loc.href;
    var renderScheduled = false;
    var renderDelay = env.renderDelay || 120;

    function disconnectObserver() {
      if (observer) {
        try {
          observer.disconnect();
        } catch (e) {}
        observer = null;
      }
    }

    function observe() {
      if (observer || stopped || !win.MutationObserver) return;
      if (!doc.documentElement && !doc.body) return;
      var mo = new win.MutationObserver(function () {
        dirty = true;
        scheduleRender();
      });
      try {
        mo.observe(doc.documentElement || doc.body, {
          childList: true,
          subtree: true,
          characterData: true,
          attributes: true,
          attributeFilter: ["href", "alt"],
        });
        observer = mo;
      } catch (e) {
        observer = null;
      }
    }

    function scheduleRender() {
      if (renderScheduled || stopped) return;
      renderScheduled = true;
      var run = function () {
        renderScheduled = false;
        if (stopped) return;
        if (dirty) {
          dirty = false;
          render();
        }
      };
      if (typeof win.setTimeout === "function") win.setTimeout(run, renderDelay);
      else run();
    }

    function removeMarks() {
      disconnectObserver();
      for (var i = 0; i < marks.length; i++) {
        var m = marks[i];
        try {
          m.host.remove();
        } catch (e) {}
        if (m.positioned && m.target && m.target.style) {
          try {
            m.target.style.position = m.prevPosition || "";
          } catch (e) {}
        }
      }
      marks = [];
    }

    function removePlate() {
      if (plateHost) {
        try {
          plateHost.remove();
        } catch (e) {}
      }
      plateHost = null;
      plateSig = "";
    }

    function clearAll() {
      removeMarks();
      removePlate();
    }

    function triggerClick(key) {
      if (actionFor(state && state.settings) === "show") {
        Promise.resolve(send({ op: "show", key: key })).catch(function () {});
      } else {
        Promise.resolve(send({ op: "open", key: key })).catch(function () {});
      }
    }

    function buildBadge(label, compact, iconOnly) {
      var style = doc.createElement("style");
      style.textContent = BADGE_CSS;
      var badge = doc.createElement("span");
      badge.className = "mr-badge" + (compact ? " compact" : "") + (iconOnly ? " icon-only" : "");
      badge.setAttribute("role", "button");
      badge.setAttribute("tabindex", "0");
      var icon = doc.createElement("span");
      icon.className = "mr-icon";
      icon.innerHTML = ICON_SVG;
      var text = doc.createElement("span");
      text.className = "mr-text";
      text.textContent = label;
      badge.appendChild(icon);
      if (!iconOnly && !compact) badge.appendChild(text);
      return { style: style, badge: badge };
    }

    function addMark(target, key, compact) {
      if (!target || !target.style) return false;
      for (var i = 0; i < marks.length; i++) {
        if (marks[i].target === target) return false;
      }
      var settings = (state && state.settings) || {};
      var iconOnly = settings.style === "icon";
      var label = defaultLabel(settings);
      var host = doc.createElement("span");
      host.setAttribute("data-mr-avail", "mark");
      host.setAttribute("data-mr-key", key);
      if (compact) {
        host.style.cssText =
          "all: initial; position: absolute; top: 4px; right: 4px; z-index: 2147483646; pointer-events: auto; line-height: 0;";
      } else {
        host.style.cssText =
          "all: initial; display: inline-flex; vertical-align: middle; margin-left: 4px; z-index: 2147483645; pointer-events: auto; line-height: 1.2;";
      }
      var prevPosition = "";
      var positioned = false;
      if (compact) {
        try {
          var cs = win.getComputedStyle ? win.getComputedStyle(target) : null;
          if (!target.style.position || (cs && cs.position === "static")) {
            prevPosition = target.style.position || "";
            target.style.position = "relative";
            positioned = true;
          }
        } catch (e) {}
      }
      var shadow = host.attachShadow({ mode: "open" });
      var parts = buildBadge(label, compact, iconOnly);
      shadow.appendChild(parts.style);
      shadow.appendChild(parts.badge);

      var onClick = function (ev) {
        if (ev) {
          ev.preventDefault();
          ev.stopPropagation();
          if (ev.stopImmediatePropagation) ev.stopImmediatePropagation();
        }
        triggerClick(key);
      };
      host.addEventListener("click", onClick, true);
      host.addEventListener("keydown", function (ev) {
        if (ev.key === "Enter" || ev.key === " ") onClick(ev);
      });
      try {
        target.appendChild(host);
      } catch (e) {
        return false;
      }
      marks.push({ host: host, target: target, positioned: positioned, prevPosition: prevPosition, key: key });
      return true;
    }

    function isCompactLink(link) {
      // ссылка-картинка без видимого текста: alt не является видимым текстом
      return !(link.textContent || "").trim();
    }

    function titleKeyFor(text) {
      if (!works || !works.titles) return "";
      var norm = normalizeTitle(text);
      return norm ? lookupKey(works.titles, norm) : "";
    }

    function findLinkTitleKey(link) {
      var key = titleKeyFor(link.textContent || "");
      if (key) return key;
      if (link.querySelectorAll) {
        var imgs = link.querySelectorAll("img[alt]");
        for (var i = 0; i < imgs.length; i++) {
          key = titleKeyFor(imgs[i].getAttribute("alt") || "");
          if (key) return key;
        }
      }
      return "";
    }

    function closestAnchor(el) {
      if (!el) return null;
      if (el.closest) return el.closest("a[href]");
      var p = el.parentElement;
      while (p) {
        if (p.tagName === "A" && p.hasAttribute("href")) return p;
        p = p.parentElement;
      }
      return null;
    }

    function isInsideMarked(el, marked) {
      for (var p = el; p; p = p.parentElement) {
        if (marked.has(p)) return true;
      }
      return false;
    }

    function lookupKey(map, key) {
      return map && Object.prototype.hasOwnProperty.call(map, key) ? map[key] : "";
    }

    function rebuildMarks() {
      removeMarks();
      var settings = (state && state.settings) || {};
      var titleMatch = !!settings.title_match;
      var marked = new Set();
      var links = doc.querySelectorAll ? doc.querySelectorAll("a[href]") : [];
      for (var i = 0; i < links.length; i++) {
        var link = links[i];
        try {
          if (marked.has(link)) continue;
          var href = link.href || link.getAttribute("href") || "";
          var norm = normalizeURL(href);
          var key = norm ? lookupKey(works.urls, norm) : "";
          if (!key && titleMatch) key = findLinkTitleKey(link);
          if (!key) continue;
          if (addMark(link, key, isCompactLink(link))) marked.add(link);
        } catch (e) {
          if (env.debug) console.error("availability link", e);
        }
      }
      if (titleMatch) {
        // заголовки и названия карточек
        var nodes = doc.querySelectorAll
          ? doc.querySelectorAll('h1,h2,h3,h4,h5,h6,[role="heading"],[class*="title"],[class*="name"],figcaption')
          : [];
        for (var j = 0; j < nodes.length; j++) {
          var el = nodes[j];
          try {
            if (marked.has(el) || isInsideMarked(el, marked)) continue;
            if (el.closest && el.closest("[data-mr-avail]")) continue;
            var text = (el.textContent || "").trim();
            if (!text || text.length > 200) continue;
            var tk = titleKeyFor(text);
            if (!tk) continue;
            var anchor = closestAnchor(el);
            var target = anchor || el;
            if (marked.has(target) || isInsideMarked(target, marked)) continue;
            if (addMark(target, tk, anchor ? isCompactLink(anchor) : false)) marked.add(target);
          } catch (e) {
            if (env.debug) console.error("availability title", e);
          }
        }
        // alt обложек
        var imgs = doc.querySelectorAll ? doc.querySelectorAll("img[alt]") : [];
        for (var k = 0; k < imgs.length; k++) {
          var img = imgs[k];
          try {
            var ak = titleKeyFor(img.getAttribute("alt") || "");
            if (!ak) continue;
            var a = closestAnchor(img);
            var tgt = a || img.parentElement;
            if (!tgt || marked.has(tgt) || isInsideMarked(tgt, marked)) continue;
            var compact = a ? isCompactLink(a) : true;
            if (addMark(tgt, ak, compact)) marked.add(tgt);
          } catch (e) {
            if (env.debug) console.error("availability alt", e);
          }
        }
      }
    }

    function renderPlate() {
      var settings = (state && state.settings) || {};
      var block = blockedHost(loc.hostname || "", settings);
      var showPlate = state && state.pagePlate !== false && !!settings.show && !!settings.current_page && !block;
      var key = showPlate ? pageMatchKey(loc.href, works, settings) : "";
      if (!key) {
        removePlate();
        return;
      }
      var label = defaultLabel(settings);
      var iconOnly = settings.style === "icon";
      var sig = key + "|" + label + "|" + (iconOnly ? "icon" : "icon_text");
      if (plateHost && plateSig === sig) return;
      removePlate();
      var host = doc.createElement("span");
      host.setAttribute("data-mr-avail", "page");
      host.setAttribute("data-mr-key", key);
      host.style.cssText =
        "all: initial; position: fixed; right: 16px; bottom: 16px; z-index: 2147483647; pointer-events: auto; line-height: 1.2;";
      var shadow = host.attachShadow({ mode: "open" });
      var style = doc.createElement("style");
      style.textContent = BADGE_CSS;
      shadow.appendChild(style);
      var plate = doc.createElement("span");
      plate.className = "mr-plate" + (iconOnly ? " icon-only" : "");
      plate.setAttribute("role", "button");
      plate.setAttribute("tabindex", "0");
      var icon = doc.createElement("span");
      icon.className = "mr-icon";
      icon.innerHTML = ICON_SVG;
      var text = doc.createElement("span");
      text.className = "mr-text";
      text.textContent = label;
      plate.appendChild(icon);
      if (!iconOnly) plate.appendChild(text);
      shadow.appendChild(plate);
      var onClick = function (ev) {
        if (ev) {
          ev.preventDefault();
          ev.stopPropagation();
          if (ev.stopImmediatePropagation) ev.stopImmediatePropagation();
        }
        triggerClick(key);
      };
      host.addEventListener("click", onClick, true);
      host.addEventListener("keydown", function (ev) {
        if (ev.key === "Enter" || ev.key === " ") onClick(ev);
      });
      var parent = doc.documentElement || doc.body;
      if (!parent) return;
      parent.appendChild(host);
      plateHost = host;
      plateSig = sig;
    }

    function render() {
      if (stopped) return;
      if (!state || !works) return;
      var settings = state.settings || {};
      var blocked = blockedHost(loc.hostname || "", settings);
      disconnectObserver();
      try {
        if (!settings.show || blocked) {
          removeMarks();
          removePlate();
          return;
        }
        rebuildMarks();
        renderPlate();
      } catch (e) {
        if (env.debug) console.error("availability render", e);
      } finally {
        observe();
      }
    }

    function sameJSON(a, b) {
      try {
        return JSON.stringify(a) === JSON.stringify(b);
      } catch (e) {
        return false;
      }
    }

    async function tick() {
      if (stopped || syncing || doc.hidden) return;
      syncing = true;
      try {
        var st = await send({ op: "state" });
        if (!st || stopped) return;
        var changed = !state || state.version !== st.version || !sameJSON(state.settings, st.settings);
        state = st;
        var needRender = changed;
        if (!works || works.version !== state.version) {
          var w = await send({ op: "works", version: state.version });
          if (w && !stopped) {
            works = w;
            needRender = true;
          }
        }
        if (loc.href !== lastHref) {
          lastHref = loc.href;
          needRender = true;
        }
        if (needRender || dirty) {
          dirty = false;
          if (changed) removeMarks();
          render();
        }
      } catch (e) {
        if (env.debug) console.error("availability tick", e);
        // ошибка связи — оставляем текущие метки до следующей попытки
      } finally {
        syncing = false;
      }
    }

    function onVisibility() {
      if (doc.hidden) {
        if (timer) {
          clearInterval(timer);
          timer = null;
        }
        return;
      }
      if (!timer && !stopped) timer = setInterval(tick, interval);
      tick();
    }

    function onLocationMaybeChanged() {
      if (loc.href !== lastHref) {
        lastHref = loc.href;
        dirty = true;
        scheduleRender();
      }
      tick();
    }

    if (win.addEventListener) {
      win.addEventListener("popstate", onLocationMaybeChanged);
      win.addEventListener("hashchange", onLocationMaybeChanged);
    }
    doc.addEventListener("visibilitychange", onVisibility);

    observe();
    tick();
    if (!doc.hidden) timer = setInterval(tick, interval);

    return {
      tick: tick,
      render: render,
      stop: function () {
        stopped = true;
        if (timer) clearInterval(timer);
        timer = null;
        disconnectObserver();
        removeMarks();
        removePlate();
        if (win.removeEventListener) {
          win.removeEventListener("popstate", onLocationMaybeChanged);
          win.removeEventListener("hashchange", onLocationMaybeChanged);
        }
        doc.removeEventListener("visibilitychange", onVisibility);
      },
      _state: function () {
        return state;
      },
      _works: function () {
        return works;
      },
    };
  }

  return {
    normalizeURL: normalizeURL,
    normalizeTitle: normalizeTitle,
    normalizeHost: normalizeHost,
    parseBlacklist: parseBlacklist,
    blockedHost: blockedHost,
    actionFor: actionFor,
    pageMatchKey: pageMatchKey,
    startContentScript: startContentScript,
  };
});
