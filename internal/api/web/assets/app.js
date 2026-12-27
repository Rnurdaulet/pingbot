// pingbot web UI. Plain JS, no build step, no third-party code.
// All text goes through textContent: nothing from the server is parsed as HTML.
"use strict";

(function () {
  const root = document.getElementById("app");
  const toasts = document.getElementById("toasts");
  const state = { user: null, version: "", info: null, timer: null, cleanup: [] };
  const { t, tn, lang, langs, setLang } = window.pingbotI18n;
  const LOCALE = lang === "en" ? undefined : lang; // English keeps the browser's date format
  const skip = document.querySelector(".skip");
  if (skip) skip.textContent = t("Skip to content");

  // ---------- helpers ----------

  const SVGNS = "http://www.w3.org/2000/svg";

  function h(tag, attrs, ...children) {
    const el = document.createElement(tag);
    setAttrs(el, attrs);
    append(el, children);
    return el;
  }
  function s(tag, attrs, ...children) {
    const el = document.createElementNS(SVGNS, tag);
    setAttrs(el, attrs);
    append(el, children);
    return el;
  }
  function setAttrs(el, attrs) {
    if (!attrs) return;
    for (const [k, v] of Object.entries(attrs)) {
      if (v === null || v === undefined || v === false) continue;
      if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
      else if (k === "class") el.setAttribute("class", v);
      else if (k === "dataset") Object.assign(el.dataset, v);
      else if (k === "value") el.value = v;
      else if (k === "checked") el.checked = !!v;
      else if (k === "style") el.style.cssText = v; // CSSOM is allowed by the CSP; a style attribute is not
      else el.setAttribute(k, v === true ? "" : String(v));
    }
  }
  function append(el, children) {
    for (const c of children.flat(Infinity)) {
      if (c === null || c === undefined || c === false) continue;
      el.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
  }

  const ICONS = {
    plus: "M12 5v14M5 12h14",
    back: "M15 18l-6-6 6-6",
    play: "M7 5l12 7-12 7z",
    pause: "M8 5v14M16 5v14",
    refresh: "M20 11a8 8 0 1 0-2.3 5.7M20 5v6h-6",
    edit: "M4 20h4L19 9l-4-4L4 16v4z",
    trash: "M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13",
    bell: "M6 16V11a6 6 0 1 1 12 0v5l2 2H4l2-2zM10 20a2 2 0 0 0 4 0",
    bellOff: "M6 16V11a6 6 0 0 1 9.5-4.9M18 11v5l2 2H8M10 20a2 2 0 0 0 4 0M3 3l18 18",
    sun: "M12 4V2M12 22v-2M4 12H2M22 12h-2M5.6 5.6 4.2 4.2M19.8 19.8l-1.4-1.4M5.6 18.4l-1.4 1.4M19.8 4.2l-1.4 1.4M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8z",
    moon: "M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z",
    monitor: "M4 5h16v11H4zM9 20h6M12 16v4",
    logout: "M15 4h4v16h-4M10 8l-4 4 4 4M6 12h10",
    external: "M14 4h6v6M20 4l-9 9M18 14v6H4V6h6",
    send: "M21 3 3 10.5l7 2.5 2.5 7L21 3zM10 13l4-4",
    alert: "M12 3 2 20h20L12 3zM12 10v4M12 17.5v.01",
    check: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM8 12l3 3 5-6",
    clock: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3 2",
    chevron: "M9 6l6 6-6 6",
  };
  function icon(name) {
    return s("svg", { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": 2, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" },
      s("path", { d: ICONS[name] }));
  }

  class APIError extends Error {
    constructor(status, message) { super(message); this.status = status; }
  }

  async function api(method, path, body) {
    const opts = { method, credentials: "same-origin", headers: { "X-Pingbot": "1", Accept: "application/json" } };
    if (body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    let res;
    try {
      res = await fetch(path, opts); // relative: works under any proxy prefix
    } catch (e) {
      throw new APIError(0, t("pingbot is unreachable"));
    }
    let data = null;
    const text = await res.text();
    if (text) { try { data = JSON.parse(text); } catch (e) { data = null; } }
    if (!res.ok) {
      const msg = (data && data.error) || res.status + " " + res.statusText;
      if (res.status === 401 && !path.endsWith("/login") && state.user) {
        state.user = null;
        render();
      }
      throw new APIError(res.status, msg);
    }
    return data;
  }

  function toast(msg, kind) {
    const t = h("div", { class: "toast" + (kind === "error" ? " error" : "") }, msg);
    toasts.append(t);
    setTimeout(() => t.remove(), kind === "error" ? 6000 : 3200);
  }

  const fmtDateTime = new Intl.DateTimeFormat(LOCALE, { dateStyle: "medium", timeStyle: "short" });
  const fmtTime = new Intl.DateTimeFormat(LOCALE, { hour: "2-digit", minute: "2-digit" });
  const fmtDay = new Intl.DateTimeFormat(LOCALE, { month: "short", day: "numeric" });
  const fmtNum = new Intl.NumberFormat(LOCALE);

  function dur(sec) {
    sec = Math.max(0, Math.round(sec));
    const d = Math.floor(sec / 86400), hh = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
    const sp = lang === "en" ? "" : "\u00a0"; // "5m" in English, "5 мин" elsewhere
    const u = (n, k) => n + sp + t("unit." + k);
    if (d) return u(d, "d") + " " + u(hh, "h");
    if (hh) return u(hh, "h") + " " + u(m, "m");
    if (m) return u(m, "m") + " " + u(sec % 60, "s");
    return u(sec, "s");
  }
  function ago(iso) {
    if (!iso) return "—";
    const sec = (Date.now() - new Date(iso).getTime()) / 1000;
    return sec < 5 ? t("just now") : t("{t} ago", { t: dur(sec) });
  }
  // "720h0m0s" -> "30d", "6h0m0s" -> "6h", "1m30s" stays.
  function prettyDur(v) {
    if (v === null || v === undefined || v === "") return "";
    let t = String(v).replace(/(\d)m0s$/, "$1m").replace(/(\d)h0m$/, "$1h");
    const hrs = /^(\d+)h$/.exec(t);
    if (hrs && +hrs[1] >= 24 && +hrs[1] % 24 === 0) t = +hrs[1] / 24 + "d";
    return t;
  }
  function pct(v) { return v === null || v === undefined ? "—" : (v >= 99.995 ? "100" : v.toFixed(2)) + "%"; }
  function ms(v) { return v === null || v === undefined ? "—" : fmtNum.format(v) + "\u00a0" + t("ms"); }

  const STATUS_LABEL = { up: "Up", down: "Down", degraded: "Degraded", paused: "Paused", pending: "Pending" };
  function statusLabel(m) {
    if (m.status === "degraded") return t(m.cause === "ssl" ? t("Cert expiring") : t("Slow"));
    return t(STATUS_LABEL[m.status] || m.status);
  }
  function badge(m) { return h("span", { class: "badge " + m.status }, h("span", { class: "dot " + m.status }), statusLabel(m)); }

  function barClass(b) {
    if (!b.n) return "";
    if (b.fail === b.n) return "down";
    if (b.fail) return "part";
    if (b.slow) return "slow";
    return "up";
  }
  function bars(list, opts) {
    opts = opts || {};
    const fmt = opts.daily ? fmtDay : fmtTime;
    return h("div", { class: "bars" + (opts.tall ? " tall" : ""), role: "img", "aria-label": opts.label || t("check history") },
      list.map((b) => h("i", {
        class: barClass(b),
        title: fmt.format(new Date(b.t)) + " · " + (b.n ? tn("n_checks", b.n) + (b.fail ? ", " + t("{n} failed", { n: b.fail }) : "") + (b.slow ? ", " + t("{n} slow", { n: b.slow }) : "") : t("no data")),
      })));
  }

  function confirmDialog(title, text, okLabel, danger) {
    return new Promise((resolve) => {
      const dlg = h("dialog", { "aria-labelledby": "dlg-title" },
        h("div", { class: "dlg-body" }, h("h2", { id: "dlg-title" }, title), h("p", { class: "muted" }, text)),
        h("div", { class: "dlg-actions" },
          h("button", { class: "btn", type: "button", onclick: () => dlg.close("cancel") }, t("Cancel")),
          h("button", { class: "btn " + (danger ? "danger" : "primary"), type: "button", onclick: () => dlg.close("ok") }, okLabel)));
      dlg.addEventListener("close", () => { resolve(dlg.returnValue === "ok"); dlg.remove(); });
      document.body.append(dlg);
      dlg.showModal();
    });
  }

  function busy(btn, fn) {
    return async (ev) => {
      if (ev) ev.preventDefault();
      if (btn.disabled) return;
      btn.disabled = true;
      try { await fn(); } catch (e) { toast(e.message, "error"); } finally { btn.disabled = false; }
    };
  }

  // ---------- theme ----------

  function currentTheme() { return document.documentElement.dataset.theme || "system"; }
  function cycleTheme() {
    const next = { system: "light", light: "dark", dark: "system" }[currentTheme()];
    if (next === "system") { delete document.documentElement.dataset.theme; localStorage.removeItem("pingbot-theme"); }
    else { document.documentElement.dataset.theme = next; localStorage.setItem("pingbot-theme", next); }
    render();
  }

  // ---------- routing ----------

  function route() {
    const hash = location.hash.startsWith("#/") ? location.hash.slice(1) : "/";
    const parts = hash.split("/").filter(Boolean).map(decodeURIComponent);
    return parts;
  }
  function go(path) { location.hash = "#" + path; }
  function mLink(name, suffix) { return "#/m/" + encodeURIComponent(name) + (suffix || ""); }

  window.addEventListener("hashchange", () => {
    if (location.hash === "" || location.hash.startsWith("#/")) render();
  });

  function stopPage() {
    clearInterval(state.timer);
    state.timer = null;
    state.cleanup.forEach((f) => f());
    state.cleanup = [];
  }

  // Poll a page's data while it is shown; pause while the tab is hidden.
  function poll(fn, every) {
    state.timer = setInterval(() => { if (!document.hidden) fn(); }, every);
  }

  async function render() {
    stopPage();
    if (!state.user) {
      let sess;
      try { sess = await api("GET", "api/v1/session"); } catch (e) {
        root.replaceChildren(h("div", { class: "auth" }, h("div", { class: "card" }, h("h1", {}, t("Can't reach pingbot")), h("p", { class: "muted" }, e.message))));
        return;
      }
      state.version = sess.version || "";
      if (sess.user) state.user = sess.user;
      else { root.replaceChildren(sess.setup_required ? setupView() : loginView()); focusFirst(); return; }
    }
    if (!state.info) { try { state.info = await api("GET", "api/v1/info"); } catch (e) { /* optional */ } }
    const parts = route();
    let page, nav = "monitors";
    if (parts[0] === "m" && parts[1] && parts[2] === "edit") page = formView(parts[1]);
    else if (parts[0] === "m" && parts[1]) page = detailView(parts[1]);
    else if (parts[0] === "new") page = formView(null);
    else if (parts[0] === "incidents") { page = incidentsView(); nav = "incidents"; }
    else if (parts[0] === "status-page") { page = statusPageView(); nav = "status"; }
    else if (parts[0] === "settings") { page = settingsView(); nav = "settings"; }
    else page = dashboardView();
    root.replaceChildren(shell(nav, page));
    window.scrollTo(0, 0);
  }

  function focusFirst() {
    const el = root.querySelector("input:not([type=hidden])");
    if (el) el.focus();
  }

  function shell(active, page) {
    const link = (key, href, label) => h("a", { href, "aria-current": active === key ? "page" : null }, t(label));
    const theme = currentTheme();
    return h("div", { class: "shell" },
      h("header", { class: "topbar" },
        h("div", { class: "topbar-in" },
          h("a", { class: "brand", href: "#/" }, h("img", { src: "assets/favicon.svg", alt: "", width: 22, height: 22 }), h("span", { translate: "no" }, "pingbot")),
          h("nav", { class: "nav", "aria-label": t("Main") },
            link("monitors", "#/", t("Monitors")),
            link("incidents", "#/incidents", t("Incidents")),
            link("status", "#/status-page", t("Status page")),
            link("settings", "#/settings", t("Settings"))),
          h("div", { class: "spacer" }),
          h("button", { class: "btn ghost icon", type: "button", onclick: cycleTheme, "aria-label": t(t("Theme: {t}"), { t: t("theme." + theme) }), title: t(t("Theme: {t}"), { t: t("theme." + theme) }) },
            icon(theme === "dark" ? "moon" : theme === "light" ? "sun" : "monitor")),
          langSelect(),
          h("span", { class: "who muted small truncate", translate: "no" }, state.user.username),
          h("button", { class: "btn ghost sm", type: "button", title: t(t("Sign out {u}"), { u: state.user.username }), onclick: logout }, icon("logout"), h("span", { class: "hide-sm" }, t("Sign out"))))),
      h("main", { class: "main", id: "main", tabindex: "-1" }, page));
  }

  function langSelect() {
    const sel = h("select", { class: "lang", "aria-label": t("Language"), title: t("Language"), onchange: () => setLang(sel.value) },
      Object.entries(langs).map(([code, name]) => h("option", { value: code, selected: code === lang, lang: code }, name)));
    return sel;
  }

  async function logout() {
    try { await api("POST", "api/v1/logout"); } catch (e) { /* ignore */ }
    state.user = null; state.info = null;
    render();
  }

  // ---------- auth views ----------

  function authCard(title, sub, form) {
    return h("div", { class: "auth" }, h("div", { class: "card" },
      h("img", { src: "assets/favicon.svg", alt: "", width: 32, height: 32 }),
      h("h1", {}, title), h("p", { class: "muted" }, sub), form, h("div", { class: "auth-lang" }, langSelect())));
  }

  function field(label, input, hint) {
    return h("label", { class: "field" }, label, input, hint ? h("span", { class: "hint" }, hint) : null);
  }

  function loginView() {
    const user = h("input", { name: "username", autocomplete: "username", required: true, spellcheck: "false", autocapitalize: "none" });
    const pass = h("input", { name: "password", type: "password", autocomplete: "current-password", required: true });
    const err = h("p", { class: "field error", role: "alert" });
    const btn = h("button", { class: "btn primary", type: "submit" }, t("Sign in"));
    const form = h("form", {}, field(t("Username"), user), field(t("Password"), pass), err, btn);
    form.addEventListener("submit", busy(btn, async () => {
      err.textContent = "";
      try {
        const r = await api("POST", "api/v1/login", { username: user.value, password: pass.value });
        state.user = r.user;
        render();
      } catch (e) { err.textContent = e.message; pass.select(); }
    }));
    return authCard(t("Sign in to pingbot"), t("Uptime monitoring with Telegram alerts."), form);
  }

  function setupView() {
    const token = h("input", { name: "token", autocomplete: "off", required: true, spellcheck: "false", class: "mono" });
    const user = h("input", { name: "username", autocomplete: "username", required: true, spellcheck: "false", autocapitalize: "none", value: "admin" });
    const pass = h("input", { name: "password", type: "password", autocomplete: "new-password", required: true, minlength: 10 });
    const pass2 = h("input", { name: "password2", type: "password", autocomplete: "new-password", required: true, minlength: 10 });
    const err = h("p", { class: "field error", role: "alert" });
    const btn = h("button", { class: "btn primary", type: "submit" }, t("Create admin account"));
    const form = h("form", {},
      field(t("Setup token"), token, t("Printed once in pingbot's log: docker logs pingbot | grep setup_token")),
      field(t("Username"), user), field(t("Password"), pass, t("At least 10 characters.")), field(t("Repeat password"), pass2), err, btn);
    form.addEventListener("submit", busy(btn, async () => {
      err.textContent = "";
      if (pass.value !== pass2.value) { err.textContent = t("Passwords do not match."); pass2.focus(); return; }
      try {
        const r = await api("POST", "api/v1/setup", { token: token.value, username: user.value, password: pass.value });
        state.user = r.user;
        render();
      } catch (e) { err.textContent = e.message; }
    }));
    return authCard(t("Set up pingbot"), t("Create the first account for the web interface."), form);
  }

  // ---------- dashboard ----------

  // Worst first: what needs attention is at the top.
  const STATUS_ORDER = { down: 0, degraded: 1, pending: 2, up: 3, paused: 4 };
  // What a monitor checks, in one line.
  function describe(m) {
    if (m.type === "tcp") return "TCP " + m.url;
    if (m.type === "push") return t("Push, expected every {i}", { i: prettyDur(m.interval) });
    return m.method + " " + m.url;
  }

  // Where a push monitor's job sends its heartbeat.
  function pushCard(d) {
    const tok = d.spec && d.spec.push_token;
    const base = new URL("api/push/", location.href).href;
    if (!tok) {
      return h("section", { class: "card card-pad stack" }, h("h2", {}, t("Push URL")),
        h("p", { class: "muted" }, t("The token is in config.yaml (push_token). The URL is:")),
        h("code", { class: "push-url" }, base + "<push_token>"));
    }
    const url = base + tok;
    const copy = h("button", { class: "btn sm", type: "button" }, t("Copy"));
    copy.addEventListener("click", async () => {
      try { await navigator.clipboard.writeText(url); toast(t("Copied")); } catch (e) { toast(t("Copy failed: select the URL by hand"), "error"); }
    });
    return h("section", { class: "card card-pad stack" },
      h("div", { class: "row wrap", style: "justify-content:space-between" }, h("h2", {}, t("Push URL")), copy),
      h("p", { class: "muted small" }, t("Call it from your job every {i}. Keep it secret: anyone with the URL can report for this monitor.", { i: prettyDur(d.summary.interval) })),
      h("code", { class: "push-url" }, url),
      h("p", { class: "muted small" }, t("Examples:")),
      h("pre", { class: "push-url" }, "curl -fsS " + url + "\n" +
        "# " + t("report a failure with a reason:") + "\n" +
        "curl -fsS '" + url + "?status=down&msg=backup+failed'\n" +
        "# cron: " + t("only after the job succeeds") + "\n" +
        "0 3 * * * /usr/local/bin/backup.sh && curl -fsS " + url));
  }

  function sourceChip(m) {
    if (m.source !== "config") return null;
    return m.overridden
      ? h("span", { class: "badge changed", title: t("From config.yaml, with check settings changed here.") }, t("config, changed"))
      : h("span", { class: "badge", title: t("Defined in config.yaml. Check settings can be changed here.") }, t("config"));
  }

  // One line on whether alerts reach Telegram.
  function telegramLine(tg, mutedUntil, onUnmute) {
    tg = tg || { status: "unknown" };
    let cls = "ok", text, hint = null;
    if (tg.status === "error") {
      cls = "down"; text = t("Alerts are not reaching Telegram.");
      hint = tg.code ? t("tg." + tg.code) : tg.problem || tg.error;
    } else if (tg.status === "warning") {
      cls = "degraded"; text = t("Alerts work, but bot commands are not received.");
      hint = tg.code ? t("tg." + tg.code) : tg.problem || tg.error;
    } else if (tg.status === "ok") {
      text = tg.last_sent ? t(t("Alerts go to Telegram. Last sent {t}."), { t: ago(tg.last_sent) }) : t("Telegram is connected. No alerts sent yet.");
    } else {
      cls = "idle"; text = t("Telegram: waiting for the first contact.");
    }
    const line = h("div", { class: "tg-line " + cls },
      icon(cls === "ok" ? "send" : "alert"),
      h("div", { class: "tg-text" }, h("span", {}, text), hint ? h("span", { class: "muted small", title: tg.error || "" }, hint) : null));
    if (mutedUntil) {
      const un = h("button", { class: "btn sm", type: "button" }, icon("bell"), t("Unmute"));
      un.addEventListener("click", busy(un, onUnmute));
      line.append(h("div", { class: "tg-mute" }, h("span", { class: "badge degraded" }, icon("bellOff"), t(t("Muted until {t}"), { t: fmtDateTime.format(new Date(mutedUntil)) })), un));
    }
    return line;
  }

  // The answer to "is everything fine?" in one card.
  function summaryCard(d) {
    const by = { up: [], down: [], degraded: [], paused: [], pending: [] };
    for (const m of d.targets) (by[m.status] || by.pending).push(m);
    const active = d.targets.length - by.paused.length;
    let cls, title, list = [];
    if (!d.targets.length) {
      cls = "idle"; title = t("No monitors yet");
    } else if (by.down.length) {
      cls = "down"; title = tn("n_down", by.down.length);
      list = by.down.concat(by.degraded);
    } else if (by.degraded.length) {
      cls = "degraded"; title = tn("n_attention", by.degraded.length);
      list = by.degraded;
    } else if (by.pending.length && !by.up.length) {
      cls = "idle"; title = t("Waiting for the first checks…");
    } else if (!active) {
      cls = "idle"; title = t("All monitors are paused");
    } else {
      cls = "ok"; title = active === 1 ? t("The monitor is up") : tn("all_up", active);
    }
    const extra = [];
    if (by.paused.length && active) extra.push(t("{n} paused", { n: by.paused.length }));
    if (by.pending.length && (by.up.length || by.down.length)) extra.push(t("{n} waiting for a check", { n: by.pending.length }));
    const tgBroken = d.telegram && d.telegram.status === "error";
    return h("section", { class: "card summary " + cls + (tgBroken ? " tg-broken" : "") },
      h("div", { class: "summary-head" },
        h("span", { class: "summary-icon" }, icon(cls === "ok" ? "check" : cls === "idle" ? "clock" : "alert")),
        h("div", {}, h("h2", {}, title), extra.length ? h("p", { class: "muted small" }, extra.join(" · ")) : null)),
      list.length ? h("ul", { class: "summary-list" }, list.map((m) => h("li", {},
        h("a", { href: mLink(m.name) }, h("span", { class: "dot " + m.status }), h("strong", { class: "truncate" }, m.name)),
        h("span", { class: "muted small truncate" }, [m.since ? t("{status} for {dur}", { status: statusLabel(m), dur: dur((Date.now() - new Date(m.since)) / 1000) }) : statusLabel(m), m.reason || m.last_error].filter(Boolean).join(" · "))))) : null,
      telegramLine(d.telegram, d.muted_until, async () => { await api("DELETE", "api/v1/mute"); toast(t("Alerts unmuted")); d.reload(); }));
  }

  function dashboardView() {
    const page = h("div", { class: "stack" });
    const view = { filter: "all", q: "", data: null };
    const listBox = h("div");
    const head = h("div");
    const summary = h("div");
    const search = h("input", { type: "search", placeholder: t("Search monitors…"), "aria-label": t("Search monitors"), autocomplete: "off",
      oninput: () => { view.q = search.value.trim().toLowerCase(); drawList(); } });
    const seg = h("div", { class: "seg", role: "group", "aria-label": t("Filter by status") });

    page.append(head, summary, h("section", { class: "card", "aria-label": t("Monitors") }, h("div", { class: "toolbar" }, search, seg), listBox));

    function drawHead() {
      const d = view.data;
      const actions = h("div", { class: "row wrap" });
      if (!(d && d.muted_until)) actions.append(h("button", { class: "btn", type: "button", onclick: () => muteDialog(load) }, icon("bellOff"), t("Mute alerts")));
      actions.append(h("a", { class: "btn primary", href: "#/new" }, icon("plus"), t("New monitor")));
      const n = d ? d.targets.length : 0;
      head.replaceChildren(h("div", { class: "page-head" },
        h("div", {}, h("h1", {}, t("Monitors")), h("p", { class: "sub" }, d ? t("{monitors} on {host}", { monitors: tn("n_monitors", n), host: d.host }) : t("Loading…"))),
        actions));
    }

    // Filters show counts; empty ones stay visible but are disabled.
    function drawFilters() {
      const c = { all: view.data.targets.length, down: 0, degraded: 0, up: 0, paused: 0 };
      for (const m of view.data.targets) if (c[m.status] !== undefined) c[m.status]++;
      if (view.filter !== "all" && !c[view.filter]) view.filter = "all";
      seg.replaceChildren(...["all", "down", "degraded", "up", "paused"].map((f) => h("button", {
        type: "button", "aria-pressed": f === view.filter ? "true" : "false", disabled: f !== "all" && !c[f],
        onclick: () => { view.filter = f; drawFilters(); drawList(); },
      }, t(f === "all" ? t("All") : STATUS_LABEL[f]), h("span", { class: "count" }, c[f]))));
    }

    function drawList() {
      const d = view.data;
      if (!d) return;
      let list = d.targets.slice().sort((a, b) => (STATUS_ORDER[a.status] ?? 2) - (STATUS_ORDER[b.status] ?? 2));
      if (view.filter !== "all") list = list.filter((m) => m.status === view.filter);
      if (view.q) list = list.filter((m) => m.name.toLowerCase().includes(view.q) || m.url.toLowerCase().includes(view.q));
      if (!d.targets.length) {
        listBox.replaceChildren(h("div", { class: "empty" }, h("h3", {}, t("No monitors yet")),
          h("p", {}, t("Add one here, or list targets in config.yaml.")), h("p", { style: "margin-top:14px" }, h("a", { class: "btn primary", href: "#/new" }, icon("plus"), t("New monitor")))));
        return;
      }
      if (!list.length) { listBox.replaceChildren(h("div", { class: "empty" }, t("No monitors match."))); return; }
      listBox.replaceChildren(
        h("div", { class: "mon mon-head", "aria-hidden": "true" },
          h("span", {}, t("Monitor")), h("span", { class: "bars-cell" }, t("Last 24 hours")), h("span", { class: "right" }, t("Uptime")), h("span", { class: "right lat" }, t("Response"))),
        h("ul", { class: "mon-list" }, list.map((m) => {
          const bad = m.status === "down" || m.status === "degraded";
          return h("li", {}, h("a", { class: "mon" + (bad ? " " + m.status : ""), href: mLink(m.name) },
            h("div", { class: "mon-main" },
              h("div", { class: "name" }, badge(m), h("span", { class: "truncate" }, m.name), sourceChip(m),
                m.flapping ? h("span", { class: "badge degraded", title: t("State changes often; alerts are held until it is stable.") }, t("flapping")) : null),
              bad && (m.reason || m.last_error)
                ? h("div", { class: "why truncate" }, m.reason || m.last_error)
                : h("div", { class: "url truncate" }, describe(m))),
            h("div", { class: "bars-cell" }, bars(m.bars, { label: t("Last 24 hours") })),
            h("div", { class: "right" }, h("div", {}, pct(m.uptime["24h"]))),
            h("div", { class: "right lat" }, h("div", {}, m.status === "down" || m.paused || m.last_error ? "—" : ms(m.latency_ms)), h("div", { class: "muted small" }, ago(m.last_check)))));
        })));
    }

    async function load() {
      try {
        view.data = await api("GET", "api/v1/overview");
        view.data.reload = load;
        drawHead(); summary.replaceChildren(summaryCard(view.data)); drawFilters(); drawList();
      } catch (e) {
        if (!view.data) listBox.replaceChildren(h("div", { class: "empty" }, e.message));
      }
    }
    drawHead();
    listBox.append(h("div", { class: "empty" }, t("Loading…")));
    load();
    poll(load, 15000);
    return page;
  }

  function muteDialog(after) {
    const custom = h("input", { placeholder: t("e.g. 2h30m"), "aria-label": t("Custom duration"), spellcheck: "false" });
    const err = h("p", { class: "field error", role: "alert" });
    const doMute = async (d) => {
      try {
        const r = await api("POST", "api/v1/mute", { duration: d });
        toast(t(t("Alerts muted until {t}"), { t: fmtDateTime.format(new Date(r.muted_until)) }));
        dlg.close(); after();
      } catch (e) { err.textContent = e.message; }
    };
    const quick = ["30m", "1h", "4h", "24h"].map((d) => h("button", { class: "btn", type: "button", onclick: () => doMute(d) }, d));
    const dlg = h("dialog", { "aria-labelledby": "mute-title" },
      h("div", { class: "dlg-body" }, h("h2", { id: "mute-title" }, t("Mute alerts")),
        h("p", { class: "muted" }, t("Telegram alerts pause for all monitors. Checks keep running; a summary is sent when the mute ends. Up to 7 days.")),
        h("div", { class: "row wrap" }, quick), h("div", { class: "row" }, custom, h("button", { class: "btn primary", type: "button", onclick: () => doMute(custom.value.trim()) }, t("Mute"))), err),
      h("div", { class: "dlg-actions" }, h("button", { class: "btn", type: "button", onclick: () => dlg.close() }, t("Cancel"))));
    dlg.addEventListener("close", () => dlg.remove());
    document.body.append(dlg);
    dlg.showModal();
  }

  // ---------- detail ----------

  function detailView(name) {
    const page = h("div", { class: "stack" }, h("div", { class: "empty" }, t("Loading…")));
    const view = { range: "24h", data: null, history: null };
    const chartBox = h("div", { class: "chart" });

    async function load() {
      try {
        view.data = await api("GET", "api/v1/targets/" + encodeURIComponent(name));
        draw();
      } catch (e) {
        if (e.status === 404) page.replaceChildren(h("div", { class: "card empty" }, h("h3", {}, t("Monitor not found")), h("p", {}, h("a", { href: "#/" }, t("Back to monitors")))));
        else if (!view.data) page.replaceChildren(h("div", { class: "card empty" }, e.message));
      }
      loadHistory();
    }
    async function loadHistory() {
      try {
        view.history = await api("GET", "api/v1/targets/" + encodeURIComponent(name) + "/history?range=" + view.range);
        drawChart();
      } catch (e) { /* keep old chart */ }
    }

    function draw() {
      const d = view.data, m = d.summary;
      const ui = m.source === "ui";
      const actions = h("div", { class: "row wrap" });
      const checkBtn = h("button", { class: "btn", type: "button" }, icon("refresh"), t("Check now"));
      checkBtn.addEventListener("click", busy(checkBtn, async () => {
        const r = await api("POST", "api/v1/targets/" + encodeURIComponent(m.name) + "/check");
        toast(r.result === "fail" ? t("Failed: {e}", { e: r.error || t("status {c}", { c: r.status_code }) })
          : t(r.result === "slow" ? "Slow: {ms}" : "OK: {ms}", { ms: ms(r.latency_ms) }) + (r.status_code ? " · " + r.status_code : ""), r.result === "fail" ? "error" : "");
      }));
      const pauseBtn = h("button", { class: "btn", type: "button" }, icon(m.paused ? "play" : "pause"), m.paused ? t("Resume") : t("Pause"));
      pauseBtn.addEventListener("click", busy(pauseBtn, async () => {
        await api("POST", "api/v1/targets/" + encodeURIComponent(m.name) + "/pause", { paused: !m.paused });
        toast(m.paused ? t("Checks resumed") : t("Checks paused"));
        load();
      }));
      actions.append(checkBtn, pauseBtn);
      if (!ui) actions.append(h("a", { class: "btn", href: mLink(m.name, "/edit") }, icon("edit"), t("Edit")));
      if (ui) {
        actions.append(h("a", { class: "btn", href: mLink(m.name, "/edit") }, icon("edit"), t("Edit")));
        const del = h("button", { class: "btn danger", type: "button" }, icon("trash"), t("Delete"));
        del.addEventListener("click", busy(del, async () => {
          if (!(await confirmDialog(t("Delete {name}?", { name: m.name }), t("The monitor, its check history and incidents are removed. This cannot be undone."), t("Delete"), true))) return;
          await api("DELETE", "api/v1/targets/" + encodeURIComponent(m.name));
          toast("Monitor deleted");
          go("/");
        }));
        actions.append(del);
      }

      const notices = [];
      if (m.status === "down" || m.status === "degraded") {
        notices.push(h("div", { class: "alert " + m.status, role: "status" },
          h("div", {}, h("strong", {}, m.since ? t("{status} for {dur}", { status: statusLabel(m), dur: dur((Date.now() - new Date(m.since)) / 1000) }) : statusLabel(m)),
            m.reason ? h("p", {}, m.reason) : null, m.last_error && m.last_error !== m.reason ? h("p", { class: "small" }, m.last_error) : null)));
      }
      if (m.flapping) notices.push(h("div", { class: "alert degraded" }, t("Flapping: the state changes often, so alerts for this monitor are paused until it is stable.")));
      if (!ui) notices.push(h("div", { class: "alert info" }, t(m.overridden
        ? "This monitor comes from config.yaml. Its check settings were changed here and are stored in the database; URL and name stay in the file."
        : "This monitor comes from config.yaml. URL and name are edited in the file; check and alert settings can be changed here with Edit.")));

      const stat = (label, value, sub) => h("div", { class: "card card-pad stat" }, h("div", { class: "label" }, label), h("div", { class: "value" }, value), sub ? h("div", { class: "muted small" }, sub) : null);
      const seg = h("div", { class: "seg", role: "group", "aria-label": t("Time range") },
        ["1h", "6h", "24h", "7d", "30d"].map((r) => h("button", { type: "button", "aria-pressed": r === view.range ? "true" : "false",
          onclick: (ev) => { view.range = r; seg.querySelectorAll("button").forEach((b) => b.setAttribute("aria-pressed", b === ev.currentTarget)); loadHistory(); } }, r)));

      page.replaceChildren(
        h("div", {}, h("a", { class: "btn ghost sm", href: "#/" }, icon("back"), t("Monitors"))),
        h("div", { class: "page-head" },
          h("div", { style: "min-width:0" },
            h("div", { class: "detail-title" }, h("h1", { class: "truncate" }, m.name), badge(m), sourceChip(m)),
            h("p", { class: "sub mono truncate" }, describe(m)),
            h("p", { class: "sub small" }, [m.type === "push" ? null : t("Checked every {i}", { i: prettyDur(m.interval) }), m.last_check ? t("last check {t}", { t: ago(m.last_check) }) : null,
              m.max_latency_ms ? t("slow above {ms}", { ms: ms(m.max_latency_ms) }) : null].filter(Boolean).join(" · "))),
          actions),
        ...notices,
        m.type === "push" ? pushCard(d) : "", // native replaceChildren would print null
        h("div", { class: "grid cols-4" },
          stat(t("Uptime 24h"), pct(m.uptime["24h"])), stat(t("Uptime 7 days"), pct(m.uptime["7d"])),
          stat(t("Uptime 30 days"), pct(m.uptime["30d"])), m.type === "push" ? stat(t("Last push"), m.last_check ? ago(m.last_check) : "—") : stat(t("Avg response 24h"), ms(m.avg_latency_24h), m.status_code ? t("last status {c}", { c: m.status_code }) : null)),
        m.type === "push" ? "" : h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Response time")), seg), h("div", { class: "card-pad" }, chartBox)),
        h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Last 24 hours")), h("span", { class: "muted small" }, t("One bar = 30 minutes"))),
          h("div", { class: "card-pad" }, bars(m.bars, { tall: true, label: t("Last 24 hours, 30 minute slots") }), h("div", { class: "bars-legend" }, h("span", {}, t("24h ago")), h("span", {}, t("now"))))),
        h("div", { class: "grid cols-2" }, incidentsCard(d.incidents), checksCard(d.checks)));
      drawChart();
    }

    function incidentsCard(list) {
      return h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Incidents, 30 days"))),
        list.length ? h("div", { class: "table-wrap" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, t("Type")), h("th", {}, t("Started")), h("th", {}, t("Duration")))),
          h("tbody", {}, list.slice(0, 20).map((i) => h("tr", {},
            h("td", {}, h("span", { class: "badge " + i.kind }, i.kind === "down" ? t("Down") : t("Degraded"))),
            h("td", {}, fmtDateTime.format(new Date(i.started_at)), i.reason ? h("div", { class: "muted small" }, i.reason) : null),
            h("td", { class: "num" }, dur(i.seconds), i.ended_at ? null : h("div", { class: "small", style: "color:var(--down)" }, t("ongoing"))))))))
          : h("div", { class: "empty" }, t("No incidents in the last 30 days.")));
    }

    function checksCard(list) {
      const res = ["ok", "slow", "fail"];
      return h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Recent checks"))),
        list.length ? h("div", { class: "table-wrap" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, t("Time")), h("th", {}, t("Result")), h("th", {}, t("Code")), h("th", {}, t("Latency")))),
          h("tbody", {}, list.slice(0, 20).map((c) => h("tr", {},
            h("td", { class: "num" }, fmtTime.format(new Date(c.at))),
            h("td", {}, h("span", { class: "badge " + (c.result === 2 ? "down" : c.result === 1 ? "degraded" : "up") }, t(res[c.result] || "?")),
              c.error ? h("div", { class: "muted small", style: "overflow-wrap:anywhere" }, c.error) : null),
            h("td", { class: "num" }, c.code || "—"),
            h("td", { class: "num" }, c.result === 2 ? "—" : ms(c.latency_ms)))))))
          : h("div", { class: "empty" }, t("No checks recorded yet.")));
    }

    function drawChart() {
      if (!view.history || !view.data) return;
      drawLatencyChart(chartBox, view.history, view.data.summary.max_latency_ms);
    }

    const onResize = debounce(drawChart, 150);
    window.addEventListener("resize", onResize);
    state.cleanup.push(() => window.removeEventListener("resize", onResize));
    load();
    poll(load, 20000);
    return page;
  }

  function debounce(fn, wait) {
    let t;
    return () => { clearTimeout(t); t = setTimeout(fn, wait); };
  }

  function niceMax(v) {
    if (v <= 0) return 100;
    const p = Math.pow(10, Math.floor(Math.log10(v)));
    for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p;
    return 10 * p;
  }

  function drawLatencyChart(box, hist, limit) {
    const W = Math.max(300, box.clientWidth || 600), H = 220, L = 52, R = 8, T = 10, B = 24;
    const pts = hist.buckets;
    const withData = pts.filter((b) => b.n > b.fail);
    if (!pts.length || !pts.some((b) => b.n)) {
      box.replaceChildren(h("div", { class: "empty" }, t("No checks in this range yet.")));
      return;
    }
    let max = 0;
    for (const b of withData) max = Math.max(max, b.avg_ms);
    if (limit) max = Math.max(max, limit);
    max = niceMax(max * 1.1);
    const step = (W - L - R) / pts.length;
    const x = (i) => L + i * step + step / 2;
    const y = (v) => T + (H - T - B) * (1 - v / max);

    const svg = s("svg", { viewBox: "0 0 " + W + " " + H, width: W, height: H, role: "img", "aria-label": t("Average response time, {r}", { r: hist.range }) });
    for (let i = 0; i <= 4; i++) {
      const v = (max / 4) * i, yy = y(v);
      svg.append(s("line", { class: "grid-line", x1: L, x2: W - R, y1: yy, y2: yy }),
        s("text", { class: "axis", x: L - 8, y: yy + 4, "text-anchor": "end" }, v >= 1000 ? (v / 1000).toFixed(v % 1000 ? 1 : 0) + "s" : Math.round(v) + "ms"));
    }
    pts.forEach((b, i) => {
      if (b.fail) svg.append(s("rect", { class: "fail", x: L + i * step, y: T, width: Math.max(1, step), height: H - T - B, opacity: Math.max(0.35, b.fail / b.n) }));
    });
    if (limit) svg.append(s("line", { class: "limit", x1: L, x2: W - R, y1: y(limit), y2: y(limit) }));

    // Line with gaps where there is no data.
    let d = "", area = "", seg = [];
    const dots = [];
    const flush = () => {
      if (seg.length === 1) dots.push(seg[0]); // a lone point has no line to draw
      if (seg.length) {
        d += seg.map((p, k) => (k ? "L" : "M") + p[0].toFixed(1) + " " + p[1].toFixed(1)).join("");
        area += "M" + seg[0][0].toFixed(1) + " " + y(0) + seg.map((p) => "L" + p[0].toFixed(1) + " " + p[1].toFixed(1)).join("") + "L" + seg[seg.length - 1][0].toFixed(1) + " " + y(0) + "Z";
      }
      seg = [];
    };
    pts.forEach((b, i) => { if (b.n > b.fail) seg.push([x(i), y(b.avg_ms)]); else flush(); });
    flush();
    svg.append(s("path", { class: "area", d: area }), s("path", { class: "line", d }));
    for (const p of dots) svg.append(s("circle", { cx: p[0], cy: p[1], r: 3, fill: "var(--up)" }));

    const longRange = hist.step_s >= 3600;
    const fmt = longRange ? fmtDay : fmtTime;
    const ticks = Math.min(6, pts.length);
    for (let k = 0; k < ticks; k++) {
      const i = Math.round((k * (pts.length - 1)) / Math.max(1, ticks - 1));
      svg.append(s("text", { class: "axis", x: x(i), y: H - 6, "text-anchor": k === 0 ? "start" : k === ticks - 1 ? "end" : "middle" }, fmt.format(new Date(pts[i].t))));
    }

    const cursor = s("line", { class: "cursor", y1: T, y2: H - B, visibility: "hidden" });
    svg.append(cursor);
    const tip = h("div", { class: "tip", hidden: true });
    svg.addEventListener("pointermove", (ev) => {
      const rect = svg.getBoundingClientRect();
      const px = ((ev.clientX - rect.left) / rect.width) * W;
      const i = Math.min(pts.length - 1, Math.max(0, Math.floor((px - L) / step)));
      const b = pts[i];
      cursor.setAttribute("x1", x(i)); cursor.setAttribute("x2", x(i)); cursor.setAttribute("visibility", "visible");
      const when = (longRange ? fmtDateTime : fmtTime).format(new Date(b.t));
      tip.replaceChildren(h("div", { class: "muted" }, when),
        b.n ? h("div", {}, (b.n > b.fail ? t("avg {a} · max {m}", { a: ms(b.avg_ms), m: ms(b.max_ms) }) : t("all failed"))) : h("div", {}, t("no data")),
        b.fail ? h("div", { style: "color:var(--down)" }, t("{f} of {n} failed", { f: b.fail, n: b.n })) : null);
      tip.hidden = false;
      const left = (x(i) / W) * rect.width;
      tip.style.left = Math.min(rect.width - 170, Math.max(0, left + 10)) + "px";
      tip.style.top = "8px";
    });
    svg.addEventListener("pointerleave", () => { cursor.setAttribute("visibility", "hidden"); tip.hidden = true; });
    box.replaceChildren(svg, tip);
  }

  // ---------- create / edit ----------

  const METHODS = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"];

  function formView(name) {
    const page = h("div", { class: "stack" }, h("div", { class: "empty" }, t("Loading…")));
    const editing = !!name;
    (async () => {
      let spec = { name: "", url: "https://", method: "GET", expect_status: [200], headers: {}, body: "" };
      if (editing) {
        try {
          const d = await api("GET", "api/v1/targets/" + encodeURIComponent(name));
          if (d.summary.source !== "ui") { page.replaceChildren(overrideForm(d)); focusFirst(); return; }
          spec = d.spec;
        } catch (e) { page.replaceChildren(h("div", { class: "card empty" }, e.message)); return; }
      }
      page.replaceChildren(buildForm(spec, editing ? name : null));
      focusFirst();
    })();
    return page;
  }

  function buildForm(spec, originalName) {
    const def = (state.info && state.info.defaults) || {};
    const lim = (state.info && state.info.limits) || {};
    const durStr = (v) => (v ? String(v).replace(/(\d)m0s$/, "$1m").replace(/(\d)h0m$/, "$1h") : "");
    const f = {
      name: h("input", { value: spec.name, required: true, maxlength: 100, autocomplete: "off", placeholder: "api-health" }),
      url: h("input", { value: spec.url, required: true, type: "url", inputmode: "url", autocomplete: "off", spellcheck: "false", placeholder: "https://example.com/health" }),
      method: h("select", {}, METHODS.map((m) => h("option", { value: m, selected: m === (spec.method || "GET") }, m))),
      expect: h("input", { value: (spec.expect_status || [200]).join(", "), inputmode: "numeric", placeholder: "200", autocomplete: "off" }),
      interval: h("input", { value: durStr(spec.interval), placeholder: def.interval || "30s", autocomplete: "off", spellcheck: "false" }),
      timeout: h("input", { value: durStr(spec.timeout), placeholder: def.timeout || "5s", autocomplete: "off", spellcheck: "false" }),
      latency: h("input", { value: spec.max_latency_ms || "", type: "number", min: 0, inputmode: "numeric", placeholder: t("off") }),
      fail: h("input", { value: spec.fail_threshold || "", type: "number", min: 1, inputmode: "numeric", placeholder: String(def.fail_threshold || 3) }),
      ok: h("input", { value: spec.ok_threshold || "", type: "number", min: 1, inputmode: "numeric", placeholder: String(def.ok_threshold || 2) }),
      follow: h("select", {},
        h("option", { value: "", selected: spec.follow_redirects === null || spec.follow_redirects === undefined }, t("Automatic")),
        h("option", { value: "true", selected: spec.follow_redirects === true }, t("Follow")),
        h("option", { value: "false", selected: spec.follow_redirects === false }, t("Don't follow"))),
      ssl: h("input", { value: spec.ssl_warn_days === null || spec.ssl_warn_days === undefined ? "" : spec.ssl_warn_days, type: "number", min: 0, inputmode: "numeric", placeholder: def.ssl_warn_days === 0 ? t("off") : String(def.ssl_warn_days ?? 14) }),
      remind: h("input", { value: durStr(spec.remind_every), placeholder: def.remind_every ? durStr(def.remind_every) : "6h", autocomplete: "off", spellcheck: "false" }),
      body: h("textarea", { spellcheck: "false", placeholder: '{"ping": true}' }, spec.body || ""),
      keyword: h("input", { value: spec.keyword || "", maxlength: 1000, autocomplete: "off", spellcheck: "false", placeholder: t("e.g. All systems operational") }),
      keywordAbsent: h("input", { type: "checkbox", checked: !!spec.keyword_absent }),
      jsonPath: h("input", { value: spec.json_path || "", maxlength: 200, autocomplete: "off", spellcheck: "false", placeholder: "status" }),
      jsonValue: h("input", { value: spec.json_value || "", maxlength: 1000, autocomplete: "off", spellcheck: "false", placeholder: "ok" }),
    };
    // Monitor kinds as the form shows them; keyword and json are http checks.
    const KINDS = [["http", "HTTP(S)"], ["keyword", "HTTP(S) + keyword"], ["json", "HTTP(S) + JSON value"], ["tcp", "TCP port"], ["push", "Push"]];
    const startKind = spec.type === "tcp" ? "tcp" : spec.type === "push" ? "push" : spec.json_path ? "json" : spec.keyword ? "keyword" : "http";
    f.kind = h("select", {}, KINDS.map(([v, label]) => h("option", { value: v, selected: v === startKind }, t(label))));
    // When editing, the loaded values follow redirects explicitly; keep them.
    const headerRows = h("div", { class: "stack", style: "gap:8px" });
    const addHeader = (k, v) => {
      const key = h("input", { value: k || "", placeholder: "Authorization", "aria-label": t("Header name"), autocomplete: "off", spellcheck: "false" });
      const val = h("input", { value: v || "", placeholder: "Bearer …", "aria-label": t("Header value"), autocomplete: "off", spellcheck: "false" });
      const row = h("div", { class: "kv" }, key, val, h("button", { class: "btn ghost icon", type: "button", "aria-label": t("Remove header"), onclick: () => row.remove() }, icon("trash")));
      headerRows.append(row);
    };
    Object.entries(spec.headers || {}).forEach(([k, v]) => addHeader(k, v));

    const bodyField = field(t("Request body"), f.body, t("Sent as is. Set Content-Type in headers."));
    const kindHint = h("p", { class: "muted small" });
    const methodField = field(t("Method"), f.method);
    const urlField = field("URL", f.url, t("http or https. Test it before saving."));
    const urlHint = urlField.querySelector(".hint");
    const headersField = h("div", { class: "field" }, h("span", { class: "field-label" }, t("Headers")), headerRows,
      h("div", {}, h("button", { class: "btn sm", type: "button", onclick: () => addHeader() }, icon("plus"), t("Add header"))));
    const keywordBox = h("div", { class: "stack" },
      field(t("Keyword"), f.keyword, t("Case-sensitive. The first 1 MB of the response is searched.")),
      h("label", { class: "check" }, f.keywordAbsent, t("Alert when the keyword is found (it must be absent)")));
    const jsonBox = h("div", { class: "form-grid" },
      field(t("JSON path"), f.jsonPath, t("Dots between keys, numbers for array items: data.items.0.state")),
      field(t("Expected value"), f.jsonValue, t("Compared as text: ok, true, 200. Empty = the path only has to exist.")));
    const pushNote = h("div", { class: "alert info" }, t("pingbot gives this monitor a secret URL. Your job calls it every interval; when calls stop, you get an alert. The URL is shown after saving."));
    const kindOf = () => f.kind.value;
    const isHTTP = () => ["http", "keyword", "json"].includes(kindOf());
    const sync = () => {
      const k = kindOf();
      methodField.hidden = headersField.hidden = !isHTTP();
      bodyField.hidden = !isHTTP() || (["GET", "HEAD", "OPTIONS"].includes(f.method.value) && !f.body.value);
      urlField.hidden = k === "push";
      pushNote.hidden = k !== "push";
      keywordBox.hidden = k !== "keyword";
      jsonBox.hidden = k !== "json";
      httpAdvanced.hidden = !isHTTP();
      sslField.hidden = !isHTTP();
      latencyField.hidden = k === "push";
      testBtn.hidden = k === "push";
      f.url.type = k === "tcp" ? "text" : "url";
      f.url.placeholder = k === "tcp" ? "db.example.com:5432" : "https://example.com/health";
      if (k === "tcp" && /^https?:\/\/$/.test(f.url.value)) f.url.value = "";
      if (k !== "tcp" && !f.url.value) f.url.value = "https://";
      urlField.firstChild.textContent = k === "tcp" ? t("Address") : "URL";
      urlHint.textContent = k === "tcp" ? t("Host and port, like db.example.com:5432.") : t("http or https. Test it before saving.");
      intervalLabel.firstChild.textContent = k === "push" ? t("Expect a push every") : t("Check every");
      kindHint.textContent = t({
        http: "Requests the URL and checks the status code.",
        keyword: "Requests the URL and looks for a text in the response.",
        json: "Requests the URL and compares a value in the JSON response.",
        tcp: "Opens a TCP connection: databases, mail, SSH, any port.",
        push: "Your job or cron calls pingbot; silence means trouble.",
      }[k]);
    };
    f.method.addEventListener("change", sync);
    f.kind.addEventListener("change", sync);

    const err = h("div", { role: "alert" });
    const testOut = h("div", { role: "status" });

    function collect() {
      const headers = {};
      headerRows.querySelectorAll(".kv").forEach((row) => {
        const [k, v] = row.querySelectorAll("input");
        if (k.value.trim()) headers[k.value.trim()] = v.value;
      });
      const codes = f.expect.value.split(/[\s,]+/).filter(Boolean).map(Number);
      if (codes.some((c) => !Number.isInteger(c))) throw new Error(t("Expected status: numbers separated by commas."));
      const num = (el) => (el.value === "" ? 0 : Number(el.value));
      const k = kindOf();
      const out = {
        name: f.name.value.trim(), url: f.url.value.trim(), method: f.method.value, expect_status: codes,
        type: k === "tcp" || k === "push" ? k : "http",
        keyword: k === "keyword" ? f.keyword.value : "", keyword_absent: k === "keyword" && f.keywordAbsent.checked,
        json_path: k === "json" ? f.jsonPath.value.trim() : "", json_value: k === "json" ? f.jsonValue.value : "",
        push_token: k === "push" ? spec.push_token || "" : "",
        interval: f.interval.value.trim(), timeout: f.timeout.value.trim(),
        max_latency_ms: num(f.latency), fail_threshold: num(f.fail), ok_threshold: num(f.ok),
        follow_redirects: f.follow.value === "" ? null : f.follow.value === "true",
        ssl_warn_days: f.ssl.value === "" ? null : Number(f.ssl.value),
        headers, body: f.body.value,
      };
      if (f.remind.value.trim()) out.remind_every = f.remind.value.trim();
      if (!isHTTP()) {
        Object.assign(out, { headers: {}, body: "", method: "GET", expect_status: [], follow_redirects: null, ssl_warn_days: null });
        if (k === "push") out.url = "";
      }
      return out;
    }

    const testBtn = h("button", { class: "btn", type: "button" }, icon("refresh"), t("Test"));
    testBtn.addEventListener("click", busy(testBtn, async () => {
      err.replaceChildren(); testOut.replaceChildren(h("span", { class: "muted" }, t("Checking…")));
      try {
        const r = await api("POST", "api/v1/test", collect());
        const cls = r.result === "fail" ? "down" : r.result === "slow" ? "degraded" : "ok";
        testOut.replaceChildren(h("div", { class: "alert " + cls },
          h("div", {}, h("strong", {}, r.result === "fail" ? t("Check failed") : r.result === "slow" ? t("Works, but slow") : t("Works")),
            h("p", { class: "small" }, [r.status_code ? "HTTP " + r.status_code : null, r.result !== "fail" ? r.latency_ms + " ms" : null].filter(Boolean).join(" · ")),
            r.error ? h("p", { class: "small" }, r.error) : null)));
      } catch (e) { testOut.replaceChildren(); err.replaceChildren(h("div", { class: "alert down" }, e.message)); }
    }));

    const saveBtn = h("button", { class: "btn primary", type: "submit" }, originalName ? t("Save changes") : t("Create monitor"));
    const httpAdvanced = h("fieldset", {}, h("legend", {}, t("Request")),
      h("div", { class: "form-grid" },
        field(t("Expected status"), f.expect, t("Comma separated, e.g. 200, 204.")),
        field(t("Follow redirects"), f.follow, t("Automatic: follow unless a 3xx is expected."))));
    const intervalLabel = field(t("Check every"), f.interval, t("Like 30s, 2m. At least {min}.", { min: lim.min_interval || "5s" }));
    const latencyField = field(t("Slow above, ms"), f.latency, t("Marked slow when the response takes longer. Empty = off."));
    const sslField = field(t("Warn before cert expiry, days"), f.ssl, t("https only. 0 = off."));
    // Only name and URL are needed; the rest has defaults and stays folded
    // unless this monitor already changes something there.
    const custom = spec.interval || spec.timeout || spec.max_latency_ms || spec.fail_threshold || spec.ok_threshold || spec.remind_every ||
      (spec.follow_redirects !== null && spec.follow_redirects !== undefined) || (spec.ssl_warn_days !== null && spec.ssl_warn_days !== undefined) ||
      (spec.expect_status && spec.expect_status.join(",") !== "200");
    const advanced = h("details", { class: "card advanced", open: !!custom },
      h("summary", {}, icon("chevron"), h("div", {}, h("span", { class: "summary-title" }, t("Advanced settings")),
        h("span", { class: "muted small" }, t("Expected status, redirects, check interval, alert thresholds. Empty fields use the defaults.")))),
      h("div", { class: "card-pad stack" },
        httpAdvanced,
        h("fieldset", {}, h("legend", {}, t("Checks")),
          h("div", { class: "form-grid" },
            intervalLabel,
            field(t("Timeout"), f.timeout, t("Up to {max}.", { max: (lim.max_timeout || "1m0s").replace("1m0s", "60s") })),
            latencyField,
            sslField)),
        h("fieldset", {}, h("legend", {}, t("Alerts")),
          h("div", { class: "form-grid" },
            field(t("Alert after failed checks"), f.fail, t("In a row. Filters out one-off blips.")),
            field(t("Recovered after good checks"), f.ok, t("In a row.")),
            field(t("Remind while down"), f.remind, t("Repeat the alert, e.g. 6h. 0s = off."))))));
    const form = h("form", { class: "stack", novalidate: true },
      h("div", { class: "page-head" },
        h("div", {}, h("h1", {}, originalName ? t("Edit {name}", { name: originalName }) : t("New monitor")),
          h("p", { class: "sub" }, t("pingbot requests the URL on a schedule and sends a Telegram alert when it stops answering.")))),
      h("section", { class: "card card-pad stack" },
        h("div", { class: "form-grid" }, h("div", {}, field(t("Monitor type"), f.kind), kindHint), field(t("Name"), f.name, t("Shown in alerts and on the dashboard."))),
        h("div", { class: "req-line" }, methodField, urlField),
        pushNote, keywordBox, jsonBox, headersField, bodyField),
      advanced,
      err, testOut,
      h("div", { class: "form-actions" },
        h("a", { class: "btn", href: originalName ? mLink(originalName) : "#/" }, t("Cancel")), testBtn, saveBtn));

    form.addEventListener("submit", busy(saveBtn, async () => {
      err.replaceChildren();
      let spec;
      try { spec = collect(); } catch (e) { err.replaceChildren(h("div", { class: "alert down" }, e.message)); return; }
      try {
        const r = originalName
          ? await api("PUT", "api/v1/targets/" + encodeURIComponent(originalName), spec)
          : await api("POST", "api/v1/targets", spec);
        toast(originalName ? t("Changes saved") : t("Monitor created"));
        go("/m/" + encodeURIComponent(r.name));
      } catch (e) {
        err.replaceChildren(h("div", { class: "alert down" }, e.message));
        err.scrollIntoView({ block: "center", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
      }
    }));
    sync();
    return form;
  }

  // Check and alert settings of a config.yaml monitor, stored in the database
  // on top of the file. Empty fields keep the config value.
  function overrideForm(d) {
    const m = d.summary, base = d.base || {}, o = d.override || {};
    const name = m.name;
    const durStr = (v) => (v ? prettyDur(v) : "");
    const fromCfg = (v) => t("config.yaml: {v}", { v: v });
    const offOr = (v) => (v ? String(v) : t("off"));
    const f = {
      interval: h("input", { value: durStr(o.interval), placeholder: durStr(base.interval), autocomplete: "off", spellcheck: "false" }),
      timeout: h("input", { value: durStr(o.timeout), placeholder: durStr(base.timeout), autocomplete: "off", spellcheck: "false" }),
      latency: h("input", { value: o.max_latency_ms ?? "", type: "number", min: 0, inputmode: "numeric", placeholder: offOr(base.max_latency_ms) }),
      ssl: h("input", { value: o.ssl_warn_days ?? "", type: "number", min: 0, inputmode: "numeric", placeholder: offOr(base.ssl_warn_days) }),
      fail: h("input", { value: o.fail_threshold ?? "", type: "number", min: 1, inputmode: "numeric", placeholder: String(base.fail_threshold || "") }),
      ok: h("input", { value: o.ok_threshold ?? "", type: "number", min: 1, inputmode: "numeric", placeholder: String(base.ok_threshold || "") }),
      remind: h("input", { value: durStr(o.remind_every), placeholder: base.remind_every && base.remind_every !== "0s" ? durStr(base.remind_every) : "0s", autocomplete: "off", spellcheck: "false" }),
    };
    const err = h("div", { role: "alert" });
    const save = h("button", { class: "btn primary", type: "submit" }, t("Save changes"));
    const reset = h("button", { class: "btn", type: "button", disabled: !d.override }, icon("refresh"), t("Reset to config.yaml"));
    const lim = (state.info && state.info.limits) || {};
    const form = h("form", { class: "stack", novalidate: true },
      h("div", {}, h("a", { class: "btn ghost sm", href: mLink(name) }, icon("back"), name)),
      h("div", { class: "page-head" }, h("div", {}, h("h1", {}, t("Edit {name}", { name })),
        h("p", { class: "sub" }, t("URL, method and headers stay in config.yaml. These settings are stored in pingbot's database and win over the file. Empty fields keep the config value.")))),
      h("section", { class: "card card-pad stack" },
        h("fieldset", {}, h("legend", {}, t("Checks")),
          h("div", { class: "form-grid" },
            field(t("Check every"), f.interval, fromCfg(durStr(base.interval)) + ". " + t("At least {min}.", { min: lim.min_interval || "5s" })),
            field(t("Timeout"), f.timeout, fromCfg(durStr(base.timeout))),
            field(t("Slow above, ms"), f.latency, fromCfg(offOr(base.max_latency_ms))),
            field(t("Warn before cert expiry, days"), f.ssl, fromCfg(offOr(base.ssl_warn_days))))),
        h("fieldset", {}, h("legend", {}, t("Alerts")),
          h("div", { class: "form-grid" },
            field(t("Alert after failed checks"), f.fail, fromCfg(base.fail_threshold)),
            field(t("Recovered after good checks"), f.ok, fromCfg(base.ok_threshold)),
            field(t("Remind while down"), f.remind, fromCfg(base.remind_every && base.remind_every !== "0s" ? durStr(base.remind_every) : t("off")))))),
      err,
      h("div", { class: "form-actions" }, reset, h("span", { class: "spacer" }), h("a", { class: "btn", href: mLink(name) }, t("Cancel")), save));

    const num = (el) => (el.value === "" ? undefined : Number(el.value));
    const str = (el) => el.value.trim() || undefined;
    form.addEventListener("submit", busy(save, async () => {
      err.replaceChildren();
      const body = { interval: str(f.interval), timeout: str(f.timeout), max_latency_ms: num(f.latency), ssl_warn_days: num(f.ssl),
        fail_threshold: num(f.fail), ok_threshold: num(f.ok), remind_every: str(f.remind) };
      try {
        await api("PUT", "api/v1/targets/" + encodeURIComponent(name) + "/override", body);
        toast(t("Changes saved"));
        go("/m/" + encodeURIComponent(name));
      } catch (e) { err.replaceChildren(h("div", { class: "alert down" }, e.message)); }
    }));
    reset.addEventListener("click", busy(reset, async () => {
      if (!(await confirmDialog(t("Reset to config.yaml?"), t("The settings changed here are removed and the values from config.yaml apply again."), t("Reset"), false))) return;
      await api("DELETE", "api/v1/targets/" + encodeURIComponent(name) + "/override");
      toast(t("Back to config.yaml values"));
      go("/m/" + encodeURIComponent(name));
    }));
    return form;
  }

  // ---------- incidents ----------

  function incidentsView() {
    const view = { days: 30, target: "" };
    const body = h("div", {}, h("div", { class: "empty" }, t("Loading…")));
    const sel = h("select", { "aria-label": t("Monitor"), style: "max-width:240px", onchange: () => { view.target = sel.value; load(); } }, h("option", { value: "" }, t("All monitors")));
    const seg = h("div", { class: "seg", role: "group", "aria-label": t("Period") },
      [7, 30, 90].map((d) => h("button", { type: "button", "aria-pressed": d === 30 ? "true" : "false",
        onclick: (ev) => { view.days = d; seg.querySelectorAll("button").forEach((b) => b.setAttribute("aria-pressed", b === ev.currentTarget)); load(); } }, tn("n_days", d))));

    api("GET", "api/v1/overview").then((o) => o.targets.forEach((t) => sel.append(h("option", { value: t.name }, t.name)))).catch(() => {});

    async function load() {
      try {
        const q = "?days=" + view.days + (view.target ? "&target=" + encodeURIComponent(view.target) : "");
        const list = await api("GET", "api/v1/incidents" + q);
        if (!list.length) { body.replaceChildren(h("div", { class: "empty" }, h("h3", {}, t("No incidents")), t("Nothing went down in this period."))); return; }
        body.replaceChildren(h("div", { class: "table-wrap" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, t("Monitor")), h("th", {}, t("Type")), h("th", {}, t("Started")), h("th", {}, t("Ended")), h("th", {}, t("Duration")), h("th", {}, t("Reason")))),
          h("tbody", {}, list.map((i) => h("tr", {},
            h("td", {}, h("a", { href: mLink(i.target) }, i.target)),
            h("td", {}, h("span", { class: "badge " + i.kind }, i.kind === "down" ? t("Down") : t("Degraded"))),
            h("td", { class: "num" }, fmtDateTime.format(new Date(i.started_at))),
            h("td", { class: "num" }, i.ended_at ? fmtDateTime.format(new Date(i.ended_at)) : h("span", { style: "color:var(--down)" }, t("ongoing"))),
            h("td", { class: "num" }, dur(i.seconds)),
            h("td", { class: "err" }, i.reason || "—")))))));
      } catch (e) { body.replaceChildren(h("div", { class: "empty" }, e.message)); }
    }
    load();
    return h("div", { class: "stack" },
      h("div", { class: "page-head" }, h("div", {}, h("h1", {}, t("Incidents")), h("p", { class: "sub" }, t("Every DOWN and degraded period, newest first.")))),
      h("section", { class: "card" }, h("div", { class: "toolbar" }, sel, seg), body));
  }

  // ---------- status page settings ----------

  function statusPageView() {
    const page = h("div", { class: "stack" }, h("div", { class: "empty" }, t("Loading…")));
    (async () => {
      let cfg, overview;
      try { [cfg, overview] = await Promise.all([api("GET", "api/v1/status-page"), api("GET", "api/v1/overview")]); }
      catch (e) { page.replaceChildren(h("div", { class: "card empty" }, e.message)); return; }
      const chosen = new Map(cfg.targets.map((t) => [t.name, t.label]));
      const enabled = h("input", { type: "checkbox", checked: cfg.enabled });
      const title = h("input", { value: cfg.title, maxlength: 100 });
      const desc = h("textarea", { maxlength: 1000, style: "font-family:var(--font);font-size:14px" }, cfg.description || "");
      const rows = overview.targets.map((m) => {
        const on = h("input", { type: "checkbox", checked: chosen.has(m.name), "aria-label": t("Show {name}", { name: m.name }) });
        const label = h("input", { value: chosen.get(m.name) || m.name, maxlength: 100, "aria-label": t("Public name for {name}", { name: m.name }), disabled: !chosen.has(m.name) });
        on.addEventListener("change", () => { label.disabled = !on.checked; });
        return { t: m, on, label };
      });
      const err = h("div", { role: "alert" });
      const save = h("button", { class: "btn primary", type: "submit" }, t("Save"));
      const form = h("form", { class: "stack" },
        h("div", { class: "page-head" },
          h("div", {}, h("h1", {}, t("Status page")), h("p", { class: "sub" }, t("A public page with up/down state and uptime. URLs and error details are never shown."))),
          h("a", { class: "btn", href: "status", target: "_blank", rel: "noopener" }, icon("external"), t("Open page"))),
        h("section", { class: "card card-pad stack" },
          h("label", { class: "check" }, enabled, t("Publish the status page at") + " ", h("code", {}, "/status")),
          field(t("Title"), title), field(t("Description"), desc, t("Optional text under the title."))),
        h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Shown monitors")), h("span", { class: "muted small" }, t("Public name is what visitors see."))),
          rows.length ? h("div", { class: "table-wrap" }, h("table", {},
            h("thead", {}, h("tr", {}, h("th", { style: "width:40px" }, h("span", { class: "sr-only" }, t("Show"))), h("th", {}, t("Monitor")), h("th", {}, t("Public name")))),
            h("tbody", {}, rows.map((r) => h("tr", {}, h("td", {}, r.on), h("td", {}, h("span", { class: "row" }, h("span", { class: "dot " + r.t.status }), r.t.name)), h("td", {}, r.label))))))
            : h("div", { class: "empty" }, t("No monitors yet."))),
        err, h("div", { class: "form-actions" }, save));
      form.addEventListener("submit", busy(save, async () => {
        err.replaceChildren();
        try {
          await api("PUT", "api/v1/status-page", {
            enabled: enabled.checked, title: title.value, description: desc.value,
            targets: rows.filter((r) => r.on.checked).map((r) => ({ name: r.t.name, label: r.label.value })),
          });
          toast("Status page saved");
        } catch (e) { err.replaceChildren(h("div", { class: "alert down" }, e.message)); }
      }));
      page.replaceChildren(form);
    })();
    return page;
  }

  // ---------- settings ----------

  const KIND_TEXT = {
    down: ["Monitor is down", "After the failed checks in a row set for it."],
    up: ["Monitor recovered", "With how long it was down."],
    slow: ["Slow responses", "Slower than its limit, and back to normal."],
    cert: ["Certificate expires soon", "And when it is renewed."],
    remind: ["Reminders while down", "Repeats the alert so a long outage is not missed."],
    flap: ["Flapping", "When a monitor keeps switching up and down, and when it settles."],
  };

  function notificationsCard() {
    const box = h("div", { class: "card-pad" }, t("Loading…"));
    const card = h("section", { class: "card" },
      h("div", { class: "card-head" }, h("h2", {}, t("Telegram alerts")), h("span", { class: "muted small" }, t("The bot token stays in config.yaml."))), box);
    (async () => {
      let n;
      try { n = await api("GET", "api/v1/notifications"); } catch (e) { box.replaceChildren(e.message); return; }
      const statusBox = h("div", { class: "tg-standalone" });
      const drawStatus = (tg) => statusBox.replaceChildren(telegramLine(tg));
      drawStatus(n.telegram);
      const chat = h("input", { value: n.chat_id, placeholder: n.config_chat_id, autocomplete: "off", spellcheck: "false", inputmode: "text" });
      const checks = (n.kinds || Object.keys(KIND_TEXT)).map((k) => {
        const cb = h("input", { type: "checkbox", checked: n.events[k] !== false });
        const txt = KIND_TEXT[k] || [k, ""];
        return { k, cb, el: h("label", { class: "check kind" }, cb, h("span", {}, h("span", {}, t(txt[0])), h("span", { class: "muted small" }, t(txt[1])))) };
      });
      const err = h("div", { role: "alert" });
      const save = h("button", { class: "btn primary", type: "submit" }, t("Save"));
      const test = h("button", { class: "btn", type: "button" }, icon("send"), t("Send test message"));
      const form = h("form", { class: "stack" },
        field(t("Chat ID"), chat, t("Empty uses config.yaml ({id}). A group id starts with -100.", { id: n.config_chat_id || "—" })),
        h("fieldset", {}, h("legend", {}, t("Send alerts for")), h("div", { class: "kinds" }, checks.map((c) => c.el))),
        err,
        h("div", { class: "form-actions" }, test, save));
      form.addEventListener("submit", busy(save, async () => {
        err.replaceChildren();
        const events = {};
        for (const c of checks) events[c.k] = c.cb.checked;
        try {
          const r = await api("PUT", "api/v1/notifications", { chat_id: chat.value.trim(), events });
          chat.value = r.chat_id; drawStatus(r.telegram);
          toast(t("Alert settings saved"));
        } catch (e) { err.replaceChildren(h("div", { class: "alert down" }, e.message)); }
      }));
      test.addEventListener("click", busy(test, async () => {
        err.replaceChildren();
        const r = await api("POST", "api/v1/notifications/test");
        drawStatus(r.telegram);
        if (r.ok) toast(t("Test message sent. Check the chat."));
        else err.replaceChildren(h("div", { class: "alert down" }, t("Not sent: {e}", { e: r.telegram && r.telegram.code ? t("tg." + r.telegram.code) : r.error })));
      }));
      box.replaceChildren(h("div", { class: "stack" }, statusBox, form));
    })();
    return card;
  }

  function settingsView() {
    const usersBox = h("div", {}, h("div", { class: "empty" }, t("Loading…")));
    async function loadUsers() {
      try {
        const users = await api("GET", "api/v1/users");
        usersBox.replaceChildren(h("div", { class: "table-wrap" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, t("Username")), h("th", {}, t("Created")), h("th", {}, h("span", { class: "sr-only" }, t("Actions"))))),
          h("tbody", {}, users.map((u) => {
            const del = u.id === state.user.id ? h("span", { class: "muted small" }, t("you")) : h("button", { class: "btn sm danger", type: "button" }, t("Delete"));
            if (u.id !== state.user.id) del.addEventListener("click", busy(del, async () => {
              if (!(await confirmDialog(t("Delete {name}?", { name: u.username }), t("They are signed out and can no longer sign in."), t("Delete"), true))) return;
              await api("DELETE", "api/v1/users/" + u.id);
              toast("User deleted"); loadUsers();
            }));
            return h("tr", {}, h("td", {}, u.username), h("td", { class: "num" }, fmtDateTime.format(new Date(u.created_at))), h("td", { style: "text-align:right" }, del));
          })))));
      } catch (e) { usersBox.replaceChildren(h("div", { class: "empty" }, e.message)); }
    }
    loadUsers();

    // change password
    const cur = h("input", { type: "password", autocomplete: "current-password", required: true });
    const nw = h("input", { type: "password", autocomplete: "new-password", required: true, minlength: 10 });
    const pwErr = h("p", { class: "field error", role: "alert" });
    const pwBtn = h("button", { class: "btn primary", type: "submit" }, t("Change password"));
    const pwForm = h("form", { class: "stack" }, field(t("Current password"), cur), field(t("New password"), nw, t("At least 10 characters. Other sessions are signed out.")), pwErr, h("div", {}, pwBtn));
    pwForm.addEventListener("submit", busy(pwBtn, async () => {
      pwErr.textContent = "";
      try { await api("POST", "api/v1/password", { current: cur.value, new: nw.value }); toast("Password changed"); pwForm.reset(); }
      catch (e) { pwErr.textContent = e.message; }
    }));

    // add user
    const nu = h("input", { autocomplete: "off", required: true, spellcheck: "false", autocapitalize: "none" });
    const np = h("input", { type: "password", autocomplete: "new-password", required: true, minlength: 10 });
    const nuErr = h("p", { class: "field error", role: "alert" });
    const nuBtn = h("button", { class: "btn", type: "submit" }, icon("plus"), t("Add user"));
    const nuForm = h("form", { class: "form-grid" }, field(t("Username"), nu), field(t("Password"), np), h("div", { class: "full" }, nuErr, nuBtn));
    nuForm.addEventListener("submit", busy(nuBtn, async () => {
      nuErr.textContent = "";
      try { await api("POST", "api/v1/users", { username: nu.value, password: np.value }); toast("User added"); nuForm.reset(); loadUsers(); }
      catch (e) { nuErr.textContent = e.message; }
    }));

    const i = state.info || {};
    const d = i.defaults || {};
    const kv = (k, v) => h("tr", {}, h("td", { class: "muted", style: "width:45%" }, k), h("td", {}, v));
    const yes = (b) => t(b ? "on" : "off");
    const remind = d.remind_every === 0 || d.remind_every === "0s" ? t("off") : prettyDur(d.remind_every) || "6h";

    return h("div", { class: "stack" },
      h("div", { class: "page-head" }, h("div", {}, h("h1", {}, t("Settings")), h("p", { class: "sub" }, t("Signed in as {u}.", { u: state.user.username })))),
      notificationsCard(),
      h("div", { class: "grid cols-2", style: "align-items:start" },
        h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Your password"))), h("div", { class: "card-pad" }, pwForm)),
        h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("System"))),
          h("div", { class: "table-wrap" }, h("table", {}, h("tbody", {},
            kv(t("Version"), i.version || state.version || "—"), kv(t("Host"), i.host || "—"),
            kv(t("Storage"), t("{s}, history kept {r}", { s: i.storage || "sqlite", r: prettyDur(i.retention) || "—" })),
            kv(t("Own network check"), yes(i.network_check)), kv(t("Heartbeat"), yes(i.heartbeat)),
            kv("/api/stats token", i.api_token ? t("set") : t("not set (open)")), kv(t("Trust proxy headers"), yes(i.trust_proxy)),
            kv(t("Default interval / timeout"), (prettyDur(d.interval) || "—") + " / " + (prettyDur(d.timeout) || "—")),
            kv(t("DOWN / UP after"), t("{a} / {b} checks", { a: d.fail_threshold || "—", b: d.ok_threshold || "—" })),
            kv(t("Cert warning"), d.ssl_warn_days ? tn("n_days", d.ssl_warn_days) : t("off")),
            kv(t("Reminders while down"), remind),
            kv(t("Flap detection"), d.flap_threshold ? t("{n} changes in {w}", { n: d.flap_threshold, w: prettyDur(d.flap_window) }) : t("off"))))),
          h("p", { class: "card-pad muted small" }, t("These come from config.yaml.")))),
      h("section", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, t("Users")), h("span", { class: "muted small" }, t("Every user has full access."))), usersBox,
        h("div", { class: "card-pad", style: "border-top:1px solid var(--border)" }, nuForm)));
  }

  render();
})();
