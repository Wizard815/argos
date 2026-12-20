"use strict";
/* Argos UI: Overview. The whole Argos on one screen, read only: is it serving, is the engine up, each PC and its
   cards, the models loaded and what waits, requests, the machines calling, and recent problems. One GET
   (/api/overview) every 10 s while the page is open. Each card opens the page that has the details.
   Loaded after app.js and uses its helpers (h, fill, api, $, num, ago, show). */

const OV = { data: null, timer: null, busy: false, error: "" };

async function loadOverview() {
  clearTimeout(OV.timer);
  if (!OV.busy) {
    OV.busy = true;
    try { OV.data = await api("GET", "/api/overview?hours=24"); OV.error = ""; }
    catch (e) { OV.error = e.message || String(e); }
    OV.busy = false;
    renderOverview();
  }
  if (S.view === "overview" && !document.hidden) OV.timer = setTimeout(loadOverview, 10000);
}
document.addEventListener("visibilitychange", () => { if (!document.hidden && S.view === "overview") loadOverview(); });

const ovGiB = (mb) => num((mb || 0) / 1024, 1);
const ovOpen = (view, label) => h("button", { class: "btn sm ghost", type: "button", onclick: () => show(view) }, label, " →");
const ovCard = (title, view, label, ...body) => h("div", { class: "card ov-card" },
  h("div", { class: "card-head" }, h("h2", {}, title), h("span", { class: "spacer" }), view ? ovOpen(view, label) : null), body);
const ovEmpty = (text) => h("p", { class: "hint" }, text);
const ovStat = (k, v, small, tone, title) => h("div", { class: `stat${tone ? ` ov-${tone}` : ""}`, title: title || "" },
  h("div", { class: "k" }, k), h("div", { class: "v" }, v, small ? h("small", {}, small) : null));

function ovStats(d) {
  const e = d.engine, on = d.serving?.serving?.on !== false;
  const busy = e.models.reduce((a, m) => a + (m.busy || 0), 0);
  const nodesOn = e.nodes.filter((n) => n.online && !n.disabled).length;
  const watts = d.pcs.reduce((a, p) => a + (p.power_w || 0), 0);
  const lh = d.last_hour;
  return h("div", { class: "stats ov-stats", role: "status", "aria-live": "polite" },
    ovStat("Serving", on ? "On" : "Off", on ? "answering" : "refusing", on ? "ok" : "bad",
      on ? "Model requests are answered." : "The sidebar switch is off: every model request is refused."),
    ovStat("Engine", e.connected ? "Up" : "Down", e.connected ? (e.pool ? "pool" : "router") : "", e.connected ? "ok" : "bad",
      e.error || "The engine answers."),
    ovStat("Models loaded", String(e.models.length), busy ? `${busy} working` : "idle"),
    ovStat("Waiting", String(e.queue.length + e.loading.length),
      e.loading.length ? `${e.loading.length} loading` : e.queue.length ? "in queue" : "nothing waits", e.queue.length ? "warn" : ""),
    ovStat("Requests, last hour", num(lh.total, 0), lh.errors ? `${num(lh.errors, 0)} failed` : "none failed", lh.errors ? "warn" : ""),
    ovStat("GPU power", num(watts, 0), "W now", "", "Every card on every PC, from the newest reading"),
    e.nodes.length ? ovStat("GPU nodes", `${nodesOn}/${e.nodes.length}`, "online", nodesOn < e.nodes.length ? "warn" : "ok",
      e.nodes.map((n) => `${n.name}: ${n.disabled ? "switched off" : n.online ? "online" : "offline"}`).join("\n")) : null);
}

function ovGpu(g) {
  const pct = g.mem_total_mb ? Math.min(100, (g.mem_used_mb / g.mem_total_mb) * 100) : 0;
  const hot = g.temp_c >= 90;
  const bits = [`${ovGiB(g.mem_used_mb)} of ${ovGiB(g.mem_total_mb)} GiB`, g.util != null ? `${num(g.util, 0)}% busy` : null,
    g.temp_c != null ? `${num(g.temp_c, 0)}°C${hot ? " (hot)" : ""}` : null, g.power_w != null ? `${num(g.power_w, 0)} W` : null].filter(Boolean);
  return h("div", { class: "ov-gpu" },
    h("div", { class: "ov-gpu-head" }, h("b", {}, g.name), h("span", { class: `ov-gpu-nums${hot ? " ov-hot" : ""}` }, bits.join(" · "))),
    h("div", { class: "vbar ov-vbar", role: "meter", "aria-label": `${g.name} VRAM`, "aria-valuemin": "0", "aria-valuemax": "100",
      "aria-valuenow": String(Math.round(pct)), "aria-valuetext": `${Math.round(pct)}% of VRAM in use` },
      h("i", { style: `width:${pct}%; background:${pct > 92 ? "var(--warn)" : "var(--red)"}` })));
}

function ovPcs(d) {
  const pcs = d.pcs.map((p) => h("div", { class: "ov-pc" },
    h("div", { class: "ov-pc-head" }, h("b", {}, p.name), p.this ? h("span", { class: "pill" }, "this PC") : null,
      h("span", { class: "spacer" }),
      p.gpus.length ? h("span", { class: "hint ov-inline" }, `${ovGiB(p.vram_used_mb)} of ${ovGiB(p.vram_total_mb)} GiB · ${num(p.power_w, 0)} W`) : null),
    p.cpu ? h("div", { class: "hint ov-inline" }, `CPU ${num(p.cpu.util, 0)}%${p.cpu.cores ? ` of ${p.cpu.cores} cores` : ""}`
      + (p.cpu.mem_total_mb ? ` · RAM ${ovGiB(p.cpu.mem_used_mb)} of ${ovGiB(p.cpu.mem_total_mb)} GiB` : "")) : null,
    p.gpus.length ? p.gpus.map(ovGpu) : ovEmpty(p.this ? "No GPU readings yet. Check Settings -> Telemetry." : "No cards reported in the last 30 s.")));
  return ovCard("PCs and GPUs", "logs", "Usage", pcs);
}

function ovModels(d) {
  const e = d.engine;
  const where = (m) => (m.on_cpu ? "CPU" : m.nodes.length ? m.nodes.join(", ") : m.cards.length ? `GPU ${m.cards.join(", ")}` : DASH);
  const rows = e.models.map((m) => h("tr", {},
    h("td", { class: "mono-sm" }, m.id),
    h("td", {}, where(m)),
    h("td", {}, m.crashed ? h("span", { class: "pill bad" }, "crashed") : m.busy ? h("span", { class: "pill warn" }, `working · ${m.busy}`) : m.state || "ready",
      m.kept ? h("span", { class: "pill ok", title: "kept loaded", style: "margin-left:6px" }, "kept") : null),
    h("td", { class: "num" }, m.size_gib ? `${num(m.size_gib)} GiB` : DASH)));
  const waits = [...e.loading.map((w) => `${w.model}: loading for ${num(w.seconds, 0)} s`),
    ...e.queue.map((q) => `${q.model}: waiting ${num(q.waited_seconds, 0)} s`)];
  return ovCard("Models loaded", "schedule", "Schedule",
    !e.connected ? h("p", { class: "hint ov-bad" }, `The engine isn't answering (${e.error || "no reply"}). Check that the Argos container is running.`) : null,
    rows.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "Model"), h("th", {}, "On"), h("th", {}, "State"), h("th", { class: "num" }, "Size"))),
      h("tbody", {}, rows))) : e.connected ? ovEmpty("No model is loaded. The first request loads one.") : null,
    waits.length ? h("div", { class: "chips ov-waits" }, waits.map((w) => h("span", { class: "chip warn" }, w))) : null);
}

function ovRequests(d) {
  const p = d.period;
  const rows = p.models.map((m) => h("tr", {}, h("td", { class: "mono-sm" }, m.model || DASH), h("td", { class: "num" }, num(m.requests, 0)),
    h("td", { class: "num" }, m.errors ? h("span", { class: "pill warn" }, `${num(m.errors, 0)} failed`) : "0"),
    h("td", { class: "num" }, m.tg_avg ? `${num(m.tg_avg, 1)} tok/s` : DASH), h("td", {}, ago(m.last_ts))));
  return ovCard(`Busiest models, last ${num(p.hours, 0)} h`, "logs", "Usage",
    h("p", { class: "hint" }, `${num(p.total, 0)} requests · ${num(p.errors, 0)} failed · ${num(p.output_tokens, 0)} tokens written`),
    rows.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "Model"), h("th", { class: "num" }, "Requests"), h("th", { class: "num" }, "Failed"),
        h("th", { class: "num" }, "Speed"), h("th", {}, "Last"))), h("tbody", {}, rows))) : ovEmpty("No requests yet."));
}

function ovCallers(d) {
  const rows = d.callers.map((m) => h("tr", {},
    h("td", {}, h("b", {}, m.name), m.name !== m.addr ? h("div", { class: "hint ov-inline" }, m.addr) : null),
    h("td", {}, m.apps.join(", ") || DASH),
    h("td", { class: "num" }, num(m.requests, 0)),
    h("td", {}, m.blocked ? h("span", { class: "pill bad" }, "blocked") : m.refused ? h("span", { class: "pill warn" }, `${num(m.refused, 0)} refused`) : "ok"),
    h("td", {}, ago(m.last_ts))));
  return ovCard(`Who calls, last ${num(d.hours, 0)} h`, "callers", "Callers",
    rows.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "Machine"), h("th", {}, "App"), h("th", { class: "num" }, "Requests"), h("th", {}, "Answered"), h("th", {}, "Last"))),
      h("tbody", {}, rows))) : ovEmpty("No machine asked for a model yet."));
}

function ovProblems(d) {
  const rows = d.problems.map((e) => h("li", { class: "ov-problem" },
    h("span", { class: `pill ${e.level === "error" ? "bad" : "warn"}` }, e.level === "error" ? "error" : "warning"),
    h("span", { class: "ov-msg" }, e.message), h("span", { class: "hint ov-inline" }, `${e.kind} · ${ago(e.ts)}`)));
  return ovCard(`Problems, last ${num(d.hours, 0)} h`, "logs", "Events",
    rows.length ? h("ul", { class: "ov-problems" }, rows) : h("p", { class: "hint ov-ok" }, "No warnings or errors."));
}

function renderOverview() {
  const box = $("#ovBody");
  if (!box) return;
  if (!OV.data) {
    fill(box, h("div", { class: "empty", role: "status" }, OV.error ? `Couldn't read the overview: ${OV.error}. Check that Argos is running, then press Refresh.` : "Loading…"));
    return;
  }
  const d = OV.data;
  $("#ovWhen").textContent = OV.error ? `Couldn't refresh: ${OV.error}` : `Updated ${new Date(d.at * 1000).toLocaleTimeString()}`;
  fill(box, ovStats(d),
    h("div", { class: "ov-grid" }, ovPcs(d), ovModels(d), ovProblems(d), ovRequests(d), ovCallers(d)));
}

$("#ovRefresh").onclick = () => loadOverview();
