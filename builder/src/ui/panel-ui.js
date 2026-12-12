/* Copied from Wizard815/labs cmd/benchboard/web/panel-ui.js (Panel UI). Keep the two in step by hand. */
/* Panel UI: data-driven 1920x1080 video scenes in the "demo info panel" style.
 *
 * Scenes (each takes plain data, see README.md for every field):
 *   PanelUI.title(d)      title card: name, one-line note, three explainer boxes, chapter list
 *   PanelUI.speed(d)      tokens-per-second showcase: hardware band, live chats streaming, "right now" box
 *   PanelUI.checklist(d)  checklist test: one test at a time, answer streams, checks tick ✓/✗, running score
 *   PanelUI.results(d)    results card: big numbers or ✓/✗ cards, summary row, status line
 *
 * PanelUI.mount(scene, scene, ...) chains scenes with fades and plays them:
 *   page.html                 plays in the browser (space/click pause, ← → seek)
 *   page.html?render=1        frame mode for render.py: window.READY, window.TOTAL, window.renderAt(seconds)
 */
(function () {
"use strict";
const PU = {};

/* ---------- small helpers ---------- */
const esc = PU.esc = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const isNum = PU.isNum = v => typeof v === "number" && isFinite(v);
const fmt = PU.fmt = (v, d) => !isNum(v) ? (v == null ? "—" : esc(v))
  : v.toLocaleString("en-US", { maximumFractionDigits: d ?? (Math.abs(v) >= 100 ? 0 : 1), minimumFractionDigits: d ?? 0 });
const clamp = (x, a, b) => Math.max(a, Math.min(b, x));
const css = n => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const color = i => css(`--c${(i % 4) + 1}`);
function bs(a, t) { let lo = 0, hi = a.length; while (lo < hi) { const m = (lo + hi) >> 1; if (a[m] <= t) lo = m + 1; else hi = m; } return lo; }
/* a value that is either a number or a series sampled at times t[] */
PU.at = (src, field, t) => { const v = src[field]; if (!Array.isArray(v)) return v; return v[Math.max(0, bs(src.t || [], t) - 1)]; };
const clock = t => `${Math.floor(t / 60)}:${String(Math.floor(t % 60)).padStart(2, "0")}`;

/* ---------- building blocks (each returns an HTML string) ---------- */
/* stacked bar. parts: {w: percent, t: label, c: "f"|"f2"} or {e: 1, t: label} for the empty rest */
PU.bar = (parts, big) => `<div class="pu-bar${big ? " big" : ""}">${parts.map(p => p.e ? `<div class="e">${p.t}</div>`
  : `<div class="${p.c || "f"}" style="width:${clamp(p.w, 0, 100).toFixed(2)}%">${p.w > 9 ? p.t : ""}</div>`).join("")}</div>`;
/* pass/fail squares. states: true | false | null per item; on: index to outline */
PU.segs = (states, on = -1) => `<div class="pu-segs" style="grid-template-columns:repeat(${states.length},1fr)">${states.map((s, i) =>
  `<i class="${s === true ? "ok" : s === false ? "bad" : ""}${i === on ? " on" : ""}"></i>`).join("")}</div>`;
/* chapter list: names, current index (-1 none) */
PU.chapters = (names, on = -1, kick = "In this video") => `<div class="pu-list pu-card"><div class="pu-kick">${esc(kick)}</div>${names.map((c, i) =>
  `<div class="row ${i < on ? "done" : i === on ? "on" : ""}"><span class="n">${String(i + 1).padStart(2, "0")}</span><span class="dot"></span>${esc(c)}</div>`).join("")}</div>`;
/* ticked list: rows {text, state: true|false|null, side}, on = current index */
PU.ticks = (rows, on = -1, kick = "Checklist") => `<div class="pu-list pu-card"><div class="pu-kick">${esc(kick)}</div>${rows.map((r, i) => {
  const mk = i === on ? "▸" : r.state === true ? "✓" : r.state === false ? "✗" : "○";
  const cls = i === on ? "on" : r.state != null ? "done" : "";
  return `<div class="row ${cls}"><span class="mk ${r.state === true ? "pu-ok" : r.state === false ? "pu-bad" : i === on ? "" : "pu-pend"}">${mk}</span>${esc(r.text)}<span class="s">${esc(r.side || "")}</span></div>`; }).join("")}</div>`;
/* check rows: {label, pass: true|false|null, why} */
PU.checks = (list, kick = "Checks") => `<div class="pu-checks"><div class="pu-kick">${esc(kick)}</div>${list.map(c => {
  const s = c.pass === true ? "pu-ok" : c.pass === false ? "pu-bad" : "pu-pend";
  return `<div class="pu-ck"><span class="ic ${s}">${c.pass === true ? "✓" : c.pass === false ? "✗" : "…"}</span>${esc(c.label)}<span class="why">${c.pass == null ? "" : esc(c.why || "")}</span></div>`; }).join("")}</div>`;
/* one small stat with a thin bar */
PU.stat = (v, unit, label, pct, col) => `<div class="pu-st"><div class="v">${fmt(v, 0)}<small>${esc(unit)}</small></div><div class="k">${esc(label)}</div>
  <div class="mb"><i style="width:${clamp(pct || 0, 0, 100)}%;background:${col}"></i></div></div>`;
/* sparkline of one series over the last `span` seconds, with a dashed limit line */
PU.spark = (ts, vs, now, o = {}) => {
  const W = o.w || 190, H = o.h || 44, span = o.span || 60, lo = o.lo ?? 30, hi = o.hi ?? 100;
  const x = t => W - (now - t) / span * W, y = v => H - 3 - (clamp(v, lo, hi) - lo) / (hi - lo) * (H - 6);
  let p = ""; for (let i = bs(ts, now - span); i < ts.length && ts[i] <= now; i++) if (isNum(vs[i])) p += (p ? "L" : "M") + x(ts[i]).toFixed(1) + "," + y(vs[i]).toFixed(1);
  return `<div class="pu-spark"><div class="k">${esc(o.label || "")}</div><svg width="${W}" height="${H}" style="display:block;background:#161616;border-radius:4px">
    ${o.limit != null ? `<line x1="0" x2="${W}" y1="${y(o.limit)}" y2="${y(o.limit)}" stroke="${css("--bad")}" stroke-width="1.5" stroke-dasharray="6 5"/>` : ""}
    <path d="${p}" fill="none" stroke="${o.color || css("--brand")}" stroke-width="3" stroke-linejoin="round" stroke-linecap="round"/></svg></div>`;
};
/* hardware band. hw: [{name, sub, total, unit, t:[], used, temp, power, busy}] (fields are numbers or series) */
PU.hardware = (hw, now, usedLabel = "used") => `<div class="pu-hw pu-card">${hw.map((h, i) => {
  const c = h.color || color(i), at = f => PU.at(h, f, now), tot = h.total || 32, used = at("used") || 0, u = h.unit || "GB";
  const spark = Array.isArray(h.temp) ? PU.spark(h.t || [], h.temp, now, { label: "Temp · 60 s", limit: h.limit ?? 96, color: c }) : "<div></div>";
  return `<div class="pu-hwr"><div class="lab"><b><i style="background:${c}"></i>${esc(h.name || "GPU " + (i + 1))}</b><span>${esc(h.sub || tot + " " + u)}</span></div>
    ${PU.bar([{ w: used / tot * 100, t: `${esc(usedLabel)} · ${fmt(used, 1)} ${u}` }, { e: 1, t: `free · ${fmt(tot - used, 1)} ${u}` }])}
    <div class="pu-stats">${PU.stat(at("temp"), "°C", "Temp", ((at("temp") || 25) - 25) / 75 * 100, c)}${PU.stat(at("power"), "W", "Power", (at("power") || 0) / (h.maxPower || 250) * 100, c)}
      ${PU.stat(at("busy"), "%", "Busy", at("busy"), c)}${spark}</div></div>`; }).join("")}</div>`;
/* light markdown for streamed answers: headings, bullets, **bold**, `code`, ``` blocks. tail = HTML put at the very end (cursor) */
PU.md = (text, tail = "") => {
  const L = String(text).split("\n"), out = []; let code = false;
  const inl = x => esc(x).replace(/\*\*(.+?)\*\*/g, "<b>$1</b>").replace(/`([^`]+)`/g, '<span class="md-c">$1</span>');
  L.forEach((ln, i) => {
    const last = i === L.length - 1, cur = last ? tail : "", f = /^\s*```\s*([\w+-]*)\s*$/.exec(ln);
    if (f) { if (!code && f[1]) out.push(`<span class="md-lang">${esc(f[1])} code</span>`); code = !code; if (last) out.push(cur); return; }
    if (code) { out.push(`<span class="md-code">${esc(ln) || " "}${cur}</span>`); return; }
    let m;
    if ((m = /^#{1,6}\s+(.*)$/.exec(ln))) out.push(`<span class="md-h">${inl(m[1].replace(/\*\*/g, ""))}${cur}</span>`);
    else if ((m = /^(\s*)[*-]\s+(.*)$/.exec(ln))) out.push(`${m[1]}<span class="md-li">•</span> ${inl(m[2])}${cur}\n`);
    else out.push(`${inl(ln)}${cur}${last ? "" : "\n"}`);
  });
  return out.join("");
};
const cursor = '<span class="pu-cursor"></span>';
const scrollOut = el => el.querySelectorAll(".pu-out").forEach(o => { o.scrollTop = o.scrollHeight; o.classList.toggle("scrolled", o.scrollTop > 0); });

/* ---------- streams: exact token timings, or text + speed ---------- */
/* c: {tokens: [[t, text], ...]} or {output, tok_s, start}; optional prefill {total, tok_s, start} or {total, points: [[t, done], ...]} */
PU.stream = c => {
  let pf = null;
  if (c.prefill) { const p = c.prefill, s = p.start ?? c.start ?? 0;
    pf = { total: p.total, tok_s: p.tok_s, points: p.points || [[s, 0], [s + (p.total && p.tok_s ? p.total / p.tok_s : 0), p.total || 0]] }; }
  let toks = c.tokens;
  if (!toks && c.output != null) { const rate = c.tok_s || 30, t0 = (pf ? pf.points[pf.points.length - 1][0] : c.start || 0) + 0.3;
    const parts = String(c.output).match(/\s*\S{1,4}|\s+/g) || []; let t = t0; toks = parts.map(x => { t += 1 / rate; return [t, x]; }); }
  toks = toks || [];
  const off = [], tt = []; let n = 0; toks.forEach(x => { n += x[1].length; off.push(n); tt.push(x[0]); });
  const text = toks.map(x => x[1]).join(""), first = tt[0] ?? (pf ? pf.points[pf.points.length - 1][0] : c.start || 0), last = tt[tt.length - 1] ?? first;
  return { ...c, pf, text, tt, off, first, last, count: c.count ?? toks.length,
    at(t) {
      const k = bs(tt, t), done = t >= last && k === tt.length;
      let tps = null; if (done && c.tok_s) tps = c.tok_s; else if (k > 3) { const w = Math.min(2, t - first); if (w > 0.2) tps = (k - bs(tt, t - w)) / w; }
      let read = null;
      if (pf) { const p = pf.points, i = p.findIndex(x => x[0] > t);
        read = i === -1 ? p[p.length - 1][1] : i === 0 ? 0 : p[i - 1][1] + (p[i][1] - p[i - 1][1]) * (t - p[i - 1][0]) / (p[i][0] - p[i - 1][0]); }
      return { n: k, text: k ? text.slice(0, off[k - 1]) : "", tps, done, started: k > 0, read,
               reading: !!pf && k === 0 && read < pf.total, readRate: pf ? (k > 0 || done ? pf.tok_s : read / Math.max(0.1, t - pf.points[0][0])) : null };
    } };
};

/* ---------- shared scene frame ---------- */
function frame(d, hasHw) {
  return `<div class="pu-hdr"><span class="t" data-k="title"></span><span class="s" data-k="sub"></span>
    <div class="r">${d.tag ? `<span class="pu-tag">${esc(d.tag)}</span>` : ""}<div class="pu-pill" data-k="pill"></div><div class="pu-clock" data-k="clock"></div></div></div>
    ${hasHw ? '<div data-k="hw"></div>' : ""}
    <div class="pu-body ${hasHw ? "tall" : "full"}"><div class="pu-main" data-k="main"></div><div class="pu-side"><div class="pu-now pu-card" data-k="now"></div><div data-k="list"></div></div></div>
    <div class="pu-foot"><span>${esc(d.footLeft ?? "Real recording · real speed")}</span><span>${esc(d.footRight || "")}</span></div>`;
}
const q = (el, k) => el.querySelector(`[data-k="${k}"]`);
function pill(el, speed) { const p = q(el, "pill"); p.className = "pu-pill " + (speed === 1 ? "live" : "ff"); p.textContent = speed === 1 ? "● REAL TIME" : `▶▶ FAST-FORWARD ${speed}×`; }

/* ---------- scene: title card ---------- */
PU.title = d => ({
  dur: d.dur ?? 4.5,
  html: `<div class="pu-title"><div>
      ${d.kicker ? `<div class="pu-kick">${esc(d.kicker)}</div>` : ""}<h1>${esc(d.title)}</h1>
      ${d.sub ? `<div class="sub">${esc(d.sub)}</div>` : ""}${d.note ? `<div class="note">${esc(d.note)}</div>` : ""}
      ${(d.boxes || []).length ? `<div class="boxes">${d.boxes.map(b => `<div class="pu-card"><div class="pu-kick">${esc(b.kick)}</div><div class="pu-num">${esc(b.num)}<small>${esc(b.unit || "")}</small></div></div>`).join("")}</div>` : ""}
      ${d.foot ? `<div class="foot">${esc(d.foot)}</div>` : ""}</div>
    <div>${(d.chapters || []).length ? PU.chapters(d.chapters, d.chapter ?? -1) : ""}</div></div>`,
  render() {},
});

/* ---------- scene: tokens-per-second showcase ---------- */
PU.speed = d => {
  const chats = (d.chats || []).map(PU.stream), speed = d.speed || 1, hw = d.hardware || [];
  const start = d.start ?? Math.min(...chats.map(c => c.pf ? c.pf.points[0][0] : c.first)), end = d.end ?? Math.max(...chats.map(c => c.last)) + 1.5;
  return {
    dur: (end - start) / speed, html: frame(d, hw.length),
    render(el, vt) {
      const t = start + vt * speed;
      pill(el, speed); q(el, "clock").textContent = d.clock === false ? "" : `${clock(t)} into the run`;
      const st = chats.map(c => c.at(t)), reading = st.findIndex(s => s.reading);
      const phase = reading >= 0 ? "reading the prompt" : st.every(s => s.done) ? "finished" : d.phase || "writing";
      q(el, "title").textContent = `${d.title}${phase ? " · " + phase : ""}`; q(el, "sub").textContent = d.sub ? "· " + d.sub : "";
      if (hw.length) q(el, "hw").innerHTML = PU.hardware(hw, t);
      const main = q(el, "main"); main.style.gridTemplateColumns = `repeat(${chats.length},1fr)`; main.classList.toggle("multi", chats.length > 1);
      main.innerHTML = chats.map((c, i) => {
        const s = st[i], big = c.pf && !s.started, status = s.done ? "finished" : s.started ? "writing" : s.reading ? "reading" : "waiting";
        const num = s.tps != null ? `<div class="pu-num">${fmt(s.tps, 1)}<small>tok/s</small></div><div class="sm">≈ ${fmt(s.tps * 0.75, 0)} words/s</div>`
          : `<div class="pu-num" style="color:var(--text-3)">—</div><div class="sm">${s.reading ? "not writing yet" : ""}</div>`;
        let mid = "";
        if (big) mid = `<div class="pu-read"><div class="pu-num">${fmt(s.read, 0)}<small>tokens</small></div>
            <div class="pu-lbl">of ${fmt(c.pf.total, 0)} · ${esc(c.prefill.note || `≈ ${fmt(Math.round(c.pf.total * 0.75 / 300 / 10) * 10)} pages of text`)}</div>
            ${PU.bar([{ w: s.read / (c.pf.total || 1) * 100, t: "read" }, { e: 1, t: "to go" }], true)}</div>`;
        else if (c.pf) mid = `<div class="pu-readdone">${PU.bar([{ w: 100, t: `prompt read · ${fmt(s.readRate, 0)} tok/s` }])}</div>`;
        return `<div class="pu-chat pu-card"><div class="top"><div class="q"><div class="pu-kick">${esc(c.label || "Chat " + "ABCD"[i])} · ${status}</div>
          <div class="hl">${esc(c.title || "")}</div></div><div class="big">${num}</div></div><div class="div"></div>${mid}
          ${big ? "" : `<div class="pu-out">${PU.md(s.text, s.done || !s.started ? "" : cursor)}</div>`}</div>`;
      }).join("");
      scrollOut(main);
      const act = st.map((s, i) => ({ s, c: chats[i] })).filter(x => x.s.started && !x.s.done), tot = act.reduce((a, x) => a + (x.s.tps || 0), 0);
      let now;
      if (reading >= 0) { const s = st[reading], c = chats[reading];
        now = `<div class="pu-num">${fmt(s.readRate, 0)}<small>tok/s</small></div><div class="pu-lbl">reading speed</div>
          ${PU.bar([{ w: s.read / c.pf.total * 100, t: `${fmt(s.read / c.pf.total * 100, 0)}% read` }, { e: 1, t: "to go" }])}`; }
      else if (st.every(s => s.done)) { const g = chats.map(c => c.count), all = g.reduce((a, b) => a + b, 0);
        now = `<div class="pu-num">${fmt(all)}<small>tokens</small></div><div class="pu-lbl">written</div>
          ${PU.bar(chats.length > 1 ? chats.map((c, i) => ({ w: g[i] / all * 100, t: `${esc(c.label || "Chat " + "ABCD"[i])} · ${fmt(g[i])}`, c: i ? "f2" : "f" })) : [{ w: 100, t: `≈ ${fmt(all * 0.75, 0)} words` }])}`; }
      else { const one = act[0] || { s: st[0], c: chats[0] };
        now = `<div class="pu-num">${tot ? fmt(tot, 0) : "—"}<small>tok/s</small></div><div class="pu-lbl">writing speed</div>
          ${act.length > 1 && tot ? PU.bar(act.map((x, i) => ({ w: (x.s.tps || 0) / tot * 100, t: `${esc(x.c.label || "Chat " + "ABCD"[i])} · ${fmt(x.s.tps, 1)}`, c: i ? "f2" : "f" })))
            : PU.bar([{ w: one.s.n / (one.c.count || 1) * 100, t: "done" }, { e: 1, t: `${fmt(one.s.n)} / ${fmt(one.c.count)} tokens` }])}
          <div class="pu-sum">${tot ? `≈ ${fmt(tot * 0.75, 0)} words/s` : ""}${act.length > 1 ? " · all chats" : ""}</div>`; }
      q(el, "now").innerHTML = `<div class="pu-kick">Right now</div>` + now;
      q(el, "list").innerHTML = (d.chapters || []).length ? PU.chapters(d.chapters, d.chapter ?? -1) : "";
    },
  };
};

/* ---------- scene: checklist test ---------- */
PU.checklist = d => {
  const tests = (d.tests || []).map(x => ({ ...x, checks: x.checks || [] })), hw = d.hardware || [];
  const writeT = d.writeTime || null, checkT = d.checkTime ?? 0.55, holdT = d.holdTime ?? 1.0;
  let t = 0;
  tests.forEach(x => {   /* each test: answer streams, then checks reveal one by one, then a short hold */
    x.s = PU.stream({ output: x.answer || "", tok_s: x.tok_s || 40, start: t });
    x.t0 = t; x.tw = writeT ? t + writeT : x.s.last + 0.2;
    x.tc = x.tw + x.checks.length * checkT; x.t1 = x.tc + holdT; t = x.t1;
    x.pass = x.pass ?? (x.checks.length ? x.checks.every(c => c.pass === true) : null);
  });
  const total = t + 0.5;
  return {
    dur: total, html: frame(d, hw.length),
    render(el, vt) {
      pill(el, 1); q(el, "clock").textContent = d.clock === false ? "" : `${clock(vt)} into the run`;
      const i = tests.findIndex(x => vt < x.t1), ci = i < 0 ? tests.length - 1 : i, cur = tests[ci];
      const s = cur.s.at(vt), shown = cur.checks.map((c, k) => vt >= cur.tw + (k + 1) * checkT ? c : { ...c, pass: null });
      const phase = vt < cur.tw ? "writing" : vt < cur.tc ? "checking" : cur.pass ? "passed" : cur.pass === false ? "failed" : "done";
      q(el, "title").textContent = d.title; q(el, "sub").textContent = d.sub ? "· " + d.sub : `· ${tests.length} tests`;
      if (hw.length) q(el, "hw").innerHTML = PU.hardware(hw, d.hardwareClock ? vt : (hw[0].t || [0])[0] + vt);
      const num = s.tps != null ? `<div class="pu-num">${fmt(s.tps, 1)}<small>tok/s</small></div><div class="sm">≈ ${fmt(s.tps * 0.75, 0)} words/s</div>` : `<div class="pu-num" style="color:var(--text-3)">—</div><div class="sm"></div>`;
      const main = q(el, "main"); main.style.gridTemplateColumns = "1fr";
      main.innerHTML = `<div class="pu-chat pu-card"><div class="top"><div class="q"><div class="pu-kick">Test ${ci + 1} of ${tests.length} · ${phase}</div>
          <div class="hl">${esc(cur.title || cur.name)}</div></div><div class="big">${num}</div></div><div class="div"></div>
        <div class="pu-out">${PU.md(s.text, s.done ? "" : cursor)}</div>${cur.checks.length ? PU.checks(shown) : ""}</div>`;
      scrollOut(main);
      const states = tests.map((x, k) => k < ci || (k === ci && vt >= cur.tc) ? x.pass : null), done = states.filter(x => x != null), ok = done.filter(Boolean).length;
      q(el, "now").innerHTML = `<div class="pu-kick">Score</div><div class="pu-num">${ok}<small>/ ${done.length} passed</small></div><div class="pu-lbl">${done.length === tests.length ? "final" : "so far"}</div>${PU.segs(states, ci)}`;
      q(el, "list").innerHTML = PU.ticks(tests.map((x, k) => ({ text: x.name, state: states[k], side: states[k] != null || k === ci ? (x.seconds != null ? fmt(x.seconds, 1) + " s" : "") : "" })),
        vt < cur.tc ? ci : -1, d.listTitle || "Checklist");
    },
  };
};

/* ---------- scene: results card ---------- */
/* cards: {label, value, unit, note} for numbers, or {label, pass, note} for ✓/✗; summary: [{label, value, unit, note, segs}] */
PU.results = d => ({
  dur: d.dur ?? 7,
  html: `<div class="pu-res"><div class="head">${d.kicker ? `<div class="pu-kick">${esc(d.kicker)}</div>` : ""}${d.tag ? `<span class="pu-tag" style="margin-left:auto">${esc(d.tag)}</span>` : ""}</div>
    <h2>${esc(d.title)}${d.sub ? ` <span>· ${esc(d.sub)}</span>` : ""}</h2>
    ${(d.cards || []).length ? `<div class="pu-grid" style="grid-template-columns:repeat(${d.columns || 4},1fr)">${d.cards.map(c => c.pass !== undefined
      ? `<div class="pu-val pu-card${c.pass === false ? " bad" : ""}"><div class="tick"><span class="ic ${c.pass ? "pu-ok" : c.pass === false ? "pu-bad" : "pu-pend"}">${c.pass ? "✓" : c.pass === false ? "✗" : "–"}</span>${esc(c.label)}</div>${c.note ? `<div class="h">${esc(c.note)}</div>` : ""}</div>`
      : `<div class="pu-val pu-card"><div class="pu-kick">${esc(c.label)}</div><div class="pu-num">${fmt(c.value, c.decimals)}${c.unit ? `<small>${esc(c.unit)}</small>` : ""}</div>${c.note ? `<div class="h">${esc(c.note)}</div>` : ""}</div>`).join("")}</div>` : ""}
    ${(d.summary || []).length ? `<div class="pu-row3">${d.summary.map(c => `<div class="pu-card"><div class="pu-kick">${esc(c.label)}</div><div class="pu-num">${fmt(c.value, c.decimals)}${c.unit ? `<small>${esc(c.unit)}</small>` : ""}</div>
      ${c.segs ? `<div style="margin-top:16px">${PU.segs(c.segs)}</div>` : ""}${c.note ? `<div class="pu-sum" style="margin-top:12px">${esc(c.note)}</div>` : ""}</div>`).join("")}</div>` : ""}
    ${d.status ? `<div class="pu-status pu-card"><span class="${d.status.ok === true ? "pu-ok" : d.status.ok === false ? "pu-bad" : "pu-pend"}" style="font-weight:900">${d.status.ok === true ? "✓" : d.status.ok === false ? "✗" : "–"}</span> ${esc(d.status.label)}</div>` : ""}</div>`,
  render() {},
});

/* ---------- player: chain scenes, fade between them, play or render frames ---------- */
PU.mount = (...scenes) => {
  const stage = document.createElement("div"); stage.className = "pu-stage"; document.body.appendChild(stage);
  let acc = 0;
  const S = scenes.map(sc => { const el = document.createElement("div"); el.className = "pu-scene"; el.innerHTML = sc.html; el.style.display = "none"; stage.appendChild(el);
    const o = { sc, el, v0: acc, dur: sc.dur }; acc += sc.dur; return o; });
  const TOTAL = acc, FADE = 0.45;
  let last = null;
  function renderAt(v) {
    v = clamp(v, 0, TOTAL - 1e-3);
    const cur = S.find(x => v >= x.v0 && v < x.v0 + x.dur) || S[S.length - 1];
    if (cur !== last) { S.forEach(x => x.el.style.display = x === cur ? "block" : "none"); last = cur; }
    const lv = v - cur.v0; cur.sc.render(cur.el, lv);
    cur.el.style.opacity = Math.min(1, lv / FADE, (cur.dur - lv) / FADE).toFixed(3);
  }
  window.renderAt = renderAt; window.TOTAL = TOTAL;
  if (new URLSearchParams(location.search).get("render") === "1") { renderAt(0); window.READY = true; return; }
  const fit = () => stage.style.transform = `scale(${Math.min(innerWidth / 1920, innerHeight / 1080)})`; fit(); addEventListener("resize", fit);
  let t = 0, playing = true, lt = performance.now();
  addEventListener("click", () => playing = !playing);
  addEventListener("keydown", e => { if (e.key === " ") playing = !playing; if (e.key === "ArrowRight") t = Math.min(TOTAL, t + 5); if (e.key === "ArrowLeft") t = Math.max(0, t - 5); });
  const loop = now => { if (playing) t = (t + (now - lt) / 1000) % TOTAL; lt = now; renderAt(t); requestAnimationFrame(loop); };
  requestAnimationFrame(loop);
};

window.PanelUI = PU;
})();
