// Public status page. Shows only what the admin chose to publish.
"use strict";

(function () {
  const root = document.getElementById("main");
  const fmtDay = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });
  const fmtDateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

  function h(tag, attrs, ...children) {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) if (v !== null && v !== undefined && v !== false) el.setAttribute(k, String(v));
    for (const c of children.flat()) if (c !== null && c !== undefined && c !== false) el.append(c instanceof Node ? c : document.createTextNode(String(c)));
    return el;
  }

  const OVERALL = {
    operational: "All systems operational",
    degraded: "Some systems are degraded",
    partial: "Partial outage",
    outage: "Major outage",
    unknown: "Status unknown",
  };
  const LABEL = { up: "Operational", down: "Down", degraded: "Degraded", paused: "Maintenance", pending: "Unknown" };

  function pct(v) { return v === null || v === undefined ? "—" : (v >= 99.995 ? "100" : v.toFixed(2)) + "%"; }
  function barClass(b) {
    if (!b.n) return "";
    if (b.fail === b.n) return "down";
    if (b.fail) return "part";
    if (b.slow) return "slow";
    return "up";
  }

  function draw(d) {
    document.title = d.title;
    root.replaceChildren(
      h("header", {}, h("h1", {}, d.title), d.description ? h("p", { class: "muted", style: "margin-top:6px;white-space:pre-line" }, d.description) : null),
      h("div", { class: "banner " + d.overall, role: "status" }, h("span", { class: "dot " + (d.overall === "operational" ? "up" : d.overall === "degraded" ? "degraded" : d.overall === "unknown" ? "pending" : "down") }), OVERALL[d.overall] || d.overall),
      d.targets.length
        ? h("section", { class: "card" }, d.targets.map((t) => h("div", { class: "svc" },
          h("div", { class: "svc-head" },
            h("h2", { class: "truncate" }, t.label),
            h("span", { class: "row small" }, h("span", { class: "muted num" }, pct(t.uptime_30d) + " uptime"), h("span", { class: "badge " + t.status }, LABEL[t.status] || t.status))),
          h("div", { class: "bars tall", role: "img", "aria-label": t.label + ": last 30 days" },
            t.days.map((b) => h("i", { class: barClass(b), title: fmtDay.format(new Date(b.t)) + (b.n ? " · " + pct(((b.n - b.fail) * 100) / b.n) : " · no data") }))),
          h("div", { class: "bars-legend" }, h("span", {}, "30 days ago"), h("span", {}, "today")))))
        : h("div", { class: "card empty" }, "Nothing is published yet."),
      h("p", { class: "footer" }, "Updated " + fmtDateTime.format(new Date(d.updated_at)) + " · refreshes every minute"));
  }

  async function load() {
    try {
      const res = await fetch("api/public/status", { headers: { Accept: "application/json" } });
      if (res.status === 404) {
        root.replaceChildren(h("div", { class: "card empty" }, h("h3", {}, "No status page here"), "The status page is not enabled."));
        return;
      }
      if (!res.ok) throw new Error(String(res.status));
      draw(await res.json());
    } catch (e) {
      if (!root.querySelector(".banner")) root.replaceChildren(h("div", { class: "card empty" }, "Status is unavailable right now."));
    }
  }
  load();
  setInterval(() => { if (!document.hidden) load(); }, 60000);
})();
