"use strict";
/* Argos UI: Overview. The whole Argos on one screen, read only: is it serving, is the engine up, each PC and its
   cards, the models loaded and what waits, the traffic going through it now, requests, the machines calling,
   and recent problems. One GET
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
    h("button", { type: "button", class: `stat ov-btn ${on ? "ov-ok" : "ov-bad"}`, "aria-pressed": on ? "true" : "false",
      title: on ? "Model requests are answered. Click to switch serving off (you'll be asked first)." : "No model request reaches a model. Click to switch serving back on.",
      onclick: () => Promise.resolve(setServing(!on)).finally(loadOverview) },
      h("div", { class: "k" }, "Serving"), h("div", { class: "v" }, on ? "On" : "Off", h("small", {}, on ? "click: off" : "click: on"))),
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
      h("i", { style: `width:${pct}%; background:${pct > 92 ? "var(--warn)" : "var(--red)"}` })),
    g.training ? h("div", { class: "hint ov-procs" }, `Training ${g.training.name}${g.training.steps ? ` · step ${g.training.step} of ${g.training.steps}` : ""}`) : null,
    (g.procs || []).length ? h("div", { class: "hint ov-procs", title: "Other programs on this card, outside Argos" },
      "Also on it: ", g.procs.map((p) => `${p.container ? `${p.container}: ` : ""}${p.name}${p.count > 1 ? ` ×${p.count}` : ""}${p.used_gib ? ` · ${num(p.used_gib, 1)} GiB` : ""}`).join(", ")) : null);
}

/** One meter row, the same shape as a GPU's: a name, its numbers, a bar. */
function ovMeter(name, text, pct, label, hot = false) {
  pct = Math.max(0, Math.min(100, pct || 0));
  return h("div", { class: "ov-gpu" },
    h("div", { class: "ov-gpu-head" }, h("b", {}, name), h("span", { class: `ov-gpu-nums${hot ? " ov-hot" : ""}` }, text)),
    h("div", { class: "vbar ov-vbar", role: "meter", "aria-label": label, "aria-valuemin": "0", "aria-valuemax": "100",
      "aria-valuenow": String(Math.round(pct)), "aria-valuetext": `${Math.round(pct)}%` },
      h("i", { style: `width:${pct}%; background:${pct > 92 ? "var(--warn)" : "var(--accent, var(--red))"}` })));
}
function ovCpu(c, pc) {
  const out = [ovMeter(pc ? `${pc} · CPU` : "CPU", [`${num(c.util, 0)}% busy`, c.cores ? `${c.cores} cores` : null, c.power_w ? `${num(c.power_w, 0)} W` : null].filter(Boolean).join(" · "),
    c.util, "CPU in use")];
  if (c.mem_total_mb) {
    const pct = (c.mem_used_mb / c.mem_total_mb) * 100;
    out.push(ovMeter("RAM", `${ovGiB(c.mem_used_mb)} of ${ovGiB(c.mem_total_mb)} GiB`, pct, "RAM in use", pct > 92));
  }
  return out;
}

function ovPcs(d) {
  const pcs = d.pcs.map((p) => h("div", { class: "ov-pc" },
    h("div", { class: "ov-pc-head" }, h("b", {}, p.name), p.this ? h("span", { class: "pill" }, "this PC") : null,
      p.this ? h("button", { class: "icon-btn ghost", type: "button", title: "Name this PC", "aria-label": "Rename this PC",
        onclick: async () => { await renameThisPc(); loadOverview(); } }, icon("pencil")) : null,
      h("span", { class: "spacer" }),
      p.gpus.length ? h("span", { class: "hint ov-inline" }, `${ovGiB(p.vram_used_mb)} of ${ovGiB(p.vram_total_mb)} GiB · ${num(p.power_w, 0)} W`) : null),
    p.cpu ? ovCpu(p.cpu, p.name) : null,
    p.gpus.length ? p.gpus.map((g) => ovGpu({ ...g, name: `${p.name} · ${g.name}` })) : ovEmpty(p.this ? "No GPU readings yet. Check Settings -> Telemetry." : "No GPU cards reported in the last 30 s.")));
  return ovCard("PCs and GPUs", "logs", "Usage", pcs);
}

function ovModels(d) {
  const e = d.engine;
  const where = (m) => m.where || DASH;
  const menu = (m) => h("td", { class: "actions" }, h("button", { class: "icon-btn ghost", type: "button", title: "Load, unload, keep loaded, logs, edit",
    "aria-label": `Actions for ${m.id}`, onclick: (ev) => liveMenu(ev.currentTarget, m, loadOverview) }, "⋯"));
  const rows = e.models.map((m) => h("tr", {},
    h("td", { class: "mono-sm" }, m.id),
    h("td", {}, where(m)),
    h("td", {}, m.crashed ? h("span", { class: "pill bad" }, "crashed") : m.busy ? h("span", { class: "pill warn" }, `working · ${m.busy}`) : m.state || "ready",
      m.kept ? h("span", { class: "pill ok", title: "kept loaded", style: "margin-left:6px" }, "kept") : null),
    h("td", { class: "num" }, m.size_gib ? `${num(m.size_gib)} GiB` : DASH), menu(m)));
  const stopped = e.stopped || [];
  const idle = stopped.length ? h("details", { class: "ov-idle" },
    h("summary", {}, `Not loaded (${stopped.length})`),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" }, h("tbody", {}, stopped.map((m) => h("tr", {},
      h("td", { class: "mono-sm" }, m.id), h("td", {}, m.persistent ? h("span", { class: "pill ok" }, "kept") : ""),
      h("td", { class: "num" }, m.size_gib ? `${num(m.size_gib)} GiB` : DASH), menu(m))))))) : null;
  const waits = [...e.loading.map((w) => `${w.model}: loading for ${num(w.seconds, 0)} s`),
    ...e.queue.map((q) => `${q.model}: waiting ${num(q.waited_seconds, 0)} s`)];
  return ovCard("Models loaded", "schedule", "Schedule",
    !e.connected ? h("p", { class: "hint ov-bad" }, `The engine isn't answering (${e.error || "no reply"}). Check that the Argos container is running.`) : null,
    rows.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "Model"), h("th", {}, "On"), h("th", {}, "State"), h("th", { class: "num" }, "Size"), h("th", {}, h("span", { class: "sr-only" }, "Actions")))),
      h("tbody", {}, rows))) : e.connected ? ovEmpty("No model is loaded. The first request loads one.") : null,
    waits.length ? h("div", { class: "chips ov-waits" }, waits.map((w) => h("span", { class: "chip warn" }, w))) : null, idle);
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

const OV_KIND = { "/v1/chat/completions": "chat", "/v1/completions": "text", "/v1/embeddings": "embed", "/v1/rerank": "rerank",
  "/v1/reranking": "rerank", "/v1/audio/speech": "speech", "/v1/audio/transcriptions": "transcribe", "/v1/images/generations": "image" };
const ovKind = (p) => OV_KIND[p] || (p || "").replace(/^\/v1\//, "") || DASH;
const ovMs = (ms) => (ms == null ? DASH : ms < 1000 ? `${num(ms, 0)} ms` : ms < 60000 ? `${num(ms / 1000, 1)} s` : `${num(ms / 60000, 1)} min`);

// one bar per minute, the failed part on top in the warning colour; the newest minute on the right
function ovSpark(minutes) {
  const W = 600, H = 64, n = Math.max(minutes.length, 1), bw = W / n, top = Math.max(1, ...minutes.map((m) => m.requests));
  const ns = "http://www.w3.org/2000/svg", svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`); svg.setAttribute("preserveAspectRatio", "none"); svg.setAttribute("class", "ov-spark");
  svg.setAttribute("role", "img"); svg.setAttribute("aria-label", `Requests per minute, last hour, at most ${top}`);
  const bar = (x, y, w, hh, cls, title) => { const r = document.createElementNS(ns, "rect");
    r.setAttribute("x", x); r.setAttribute("y", y); r.setAttribute("width", w); r.setAttribute("height", hh); r.setAttribute("class", cls);
    const t = document.createElementNS(ns, "title"); t.textContent = title; r.appendChild(t); svg.appendChild(r); };
  minutes.forEach((m, i) => {
    if (!m.requests) return;
    const when = new Date(m.t * 1000).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    const tip = `${when}: ${m.requests} request${m.requests === 1 ? "" : "s"}${m.errors ? `, ${m.errors} failed` : ""}`;
    const hAll = (m.requests / top) * (H - 2), hBad = (m.errors / top) * (H - 2), x = i * bw + 0.5, w = Math.max(bw - 1, 1);
    bar(x, H - hAll, w, hAll - hBad, "ok", tip);
    if (hBad) bar(x, H - hAll, w, hBad, "bad", tip);
  });
  return svg;
}

function ovTraffic(d) {
  const t = d.traffic || { minutes: [], apps: [], recent: [], error: "" };
  const mins = t.minutes || [];
  const last5 = mins.slice(-5).reduce((a, m) => a + m.requests, 0);
  const hour = mins.reduce((a, m) => a + m.requests, 0), bad = mins.reduce((a, m) => a + m.errors, 0);
  const working = (d.engine.models || []).filter((m) => m.busy);
  const status = (r) => (r.status >= 400 || r.error
    ? h("span", { class: `pill ${r.status === 499 ? "warn" : "bad"}`, title: r.error || "" }, r.status === 499 ? "caller left" : `${r.status || "failed"}`)
    : h("span", { class: "pill ok" }, `${r.status || 200}`));
  const rows = (t.recent || []).map((r) => h("tr", {},
    h("td", { class: "mono-sm" }, new Date(r.ts * 1000).toLocaleTimeString([], { hour: "numeric", minute: "2-digit", second: "2-digit" })),
    h("td", {}, r.client || r.src || DASH),
    h("td", { class: "mono-sm" }, r.model || DASH),
    h("td", {}, ovKind(r.path)),
    h("td", {}, status(r)),
    h("td", { class: "num" }, ovMs(r.duration_ms)),
    h("td", { class: "num" }, r.output_tokens ? `${num(r.output_tokens, 0)}${r.tokens_per_second ? ` · ${num(r.tokens_per_second, 1)} t/s` : ""}` : DASH)));
  return h("div", { class: "card ov-card ov-wide" },
    h("div", { class: "card-head" }, h("h2", {}, "Traffic"), h("span", { class: "spacer" }), ovOpen("logs", "Usage")),
    h("div", { class: "stats ov-traffic-stats" },
      ovStat("Last 5 min", num(last5 / 5, 1), "req/min"),
      ovStat("Last hour", num(hour, 0), "requests"),
      ovStat("Failed, last hour", num(bad, 0), "", bad ? "warn" : ""),
      ovStat("Working now", num(working.length, 0), working.length ? working.map((m) => m.id).join(", ") : "nothing", "", working.map((m) => `${m.id}: ${m.busy}`).join("\n"))),
    h("div", { class: "ov-spark-wrap" }, ovSpark(mins),
      h("div", { class: "hint ov-spark-axis" }, h("span", {}, "an hour ago"), h("span", {}, "requests per minute"), h("span", {}, "now"))),
    t.apps.length ? h("div", { class: "chips ov-apps" }, t.apps.map((a) => h("span", { class: `chip${a.errors ? " warn" : ""}`,
      title: `${a.models} model${a.models === 1 ? "" : "s"}${a.errors ? `, ${a.errors} failed` : ""}, last ${ago(a.last_ts)}` },
      `${a.client || "unknown"} · ${num(a.requests, 0)}`))) : null,
    t.error ? h("p", { class: "hint ov-bad" }, t.error) : null,
    h("h3", { class: "ov-sub" }, "Newest requests"),
    rows.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "When"), h("th", {}, "Caller / app"), h("th", {}, "Model"), h("th", {}, "Kind"),
        h("th", {}, "Answer"), h("th", { class: "num" }, "Took"), h("th", { class: "num" }, "Tokens out"))),
      h("tbody", {}, rows))) : ovEmpty("No requests yet."));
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

function ovTests(d) {
  const t = d.tests || { benchmarks: [], checklists: [] };
  const score = (r) => (r.state === "running" ? h("span", { class: "pill warn" }, "running")
    : r.score && r.score.percent != null ? h("span", { class: `pill ${r.score.percent >= 80 ? "ok" : r.score.percent >= 50 ? "warn" : "bad"}` },
      `${num(r.score.percent, 0)}% · ${r.score.passed}/${r.score.total}`) : h("span", { class: "pill" }, r.state || "not graded"));
  const openChecklists = () => { show("playground"); $('.tabs[data-tabs=playground] button[data-pane="checklists"]')?.click(); };
  return h("div", { class: "card ov-card" },
    h("div", { class: "card-head" }, h("h2", {}, "Benchmarks and checklists"), h("span", { class: "spacer" }),
      ovOpen("perf", "Benchmarks"), h("button", { class: "btn sm ghost", type: "button", onclick: openChecklists }, "Checklists →")),
    h("h3", { class: "ov-sub" }, "Newest benchmark runs"),
    t.benchmarks.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "Model"), h("th", {}, "Profile"), h("th", { class: "num" }, "Prompt"), h("th", { class: "num" }, "Answer"), h("th", {}, "When"))),
      h("tbody", {}, t.benchmarks.map((r) => h("tr", {}, h("td", { class: "mono-sm" }, r.model || DASH), h("td", {}, r.profile || DASH),
        h("td", { class: "num" }, r.pp ? `${num(r.pp, 0)} t/s` : DASH), h("td", { class: "num" }, r.tg ? `${num(r.tg, 1)} t/s` : DASH), h("td", {}, ago(r.at))))))) : ovEmpty("No benchmark runs yet."),
    h("h3", { class: "ov-sub" }, "Newest checklist runs"),
    t.checklists.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "Checklist"), h("th", {}, "Model"), h("th", {}, "Score"), h("th", {}, "When"))),
      h("tbody", {}, t.checklists.map((r) => h("tr", {}, h("td", {}, r.checklist || DASH), h("td", { class: "mono-sm" }, r.model || DASH),
        h("td", {}, score(r)), h("td", {}, ago(r.at))))))) : ovEmpty("No checklist runs yet."));
}

function renderOverview() {
  const box = $("#ovBody");
  if (!box || slidingIn(box)) return;  // the next tick draws it
  if (!OV.data) {
    fill(box, h("div", { class: "empty", role: "status" }, OV.error ? `Couldn't read the overview: ${OV.error}. Check that Argos is running, then press Refresh.` : "Loading…"));
    return;
  }
  const d = OV.data;
  $("#ovWhen").textContent = OV.error ? `Couldn't refresh: ${OV.error}` : `Updated ${new Date(d.at * 1000).toLocaleTimeString()}`;
  fill(box, ovStats(d),
    h("div", { class: "ov-grid" }, ovTraffic(d), ovPcs(d), ovModels(d), ovProblems(d), ovRequests(d), ovTests(d), ovCallers(d)));
}

$("#ovRefresh").onclick = () => loadOverview();
