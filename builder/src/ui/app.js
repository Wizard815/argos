"use strict";
/* Argos UI — plain DOM + fetch, no build step.
   The server parses and rewrites commands; this file only renders and sends edits. */

// ── Icons (lucide-style strokes) ─────────────────────────────
const ICONS = {
  gauge: '<path d="m12 14 4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0"/>',
  plus: '<path d="M5 12h14"/><path d="M12 5v14"/>',
  sliders: '<path d="M21 4h-7M10 4H3M21 12h-9M8 12H3M21 20h-5M12 20H3M14 2v4M8 10v4M16 18v4"/>',
  bookmark: '<path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>',
  play: '<polygon points="6 3 20 12 6 21 6 3"/>',
  chart: '<path d="M3 3v18h18"/><path d="M18 17V9"/><path d="M13 17V5"/><path d="M8 17v-3"/>',
  package: '<path d="m7.5 4.27 9 5.15"/><path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>',
  braces: '<path d="M8 3H7a2 2 0 0 0-2 2v5a2 2 0 0 1-2 2 2 2 0 0 1 2 2v5c0 1.1.9 2 2 2h1"/><path d="M16 21h1a2 2 0 0 0 2-2v-5c0-1.1.9-2 2-2a2 2 0 0 1-2-2V5a2 2 0 0 0-2-2h-1"/>',
  plug: '<path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/>',
  palette: '<circle cx="13.5" cy="6.5" r=".5"/><circle cx="17.5" cy="10.5" r=".5"/><circle cx="8.5" cy="7.5" r=".5"/><circle cx="6.5" cy="12.5" r=".5"/><path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.93 0 1.65-.75 1.65-1.69 0-.44-.18-.84-.44-1.13-.29-.29-.44-.65-.44-1.13a1.64 1.64 0 0 1 1.67-1.67h2c3.05 0 5.55-2.5 5.55-5.55C21.97 6.01 17.46 2 12 2z"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  trash: '<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>',
  copy: '<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  square: '<rect width="14" height="14" x="5" y="5" rx="2"/>',
  database: '<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5V19A9 3 0 0 0 21 19V5"/><path d="M3 12A9 3 0 0 0 21 12"/>',
  layers: '<path d="M12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83Z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65"/><path d="m22 12.65-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>',
  zap: '<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>',
  "file-text": '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M16 13H8M16 17H8M10 9H8"/>',
  "file-code": '<path d="M10 12.5 8 15l2 2.5"/><path d="m14 12.5 2 2.5-2 2.5"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7z"/>',
  x: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  save: '<path d="M15.2 3a2 2 0 0 1 1.4.6l3.8 3.8a2 2 0 0 1 .6 1.4V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M17 21v-7a1 1 0 0 0-1-1H8a1 1 0 0 0-1 1v7"/><path d="M7 3v4a1 1 0 0 0 1 1h7"/>',
  pencil: '<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/>',
  refresh: '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>',
  "arrow-up": '<path d="m5 12 7-7 7 7"/><path d="M12 19V5"/>',
  "arrow-left": '<path d="m12 19-7-7 7-7"/><path d="M19 12H5"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>',
  activity: '<path d="M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2"/>',
  message: '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>',
  cog: '<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>',
  search: '<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>',
  eye: '<path d="M2.06 12.35a1 1 0 0 1 0-.7 10.75 10.75 0 0 1 19.88 0 1 1 0 0 1 0 .7 10.75 10.75 0 0 1-19.88 0"/><circle cx="12" cy="12" r="3"/>',
  minus: '<path d="M5 12h14"/>',
  star: '<polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/>',
  server: '<rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><path d="M6 6h.01M6 18h.01"/>',
  key: '<path d="m21 2-9.6 9.6"/><circle cx="7.5" cy="15.5" r="5.5"/><path d="m15.5 7.5 3 3L22 7l-3-3"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>',
  power: '<path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.77.04"/>',
};

function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "i");
  svg.setAttribute("aria-hidden", "true");
  svg.innerHTML = ICONS[name] || "";
  return svg;
}
function hydrateIcons(root = document) {
  root.querySelectorAll("i[data-icon]").forEach((el) => el.replaceWith(icon(el.dataset.icon)));
}

// ── DOM helpers ──────────────────────────────────────────────
const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

/** h("button", {class: "btn", onclick}, "text", child) — strings become text nodes, never HTML. */
function h(tag, props, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k === "style") el.style.cssText = v;
    else if (k === "dataset") Object.assign(el.dataset, v);
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (["value", "checked", "disabled", "selected", "hidden", "title", "placeholder", "type"].includes(k)) el[k] = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid == null || kid === false) continue;
    el.append(kid instanceof Node ? kid : String(kid));
  }
  return el;
}
// Pages redraw on a timer, so fill() keeps how far the person slid each table: a narrow screen must not snap back.
const SLIDERS = ".table-wrap, .sim-grid, pre";
/** The sliding boxes under el, each with a name that survives a redraw: its card's title and column heads. */
function sliders(el) {
  const seen = {};
  return [...el.querySelectorAll(SLIDERS)].map((x) => {
    const name = [x.className, x.closest(".card")?.querySelector("h2")?.textContent, x.querySelector("thead tr")?.textContent].join("|");
    seen[name] = (seen[name] || 0) + 1;
    return [`${name}|${seen[name]}`, x];
  });
}
const fill = (el, ...kids) => {
  const kept = new Map(sliders(el).filter(([, x]) => x.scrollLeft || x.scrollTop).map(([k, x]) => [k, [x.scrollLeft, x.scrollTop]]));
  el.replaceChildren();
  kids.flat(Infinity).forEach((k) => k != null && k !== false && el.append(k instanceof Node ? k : String(k)));
  if (kept.size) for (const [k, x] of sliders(el)) { const at = kept.get(k); if (at) [x.scrollLeft, x.scrollTop] = at; }
  return el;
};
// A redraw in the middle of a swipe drops the swipe, so the timed pages wait while someone is sliding a table.
let slide = { box: null, until: 0 };
function sliding(e) {
  const box = e.target.closest?.(SLIDERS);
  if (box && box.scrollWidth > box.clientWidth) slide = { box, until: Date.now() + 1500 };
}
for (const type of ["touchstart", "touchmove", "pointerdown", "wheel"]) document.addEventListener(type, sliding, { capture: true, passive: true });
// the glide after the finger lifts; a scroll alone never starts a wait, as fill() scrolls too
document.addEventListener("scroll", (e) => { if (e.target === slide.box && Date.now() < slide.until) slide.until = Date.now() + 1500; }, { capture: true, passive: true });
const slidingIn = (el) => Date.now() < slide.until && el.contains(slide.box);
const iconBtn = (name, title, onclick, cls = "") => h("button", { class: `icon-btn ${cls}`, title, "aria-label": title, onclick }, icon(name));
const btn = (label, onclick, cls = "", iconName = null) => h("button", { class: `btn ${cls}`, onclick }, iconName && icon(iconName), label);

function debounce(fn, ms) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}

/** A text input that is also a dropdown: click or ▾ lists the choices, typing filters them, any typed value is kept.
 *  options() -> [string | {value, label?, sub?}]. Picking one sets the value and fires "change". Returns the wrapper. */
function attachCombo(input, options) {
  input.setAttribute("autocomplete", "off");
  input.removeAttribute("list");
  const wrap = h("div", { class: "combo" });
  if (input.parentNode) input.replaceWith(wrap);
  const toggle = h("button", { type: "button", class: "combo-btn", tabindex: "-1", "aria-label": "Show choices" }, "▾");
  const list = h("div", { class: "combo-list", role: "listbox", hidden: true });
  wrap.append(input, toggle, list);
  let items = [], active = -1, all = false;
  const render = () => {
    const q = all ? "" : input.value.trim().toLowerCase();
    items = options().map((o) => (typeof o === "string" ? { value: o } : o))
      .filter((o) => !q || `${o.value} ${o.label || ""} ${o.sub || ""}`.toLowerCase().includes(q)).slice(0, 300);
    fill(list, items.length ? items.map((o, i) => h("div", { class: `combo-item${i === active ? " on" : ""}`, role: "option",
      onmousedown: (e) => { e.preventDefault(); if (o.action) { o.action(); active = -1; render(); } else pick(o); } },
      h("span", {}, o.label || o.value || "default"), o.sub ? h("span", { class: "muted mono-sm" }, o.sub) : null))
      : h("div", { class: "combo-empty" }, input.value ? "No match. Press Enter to keep what you typed." : "Nothing to choose from yet."));
    const on = list.querySelector(".on");
    if (on) on.scrollIntoView({ block: "nearest" });
  };
  const open = (everything) => { all = everything; active = -1; render(); list.hidden = false; };
  const close = () => { list.hidden = true; };
  const pick = (o) => { input.value = o.value; close(); input.dispatchEvent(new Event("change", { bubbles: true })); };
  input.addEventListener("focus", () => open(true));
  input.addEventListener("input", () => open(false));
  input.addEventListener("blur", () => setTimeout(close, 150));
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (list.hidden) open(true);
      active = Math.max(0, Math.min(items.length - 1, active + (e.key === "ArrowDown" ? 1 : -1)));
      render(); e.preventDefault();
    } else if (e.key === "Enter") {
      if (!list.hidden && active >= 0 && items[active]) {
        e.preventDefault();
        if (items[active].action) { items[active].action(); active = -1; render(); } else pick(items[active]);
      } else close();
    } else if (e.key === "Escape") close();
  });
  toggle.addEventListener("mousedown", (e) => { e.preventDefault(); if (list.hidden) { input.focus(); open(true); } else close(); });
  return wrap;
}

/** Re-render a container without losing focus on the input the user moved to. */
function keepFocus(fn) {
  const a = document.activeElement;
  const key = a && a.dataset ? a.dataset.fk : null;
  const sel = key && "selectionStart" in a ? [a.selectionStart, a.selectionEnd] : null;
  fn();
  if (!key) return;
  const b = document.querySelector(`[data-fk="${CSS.escape(key)}"]`);
  if (b && b !== a) { b.focus(); if (sel && "setSelectionRange" in b) try { b.setSelectionRange(...sel); } catch (e) { /* number inputs */ } }
}

// ── API / feedback ───────────────────────────────────────────
// Every call gets a deadline. Without one, a request that never answers leaves a
// button looking dead - which is exactly how a stuck app reads from the outside.
// A call that is legitimately slow (a benchmark, a load measurement) passes 0.
const API_TIMEOUT_MS = 180000;

// The server's clock against this browser's, in seconds (server - browser), from each response's Date header.
// Every "ago" counts from the server's time: a browser or server clock set wrong (UTC read as local) would
// otherwise make what just happened read "4h ago".
let CLOCK_SKEW = 0;
const serverNow = () => Date.now() / 1000 + CLOCK_SKEW;
function noteServerClock(res) {
  const d = Date.parse(res.headers.get("Date") || "");
  if (!Number.isFinite(d)) return;
  const skew = (d - Date.now()) / 1000;
  // the header has whole seconds and the reply took time: only a real difference counts
  CLOCK_SKEW = Math.abs(skew) < 3 ? 0 : skew;
  const warn = document.getElementById("clockWarn");
  if (warn) {
    warn.hidden = Math.abs(skew) < 120;
    if (!warn.hidden) {
      const hrs = Math.abs(skew) / 3600;
      warn.textContent = `⚠ clocks differ by ${hrs >= 1 ? `${hrs.toFixed(1)} h` : `${Math.round(Math.abs(skew) / 60)} min`}`;
      warn.title = `The Argos server's clock is ${skew > 0 ? "ahead of" : "behind"} this computer's by ${Math.round(Math.abs(skew) / 60)} minutes. "Ago" times count from the server's clock, so they stay right; set both clocks to the real time (NTP) to fix the cause.`;
    }
  }
}
async function api(method, path, body, timeoutMs = API_TIMEOUT_MS) {
  const opts = { method, headers: {} };
  if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
  const ctl = new AbortController();
  const timer = timeoutMs > 0 ? setTimeout(() => ctl.abort(), timeoutMs) : null;
  if (timer) opts.signal = ctl.signal;
  let res;
  try {
    res = await fetch(path, opts);
    noteServerClock(res);
  } catch (e) {
    if (e && e.name === "AbortError") {
      throw new Error(`${method} ${path} did not answer within ${Math.round(timeoutMs / 1000)}s. The app is busy or stuck — a restart usually clears it.`);
    }
    throw e;
  } finally {
    if (timer) clearTimeout(timer);
  }
  const isJson = (res.headers.get("content-type") || "").includes("json");
  const data = isJson ? await res.json() : await res.text();
  if (res.status === 401 && isJson && data.login) {  // logged out (a password set or changed): log in, then back here
    location.href = `/login?next=${encodeURIComponent("/" + location.hash)}`;
    throw new Error("log in to Argos first");
  }
  if (!res.ok || (isJson && data.ok === false)) throw new Error((isJson && data.error) || `${res.status} ${res.statusText}`);
  return data;
}

function toast(msg, kind = "") {
  const t = h("div", { class: `toast ${kind}`, role: kind === "err" ? "alert" : "status" }, msg);
  $("#toasts").append(t);
  setTimeout(() => t.remove(), kind === "err" ? 6000 : 3200);
}
const fail = (e) => toast(e.message || String(e), "err");

function modal(title, body, actions = [], onClose = null) {
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    back.remove();
    document.removeEventListener("keydown", onKey);
    if (onClose) onClose();
  };
  const onKey = (e) => { if (e.key === "Escape") close(); };
  const back = h("div", { class: "modal-back", onclick: (e) => { if (e.target === back) close(); } },
    h("div", { class: "modal", role: "dialog", "aria-modal": "true", "aria-label": title },
      h("header", {}, h("h3", {}, title), iconBtn("x", "Close", () => close(), "ghost")),
      h("div", { class: "body" }, body),
      actions.length ? h("footer", {}, actions.map((a) => btn(a.label, () => a.run(close), a.cls || "", a.icon))) : null));
  document.addEventListener("keydown", onKey);
  document.body.append(back);
  return close;
}
function confirmBox(message, okLabel = "Delete") {
  return new Promise((resolve) => {
    let yes = false;
    modal("Confirm", h("p", { style: "margin:0" }, message), [
      { label: "Cancel", run: (close) => close() },
      { label: okLabel, cls: "danger", run: (close) => { yes = true; close(); } },
    ], () => resolve(yes));
  });
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch (e) { // plain-http LAN access has no clipboard API
    const ta = h("textarea", { style: "position:fixed;opacity:0" }, text);
    document.body.append(ta); ta.select(); document.execCommand("copy"); ta.remove();
  }
  toast("Copied.", "ok");
}

// ── Formatting ───────────────────────────────────────────────
const DASH = "—";
function num(v, digits = 1) {
  if (v == null || v === "" || Number.isNaN(Number(v))) return DASH;
  return Number(v).toLocaleString(undefined, { maximumFractionDigits: digits });
}
function ago(ts) {
  if (!ts) return DASH;
  const s = serverNow() - ts;
  if (s < 45) return "just now";
  if (s < 3600) return `${Math.round(s / 60)}m ago`;
  if (s < 86400) return `${Math.round(s / 3600)}h ago`;
  if (s < 86400 * 7) return `${Math.round(s / 86400)}d ago`;
  return new Date(ts * 1000).toLocaleDateString();
}
function uptime(ts) {
  const s = Math.max(0, Math.round(serverNow() - ts));
  return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}
function settingChips(s) {
  if (!s) return [];
  const out = [];
  if (s.ctx_size ?? s.n_ctx) out.push(`ctx ${s.ctx_size ?? s.n_ctx}`);
  if (s.n_gpu_layers ?? s.gpu_layers) out.push(`ngl ${s.n_gpu_layers ?? s.gpu_layers}`);
  const fa = s.flash_attn ?? s.flash_attention;
  if (fa) out.push(`fa ${fa}`);
  const k = s.cache_type_k, v = s.cache_type_v;
  if (k || v) out.push(`kv ${k || "f16"}/${v || "f16"}`);
  if (s.mmap === false || s.mmap === 0) out.push("no-mmap");
  if (s.mmproj || s.mmproj_file) out.push("vision");
  if (s.spec_type) out.push(s.spec_type);
  if (s.load_mode) out.push(`lm ${s.load_mode}`);
  if (s.model_draft || s.draft_model) out.push("draft");
  return out.map((c) => h("span", { class: "chip" }, c));
}

const SAFE_TOKEN = /^[\w@%+=:,./${}-]+$/;
const shq = (t) => (t !== "" && SAFE_TOKEN.test(t) ? t : `'${String(t).replace(/'/g, `'\\''`)}'`);

const PATH_FLAGS = new Set(["model", "mmproj", "model-draft"]);
const dq = (t) => (t && !/["$`\\]/.test(t) ? `"${t}"` : shq(t));

/** Syntax-highlighted command from a parse result (paths double-quoted in Odysseus format). */
function renderCommand(parsed, multiline) {
  const odysseus = parsed.format === "odysseus";
  const out = [];
  const sep = () => out.push(multiline ? h("span", { class: "tk-cont" }, " \\\n  ") : " ");
  Object.entries(parsed.env || {}).forEach(([k, v]) => out.push(h("span", { class: "tk-env" }, k), "=", h("span", { class: "tk-str" }, shq(v)), " "));
  // Settings → Always set: added at launch and export, shown faint because the profile does not hold them
  const ALWAYS = "From Settings → Always set: added when this runs, not saved in the profile";
  const PRESET = `From the env preset${(parsed.presets_linked || []).length > 1 ? "s" : ""} ${(parsed.presets_linked || []).map((p) => p.name).join(", ")}: added when this runs; edit the preset to change every model linked to it`;
  Object.entries(parsed.preset_env || {}).forEach(([k, v]) => out.push(h("span", { class: "tk-always", title: PRESET },
    h("span", { class: "tk-env" }, k), "=", h("span", { class: "tk-str" }, shq(v))), " "));
  Object.entries(parsed.always_env || {}).forEach(([k, v]) => out.push(h("span", { class: "tk-always", title: ALWAYS },
    h("span", { class: "tk-env" }, k), "=", h("span", { class: "tk-str" }, shq(v))), " "));
  out.push(h("span", { class: "tk-prog" }, shq(parsed.program)));
  const arg = (a) => {
    const parts = [];
    if (a.flag) parts.push(h("span", { class: "tk-flag" }, a.flag));
    if (a.value != null) {
      if (a.flag) parts.push(" ");
      const text = odysseus && PATH_FLAGS.has(a.name) ? dq(a.value) : shq(a.value);
      parts.push(h("span", { class: /^-?\d+(\.\d+)?$/.test(a.value) ? "tk-num" : "tk-str" }, text));
    }
    return parts;
  };
  for (const a of parsed.args || []) { sep(); out.push(...arg(a)); }
  for (const a of parsed.preset_args || []) { sep(); out.push(h("span", { class: "tk-always", title: PRESET }, ...arg(a))); }
  for (const a of parsed.always_args || []) { sep(); out.push(h("span", { class: "tk-always", title: ALWAYS }, ...arg(a))); }
  return out;
}

/** Groups that start closed. Only the groups you open are remembered, and renderTable builds no rows for a
 *  closed group, so a long list shows its group names and counts and nothing else until one is opened. */
function openGroups(storeKey) {
  let open;
  try { open = new Set(JSON.parse(localStorage.getItem(storeKey) || "[]")); } catch { open = new Set(); }
  const save = () => { try { localStorage.setItem(storeKey, JSON.stringify([...open])); } catch { /* private window */ } };
  return {
    collapsed: { has: (k) => !open.has(k) },
    toggle(k) { open.has(k) ? open.delete(k) : open.add(k); save(); },
    openAll(keys) { keys.forEach((k) => open.add(k)); save(); },
    closeAll() { open.clear(); save(); },
  };
}
const ALL_OPEN = { has: () => false };  // while searching, every match is shown

/** Sortable table. cols: [{key, label, num?, sort?(row), cell(row)}]; opts: {onRow(row), rowClass(row)} */
/** A model id as Argos shows it: a profile <base>--<label> by its label (what apps see too), a multi_model copy
 * <id>--mmN as "<label> · copy N". The full id is kept in titles and values. */
function mname(id) {
  const s = String(id || "");
  const copy = s.match(/^(.*)--mm(\d+)$/);
  if (copy) return `${mname(copy[1])} · copy ${copy[2]}`;
  const at = s.indexOf("--");
  return at > 0 && at + 2 < s.length ? s.slice(at + 2) : s;
}

function renderTable(table, cols, rows, state, emptyMsg, opts = {}) {
  if (state.key) {
    const col = cols.find((c) => c.key === state.key);
    const get = col.sort || ((r) => r[col.key]);
    rows = rows.slice().sort((a, b) => {
      const x = get(a), y = get(b);
      const cmp = x == null ? 1 : y == null ? -1 : typeof x === "number" ? x - y : String(x).localeCompare(String(y));
      return state.asc ? cmp : -cmp;
    });
  }
  const head = h("tr", {}, cols.map((c) => h("th", {
    class: [c.num && "num", c.key && "sortable", state.key === c.key && "sorted", state.key === c.key && state.asc && "asc"].filter(Boolean).join(" "),
    onclick: c.key ? () => { state.asc = state.key === c.key ? !state.asc : false; state.key = c.key; renderTable(table, cols, rows, state, emptyMsg, opts); } : null,
  }, c.label)));
  const rowEl = (r) => h("tr", {
    class: [opts.onRow && "clickable", opts.rowClass && opts.rowClass(r)].filter(Boolean).join(" "),
    onclick: opts.onRow ? (e) => { if (!e.target.closest("button, a, input, select")) opts.onRow(r); } : null,
  }, cols.map((c) => { const v = c.cell(r); return v instanceof HTMLTableCellElement ? v : h("td", { class: c.num ? "num" : "" }, v); }));
  // opts.subRows(r): rows shown under it (an expanded model's files), [] when closed
  const withSubs = (r) => [rowEl(r), ...(opts.subRows ? opts.subRows(r) || [] : [])];
  let body;
  if (!rows.length) body = [h("tr", {}, h("td", { colspan: cols.length }, h("div", { class: "empty" }, emptyMsg)))];
  else if (opts.group) {
    // a tree: a header row per group ({key, label}) that collapses its rows; rows keep the column sort inside a group
    const groups = new Map();
    rows.forEach((r) => { const g = opts.group(r); if (!groups.has(g.key)) groups.set(g.key, { ...g, rows: [] }); groups.get(g.key).rows.push(r); });
    const list = [...groups.values()];
    if (opts.groupOrder) list.sort(opts.groupOrder);
    body = list.flatMap((g) => {
      const closed = !!(opts.collapsed && opts.collapsed.has(g.key));
      const headRow = h("tr", { class: `group-row${closed ? " closed" : ""}`, title: closed ? "Show this group" : "Hide this group",
        onclick: (e) => { if (!e.target.closest("button, a, input, select") && opts.onToggle) opts.onToggle(g.key); } },
        h("td", { colspan: cols.length }, h("span", { class: "group-caret" }, closed ? "▸" : "▾"), h("span", { class: "group-name" }, g.label),
          h("span", { class: "group-count" }, String(g.rows.length)), opts.groupExtra ? opts.groupExtra(g) : null));
      return [headRow, ...(closed ? [] : g.rows.flatMap(withSubs))];
    });
  } else body = rows.flatMap(withSubs);
  fill(table, h("thead", {}, head), h("tbody", {}, body));
}

/** A small menu under a button: [{label, icon, run, danger}] (null entries are skipped). Closes on pick, outside click or Escape. */
function popMenu(anchor, items) {
  document.querySelectorAll(".pop-menu").forEach((m) => m.remove());
  const r = anchor.getBoundingClientRect();
  const menu = h("div", { class: "pop-menu", role: "menu" }, items.filter(Boolean).map((it) =>
    h("button", { class: `pop-item${it.danger ? " danger" : ""}`, role: "menuitem", onclick: () => { close(); it.run(); } }, it.icon ? icon(it.icon) : null, it.label)));
  const close = () => { menu.remove(); document.removeEventListener("pointerdown", outside, true); document.removeEventListener("keydown", esc); };
  const outside = (e) => { if (!menu.contains(e.target) && e.target !== anchor) close(); };
  const esc = (e) => { if (e.key === "Escape") close(); };
  document.body.append(menu);
  const w = menu.offsetWidth, hgt = menu.offsetHeight;
  menu.style.left = `${Math.max(8, Math.min(r.right - w, innerWidth - w - 8))}px`;
  menu.style.top = `${r.bottom + 4 + hgt > innerHeight ? Math.max(8, r.top - hgt - 4) : r.bottom + 4}px`;
  document.addEventListener("pointerdown", outside, true);
  document.addEventListener("keydown", esc);
  return close;
}

// ── State & router ───────────────────────────────────────────
const lsGet = (k) => { try { return localStorage.getItem(k); } catch (e) { return null; } };
const lsSet = (k, v) => { try { localStorage.setItem(k, v); } catch (e) { /* ignore */ } };
const S = {
  view: "builder",
  profiles: [], models: [], catalog: [], launches: [], runs: [], best: [], env: [], integrations: null,
  settings: null, library: null, downloads: [],
  sel: lsGet("argos.sel") || null,  // selected launch id in the playground (kept across a refresh)
  lastBench: {},        // launch id -> last recorded run
};
const VIEWS = { overview: "Overview", builder: "Builder", models: "Models", profiles: "Profiles", playground: "Playground", perf: "Benchmarks",
  schedule: "Schedule", inventory: "Inventory", serverlogs: "Logs", logs: "Usage", assistant: "Assistant", env: "Flags", servers: "Engines", cluster: "Nodes", callers: "Callers", integrations: "Odysseus", settings: "Settings" };
// Data a page needs is fetched when the page is first opened, once, not by every load of the app.
const _once = {};
function once(key, fn) {
  if (!_once[key]) _once[key] = Promise.resolve(fn()).catch((e) => { delete _once[key]; throw e; });
  return _once[key];
}
const ensureBuilderData = () => Promise.all([
  once("library", loadLibrary), once("catalog", loadCatalog), once("integrations", loadIntegrations), once("traits", loadSeen),
]).catch(() => {});
const onShow = {
  overview: () => loadOverview(),
  builder: () => { ensureBuilderData(); loadServed(); },
  models: () => { loadLibrary(); loadCatalog(); loadDownloads(); if ($('.tabs[data-tabs=models] button[data-pane="loras"]').classList.contains("on")) loadLoraTab();
    if ($('.tabs[data-tabs=models] button[data-pane="convert"]').classList.contains("on")) loadConvertTab();
    if ($('.tabs[data-tabs=models] button[data-pane="train"]').classList.contains("on")) loadTrainTab(); },
  profiles: () => { ensureBuilderData(); renderProfiles(); },
  perf: () => loadPerf(),
  schedule: () => { loadSchedule(); loadLive(); },
  inventory: () => loadInventory(),
  logs: () => loadLogs(),
  serverlogs: () => { loadServerLogs(true); loadGpuProcs(); loadRunLogs(); },
  assistant: () => loadAssistant(),
  env: () => loadEnv(),
  servers: () => { loadServers(); if (lsGet("argos.tab.servers") === "local") loadLocal(); },
  cluster: () => loadNodes(),
  integrations: () => loadIntegrations(),
  callers: () => loadCallers(),
  settings: () => loadSettings().then(renderSettings).then(loadIntegrations).then(() => {
    const pane = $(".tabs[data-tabs=settings] button.on")?.dataset.pane;
    if (pane === "assistant") loadSettingsAssistant();
    else if (pane === "security") loadSecurity();
    else if (pane === "gateway") loadGateway();
    else if (pane === "mcp") loadMcp();
    else if (pane === "providers") loadProviders();
    else if (pane === "addons") loadAddons();
  }),
  playground: () => {
    if (!S.library) loadLibrary().then(fillProfileSelect); else fillProfileSelect();
    renderLaunches(); pollSelected(true);
    (S.settings ? Promise.resolve() : loadSettings()).then(applyPlaygroundTabs).catch(() => {}).then(() => {
      const pane = $(".tabs[data-tabs=playground] button.on")?.dataset.pane;
      if (pane === "bench") loadBenchTab();
      else if (pane === "checklists") loadChecklistsTab();
    });
  },
};

// Every page switch is a browser history entry, so Back and Forward move between the pages you visited.
// Pages are only shown and hidden (nothing reloads), so the Builder's unsaved command is still there when you
// come back to it. `replace` is for the first page after a load, which must not add an entry of its own.
function show(view, { replace = false } = {}) {
  // #images?pic=<id>&kind=<workflow>: a view can be opened with arguments (another app's link); they are read once
  const q = view.indexOf("?");
  S.viewArgs = new URLSearchParams(q >= 0 ? view.slice(q + 1) : "");
  if (q >= 0) { view = view.slice(0, q); replace = true; }
  if (view === "catalog") view = "models";
  if (!VIEWS[view]) view = "builder";
  S.view = view;
  $$(".view").forEach((v) => v.classList.toggle("active", v.id === `view-${view}`));
  $$(".nav-item[data-view]").forEach((b) => b.classList.toggle("active", b.dataset.view === view));
  $("#topTitle").textContent = VIEWS[view];
  document.body.classList.remove("nav-open");
  if (location.hash !== `#${view}`) history[replace ? "replaceState" : "pushState"](null, "", `#${view}`);
  onShow[view]?.();
}

// ── Shared data ──────────────────────────────────────────────
// ── Profiles: which server they run on ──────────────────────
// Like the server select in Odysseus' Cookbook: Local, or one of the SSH servers from Servers. It is the
// default server, so the engine's copies of the profiles follow it too.
async function loadProfileServer() {
  const sel = $("#pServer");
  if (!sel) return;
  let list;
  try { list = (await api("GET", "/api/servers")).servers; } catch (e) { return; }
  const colorOf = (s, i) => s.color || (s.kind === "local" ? "#bd93f9" : svAuto(i));
  fill(sel, list.map((s, i) => h("option", { value: String(s.id), style: `color:${colorOf(s, i)}` }, `● ${s.name}`)));
  const cur = list.find((s) => s.is_default) || list[0];
  if (cur) { sel.value = String(cur.id); sel.style.color = colorOf(cur, list.indexOf(cur)); }
  sel.onchange = async () => {
    const s = list.find((x) => String(x.id) === sel.value);
    try {
      await api("POST", `/api/servers/${sel.value}/default`);
      await kvServers(true); renderKvWarn();
      sel.style.color = colorOf(s, list.indexOf(s));
      toast(s.kind === "local" ? "Profiles run the way your base models do." : `Profiles now launch on ${s.name}. Models already running stay where they are.`, "ok");
    } catch (e) { fail(e); loadProfileServer(); }
  };
}

// What a client asks for: the model's own name runs its default command; a profile is the variant
// <model>--<label>. "serve" makes the plain name run this profile, so a client like Hermes that asks for
// the model gets it; the copy button gives the variant's own name for a client that can ask for that.
async function loadServed() {
  try { S.served = (await api("GET", "/api/profiles/served")).profiles; } catch (e) { S.served = {}; }
  if (S.view === "profiles") renderProfiles();
  renderBuilderDefault();
  renderModelDefaults();
}

// One row per model that has profiles: what a client asking for the model's own name gets. The profiles
// stay listed under their own names for one-offs; this only decides the plain name.
async function setModelDefault(model, profileId) {
  const list = Object.entries(S.served || {}).filter(([, v]) => v.model === model);
  const current = list.find(([, v]) => v.serving);
  try {
    if (profileId) await api("PUT", `/api/profiles/${encodeURIComponent(profileId)}/serve`, { on: true });
    else if (current) await api("PUT", `/api/profiles/${encodeURIComponent(current[0])}/serve`, { on: false });
    const p = S.profiles.find((x) => x.profile_id === profileId);
    toast(profileId ? `Requests for ${model} now run “${p ? p.name : profileId}”.` : `Requests for ${model} run its own command again.`, "ok");
  } catch (e) { fail(e); }
  loadServed();
}
function renderModelDefaults() {
  const box = $("#pDefaults");
  if (!box) return;
  const byModel = new Map();
  for (const [pid, v] of Object.entries(S.served || {})) {
    if (!byModel.has(v.model)) byModel.set(v.model, []);
    byModel.get(v.model).push({ pid, ...v, p: (S.profiles || []).find((x) => x.profile_id === pid) });
  }
  if (!byModel.size) {
    return fill(box, h("div", { class: "card" }, h("div", { class: "empty" },
      "No profiles yet. Save one in the Builder; then pick it here as its model's default.")));
  }
  const rows = [...byModel.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([model, list]) => {
    const on = list.find((x) => x.serving);
    const sel = h("select", { "aria-label": `Default profile for ${model}`, style: "width:auto;max-width:320px",
      onchange: (e) => setModelDefault(model, e.target.value) },
      h("option", { value: "" }, "Model's own command"),
      list.sort((a, b) => (a.p?.name || a.pid).localeCompare(b.p?.name || b.pid))
        .map((x) => h("option", { value: x.pid }, x.p ? x.p.name : x.variant)));
    sel.value = on ? on.pid : "";
    return h("tr", {}, h("td", { class: "strong mono-sm" }, model), h("td", {}, sel),
      h("td", { class: "muted mono-sm" }, on ? `runs ${on.variant}` : "no profile: the model's own command"));
  });
  fill(box, h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Model defaults"), h("span", { class: "spacer" }),
    h("span", { class: "hint" }, "what a client asking for the model's own name gets · its profiles stay listed for one-offs")),
  h("div", { class: "table-wrap" }, h("table", { class: "dense" },
    h("thead", {}, h("tr", {}, h("th", {}, "Model (the name clients ask for)"), h("th", {}, "Default profile"), h("th", {}, ""))),
    h("tbody", {}, rows)))));
}
function servedCell(p) {
  const v = (S.served || {})[p.profile_id];
  if (!v) return h("span", { class: "muted", title: "the engine has not got this profile yet" }, DASH);
  const toggle = async () => {
    try {
      await api("PUT", `/api/profiles/${p.profile_id}/serve`, { on: !v.serving });
      toast(v.serving ? `Requests for ${v.model} run its own command again.` : `Requests for ${v.model} now run “${p.name}”.`, "ok");
    } catch (e) { fail(e); }
    loadServed();
  };
  // the switch and the copy button on top, the name a client asks for under them: one narrow column
  return h("div", { style: "max-width:160px" },
    h("span", { class: "row", style: "gap:6px;flex-wrap:nowrap;align-items:center" },
      h("button", { type: "button", class: `chip${v.serving ? " on" : ""}`, onclick: toggle,
        title: v.serving ? `Requests for ${v.model} run this profile. Click to go back to the model's own command.`
          : `Make requests for ${v.model} run this profile (a client asking for the model gets these settings)` }, v.serving ? "serving" : "serve"),
      iconBtn("copy", "Copy the name to ask for", () => copyText(v.variant), "ghost")),
    h("div", { class: "cell-sub mono-sm", style: "word-break:break-all;white-space:normal;overflow:visible", title: `Ask for this name to get this profile: ${v.variant}` }, v.variant));
}

async function loadProfiles() {
  loadProfileServer();
  loadServed();
  S.profiles = (await api("GET", "/api/profiles")).profiles;
  // sizes come separately: they read model headers, and the list must not wait for that
  api("GET", "/api/profiles/estimates").then((r) => { S.profileEst = r.estimates; if (S.view === "profiles") renderProfiles(); }).catch(() => {});
  $("#navProfiles").textContent = S.profiles.length || "";
  fillImportSelect();
  fillProfileSelect();
  if (S.view === "profiles") renderProfiles();
}
async function loadModels() {
  S.models = (await api("GET", "/api/models")).models;
  fill($("#modelList"), S.models.map((m) => h("option", { value: m })));
}
/** Settings → General → Features. Shown: off hides it on the page only. Working: off skips it on every request
 * (features.py), whatever its own settings say. */
const feat = (k) => ((S.settings || {}).features || {})[k] !== false;
const featOn = (k) => ((S.settings || {}).enabled || {})[k] !== false;
const FEATURES = [
  ["temperature", "Temperature per profile", "Profiles → Temperature", "Apps' requests are sent with the temperature they ask for; your per-profile settings are kept for later. Sweeps still run."],
  ["app_rules", "Rules per app", "Settings → Security → Apps through each key", "Only the key's own rules apply. Apps are still told apart (the loop guard, the waiting line) and listed."],
  ["budgets", "Dollar budgets", "keys, apps, provider prices", "No request is refused for money. What each one cost is still counted."],
  ["mcp_tools", "MCP tool rules and call log", "keys, apps, Settings → MCP", "Every tool of the MCP servers a key may use is offered and callable; calls are not logged."],
  ["retries", "Retries and cooldown", "Settings → Gateway", "A failed request is not tried again, and nothing rests."],
  ["formats", "API formats", "Settings → Gateway", "/v1/responses and /v1/messages go to the model as they are (llama-server answers both; cloud models may not)."],
  ["traces", "Request traces", "Settings → Gateway", "Nothing is sent."],
];
/** A pill for a card whose feature is turned off, so its settings are not mistaken for live ones. */
const offPill = (k) => featOn(k) ? null : h("span", { class: "pill warn", title: "Settings → General → Features" }, "off: not used");
function featuresCard() {
  const rows = FEATURES.map(([k, label, where, offText]) => {
    const work = h("input", { type: "checkbox", checked: featOn(k), "aria-label": `${label} working` });
    const show = h("input", { type: "checkbox", checked: feat(k), "aria-label": `${label} shown` });
    const note = h("div", { class: "hint", style: "margin:2px 0 0" });
    const paint = () => { note.textContent = work.checked ? "" : `Off: ${offText}`; note.hidden = work.checked; };
    work.addEventListener("change", paint); paint();
    return { k, work, show, tr: h("tr", {}, h("td", {}, h("strong", {}, label), h("div", { class: "muted mono-sm" }, where), note),
      h("td", { style: "text-align:center" }, work), h("td", { style: "text-align:center" }, show)) };
  });
  const save = async () => {
    const en = {}, sh = {};
    rows.forEach((r) => { en[r.k] = r.work.checked; sh[r.k] = r.show.checked; });
    try {
      await api("PUT", "/api/settings/enabled", en); await api("PUT", "/api/settings/features", sh);
      await loadSettings(); toast("Saved: it applies to the next request.", "ok");
    } catch (e) { fail(e); }
  };
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Features"), h("span", { class: "spacer" }), btn("Save", save, "sm primary", "save")),
    h("p", { class: "hint" }, "Working: off turns the feature off on every request, whatever its own settings say; on brings them back as they were. Shown: off only hides it on these pages, so it keeps working if Working is ticked."),
    h("div", { class: "table-wrap" }, h("table", {}, h("thead", {}, h("tr", {}, h("th", {}, "Feature"), h("th", { style: "text-align:center" }, "Working"), h("th", { style: "text-align:center" }, "Shown"))),
      h("tbody", {}, rows.map((r) => r.tr)))));
}
function applyFeatureTabs() {
  const bar = $(".tabs[data-tabs=profiles]"), b = bar && bar.querySelector('button[data-pane="temps"]');
  if (!b) return;
  b.style.display = feat("temperature") ? "" : "none";
  if (!feat("temperature") && b.classList.contains("on")) bar.querySelector('button[data-pane="list"]').click();
}
/** The Playground's optional tabs follow Settings → Playground: off hides the tab (and leaves it if open). */
function applyPlaygroundTabs() {
  const on = ((S.settings || {}).playground || {}).llama_bench !== false;
  const bar = $(".tabs[data-tabs=playground]"), b = bar && bar.querySelector('button[data-pane="bench"]');
  if (!b) return;
  b.style.display = on ? "" : "none";
  if (!on && b.classList.contains("on")) bar.querySelector('button[data-pane="server"]').click();
}
async function loadSettings() {
  S.settings = (await api("GET", "/api/settings")).settings;
  applyFeatureTabs();
  return S.settings;
}
async function loadCatalog() {
  S.catalog = (await api("GET", "/api/catalog")).files;
  let helpers = { mmproj: [], mtp: [] };
  try { helpers = (await api("GET", "/api/library/helpers")).files; } catch (e) { /* the catalog alone */ }
  const root = (S.settings && S.settings.paths && S.settings.paths.models_dir) || "";
  const abs = (p) => (root ? `${root.replace(/[\\/]$/, "")}/${p}` : p);
  for (const kind of ["mmproj", "draft"]) {
    fill($(`#list-${kind}`), S.catalog.filter((f) => f.kind === kind && f.file_path)
      .map((f) => h("option", { value: f.file_path }, `${f.base_model} · ${f.name}`)),
      (kind === "draft" ? helpers.mtp : helpers.mmproj).map((p) => h("option", { value: abs(p) }, kind === "draft" ? `MTP head · ${p}` : p)));
  }
  if (S.view === "models") renderCatalog();
}
async function loadIntegrations() {
  try {
    S.integrations = await api("GET", "/api/integrations");
  } catch (e) { fail(e); return; }
  fillImportSelect();
  if (S.view === "integrations") { await loadOdyStatus(); renderIntegrations(); }
}
function importSources() {
  const i = S.integrations || {};
  return [
    ["Saved profiles", S.profiles.map((p) => ({ name: p.name, base_model: p.base_model, command: p.launch_command, source: p.source || "profile", profileId: p.profile_id }))],
    ["Odysseus cookbook", (i.odysseus && i.odysseus.commands) || []],
  ];
}
/** The model a profile or preset runs: its --model file name without .gguf (or the base model when there is none). */
function importModelOf(it) {
  const m = (it.command || "").match(/(?:^|\s)(?:-m|--model)(?:\s+|=)(?:"([^"]+)"|'([^']+)'|(\S+))/);
  const path = m ? m[1] || m[2] || m[3] : "";
  const file = path ? path.split(/[\\/]/).pop().replace(/\.gguf$/i, "").replace(/-0000\d-of-\d+$/, "") : "";
  return file || it.base_model || "Other";
}
// Profiles and Odysseus presets, grouped under the model they run (profile names rarely say which model).
function fillImportSelect() {
  const sel = $("#importSelect");
  const items = [];
  importSources().forEach(([from, list]) => list.forEach((it) => items.push({ ...it, from })));
  const byModel = new Map();
  items.forEach((it, i) => { const m = importModelOf(it); if (!byModel.has(m)) byModel.set(m, []); byModel.get(m).push(i); });
  const models = [...byModel.keys()].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: "base", numeric: true }));
  fill(sel, h("option", { value: "" }, items.length ? "Import from…" : "Nothing to import yet"),
    models.map((m) => h("optgroup", { label: `${m}  (${byModel.get(m).length})` },
      byModel.get(m).sort((a, b) => items[a].name.localeCompare(items[b].name)).map((i) =>
        h("option", { value: String(i) }, `${items[i].name}${items[i].from === "Odysseus cookbook" ? "  · Odysseus" : ""}${items[i].kind ? ` (${items[i].kind})` : ""}`)))));
  sel.disabled = !items.length;
  sel._items = items;
}

// ── Builder ──────────────────────────────────────────────────
const KV_TYPES = ["", "f16", "bf16", "f8_e4m3", "q8_0", "q5_1", "q5_0", "q4_1", "q4_0", "iq4_nl", "turbo6", "turbo5", "turbo4", "turbo3", "turbo2"];
// The KV cache types most commands use, largest to smallest; "Show all" lists everything.
const KV_MAIN = ["", "f16", "q8_0", "q5_0", "q4_0", "turbo3"];
// Approximate KV cache size per value vs f16, for the hint next to each choice.
const KV_SIZE = { f16: 16, bf16: 16, f8_e4m3: 8, q8_0: 8.5, q5_1: 6, q5_0: 5.5, q4_1: 5, q4_0: 4.5, iq4_nl: 4.5,
  turbo6: 6.125, turbo5: 5.125, turbo4: 4.25, turbo3: 3.25, turbo2: 2.25 };
/** The VRAM card's KV table rows: the main types (plus the command's own), or with "Show all" every type.
 *  When the default server's build was probed, a type whose K=V pair has no compiled FlashAttention
 *  decode kernel is marked (it runs, but converts the cache to f16 every token). */
function kvTableTypes(types, e) {
  const all = lsGet("argos.kvAll") === "1";
  const server = (KVC.servers || []).find((s) => s.is_default);
  const pairs = (server && server.engines && server.engines.kv_pairs) || [];
  const keep = (t) => all || KV_MAIN.includes(t.type) || t.type === e.cache_k || t.type === e.cache_v;
  return types.filter(keep).map((t) => (pairs.length && !pairs.includes(`${t.type}-${t.type}`)
    ? { ...t, note: `no fast FlashAttention kernel for ${t.type} in ${server.name}'s build: it runs, but slowly` } : t));
}

/** The KV cache field's choices: the main few, or with "Show all" every pair the default server's build
 *  compiled (mixed pairs as "k / v"), or every type when the build could not be read. Each choice says
 *  its size and whether the build has a fast FlashAttention kernel for it. */
function kvOptions() {
  const all = lsGet("argos.kvAll") === "1";
  if (!KVC.servers) kvServers();  // first open: the compiled pairs show from the next one
  const server = (KVC.servers || []).find((s) => s.is_default);
  const pairs = (server && server.engines && server.engines.kv_pairs) || [];
  const size = (k, v) => {
    const bits = ((KV_SIZE[k] || 16) + (KV_SIZE[v] || 16)) / 2;
    return `${Math.round(bits / 16 * 100)}% of f16`;
  };
  const opt = (value) => {
    if (!value) return { value: "", label: "default", sub: "f16" };
    const [k, v] = value.includes(" / ") ? value.split(" / ") : [value, value];
    const known = pairs.length ? pairs.includes(`${k === "f32" ? "f16" : k}-${v === "f32" ? "f16" : v}`) : null;
    const flag = known === false ? " · not compiled (slow)" : "";
    return { value, label: value, sub: size(k, v) + flag };
  };
  let values;
  if (!all) {
    values = KV_MAIN.slice();
  } else if (pairs.length) {
    const order = (t) => { const i = KV_TYPES.indexOf(t); return i < 0 ? 99 : i; };
    const named = pairs.map((p) => p.split("-")).filter(([k, v]) => KV_SIZE[k] && KV_SIZE[v])
      .sort((a, b) => order(a[0]) - order(b[0]) || order(a[1]) - order(b[1]))
      .map(([k, v]) => (k === v ? k : `${k} / ${v}`));
    values = ["", ...new Set(named)];
  } else {
    values = KV_TYPES.slice();
  }
  const cur = kvShown();
  if (cur && !values.includes(cur)) values.push(cur);  // keep what the command already uses selectable
  for (const v of SEEN.cache_type || []) if (all && v && !values.includes(v)) values.push(v);
  const out = values.map(opt);
  const where = server ? ` on ${server.name}` : "";
  out.push(all
    ? { value: "", label: "▴ Show main choices", sub: "", action: () => lsSet("argos.kvAll", "0") }
    : { value: "", label: "▾ Show all", sub: pairs.length ? `every pair compiled${where} (${pairs.length})` : "every type", action: () => lsSet("argos.kvAll", "1") });
  return out;
}
// values seen in the inventory (your custom cache types, split modes…) join the built-in choices
const SEEN = { cache_type: [], split_mode: [], load_mode: [], spec_type: [] };
const seenOpts = (kind, base) => [...new Set([...base, ...SEEN[kind]])].map((v) => ({ value: v, label: v || "default", sub: v && !base.includes(v) ? "seen in your runs" : "" }));
async function loadSeen() {
  try {
    const t = (await api("GET", "/api/inventory/traits")).traits;
    for (const k of Object.keys(SEEN)) SEEN[k] = t.filter((x) => x.kind === k && x.status !== "ignored" && x.status !== "alias").map((x) => x.value);
  } catch (e) { /* the inventory is optional */ }
}
const SETTINGS = [
  { name: "ctx-size", label: "Context", flag: "-c", type: "number", ph: "model default" },
  { name: "n-gpu-layers", label: "GPU layers", flag: "-ngl", ph: "99 · all · auto" },
  { name: "threads", label: "Threads", flag: "-t", type: "number", ph: "auto" },
  { name: "parallel", label: "Parallel slots", flag: "-np", type: "number", ph: "auto" },
  { name: "temp", label: "Temperature", flag: "--temp", type: "number", step: "0.05", ph: "0.8",
    info: "The server's default: 0 always picks the likeliest word, about 0.7 is the usual chat setting, above 1 gets random. Apps that send their own temperature (most do) override it." },
  { name: "port", label: "Port", flag: "--port", ph: "8080 or ${PORT}" },
  { name: "host", label: "Host", flag: "--host", ph: "127.0.0.1" },
  { name: "cache-type", label: "KV cache", flag: "-ctk / -ctv", combo: kvOptions },
  { name: "load-mode", label: "Load mode", flag: "-lm", ph: "dio", combo: () => seenOpts("load_mode", ["", "dio", "mmap"]) },
  { name: "split-mode", label: "Split mode", flag: "-sm", combo: () => seenOpts("split_mode", ["", "none", "layer", "row", "tensor"]) },
  { name: "flash-attn", label: "Flash attention", flag: "-fa", seg: [["", "default"], ["on", "on"], ["off", "off"], ["auto", "auto"]] },
  { name: "mmap", label: "Memory map", flag: "--[no-]mmap", seg: [["", "default"], ["mmap", "on"], ["no-mmap", "off"]],
    info: "On (the default) reads the weights from disk as they are used and keeps them in the page cache, which the OS can drop and read again. Off reads the whole file into the server's own RAM. To run a small embedder or reranker from NVMe with little RAM, use System RAM -> Run from disk." },
  { name: "fit", label: "Auto-fit", flag: "--fit", seg: [["", "default"], ["on", "on"], ["off", "off"]] },
];
// their own card under Settings: the sliders and help would crowd the main fields
const BATCH = [
  { name: "batch-size", label: "Batch", flag: "-b", type: "number", ph: "2048", slider: [64, 128, 256, 512, 1024, 2048, 4096, 8192], dflt: 2048, info: batchInfo },
  { name: "ubatch-size", label: "Micro-batch", flag: "-ub", type: "number", ph: "512", slider: [32, 64, 128, 256, 512, 1024, 2048, 4096], dflt: 512, info: batchInfo },
];
const FILES = [
  { name: "model", label: "Model", flag: "--model", ph: "/app/models/model-Q4_K_M.gguf", wide: true },
  { name: "mmproj", label: "Vision projector", flag: "--mmproj", ph: "mmproj-F16.gguf", list: "list-mmproj", wide: true },
  { name: "model-draft", label: "Draft model", flag: "-md", ph: "small-draft-Q8_0.gguf", list: "list-draft", wide: true },
  // none runs the draft model on the CPU: its weights stay in system RAM and its VRAM goes to context
  { name: "spec-draft-device", label: "Draft device", flag: "-devd", ph: "default",
    combo: () => [{ value: "", label: "default (GPU)", sub: "same cards as the model: fastest, costs VRAM" }, { value: "none", label: "none (CPU)", sub: "draft in system RAM: no VRAM, slower guesses" }],
    info: () => draftInfo() },
  { name: "spec-type", label: "Speculative", flag: "--spec-type", ph: "draft-mtp",
    combo: () => seenOpts("spec_type", ["", "draft-mtp", "draft", "ngram-simple", "ngram-map-k", "ngram-mod", "ngram-cache"]),
    info: () => specInfo() },
  { name: "spec-draft-n-max", label: "Draft tokens", flag: "--spec-draft-n-max", type: "number", ph: "3" },
];
// shown in the System RAM card, not under Other flags
const MEM_NAMES = ["n-cpu-moe", "cpu-moe", "moe-cache-mib", "cache-ram", "mlock", "lazy-mode"];
const KEY_NAMES = new Set([...SETTINGS, ...BATCH, ...FILES].map((f) => f.name).concat(["no-mmap", "cache-type-k", "cache-type-v"], MEM_NAMES));
/** K and V use one type. A command that already mixes them shows both, until you pick one value for both. */
function kvShown() {
  const k = argValue("cache-type-k"), v = argValue("cache-type-v");
  return k && v && k !== v ? `${k} / ${v}` : (k || v || "");
}

const B = { cmd: "", parsed: null, profileId: null, source: "", layout: "multi", format: "odysseus",
  queue: Promise.resolve(), controls: {}, saved: { cmd: "", name: "" } };

const isDirty = () => !!B.parsed && (B.cmd !== B.saved.cmd || $("#bName").value.trim() !== B.saved.name);
function markSaved() { B.saved = { cmd: B.cmd, name: $("#bName").value.trim(), base: $("#bBase").value }; renderDirty(); }
function renderDirty() { $("#bDirty").hidden = !isDirty(); $("#bDelete").disabled = !B.profileId; renderBuilderDefault(); renderKvWarn(); renderRunsOn(); }

// ── Runs on: which PC runs this preset ───────────────────────
// With a GPU node (argos-node) connected, a preset can run on this machine or on a node that has the model's file.
// The pick is the engine's own (Nodes shows the same one), keyed by the preset's Argos model id.
const RUN = { for: undefined, data: null, busy: false };
async function renderRunsOn(force = false) {
  const field = $("#bRunsField"), sel = $("#bRuns");
  if (!field) return;
  const key = B.profileId || "";
  if (force || RUN.for !== key) {
    RUN.for = key;
    RUN.data = null;
    if (key) {
      try { RUN.data = await api("GET", `/api/profiles/${encodeURIComponent(key)}/machines`); } catch (e) { RUN.data = null; }
      if (RUN.for !== key) return; // another preset was opened meanwhile
    }
  }
  const m = builderModel();
  const libOn = (m && m.on) || [];
  const nodesNow = (RUN.data && RUN.data.machines) || (S.library && S.library.machines) || [];
  if (!nodesNow.length && !(m && m.remote)) { field.hidden = true; return; }
  field.hidden = false;
  if (!B.profileId) {
    fill(sel, h("option", { value: "" }, "Save the preset first"));
    sel.disabled = true;
    field.title = "Where a preset runs is set once it is saved";
    return;
  }
  const row = RUN.data && RUN.data.model;
  const has = new Set([...libOn, ...((row && row.file_on) || [])]);
  const withFile = nodesNow.filter((n) => has.has(n));
  const remote = !!(m && m.remote);
  const def = (RUN.data && RUN.data.default_pick) || [];
  const opts = [{ v: "", l: remote ? "Automatic: a PC that has the file"
    : def.length ? `Nodes default (${def.map(machineName).join(" → ")})` : `Follow config (${((row && row.configured) || ["local"]).map(machineName).join(" → ")})` }];
  if (withFile.length) opts.push({ v: "auto", l: "Any PC: Argos picks the best one" });
  if (!remote) opts.push({ v: "local", l: "This machine only" });
  for (const n of withFile) {
    if (!remote) {
      opts.push({ v: `${n},local`, l: `${n} first, else this machine` });
      opts.push({ v: `local,${n}`, l: `This machine first, else ${n}` });
    }
    opts.push({ v: n, l: `Only ${n}` });
  }
  if (remote && withFile.length > 1) for (const n of withFile) opts.push({ v: [n, ...withFile.filter((x) => x !== n)].join(","), l: `${n} first, then the others` });
  // a copy on each PC at once: requests fill one, then go to the next; one going down leaves the other
  const both = remote ? withFile : ["local", ...withFile];
  if (both.length > 1) opts.push({ v: `spread:${both.join(",")}`, l: `All at once: ${both.map(machineName).join(" and ")}` });
  // one copy over this machine's GPUs and the other PCs' (llama.cpp RPC): for a model too big for one PC
  const rpc = (RUN.data && RUN.data.rpc_machines) || [];
  if (!remote && rpc.length) {
    for (const n of rpc) opts.push({ v: `split:local,${n}`, l: `Split across PCs: this machine + ${n}` });
    if (rpc.length > 1) opts.push({ v: `split:local,${rpc.join(",")}`, l: `Split across PCs: this machine + ${rpc.join(" + ")}` });
  }
  const cur = runPrefix(row) + ((row && row.pick) || []).join(",");
  if (cur && !opts.some((o) => o.v === cur)) opts.push({ v: cur, l: runLabel(row) });
  if (!remote || withFile.length) opts.push({ v: PLACE_CUSTOM, l: "Pick PCs and GPUs: primary, then spillover…" });
  fill(sel, opts.map((o) => h("option", { value: o.v }, o.l)));
  sel.value = cur;
  sel.disabled = RUN.busy || !(RUN.data && RUN.data.engine);
  const sp = Object.entries((row && row.speeds) || {}).map(([pc, v]) => `${machineName(pc)} ${num(v, 1)} t/s`).join(", ");
  const now = (row && row.machine ? `Running now on ${machineName(row.machine)}. ` : "") + (sp ? `Measured speed: ${sp}. ` : "");
  field.title = !(RUN.data && RUN.data.engine) ? "No Argos URL set, so there is nowhere to save the pick"
    : `${now}A change applies the next time it loads; unload it to move it now.${withFile.length < nodesNow.length ? ` ${nodesNow.filter((n) => !has.has(n)).join(", ")} ${nodesNow.length - withFile.length > 1 ? "do" : "does"} not have the file.` : ""}`;
}
const runPrefix = (row) => (row && row.spread ? "spread:" : row && row.split ? "split:" : "");
const runLabel = (row) => (row.spread ? "All at once: " : row.split ? "Split across PCs: " : "") + row.pick.map(machineName).join(row.spread ? " and " : row.split ? " + " : " → ");
const machineName = (n) => {
  const [pc, list] = String(n).split(":");
  if (list) return list.split("+").map((g) => cardFull(pc === "local" ? g : `${pc}:${g}`)).join(" + ");
  return pc === "local" ? thisPc() : pc === "*" ? "any node" : pc === "auto" ? "any PC" : pc;
};
async function setRunsOn() {
  const sel = $("#bRuns");
  if (!B.profileId) return;
  if (sel.value === PLACE_CUSTOM) { openPlacement(); return; }
  $("#bPlace").hidden = true;
  if (isDirty()) toast("Saved where it runs. Save your other changes too: the engine runs the saved preset.");
  RUN.busy = true;
  try {
    const spread = sel.value.startsWith("spread:"), split = sel.value.startsWith("split:"), v = sel.value.replace(/^(spread|split):/, "");
    const r = await api("PUT", `/api/profiles/${encodeURIComponent(B.profileId)}/machines`, { machines: v ? v.split(",") : [], spread, split });
    toast(`${$("#bName").value.trim() || r.variant_id} runs on ${r.pick.length ? r.pick.map(machineName).join(spread ? " and " : split ? " + " : ", then ") : "what the config says"}${spread ? " at once" : split ? ", split across them" : ""}. ${r.note || ""}`, "ok");
  } catch (e) { fail(e); }
  RUN.busy = false;
  renderRunsOn(true);
}

// ── Placement: a primary PC or GPU, then spillover ───────────
// Each row is one place the model may load: a whole PC, one of its GPUs, or several GPUs of one PC (one copy
// split across them, like --split-mode tensor). The first row is tried first; when it has no room the next
// one takes it. "Auto" lets Argos pick any PC. Saved as the engine's pick: "codebox:1", "local:0+1", "codebox".
const PLACE_CUSTOM = "__custom";
const PL = { rows: [], auto: false };
function placeMachines() {
  const d = RUN.data || {};
  const row = d.model || {};
  const has = new Set([...((builderModel() || {}).on || []), ...(row.file_on || [])]);
  const remote = !!(builderModel() || {}).remote;
  return [...(remote ? [] : ["local"]), ...((d.machines || []).filter((n) => has.has(n)))];
}
function placeCards(machine) {
  const list = ((RUN.data && RUN.data.cards) || {})[machine] || [];
  return list.map((c) => {
    // this machine's card names come from its own GPU readings
    const local = machine === "local" ? (BG.cards || []).find((g) => String(g.gpu) === String(c.id)) : null;
    const name = c.name || (local && local.name) || "";
    const said = PLACES.short[machine === "local" ? String(c.id) : `${machine}:${c.id}`];
    return { id: String(c.id), label: `${said || `GPU${c.id}${name ? " · " + name : ""}`}${c.gib ? ` · ${Math.round(c.gib)} GiB` : ""}` };
  });
}
function openPlacement() {
  const pick = ((RUN.data && RUN.data.model && RUN.data.model.pick) || []);
  PL.auto = pick.includes("auto");
  PL.rows = pick.filter((m) => m !== "auto" && m !== "*").map((m) => { const [pc, list] = m.split(":"); return { pc, cards: list ? list.split("+") : [] }; });
  if (!PL.rows.length) PL.rows = [{ pc: placeMachines()[0] || "local", cards: [] }];
  renderPlacement();
}
function renderPlacement() {
  const box = $("#bPlace");
  box.hidden = false;
  const pcs = placeMachines();
  const mode = (on, l, title, fn) => h("button", { type: "button", class: `chip${on ? " on" : ""}`, title, onclick: fn }, l);
  const rows = PL.rows.map((r, i) => {
    const pcSel = h("select", { "aria-label": `PC for place ${i + 1}` }, pcs.map((n) => h("option", { value: n, selected: n === r.pc }, machineName(n))));
    pcSel.addEventListener("change", () => { r.pc = pcSel.value; r.cards = []; renderPlacement(); });
    const cards = placeCards(r.pc);
    const toggle = (id) => { r.cards = r.cards.includes(id) ? r.cards.filter((x) => x !== id) : [...r.cards, id].sort((a, b) => Number(a) - Number(b)); renderPlacement(); };
    const chips = h("span", { class: "chips" },
      mode(!r.cards.length, cards.length ? "Whole PC" : "Whole PC (no GPU list)", "Any of this PC's GPUs: Argos puts it where it fits", () => { r.cards = []; renderPlacement(); }),
      cards.map((c) => mode(r.cards.includes(c.id), c.label, "Pick one GPU, or several to split one copy across them", () => toggle(c.id))));
    const what = !r.cards.length ? "wherever it fits on this PC" : r.cards.length === 1 ? "only on this GPU" : `one copy split across ${r.cards.length} GPUs (tensor)`;
    const move = (d) => { const j = i + d; if (j < 0 || j >= PL.rows.length) return; [PL.rows[i], PL.rows[j]] = [PL.rows[j], PL.rows[i]]; renderPlacement(); };
    return h("div", { class: "row", style: "gap:8px;flex-wrap:wrap;align-items:center;margin:4px 0" },
      h("span", { class: "strong", style: "min-width:92px" }, i === 0 ? "Primary" : `Spillover ${i}`), pcSel, chips,
      h("span", { class: "muted mono-sm" }, what),
      iconBtn("arrow-up", "Try earlier", () => move(-1)), btn("↓", () => move(1), "sm ghost"),
      PL.rows.length > 1 ? iconBtn("x", "Remove", () => { PL.rows.splice(i, 1); renderPlacement(); }) : null);
  });
  const entries = PL.auto ? ["auto"] : PL.rows.map((r) => r.pc + (r.cards.length ? ":" + r.cards.join("+") : ""));
  fill(box,
    h("div", { class: "card-head" }, h("h2", {}, "Where it runs"), h("span", { class: "spacer" }),
      mode(PL.auto, "Auto", "Any PC: Argos picks the best one that has the file", () => { PL.auto = true; renderPlacement(); }),
      mode(!PL.auto, "Primary + spillover", "Your order: the first place with room loads it", () => { PL.auto = false; renderPlacement(); })),
    PL.auto ? h("p", { class: "hint" }, "Argos picks the PC and GPU each time it loads, by room, speed and the PC priorities on the Nodes page.")
      : [rows, h("div", { class: "row", style: "gap:8px;margin-top:6px" },
          btn("Add spillover", () => { PL.rows.push({ pc: pcs.find((n) => !PL.rows.some((r) => r.pc === n)) || pcs[0] || "local", cards: [] }); renderPlacement(); }, "sm", "plus"),
          h("span", { class: "muted mono-sm" }, "Will save as " + entries.join(" → ")))],
    h("div", { class: "row", style: "gap:8px;margin-top:8px" },
      btn("Apply", () => applyPlacement(entries), "primary sm"),
      btn("Cancel", () => { $("#bPlace").hidden = true; renderRunsOn(true); }, "sm")));
}
async function applyPlacement(entries) {
  if (!B.profileId) return;
  RUN.busy = true;
  try {
    const r = await api("PUT", `/api/profiles/${encodeURIComponent(B.profileId)}/machines`, { machines: entries, spread: false, split: false });
    toast(`${$("#bName").value.trim() || r.variant_id} runs on ${r.pick.map(machineName).join(", then ")}. ${r.note || ""}`, "ok");
    $("#bPlace").hidden = true;
  } catch (e) { fail(e); }
  RUN.busy = false;
  renderRunsOn(true);
}

// The model's default profile: what a client asking for the model's own name gets (Hermes keeps that one
// name selected, so changing the default here needs no refresh there). Same switch as "serve" on Profiles.
function renderBuilderDefault() {
  const btn = $("#bDefault");
  if (!btn) return;
  const v = B.profileId && (S.served || {})[B.profileId];
  btn.classList.toggle("on", !!(v && v.serving));
  btn.textContent = v && v.serving ? "Default ✓" : "Make default";
  btn.title = !B.profileId ? "Save this profile first; then it can be the model's default"
    : !v ? "The engine has not got this profile yet"
    : v.serving ? `Requests for ${v.model} run this profile. Click to go back to the model's own command.`
    : `Make requests for ${v.model} run this profile; its other profiles stay available by their own names`;
}
async function toggleBuilderDefault() {
  if (!B.profileId) return toast("Save the profile first; then it can be the model's default.", "err");
  if (isDirty()) return toast("Save your changes first: the engine runs the saved profile.", "err");
  const v = (S.served || {})[B.profileId];
  const on = !(v && v.serving);
  try {
    const r = await api("PUT", `/api/profiles/${B.profileId}/serve`, { on });
    toast(on ? `Requests for ${r.model} now run “${$("#bName").value.trim() || r.variant}”.` : `Requests for ${r.model} run its own command again.`, "ok");
  } catch (e) { fail(e); }
  await loadServed();
  renderBuilderDefault();
}
async function leaveOk() { return !isDirty() || confirmBox("This preset has unsaved changes. Discard them?", "Discard"); }

/** The library model the builder is on: from the command's file, else the Model box. */
function builderModel() {
  const lib = (S.library && S.library.models) || [];
  const id = B.parsed && B.parsed.model_id;
  return lib.find((m) => m.id === id) || lib.find((m) => m.name === $("#bBase").value.trim()) || null;
}
const presetsFor = (modelId) => S.profiles.filter((p) => p.model_id === modelId).sort((a, b) => (b.updated_at || 0) - (a.updated_at || 0));
function openProfile(p) {
  return openCommand(p.launch_command, { name: p.name, base_model: p.base_model, source: p.source || "profile", profileId: p.profile_id });
}
function fillPresetSelect() {
  const sel = $("#bPreset"), m = builderModel(), id = m ? m.id : (B.parsed && B.parsed.model_id);
  const ps = id ? presetsFor(id) : [];
  const opts = [h("option", { value: "prefab" }, "Prefab (your defaults)"), ...ps.map((p) => h("option", { value: p.profile_id }, p.name))];
  if (B.profileId && !ps.some((p) => p.profile_id === B.profileId)) {
    const p = S.profiles.find((x) => x.profile_id === B.profileId);
    if (p) opts.push(h("option", { value: p.profile_id }, `${p.name} (other model)`));
  }
  if (!B.profileId && B.source !== "prefab") opts.unshift(h("option", { value: "" }, "Not saved yet"));
  fill(sel, opts);
  sel.value = B.profileId || (B.source === "prefab" ? "prefab" : "");
  sel.disabled = !m && !ps.length;
}
async function pickModel(name) {
  const m = ((S.library && S.library.models) || []).find((x) => x.name === name || x.id === name);
  if (!m) return;
  if (!(await leaveOk())) { $("#bBase").value = B.saved.base || $("#bBase").value; return; }
  const ps = presetsFor(m.id);
  if (ps.length) await openProfile(ps[0]); else await openPrefab(m);
}
async function editAlways() {
  const a = S.settings.always;
  const env = h("textarea", { rows: 4, spellcheck: "false", placeholder: "HSA_OVERRIDE_GFX_VERSION=9.0.6" }, a.env || "");
  const flags = h("input", { type: "text", value: a.flags || "", spellcheck: "false", placeholder: "-lm dio --no-warmup" });
  const onLaunch = h("input", { type: "checkbox", checked: a.on_launch }), onExport = h("input", { type: "checkbox", checked: a.on_export });
  modal("Always applied", h("div", { class: "stack" },
    h("p", { class: "hint", style: "margin:0" }, "Added to every command that does not set them itself. Changing them here changes every model at once."),
    h("label", { class: "field" }, h("span", {}, "Environment (KEY=VALUE per line)"), env),
    h("label", { class: "field" }, h("span", {}, "Flags"), flags),
    h("label", { class: "check" }, onLaunch, "Apply to launches here (playground, measure)"),
    h("label", { class: "check" }, onExport, "Apply to every model the engine starts")), [
    { label: "Cancel", run: (c) => c() },
    { label: "Save", cls: "primary", icon: "save", run: async (c) => {
      try {
        await api("PUT", "/api/settings/always", { env: env.value, flags: flags.value, on_launch: onLaunch.checked, on_export: onExport.checked });
        await loadSettings(); c(); toast("Saved. Every model gets these now.", "ok");
        if (B.parsed) await edit({});
      } catch (e) { fail(e); }
    } }]);
}

// ── Builder: help under a field (static text, or a function of the command) ──
const fmtTok = (n) => Number(n).toLocaleString();
/** -b and -ub: what they do, and what they would do to a long prompt with the values set now. */
function batchInfo(f) {
  const b = Number(argValue("batch-size")) || 2048, ub = Math.min(Number(argValue("ubatch-size")) || 512, b);
  const prompt = 8000;
  const what = f.name === "batch-size"
    ? "Batch: how many prompt tokens llama-server takes in one round. Bigger reads long prompts in fewer rounds; it never changes how fast the answer types. Keep it at or above the micro-batch."
    : "Micro-batch: the chunk the GPU really works on at once. Bigger (1024 to 2048) reads prompts faster on a big GPU but reserves more VRAM for the compute buffer; smaller (128 to 256) frees that VRAM, and reads prompts slower.";
  const demo = `Example: an ${fmtTok(prompt)}-token prompt is read in ${Math.ceil(prompt / b)} round${Math.ceil(prompt / b) > 1 ? "s" : ""} of ${fmtTok(b)}, each done as ${Math.ceil(Math.min(prompt, b) / ub)} GPU step${Math.ceil(Math.min(prompt, b) / ub) > 1 ? "s" : ""} of ${fmtTok(ub)} (${Math.ceil(prompt / ub)} steps in all).`;
  const warn = Number(argValue("ubatch-size")) > (Number(argValue("batch-size")) || 2048) ? " Micro-batch is above batch, so llama.cpp uses the batch size for both." : "";
  return f.name === "batch-size" ? `${what} ${demo}` : `${what}${warn}`;
}
/** The draft device: GPU or CPU, and when each is the right pick. */
function draftInfo() {
  const spec = argValue("spec-type") || "", file = argValue("model-draft");
  if (spec === "draft-mtp" && !file) return "draft-mtp guesses with the model's own MTP layers, so there is no draft model and this setting does nothing. Leave it on default.";
  return "GPU (default): pick this when the draft fits. The draft guesses a few words before every real step, so it must be quick; on the GPU it costs about its file size in VRAM plus a small cache. "
    + "CPU (none): pick this when VRAM is short and you'd rather keep it for context, or the main model is already partly in RAM. Use a tiny draft (1B or less) there; a big draft on the CPU guesses so slowly that it can make answers slower than no draft at all.";
}
/** Which speculative type goes with what the command has. */
function specInfo() {
  const spec = argValue("spec-type") || "", file = argValue("model-draft");
  if (file && spec === "draft-mtp") return "You have a draft model file but draft-mtp is set: draft-mtp ignores the file. Use draft to run the file, or clear the file to keep MTP.";
  if (file && !spec) return "With a draft model file, llama-server uses it (draft). Set draft-mtp only for models with MTP layers and no draft file.";
  return "draft-mtp: the model's own MTP layers guess ahead, no extra file (only models built with MTP). draft: a separate small model of the same family from Draft model (-md). ngram types: no model, they reuse words already in the chat.";
}
const fieldInfo = (f) => (typeof f.info === "function" ? f.info(f) : f.info || "");

function argValue(name) {
  const a = (B.parsed?.args || []).find((x) => x.name === name);
  return a ? (a.value ?? "") : null;
}

function buildField(f) {
  let control;
  if (f.seg) {
    control = h("div", { class: "seg", role: "group", "aria-label": f.label },
      f.seg.map(([v, label]) => h("button", { type: "button", dataset: { v }, onclick: () => setSeg(f, v) }, label)));
  } else if (f.options) {
    control = h("select", { dataset: { fk: f.name }, onchange: (e) => edit({ [f.name]: e.target.value || null }) },
      f.options.map((o) => h("option", { value: o }, o || "default")));
  } else {
    control = h("input", { type: f.type || "text", placeholder: f.ph || (f.combo ? "default" : ""), dataset: { fk: f.name }, list: f.list || null, step: f.step || null, spellcheck: "false" });
    const commit = () => {
      const val = control.value.trim();
      if (f.name === "cache-type") {
        if (val === kvShown()) return;
        const [k, v] = val.includes("/") ? val.split("/").map((x) => x.trim()) : [val, val];
        edit({ "cache-type-k": k || null, "cache-type-v": v || null });
        return;
      }
      if (val !== (argValue(f.name) ?? "")) edit({ [f.name]: val || null });
    };
    control.addEventListener("change", commit);
    control.addEventListener("keydown", (e) => { if (e.key === "Enter") commit(); });
  }
  B.controls[f.name] = control;
  let shown = f.combo ? attachCombo(control, f.combo) : control;
  if (f.slider) {
    // the slider steps through the usual powers of two; the box still takes any number
    const steps = f.slider;
    const range = h("input", { type: "range", min: 0, max: steps.length - 1, step: 1, style: "flex:1;min-width:120px", "aria-label": f.label });
    range.addEventListener("input", () => { control.value = String(steps[Number(range.value)]); });
    range.addEventListener("change", () => edit({ [f.name]: String(steps[Number(range.value)]) }));
    control.style.width = "9ch";
    B.controls[f.name + ":range"] = range;
    shown = h("div", { class: "row", style: "gap:8px;align-items:center" }, range, control);
  }
  const info = f.info ? h("span", { class: "muted mono-sm", dataset: { info: f.name } }, fieldInfo(f)) : null;
  const wide = f.slider || (f.info && !f.combo) ? " span2" : "";
  return h(f.slider ? "div" : "label", { class: `field${f.seg ? " span2" : wide}${f.wide ? " wide" : ""}` }, h("span", {}, f.label, h("code", {}, f.flag)), shown, info);
}
/** Re-word the help under each field and move the sliders to the command's values. */
function syncFieldInfo() {
  for (const f of [...SETTINGS, ...BATCH, ...FILES]) {
    const r = B.controls[f.name + ":range"];
    if (r && r !== document.activeElement) {
      const v = Number(argValue(f.name)) || f.dflt;
      let best = 0;
      f.slider.forEach((s, i) => { if (Math.abs(Math.log2(s) - Math.log2(v)) < Math.abs(Math.log2(f.slider[best]) - Math.log2(v))) best = i; });
      r.value = String(best);
    }
    if (typeof f.info === "function") {
      const el = document.querySelector(`[data-info="${f.name}"]`);
      if (el) el.textContent = fieldInfo(f);
    }
  }
}

// ── Builder: which GPUs this command may use ─────────────────
// Pick cards; the server writes them as the variable their runtime reads: HIP_VISIBLE_DEVICES for AMD
// cards, CUDA_VISIBLE_DEVICES for NVIDIA ones (from the cards' names), or a remote launcher's backend.
const GPU_PICK = "ARGOS_GPUS";  // how picks were saved before; the server turns it into the real variable
const GPU_SELECTORS = ["HIP_VISIBLE_DEVICES", "ROCR_VISIBLE_DEVICES", "CUDA_VISIBLE_DEVICES", "GPU_DEVICE_ORDINAL", "GGML_VK_VISIBLE_DEVICES"];
const BG = { cards: [], el: null };
const splitCards = (v) => String(v || "").split(",").map((x) => x.trim()).filter(Boolean);
/** The cards this command is pinned to, and the variable that says so. */
function gpuPick(env) {
  const own = [GPU_PICK, ...GPU_SELECTORS].find((k) => k in (env || {}));
  return { cards: own ? splitCards(env[own]) : [], from: own || "" };
}
function setGpus(list) {
  const ids = list.map((x) => String(x).trim()).filter(Boolean);
  // leaving CPU only for a card puts the layers back on the GPU
  const wasCpu = gpuPick((B.parsed && B.parsed.env) || {}).cards.join(",") === "-1";
  const back = wasCpu && !(ids.length === 1 && ids[0] === "-1") && String(argValue("n-gpu-layers") ?? "") === "0";
  edit(back ? { "n-gpu-layers": "99" } : {}, undefined, undefined, ids);
}
// CPU only: no GPU visible (the variable set to -1) and no layer offloaded (-ngl 0); the engine then keeps it off
// the GPUs and counts no VRAM for it
function setCpuOnly() {
  edit({ "n-gpu-layers": "0" }, undefined, undefined, ["-1"]);
}
function buildGpuField() {
  const text = h("input", { type: "text", placeholder: "all", spellcheck: "false", style: "width:80px" });
  const chips = h("span", { class: "chips", style: "align-items:center" });
  const note = h("span", { class: "muted mono-sm" });
  text.addEventListener("change", () => setGpus(splitCards(text.value)));
  text.addEventListener("keydown", (e) => { if (e.key === "Enter") setGpus(splitCards(text.value)); });
  BG.el = { text, chips, note };
  api("GET", "/api/gpu/latest").then((d) => { BG.cards = (d.latest || []).filter((g) => g && (g.mem_total_mb || 0) > 0); syncGpuField(); }).catch(() => {});
  return h("label", { class: "field span2", title: "Which cards this model may use. Blank = all of them." },
    h("span", {}, "GPUs"), h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;align-items:center" }, chips, text), note);
}
function syncGpuField() {
  if (!BG.el) return;
  const pick = gpuPick((B.parsed && B.parsed.env) || {});
  const ids = pick.cards;
  if (BG.el.text !== document.activeElement) BG.el.text.value = ids.join(",");
  const cpu = ids.length === 1 && ids[0] === "-1";
  const toggle = (id) => setGpus(cpu ? [id] : ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id].sort((a, b) => Number(a) - Number(b)));
  const known = new Set(BG.cards.map((g) => String(g.gpu)));
  const every = [...known].sort((a, b) => Number(a) - Number(b));
  const isAll = every.length > 1 && every.every((x) => ids.includes(x)) && ids.length === every.length;
  fill(BG.el.chips,
    h("button", { type: "button", class: `chip${ids.length ? "" : " on"}`, title: "No pin: the engine puts it on the card, or cards, with room", onclick: () => setGpus([]) }, "Auto"),
    h("button", { type: "button", class: `chip${cpu ? " on" : ""}`, title: "Run it on the CPU only: no GPU visible to it and -ngl 0. Slower, holds no VRAM, and never unloads another model to fit.", onclick: setCpuOnly }, "CPU only"),
    every.length > 1 ? h("button", { type: "button", class: `chip${isAll ? " on" : ""}`, title: `Every card: ${every.join(",")}. The model is spread across all of them.`, onclick: () => setGpus(every) }, "All") : null,
    BG.cards.map((g) => h("button", { type: "button", class: `chip${ids.includes(String(g.gpu)) ? " on" : ""}`,
      title: `GPU${g.gpu}${g.name ? ` · ${g.name}` : ""}${g.mem_total_mb ? ` · ${(g.mem_total_mb / 1024).toFixed(0)} GiB` : ""}`, onclick: () => toggle(String(g.gpu)) }, cardShort(g.gpu))),
    ids.filter((x) => !known.has(x) && x !== "-1").map((x) => h("button", { type: "button", class: "chip on", title: "Not seen on this machine", onclick: () => toggle(x) }, `GPU${x}`)));
  const vars = (B.parsed && B.parsed.gpu_vars) || [];
  const names = [...new Set(BG.cards.filter((g) => ids.includes(String(g.gpu))).map((g) => g.name).filter(Boolean))];
  const seen = names.length ? `${names.join(" + ")}: ` : "";
  BG.el.note.textContent = cpu ? `CPU only: ${vars.join(" and ") || "the GPU variable"} = -1 and -ngl 0; it holds no VRAM`
    : !ids.length ? "Auto: the engine places it where it fits; --split-mode tensor or row gets every card"
    : vars.includes(pick.from) ? `${seen}${vars.join(" and ")}`
    : `set as ${pick.from}, but these cards read ${vars.join(" and ") || "another variable"}; pick a card to switch`;
}

function setSeg(f, v) {
  if (f.name === "mmap") edit({ mmap: v === "mmap" ? true : null, "no-mmap": v === "no-mmap" ? true : null });
  else edit({ [f.name]: v || null });
}

function initBuilder() {
  attachCombo($("#bBase"), () => ((S.library && S.library.models) || []).map((m) => ({ value: m.name,
    sub: [m.quant, size(m.size), m.profiles ? `${m.profiles} preset${m.profiles > 1 ? "s" : ""}` : ""].filter(Boolean).join(" · ") })));
  $("#bBase").addEventListener("change", () => pickModel($("#bBase").value.trim()));
  $("#bPreset").onchange = async (e) => {
    const v = e.target.value;
    if (!(await leaveOk())) { fillPresetSelect(); return; }
    if (v === "prefab") { const m = builderModel(); if (m) openPrefab(m); }
    else { const p = S.profiles.find((x) => x.profile_id === v); if (p) openProfile(p); }
  };
  $("#bName").addEventListener("input", renderDirty);
  $$(".b-assist-toggle").forEach((b) => b.addEventListener("click", builderAssistToggle));
  $("#bAssistClose").addEventListener("click", builderAssistToggle);
  $("#bAssistSend").addEventListener("click", sendBuilderChat);
  $("#bAssistInput").addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendBuilderChat(); }
  });
  $("#bDelete").onclick = async () => {
    const p = S.profiles.find((x) => x.profile_id === B.profileId);
    if (!p || !(await confirmBox(`Delete the preset “${p.name}”? The engine drops its variant on the next refresh.`))) return;
    try {
      await api("DELETE", `/api/profiles/${p.profile_id}`);
      toast(`Deleted “${p.name}”.`, "ok");
      await loadProfiles();
      B.profileId = null; markSaved(); fillPresetSelect();
    } catch (e) { fail(e); }
  };
  $("#bAlwaysEdit").onclick = editAlways;
  fill($("#bFields"), SETTINGS.map(buildField), buildGpuField());
  fill($("#bBatch"), BATCH.map(buildField));
  fill($("#bFiles"), FILES.map(buildField));
  document.body.append(h("datalist", { id: "list-spectype" }, h("option", { value: "draft-mtp" })));
  $("#parseBtn").onclick = () => openCommand($("#composerInput").value, { source: "pasted" });
  $("#composerInput").addEventListener("keydown", (e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) $("#parseBtn").click(); });
  $("#blankBtn").onclick = () => openCommand("llama-server -m /models/model.gguf --port 8080 -ngl 99", { source: "blank" });
  $("#importSelect").onchange = (e) => {
    const it = e.target.value === "" ? null : e.target._items?.[Number(e.target.value)];
    e.target.value = "";
    if (it) openCommand(it.command, { name: it.name, base_model: it.base_model, source: it.kind ? `${it.source} · ${it.kind}` : it.source, profileId: it.profileId });
  };
  $("#bSave").onclick = () => saveProfile(false);
  $("#bSaveNew").onclick = () => saveProfile(true);
  $("#bDefault").onclick = toggleBuilderDefault;
  $("#bRuns").addEventListener("change", setRunsOn);
  $("#bLaunch").onclick = async () => { await B.queue; launch(B.cmd, $("#bBase").value.trim(), $("#bName").value.trim(), B.profileId); };
  $("#bCopy").onclick = async () => { await B.queue; copyText(B.layout === "multi" ? (B.parsed.run_multiline || B.parsed.multiline) : (B.parsed.run_command || B.parsed.command)); };
  $("#bRaw").onclick = () => { $("#bRawText").value = B.parsed.multiline; $("#bRawBox").hidden = false; $("#bPreview").hidden = true; $("#bRawText").focus(); };
  $("#bRawCancel").onclick = () => { $("#bRawBox").hidden = true; $("#bPreview").hidden = false; };
  $("#bRawApply").onclick = async () => {
    const ok = await openCommand($("#bRawText").value, { name: $("#bName").value, base_model: $("#bBase").value, source: B.source, profileId: B.profileId });
    if (ok) $("#bRawCancel").click();
  };
  $$("#bLayout button").forEach((b) => (b.onclick = () => { B.layout = b.dataset.v; renderBuilder(); }));
  $$("#bFormat button").forEach((b) => (b.onclick = async () => {
    B.format = b.dataset.v;
    if (B.parsed) await openCommand(B.cmd, { name: $("#bName").value, base_model: $("#bBase").value, source: B.source, profileId: B.profileId });
    renderBuilder();
  }));
}

function resetBuilder() {
  Object.assign(B, { cmd: "", parsed: null, profileId: null, source: "" });
  $("#composerInput").value = "";
  $("#builderEmpty").hidden = false;
  $("#builderMain").hidden = true;
  show("builder");
  $("#composerInput").focus();
}

async function openCommand(command, meta = {}) {
  if (!command.trim()) { toast("Paste a command first.", "err"); return false; }
  try {
    const res = await api("POST", "/api/command/parse", { command, format: B.format });
    Object.assign(B, { cmd: res.command, parsed: res, profileId: meta.profileId || null, source: meta.source || "" });
    $("#bName").value = meta.name || "";
    const libm = ((S.library && S.library.models) || []).find((m) => m.id === res.model_id);
    $("#bBase").value = libm ? libm.name : (meta.base_model || res.base_model || "");
    markSaved();
    $("#builderEmpty").hidden = true;
    $("#builderMain").hidden = false;
    $("#bRawBox").hidden = true;
    $("#bPreview").hidden = false;
    renderBuilder();
    show("builder");
    return true;
  } catch (e) { fail(e); return false; }
}

/** Queue an edit so rapid changes apply in order on top of each other. */
function edit(edits, env, argEdits, gpus) {
  B.queue = B.queue.then(async () => {
    try {
      const res = await api("POST", "/api/command/build", { command: B.cmd, edits, env, arg_edits: argEdits, format: B.format,
        name: $("#bName").value || $("#bBase").value, ...(gpus ? { gpus } : {}) });
      B.cmd = res.command; B.parsed = res;
      if (!$("#bBase").value && res.base_model) $("#bBase").value = res.base_model;
    } catch (e) { fail(e); }
    renderBuilder();
  });
  return B.queue;
}

// ── the assistant, docked in the Builder ──────────────────────────────────────
// It answers about the command on the left, and can propose a flag change. Applying
// one goes through edit(), the same path the fields use, so the command is rebuilt
// and re-parsed exactly as if you had typed the flag yourself.
const BA = { on: false, messages: [], busy: false };

function builderContext() {
  try {
    const p = B.parsed || {}, flags = {}, other = [];
    for (const a of p.args || []) {
      const name = String(a.name || "");
      if (!name) continue;
      if (name.startsWith("-")) other.push(`${name}${a.value ? " " + a.value : ""}`);
      else flags[name] = a.value ?? "";
    }
    return { command: B.cmd || "", flags, other, env: p.env || {}, program: p.program || "",
      base_model: p.base_model || $("#bBase").value || "", model_id: p.model_id || "",
      always: p.always_added || [], models: [$("#bBase").value].filter(Boolean) };
  } catch (e) { return { command: B.cmd || "" }; }
}

// The panel is a window: drag it by its head, resize it by the corner grip, and it
// comes back where you left it. The sticky notes already work this way, so the handle
// looks and behaves like the one you know.
const BA_WIN_KEY = "argos.builder.assist.window";

function assistWindow() {
  try {
    const g = JSON.parse(localStorage.getItem(BA_WIN_KEY) || "null");
    if (g && Number.isFinite(g.x) && Number.isFinite(g.y)) return g;
  } catch (e) { /* private window: use the defaults */ }
  return { x: Math.max(12, window.innerWidth - 400), y: 84, w: 380, h: 360 };
}

function assistRemember(panel) {
  try {
    localStorage.setItem(BA_WIN_KEY, JSON.stringify({
      x: parseInt(panel.style.left, 10) || 0, y: parseInt(panel.style.top, 10) || 0,
      w: panel.offsetWidth, h: panel.offsetHeight }));
  } catch (e) { /* ignore */ }
}

function assistFloat(panel) {
  if (panel.dataset.floating) return;
  document.body.append(panel); // above the page: the same window in either Builder state
  const g = assistWindow();
  // A column: .messages is written for one, and without this the message area takes
  // the whole width and the head and the input collapse into nothing.
  Object.assign(panel.style, { position: "fixed", left: `${g.x}px`, top: `${g.y}px`,
    width: `${g.w}px`, height: `${g.h}px`, zIndex: "70", display: "none",
    flexDirection: "column", boxShadow: "0 14px 48px rgba(0,0,0,0.45)" });
  panel.dataset.floating = "1";

  const head = $("#bAssistHead");
  head.style.cursor = "move";
  head.addEventListener("pointerdown", (e) => {
    if (e.target.closest("button, input, textarea, select")) return; // let the controls be controls
    const r = panel.getBoundingClientRect(), dx = e.clientX - r.left, dy = e.clientY - r.top;
    head.setPointerCapture(e.pointerId);
    const move = (ev) => {
      panel.style.left = `${Math.max(0, Math.min(window.innerWidth - 120, ev.clientX - dx))}px`;
      panel.style.top = `${Math.max(0, Math.min(window.innerHeight - 40, ev.clientY - dy))}px`;
    };
    const up = () => {
      head.removeEventListener("pointermove", move);
      head.removeEventListener("pointerup", up);
      assistRemember(panel);
    };
    head.addEventListener("pointermove", move);
    head.addEventListener("pointerup", up);
  });

  const grip = $("#bAssistGrip");
  grip.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    const r = panel.getBoundingClientRect(), sx = e.clientX, sy = e.clientY;
    grip.setPointerCapture(e.pointerId);
    const move = (ev) => {
      panel.style.width = `${Math.max(280, r.width + (ev.clientX - sx))}px`;
      panel.style.height = `${Math.max(220, r.height + (ev.clientY - sy))}px`;
    };
    const up = () => {
      grip.removeEventListener("pointermove", move);
      grip.removeEventListener("pointerup", up);
      assistRemember(panel);
    };
    grip.addEventListener("pointermove", move);
    grip.addEventListener("pointerup", up);
  });
}

function builderAssistToggle() {
  BA.on = !BA.on;
  const panel = $("#bAssist");
  assistFloat(panel);
  panel.hidden = false;
  panel.style.display = BA.on ? "flex" : "none";
  $$(".b-assist-toggle").forEach((b) => b.classList.toggle("primary", BA.on));
  if (BA.on) { renderBuilderChat(); setTimeout(() => $("#bAssistInput").focus(), 0); }
}

function builderActionEl(a) {
  // A model action (load, unload, keep) is the same button wherever it appears.
  if (a.verb === "load" || a.verb === "unload" || a.verb === "keep" || a.verb === "tune") return actionEl(a);
  const label = a.verb === "describe" ? `Flags page: ${a.flag} — ${a.value}`
    : a.verb === "unset" ? `Remove ${a.flag}` : `Set ${a.flag}${a.value ? (a.kind === "env" ? "=" : " ") + a.value : ""}`;
  const btn = h("button", { class: "btn sm" }, a.verb === "describe" ? "Add" : "Apply");
  const row = h("div", { class: "assistant-action", style: "display:flex;gap:8px;align-items:center;margin-top:6px;padding:6px 8px;border:1px solid var(--border);border-radius:6px;" },
    h("span", { style: "flex:1;min-width:0;font-size:12px" }, label), btn);
  btn.onclick = async () => {
    btn.disabled = true; btn.textContent = "…";
    try {
      if (a.verb === "describe") {
        // a row you have not got yet is added; one already there gets this description
        const kind = a.kind || (String(a.flag).startsWith("-") ? "flag" : "env");
        await api("POST", `/api/flags/${kind}/describe`, { name: a.flag, description: a.value });
        btn.textContent = "Done"; row.style.opacity = "0.6";
        toast(`${a.flag} is on the Flags page with that description.`, "ok");
        return;
      }
      if (a.kind === "env") {
        const env = { ...(B.parsed.env || {}) };
        if (a.verb === "unset") delete env[a.flag]; else env[a.flag] = a.value;
        await edit({}, env);
      } else {
        await edit({ [String(a.flag).replace(/^-+/, "")]: a.verb === "unset" ? null : (a.value || true) });
      }
      btn.textContent = "Done"; row.style.opacity = "0.6";
      toast(`${label} — applied to the command`, "ok");
    } catch (e) { btn.disabled = false; btn.textContent = "Apply"; fail(e); }
  };
  return row;
}

function renderBuilderChat() {
  const box = $("#bAssistMessages");
  if (!box) return;
  fill(box);
  if (!BA.messages.length) {
    box.append(h("div", { class: "muted", style: "font-size:12px" },
      "Ask about the command on the left. It can read its flags, the environment and the model, and propose changes you apply with one click."));
  }
  for (const m of BA.messages) {
    box.append(msgEl(m));
    for (const a of m.actions || []) box.append(builderActionEl(a));
  }
  box.scrollTop = box.scrollHeight;
}

async function sendBuilderChat() {
  const input = $("#bAssistInput");
  const text = (input.value || "").trim();
  if (!text || BA.busy) return;
  BA.busy = true;
  input.value = "";
  const answer = { role: "assistant", content: "", actions: [] };
  BA.messages.push({ role: "user", content: text }, answer);
  renderBuilderChat();
  try {
    const res = await fetch("/api/assistant/chat", { method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ message: text, builder: builderContext() }) });
    const reader = res.body.getReader(), dec = new TextDecoder();
    let buf = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      const parts = buf.split("\n\n");
      buf = parts.pop();
      for (const part of parts) {
        const line = part.split("\n").find((l) => l.startsWith("data: "));
        if (!line) continue;
        let ev = {};
        try { ev = JSON.parse(line.slice(6)); } catch (e) { continue; }
        if (ev.actions?.length) answer.actions = ev.actions;
        if (ev.type === "reset") { answer.content = ""; renderBuilderChat(); }
        else if (ev.type === "delta") { answer.content += ev.text || ""; renderBuilderChat(); }
        else if (ev.type === "done" && ev.text) answer.content = ev.text;
        else if (ev.type === "error") answer.content = ev.error || "The assistant failed.";
      }
      renderBuilderChat();
    }
  } catch (e) {
    answer.content = answer.content || `The assistant is unreachable: ${e.message}`;
  }
  BA.busy = false;
  renderBuilderChat();
}

function renderBuilder() {
  if (!B.parsed) return;
  const p = B.parsed;
  renderDirty();
  fillPresetSelect();
  fill($("#bAlways"), (p.always_added || []).length ? p.always_added.map((x) => h("span", { class: "chip", title: "added at launch and export" }, x))
    : h("span", { class: "muted mono-sm" }, "Nothing. Set env vars or flags every model needs with Edit."));
  for (const f of [...SETTINGS, ...BATCH, ...FILES]) {
    const c = B.controls[f.name];
    if (f.seg) {
      const cur = f.name === "mmap" ? (argValue("no-mmap") != null ? "no-mmap" : argValue("mmap") != null ? "mmap" : "")
        : (argValue(f.name) == null ? "" : (argValue(f.name) || "on"));
      $$("button", c).forEach((b) => b.classList.toggle("on", b.dataset.v === cur));
    } else if (c !== document.activeElement) {
      c.value = f.name === "cache-type" ? kvShown() : (argValue(f.name) ?? "");
    }
  }
  keepFocus(() => {
    renderEnv(p.env || {});
    renderOther(p.args || []);
  });
  if (typeof renderBuilderLoras === "function") renderBuilderLoras();
  syncGpuField();
  syncFieldInfo();
  fill($("#bPreview"), renderCommand(p, B.layout === "multi"));
  $$("#bLayout button").forEach((b) => b.classList.toggle("on", b.dataset.v === B.layout));
  $$("#bFormat button").forEach((b) => b.classList.toggle("on", b.dataset.v === B.format));
  const src = $("#bSource");
  src.hidden = !B.source && !B.profileId;
  src.textContent = B.profileId ? `profile${B.source && B.source !== "profile" ? " · " + B.source : ""}` : B.source;
  $("#bSave").title = B.profileId ? "Update this saved profile" : "Save as a new profile";
  scheduleEstimate();
  scheduleMemory();
}

// ── Builder: system RAM (MoE offload, MoE expert cache, prompt cache, mlock) ──
// The same share-of-MoE-layers slider as Profiles -> MoE offload, but written into this command as --n-cpu-moe.
const BM = { cmd: null, timer: 0, data: null, prevMode: null, prevDisk: null, prevPle: null };
const MOE_CACHE_MAX_MIB = 16384;
function scheduleMemory() {
  if (!B.cmd || B.cmd === BM.cmd) return;
  BM.cmd = B.cmd;
  clearTimeout(BM.timer);
  BM.timer = setTimeout(async () => {
    const cmd = BM.cmd;
    try { const r = await api("POST", "/api/builder/memory", { command: cmd }); if (cmd === BM.cmd) { BM.data = r.memory; renderMemory(); } }
    catch (e) { fill($("#bMem"), h("p", { class: "hint" }, e.message)); }
  }, 350);
}
const swatch = (color) => h("span", { style: `display:inline-block;width:10px;height:10px;background:${color};border-radius:2px` });
/** --n-cpu-moe for the first k MoE layers: the index after the last one moved (the first layers of some models are dense). */
function moeLayersEdit(moe, k) {
  const n = k > 0 ? moe.moe_layers[Math.min(k, moe.moe_layers.length) - 1] + 1 : 0;
  return { "n-cpu-moe": n ? String(n) : null, "cpu-moe": null };
}
function setMlock(on) {
  const D = BM.data || {};
  const mode = String(argValue("load-mode") ?? "");
  if (on) {
    BM.prevMode = mode;
    // a memory map locks with mmap+mlock; dio and the other read modes read into buffers and lock those
    edit({ "load-mode": ["", "auto", "mmap"].includes(mode) ? "mmap+mlock" : "mlock", mlock: null });
  } else if (D.mlock_flag && !["mlock", "mmap+mlock"].includes(mode)) {
    edit({ mlock: null });
  } else {
    const back = BM.prevMode != null && !["mlock", "mmap+mlock"].includes(BM.prevMode) ? BM.prevMode : (mode === "mmap+mlock" ? "mmap" : "none");
    BM.prevMode = null;
    edit({ "load-mode": back || null, mlock: null });
  }
}
// Run from disk (low RAM): memory map on, nothing locked, no prompt cache. The weights then live only in the page
// cache and are read again from disk (NVMe) whenever the OS needs the RAM. Off puts back what was there before.
// Per-layer embeddings to the CPU: a memory map to read the table from, on-demand reads
// of the big tensors, and the table itself pinned to system RAM.
function setPle(on) {
  if (on) {
    BM.prevPle = { "load-mode": argValue("load-mode") ?? null, "lazy-mode": argValue("lazy-mode") ?? null,
      "override-tensor": argValue("override-tensor") ?? null, "no-mmap": argValue("no-mmap") != null ? true : null };
    edit({ "load-mode": "mmap", "lazy-mode": "on", "override-tensor": "per_layer_token_embd=CPU", "no-mmap": null, mmap: null });
  } else {
    const back = BM.prevPle || {};
    BM.prevPle = null;
    edit({ "lazy-mode": back["lazy-mode"] ?? null, "override-tensor": back["override-tensor"] ?? null,
      "load-mode": back["load-mode"] ?? null, ...(back["no-mmap"] ? { "no-mmap": true } : {}) });
  }
}

function setFromDisk(on) {
  const mode = String(argValue("load-mode") ?? "");
  if (on) {
    BM.prevDisk = { "load-mode": argValue("load-mode") ?? null, "no-mmap": argValue("no-mmap") != null ? true : null,
      mlock: argValue("mlock") != null ? true : null, "cache-ram": argValue("cache-ram") ?? null };
    // keep a mapped read mode; dio, none and mlock read into buffers, so they go back to the default map
    const keep = ["", "auto", "mmap"].includes(mode) ? (mode || null) : (mode === "mmap+mlock" ? "mmap" : null);
    edit({ "load-mode": keep, "no-mmap": null, mmap: null, mlock: null, "cache-ram": "0" });
  } else {
    const back = BM.prevDisk || {};
    BM.prevDisk = null;
    edit({ "cache-ram": back["cache-ram"] && back["cache-ram"] !== "0" ? back["cache-ram"] : null,
      ...(back["load-mode"] != null ? { "load-mode": back["load-mode"] } : {}),
      ...(back["no-mmap"] ? { "no-mmap": true } : {}), ...(back.mlock ? { mlock: true } : {}) });
  }
}
function renderMemory() {
  const D = BM.data, el = $("#bMem");
  if (!el || !D) return;
  if (D.error) { fill(el, h("p", { class: "hint" }, D.error)); return; }
  const ram = D.ram || {}, total = ram.total || 0, free = ram.available || 0, used = Math.max(0, total - free);
  const rows = [];

  // Run from disk (low RAM): for small embedders and rerankers on NVMe, batch jobs
  const diskBox = h("input", { type: "checkbox", checked: !!D.from_disk, "aria-label": "Run from disk (low RAM)" });
  diskBox.addEventListener("change", () => setFromDisk(diskBox.checked));
  rows.push(h("div", { class: "field", style: "gap:4px" },
    h("span", {}, "Run from disk (low RAM)", h("code", {}, "--mmap · no --mlock · --cache-ram 0")),
    h("label", { class: "check" }, diskBox, D.from_disk
      ? `On: the ${gib(D.file_gib)} file is read from disk as it is used`
      : "Off · on keeps the model on disk and lets the OS take its RAM back"),
    D.from_disk && D.role === "chat"
      ? h("span", { class: "warn-text" }, "This looks like a chat model (no --embedding or --reranking). Read from disk, a chat model drops to 1-2 tokens a second. Use it for embedders and rerankers.")
      : null,
    !D.from_disk && D.load_mode === "dio"
      ? h("span", { class: "hint", style: "margin:0" }, "Turning it on drops -lm dio for the default memory map. Some ROCm builds hang on mmap; if this one does, turn it off again.")
      : null,
    h("span", { class: "hint", style: "margin:0" },
      "The memory map stays on and nothing is locked, so the weights sit in the page cache instead of the server's own RAM. When anything else needs RAM the OS drops them and reads them again from disk. "
      + "In a test, a 0.6B embedder or reranker on NVMe kept 30-73% of its RAM speed; a chat model fell to 1-2 tokens a second. Best for batch jobs like a nightly embed."),
    h("span", { class: "hint", style: "margin:0" },
      "To force a hard limit, cap the process's memory outside the command: docker run --memory=600m for a model in its own container, or systemd-run --scope -p MemoryMax=600M on a host with systemd. Argos itself sets no cap.")));

  // Per-layer embeddings (Gemma 4, Qwen 4): the n-gram table is often bigger than the
  // rest of the weights, and it does not have to sit in VRAM.
  if (D.ple) {
    const pleBox = h("input", { type: "checkbox", checked: !!D.ple.on, "aria-label": "Per-layer embeddings in system RAM" });
    pleBox.addEventListener("change", () => setPle(pleBox.checked));
    rows.push(h("div", { class: "field", style: "gap:4px" },
      h("span", {}, "Per-layer embeddings in RAM", h("code", {}, "--load-mode mmap \u00b7 --lazy-mode on \u00b7 -ot per_layer_token_embd=CPU")),
      h("label", { class: "check" }, pleBox, D.ple.on
        ? `On: the ${gib(D.ple.gib)} n-gram table stays in system RAM`
        : `Off \u00b7 on keeps the ${gib(D.ple.gib)} n-gram table out of VRAM`),
      h("span", { class: "hint", style: "margin:0" },
        `This model looks up a ${gib(D.ple.gib)} embedding table per layer, indexed by n-grams, which is more than the rest of its weights. `
        + "Sent to the CPU it is read from the memory map as it is needed, costing system RAM and a little speed instead of VRAM. "
        + "llama.cpp already streams tensors over 4 GiB from disk by itself (--lazy-mode auto); this pins the table to the CPU and makes it explicit."),
      argValue("override-tensor") && !String(argValue("override-tensor")).includes("per_layer_token_embd")
        ? h("span", { class: "warn-text" }, "Turning it on replaces the -ot you already set; turning it off puts it back.")
        : null));
  }

  // MoE offload: the share of MoE layers whose experts stay in RAM
  const moe = D.moe;
  const moeOut = h("b", { class: "mono-sm", style: "min-width:22ch" });
  if (moe) {
    const N = moe.moe_layers.length;
    const slider = h("input", { type: "range", min: 0, max: N, step: 1, value: moe.k, style: "flex:1", "aria-label": "MoE layers in RAM" });
    const draw = (k) => { moeOut.textContent = `${Math.round(100 * k / N)}% · ${k} of ${N} layers · ${gib(moe.cum_gib[k])}`; };
    slider.addEventListener("input", () => draw(Number(slider.value)));
    slider.addEventListener("change", () => edit(moeLayersEdit(moe, Number(slider.value))));
    draw(moe.k);
    rows.push(h("div", { class: "field", style: "gap:4px" },
      h("span", {}, "MoE experts in RAM", h("code", {}, "--n-cpu-moe")),
      h("div", { class: "row", style: "gap:10px;flex-wrap:nowrap;align-items:center" },
        h("span", { class: "hint", style: "margin:0" }, "GPU"), slider, h("span", { class: "hint", style: "margin:0" }, "RAM"), moeOut),
      h("span", { class: "hint", style: "margin:0" }, `${N} MoE layers, ${gib(moe.expert_gib)} of experts. More in RAM frees VRAM and costs speed. Profiles → MoE offload can still override it per model.`)));
  } else {
    const n = h("input", { type: "number", min: 0, placeholder: "0", value: argValue("n-cpu-moe") ?? "", style: "width:10ch" });
    n.addEventListener("change", () => edit({ "n-cpu-moe": n.value.trim() || null }));
    rows.push(h("label", { class: "field" }, h("span", {}, "MoE layers on CPU", h("code", {}, "-ncmoe")), n,
      h("span", { class: "hint", style: "margin:0" }, D.model ? "Not a MoE model, or its file is not readable on this host." : "No model file set.")));
  }

  // MoE expert cache: VRAM that holds the experts in use most, out of the ones in RAM
  const mc = h("input", { type: "range", min: 0, max: MOE_CACHE_MAX_MIB, step: 256, value: Math.min(D.moe_cache_mib, MOE_CACHE_MAX_MIB), style: "flex:1", "aria-label": "MoE expert cache in VRAM" });
  const mcNum = h("input", { type: "number", min: 0, step: 256, value: D.moe_cache_mib || "", placeholder: "off", style: "width:10ch" });
  const mcOut = h("b", { class: "mono-sm", style: "min-width:12ch" });
  const mcDraw = (v) => { mcOut.textContent = v > 0 ? `${(v / 1024).toFixed(2)} GiB` : "off"; };
  const mcSet = (v) => edit({ "moe-cache-mib": v > 0 ? String(v) : null });
  mc.addEventListener("input", () => { mcNum.value = mc.value === "0" ? "" : mc.value; mcDraw(Number(mc.value)); });
  mc.addEventListener("change", () => mcSet(Number(mc.value)));
  mcNum.addEventListener("change", () => mcSet(Math.max(0, Number(mcNum.value || 0))));
  mcDraw(D.moe_cache_mib);
  const inRam = D.cpu_weights_gib > 0;
  rows.push(h("div", { class: "field", style: `gap:4px;${inRam ? "" : "opacity:.7"}` },
    h("span", {}, "MoE expert cache in VRAM", h("code", {}, "--moe-cache-mib")),
    h("div", { class: "row", style: "gap:10px;flex-wrap:nowrap;align-items:center" }, h("span", { class: "hint", style: "margin:0" }, "off"), mc, mcNum, h("span", { class: "hint", style: "margin:0" }, "MiB"), mcOut),
    h("span", { class: "hint", style: "margin:0" }, inRam
      ? "Keeps the experts used most of the ones in RAM on the GPU, so most tokens skip the slow path. Spread over the cards like the layers."
      : "Only does something once some experts are in RAM (the slider above).")));

  // host prompt cache: blank keeps llama.cpp's own default
  const cram = h("input", { type: "number", min: -1, step: 1024, value: D.cache_ram_default ? "" : D.cache_ram_mib, placeholder: "8192 (llama.cpp default)", style: "width:28ch" });
  cram.addEventListener("change", () => edit({ "cache-ram": cram.value.trim() || null }));
  rows.push(h("label", { class: "field" }, h("span", {}, "Prompt cache in RAM", h("code", {}, "--cache-ram")),
    h("div", { class: "row", style: "gap:8px;align-items:center" }, cram, h("span", { class: "hint", style: "margin:0" }, "MiB · blank = default · -1 no limit · 0 off")),
    h("span", { class: "hint", style: "margin:0" }, "Processed prompts kept in RAM, so a long chat you come back to skips re-reading its prompt. It grows up to this size as chats come and go.")));

  // mlock: what it would pin, against RAM used and free now
  const lockBox = h("input", { type: "checkbox", checked: D.mlock, "aria-label": "Lock the model in RAM" });
  lockBox.addEventListener("change", () => setMlock(lockBox.checked));
  const lockWhat = D.mapped ? `the whole ${gib(D.file_gib)} file (memory-mapped, the GPU part too)` : `the ${gib(D.cpu_weights_gib)} of weights kept on the CPU`;
  const lockFits = !total || D.mlock_gib <= free || D.mlock;
  rows.push(h("div", { class: "field", style: "gap:4px" },
    h("span", {}, "Lock in RAM", h("code", {}, D.mlock_flag ? "--mlock" : "-lm mlock / mmap+mlock")),
    h("label", { class: "check" }, lockBox, D.mlock ? `On: locks ${lockWhat}` : `Off · on would lock ${lockWhat}`),
    !lockFits ? h("span", { class: "warn-text" }, `Needs ${gib(D.mlock_gib)} locked, only ${gib(free)} is free.`) : null,
    h("span", { class: "hint", style: "margin:0" }, D.mapped
      ? "Keeps the model in RAM so the OS never swaps it out or drops it from the page cache."
      : D.mlock ? "Keeps the CPU's weights from being swapped out. The file is read with -lm mlock (buffered); turning it off goes back to the load mode before."
      : `Keeps the CPU's weights from being swapped out. With -lm ${D.load_mode}, turning it on reads the file with -lm mlock (buffered) instead.`)));

  // the RAM bar: in use now, what this command adds, free after
  if (total) {
    const weights = D.cpu_weights_gib || 0;
    const locked = D.mlock ? Math.max(0, D.mlock_gib - weights) : 0;
    const prompt = D.cache_ram_mib > 0 ? D.cache_ram_mib / 1024 : 0;
    const segs = [
      ["in use now", used, "var(--muted)"],
      ["weights on the CPU", weights, "var(--series-2, #bd93f9)"],
      ["locked file", locked, "var(--warn)"],
      [`prompt cache, up to${D.cache_ram_default ? " (default)" : ""}`, prompt, "var(--series-1, #8be9fd)"],
    ];
    const need = segs.slice(1).reduce((a, s) => a + s[1], 0);
    const left = total - used - need;
    rows.push(h("div", { class: "stack", style: "gap:6px" },
      h("div", { style: "display:flex;height:18px;border-radius:4px;overflow:hidden;background:var(--bg)" },
        segs.filter((s) => s[1] > 0).map(([label, v, color]) => h("div", { style: `width:${Math.min(100, (v / total) * 100)}%;background:${color};transition:width .15s`, title: `${label}: ${gib(v)}` }))),
      h("div", { class: "row", style: "gap:12px;flex-wrap:wrap" },
        segs.filter((s) => s[1] > 0).map(([label, v, color]) => h("span", { class: "hint", style: "margin:0" }, swatch(color), ` ${label} ${gib(v)}`)),
        h("span", { class: "hint", style: "margin:0" }, swatch("var(--bg)"), ` free after ${gib(Math.max(0, left))} of ${gib(total)}`)),
      left < 0 ? h("span", { class: "warn-text" }, `This command could take ${gib(-left)} more than is free now.`) : null,
      D.cache_ram_mib < 0 ? h("span", { class: "hint", style: "margin:0" }, "The prompt cache has no limit (-1): it can grow into all the free RAM.") : null,
      h("span", { class: "hint", style: "margin:0" }, "In use now counts this model too when it is already running.")));
  }
  fill(el, rows);
}

// ── Builder: what the command needs in VRAM ──────────────────
const VE = { cmd: null, timer: 0 };
function scheduleEstimate() {
  if (!B.cmd || B.cmd === VE.cmd) return;
  VE.cmd = B.cmd;
  clearTimeout(VE.timer);
  VE.timer = setTimeout(async () => {
    const cmd = VE.cmd;
    try { const r = await api("POST", "/api/estimate", { command: cmd, profile_id: B.profileId || "" }); if (cmd === VE.cmd) renderEstimate(r.estimate); }
    catch (e) { fill($("#bVram"), h("p", { class: "hint" }, e.message)); }
    try { const r = await api("POST", "/api/ttft", { command: cmd }); if (cmd === VE.cmd) renderTtft(r.ttft); }
    catch (e) { fill($("#bTtft"), h("p", { class: "hint" }, e.message)); }
  }, 350);
}
const ctxLabel = (c) => (c >= 1048576 && c % 1048576 === 0 ? `${c / 1048576}M` : c >= 1024 ? `${num(c / 1024, 0)}K` : String(c));

// Past the trained context ONE CHAT needs RoPE stretched to cope: YaRN, scaled by how far past it goes, from
// the context it was trained on. What counts is each chat's own share: --parallel N splits -c into N slots of
// -c / N each (unless --kv-unified makes them share it), so -c 512K with --parallel 2 is two 256K chats and needs
// no RoPE on a 256K model. Back inside it, those flags come off again.
const ROPE_OFF = { "rope-scaling": null, "rope-scale": null, "yarn-orig-ctx": null };
const ropeOn = () => argValue("rope-scaling") === "yarn";
const ropeEdits = (perChat, train) => ({ "rope-scaling": "yarn", "rope-scale": String(Number((perChat / train).toFixed(3))), "yarn-orig-ctx": train });
/** The slots a context is split into, from the estimate: [chats, shared?]. */
const chatSlots = (e) => [e.parallel || 1, !!(e.shared || !e.parallel)];
/** The context one chat gets of a total c. */
function perChat(c, e) {
  const [n, shared] = chatSlots(e);
  return shared || n <= 1 ? c : Math.floor(c / n);
}
/** With RoPE on, the scale each chat needs after a change (to -c, --parallel or --kv-unified): {} when off or not past. */
function ropeFollow(ctx, parallel, unified, e) {
  if (!ropeOn() || !e.train_ctx) return {};
  const n = parallel || 1, shared = unified || !parallel;
  const one = shared || n <= 1 ? ctx : Math.floor(ctx / n);
  return one > e.train_ctx ? ropeEdits(one, e.train_ctx) : {};
}
/** A click in the VRAM card's KV table: that context, and that cache type when a row was picked. RoPE is left
 * to its own button; when it is on already, its scale follows the new per-chat context. */
function useContext(c, type, e) {
  const edits = { "ctx-size": c };
  if (type) Object.assign(edits, { "cache-type-k": type, "cache-type-v": type });
  const one = perChat(c, e);
  if (ropeOn() && e.train_ctx && one > e.train_ctx) Object.assign(edits, ropeEdits(one, e.train_ctx));
  edit(edits);
}
/** The model's own facts from its header: the context it was trained on, and how its layers use the KV cache.
 *  Fixed by the model: -c, the cache type and --parallel change the cache's size, not which layers keep it. */
function layoutFacts(e) {
  const L = e.layout;
  if (!L) return null;
  const parts = [];
  if (L.full_layers === L.layers) parts.push(`all ${L.layers} layers keep every token (full attention)`);
  else {
    parts.push(`${L.full_layers} of ${L.layers} layers keep every token`);
    if (L.swa_layers) parts.push(`${L.swa_layers} keep only the last ${L.swa_window.toLocaleString()} (sliding window)`);
    if (L.no_cache_layers) parts.push(`${L.no_cache_layers} keep a fixed-size state and no cache (linear)`);
  }
  const cache = e.cache_k === e.cache_v ? e.cache_k : `${e.cache_k}/${e.cache_v}`;
  const why = L.full_layers === L.layers
    ? "Every layer stores every token, so a long context costs the most on this kind of model."
    : "Only the full layers grow with -c, so a long context costs much less than on a model whose every layer keeps every token.";
  return h("div", { class: "model-facts", style: "margin:0 0 8px" },
    h("div", {}, h("b", {}, "Model"), ` · trained for ${L.train_ctx ? ctxLabel(L.train_ctx) : "an unknown length"} · `, parts.join(", "),
      ` · ${num(L.kv_per_token_kib, 1)} KiB per token of context (${cache})`),
    h("p", { class: "hint", style: "margin:2px 0 0" }, `${why} The layers are fixed by the model: -c, the cache type and --parallel change the cache's size, not which layers keep it.`));
}

/** The context box: total, chats and each chat's share, the trained length, and one RoPE on/off button. */
function contextBox(e) {
  const [n, shared] = chatSlots(e);
  const one = perChat(e.ctx, e), total = ctxLabel(e.ctx);
  const chats = !e.parallel ? `chats not set: llama-server picks, and they share ${total}`
    : n === 1 ? "1 chat (--parallel 1)"
    : shared ? `${n} chats share one ${total} pool (--parallel ${n} --kv-unified)`
    : `${n} chats with ${ctxLabel(one)} each (--parallel ${n})`;
  const lines = [h("div", { class: "vram-sum", style: "margin:0" }, h("b", {}, `Context ${total}`), ` · ${chats}`)];
  const facts = layoutFacts(e);
  if (facts) lines.unshift(facts);
  // the two switches on one row, each saying its state
  const uni = argValue("kv-unified") != null, on = ropeOn();
  const scale = parseFloat(argValue("rope-scale")) || 0;
  const over = e.train_ctx && one > e.train_ctx;
  const toggle = (label, state, active, title, run) => {
    const b = h("button", { class: `btn sm ${active ? "primary" : ""}`, title, onclick: run }, `${label}: ${state}`);
    return b;
  };
  const uniBtn = toggle("KV unified", uni ? "on" : "off", uni,
    uni ? "Click to turn off: each chat gets its own -c / --parallel" : "Click to turn on (--kv-unified): the chats share one pool of -c, so a long chat can use what the others leave free",
    () => edit({ "kv-unified": uni ? null : true, ...ropeFollow(e.ctx, e.parallel, !uni, e) }));
  // RoPE: on stretches each chat's own context from the trained length; with no chat past it, x2 (room to grow)
  const ropeScale = over ? one / e.train_ctx : 2;
  const ropeBtn = e.train_ctx ? toggle("RoPE", on ? `on ×${num(scale || ropeScale, 2)}` : "off", on,
    on ? "Click to turn off: removes --rope-scaling, --rope-scale and --yarn-orig-ctx"
      : `Click to turn on: --rope-scaling yarn --rope-scale ${Number(ropeScale.toFixed(3))} --yarn-orig-ctx ${e.train_ctx}`,
    () => edit(on ? ROPE_OFF : ropeEdits(Math.round(ropeScale * e.train_ctx), e.train_ctx))) : null;
  // the prompt cache across a restart: llama-server saves each slot to --slot-save-path, Argos loads it back
  const keep = argValue("slot-save-path") != null;
  const keepBtn = toggle("Keep cache", keep ? "on" : "off", keep,
    keep ? `Click to turn off: removes --slot-save-path ${argValue("slot-save-path")}`
      : "Click to turn on: adds --slot-save-path /tmp, so a restart for new settings keeps each chat's prompt cache",
    () => edit({ "--slot-save-path": keep ? null : "/tmp" }));
  lines.push(h("div", { class: "row", style: "gap:8px; margin-top:8px" }, uniBtn, ropeBtn, keepBtn));
  // what a click on each does, written out (not only on hover)
  lines.push(h("ul", { class: "hint", style: "margin:4px 0 0; padding-left:18px" },
    h("li", {}, uni ? "KV unified: click to turn off: each chat gets its own fixed -c ÷ --parallel and cannot use another's."
      : "KV unified: click to turn on (--kv-unified): the chats share one pool of -c, so a long chat can use what the others leave free."),
    h("li", {}, keep
      ? `Keep cache: on. When this profile is restarted for new settings, Argos has llama-server save each chat's prompt cache to ${argValue("slot-save-path")} (inside the llama.cpp container) and loads it back before the next request, so a long chat does not read its whole conversation again. Only when the model, context, cache type, RoPE, --parallel and KV unified stay the same; each slot's file is as big as its cache (hundreds of MB at 100k tokens).`
      : "Keep cache: click to turn on (--slot-save-path /tmp): a restart for new settings then keeps each chat's prompt cache instead of making it read its whole conversation again."),
    e.train_ctx ? h("li", {}, on ? "RoPE: click to turn off: removes --rope-scaling, --rope-scale and --yarn-orig-ctx."
      : `RoPE: click to turn on: adds --rope-scaling yarn --rope-scale ${Number(ropeScale.toFixed(3))} --yarn-orig-ctx ${e.train_ctx}. It is only needed when one chat is longer than the ${ctxLabel(e.train_ctx)} the model was trained on${over ? " (yours is)" : " (none is now)"}.`) : null));
  // what the two mean for this context, in words
  const say = [];
  say.push(uni || !e.parallel
    ? `One shared pool: each chat takes what it needs, so one can use all ${total} while the others are empty, but together they never pass ${total}.`
    : n > 1 ? `Each chat has its own ${ctxLabel(one)} and never uses another's.` : `One chat, ${total}.`);
  if (e.train_ctx) say.push(on
    ? (over ? `RoPE stretches each chat's ${ctxLabel(one)} from the ${ctxLabel(e.train_ctx)} the model was trained on.`
      : `RoPE is on but not needed: each chat's ${ctxLabel(one)} fits the trained ${ctxLabel(e.train_ctx)}, and it slightly blurs positions.`)
    : (over ? `Each chat's ${ctxLabel(one)} is past the trained ${ctxLabel(e.train_ctx)}: turn RoPE on, or the model loses track past ${ctxLabel(e.train_ctx)}.`
      : `RoPE is not needed: each chat's ${ctxLabel(one)} fits the trained ${ctxLabel(e.train_ctx)}.`));
  lines.push(h("p", { class: "hint", style: "margin:6px 0 0" }, say.join(" ")));
  if (on && over && scale && Math.abs(scale - one / e.train_ctx) > 0.01) {
    lines.push(h("div", { class: "row", style: "gap:8px; margin-top:6px" },
      h("span", { class: "pill warn" }, `RoPE is ×${num(scale, 2)}, each chat needs ×${num(one / e.train_ctx, 2)}`),
      btn(`Set ×${num(one / e.train_ctx, 2)}`, () => edit(ropeEdits(one, e.train_ctx)), "sm")));
  }
  // the same -c for other chat counts: what each chat would get, and whether it needs RoPE (click a row to use it)
  const counts = [...new Set([1, 2, 4, n].filter((x) => x > 0))].sort((a, b) => a - b);
  const t = h("table", { class: "dense slot-table" });
  renderTable(t, [
    { label: "Parallel (-np)", cell: (x) => (x === (e.parallel || 0) ? h("b", {}, String(x)) : String(x)) },
    { label: "Each chat", cell: (x) => (shared && x > 1 ? `shares ${total} with ${x - 1} other${x > 2 ? "s" : ""}` : `${ctxLabel(shared ? e.ctx : Math.floor(e.ctx / x))} of its own`) },
    { label: `KV cache per chat (${e.cache_k === e.cache_v ? e.cache_k : `${e.cache_k}/${e.cache_v}`})`, cell: (x) => (e.kv_gib == null ? DASH
      : shared && x > 1 ? `${num(e.kv_gib, 2)} GiB pool, shared` : `${num(e.kv_gib / x, 2)} GiB${x > 1 ? ` (of ${num(e.kv_gib, 2)})` : ""}`) },
    { label: "RoPE", cell: (x) => {
      const each = shared ? e.ctx : Math.floor(e.ctx / x);
      return !e.train_ctx ? DASH : each > e.train_ctx ? h("span", { class: "pill warn" }, `needed ×${num(each / e.train_ctx, 2)}`) : h("span", { class: "muted" }, "not needed");
    } },
  ], counts, { key: null }, "", { onRow: (x) => edit({ parallel: String(x), ...ropeFollow(e.ctx, x, uni, e) }), rowClass: (x) => (x === (e.parallel || 0) ? "sel" : "") });
  lines.push(h("div", { class: "table-wrap", style: "margin-top:8px" }, t),
    h("p", { class: "hint", style: "margin:4px 0 0" }, `Click a row to use that --parallel. The total KV cache is the same in every row (${e.kv_gib != null ? `${num(e.kv_gib, 2)} GiB, ` : ""}set by -c ${total} and the cache type): --parallel only decides how it is shared out.`),
    h("details", { class: "advanced", style: "margin-top:8px" }, h("summary", {}, "How --parallel, the cache and RoPE fit together"),
      h("ul", { class: "hint", style: "margin:6px 0 0; padding-left:18px" },
        h("li", {}, "-c is the KV cache: memory for every token every chat holds at once. Its size in VRAM is -c × the cache type (q8_0 is about twice q4_0), whatever --parallel is."),
        h("li", {}, "--parallel N is how many chats run at the same time. Without --kv-unified each gets its own fixed slice, -c ÷ N; a chat that fills its slice cannot borrow from the others."),
        h("li", {}, "--kv-unified makes the slices one shared pool: each chat takes what it needs, one can use all of -c while the others are empty, but together they never pass -c."),
        h("li", {}, `RoPE (YaRN) is about one chat's length, not the total: it is needed only when one chat can be longer than the model was trained on${e.train_ctx ? ` (${ctxLabel(e.train_ctx)} here)` : ""}, and the scale is that chat's context ÷ the trained length (1M ÷ 256K = ×4). It costs no memory, but it loosens positions for every chat, short ones too.`),
        h("li", {}, "The chats also share the GPU's speed: llama.cpp works on all of them in each batch, so a chat reading a long prompt slows the others' answers (Logs → per slot shows each ID)."))));
  return lines;
}
/** Seconds as "0.8 s", "42 s" or "3.1 min". */
const secs = (s) => (s == null ? DASH : s >= 120 ? `${num(s / 60, 1)} min` : s >= 10 ? `${num(s, 0)} s` : `${num(s, 1)} s`);
/** The TTFT card: cold start (load + prompt) and warm (prompt only), where each number comes from, the model's
 *  other measured configs (click to use their settings) and the settings that change it (click to try). */
function renderTtft(t) {
  const box = $("#bTtft");
  if (!box) return;
  if (!t || !t.ok) return fill(box, h("p", { class: "hint", style: "margin:0" }, (t && t.error) || "Pick a model to see how long its first token takes."));
  const L = t.load, P = t.prefill;
  const ref = t.rows.find((r) => r.tokens === 2048) || t.rows[t.rows.length - 1];
  const loadS = L.seconds || 0, promptS = (ref && ref.warm_s) || 0, total = loadS + promptS;
  const bar = total > 0 ? h("div", { class: "vram-bar", title: `cold start with a ${ref ? ref.tokens : ""}-token prompt: ${secs(total)}` },
    h("i", { style: `width:${(loadS / total) * 100}%;background:var(--muted)`, title: `load: ${secs(loadS)}` }),
    h("i", { style: `width:${(promptS / total) * 100}%;background:var(--accent, #6aa)`, title: `prompt: ${secs(promptS)}` })) : null;
  const head = h("div", { class: "vram-sum" },
    h("b", {}, "Load "), secs(L.seconds), " ", h("span", { class: `pill ${L.source.startsWith("measured") ? "ok" : ""}`,
      title: L.source.startsWith("measured") ? `median of ${L.n} load(s); the file-size estimate is ${secs(L.estimate_s)}` : `${num(t.size_gb, 1)} GB at ${t.disk_gbps} GB/s + ${t.start_s} s start (Settings → Time to first token)` }, L.source),
    ` · -lm ${t.load_mode} · `, h("b", {}, "Prompt "), P.tps ? `${num(P.tps, 0)} t/s` : "unknown", " ",
    h("span", { class: `pill ${P.source.startsWith("measured") ? "ok" : ""}`, title: P.n ? `median of ${P.n} request(s) or benchmarks` : "run a benchmark or use the model to measure it" }, P.source));
  const rows = t.rows.length && P.tps ? h("details", { class: "vram-compare", open: true },
    h("summary", { class: "hint" }, "Time to first token by prompt length · warm = model already loaded"),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "prompt"), ...t.rows.map((r) => h("th", { class: "num" }, ctxLabel(r.tokens))))),
      h("tbody", {},
        h("tr", {}, h("td", { title: "the model is loaded: only the prompt" }, "warm"), ...t.rows.map((r) => h("td", { class: "num" }, secs(r.warm_s)))),
        h("tr", {}, h("td", { title: "the model has to load first (Argos swapped it out)" }, "cold"), ...t.rows.map((r) => h("td", { class: "num" }, secs(r.cold_s)))))))) : null;
  const flagText = (d) => Object.entries(d).map(([k, v]) => v === null ? `no --${k}` : v === true ? `--${k}` : `--${k} ${v}`).join(" ");
  const configs = t.configs.length > 1 || (t.configs.length && !t.configs[0].current) ? h("details", { class: "vram-compare" },
    h("summary", { class: "hint" }, "Measured prompt speed of this model's other configs · click one to use its settings"),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, h("th", {}, "config"), h("th", {}, "differs by"), h("th", { class: "num" }, "prompt t/s"), h("th", { class: "num" }, "2K warm"))),
      h("tbody", {}, t.configs.map((c) => h("tr", { class: c.current ? "sel" : "" },
        h("td", {}, c.label), h("td", { class: "mono-sm" }, c.current ? "this command" : flagText(c.diff) || "other flags"),
        h("td", { class: `num${c.current ? "" : " pick"}`, title: c.current ? `${c.n} measurement(s)` : `Use these settings: ${flagText(c.diff)}`,
          onclick: c.current ? null : () => { const ed = {}; for (const [k, v] of Object.entries(c.diff)) ed[k] = v; edit(ed); } }, num(c.prefill_tps, 0)),
        h("td", { class: "num" }, secs(2048 / c.prefill_tps)))))))) : null;
  const tips = t.tips.length ? h("details", { class: "vram-compare", open: !P.tps },
    h("summary", { class: "hint" }, "Settings that change it"),
    h("ul", { class: "hint", style: "margin:4px 0 0;padding-left:18px" }, t.tips.map((x) => h("li", {},
      h("b", {}, x.flag), ` (${x.phase}) ${x.current}${x.suggest ? ` → ${x.suggest}` : ""}: ${x.why} `,
      x.edits ? btn("Try", () => edit(x.edits), "sm") : null)))) : null;
  fill(box, head, bar, rows, configs, tips,
    h("p", { class: "hint", style: "margin:6px 0 0" }, "Cold = load + prompt. A model Argos keeps loaded only pays the prompt; a matching prompt prefix with --cache-reuse pays only the new part."));
}
function renderEstimate(e) {
  const box = $("#bVram");
  if (!KVC.servers) kvServers().then(() => { if (e && e.ok) renderEstimate(e); });  // compiled pairs for the KV table
  if (!e || !e.ok) {
    fill($("#bCtx"), h("p", { class: "hint", style: "margin:0" }, "Pick a model to see how its context splits between chats."));
    return fill(box, h("p", { class: "hint", style: "margin:0" }, (e && e.error) || "Pick a model to see its size."));
  }
  const parts = [["model", e.weights_gib, "var(--accent, #6aa)"], ["KV cache", e.kv_gib, "var(--red)"], ["buffers", e.overhead_gib, "var(--muted)"]];
  const sum = e.weights_gib + e.kv_gib + e.overhead_gib;
  const bar = h("div", { class: "vram-bar", title: `${num(sum, 2)} GiB estimated` },
    parts.map(([l, v, c]) => h("i", { style: `width:${Math.max(0, (v / sum) * 100)}%;background:${c}`, title: `${l}: ${num(v, 2)} GiB` })));
  const cache = e.cache_k === e.cache_v ? e.cache_k : `${e.cache_k}/${e.cache_v}`;
  const M = e.measured;
  const measuredLine = M ? h("div", { class: "vram-sum" }, h("span", { class: "pill ok", title: `Measured ${ago(M.at)}${M.per_card && M.per_card.length > 1 ? ` across ${M.per_card.length} cards (${M.per_card.map((x) => num(x, 1)).join(" + ")} GiB)` : ""}. It replaces the estimate everywhere, until this profile's command changes.` }, "measured"),
    " ", h("b", {}, `${num(M.gib, 1)} GiB`), ` when it last loaded · the estimate below was ${num(e.estimate_gib, 1)} GiB (${e.estimate_gib > M.gib ? "+" : ""}${num(e.estimate_gib - M.gib, 1)})`) : null;
  const total = M ? e.estimate_gib : e.gib;
  const head = h("div", { class: "vram-sum" },
    M ? "Estimate: " : null, h("b", {}, `${num(total, 1)} GiB`), " = ",
    `${num(e.weights_gib, 1)} model`, e.extra_gib ? ` (incl. ${num(e.extra_gib, 1)} mmproj/draft)` : "",
    ` + ${num(e.kv_gib, 1)} KV cache (${ctxLabel(e.ctx)} context, ${cache}) + ${num(e.overhead_gib, 1)} buffers`);
  const notes = [...(e.notes || [])].filter(Boolean);
  let table = null;
  const kvAll = lsGet("argos.kvAll") === "1";
  const kvToggle = e.compare ? h("button", { type: "button", class: "btn sm ghost", style: "margin-left:8px",
    title: kvAll ? "Show only the main cache types" : "List every cache type, with the ones the default server's llama.cpp build has a fast kernel for",
    onclick: (ev) => { ev.preventDefault(); ev.stopPropagation(); lsSet("argos.kvAll", kvAll ? "0" : "1"); renderEstimate(e); } },
    kvAll ? "Main types" : `Show all (${e.compare.types.length})`) : null;
  if (e.compare) {
    const C = e.compare;
    const ropeCol = (c) => e.train_ctx && perChat(c, e) > e.train_ctx;
    table = h("details", { class: "vram-compare", open: true }, h("summary", { class: "hint" }, "KV cache size (GiB) by cache type and total context · click a size to use it"
      + (C.ctx.some(ropeCol) ? " · * = each chat longer than the model was trained on" : ""), kvToggle),
      h("div", { class: "table-wrap" }, h("table", { class: "dense" },
        h("thead", {}, h("tr", {}, h("th", {}, "cache"), C.ctx.map((c) => h("th", { class: "num pick", style: c === e.ctx ? "color:var(--strong)" : "",
          title: `Use ${ctxLabel(c)} context (${ctxLabel(perChat(c, e))} per chat)${ropeCol(c) ? ": past the trained context, turn RoPE on" : ""}`, onclick: () => useContext(c, null, e) },
          ctxLabel(c), ropeCol(c) ? h("span", { class: "muted", style: "font-weight:400" }, "*") : null)))),
        h("tbody", {}, kvTableTypes(C.types, e).map((t) => h("tr", { class: t.type === e.cache_k ? "sel" : "" }, h("td", { title: t.note || "" }, t.type, t.note ? h("span", { class: "muted" }, " ·") : null),
          t.kv_gib.map((v, i) => v == null ? h("td", { class: "num" }, DASH) : h("td", { class: "num pick",
            style: C.ctx[i] === e.ctx && t.type === e.cache_k ? "font-weight:700;color:var(--strong)" : "",
            title: `Use ${ctxLabel(C.ctx[i])} context with a ${t.type} cache (${num(v, 2)} GiB)`, onclick: () => useContext(C.ctx[i], t.type, e) }, num(v, 2)))))))));
  }
  // an unknown cache type: say its bits per value here and it is saved to Settings -> KV cache types
  const unknown = (e.notes || []).map((n) => (n.match(/unknown cache type '([^']+)'/) || [])[1]).find(Boolean);
  let define = null;
  if (unknown) {
    const bits = h("input", { type: "number", step: "0.25", min: "0.5", max: "32", placeholder: "3.5", style: "width:80px" });
    define = h("div", { class: "row", style: "margin-top:6px;gap:6px;align-items:center" },
      h("span", { class: "hint", style: "margin:0" }, `${unknown} stores`), bits, h("span", { class: "hint", style: "margin:0" }, "bits per value"),
      btn("Save", async () => {
        const v = parseFloat(bits.value);
        if (!(v > 0)) return toast("Bits per value, e.g. 3.5", "err");
        const cur = ((S.settings || (await loadSettings())).kv || {}).custom_types || "";
        const list = cur.split(/[,;\n]+/).map((x) => x.trim()).filter((x) => x && !x.toLowerCase().startsWith(`${unknown.toLowerCase()}=`));
        try { await api("PUT", "/api/settings/kv", { custom_types: [...list, `${unknown}=${v}`].join(", ") }); await loadSettings(); VE.cmd = null; scheduleEstimate(); toast(`Saved: ${unknown} = ${v} bits per value.`, "ok"); } catch (err) { fail(err); }
      }, "sm primary"));
  }
  fill($("#bCtx"), ...contextBox(e));
  fill(box, measuredLine, head, bar, notes.length ? h("p", { class: "hint", style: "margin:6px 0 0" }, notes.join(" · ")) : null, define, table,
    h("p", { class: "hint", style: "margin:6px 0 0" }, "Model + KV cache are close. Buffers are a rough guess, and models that keep part of themselves on the CPU (Gemma-4 E2B/E4B) come out high."));
}

// Env presets: named sets of env vars and flags ("Tensor Environment"). A profile links to them by
// ARGOS_PRESETS=<id>,<id> in its environment; they are filled in when it runs, so editing one changes every model.
const ENVP = { list: null };
const PRESET_VAR = "ARGOS_PRESETS";
async function loadEnvPresets() {
  try { ENVP.list = (await api("GET", "/api/env-presets")).presets; } catch (e) { ENVP.list = []; }
  return ENVP.list;
}
function linkedPresets() {
  return String(((B.parsed || {}).env || {})[PRESET_VAR] || "").split(",").map((x) => x.trim()).filter(Boolean);
}
/** Copy a preset's values into the command as its own rows, to edit like any other (what is set stays). */
async function applyPreset(pid, part) {
  await B.queue;
  try {
    const r = await api("POST", `/api/env-presets/${encodeURIComponent(pid)}/apply`, { command: B.cmd, part });
    B.cmd = r.command;
    edit({});
    const name = ((ENVP.list || []).find((p) => p.id === pid) || {}).name || pid;
    toast(r.added.length ? `${name}: added ${r.added.join(", ")}. Edit them like any other row.` : `${name}: everything in it is set here already.`, "ok");
  } catch (e) { fail(e); }
}
/** The preset row, on the Environment and the Other flags card alike: one list of presets, and applying one
 *  fills in both its environment variables and its flags. */
function presetBar(part) {
  if (!ENVP.list) { loadEnvPresets().then(() => B.parsed && renderBuilder()); return h("div", { class: "muted mono-sm" }, "Loading presets…"); }
  const what = (p) => [(p.env || "").split("\n").filter((l) => l.includes("=")).length ? "env" : "", (p.flags || "").trim() ? "flags" : ""].filter(Boolean).join(" + ");
  const pick = h("select", { "aria-label": "Apply a preset", style: "flex:1;min-width:0" },
    h("option", { value: "" }, ENVP.list.length ? "Apply a preset…" : "No presets yet"),
    ENVP.list.map((p) => h("option", { value: p.id }, `${p.name} (${what(p)})`)));
  pick.onchange = () => { if (pick.value) applyPreset(pick.value, "all"); };
  // a preset from what this profile has: its environment and its other flags
  const saveAs = () => {
    const env = Object.entries((B.parsed || {}).env || {}).filter(([k]) => k !== PRESET_VAR);
    const flags = ((B.parsed || {}).args || []).filter((a) => a.flag && !KEY_NAMES.has(a.name)).map((a) => (a.value == null ? a.flag : `${a.flag} ${a.value}`)).join(" ");
    return presetForm({ name: "", env: env.map(([k, v]) => `${k}=${v}`).join("\n"), flags }, null, true);
  };
  // an older profile linked to a preset instead of holding its values: offer to bring them in to edit
  const linked = part === "env" ? linkedPresets() : [];
  const byId = Object.fromEntries(ENVP.list.map((p) => [p.id, p]));
  return h("div", { class: "stack", style: "gap:6px;margin-bottom:8px" },
    linked.length ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" },
      h("span", { class: "muted mono-sm" }, "Linked:"),
      linked.map((id) => h("span", { class: `chip${byId[id] ? "" : " warn"}`, title: byId[id] ? "Its values are filled in when this runs. Make editable copies them into this card." : "This preset was deleted: the link does nothing" },
        byId[id] ? byId[id].name : `${id} (gone)`)),
      btn("Make editable", async () => { for (const id of linked) await applyPreset(id, "all"); }, "sm")) : null,
    h("div", { class: "row", style: "gap:6px;flex-wrap:nowrap" }, pick,
      btn("Save as preset", saveAs, "sm ghost", "save"), btn("Presets", manageEnvPresets, "sm ghost", "sliders")));
}
function manageEnvPresets() {
  const body = h("div", { class: "stack" });
  const draw = () => fill(body,
    h("p", { class: "hint", style: "margin:0" }, "A preset is a starting set of environment variables and flags. Apply it from a profile's Environment or Other flags card: both its variables and its flags are copied into the profile, where you change whatever that model needs. Values the profile already has stay."),
    (ENVP.list || []).length ? h("div", { class: "ody-list" }, ENVP.list.map((p) => h("div", { class: "ody-row" },
      h("div", { class: "ody-main" }, h("div", { class: "cell-main" }, p.name),
        h("div", { class: "cell-sub mono-sm" }, [p.env.split("\n").filter(Boolean).join(" "), p.flags].filter(Boolean).join(" · ")),
        p.profiles.length ? h("div", { class: "cell-sub" }, `still linked (not copied) by ${p.profiles.join(", ")}`) : null),
      btn("Edit", () => presetForm(p, draw), "sm"),
      iconBtn("trash", "Delete", async () => {
        if (!(await confirmBox(`Delete ${p.name}?${p.profiles.length ? ` ${p.profiles.length} profile(s) linked to it run without it.` : ""}`, "Delete"))) return;
        try { await api("DELETE", `/api/env-presets/${p.id}`); await loadEnvPresets(); draw(); if (B.parsed) renderBuilder(); } catch (e) { fail(e); }
      }, "danger")))) : h("div", { class: "empty" }, "No presets yet."),
    h("div", { class: "row end" }, btn("New preset", () => presetForm(null, draw), "sm primary", "plus")));
  draw();
  modal("Presets", body, [{ label: "Close", run: (c) => c() }]);
}
function presetForm(p, after, asNew = false) {
  const editing = p && !asNew;  // asNew: a new preset, started from these values
  const name = h("input", { type: "text", value: p ? p.name : "", placeholder: "Tensor Environment" });
  const env = h("textarea", { rows: 6, spellcheck: "false", placeholder: "HIP_FORCE_DEV_KERNARG=1\nHSA_ENABLE_SDMA=0" }, p ? p.env : "");
  const flags = h("input", { type: "text", value: p ? p.flags : "", spellcheck: "false", placeholder: "-sm tensor --no-warmup" });
  modal(editing ? `Edit ${p.name}` : "New preset", h("div", { class: "stack" },
    h("label", { class: "field" }, h("span", {}, "Name"), name),
    h("label", { class: "field" }, h("span", {}, "Environment (KEY=VALUE per line)"), env),
    h("label", { class: "field" }, h("span", {}, "Flags"), flags),
    h("small", { class: "hint" }, "Either or both: environment variables, flags, or a mix.")), [
    { label: "Cancel", run: (c) => c() },
    { label: "Save", cls: "primary", icon: "save", run: async (c) => {
      const id = editing ? p.id : name.value.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 48);
      try {
        await api("PUT", `/api/env-presets/${id}`, { name: name.value, env: env.value, flags: flags.value });
        await loadEnvPresets(); c(); after && after();
        toast(editing ? "Saved. Apply it again to bring the new values into a profile." : `${name.value} saved. Apply it from a profile's Environment or Other flags card: it fills in both.`, "ok");
        if (B.parsed) renderBuilder();
      } catch (e) { fail(e); }
    } }]);
}
function renderEnv(env) {
  env = Object.fromEntries(Object.entries(env).filter(([k]) => k !== PRESET_VAR));  // the link shows as the preset bar
  const entries = Object.entries(env);
  const rowFor = (k, v, i) => h("div", { class: "row", style: "flex-wrap:nowrap" },
    h("input", { type: "text", value: k, placeholder: "NAME", dataset: { fk: `env-k-${i}` }, style: "flex:1", onchange: commitEnv, spellcheck: "false" }),
    h("input", { type: "text", value: v, placeholder: "value", dataset: { fk: `env-v-${i}` }, style: "flex:1.4", onchange: commitEnv, spellcheck: "false" }),
    i < entries.length ? iconBtn("x", "Remove", (e) => { e.target.closest(".row").remove(); commitEnv(); }, "ghost") : iconBtn("plus", "Add (NAME=value pasted into the name is split for you)", commitEnv));
  fill($("#bEnv"), presetBar("env"), entries.map(([k, v], i) => rowFor(k, v, i)), rowFor("", "", entries.length));
}
function commitEnv() {
  const env = {};
  const link = ((B.parsed || {}).env || {})[PRESET_VAR];
  if (link) env[PRESET_VAR] = link;
  $$("#bEnv .row").forEach((r) => {
    const [k, v] = $$("input", r).map((i) => i.value.trim());
    if (!k) return;
    // "HSA_FORCE_FINE_GRAIN_PCIE=1" (or several, or "export ...") pasted into the name: split into name and value
    const pairs = /[=\s]/.test(k) ? pastedEnv(k) : [[k, null]];
    for (const [name, val] of pairs) env[name] = val != null ? val : (pairs.length === 1 ? v : "");
  });
  edit({}, env);
}

/** Shell words of pasted text: quotes kept together, line continuations ("\\" at a line end) and newlines are spaces. */
function shellWords(text) {
  const out = [];
  let cur = "", quote = null, any = false;
  for (const ch of String(text || "").replace(/\\\r?\n/g, " ")) {
    if (quote) { if (ch === quote) quote = null; else cur += ch; continue; }
    if (ch === '"' || ch === "'") { quote = ch; any = true; continue; }
    if (/\s/.test(ch)) { if (cur || any) out.push(cur); cur = ""; any = false; continue; }
    cur += ch;
  }
  if (cur || any) out.push(cur);
  return out;
}
/** [flag, value or true] for every flag in pasted text: "--min-p 0 --top-k=20 --no-warmup" or a bare "min-p".
 * A word after a flag is its value unless it is a flag itself; "-1" and "-0.5" are values (numbers), not flags. */
function pastedFlags(text) {
  const words = shellWords(text).filter((w) => w !== "\\");
  const isFlag = (w) => /^-/.test(w) && !/^-\d/.test(w);
  const out = [];
  for (let i = 0; i < words.length; i++) {
    let w = words[i];
    if (!isFlag(w)) {
      if (i === 0) w = `--${w}`;  // "min-p 0": the first word is the flag even without its dashes
      else continue;
    }
    const eq = w.indexOf("=");
    if (eq > 0) { out.push([w.slice(0, eq), w.slice(eq + 1)]); continue; }
    const next = words[i + 1];
    if (next != null && !isFlag(next)) { out.push([w, next]); i++; } else out.push([w, true]);
  }
  return out;
}
/** NAME=value pairs in pasted text: one per line or word, "export NAME=value" too. A bare NAME keeps the value box. */
function pastedEnv(text) {
  return shellWords(String(text || "").replace(/^\s*export\s+/gm, "")).map((w) => {
    const eq = w.indexOf("=");
    return eq > 0 ? [w.slice(0, eq).trim(), w.slice(eq + 1)] : [w.trim(), null];
  }).filter(([k]) => /^[A-Za-z_][A-Za-z0-9_]*$/.test(k));
}

function renderOther(args) {
  const rows = args.map((a, i) => ({ a, i })).filter(({ a }) => !KEY_NAMES.has(a.name));
  const list = rows.map(({ a, i }) => h("div", { class: "row", style: "flex-wrap:nowrap" },
    h("code", { class: "tk-flag", style: "min-width:120px" }, a.flag || "(arg)"),
    a.value == null
      ? h("span", { class: "muted mono-sm", style: "flex:1" }, "switch")
      : h("input", { type: "text", value: a.value, dataset: { fk: `arg-${i}` }, style: "flex:1", spellcheck: "false",
          onchange: (e) => edit({}, undefined, { [i]: e.target.value }) }),
    iconBtn("x", `Remove ${a.flag}`, () => edit({}, undefined, { [i]: null }), "ghost")));
  const nf = h("input", { type: "text", placeholder: "--flag", dataset: { fk: "new-flag" }, style: "min-width:120px;flex:0.8", spellcheck: "false" });
  const nv = h("input", { type: "text", placeholder: "value (empty = switch)", dataset: { fk: "new-val" }, style: "flex:1", spellcheck: "false" });
  const add = () => {
    const pairs = pastedFlags(nf.value);
    if (!pairs.length) return;
    // one flag typed alone takes the value box; anything pasted with its value ("--min-p 0") keeps that value
    if (pairs.length === 1 && pairs[0][1] === true && nv.value.trim()) pairs[0][1] = nv.value.trim();
    edit(Object.fromEntries(pairs));
  };
  nv.addEventListener("keydown", (e) => { if (e.key === "Enter") add(); });
  nf.addEventListener("keydown", (e) => { if (e.key === "Enter") add(); });
  fill($("#bOther"), presetBar("flags"), list.length ? list : h("div", { class: "muted mono-sm" }, "No other flags."), h("div", { class: "row", style: "flex-wrap:nowrap" }, nf, nv, iconBtn("plus", "Add flag", add)));
}

async function saveProfile(asNew) {
  if (!B.parsed) return;
  await B.queue;
  const name = $("#bName").value.trim() || $("#bBase").value.trim() || "profile";
  const updating = !asNew && !!B.profileId;
  let load = false;
  if (updating) {
    let d;
    try { d = await api("POST", "/api/profiles/diff", { profile_id: B.profileId, name, launch_command: B.cmd }); } catch (e) { return fail(e); }
    if (!d.changes.length) { toast("Nothing changed."); return; }
    const choice = await reviewChanges(d, name);
    if (!choice) return;
    load = choice.load;
  }
  try {
    const res = await api("POST", "/api/profiles", {
      profile_id: asNew ? null : B.profileId, name, base_model: $("#bBase").value.trim(),
      source: B.source === "profile" ? "" : B.source, launch_command: B.cmd,
    });
    B.profileId = res.profile.profile_id;
    $("#bName").value = res.profile.name;
    markSaved();
    toast(updating ? `Updated “${name}”.` : `Saved “${name}”.`, "ok");
    if (updating) {
      const r = await api("POST", `/api/profiles/${B.profileId}/apply`, { load });
      if (r.refresh === "ok") toast(load ? `The engine has the new settings; loading ${r.variant_id} now.` : "The engine has the new settings.", "ok");
      else if (r.refresh !== "skipped") toast(r.refresh, "err");
    }
    renderBuilder();
    loadProfiles().catch(fail);
    loadModels().catch(fail);
  } catch (e) { fail(e); }
}

/** Show what a save changes; resolves to {load} on confirm or null on cancel. */
function reviewChanges(d, name) {
  return new Promise((resolve) => {
    let result = null;
    const v = (x) => (x == null ? h("span", { class: "muted" }, "not set") : x === "" ? h("span", { class: "muted" }, "on") : x);
    const rows = d.changes.map((c) => h("tr", { class: `diff-${c.change}` },
      h("td", {}, h("code", { class: c.env ? "tk-env" : "tk-flag" }, c.name)), h("td", { class: "before" }, v(c.before)), h("td", {}, "→"), h("td", { class: "after" }, v(c.after))));
    const load = h("input", { type: "checkbox", checked: d.running === true });
    const where = !d.engine ? "The engine is not reachable, so this only saves the preset."
      : d.variant_id ? `In the engine this is ${d.variant_id}${d.running ? ", loaded right now" : ""}. Only this model restarts with the new settings; other models stay loaded.`
        : "The engine will list this preset after its next refresh.";
    modal(`Save changes to “${name}”?`, h("div", { class: "stack" },
      h("table", { class: "diff" }, h("thead", {}, h("tr", {}, h("th", {}, "Setting"), h("th", {}, "Before"), h("th", {}), h("th", {}, "After"))), h("tbody", {}, rows)),
      h("p", { class: "hint", style: "margin:0" }, where),
      d.engine && d.variant_id ? h("label", { class: "check" }, load, "Load it with the new settings now") : null), [
      { label: "Cancel", run: (c) => c() },
      { label: "Save", cls: "primary", icon: "save", run: (c) => { result = { load: load.checked }; c(); } }],
    () => resolve(result));
  });
}

// ── Profiles view ────────────────────────────────────────────
const profileSort = { key: null, asc: false };
const PG = openGroups("argos.profiles.open");
function fillProfileModels() {
  const sel = $("#pModel"), cur = sel.value;
  const ids = [...new Set(S.profiles.map((p) => p.model_id || p.base_model).filter(Boolean))].sort();
  fill(sel, h("option", { value: "" }, `All models (${S.profiles.length})`),
    ids.map((id) => h("option", { value: id }, `${id} (${S.profiles.filter((p) => (p.model_id || p.base_model) === id).length})`)));
  sel.value = ids.includes(cur) ? cur : "";
}
function showProfilesFor(modelId) {
  show("profiles");
  fillProfileModels();
  $("#pModel").value = modelId;
  renderProfiles();
}
async function toggleFavorite(p) {
  try {
    await api("PUT", `/api/profiles/${encodeURIComponent(p.profile_id)}/favorite`, { on: !p.favorite });
    await loadProfiles();
  } catch (e) { fail(e); }
}
const FAV_GROUP = "\u0000fav", RECENT_GROUP = "\u0000recent";
const RECENT_S = 14 * 86400, RECENT_N = 6;  // used in the last two weeks, at most six
function renderProfiles() {
  fillProfileModels();
  renderModelDefaults();
  const q = $("#pSearch").value.trim().toLowerCase(), m = $("#pModel").value;
  const rows = S.profiles.filter((p) => (!m || (p.model_id || p.base_model) === m)
    && (!q || `${p.name} ${p.base_model} ${p.model_id} ${p.launch_command} ${p.source}`.toLowerCase().includes(q)));
  // starred profiles, then the few used last, sit open at the top; everything else is grouped by model family
  const recent = new Set(S.profiles.filter((p) => !p.favorite && p.last_used_at && serverNow() - p.last_used_at < RECENT_S)
    .sort((a, b) => b.last_used_at - a.last_used_at).slice(0, RECENT_N).map((p) => p.profile_id));
  const pinned = { [FAV_GROUP]: 0, [RECENT_GROUP]: 1 };
  renderTable($("#pTable"), [
    { label: "", cell: (p) => h("td", { style: "width:1%" }, h("button", {
      class: "icon-btn ghost", title: p.favorite ? "Unstar" : "Star", "aria-label": "Favorite",
      style: p.favorite ? "color:var(--warn)" : "color:var(--muted)", onclick: () => toggleFavorite(p) }, icon("star"))) },
    { key: "name", label: "Name", cell: (p) => h("td", {}, h("span", { class: "strong" }, p.name),
      p.source && p.source !== "profile" ? h("div", { class: "cell-sub" }, h("span", { class: "pill", title: "where this profile came from" }, p.source)) : null) },
    { key: "model_id", label: "Model", cell: (p) => h("td", { class: "trunc", style: "max-width:160px;word-break:break-all", title: p.summary?.model || "" },
      // the file name once (its id is the same name in lower case); the id only shows when it really differs
      p.base_model || p.model_id || DASH, p.base_model && p.model_id && p.base_model.toLowerCase() !== p.model_id.toLowerCase() ? h("div", { class: "muted mono-sm" }, p.model_id) : null) },
    { label: "Settings", cell: (p) => h("div", { class: "chips" }, settingChips(p.summary)) },
    { key: "vram", label: "VRAM", num: true, sort: (p) => ((S.profileEst || {})[p.profile_id] || {}).gib || 0, cell: (p) => {
      const e = (S.profileEst || {})[p.profile_id];
      if (!e) return h("span", { class: "muted" }, S.profileEst ? DASH : "…");
      if (!e.ok) return h("span", { class: "pill bad", title: e.error }, "file missing");
      const est = `${num(e.weights_gib, 2)} model + ${num(e.kv_gib, 2)} KV cache (${ctxLabel(e.ctx)}, ${e.cache_k}) + ${num(e.overhead_gib, 2)} buffers`;
      if (e.measured) return h("td", { class: "num nowrap", title: `Measured when it last loaded (${ago(e.measured.at)}).\nEstimate was ${num(e.estimate_gib, 2)} GiB: ${est}` },
        h("b", {}, `${num(e.gib, 1)} GiB`), h("div", { class: "cell-sub" }, h("span", { class: "pill ok" }, "measured"), ` est. ${num(e.estimate_gib, 1)}`));
      return h("td", { class: "num nowrap", title: `Estimate: ${est}\nIt is replaced by the real size the first time this profile loads.` },
        h("b", {}, `${num(e.gib, 1)} GiB`), h("div", { class: "cell-sub" }, `${num(e.weights_gib, 1)} + ${num(e.kv_gib, 1)} KV @ ${ctxLabel(e.ctx)}`));
    } },
    { label: "Tips", cell: (p) => profileTips(p) },
    { label: "Served as", cell: (p) => servedCell(p) },
    { key: "last_used_at", label: "Used", sort: (p) => p.last_used_at || 0,
      cell: (p) => h("td", { class: "nowrap", title: "Used: launched, or made its model's default. Edited: last saved." },
        h("span", { class: "muted" }, p.last_used_at ? ago(p.last_used_at) : "never"), h("div", { class: "cell-sub" }, `edited ${ago(p.updated_at)}`)) },
    { label: "", cell: (p) => h("td", { class: "actions nowrap" },
      iconBtn("sliders", "Open in builder", () => openCommand(p.launch_command, { name: p.name, base_model: p.base_model, source: p.source || "profile", profileId: p.profile_id })),
      iconBtn("play", "Launch", () => launch(p.launch_command, p.base_model, p.name, p.profile_id)),
      iconBtn("trash", "Delete", async () => {
        const ody = p.source === "odysseus";
        if (!(await confirmBox(ody ? `Delete profile “${p.name}”? It came from Odysseus: it is deleted there too, and kept out of later pulls.`
          : `Delete profile “${p.name}”?`))) return;
        try {
          const r = await api("DELETE", `/api/profiles/${encodeURIComponent(p.profile_id)}`);
          toast(r.odysseus ? `Deleted. ${r.odysseus.odysseus}.` : "Deleted.", "ok");
          loadProfiles();
        } catch (e) { fail(e); }
      }, "danger")) },
  ], rows, profileSort, q || m ? "No profiles match." : h("span", {}, "No saved profiles yet. Load a prefab from ", h("b", {}, "Models"), " or start a ", h("b", {}, "New profile"), "."), {
    // grouped by the model's name (Qwen, Gemma, …), closed until opened; a search or a model filter shows every match
    group: (p) => {
      if (!q && !m && p.favorite) return { key: FAV_GROUP, label: "★ Favorites" };
      if (!q && !m && recent.has(p.profile_id)) return { key: RECENT_GROUP, label: "Recently used" };
      const f = modelFamily({ name: p.base_model || p.model_id || p.name, kind: "other" }); return { key: f, label: f };
    },
    groupOrder: (a, b) => (pinned[a.key] ?? 2) - (pinned[b.key] ?? 2) || a.label.localeCompare(b.label),
    // the pinned groups start open (a toggle closes them); the model families start closed
    collapsed: q || m ? ALL_OPEN : { has: (k) => (k in pinned ? !PG.collapsed.has(k) : PG.collapsed.has(k)) },
    onToggle: (k) => { PG.toggle(k); renderProfiles(); },
  });
}

// ── Playground ───────────────────────────────────────────────
function fillProfileSelect() {
  const lib = (S.library && S.library.models) || [];
  fill($("#gProfile"), h("option", { value: "" }, "Load a profile or a model…"),
    S.profiles.length ? h("optgroup", { label: "Profiles" }, S.profiles.map((p) => h("option", { value: p.profile_id }, p.name))) : null,
    lib.length ? h("optgroup", { label: "Models (default launch)" }, lib.map((m) => h("option", { value: `model:${m.path}` }, m.name))) : null);
}

// ── Playground → llama-bench ─────────────────────────────────
// llama.cpp's own benchmark: prompt reading (pp) and generation (tg) at the sizes asked for, at a depth of
// context already in the cache, across sweeps of settings (every field takes a comma list). It runs where the
// model runs: beside llama-server here, or in the llama.cpp container over SSH. Results go to Benchmarks.
const BN = { params: { n_prompt: "512", n_gen: "128", depth: "0", repetitions: "3" }, env: {}, source: "", server: "", run: null, servers: null, built: false,
  mode: (() => { try { return localStorage.getItem("argos.bench.mode") || "load"; } catch (e) { return "load"; } })(), running: "", runningList: [] };
// a running model is benchmarked through requests: only the test sizes apply, its settings are the ones it runs with
const BN_RUNNING_FIELDS = new Set(["n_prompt", "n_gen", "pg", "depth", "repetitions"]);
const BN_FIELDS = [
  ["model", "Model file (-m)", "/app/models/…/model.gguf", "wide"],
  ["n_prompt", "Prompt sizes (-p)", "512", "comma list: 512,4096"],
  ["n_gen", "Generate (-n)", "128", ""],
  ["pg", "Prompt + generate (-pg)", "4096,128", "reading N then writing M; more pairs with ;"],
  ["depth", "Context already in (-d)", "0,16384,65536", "speed once this much is in the chat"],
  ["repetitions", "Repetitions (-r)", "3", ""],
  ["n_gpu_layers", "GPU layers (-ngl)", "99", ""],
  ["flash_attn", "Flash attention (-fa)", "1", "1, 0, or 0,1 to compare"],
  ["cache_type_k", "KV cache K (-ctk)", "f16", "f16,q8_0,turbo3 to compare"],
  ["cache_type_v", "KV cache V (-ctv)", "f16", ""],
  ["split_mode", "Split (-sm)", "layer", "none, layer, row"],
  ["tensor_split", "Tensor split (-ts)", "1/1", ""],
  ["batch_size", "Batch (-b)", "2048", ""],
  ["ubatch_size", "Micro-batch (-ub)", "512", "256,512,1024 to find the best"],
  ["threads", "Threads (-t)", "", ""],
  ["mmap", "mmap (-mmp)", "", "0 or 1"],
  ["gpus", "GPUs (HIP/CUDA_VISIBLE_DEVICES)", "0,1", "which cards it may use"],
  ["extra", "Extra arguments", "", "anything else llama-bench takes", "wide"],
];
const bnGpuVar = () => Object.keys(BN.env).find((k) => /VISIBLE_DEVICES$/.test(k)) || "HIP_VISIBLE_DEVICES";
function bnBody() {
  const params = { ...BN.params, env: { ...BN.env } };
  const gpus = (BN.params.gpus || "").trim();
  delete params.gpus;
  for (const k of Object.keys(params.env)) if (/VISIBLE_DEVICES$/.test(k)) delete params.env[k];
  if (gpus) params.env[bnGpuVar()] = gpus;
  const power = bnPower();
  if (BN.mode === "running") return { running: BN.running, params, power };
  return { profile_id: BN.source && BN.source !== "custom" ? BN.source : "", params, server_id: BN.server, unload_first: $("#bnUnload").checked, power };
}
function bnPower() {
  // the GPUs' power while the benchmark runs: null = as they are, "profile" = its Profiles -> Power setting, or a cap
  const v = $("#bnPower") ? $("#bnPower").value : "";
  if (!v) return null;
  if (v === "profile") return "profile";
  if (v === "stock") return { cap_w: null };
  if (v === "custom") return $("#bnPowerW").value ? { cap_w: Number($("#bnPowerW").value) } : null;
  return { cap_w: Number(v) };
}
const bnPreview = debounce(async () => {
  if (BN.mode === "running") {
    const m = BN.runningList.find((x) => x.id === BN.running);
    $("#bnCmd").textContent = m ? `Requests to ${m.label} (${m.where}), with the settings it is running with. Nothing is unloaded or restarted. `
      + "Each test reads exactly that many tokens or writes that many; a depth is read into its cache first, so a test times only its own part."
      : "No model is running. Load one (Schedule, or the Server tab), then pick it here.";
    return;
  }
  try {
    const r = await api("POST", "/api/bench/preview", bnBody());
    const env = Object.entries(r.env || {}).filter(([k]) => !/_SSH_/.test(k)).map(([k, v]) => `${k}=${v}`).join(" ");
    $("#bnCmd").textContent = (env ? env + " " : "") + r.argv.join(" ");
  } catch (e) { $("#bnCmd").textContent = e.message; }
}, 300);
async function bnFrom(source) {
  BN.source = source;
  if (!source || source === "custom") { renderBenchForm(); bnPreview(); return; }
  try {
    const r = await api("GET", `/api/bench/defaults?profile_id=${encodeURIComponent(source)}`);
    // the profile's settings; the test sizes stay as they were
    const keep = Object.fromEntries(["n_prompt", "n_gen", "pg", "depth", "repetitions", "extra"].map((k) => [k, BN.params[k]]));
    BN.env = r.params.env || {};
    BN.params = { ...Object.fromEntries(Object.entries(r.params).filter(([k]) => k !== "env")), ...keep };
    const v = Object.entries(BN.env).find(([k]) => /VISIBLE_DEVICES$/.test(k));
    BN.params.gpus = v ? v[1] : "";
  } catch (e) { fail(e); }
  renderBenchForm();
  bnPreview();
}
function renderBenchForm() {
  const mode = h("select", { "aria-label": "What to benchmark" },
    h("option", { value: "load" }, "Load its own copy (llama-bench)"), h("option", { value: "running" }, "A model that is running (no restart)"));
  mode.value = BN.mode;
  mode.onchange = async () => {
    BN.mode = mode.value;
    try { localStorage.setItem("argos.bench.mode", BN.mode); } catch (e) { /* private window */ }
    if (BN.mode === "running") await bnLoadRunning();
    renderBenchForm(); bnPreview();
  };
  $("#bnUnload").closest("label").hidden = BN.mode === "running";
  if (BN.mode === "running") {
    const pick = h("select", { "aria-label": "Running model" }, BN.runningList.length
      ? BN.runningList.map((m) => h("option", { value: m.id }, `${m.label} · ${m.where}`)) : h("option", { value: "" }, "nothing is running"));
    pick.value = BN.running;
    pick.onchange = () => { BN.running = pick.value; bnPreview(); };
    fill($("#bnFields"),
      h("label", { class: "field" }, h("span", {}, "Benchmark"), mode),
      h("label", { class: "field" }, h("span", {}, "Running model"), h("div", { class: "row", style: "gap:6px" }, pick,
        btn("", async () => { await bnLoadRunning(); renderBenchForm(); bnPreview(); }, "sm ghost", "refresh"))),
      BN_FIELDS.filter(([k]) => BN_RUNNING_FIELDS.has(k)).map(bnField));
    return;
  }
  const src = h("select", { "aria-label": "Start from" }, h("option", { value: "custom" }, "A model file (type it below)"),
    h("optgroup", { label: "Profiles: their settings" }, (S.profiles || []).map((p) => h("option", { value: p.profile_id }, p.name))));
  src.value = BN.source || "custom";
  src.onchange = () => bnFrom(src.value);
  const srv = h("select", { "aria-label": "Run on" }, h("option", { value: "" }, "Where profiles run"), h("option", { value: "local" }, "This container"),
    (BN.servers || []).filter((x) => !(x.kind === "local" && x.name === "Local")).map((x) => h("option", { value: String(x.id) }, x.name)));
  srv.value = BN.server;
  srv.onchange = () => { BN.server = srv.value; bnPreview(); };
  fill($("#bnFields"),
    h("label", { class: "field" }, h("span", {}, "Benchmark"), mode),
    h("label", { class: "field" }, h("span", {}, "Start from"), src),
    h("label", { class: "field" }, h("span", {}, "Run on"), srv),
    BN_FIELDS.map(bnField));
}
function bnField([k, label, ph, hint, wide]) {
  const input = h("input", { type: "text", value: BN.params[k] ?? "", placeholder: ph, spellcheck: "false" });
  input.addEventListener("input", () => { BN.params[k] = input.value; bnPreview(); });
  return h("label", { class: `field${wide === "wide" || hint === "wide" ? " wide" : ""}` }, h("span", {}, label), input,
    hint && hint !== "wide" ? h("span", { class: "muted mono-sm" }, hint) : null);
}
async function bnLoadRunning() {
  try { BN.runningList = (await api("GET", "/api/bench/running")).running; } catch (e) { BN.runningList = []; }
  if (!BN.runningList.some((m) => m.id === BN.running)) BN.running = (BN.runningList[0] || {}).id || "";
}
async function loadBenchTab() {
  if (!BN.built) {
    BN.built = true;
    try { BN.servers = (await api("GET", "/api/servers")).servers; } catch (e) { BN.servers = []; }
    if (!S.profiles || !S.profiles.length) await loadProfiles();
    if (BN.mode === "running") await bnLoadRunning();
    renderBenchForm();
    bnPreview();
    $("#bnRun").onclick = async () => {
      try {
        const r = await api("POST", "/api/bench", bnBody());
        BN.run = r.bench;
        toast(BN.mode === "running" ? "Benchmark started on the running model." : "llama-bench started.", "ok");
      } catch (e) { fail(e); }
      renderBench();
      loadBenchRuns();
    };
    $("#bnPower").onchange = () => { $("#bnPowerW").hidden = $("#bnPower").value !== "custom"; };
    $("#bnStop").onclick = async () => {
      if (!BN.run) return;
      try { await api("POST", `/api/bench/${BN.run.bench_id}/stop`); toast("Stopping llama-bench.", "ok"); } catch (e) { fail(e); }
      pollBench();
    };
  }
  await loadBenchRuns();
  if (!BN.run) {
    const runs = BN.runs || [];
    if (runs.length) { await showBenchRun(runs[0].bench_id); return; }
  }
  renderBench();
}
async function loadBenchRuns() {
  try { BN.runs = (await api("GET", "/api/bench")).benches; } catch (e) { BN.runs = []; }
  fill($("#bnRuns"), BN.runs.length ? h("div", { class: "ody-list" }, BN.runs.map((r) => h("div", {
    class: `launch${BN.run && BN.run.bench_id === r.bench_id ? " sel" : ""}`, onclick: () => showBenchRun(r.bench_id) },
    h("span", { class: `dot ${r.running ? "warn" : r.exit_code ? "bad" : "on"}` }),
    h("div", { class: "who" }, h("div", { class: "t" }, r.meta.profile_name || (r.meta.params || {}).model?.split("/").pop() || r.bench_id),
      h("div", { class: "s" }, `${ago(r.started_at)} · ${r.results.length} result(s) · ${r.running ? "running" : r.stopped ? "stopped" : r.exit_code ? `failed (${r.exit_code})` : "done"}`)))))
    : h("div", { class: "empty" }, "No runs yet."));
}
async function showBenchRun(id) {
  try { BN.run = (await api("GET", `/api/bench/${encodeURIComponent(id)}`)).bench; } catch (e) { fail(e); }
  renderBench();
  loadBenchRuns();
}
async function pollBench() {
  if (!BN.run) return;
  const was = BN.run.running;
  try { BN.run = (await api("GET", `/api/bench/${BN.run.bench_id}`)).bench; } catch (e) { return; }
  renderBench();
  if (was && !BN.run.running) { loadBenchRuns(); toast(`llama-bench ${BN.run.stopped ? "stopped" : "finished"}: ${BN.run.results.length} result(s) saved to Benchmarks.`, BN.run.results.length ? "ok" : "err"); }
}
setInterval(() => {
  const onTab = S.view === "playground" && $(".tabs[data-tabs=playground] button.on")?.dataset.pane === "bench";
  if (onTab && BN.run && BN.run.running) pollBench();
}, 1500);

// ── Playground -> Checklists: graded prompt checklists (YAML or Inspect AI tasks) ──────────────
const CK = { built: false, list: [], inspect: false, models: [], running: [], sel: "", run: null, runs: [], info: null, onlySel: false,
  form: { target: "", judge: "self", temperature: "", top_p: "", max_tokens: "", repeats: "1", task: "", limit: "", runCode: lsGet("argos.ck.runCode") === "1" } };
function ckPane() { return S.view === "playground" && $(".tabs[data-tabs=playground] button.on")?.dataset.pane === "checklists"; }
const ckPill = (passed) => h("span", { class: `pill ${passed === true ? "ok" : passed === false ? "bad" : "warn"}` }, passed === true ? "pass" : passed === false ? "fail" : "not graded");
const ckScorePill = (s) => h("span", { class: `pill ${s.percent >= 80 ? "ok" : s.percent >= 50 ? "warn" : "bad"}` }, `${s.passed}/${s.total} · ${num(s.percent, 0)}%`);
function ckDownload(path) { const a = h("a", { href: path, download: "" }); document.body.append(a); a.click(); a.remove(); }
async function loadChecklistsTab() {
  if (!CK.built) {
    CK.built = true;
    $("#ckImport").onclick = () => $("#ckFile").click();
    $("#ckFile").onchange = async () => {
      const f = $("#ckFile").files[0];
      $("#ckFile").value = "";
      if (f) await ckImport(f.name, await f.text());
    };
    $("#ckPaste").onclick = ckPasteBox;
    $("#ckRun").onclick = ckStart;
    $("#ckStop").onclick = async () => {
      if (!CK.run) return;
      try { await api("POST", `/api/checklists/runs/${CK.run.run_id}/stop`); toast("Stopping after the answer in progress.", "ok"); } catch (e) { fail(e); }
    };
    $("#ckAskBtn").onclick = () => ckAsk($("#ckAnswer"), CK.run, "", $("#ckAskQ").value.trim());
    $("#ckAskQ").addEventListener("keydown", (e) => { if (e.key === "Enter") $("#ckAskBtn").click(); });
    $("#ckOnlySel").onchange = () => { CK.onlySel = $("#ckOnlySel").checked; renderCkRuns(); };
  }
  try {
    const r = await api("GET", "/api/checklists");
    CK.list = r.checklists; CK.inspect = r.inspect;
    if (!CK.sel || !CK.list.some((c) => c.id === CK.sel)) CK.sel = (CK.list.find((c) => !c.error) || {}).id || "";
    const t = await api("GET", "/api/checklists/targets");
    CK.models = t.models; CK.running = t.running;
    if (!CK.form.target && CK.models.length) CK.form.target = `m:${CK.models[0]}`;
  } catch (e) { fail(e); }
  renderCkList(); renderCkForm(); ckLoadInfo();
  await loadCkRuns();
  if (!CK.run && CK.runs.length) await showCkRun(CK.runs[0].run_id);
  else renderCkRun();
}
function renderCkList() {
  fill($("#ckList"), CK.list.length ? h("div", { class: "ody-list" }, CK.list.map((c) => h("div", {
    class: `launch${CK.sel === c.id ? " sel" : ""}`, role: "button", tabindex: "0", "aria-pressed": CK.sel === c.id ? "true" : "false",
    onclick: () => { CK.sel = c.id; CK.form.task = ""; renderCkList(); renderCkForm(); renderCkRuns(); },
    onkeydown: (e) => { if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); e.currentTarget.click(); } } },
    h("span", { class: `pill ${c.error ? "bad" : c.kind === "inspect" ? "accent" : "ok"}` }, c.error ? "broken" : c.kind === "inspect" ? "Inspect" : "YAML"),
    h("div", { class: "who" }, h("div", { class: "t" }, c.name, c.builtin ? h("span", { class: "chip", style: "margin-left:6px" }, "built-in") : null),
      h("div", { class: "s" }, c.error || [c.kind === "inspect" ? `${c.tasks.length} task(s): ${c.tasks.join(", ")}` : `${c.items} item(s)`, c.description].filter(Boolean).join(" · "))),
    h("div", { class: "row end nowrap" },
      iconBtn("eye", "View the file", (e) => { e.stopPropagation(); ckSource(c); }, "ghost sm"),
      iconBtn("download", `Export ${c.file}`, (e) => { e.stopPropagation(); ckDownload(`/api/checklists/${encodeURIComponent(c.id)}/download`); }, "ghost sm"),
      c.builtin ? null : iconBtn("trash", "Delete this checklist", async (e) => {
        e.stopPropagation();
        if (!(await confirmBox(`Delete the checklist ${c.name}? Its earlier tests stay.`))) return;
        try { await api("DELETE", `/api/checklists/${encodeURIComponent(c.id)}`); toast("Deleted.", "ok"); loadChecklistsTab(); } catch (er) { fail(er); }
      }, "ghost sm")))))
    : h("div", { class: "empty" }, "No checklists. Import a YAML or Inspect .py file."));
}
async function ckSource(c) {
  try {
    const r = await api("GET", `/api/checklists/${encodeURIComponent(c.id)}/source`);
    modal(`${c.name} (${c.file})`, h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;max-height:60vh;overflow:auto" }, r.source),
      [{ label: "Copy", run: () => copyText(r.source) }, { label: "Export", run: () => ckDownload(`/api/checklists/${encodeURIComponent(c.id)}/download`) },
        { label: "Close", run: (cl) => cl() }]);
  } catch (e) { fail(e); }
}
async function ckImport(filename, text, replace = false) {
  try {
    const r = await api("POST", "/api/checklists", { filename, text, replace });
    toast(`Imported ${r.checklist.name}.`, "ok");
    CK.sel = r.checklist.id;
    await loadChecklistsTab();
    return true;
  } catch (e) {
    if (/already a checklist/.test(e.message) && !replace && (await confirmBox(`${e.message}. Replace it?`, "Replace"))) return ckImport(filename, text, true);
    fail(e);
    return false;
  }
}
function ckPasteBox() {
  const name = h("input", { type: "text", placeholder: "File name, e.g. my-checks.yaml or my_task.py", "aria-label": "File name" });
  const ta = h("textarea", { rows: 16, spellcheck: "false", "aria-label": "Checklist text",
    placeholder: "name: My checks\nitems:\n  - id: math\n    prompt: What is 17*23? Just the number.\n    checks: [{contains: \"391\"}]\n  - id: tone\n    prompt: Explain DNS to a kid.\n    rubric: Simple words, correct, under 80 words." });
  modal("Paste a checklist", h("div", { class: "stack" }, name, ta,
    h("p", { class: "hint", style: "margin:0" }, "YAML: items with a prompt and checks (contains, not_contains, contains_any, contains_all, equals, regex, not_regex, max_words, min_words, max_chars, json, tool_call, no_loops) and/or a rubric a judge model grades. Python: an Inspect AI task file. A .py file runs as code inside Argos, so only import ones you trust.")),
  [{ label: "Cancel", run: (c) => c() }, { label: "Import", cls: "primary", run: async (c) => { if (await ckImport(name.value.trim(), ta.value)) c(); } }]);
}
const CK_TEMP_INTRO = "Temperature is how much randomness goes into picking each next word. At 0 the model always takes its likeliest word, so the same prompt gets the same answer; higher, it more often takes less likely words.";
function ckTempMeans(t) {
  if (t <= 0.15) return "Now: as steady as it gets. Best for facts, maths, JSON and tool calls. Long writing can get stuck repeating itself, because nothing pushes it off a loop.";
  if (t <= 0.5) return "Now: focused. Small variation between runs; a good default for assistants, code and following instructions.";
  if (t <= 0.9) return "Now: balanced. More varied wording, good for chat and writing; small slips in facts and formats start to show. Many models' own recommended setting is around here.";
  if (t <= 1.2) return "Now: creative. Wording changes a lot between runs; more made-up details, broken formats and missed instructions. Run with Repeats to see how often.";
  return "Now: wild. Expect wrong facts, odd words and answers that drift off topic. Useful only to find where a model or quant falls apart.";
}
const CK_JUDGE_HINT = {
  self: "the model being tested grades its own answers. Nothing else has to fit in VRAM, but it tends to pass its own mistakes",
  later: "nothing grades the rubric items now, so the tested model can have all the VRAM. Press Grade on the test afterwards and pick any judge",
  assistant: "the Assistant's model grades. Fairer than self-grading; it loads next to the tested model",
};
function ckJudgeOptions(sel, all = true) {
  return [h("option", { value: "self", selected: sel === "self" }, "the model being tested (default)"),
    all ? h("option", { value: "later", selected: sel === "later" }, "grade later (keep the VRAM for the test)") : null,
    all ? h("option", { value: "assistant", selected: sel === "assistant" }, "the Assistant's model") : null,
    CK.models.length ? h("optgroup", { label: "Another model" }, CK.models.map((m) => h("option", { value: m, selected: sel === m }, m))) : null];
}
function ckTopPMeans(v) {
  if (v >= 0.995) return "Now: 1, off. Every word can be picked; temperature alone decides how adventurous it is.";
  if (v >= 0.85) return "Now: trims the rarest words only. A common setting: answers keep their variety, but high temperatures stop producing odd words.";
  if (v >= 0.5) return "Now: only fairly likely words. Plainer, more predictable wording; can repeat itself more.";
  return "Now: very narrow, close to always picking the single likeliest word. Steady, but can get stuck in loops.";
}
function ckTopP(F, cl) {
  const own = cl && cl.settings && cl.settings.top_p != null ? cl.settings.top_p : null;
  const show = h("span", { class: "mono-sm", style: "min-width:9ch;text-align:right", "aria-live": "polite" });
  const slide = h("input", { type: "range", min: 0.05, max: 1, step: 0.05, value: F.top_p === "" ? (own ?? 0.95) : F.top_p, style: "flex:1", "aria-label": "top_p" });
  const useOwn = h("input", { type: "checkbox", checked: F.top_p === "" });
  const what = h("p", { class: "hint", style: "margin:4px 0 0", "aria-live": "polite" });
  const sync = () => {
    slide.disabled = useOwn.checked; F.top_p = useOwn.checked ? "" : slide.value;
    show.textContent = useOwn.checked ? (own != null ? `${own}` : "off") : Number(slide.value).toFixed(2);
    what.textContent = "top_p (0.05 to 1) cuts the unlikely end off the list of words the model can pick next: 0.9 keeps only the words that make up the top 90% of the chances. "
      + "It is like a creativity slider, but where temperature makes unlikely words more or less likely, top_p removes them. Change one of the two, usually temperature. "
      + (useOwn.checked ? (own != null ? `Now: the checklist's ${own}.` : "Now: the checklist sets none, so it is off (1).") : ckTopPMeans(Number(slide.value)));
  };
  slide.addEventListener("input", sync); useOwn.addEventListener("change", sync); sync();
  return h("div", { class: "wide" }, h("label", { class: "field" }, h("span", {}, "top_p"),
    h("div", { class: "row nowrap", style: "gap:10px;align-items:center" }, slide, show,
      h("label", { class: "check", style: "white-space:nowrap" }, useOwn, "use the checklist's")), what));
}
function ckGradeBox(run, after) {
  const pick = h("select", { "aria-label": "Judge to grade with" },
    h("option", { value: "assistant", selected: true }, "the Assistant's model"),
    h("option", { value: "self" }, "the model that was tested"),
    CK.models.length ? h("optgroup", { label: "Another model" }, CK.models.map((m) => h("option", { value: m }, m))) : null);
  const out = h("div");
  modal("Grade the rubric items", h("div", { class: "stack" },
    h("p", { class: "hint", style: "margin:0" }, "The judge reads each rubric item's prompt and the answer that was saved, and passes or fails it with a reason. Unload the tested model first if the judge needs its VRAM. Items graded before are graded again."),
    h("label", { class: "field" }, h("span", {}, "Judge"), pick), out),
  [{ label: "Cancel", run: (c) => c() }, { label: "Grade", cls: "primary", icon: "check", run: async (c) => {
    fill(out, h("p", { class: "hint" }, "Grading… (the judge may need to load first)"));
    try {
      const r = (await api("POST", `/api/checklists/runs/${run.run_id}/grade`, { judge: pick.value }, 900000)).run;
      toast(`Graded: ${r.score.passed} of ${r.score.total} passed.`, "ok");
      c(); after && after(r);
    } catch (e) { fill(out, h("p", { class: "hint", style: "color:var(--danger)" }, e.message)); }
  } }]);
}
async function ckLoadInfo() {
  const t = CK.form.target;
  if (!t) { CK.info = null; renderCkInfo(); return; }
  const qs = t.startsWith("r:") ? `running=${encodeURIComponent(t.slice(2))}` : `model=${encodeURIComponent(t.slice(2))}`;
  CK.info = { loading: true };
  renderCkInfo();
  try { CK.info = await api("GET", `/api/checklists/model-info?${qs}`); } catch (e) { CK.info = { error: e.message }; }
  if (CK.form.target === t) renderCkInfo();
}
function renderCkInfo() {
  const el = $("#ckInfo");
  if (!el) return;
  const I = CK.info;
  if (!I) return fill(el);
  if (I.loading) return fill(el, h("p", { class: "hint", style: "margin:0" }, "Reading what Argos knows about this model…"));
  if (I.error) return fill(el, h("p", { class: "hint", style: "margin:0" }, I.error));
  fill(el, I.facts.length ? h("div", { class: "stats tight" }, I.facts.map((f) => h("div", { class: "stat", title: f.value },
      h("div", { class: "k" }, f.label), h("div", { class: "v text" }, f.value))))
    : h("p", { class: "hint", style: "margin:0" }, "Nothing recorded for this model yet: Inventory fills in once it has been loaded."),
  I.profile_name ? h("p", { class: "hint", style: "margin:6px 0 0" }, `profile ${I.profile_name}`) : null,
  I.command ? h("details", { style: "margin-top:6px" }, h("summary", { class: "muted mono-sm" }, "Launch command"), h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap" }, I.command)) : null);
}
function renderCkForm() {
  const cl = CK.list.find((c) => c.id === CK.sel), F = CK.form;
  const field = (label, el, hint) => h("label", { class: "field" }, h("span", {}, label), el, hint ? h("span", { class: "muted mono-sm" }, hint) : null);
  const input = (key, attrs = {}) => {
    const el = h("input", { type: "text", value: F[key], ...attrs });
    el.addEventListener("input", () => { F[key] = el.value.trim(); });
    return el;
  };
  const target = h("select", { "aria-label": "Model to test" },
    h("optgroup", { label: "Models the engine serves (loaded if needed)" }, CK.models.map((m) => h("option", { value: `m:${m}`, selected: F.target === `m:${m}` }, m))),
    CK.running.length ? h("optgroup", { label: "Running now" }, CK.running.map((r) => h("option", { value: `r:${r.id}`, selected: F.target === `r:${r.id}` }, `${r.label} (${r.where})`))) : null);
  target.addEventListener("change", () => { F.target = target.value; ckLoadInfo(); });
  if (!F.target && target.value) F.target = target.value;
  const isPy = cl && cl.kind === "inspect";
  if (isPy && (F.judge === "later" || F.judge === "assistant")) F.judge = "self";
  const judge = h("select", { "aria-label": "Judge model for rubrics" }, ckJudgeOptions(F.judge, !isPy));
  const judgeHint = h("span", { class: "muted mono-sm" });
  const judgeSync = () => {
    F.judge = judge.value;
    judgeHint.textContent = !isPy && cl && !cl.rubrics ? "this checklist has no rubric items: every check is exact, no judge needed"
      : CK_JUDGE_HINT[F.judge] || "another model grades: fairer than the model grading itself, but both must fit in VRAM at once";
  };
  judge.addEventListener("change", judgeSync); judgeSync();
  // temperature: a slider, or the checklist's own (empty)
  const tShow = h("span", { class: "mono-sm", style: "min-width:9ch;text-align:right", "aria-live": "polite" });
  const tSlide = h("input", { type: "range", min: 0, max: 2, step: 0.05, value: F.temperature === "" ? 0.7 : F.temperature, style: "flex:1", "aria-label": "Temperature" });
  const tOwn = h("input", { type: "checkbox", checked: F.temperature === "" });
  const tWhat = h("p", { class: "hint", style: "margin:4px 0 0", "aria-live": "polite" });
  const tSync = () => {
    tSlide.disabled = tOwn.checked; F.temperature = tOwn.checked ? "" : tSlide.value;
    tShow.textContent = tOwn.checked ? (cl && cl.settings && cl.settings.temperature != null ? `${cl.settings.temperature}` : "checklist's") : Number(tSlide.value).toFixed(2);
    tWhat.textContent = tOwn.checked ? `${CK_TEMP_INTRO} Now: the checklist's own setting${cl && cl.settings && cl.settings.temperature != null ? `, ${cl.settings.temperature}. ${ckTempMeans(Number(cl.settings.temperature))}` : "."}` : `${CK_TEMP_INTRO} ${ckTempMeans(Number(tSlide.value))}`;
  };
  tSlide.addEventListener("input", tSync); tOwn.addEventListener("change", tSync); tSync();
  const kids = [
    h("div", { class: "wide" }, field("Checklist", h("div", { class: "mono-sm" }, cl ? `${cl.name} (${cl.kind === "inspect" ? "Inspect" : "YAML"})` : "pick one above"))),
    h("div", { class: "span2" }, field("Model", target, CK.models.length || CK.running.length ? "" : "the engine lists no models")),
    h("label", { class: "field" }, h("span", {}, isPy ? "Grader (model-graded scorers)" : "Judge (for rubrics)"), judge, judgeHint),
    h("div", { id: "ckInfo", class: "wide" }),
    h("div", { class: "wide" }, h("label", { class: "field" }, h("span", {}, "Temperature"),
      h("div", { class: "row nowrap", style: "gap:10px;align-items:center" }, tSlide, tShow,
        h("label", { class: "check", style: "white-space:nowrap" }, tOwn, "use the checklist's")), tWhat)),
    ckTopP(F, cl),
    field("Max tokens", input("max_tokens", { inputmode: "numeric", placeholder: cl && cl.settings && cl.settings.max_tokens ? `checklist's: ${cl.settings.max_tokens}` : "checklist's" }),
      "the longest one answer may be, thinking included. It stops a model that loops or rambles forever. Thinking models need 4000 or more, or they are cut off before they answer. Empty = the checklist's"),
    field("Repeats", input("repeats", { inputmode: "numeric" }), "asks each item this many times: above 0 temperature answers differ, so 3 shows how steady it is"),
  ];
  const rc = h("input", { type: "checkbox", checked: F.runCode });
  rc.addEventListener("change", () => { F.runCode = rc.checked; lsSet("argos.ck.runCode", rc.checked ? "1" : "0"); });
  kids.push(h("div", { class: "wide" }, h("label", { class: "check" }, rc, "Run the files the model writes"),
    h("p", { class: "hint", style: "margin:2px 0 0" }, "For items with a file to run: the code is saved in an empty folder inside the Argos container and run with the checklist's command, with no Argos secrets, a 20 s limit, 1 GiB of memory and no network where the container allows it. Off: those checks show not run.")));
  if (cl && cl.kind === "inspect") {
    const task = h("select", { "aria-label": "Inspect task" }, h("option", { value: "" }, "every task"), cl.tasks.map((t) => h("option", { value: t, selected: F.task === t }, t)));
    task.addEventListener("change", () => { F.task = task.value; });
    kids.push(field("Task", task), field("Limit samples", input("limit", { inputmode: "numeric", placeholder: "all" })));
    if (!CK.inspect) kids.push(h("p", { class: "hint wide", style: "margin:0;color:var(--warn)" }, "Inspect AI is not installed in this container, so .py tasks cannot run. The Argos image has it unless it was built with ARGOS_INSPECT=0."));
  }
  fill($("#ckForm"), h("div", { class: "fields" }, kids));
  renderCkInfo();
}
async function ckStart() {
  const F = CK.form;
  if (!CK.sel) return toast("Pick a checklist first.", "err");
  if (!F.target) return toast("Pick a model to test.", "err");
  const body = { checklist_id: CK.sel, judge: F.judge, temperature: F.temperature, top_p: F.top_p, max_tokens: F.max_tokens,
    repeats: F.repeats || 1, task: F.task, limit: F.limit, run_code: F.runCode };
  if (F.target.startsWith("r:")) body.running = F.target.slice(2); else body.model = F.target.slice(2);
  try {
    CK.run = (await api("POST", "/api/checklists/run", body)).run;
    fill($("#ckAnswer"));
    toast("Checklist started.", "ok");
  } catch (e) { fail(e); }
  renderCkRun(); loadCkRuns();
}
async function loadCkRuns() {
  try { CK.runs = (await api("GET", "/api/checklists/runs")).runs; } catch (e) { CK.runs = []; }
  renderCkRuns();
}
function renderCkRuns() {
  const shown = CK.onlySel ? CK.runs.filter((r) => r.checklist.id === CK.sel) : CK.runs;
  renderTable($("#ckRuns"), [
    { key: "started_at", label: "When", cell: (r) => h("span", { title: new Date(r.started_at * 1000).toLocaleString() }, ago(r.started_at)) },
    { label: "Checklist", cell: (r) => r.checklist.name },
    { label: "Model", cell: (r) => h("span", { title: r.target.command || "" }, r.target.label || r.target.model, r.target.profile_name ? h("span", { class: "muted" }, ` · ${r.target.profile_name}`) : null) },
    { label: "Temp", num: true, cell: (r) => (r.sampling.temperature ?? DASH) },
    { key: "score", label: "Score", num: true, sort: (r) => r.score.percent ?? -1,
      cell: (r) => r.running ? h("span", { class: "pill warn" }, "running") : r.state === "failed" ? h("span", { class: "pill bad", title: r.error }, "failed")
        : r.score.total ? ckScorePill(r.score) : DASH },
    { label: "", cell: (r) => h("td", {}, h("div", { class: "row end nowrap" },
      btn("Details", () => ckDetail(r.run_id), "sm ghost", "eye"),
      r.running ? null : iconBtn("trash", "Delete this test", async () => {
        try { await api("DELETE", `/api/checklists/runs/${r.run_id}`); if (CK.run && CK.run.run_id === r.run_id) CK.run = null; loadCkRuns(); renderCkRun(); } catch (e) { fail(e); }
      }, "ghost sm"))) },
  ], shown, { key: null }, CK.onlySel ? "No tests of this checklist yet." : "No tests yet.", { onRow: (r) => showCkRun(r.run_id), rowClass: (r) => (CK.run && CK.run.run_id === r.run_id ? "sel" : "") });
}
async function showCkRun(id) {
  try { CK.run = (await api("GET", `/api/checklists/runs/${encodeURIComponent(id)}`)).run; } catch (e) { fail(e); }
  fill($("#ckAnswer"));
  renderCkRun(); renderCkRuns();
}
function ckSetup(r) {
  return [r.target.profile_name ? `profile: ${r.target.profile_name}` : "",
    `launch: ${r.target.command || "unknown (not started by Argos's engine)"}`,
    `sampling: ${JSON.stringify(r.sampling)}`, `judge: ${r.judge} · repeats: ${r.repeats}`,
    `started ${new Date(r.started_at * 1000).toLocaleString()}${r.ended_at ? `, took ${num(r.ended_at - r.started_at, 0)} s` : ""}`].filter(Boolean).join("\n");
}
// one answer in full: prompt, thinking, answer, tool calls, every check, and asking the Assistant about it
function ckItemBody(it, r) {
  const answer = h("div");
  return h("div", { class: "ck-detail", style: "gap:6px;margin:6px 0 10px" },
    it.about ? h("p", { class: "hint", style: "margin:0" }, it.about) : null,
    h("div", { class: "muted mono-sm" }, "Prompt"), h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;max-height:160px;overflow:auto" }, it.prompt || ""),
    it.thinking ? h("details", {}, h("summary", { class: "muted mono-sm" }, `Thinking (${num(it.thinking_words, 0)} words)`),
      h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;max-height:300px;overflow:auto" }, it.thinking))
      : it.thinking_words ? h("div", { class: "muted mono-sm" }, `Thought ${num(it.thinking_words, 0)} words (not kept in tests run before thinking was saved)`) : null,
    h("div", { class: "muted mono-sm" }, "Answer" + (it.finish_reason ? ` (finish: ${it.finish_reason})` : "")),
    h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;max-height:240px;overflow:auto" }, it.answer || "(empty)"),
    (it.tool_calls || []).length ? h("pre", { class: "pre mono-sm" }, JSON.stringify(it.tool_calls, null, 1)) : null,
    it.file ? ckFileBody(it.file) : null,
    h("ul", { style: "margin:0;padding-left:18px" }, (it.checks || []).map((c) => h("li", {}, h("b", {}, c.passed === true ? "pass " : c.passed === false ? "FAIL " : "not graded "), `${c.check}: ${c.why}`))),
    h("div", { class: "muted mono-sm" }, [it.seconds != null ? `${num(it.seconds, 1)} s` : "", it.prompt_tokens ? `${it.prompt_tokens} tokens in` : "",
      it.completion_tokens ? `${it.completion_tokens} out` : "", it.tps ? `${num(it.tps, 1)} t/s` : ""].filter(Boolean).join(" · ")),
    r.running ? null : h("div", {}, btn("Ask the assistant about this answer", () => ckAsk(answer, r, it.id), "sm", "message"), answer));
}
// a file the model wrote: its code with line numbers, the diff against what was expected, the run and its output
function ckCode(code) {
  const lines = String(code || "").replace(/\n$/, "").split("\n");
  return h("div", { class: "ck-code" }, lines.map((ln, i) => h("div", { class: "ck-line" }, h("span", { class: "n" }, i + 1), h("span", { class: "t" }, ln || " "))));
}
function ckDiff(d, left, right) {
  const OPS = { same: "", changed: "differs", missing: "missing", extra: "extra" };
  const rows = d.rows.length > 400 ? d.rows.filter((r, i) => r.op !== "same" || d.rows.slice(Math.max(0, i - 2), i + 3).some((x) => x.op !== "same")) : d.rows;
  return h("div", { class: "stack", style: "gap:4px" },
    h("div", {}, h("span", { class: `pill ${d.same ? "ok" : "bad"}` }, d.same ? "matches" : "differs"), " ", h("span", { class: "mono-sm" }, d.why),
      h("span", { class: "muted mono-sm" }, ` · ${d.expected_lines} expected line(s), ${d.got_lines} got`)),
    h("div", { class: "table-wrap", style: "max-height:360px;overflow:auto" }, h("table", { class: "ck-diff dense" },
      h("thead", {}, h("tr", {}, h("th", { class: "num" }, "#"), h("th", {}, left), h("th", { class: "num" }, "#"), h("th", {}, right), h("th", {}, ""))),
      h("tbody", {}, rows.map((r) => h("tr", { class: `op-${r.op}` },
        h("td", { class: "num muted" }, r.exp_n ?? ""), h("td", { class: "mono-sm" }, r.exp ?? ""),
        h("td", { class: "num muted" }, r.got_n ?? ""), h("td", { class: "mono-sm" }, r.got ?? ""),
        h("td", { class: "mono-sm" }, OPS[r.op])))))));
}
function ckFileBody(f) {
  const r = f.run || {};
  return h("div", { class: "ck-detail", style: "gap:6px;border:1px solid var(--line);border-radius:8px;padding:8px 10px" },
    h("div", { class: "mono-sm" }, h("b", {}, `File ${f.name}`), h("span", { class: "muted" }, ` · ${f.lines} line(s) · taken from ${f.source}`)),
    ckCode(f.code),
    f.diff ? h("div", {}, h("div", { class: "muted mono-sm", style: "margin-bottom:4px" }, "The file, line by line, against what was expected"), ckDiff(f.diff, "expected", "the model wrote")) : null,
    r.skipped ? h("p", { class: "hint", style: "margin:0" }, "Not run: tick “Run the files the model writes” on the Run form.") : null,
    r.command ? h("div", { class: "stack", style: "gap:4px" },
      h("div", { class: "mono-sm" }, h("span", { class: `pill ${r.exit_code === 0 && !r.timed_out ? "ok" : "bad"}` }, r.timed_out ? "timed out" : `exit ${r.exit_code}`),
        ` $ ${r.command}`, h("span", { class: "muted" }, ` · ${num(r.seconds, 2)} s · ${r.sandbox}`)),
      f.output_diff ? h("div", {}, h("div", { class: "muted mono-sm", style: "margin-bottom:4px" }, "What it printed, line by line, against the expected output"), ckDiff(f.output_diff, "expected output", "it printed"))
        : h("div", {}, h("div", { class: "muted mono-sm" }, "Output"), h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;max-height:200px;overflow:auto" }, r.stdout || "(nothing)")),
      r.stderr ? h("div", {}, h("div", { class: "muted mono-sm" }, "Errors (stderr)"), h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;max-height:200px;overflow:auto;color:var(--danger)" }, r.stderr)) : null) : null);
}
function renderCkRun() {
  const r = CK.run;
  $("#ckStop").disabled = !(r && r.running);
  $("#ckState").textContent = r ? (r.running ? `running: ${(r.items || []).length} answer(s) so far` : r.state) : "";
  $("#ckAskBtn").disabled = !r || r.running;
  if (!r) { fill($("#ckResult"), h("div", { class: "empty" }, "Run a checklist, or pick an earlier test.")); fill($("#ckScore")); fill($("#ckResBtns")); $("#ckLog").textContent = ""; return; }
  $("#ckResTitle").textContent = `${r.checklist.name} on ${r.target.label || r.target.model}`;
  const s = r.score;
  fill($("#ckScore"), s.total ? h("span", { class: `pill ${s.percent >= 80 ? "ok" : s.percent >= 50 ? "warn" : "bad"}` }, `${s.passed} of ${s.total} passed (${num(s.percent, 0)}%)`) : null);
  const hasRubric = (r.items || []).some((i) => i.rubric);
  fill($("#ckResBtns"), r.running ? null : [hasRubric ? btn("Grade", () => ckGradeBox(r, (g) => { CK.run = g; renderCkRun(); loadCkRuns(); }), "sm ghost", "check") : null,
    btn("Details", () => ckDetail(r.run_id), "sm ghost", "eye"),
    btn("JSON", () => ckDownload(`/api/checklists/runs/${r.run_id}/export?format=json`), "sm ghost", "download"),
    btn("CSV", () => ckDownload(`/api/checklists/runs/${r.run_id}/export?format=csv`), "sm ghost", "download")]);
  const setup = h("details", { style: "margin-bottom:10px" }, h("summary", { class: "muted mono-sm" }, "Settings this ran with"),
    h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap" }, ckSetup(r)));
  const rows = (r.items || []).map((it) => [ckPill(it.passed), h("details", {}, h("summary", { class: "mono-sm" }, it.id), ckItemBody(it, r)),
    it.passed ? DASH : h("span", {}, (it.reasons || []).join("; ") || DASH),
    it.seconds != null ? `${num(it.seconds, 1)} s` : DASH,
    it.tps ? `${num(it.tps, 1)} t/s` : it.completion_tokens ? `${it.completion_tokens} tok` : DASH]);
  fill($("#ckResult"), setup, r.error ? h("p", { class: "hint", style: "color:var(--danger)" }, r.error) : null,
    rows.length ? h("div", { class: "table-wrap" }, simpleTable(["Result", "Item", "Why it failed", "Time", "Speed"], rows))
      : h("div", { class: "empty" }, r.running ? "Waiting for the first answer… (the model may be loading)" : "No answers."));
  const log = $("#ckLog");
  log.textContent = r.log || "";
  log.scrollTop = log.scrollHeight;
}
// a whole test in a window: setup, model facts, every answer opened up, the log, export, and the Assistant
async function ckDetail(id) {
  let r;
  try { r = (await api("GET", `/api/checklists/runs/${encodeURIComponent(id)}`)).run; } catch (e) { return fail(e); }
  const s = r.score, answer = h("div"), q = h("input", { type: "text", placeholder: "Why did it fail, and what should I change? (default question)", "aria-label": "Question for the assistant", style: "flex:1" });
  const failsFirst = (r.items || []).slice().sort((a, b) => (a.passed === false ? 0 : 1) - (b.passed === false ? 0 : 1));
  modal(`${r.checklist.name} on ${r.target.label || r.target.model}`, h("div", { class: "ck-detail" },
    h("div", { class: "row", style: "gap:8px" }, s.total ? ckScorePill(s) : null, h("span", { class: "hint", style: "margin:0" }, r.state), r.error ? h("span", { class: "hint", style: "color:var(--danger);margin:0" }, r.error) : null),
    h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap" }, ckSetup(r)),
    h("div", { class: "row nowrap" }, q, btn("Ask about the whole test", () => ckAsk(answer, r, "", q.value.trim()), "sm primary", "message")), answer,
    h("h3", { style: "margin:8px 0 0" }, `Answers (${(r.items || []).length}), failures first`),
    failsFirst.map((it) => h("details", { open: it.passed === false, style: "border-top:1px solid var(--line);padding-top:6px" },
      h("summary", { class: "row nowrap", style: "gap:8px;cursor:pointer" }, ckPill(it.passed), h("b", { class: "mono-sm" }, it.id),
        it.passed ? null : h("span", { class: "muted mono-sm" }, (it.reasons || []).join("; "))), ckItemBody(it, r))),
    h("details", {}, h("summary", { class: "muted mono-sm" }, "Log"), h("pre", { class: "pre log", style: "max-height:300px" }, r.log || ""))),
  [(r.items || []).some((i) => i.rubric) ? { label: "Grade", icon: "check", run: (c) => ckGradeBox(r, (g) => { c(); if (CK.run && CK.run.run_id === g.run_id) { CK.run = g; renderCkRun(); } loadCkRuns(); ckDetail(g.run_id); }) } : null,
    { label: "Export JSON", icon: "download", run: () => ckDownload(`/api/checklists/runs/${r.run_id}/export?format=json`) },
    { label: "Export CSV", icon: "download", run: () => ckDownload(`/api/checklists/runs/${r.run_id}/export?format=csv`) },
    { label: "Close", run: (c) => c() }].filter(Boolean));
  $$(".modal").pop()?.classList.add("wide");
}
async function ckAsk(box, run, itemId = "", question = "") {
  if (!run || run.running) return;
  fill(box, h("p", { class: "hint" }, "Asking the assistant… (it gets the answers, the thinking, the launch command and the model's Inventory record; the first question can take a moment while it loads)"));
  try {
    const r = await api("POST", `/api/checklists/runs/${run.run_id}/ask`, { question, item_id: itemId }, 360000);
    fill(box, h("div", { class: "answer", style: "white-space:pre-wrap", role: "status" }, r.answer));
  } catch (e) { fill(box, h("p", { class: "hint" }, e.message, ". Set the assistant up under Assistant.")); }
}
async function pollCk() {
  const was = CK.run.running;
  try { CK.run = (await api("GET", `/api/checklists/runs/${CK.run.run_id}`)).run; } catch (e) { return; }
  renderCkRun();
  if (was && !CK.run.running) {
    loadCkRuns();
    const s = CK.run.score;
    toast(`Checklist ${CK.run.state}${s.total ? `: ${s.passed} of ${s.total} passed` : ""}.`, CK.run.state === "failed" ? "err" : "ok");
  }
}
setInterval(() => {
  if (ckPane() && CK.run && CK.run.running) pollCk();
}, 1500);
// ── Playground -> Auto-tune: give a model and what you want; Argos tries settings and saves the best ──────────
const AT = { built: false, opts: null, tunes: [], tune: null, filter: "all", previewing: 0,
  form: { family: "", models: [], base_profile: "", text: "", frames: {}, vision: false, mtp: false, gpus: "any",
    target_decode: "", min_prefill: "", max_ttft_ms: "", cache_gib: "", min_ctx: "", name: "", ngram: false, moe: false, extras: [],
    search_runs: 20, final_runs: 3, s_speed: true, s_ck: [], s_adv: false, final_same: true, f_speed: true, f_ck: [], f_adv: false,
    use_assistant: true, unload_engine: true, time_limit_min: "", save: 3 } };
try { Object.assign(AT.form, JSON.parse(lsGet("argos.autotune.form") || "{}")); } catch (e) { /* defaults */ }
function atPane() { return S.view === "playground" && $(".tabs[data-tabs=playground] button.on")?.dataset.pane === "autotune"; }
const AT_LEVEL = ["", "yes", "more"];
const atGib = (b) => (b ? `${num(b / 2 ** 30, 1)} GiB` : "");
function atSaveForm() { lsSet("argos.autotune.form", JSON.stringify(AT.form)); }

async function loadAutotuneTab() {
  if (!AT.built) {
    AT.built = true;
    $("#atStart").onclick = atStart;
    $("#atStop").onclick = async () => {
      if (!AT.tune) return;
      try { await api("POST", `/api/autotune/${AT.tune.tune_id}/stop`); toast("Stopping: the model in testing is shut down first.", "ok"); } catch (e) { fail(e); }
    };
    fill($("#atFilter"), [["all", "All"], ["ok", "Worked"], ["failed", "Failed"]].map(([v, l]) =>
      h("button", { type: "button", "aria-pressed": String(AT.filter === v), class: AT.filter === v ? "on" : "", onclick: () => { AT.filter = v; loadAutotuneTab.renderFilter(); renderAtRuns(); } }, l)));
  }
  try {
    AT.opts = await api("GET", "/api/autotune/options");
  } catch (e) { fail(e); return; }
  if (!AT.opts.models.some((g) => g.family === AT.form.family)) {
    AT.form.family = (AT.opts.models[0] || {}).family || "";
    AT.form.models = AT.form.family ? [AT.opts.models[0].quants[0].id] : [];
  }
  renderAtForm(); renderAtTests(); atPreview();
  await loadAtList();
  if (!AT.tune) {
    const cur = AT.tunes.find((t) => t.running) || AT.tunes[0];
    if (cur) await showAt(cur.tune_id);
  }
  renderAt();
}
loadAutotuneTab.renderFilter = () => $$("#atFilter button").forEach((b, i) => {
  const on = ["all", "ok", "failed"][i] === AT.filter;
  b.classList.toggle("on", on); b.setAttribute("aria-pressed", String(on));
});

function atField(label, input, info) {
  return h("label", { class: "field" }, h("span", {}, label), input, info ? h("span", { class: "hint", "data-info": "" }, info) : null);
}
function atNumber(key, placeholder, opts = {}) {
  return h("input", { type: "number", min: opts.min ?? "0", step: opts.step || "any", value: AT.form[key] ?? "", placeholder, "aria-label": opts.label || placeholder,
    oninput: (e) => { AT.form[key] = e.target.value; atSaveForm(); atPreviewSoon(); } });
}
function atToggle(key, label, disabled, why) {
  return h("label", { class: "check", title: disabled ? why : "" },
    h("input", { type: "checkbox", checked: !!AT.form[key] && !disabled, disabled, onchange: (e) => { AT.form[key] = e.target.checked; atSaveForm(); atPreviewSoon(); } }),
    ` ${label}`, disabled ? h("span", { class: "muted" }, ` (${why})`) : null);
}
function renderAtForm() {
  const f = AT.form, o = AT.opts;
  const fam = o.models.find((g) => g.family === f.family);
  const famSel = h("select", { "aria-label": "Model", onchange: (e) => {
    f.family = e.target.value;
    const g = o.models.find((x) => x.family === f.family);
    f.models = g ? [g.quants[0].id] : [];
    atSaveForm(); renderAtForm(); atPreviewSoon();
  } }, o.models.length ? o.models.map((g) => h("option", { value: g.family, selected: g.family === f.family }, `${g.family}${g.quants.length > 1 ? ` (${g.quants.length} quants)` : ""}`))
    : h("option", { value: "" }, "No models in the models folder"));
  const quants = fam ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, fam.quants.map((q) => {
    const on = f.models.includes(q.id);
    return h("button", { type: "button", class: `chip${on ? " on" : ""}`, "aria-pressed": String(on), style: "padding:5px 10px",
      title: q.name, onclick: () => {
        f.models = on ? f.models.filter((x) => x !== q.id) : [...f.models, q.id];
        if (!f.models.length) f.models = [q.id];
        atSaveForm(); renderAtForm(); atPreviewSoon();
      } }, on ? "✓ " : "", q.quant || q.name, h("span", { class: "muted" }, ` ${atGib(q.size)}`),
      q.vision ? h("span", { class: "muted" }, " · vision") : null, q.mtp ? h("span", { class: "muted" }, " · MTP") : null);
  })) : null;
  const bubbles = h("div", { class: "row", style: "gap:6px;flex-wrap:wrap", role: "group", "aria-label": "What it is for" }, o.frames.map((fr) => {
    const lv = f.frames[fr.id] || 0;
    return h("button", { type: "button", class: `chip${lv ? " on" : ""}`, "aria-pressed": String(lv > 0), style: `padding:5px 10px;${lv === 2 ? "font-weight:600" : ""}`,
      title: "Click: yes. Again: more. Again: off.", onclick: () => { f.frames = { ...f.frames, [fr.id]: (lv + 1) % 3 }; atSaveForm(); renderAtForm(); atPreviewSoon(); } },
      fr.label, lv ? h("span", { class: "muted" }, ` · ${AT_LEVEL[lv]}`) : null);
  }));
  const gpuSeg = h("div", { class: "seg", role: "group", "aria-label": "GPUs" }, [["any", "Let it try"], ["1", "One GPU"], ["2", "Two GPUs"]].map(([v, l]) =>
    h("button", { type: "button", class: f.gpus === v ? "on" : "", "aria-pressed": String(f.gpus === v), onclick: () => { f.gpus = v; atSaveForm(); renderAtForm(); atPreviewSoon(); } }, l)));
  const mtpVal = f.mtp === true ? "on" : f.mtp || "off";
  const mtpSeg = h("div", { class: "seg", role: "group", "aria-label": "MTP" }, [["off", "Off"], ["on", "On"], ["both", "Try both"]].map(([v, l]) =>
    h("button", { type: "button", class: mtpVal === v ? "on" : "", "aria-pressed": String(mtpVal === v), onclick: () => { f.mtp = v; atSaveForm(); renderAtForm(); atPreviewSoon(); } }, l)));
  const profSel = h("select", { "aria-label": "Start from a profile", onchange: (e) => { f.base_profile = e.target.value; atSaveForm(); atPreviewSoon(); } },
    h("option", { value: "" }, "Settings -> Prefab (default)"), o.profiles.map((p) => h("option", { value: p.profile_id, selected: p.profile_id === f.base_profile }, p.name)));
  const cards = o.gpus.length ? `${o.gpus.length} GPU${o.gpus.length > 1 ? "s" : ""}: ${o.gpus.map((g) => `${cardShort(g.gpu)} (${num(g.gib, 0)} GiB)`).join(", ")}` : "no GPUs seen: sizes are not checked";
  fill($("#atForm"), h("div", { class: "at-form" },
    atField("Model", famSel, "Pick the model; then the quants below. Pick two or more quants and the tune tries each."),
    fam ? atField("Quants", quants, "Each picked quant is a setting the search tries, like any other.") : null,
    atField("What do you want from it?", h("textarea", { rows: 3, placeholder: "e.g. a fast coding helper for Hermes, long files, on my two MI50s", "aria-label": "What do you want from it",
      oninput: (e) => { f.text = e.target.value; atSaveForm(); atPreviewSoon(); } }, f.text),
      "Plain words. The assistant reads it to plan the tune; with no bubbles picked, the words pick them (\"coding\", \"story\", \"long documents\", \"fast\")."),
    atField("What it is for", bubbles, "Click once for yes, twice for more. Coding and long documents value reading speed and context; creative and reasoning value writing speed; chat and agents value a quick first token."),
    h("div", { class: "row", style: "gap:16px;flex-wrap:wrap" },
      atToggle("vision", "Vision", fam && !fam.vision, "no mmproj file"),
      h("span", { class: "row nowrap", style: "gap:6px" }, h("span", { class: "muted" }, "GPUs"), gpuSeg)),
    h("div", { class: "row", style: "gap:16px;flex-wrap:wrap" },
      h("span", { class: "row nowrap", style: "gap:6px" }, h("span", { class: "muted" }, "MTP"), fam && !fam.mtp ? h("span", { class: "muted" }, "no MTP head") : mtpSeg),
      atToggle("ngram", "Try n-gram drafting", false, ""),
      atToggle("moe", "Try MoE experts on the CPU", fam && !fam.moe, "not a MoE model")),
    h("p", { class: "hint", "data-info": "" }, "MTP Try both runs it with and without the MTP head, so a head that slows it down is found. N-gram drafting needs no draft model and helps answers that repeat what they read (code edits); it is tried instead of MTP, not with it. MoE experts on the CPU tries 0, 25, 50, 75 and 100% of the expert layers in system RAM: less VRAM, slower writing; a model too big for the cards starts with as few as fit."),
    atField("Also try (on and off)", atExtras(), "Each one is a setting the search turns on to see if it helps. Your own: an environment variable (NAME=value) or a llama-server flag (--flag or --flag value)."),
    h("p", { class: "hint", "data-info": "" }, cards),
    h("div", { class: "at-grid3" },
      atField("Writing speed to aim for (t/s)", atNumber("target_decode", "any"), "Past this, more speed counts only a little: context and reading speed win instead."),
      atField("Reading speed at least (t/s)", atNumber("min_prefill", "any"), "Prompt reading (prefill). Runs below it lose points."),
      atField("First token within (ms)", atNumber("max_ttft_ms", "any"), "Time to first token on a short question."),
      atField("KV cache at most (GiB)", atNumber("cache_gib", "any"), "Caps the context: the biggest context whose cache fits this is tried first."),
      atField("Context at least (tokens)", atNumber("min_ctx", "any", { step: "1024" }), "Never go below this."),
      atField("Profile name (optional)", h("input", { type: "text", value: f.name, placeholder: "named from what you asked for", "aria-label": "Profile name",
        oninput: (e) => { f.name = e.target.value; atSaveForm(); } }), "Without one, the assistant names them (model, quant, what for, what is special). With two or more quants, each quant gets its own profile and its quant is added to the name.")),
    atField("Start from", profSel, "Tune one of your profiles instead of the Prefab command.")));
}
function atExtras() {
  const f = AT.form, sugg = AT.opts.extras || [];
  const toggle = (v) => { f.extras = f.extras.includes(v) ? f.extras.filter((x) => x !== v) : [...f.extras, v]; atSaveForm(); renderAtForm(); atPreviewSoon(); };
  const own = f.extras.filter((v) => !sugg.some((x) => x.value === v));
  const input = h("input", { type: "text", placeholder: "NAME=value or --flag value", "aria-label": "Add a setting to try", style: "flex:1",
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); add(); } } });
  const add = () => { const v = input.value.trim(); if (v && !f.extras.includes(v)) toggle(v); };
  return h("div", { class: "stack", style: "gap:6px" },
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, [...sugg.map((x) => ({ v: x.value, about: x.about })), ...own.map((v) => ({ v, about: "your own" }))].map(({ v, about }) => {
      const on = f.extras.includes(v);
      return h("button", { type: "button", class: `chip${on ? " on" : ""}`, "aria-pressed": String(on), title: about, style: "padding:4px 9px", onclick: () => toggle(v) },
        on ? "✓ " : "", v);
    })),
    h("div", { class: "row nowrap", style: "gap:6px" }, input, btn("Add", add, "sm")));
}
function atCkPicker(listKey) {
  const f = AT.form;
  return h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, AT.opts.checklists.map((c) => {
    const on = f[listKey].includes(c.id);
    return h("button", { type: "button", class: `chip${on ? " on" : ""}`, "aria-pressed": String(on), style: "padding:4px 9px",
      onclick: () => { f[listKey] = on ? f[listKey].filter((x) => x !== c.id) : [...f[listKey], c.id]; atSaveForm(); renderAtTests(); atPreviewSoon(); } },
    on ? "✓ " : "", c.name, h("span", { class: "muted" }, c.kind === "inspect" ? " · Inspect" : ` · ${c.items} items`));
  }));
}
function atSlider(key, lo, hi, label) {
  const out = h("b", {}, String(AT.form[key]));
  return h("label", { class: "field" }, h("span", {}, label, " ", out),
    h("input", { type: "range", min: lo, max: hi, value: AT.form[key], "aria-label": label,
      oninput: (e) => { AT.form[key] = Number(e.target.value); out.textContent = e.target.value; atSaveForm(); atPreviewSoon(); } }));
}
function atTestPick(prefix) {
  const f = AT.form;
  return h("div", { class: "stack", style: "gap:6px" },
    h("label", { class: "check" }, h("input", { type: "checkbox", checked: f[`${prefix}_speed`], onchange: (e) => { f[`${prefix}_speed`] = e.target.checked; atSaveForm(); renderAtTests(); } }),
      " Simple: speed (reading, writing, first token)"),
    h("label", { class: "check" }, h("input", { type: "checkbox", checked: f[`${prefix}_adv`], onchange: (e) => { f[`${prefix}_adv`] = e.target.checked; atSaveForm(); renderAtTests(); } }),
      " Advanced: checklists"),
    f[`${prefix}_adv`] ? atCkPicker(`${prefix}_ck`) : null,
    !f[`${prefix}_speed`] && !(f[`${prefix}_adv`] && f[`${prefix}_ck`].length) ? h("p", { class: "hint warn" }, "Pick at least one test: speed is used otherwise.") : null);
}
function renderAtTests() {
  const f = AT.form;
  fill($("#atTests"), h("div", { class: "at-form" },
    h("p", { class: "hint", "data-info": "" }, "1. Default: the model as Prefab launches it, once, to compare with. 2. Search: each run changes one setting of the best so far and keeps it if it helps. 3. Final: the best configs again, with harder tests (three answers, three speed tests, a prompt half the context long). A run counts only if the model loads, answers in time and does not loop; anything else is killed and the next config is tried."),
    h("h3", { class: "sub-h" }, "Search"),
    atSlider("search_runs", 5, 100, "Runs that work:"),
    atTestPick("s"),
    h("h3", { class: "sub-h" }, "Final"),
    atSlider("final_runs", 1, 10, "Best configs to test again:"),
    h("label", { class: "check" }, h("input", { type: "checkbox", checked: f.final_same, onchange: (e) => { f.final_same = e.target.checked; atSaveForm(); renderAtTests(); } }),
      " Same tests as the search"),
    f.final_same ? null : atTestPick("f"),
    h("h3", { class: "sub-h" }, "Options"),
    h("label", { class: "check" }, h("input", { type: "checkbox", checked: f.use_assistant, disabled: !AT.opts.assistant, onchange: (e) => { f.use_assistant = e.target.checked; atSaveForm(); } }),
      " Let the assistant plan it, suggest configs and name the profiles", AT.opts.assistant ? null : h("span", { class: "muted" }, " (set up the assistant in Settings first)")),
    h("label", { class: "check" }, h("input", { type: "checkbox", checked: f.unload_engine, onchange: (e) => { f.unload_engine = e.target.checked; atSaveForm(); } }),
      " Free the GPUs before each launch (the engine unloads its models)"),
    h("div", { class: "at-grid2" },
      atField("Stop after (minutes)", atNumber("time_limit_min", "no limit", { step: "1" }), "When time is up it skips to the final tests with what it found."),
      atField("Profiles to save (1-3)", atNumber("save", "3", { min: "1", step: "1" }), "The best, the fastest writer and the longest context, when they differ.")),
    h("p", { class: "hint", "data-info": "" }, "Checklists are graded by the model under test itself, so no second model needs room on the GPUs. Every speed test is also saved to Benchmarks -> Speed.")));
}
function atRequest() {
  const f = AT.form;
  const tests = (p) => ({ speed: f[`${p}_speed`], checklists: f[`${p}_adv`] ? f[`${p}_ck`] : [] });
  return { models: f.models, base_profile: f.base_profile, text: f.text, frames: f.frames, vision: f.vision, mtp: f.mtp === true ? "on" : f.mtp || "off", gpus: f.gpus,
    ngram: f.ngram, moe: f.moe, extras: f.extras,
    target_decode: f.target_decode, min_prefill: f.min_prefill, max_ttft_ms: f.max_ttft_ms, cache_gib: f.cache_gib, min_ctx: f.min_ctx,
    name: f.name, search_runs: f.search_runs, final_runs: f.final_runs, use_assistant: f.use_assistant && AT.opts.assistant,
    unload_engine: f.unload_engine, time_limit_min: f.time_limit_min, save: f.save,
    tests: { search: tests("s"), final: { same: f.final_same, ...tests("f") } } };
}
const atPreviewSoon = debounce(() => atPreview(), 400);
const AT_W = { decode: "writing", prefill: "reading", ttft: "first token", ctx: "context", quality: "checklists" };
async function atPreview() {
  if (!AT.form.models.length && !AT.form.base_profile) { fill($("#atPreview"), h("div", { class: "empty" }, "Pick a model.")); return; }
  const n = ++AT.previewing;
  let r;
  try { r = await api("POST", "/api/autotune/preview", atRequest()); } catch (e) {
    if (n === AT.previewing) fill($("#atPreview"), h("p", { class: "hint warn" }, e.message));
    return;
  }
  if (n !== AT.previewing) return;
  const s = r.start;
  fill($("#atPreview"), h("div", { class: "stack", style: "gap:6px" },
    h("div", {}, h("b", {}, "Starts from: "), s.desc, s.gib ? h("span", { class: "muted" }, ` · about ${num(s.gib, 1)} GiB`) : null,
      s.fits ? null : h("span", { class: "pill warn", style: "margin-left:6px" }, "may not fit"), s.why ? h("span", { class: "muted" }, ` ${s.why}`) : null),
    h("div", {}, h("b", {}, "Tries: "), r.dims.map((d) => `${d.label || d.setting} (${d.values.length})`).join(", ")),
    h("div", {}, h("b", {}, "Counts most: "), Object.entries(r.weights).filter(([k]) => k !== "quality" || r.request.tests.search.checklists.length || r.request.tests.final.checklists.length)
      .sort((a, b) => b[1] - a[1]).map(([k, v]) => `${AT_W[k]} ${num(v, 1)}`).join(" · ")),
    h("p", { class: "hint" }, `About ${1 + r.request.search_runs + r.request.final_runs} launches. Each one loads the model, so a big model takes a while.`)));
}
async function atStart() {
  try {
    const r = await api("POST", "/api/autotune", atRequest());
    AT.tune = r.tune;
    toast("Auto-tune started.", "ok");
    await loadAtList();
    renderAt();
  } catch (e) { fail(e); }
}
async function loadAtList() {
  try { AT.tunes = (await api("GET", "/api/autotune")).tunes; } catch (e) { return; }
  fill($("#atList"), AT.tunes.length ? h("div", { class: "ody-list" }, AT.tunes.map((t) => h("div", {
    class: `launch${AT.tune && AT.tune.tune_id === t.tune_id ? " sel" : ""}`, role: "button", tabindex: "0", onclick: () => showAt(t.tune_id),
    onkeydown: (e) => { if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); showAt(t.tune_id); } } },
    h("span", { class: `pill ${t.running ? "warn" : t.state === "done" ? "ok" : "bad"}` }, t.running ? "running" : t.state),
    h("div", { class: "who" }, h("div", { class: "t" }, t.title),
      h("div", { class: "s" }, `${ago(t.started_at)} · ${t.counts.search.ok} search runs worked, ${t.counts.search.failed + t.counts.final.failed + t.counts.default.failed} failed`
        + (t.profiles && t.profiles.length ? ` · saved ${t.profiles.map((p) => p.name).join(", ")}` : ""))),
    t.running ? null : iconBtn("trash", "Delete this tune (its profiles stay)", async (e) => {
      e.stopPropagation();
      if (!(await confirmBox(`Delete the tune ${t.title}? Its profiles and Benchmarks rows stay.`))) return;
      try { await api("DELETE", `/api/autotune/${t.tune_id}`); if (AT.tune && AT.tune.tune_id === t.tune_id) AT.tune = null; loadAtList(); renderAt(); } catch (er) { fail(er); }
    }, "ghost sm"))))
    : h("div", { class: "empty" }, "No tunes yet."));
}
async function showAt(id) {
  try { AT.tune = (await api("GET", `/api/autotune/${encodeURIComponent(id)}`)).tune; } catch (e) { fail(e); return; }
  renderAt();
  loadAtList();
}
const AT_STAGE = { default: "1/3 default launch", search: "2/3 search", final: "3/3 final tests", naming: "naming the profiles", done: "done" };
function renderAt() {
  const t = AT.tune;
  $("#atStop").disabled = !(t && t.running);
  $("#atStart").disabled = !!(t && t.running);
  $("#atState").textContent = t && t.running ? "a tune is running" : "";
  if (!t) return;
  $("#atTitle").textContent = t.title;
  fill($("#atPill"), h("span", { class: `pill ${t.running ? "warn" : t.state === "done" ? "ok" : "bad"}` }, t.running ? "running" : t.state));
  $("#atBoard").hidden = false;
  renderAtLive(t);
  fill($("#atProfiles"), t.profiles.length ? h("div", { class: "stack", style: "gap:8px" },
    t.summary ? h("p", { style: "margin:0" }, t.summary) : null,
    t.profiles.map((p) => h("div", { class: "launch" },
      h("span", { class: "pill ok" }, p.quant && t.request.models.length > 1 ? `best ${p.quant}` : ({ best: "best", fastest: "fastest", context: "longest context" }[p.role] || p.role)),
      h("div", { class: "who" }, h("div", { class: "t" }, p.name),
        h("div", { class: "s" }, `${p.desc} · writes ${num(p.metrics.decode)} t/s · reads ${num(p.metrics.prefill, 0)} t/s · first token ${num(p.metrics.ttft_ms, 0)} ms`)),
      btn("Builder", () => openCommand(p.command, { name: p.name, source: "auto-tune" }), "sm ghost"))))
    : h("div", { class: "empty" }, t.running ? "The best configs are saved here when the final tests pass." : (t.summary || "No profile was saved.")));
  renderAtRuns();
  fill($("#atLog"), t.log && t.log.length ? h("div", { class: "stack", style: "gap:2px;max-height:260px;overflow:auto" },
    t.log.slice(-60).reverse().map((l) => h("div", { class: "mono-sm" }, h("span", { class: "muted" }, new Date(l.t * 1000).toLocaleTimeString(), " "),
      l.level !== "info" ? h("span", { class: `pill ${l.level === "error" ? "bad" : "warn"}` }, l.level === "error" ? "error" : "killed / warn") : null, " ", l.text)))
    : h("div", { class: "empty" }, "Nothing yet."));
}
/* The live board (the layout of L.A.B, the labs Live Argos Board, in Argos's own cards): GPUs, stages, the run now, best so far. */
const AT_GPU = { at: 0, rows: [] };
async function atGpus() {
  if (Date.now() - AT_GPU.at < 2000) return;
  AT_GPU.at = Date.now();
  try {
    const d = await api("GET", "/api/gpu/latest");
    const names = d.names || {};
    AT_GPU.rows = (d.latest || []).filter((g) => g && (g.mem_total_mb || 0) > 0)
      .map((g) => ({ ...g, label: (d.places && d.places.cards[String(g.gpu)]) || names[String(g.gpu)] || g.name || `GPU${g.gpu}` }));
  } catch (e) { AT_GPU.rows = []; }
}
function atClock(s) {
  s = Math.max(0, Math.floor(s || 0));
  const hh = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), x = String(s % 60).padStart(2, "0");
  return hh ? `${hh}:${String(m).padStart(2, "0")}:${x}` : `${m}:${x}`;
}
function atBar(pct, text, cls = "") {
  return h("div", { class: `at-bar ${cls}` }, h("i", { style: `width:${Math.max(0, Math.min(100, pct || 0)).toFixed(1)}%` }), h("span", {}, text));
}
function renderAtLive(t) {
  const L = t.live || {}, runs = t.runs || [], req = t.request || {}, c = t.counts || {};
  $("#atClock").textContent = `${atClock((t.ended_at || Date.now() / 1000) - t.started_at)} ${t.running ? "into the tune" : "in all"}`;
  $("#atNow").textContent = t.running ? (t.step || "") : t.state === "done" ? `finished ${ago(t.ended_at)}` : t.state;
  // GPUs: the same readings as the header, with the cards this run uses marked
  const cur = runs.find((r) => r.n === L.n);
  const using = new Set(((cur && cur.config && cur.config.gpus) || []).map(String));
  fill($("#atGpus"), t.running && AT_GPU.rows.length ? AT_GPU.rows.map((g) => {
    const used = (g.mem_used_mb || 0) / 1024, tot = (g.mem_total_mb || 1) / 1024;
    return h("div", { class: `at-gpu${using.has(String(g.gpu)) ? " on" : ""}` },
      h("div", { class: "lab" }, h("b", {}, g.label), h("span", { class: "muted" }, `id ${g.gpu}${using.has(String(g.gpu)) ? " · this run" : ""}`)),
      atBar(used / tot * 100, `${used.toFixed(1)} / ${tot.toFixed(0)} GB`),
      h("span", { class: "v" }, g.temp_c != null ? `${Math.round(g.temp_c)}°C` : DASH),
      h("span", { class: "v" }, g.power_w != null ? `${Math.round(g.power_w)} W` : DASH),
      h("span", { class: "v" }, g.util != null ? `${Math.round(g.util)}% busy` : DASH));
  }) : []);
  // left: the stages, then a square per run
  const order = ["default", "search", "final", "naming"], on = t.running ? order.indexOf(t.stage) : -1;
  const goal = { default: 1, search: req.search_runs, final: req.final_runs };
  const stageRow = ([k, label], i) => {
    const cc = c[k] || { ok: 0, failed: 0 };
    const done = on > i || (!t.running && (k === "naming" ? t.profiles.length : cc.ok + cc.failed));
    const side = k === "naming" ? (t.profiles.length ? `${t.profiles.length} saved` : "") : `${cc.ok} / ${goal[k] || "?"}${cc.failed ? ` · ${cc.failed} killed` : ""}`;
    return h("div", { class: `at-step${i === on ? " on" : done ? " done" : ""}` },
      h("span", { class: "mk" }, i === on ? "▸" : done ? "✓" : "○"), h("span", {}, label), h("span", { class: "s" }, side));
  };
  const ok = runs.filter((r) => r.status === "ok").length, bad = runs.filter((r) => r.status === "failed").length;
  fill($("#atStages"),
    h("h3", { class: "sub-h" }, "Stages"),
    [["default", "Default launch"], ["search", "Search"], ["final", "Final test"], ["naming", "Name and save"]].map(stageRow),
    h("h3", { class: "sub-h", style: "margin-top:14px" }, "Runs"),
    h("div", { class: "at-big" }, String(ok), h("small", {}, ` counted${bad ? ` · ${bad} killed` : ""}`)),
    h("div", { class: "at-dots" }, runs.map((r) => h("i", {
      class: `${r.status === "ok" ? "ok" : r.status === "failed" ? "bad" : r.status === "running" ? "now" : "skip"}${r.n === t.best ? " best" : ""}`,
      title: `#${r.n} ${r.label}: ${r.status}${r.reason ? " · " + r.reason : ""}`, onclick: () => atRunDetails(r) }))),
    h("div", { class: "at-key muted" }, h("span", { class: "ok" }, "counted"), h("span", { class: "bad" }, "killed"), h("span", { class: "now" }, "now"), h("span", { class: "skip" }, "skipped")),
    t.error ? h("p", { class: "hint warn" }, t.error) : null,
    t.plan && t.plan.notes ? h("p", { class: "hint" }, "Assistant: ", t.plan.notes) : null);
  // middle: what the run is doing right now
  fill($("#atCur"), atCurrent(t, L));
  const out = $("#atCur .at-out");
  if (out) out.scrollTop = out.scrollHeight;
  // right: best so far against the default, and the newest runs
  const def = runs.find((r) => r.stage === "default" && r.status === "ok"), best = runs.find((r) => r.n === t.best);
  const vs = (label, key, unit, digits) => {
    const a = best && best.metrics[key], b = def && def.metrics[key];
    if (a == null) return null;
    const top = Math.max(a, b || 0) || 1;
    return h("div", { class: "at-vs" }, h("span", {}, label),
      h("div", {}, atBar(a / top * 100, `${num(a, digits)} ${unit}`), b != null && best !== def ? atBar(b / top * 100, `default ${num(b, digits)}`, "dim") : null));
  };
  fill($("#atBest"),
    h("h3", { class: "sub-h" }, t.running ? "Best so far" : "Best"),
    best ? [h("div", { class: "at-big" }, best.score != null ? `${num(best.score, 2)}×` : DASH, h("small", {}, " the default")),
      h("div", { class: "at-hl", title: best.desc }, `#${best.n} · ${best.label}`),
      vs("Writing", "decode", "t/s", 1), vs("Reading", "prefill", "t/s", 0), vs("First token", "ttft_ms", "ms", 0), vs("Context", "ctx", "", 0), vs("Checklists", "quality", "%", 0)]
      : h("div", { class: "empty" }, "No run has counted yet."),
    h("h3", { class: "sub-h", style: "margin-top:14px" }, "Newest runs"),
    runs.slice(-8).reverse().map((r) => h("div", { class: `at-run${r.status === "running" ? " on" : ""}`, title: r.reason || r.desc, onclick: () => atRunDetails(r) },
      h("span", { class: `mk ${r.status === "ok" ? "ok" : r.status === "failed" ? "bad" : ""}` }, r.status === "ok" ? "✓" : r.status === "failed" ? "✗" : r.status === "running" ? "▸" : "–"),
      h("span", { class: "muted" }, `#${r.n}`), h("span", { class: "l" }, r.label),
      h("span", { class: `s${r.status === "failed" ? " bad" : ""}` }, r.status === "ok" ? `${num(r.score, 2)}×` : r.status === "running" ? "now" : (r.reason || r.status)))));
}
function atCurrent(t, L) {
  if (!L.n) return h("div", { class: "empty" }, t.running ? (t.step || "Starting…") : "Nothing ran yet.");
  const ended = L.status && L.status !== "running";
  const el = (ended ? L.ended : Date.now() / 1000) - L.started;
  let big = null, unit = "", sm = "", body = [];
  if (ended) {
    const m = L.metrics || {};
    if (L.status === "ok") { big = num(L.score, 2); unit = "× default"; }
    body.push(h("div", { class: `at-verdict ${L.status === "ok" ? "ok" : "bad"}` }, L.status === "ok" ? "✓ Counted" : L.status === "failed" ? "✗ Killed" : L.status));
    if (L.reason) body.push(h("p", { class: "hint warn" }, L.reason));
    if (L.status === "ok") body.push(h("table", { class: "dense" }, h("tbody", {}, [["Writing", m.decode, "t/s", 1], ["Reading", m.prefill, "t/s", 0], ["First token", m.ttft_ms, "ms", 0],
      ["Context per chat", m.ctx, "", 0], ["Checklists", m.quality, "%", 0], ["Load time", m.load_s, "s", 1]].filter((x) => x[1] != null)
      .map(([k, v, u, d]) => h("tr", {}, h("td", {}, k), h("td", { class: "num" }, `${num(v, d)} ${u}`))))));
  } else if (L.phase === "loading" || L.phase === "starting") {
    sm = "loading the model";
    body.push(h("pre", { class: "pre log at-log" }, (L.lines || []).join("\n") || "Waiting for the server's first log line…"));
  } else if (L.phase === "answer") {
    big = L.tok_s != null ? num(L.tok_s, 1) : null; unit = "t/s"; sm = L.ttft_ms != null ? `first token ${num(L.ttft_ms, 0)} ms` : "waiting for the first token";
    body.push(h("div", { class: "at-out md" }, markdown(L.text || ""), h("span", { class: "at-cursor" })));
  } else if (L.phase === "speed") {
    const last = (L.speeds || []).slice(-1)[0];
    big = last ? num(last.decode, 1) : null; unit = "t/s"; sm = `speed test ${(L.speed_of || [1])[0]} of ${(L.speed_of || [1, 1])[1]}`;
    body.push(h("table", { class: "dense" }, h("thead", {}, h("tr", {}, h("th", {}, "Test"), h("th", {}, "Reading"), h("th", {}, "Writing"))),
      h("tbody", {}, (L.speeds || []).map((x) => h("tr", {}, h("td", {}, x.test), h("td", { class: "num" }, `${num(x.prefill, 0)} t/s`), h("td", { class: "num" }, `${num(x.decode, 1)} t/s`))),
        h("tr", {}, h("td", { colspan: 3, class: "muted" }, "▸ running…")))));
  } else if (L.phase === "checklist") {
    const p = (L.checks || []).reduce((a, x) => a + x.passed, 0), n = (L.checks || []).reduce((a, x) => a + x.total, 0);
    if (n) { big = String(p); unit = `/ ${n} passed`; }
    sm = `checklist ${L.checklist || ""}`;
    body.push(h("table", { class: "dense" }, h("tbody", {}, (L.checks || []).map((x) => h("tr", {}, h("td", {}, h("span", { class: x.ok ? "ok-text" : "bad-text" }, x.ok ? "✓ " : "✗ "), x.name), h("td", { class: "num" }, `${x.passed} / ${x.total}`))),
      h("tr", {}, h("td", { colspan: 2, class: "muted" }, `▸ ${L.checklist || ""} running…`)))));
  }
  if (L.text && !["answer", "loading", "starting"].includes(L.phase))
    body.push(h("h3", { class: "sub-h", style: "margin-top:12px" }, `First answer${L.ttft_ms != null ? ` · first token ${num(L.ttft_ms, 0)} ms` : ""}${L.tok_s ? ` · ${num(L.tok_s, 1)} t/s` : ""}`),
      h("div", { class: "at-out md dim" }, markdown(L.text)));
  // a killed run is replaced in a second: keep it in view for 30 s
  const k = (t.runs || []).filter((r) => r.status === "failed" && r.n !== L.n && Date.now() / 1000 - (r.ended_at || 0) < 30).slice(-1)[0];
  return [h("div", { class: "at-cur-head" },
      h("div", { class: "q" }, h("h3", { class: "sub-h" }, `Run ${L.n} · ${L.stage} · ${atClock(el)}`), h("div", { class: "at-hl" }, L.label || ""),
        h("div", { class: "muted mono-sm" }, L.desc || ""), !ended && L.what ? h("div", { class: "muted mono-sm" }, L.what) : null),
      h("div", { class: "big" }, big != null ? h("div", { class: "at-big" }, big, h("small", {}, ` ${unit}`)) : null, h("div", { class: "muted mono-sm" }, sm))),
    k ? h("div", { class: "at-killed", title: k.reason }, h("b", {}, `✗ Killed #${k.n}`), ` ${k.label}: ${k.reason}`) : null, ...body];
}
function renderAtRuns() {
  const t = AT.tune;
  if (!t) return;
  const rows = t.runs.filter((r) => AT.filter === "all" || (AT.filter === "ok" ? r.status === "ok" : r.status === "failed" || r.status === "skipped"));
  const statusPill = (r) => h("span", { class: `pill ${r.status === "ok" ? (r.perfect === false ? "warn" : "ok") : r.status === "running" ? "warn" : r.status === "skipped" ? "" : "bad"}` },
    r.status === "ok" ? (r.perfect ? "passed all" : "worked") : r.status);
  const ck = (r) => { const q = r.metrics.quality; return q == null ? DASH : `${num(q, 0)}%`; };
  fill($("#atRuns"), h("thead", {}, h("tr", {}, ["#", "Stage", "Change", "Writes", "Reads", "1st tok", "Ctx", "Checks", "Score", ""].map((x) => h("th", {}, x)))),
    h("tbody", {}, rows.length ? rows.slice().reverse().map((r) => h("tr", { class: r.n === t.best ? "sel" : "", style: "cursor:pointer", tabindex: "0", title: r.reason || r.desc,
      onclick: () => atRunDetails(r), onkeydown: (e) => { if (e.key === "Enter") atRunDetails(r); } },
      h("td", {}, r.n, r.n === t.best ? h("span", { class: "chip", style: "margin-left:4px" }, "best") : null),
      h("td", {}, r.stage), h("td", { style: "max-width:200px" }, r.label, r.status !== "ok" && r.reason ? h("div", { class: "muted mono-sm" }, r.reason) : null),
      h("td", {}, num(r.metrics.decode)), h("td", {}, num(r.metrics.prefill, 0)), h("td", {}, r.metrics.ttft_ms != null ? `${num(r.metrics.ttft_ms, 0)}ms` : DASH),
      h("td", {}, r.metrics.ctx ? `${Math.round(r.metrics.ctx / 1024)}K` : DASH), h("td", {}, ck(r)), h("td", {}, r.score != null ? num(r.score, 2) : DASH),
      h("td", {}, statusPill(r)))) : h("tr", {}, h("td", { colspan: 10, class: "muted" }, "No runs yet."))));
}
async function atRunDetails(r) {
  const t = AT.tune;
  const log = h("pre", { class: "pre log", style: "max-height:260px" }, r.log_tail || "loading…");
  const body = h("div", { class: "stack", style: "gap:8px" },
    h("div", {}, h("b", {}, r.desc), h("span", { class: "muted" }, ` · ${r.stage} · ${r.label}`)),
    r.reason ? h("p", { class: "hint warn", style: "margin:0" }, "Why it failed: ", r.reason) : null,
    r.misses && r.misses.length ? h("p", { class: "hint", style: "margin:0" }, "Misses: ", r.misses.join("; ")) : null,
    h("div", { class: "muted" }, `Loaded in ${num(r.metrics.load_s)} s · writes ${num(r.metrics.decode)} t/s · reads ${num(r.metrics.prefill, 0)} t/s · first token ${num(r.metrics.ttft_ms, 0)} ms · ${r.metrics.ctx ? Math.round(r.metrics.ctx / 1024) + "K context per chat" : ""}`
      + (r.metrics.quality != null ? ` · checklists ${num(r.metrics.quality, 0)}%` : "") + (r.score != null ? ` · score ${num(r.score, 2)}` : "")),
    h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap" }, r.command),
    h("table", { class: "dense" }, h("tbody", {}, r.tests.map((x) => h("tr", {},
      h("td", {}, h("span", { class: `pill ${x.passed ? "ok" : "bad"}` }, x.passed ? "pass" : "fail")), h("td", {}, x.test),
      h("td", {}, x.ttft_ms != null ? `${num(x.ttft_ms, 0)} ms first token` : x.decode != null ? `${num(x.decode)} t/s writing, ${num(x.prefill, 0)} t/s reading` : x.score ? `${x.score.passed}/${x.score.total}` : ""),
      h("td", { class: "mono-sm", style: "max-width:320px;white-space:pre-wrap" }, x.why || (x.answer ? x.answer.slice(0, 300) : "")))))),
    h("h3", { class: "sub-h" }, "Server log"), log);
  modal(`Run #${r.n}`, body, [
    { label: "Copy command", run: () => copyText(r.command) },
    { label: "Open in Builder", run: (close) => { close(); openCommand(r.command, { name: "", source: "auto-tune" }); } },
    r.status === "ok" ? { label: "Save as profile", run: (close) => {
      const input = h("input", { type: "text", value: `${t.title} #${r.n}`.slice(0, 60), "aria-label": "Profile name" });
      modal("Save as profile", atField("Name", input), [{ label: "Save", cls: "primary", run: async (c2) => {
        try { await api("POST", `/api/autotune/${t.tune_id}/save`, { run: r.n, name: input.value }); toast(`Saved ${input.value}.`, "ok"); c2(); close(); } catch (e) { fail(e); }
      } }]);
    } } : null,
    { label: "Close", run: (close) => close() }].filter(Boolean));
  if (r.launch_id) {
    try { const res = await api("GET", `/api/autotune/${t.tune_id}/log/${r.n}?tail=60000`); log.textContent = res.log || "(empty)"; } catch (e) { log.textContent = r.log_tail || "(the log is gone)"; }
  } else log.textContent = r.log_tail || "(no launch)";
}
async function pollAt() {
  if (!AT.tune) return;
  const was = AT.tune.running;
  try { AT.tune = (await api("GET", `/api/autotune/${AT.tune.tune_id}`)).tune; } catch (e) { return; }
  renderAt();
  if (was && !AT.tune.running) {
    loadAtList();
    toast(`Auto-tune ${AT.tune.state}${AT.tune.profiles.length ? `: saved ${AT.tune.profiles.length} profile(s)` : ""}.`, AT.tune.state === "failed" ? "err" : "ok");
  }
}
setInterval(() => {
  if (atPane() && AT.tune && AT.tune.running) { atGpus(); pollAt(); }
}, 1000);
function renderBench() {
  const r = BN.run;
  $("#bnStop").disabled = !(r && r.running);
  $("#bnRun").disabled = !!(r && r.running);
  $("#bnState").textContent = r ? (r.running ? `running · ${r.results.length} result(s) so far` : `${r.stopped ? "stopped" : r.exit_code ? `exited with ${r.exit_code}` : "done"} · ${r.results.length} result(s)${r.saved ? " · saved to Benchmarks" : ""}`) : "";
  const pre = $("#bnOut");
  const atBottom = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
  pre.textContent = r ? (r.output || (r.running ? "Loading the model…" : "")) : "Run a benchmark to see llama-bench's output here.";
  if (atBottom) pre.scrollTop = pre.scrollHeight;
  const rows = r ? r.results : [];
  // the settings that differ between tests are the ones worth a column
  const knobs = [["n_ubatch", "ub"], ["n_batch", "b"], ["type_k", "K"], ["type_v", "V"], ["flash_attn", "fa"], ["n_gpu_layers", "ngl"], ["split_mode", "sm"], ["tensor_split", "ts"], ["n_threads", "t"], ["use_mmap", "mmap"]]
    .filter(([k]) => new Set(rows.map((x) => JSON.stringify(x[k]))).size > 1);
  const best = {};
  for (const x of rows) best[x.kind] = Math.max(best[x.kind] || 0, x.avg_ts);
  renderTable($("#bnResults"), [
    { label: "Test", cell: (x) => h("span", { class: "strong", title: x.kind === "pp" ? "reading the prompt" : x.kind === "tg" ? "generating" : "reading, then generating" }, x.test) },
    { label: "t/s", num: true, cell: (x) => h("td", { class: "num nowrap" }, h("b", {}, num(x.avg_ts, 1)), " ",
      h("span", { class: "muted mono-sm" }, `± ${num(x.stddev_ts || 0, 1)}`)) },
    { label: "", cell: (x) => h("td", { class: "bar-cell" }, h("div", { class: "bar", style: "width:120px" }, h("i", { style: `width:${Math.round((x.avg_ts / (best[x.kind] || 1)) * 100)}%;background:${x.kind === "tg" ? "var(--green)" : "var(--red)"}` }))) },
    ...knobs.map(([k, l]) => ({ label: l, cell: (x) => String(x[k] ?? DASH) })),
  ], rows, { key: null }, r && r.running ? (r.meta && r.meta.mode === "running" ? "Waiting for the first result…" : "Waiting for the first result… (llama-bench loads the model first)") : "No results.");
}

// Playground is for testing: it lists only what was started from it. Everything else the engine is running
// (requests, the scheduler, the assistant) is on the Logs page.
const mineKey = "argos.playground.engineLaunches";
// The engine models shown here: started from this page, or added from Schedule → Live (⋯ → Add to Playground).
// Remembered per browser, so an added model stays after a reload; removing one only hides it here.
const pgMine = new Set((() => { try { return JSON.parse(localStorage.getItem(mineKey) || sessionStorage.getItem(mineKey) || "[]"); } catch { return []; } })());
const saveMine = () => { try { localStorage.setItem(mineKey, JSON.stringify([...pgMine])); } catch { /* private window */ } };
const rememberMine = (id) => { pgMine.add(id); saveMine(); };
const forgetMine = (id) => { pgMine.delete(id); saveMine(); };
const playgroundLaunches = () => S.launches.filter((l) => !l.engine || pgMine.has(l.base_model));

// ── KV cache pairs the target server's llama.cpp build compiled ──
// Check stores them on each server (engines.kv_pairs, e.g. "q8_0-q5_0"). A -ctk/-ctv pair
// missing there still runs, but every generated token first converts the whole KV cache to
// f16, which gets slower the longer the context. An empty list means the build could not be
// read (stripped, CPU-only, a launcher script), so nothing is flagged.
const KVC = { servers: null, at: 0, loading: null };
async function kvServers(force = false) {
  if (force || !KVC.servers || Date.now() - KVC.at > 30000) {
    KVC.loading = KVC.loading || api("GET", "/api/servers").then((r) => { KVC.servers = r.servers; KVC.at = Date.now(); })
      .catch(() => { KVC.servers = KVC.servers || []; }).finally(() => { KVC.loading = null; });
    await KVC.loading;
  }
  return KVC.servers;
}
function kvTypesOf(command) {
  const t = (command || "").match(/"[^"]*"|'[^']*'|\S+/g) || [];
  const get = (...names) => {
    for (let i = t.length - 1; i >= 0; i--) {
      const eq = t[i].indexOf("=");
      const name = eq > 0 ? t[i].slice(0, eq) : t[i];
      if (names.includes(name)) return (eq > 0 ? t[i].slice(eq + 1) : t[i + 1] || "").replace(/^["']|["']$/g, "");
    }
    return "";
  };
  const norm = (x) => (!x || x === "f32" ? "f16" : x);  // f32 caches use the f16 kernels
  return [norm(get("-ctk", "--cache-type-k")), norm(get("-ctv", "--cache-type-v"))];
}
/** The warning for this command on the default server (the one profiles launch on), or "". */
function kvWarning(command, servers) {
  const s = (servers || []).find((x) => x.is_default);
  const pairs = (s && s.engines && s.engines.kv_pairs) || [];
  if (!pairs.length || /(^|\s)(-fa|--flash-attn)(=|\s+)off(\s|$)/.test(command || "")) return "";
  const [k, v] = kvTypesOf(command);
  if (pairs.includes(`${k}-${v}`)) return "";
  return `KV cache ${k} / ${v} has no FlashAttention decode kernel in ${s.name}'s llama.cpp build, so every generated token `
    + `first converts the whole cache to f16 (slow at long context). Compiled pairs: ${pairs.map((p) => p.replace("-", " / ")).join(", ")}.`;
}
function renderKvWarn() {
  const el = $("#bKvWarn");
  if (!el) return;
  if (!KVC.servers) { kvServers().then(renderKvWarn); return; }
  const w = B.parsed ? kvWarning(B.cmd, KVC.servers) : "";
  el.hidden = !w;
  el.title = w;
}

async function launch(command, base_model, profile_name, profile_id) {
  if (!command || !command.trim()) { toast("Nothing to launch.", "err"); return; }
  const kvWarn = kvWarning(command, await kvServers());
  if (kvWarn && !(await confirmBox(kvWarn, "Launch anyway"))) return;
  try {
    const res = await api("POST", "/api/launches", { command, base_model, profile_name, profile_id: profile_id || "" });
    if (res.engine) {
      // The engine already serves this model, so nothing runs here: it loads on
      // whichever host the engine launches on, and Schedule → Live shows it.
      if (res.warning) toast(res.warning, "err");
      else toast(`Asked the engine to load ${mname(res.model)}. It shows under Launches once it starts; benchmark it when it is ready.`, "ok");
      rememberMine(res.model);
      S.sel = `engine:${res.model}`;
      show("playground");
      await refreshLaunches();
      return;
    }
    S.sel = res.launch.launch_id;
    $("#gCmd").value = command;
    $("#gBase").value = base_model || "";
    toast("Launched.", "ok");
    show("playground");
    await refreshLaunches();
  } catch (e) { fail(e); }
}

async function refreshLaunches() {
  S.launches = (await api("GET", "/api/launches")).launches;
  const shown = playgroundLaunches();
  if ((!S.sel || !shown.some((l) => l.launch_id === S.sel)) && shown.length) S.sel = shown[0].launch_id;
  const running = shown.filter((l) => l.running);
  fill($("#navPlayground"), running.length ? `${running.length} running` : "idle",
    h("span", { class: `dot ${running.some((l) => l.ready) ? "on" : running.length ? "warn" : ""}` }));
  if (S.view === "playground") renderLaunches();
}

function launchState(l) {
  if (!l) return ["", "no launch selected"];
  if (l.engine && l.state === "failed") return ["bad", "failed"];
  if (l.engine) return l.ready ? ["on", "ready"] : ["warn", `${l.state || "starting"}…`];
  if (l.running) return l.ready ? ["on", "ready"] : ["warn", "starting…"];
  if (l.stopped) return ["", "stopped"];
  return [l.exit_code ? "bad" : "", `exited ${l.exit_code ?? ""}`.trim()];
}

function renderLaunches() {
  const row = (l) => {
    const [dot, label] = launchState(l);
    return h("div", { class: `launch${l.launch_id === S.sel ? " sel" : ""}`, onclick: () => { S.sel = l.launch_id; lsSet("argos.sel", S.sel); renderLaunches(); pollSelected(true); } },
      h("span", { class: `dot ${dot}` }),
      h("div", { class: "who" },
        h("div", { class: "t" }, l.profile_name || l.base_model || (l.command.split(" ").find((t) => !t.includes("=")) || l.launch_id).split("/").pop()),
        h("div", { class: "s" }, `${l.engine ? "engine" : `:${l.port}`} · ${label} · ${l.running ? uptime(l.started_at) : ago(l.started_at)}`)));
  };
  // two kinds of thing run here: servers started from this page, and models the engine loaded itself
  // (a request, the scheduler or the assistant asked for them). Mixing them read as "I never launched that".
  const list = playgroundLaunches().map(row);
  fill($("#gLaunches"), list.length ? list : h("div", { class: "empty" }, "Nothing started here yet. Pick a model above and Launch it to test it. Models already running in the engine are on the Logs page."));
  const cur = S.launches.find((l) => l.launch_id === S.sel);
  const [dot, label] = launchState(cur);
  fill($("#gState"), cur ? h("span", { class: `pill ${dot === "on" ? "ok" : dot === "bad" ? "bad" : ""}`, title: cur.error || "" }, h("span", { class: `dot ${dot}` }), label) : null,
    cur && cur.error ? h("code", { class: "mono-sm", style: "margin-left:8px;white-space:normal;word-break:break-all", title: (cur.tail || []).join("\n") }, cur.error) : null);
  $("#gBench").disabled = !(cur && cur.running && cur.ready);
  $("#gRecord").disabled = !cur;
  $("#gStop").disabled = !(cur && cur.running);
  $("#gStop").lastChild.textContent = cur && cur.engine ? "Unload" : "Stop";
  $("#gRemove").hidden = !(cur && cur.engine);
  $("#gToBuilder").disabled = !cur;
  $("#gLogTitle").textContent = cur ? `Output · ${cur.launch_id}` : "Output";
  renderStats(S.lastBench[S.sel]);
}

function renderStats(r) {
  if (!r) { fill($("#gStats"), h("div", { class: "muted mono-sm", style: "grid-column:1/-1" }, "Run a benchmark once the server is ready.")); return; }
  const stat = (k, v, unit, lead, sub) => h("div", { class: `stat${lead ? " lead" : ""}` },
    h("div", { class: "k" }, k), h("div", { class: "v" }, v, unit && h("small", {}, unit)), sub && h("div", { class: "muted mono-sm" }, sub));
  fill($("#gStats"),
    stat("Generation", num(r.tokens_per_second), "t/s", true, `${num(r.output_tokens, 0)} tokens`),
    stat("Prompt", num(r.prompt_per_second), "t/s", false, `${num(r.input_tokens, 0)} tokens`),
    stat("VRAM", num(r.mem_used_gb, 2), "GiB"),
    r.gpu_util != null && stat("GPU", num(r.gpu_util, 0), "%"),
    r.draft_acc != null && stat("Draft accept", num(r.draft_acc * 100, 0), "%"),
    r.layers_offloaded && stat("Offloaded", r.layers_offloaded, "layers"));
}

let logLen = -1;
async function pollSelected(force) {
  const id = S.sel;
  if (!id) { fill($("#gLog"), h("span", { class: "muted" }, "Launch a command to see its output here.")); return; }
  try {
    const res = await fetch(`/api/launches/${encodeURIComponent(id)}/log?tail=200000`);
    if (!res.ok) return;
    const text = await res.text();
    if (id !== S.sel || (!force && text.length === logLen)) return;
    logLen = text.length;
    const pre = $("#gLog");
    const atBottom = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
    fill(pre, text.split("\n").map((line) => {
      const cls = /error|failed|out of memory|exception|invalid argument/i.test(line) ? "ln-err"
        : /eval time|tokens per second|t\/s/i.test(line) ? "ln-perf"
        : /listening|all slots are idle/i.test(line) ? "ln-ok" : "";
      return [cls ? h("span", { class: cls }, line) : line, "\n"];
    }));
    if ($("#gFollow").checked && (atBottom || force)) pre.scrollTop = pre.scrollHeight;
    pollInsight();
  } catch (e) { /* log may not exist yet */ }
}

// Live readings: load buffers, per-request speeds, and other profiles for reference.
const LIVE = { refs: [], shown: new Set() };

function reqChart(box, title, key, rows, refKey) {
  const vals = rows.map((r) => r[key]).filter((v) => v != null);
  const refs = LIVE.refs.filter((r) => LIVE.shown.has(r.key) && r[refKey] != null);
  if (!vals.length) { fill(box, h("h3", {}, title, h("small", {}, "t/s")), h("div", { class: "empty" }, "Send a request.")); return; }
  const W = Math.max(220, box.clientWidth || 300), H = 150, m = { l: 40, r: 10, t: 8, b: 20 };
  const iw = W - m.l - m.r, ih = H - m.t - m.b;
  const top = niceTop(Math.max(...vals, ...refs.map((r) => r[refKey]))), step = niceStep(top);
  const n = rows.length, X = (i) => m.l + (n > 1 ? (i / (n - 1)) * iw : iw / 2), Y = (v) => m.t + ih - (v / top) * ih;
  const svg = sv("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": `${title} per request` });
  const grid = sv("g", { class: "grid" }), axis = sv("g", { class: "axis" });
  for (let i = 0; i <= Math.round(top / step); i++) {
    const y = Y(step * i);
    if (i) grid.append(sv("line", { x1: m.l, x2: W - m.r, y1: y, y2: y }));
    const t = sv("text", { x: m.l - 6, y: y + 3, "text-anchor": "end" }); t.textContent = `${+(step * i).toFixed(0)}`; axis.append(t);
  }
  const cap = sv("text", { x: W - m.r, y: H - 4, "text-anchor": "end" }); cap.textContent = "request"; axis.append(cap);
  svg.append(grid, sv("line", { class: "base", x1: m.l, x2: W - m.r, y1: Y(0), y2: Y(0) }), axis);
  refs.forEach((r, i) => {
    svg.append(sv("line", { x1: m.l, x2: W - m.r, y1: Y(r[refKey]), y2: Y(r[refKey]), stroke: seriesColor(i + 1), "stroke-dasharray": "4 3", "stroke-width": 1.5 }));
  });
  let d = "";
  rows.forEach((r, i) => { if (r[key] != null) d += `${d ? "L" : "M"}${X(i).toFixed(1)},${Y(r[key]).toFixed(1)}`; });
  svg.append(sv("path", { class: "series", d, stroke: seriesColor(0) }));
  rows.forEach((r, i) => {
    if (r[key] == null) return;
    const dot = sv("circle", { class: "dot", cx: X(i), cy: Y(r[key]), r: 3.5, fill: seriesColor(0) });
    const tt = sv("title", {}); tt.textContent = `#${r.n}: ${num(r[key])} t/s · ${r.prompt_tokens || 0} in / ${r.output_tokens || 0} out`;
    dot.append(tt); svg.append(dot);
  });
  const last = vals[vals.length - 1];
  fill(box, h("h3", {}, title, h("small", {}, `t/s · last ${num(last)}`)), svg);
}

async function pollInsight() {
  const id = S.sel;
  if (!id) return;
  try {
    const r = await api("GET", `/api/launches/${encodeURIComponent(id)}/insight`);
    if (id !== S.sel) return;
    const p = r.parsed, dev = Object.entries(p.gpu_by_device || {});
    fill($("#gBuf"),
      dev.length ? dev.map(([k, v]) => h("div", { class: "stat" }, h("div", { class: "k" }, k), h("div", { class: "v" }, num(v / 1024, 2), h("small", {}, "GiB")))) : null,
      p.layers_offloaded != null && h("div", { class: "stat" }, h("div", { class: "k" }, "Offloaded"), h("div", { class: "v" }, `${p.layers_offloaded}/${p.layers_total}`)),
      p.n_ctx && h("div", { class: "stat" }, h("div", { class: "k" }, "Context"), h("div", { class: "v" }, num(p.n_ctx, 0))),
      p.load_ms ? h("div", { class: "stat" }, h("div", { class: "k" }, "Load time"), h("div", { class: "v" }, num(p.load_ms / 1000, 1), h("small", {}, "s"))) : null,
      !dev.length && p.layers_offloaded == null && h("div", { class: "muted mono-sm", style: "grid-column:1/-1" }, "Readings appear as the server loads."));
    LIVE.rows = r.requests;
    reqChart($("#gDecode"), "Decode", "decode", r.requests, "decode");
    reqChart($("#gPrefill"), "Prefill", "prefill", r.requests, "prefill");
    fill($("#gReadings"), (r.readings.length ? r.readings : ["No tensor lines yet."]).join("\n"));
  } catch (e) { /* the launch may have no log yet */ }
}

async function compareSimilar() {
  const cur = S.launches.find((l) => l.launch_id === S.sel);
  const command = cur ? cur.command : $("#gCmd").value;
  if (!command) { toast("Launch or type a command first.", "err"); return; }
  try {
    const res = await api("POST", "/api/similar", { command, model: cur?.base_model || $("#gBase").value.trim() });
    LIVE.refs = res.results.filter((x) => x.decode != null || x.prefill != null).map((x) => ({ ...x, key: x.key }));
    LIVE.shown = new Set(LIVE.refs.slice(0, 3).map((x) => x.key));
    drawRefs();
    if (!res.results.length) toast("Nothing similar recorded yet.", "");
  } catch (e) { fail(e); }
}

function drawRefs() {
  const toggle = (r) => { LIVE.shown.has(r.key) ? LIVE.shown.delete(r.key) : LIVE.shown.add(r.key); drawRefs(); };
  fill($("#gRefs"), LIVE.refs.length ? h("div", { class: "stack", style: "margin-top:10px" },
    h("div", { class: "muted mono-sm" }, "Dashed lines are the median speed of similar profiles. Tick to show."),
    LIVE.refs.map((r, i) => h("label", { class: "row nowrap mono-sm" },
      h("input", { type: "checkbox", checked: LIVE.shown.has(r.key), onchange: () => toggle(r) }),
      h("span", { class: "swatch", style: `--c:${seriesColor(i + 1)}` }),
      h("span", { title: r.model || r.key }, `${mname(r.model || r.key)} · ${r.label || ""}`),
      h("span", { class: "muted" }, ` ${num(r.decode)} decode · ${num(r.prefill, 0)} prefill${r.similarity != null ? ` · ${Math.round(r.similarity * 100)}% alike` : ""}`)))) : null);
  reqChart($("#gDecode"), "Decode", "decode", LIVE.rows || [], "decode");
  reqChart($("#gPrefill"), "Prefill", "prefill", LIVE.rows || [], "prefill");
}

function initPlayground() {
  $("#gSimilar").onclick = compareSimilar;
  $("#gProfile").onchange = (e) => {
    const v = e.target.value;
    e.target.value = "";
    if (v.startsWith("model:")) {
      const m = ((S.library && S.library.models) || []).find((x) => x.path === v.slice(6));
      if (!m) return;
      api("POST", "/api/library/prefab", { path: m.path }).then((res) => {
        $("#gCmd").value = res.command; $("#gBase").value = m.name; delete $("#gCmd").dataset.profile;
      }).catch(fail);
      return;
    }
    const p = S.profiles.find((x) => x.profile_id === v);
    if (p) { $("#gCmd").value = p.launch_command; $("#gBase").value = p.base_model || ""; $("#gCmd").dataset.profile = p.name; }
  };
  $("#gCmd").addEventListener("input", () => delete $("#gCmd").dataset.profile);
  $("#gLaunch").onclick = () => launch($("#gCmd").value, $("#gBase").value.trim(), $("#gCmd").dataset.profile || "");
  $("#gBench").onclick = async () => {
    const id = S.sel, b = $("#gBench");
    b.disabled = true; b.lastChild.textContent = "Benchmarking…";
    try {
      const res = await api("POST", `/api/launches/${encodeURIComponent(id)}/bench`, { prompt_words: +$("#gWords").value, n_predict: +$("#gNPredict").value }, 0);
      S.lastBench[id] = res.run;
      toast(`${num(res.run.tokens_per_second)} t/s generation · saved to Benchmarks`, "ok");
    } catch (e) { fail(e); }
    b.lastChild.textContent = "Run benchmark";
    renderLaunches(); pollSelected(true);
  };
  $("#gRecord").onclick = async () => {
    try {
      const res = await api("POST", `/api/launches/${encodeURIComponent(S.sel)}/record`, {});
      S.lastBench[S.sel] = res.run;
      toast(res.run.success ? "Recorded from log." : "Recorded — no timing lines found in the log yet.", res.run.success ? "ok" : "");
      renderLaunches();
    } catch (e) { fail(e); }
  };
  // The selected model in the Builder: as its saved profile when it has one (an engine variant is found through
  // the name the engine serves it as), so Save updates that profile; otherwise as the command it runs.
  $("#gToBuilder").onclick = async () => {
    const cur = S.launches.find((l) => l.launch_id === S.sel);
    if (!cur) return toast("Pick a model on the left first.", "err");
    if (!S.served || !Object.keys(S.served).length) await loadServed();
    const pid = cur.engine ? (Object.entries(S.served || {}).find(([, v]) => v.variant === cur.base_model) || [])[0] : cur.profile_id;
    const prof = (S.profiles || []).find((p) => p.profile_id === pid)
      || (!cur.engine && cur.profile_name ? (S.profiles || []).find((p) => p.name === cur.profile_name) : null);
    if (prof) {
      await openCommand(prof.launch_command, { name: prof.name, base_model: prof.base_model, source: prof.source || "profile", profileId: prof.profile_id });
      return;
    }
    // no saved profile: the command it runs, with Argos's port macro put back so it saves as a profile
    const cmd = (cur.command || "").replace(/(--port[ =])\d+/, "$1${PORT}");
    if (!cmd.trim()) return toast("The engine did not say what command it runs.", "err");
    await openCommand(cmd, { name: cur.profile_name || "", base_model: cur.base_model, source: cur.engine ? "engine" : "playground" });
  };
  $("#gRemove").onclick = () => {
    const cur = S.launches.find((l) => l.launch_id === S.sel);
    if (!cur || !cur.engine) return;
    forgetMine(cur.base_model);
    S.sel = null;
    toast(`${cur.base_model} is off the Playground. It stays loaded: unload it from Schedule → Live.`, "ok");
    refreshLaunches();
  };
  $("#gStop").onclick = async () => {
    const eng = (S.sel || "").startsWith("engine:");
    try { await api("POST", `/api/launches/${encodeURIComponent(S.sel)}/stop`); toast(eng ? "Unloaded." : "Stopped.", "ok"); } catch (e) { fail(e); }
    await refreshLaunches(); pollSelected(true);
  };
}

// ── Perf sheet ───────────────────────────────────────────────
const perfSort = { key: null, asc: false };
async function loadPerf() {
  try {
    const [runs, best, live] = await Promise.all([api("GET", "/api/runs"), api("GET", "/api/analytics/best"),
      api("GET", "/api/benchmarks/live?days=7").catch(() => ({ rows: [] }))]);
    S.runs = runs.runs; S.best = best.rows; S.liveSpeeds = live.rows || [];
  } catch (e) { fail(e); return; }
  $("#navPerf").textContent = S.runs.length || "";
  const models = [...new Set(S.runs.map((r) => r.base_model))].sort();
  const cur = $("#fModel").value;
  fill($("#fModel"), h("option", { value: "" }, "All models"), models.map((m) => h("option", { value: m }, m)));
  $("#fModel").value = models.includes(cur) ? cur : "";
  renderPerf();
}
function perfRows() {
  const m = $("#fModel").value, q = $("#fSearch").value.trim().toLowerCase();
  return S.runs.filter((r) => (!m || r.base_model === m) && (!q || `${r.base_model} ${r.profile_name} ${r.launch_command} ${r.note}`.toLowerCase().includes(q)));
}
function openRunInBuilder(r) {
  openCommand(r.launch_command, { base_model: r.base_model, name: r.profile_name || "", source: "benchmarks" });
}
async function showLog(launchId) {
  try {
    const res = await fetch(`/api/launches/${encodeURIComponent(launchId)}/log?tail=300000`);
    if (!res.ok) { toast("That run's log file is gone.", "err"); return; }
    const text = await res.text();
    modal(`Log · ${launchId}`, h("pre", { class: "log", style: "max-height:65dvh" }, text || "(empty)"));
  } catch (e) { fail(e); }
}
// The perf sheet: a ranked "best per model" table, then every run, grouped under its model (collapsible).
const PF = { grouped: true, collapsed: new Set(), bestSort: { key: "tokens_per_second", asc: false } };
try {
  PF.grouped = localStorage.getItem("argos.perf.grouped") !== "0";
  PF.collapsed = new Set(JSON.parse(localStorage.getItem("argos.perf.closed") || "[]"));
} catch (e) { /* defaults */ }
const pfSave = () => { try { localStorage.setItem("argos.perf.grouped", PF.grouped ? "1" : "0"); localStorage.setItem("argos.perf.closed", JSON.stringify([...PF.collapsed])); } catch (e) { /* ignore */ } };
const tpsBar = (v, max) => h("div", { class: "bar-cell", title: `${num(v, 1)} tokens per second. The bar compares this row with the fastest decode in the list below (${num(max, 1)} t/s = full bar).` }, num(v), h("span", { class: "bar" }, h("i", { style: `width:${Math.round(((v || 0) / max) * 100)}%` })));

function renderPerf() {
  const m = $("#fModel").value;
  const best = S.best.filter((b) => !m || b.base_model === m);
  const maxBest = Math.max(1, ...best.map((b) => b.tokens_per_second || 0));
  renderTable($("#fBest"), [
    { key: "base_model", label: "Model", cell: (b) => h("td", { class: "cell-model", title: b.base_model }, h("div", { class: "cell-main" }, b.base_model)) },
    { key: "prompt_per_second", label: "Prefill (prompt) t/s", num: true, cell: (b) => num(b.prompt_per_second, 0) },
    { key: "tokens_per_second", label: "Decode (gen) t/s", num: true, cell: (b) => tpsBar(b.tokens_per_second, maxBest) },
    { label: "With", cell: (b) => h("div", { class: "chips nowrap-chips" }, settingChips(b)) },
    { key: "runs", label: "Runs", num: true, cell: (b) => b.runs },
    { key: "created_at", label: "Best on", cell: (b) => h("span", { class: "muted nowrap", title: new Date(b.created_at * 1000).toLocaleString() }, ago(b.created_at)) },
    { label: "", cell: (b) => h("td", { class: "actions" }, iconBtn("sliders", "Open in builder", () => openRunInBuilder(b)), iconBtn("database", "Open in Inventory", () => openRunInInventory(b))) },
  ], best, PF.bestSort, "No successful runs yet. Benchmark something in the Playground.");

  const live = (S.liveSpeeds || []).filter((r) => !m || r.model === m || String(r.model).split("--")[0] === m);
  const maxLive = Math.max(1, ...live.map((r) => r.tg_max || 0));
  renderTable($("#fLive"), [
    { key: "model", label: "Model", cell: (r) => h("td", { class: "cell-model", title: r.model }, h("div", { class: "cell-main" }, mname(r.model)),
      String(r.model).includes("--") ? h("div", { class: "cell-sub" }, String(r.model).split("--")[0]) : null) },
    { key: "requests", label: "Requests", num: true, cell: (r) => num(r.requests, 0) },
    { key: "pp_avg", label: "Prefill t/s (avg)", num: true, cell: (r) => num(r.pp_avg, 0) },
    { key: "tg_avg", label: "Decode t/s (avg)", num: true, cell: (r) => tpsBar(r.tg_avg, maxLive) },
    { key: "tg_max", label: "Decode best", num: true, cell: (r) => num(r.tg_max, 1) },
    { key: "output_tokens", label: "Written", num: true, cell: (r) => num(r.output_tokens, 0) },
    { key: "errors", label: "Errors", num: true, cell: (r) => (r.errors ? h("span", { class: "pill err" }, r.errors) : DASH) },
    { key: "last_ts", label: "Last", cell: (r) => h("span", { class: "muted nowrap", title: new Date(r.last_ts * 1000).toLocaleString() }, ago(r.last_ts)) },
    { label: "", cell: (r) => h("td", { class: "actions" }, iconBtn("database", "Open in Inventory", () => openModel(r.model))) },
  ], live, PF.liveSort || (PF.liveSort = { key: "last_ts", asc: false }), "No requests with speeds in the last 7 days.");

  const rows = perfRows();
  const maxTps = Math.max(1, ...rows.map((r) => r.tokens_per_second || 0));
  const groupBox = h("input", { type: "checkbox", checked: PF.grouped });
  groupBox.addEventListener("change", () => { PF.grouped = groupBox.checked; pfSave(); renderPerf(); });
  const names = [...new Set(rows.map((r) => r.base_model))];
  fill($("#fRunsHead"), h("h2", {}, `Runs (${rows.length})`), h("span", { class: "spacer" }),
    h("label", { class: "check" }, groupBox, "group by model"),
    PF.grouped ? [btn("Collapse all", () => { names.forEach((n) => PF.collapsed.add(n)); pfSave(); renderPerf(); }, "sm ghost"),
      btn("Expand all", () => { names.forEach((n) => PF.collapsed.delete(n)); pfSave(); renderPerf(); }, "sm ghost")] : null);
  renderTable($("#fTable"), [
    { key: "created_at", label: "When", cell: (r) => h("td", { class: "nowrap muted", title: new Date(r.created_at * 1000).toLocaleString() }, ago(r.created_at)) },
    { key: "base_model", label: PF.grouped ? "Profile" : "Model", cell: (r) => h("td", { class: "cell-model", title: r.launch_command },
      h("div", { class: "cell-main" }, PF.grouped ? r.profile_name || "(no profile)" : r.base_model),
      h("div", { class: "cell-sub" }, [PF.grouped ? null : r.profile_name, r.input_tokens ? `${num(r.input_tokens, 0)} in / ${num(r.output_tokens, 0)} out` : null].filter(Boolean).join(" · "))) },
    { key: "prompt_per_second", label: "Prefill t/s", num: true, cell: (r) => prefillCell(r.prompt_per_second, r.prefill_high_tps, r.prefill_low_tps) },
    { key: "tokens_per_second", label: "Decode t/s", num: true, cell: (r) => tpsBar(r.tokens_per_second, maxTps) },
    { key: "n_ctx", label: "Ctx", num: true, cell: (r) => (r.n_ctx ? `${num(r.n_ctx / 1024, 0)}k` : DASH) },
    { key: "power_w", label: "Watts · t/W", num: true, cell: (r) => h("td", { class: "num nowrap", title: r.power_w ? "The GPUs' average watts while this test ran, and its speed per watt (tokens per joule)" : "" },
      r.power_w ? `${num(r.power_w, 0)} W` : DASH,
      r.power_w ? h("div", { class: "cell-sub" }, [r.tokens_per_watt ? `${num(r.tokens_per_watt, 3)} t/W` : null, r.prompt_per_watt ? `pp ${num(r.prompt_per_watt, 2)} t/W` : null, r.power_label || null].filter(Boolean).join(" · ")) : null) },
    { label: "Settings", cell: (r) => h("td", { class: "settings-cell", title: r.layers_offloaded ? `layers on GPU: ${r.layers_offloaded}` : "" }, h("div", { class: "chips" }, settingChips({ ...r, n_ctx: null }))) },
    { key: "mem_used_gb", label: "VRAM · GPU", num: true, cell: (r) => h("td", { class: "num nowrap" }, r.mem_used_gb ? `${num(r.mem_used_gb, 1)} GiB` : DASH,
      r.gpu_util != null ? h("div", { class: "cell-sub" }, `${num(r.gpu_util, 0)}% busy`) : null) },
    { key: "log_source", label: "Src", cell: (r) => h("span", { class: `pill ${r.success ? "ok" : "bad"}`, title: r.note || "" }, r.success ? r.log_source || "run" : "no data") },
    { label: "", cell: (r) => h("td", { class: "actions nowrap" },
      iconBtn("sliders", "Open in builder", () => openRunInBuilder(r)),
      iconBtn("database", "Open in Inventory", () => openRunInInventory(r)),
      iconBtn("layers", "Compare with another run", () => addToCompare({ run_id: r.run_id, label: `${r.base_model} · ${r.profile_name || ago(r.created_at)}` })),
      iconBtn("file-text", "View log", () => showLog(r.launch_id || r.run_id)),
      iconBtn("trash", "Delete run", async () => {
        if (!(await confirmBox("Delete this benchmark run?"))) return;
        try { await api("DELETE", `/api/runs/${encodeURIComponent(r.run_id)}`); loadPerf(); } catch (e) { fail(e); }
      }, "danger")) },
  ], rows, perfSort, S.runs.length ? "No runs match." : "No runs recorded yet.", PF.grouped ? {
    group: (r) => ({ key: r.base_model, label: r.base_model }),
    groupOrder: (a, b) => Math.max(...b.rows.map((r) => r.tokens_per_second || 0)) - Math.max(...a.rows.map((r) => r.tokens_per_second || 0)),
    collapsed: PF.collapsed,
    onToggle: (k) => { PF.collapsed.has(k) ? PF.collapsed.delete(k) : PF.collapsed.add(k); pfSave(); renderPerf(); },
    groupExtra: (g) => {
      const ok = g.rows.filter((r) => r.success);
      const top = Math.max(0, ...ok.map((r) => r.tokens_per_second || 0));
      return h("span", { class: "group-meta" }, [top ? `best decode ${num(top)} t/s` : null, `last ${ago(Math.max(...g.rows.map((r) => r.created_at)))}`,
        g.rows.length - ok.length ? `${g.rows.length - ok.length} failed` : null].filter(Boolean).join(" · "));
    },
  } : {});
}

/** Jump to the model's page in Inventory: every load, its GPUs, VRAM and speeds. */
async function openRunInInventory(r) {
  show("inventory");
  try { if (!IV.data) IV.data = await api("GET", "/api/inventory"); } catch (e) { return fail(e); }
  const want = [r.model_id, r.base_model].filter(Boolean).map((s) => s.toLowerCase());
  const models = IV.data.models || [];
  const m = models.find((x) => want.includes((x.model_id || "").toLowerCase())) || models.find((x) => want.includes((x.name || "").toLowerCase()));
  if (!m) return toast(`${r.base_model || r.model_id} is not in Inventory yet. Press Scan there to add it.`, "err");
  openModel(m.model_id);
}
function exportCsv() {
  const rows = perfRows();
  if (!rows.length) { toast("Nothing to export.", "err"); return; }
  const cols = ["created_at", "base_model", "profile_name", "tokens_per_second", "prompt_per_second", "input_tokens", "output_tokens",
    "n_ctx", "gpu_layers", "layers_offloaded", "n_batch", "n_ubatch", "n_threads", "flash_attention", "cache_type_k", "cache_type_v",
    "mmap", "load_mode", "spec_type", "mmproj_file", "draft_model", "model_id", "draft_acc", "mem_used_gb", "gpu_util", "temp_c", "power_w", "tokens_per_watt", "prompt_per_watt", "power_label", "log_source", "success", "launch_command"];
  const esc = (v) => (v == null ? "" : /[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));
  const csv = [cols.join(",")].concat(rows.map((r) => cols.map((c) => esc(c === "created_at" ? new Date(r[c] * 1000).toISOString() : r[c])).join(","))).join("\n");
  const a = h("a", { href: URL.createObjectURL(new Blob([csv], { type: "text/csv" })), download: "benchmarks.csv" });
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

// ── Catalog ──────────────────────────────────────────────────
const CATALOG = [
  { kind: "mmproj", title: "Vision projectors", flag: "--mmproj", hint: "Projectors kept outside the model's folder. (One beside the model is found automatically.)" },
  { kind: "draft", title: "Draft models", flag: "-md", hint: "Small models for speculative decoding with a bigger one. A separate MTP head is found on its own (or picked under a model's ⋯ → Helpers); a model with its MTP layers inside needs no file." },
];
function renderCatalog() {
  const models = () => ((S.library && S.library.models) || []).map((m) => ({ value: m.id, label: m.name, sub: m.quant }));
  fill($("#cCards"), CATALOG.map((c) => {
    const baseIn = h("input", { type: "text", placeholder: "Which model it is for", spellcheck: "false" });
    const pathIn = h("input", { type: "text", placeholder: "/app/models/…/file.gguf", spellcheck: "false" });
    const repoIn = h("input", { type: "text", placeholder: "org/repo (optional)", spellcheck: "false" });
    const add = async () => {
      try {
        await api("POST", "/api/catalog", { kind: c.kind, base_model: baseIn.value.trim(), file_path: pathIn.value.trim(), hf_repo: repoIn.value.trim() });
        toast("Added.", "ok");
        await Promise.all([loadCatalog(), loadModels()]);
      } catch (e) { fail(e); }
    };
    const fromHf = () => {
      if (!baseIn.value.trim()) return toast("Pick the model it is for first.", "err");
      hfPicker(c.kind, baseIn.value.trim(), repoIn.value.trim());
    };
    const files = S.catalog.filter((f) => f.kind === c.kind);
    const table = h("table", { class: "dense" });
    renderTable(table, [
      { key: "base_model", label: "For model", cell: (f) => modelCell(f.base_model) },
      { key: "name", label: "File", cell: (f) => modelCell(f.name, f.file_path || f.hf_repo, f.file_path || f.hf_repo) },
      { label: "", cell: (f) => h("td", { class: "actions" }, f.notes && f.notes.startsWith("downloading") ? h("span", { class: "pill warn" }, "downloading") : null,
        iconBtn("trash", "Remove", async () => { try { await api("DELETE", `/api/catalog/${f.id}`); loadCatalog(); } catch (e) { fail(e); } }, "danger")) },
    ], files, { key: null, asc: false }, "None yet.");
    return h("div", { class: "card" },
      h("div", { class: "card-head" }, h("h2", {}, c.title), h("code", { class: "tk-flag mono-sm" }, c.flag)),
      h("p", { class: "hint" }, c.hint),
      h("div", { class: "fields" },
        h("label", { class: "field wide" }, h("span", {}, "For model"), attachCombo(baseIn, models)),
        h("label", { class: "field wide" }, h("span", {}, "File on disk"), h("div", { class: "row nowrap" }, pathIn,
          btn("Browse…", () => filePicker((p) => { pathIn.value = p; }), "sm", "search"))),
        h("label", { class: "field wide" }, h("span", {}, "Hugging Face repo"), h("div", { class: "row nowrap" }, repoIn,
          btn("Find & download…", fromHf, "sm", "download")))),
      h("div", { class: "row end", style: "margin:10px 0 6px" }, btn("Add", add, "primary sm", "plus")),
      h("div", { class: "table-wrap" }, table));
  }));
}

/** Browse the models folder (or search it) and pick a file. */
function filePicker(onPick) {
  let dir = "", close = null;
  const list = h("div", { class: "file-list" }), crumb = h("div", { class: "muted mono-sm" });
  const q = h("input", { type: "search", placeholder: "Search every folder…" });
  const row = (e) => h("div", { class: "file-row", onclick: () => (e.dir ? go(e.path) : (onPick(e.abs), close())) },
    h("span", {}, e.dir ? "📁 " : "", e.name), e.dir ? null : h("span", { class: "muted mono-sm" }, `${size(e.size)}${e.dir ? "" : ` · ${e.path}`}`));
  const go = async (d) => {
    dir = d === "." ? "" : d;
    try {
      const r = await api("GET", `/api/files?dir=${encodeURIComponent(dir)}`);
      crumb.textContent = `${r.root}/${r.dir}`;
      fill(list, r.parent != null ? h("div", { class: "file-row", onclick: () => go(r.parent) }, "⬆ up") : null,
        r.entries.length ? r.entries.map(row) : h("div", { class: "empty" }, "No model files here."));
    } catch (e) { fill(list, h("div", { class: "empty" }, e.message)); }
  };
  q.addEventListener("input", debounce(async () => {
    if (q.value.trim().length < 2) return go(dir);
    try { const r = await api("GET", `/api/files/search?q=${encodeURIComponent(q.value.trim())}`); crumb.textContent = `${r.results.length} found`; fill(list, r.results.map(row)); }
    catch (e) { fill(list, h("div", { class: "empty" }, e.message)); }
  }, 250));
  close = modal("Pick a file", h("div", { class: "stack" }, q, crumb, list), [{ label: "Cancel", run: (c) => c() }]);
  go("");
}

/** Search Hugging Face, pick a file from a repo, and download it into the model's own folder. */
function hfPicker(kind, baseModel, repoHint) {
  const results = h("div", { class: "file-list" }), filesBox = h("div", { class: "file-list" });
  const q = h("input", { type: "search", value: repoHint || baseModel.replace(/[-_.](Q\d|IQ\d|BF16|F16|UD).*$/i, ""), placeholder: "Search repos or paste org/repo" });
  const openRepo = async (id) => {
    fill(filesBox, h("div", { class: "empty" }, "Loading…"));
    try {
      const r = await api("GET", `/api/hf/repo?id=${encodeURIComponent(id)}`);
      const files = r.files.filter((f) => (kind === "mmproj" ? /mmproj/i.test(f.name) : !/mmproj/i.test(f.name)));
      fill(filesBox, h("div", { class: "muted mono-sm" }, `${id}: ${files.length} ${kind === "mmproj" ? "projector" : "model"} file(s)`),
        files.length ? files.map((f) => h("div", { class: "file-row" }, h("span", {}, f.name), h("span", { class: "row nowrap" }, h("span", { class: "muted mono-sm" }, size(f.size)),
          btn("Download & add", async () => {
            try {
              await api("POST", "/api/catalog/download", { kind, base_model: baseModel, repo: id, file: f.name });
              toast(`Downloading ${f.name} into the model's folder.`, "ok");
              loadCatalog(); loadDownloads();
            } catch (e) { fail(e); }
          }, "sm primary")))) : h("div", { class: "empty" }, "No matching files in that repo."));
    } catch (e) { fill(filesBox, h("div", { class: "empty" }, e.message)); }
  };
  const search = async () => {
    const v = q.value.trim();
    if (/^[\w.-]+\/[\w.-]+$/.test(v)) return openRepo(v);
    if (v.length < 2) return;
    fill(results, h("div", { class: "empty" }, "Searching…"));
    try {
      const r = await api("GET", `/api/hf/search?q=${encodeURIComponent(v)}`);
      fill(results, r.results.length ? r.results.map((x) => h("div", { class: "file-row", onclick: () => openRepo(x.id) }, h("span", {}, x.id),
        h("span", { class: "muted mono-sm" }, `${num(x.downloads, 0)} downloads`))) : h("div", { class: "empty" }, "No repos found."));
    } catch (e) { fill(results, h("div", { class: "empty" }, e.message)); }
  };
  q.addEventListener("keydown", (e) => { if (e.key === "Enter") search(); });
  modal(`Download ${kind === "mmproj" ? "a vision projector" : "a draft model"} for ${baseModel}`, h("div", { class: "stack" },
    h("div", { class: "row nowrap" }, q, btn("Search", search, "sm primary", "search")), results, filesBox), [{ label: "Close", run: (c) => c() }]);
  search();
}

// ── Env flags ────────────────────────────────────────────────
async function loadEnv() {
  try { [S.env, S.flags] = [(await api("GET", "/api/env-flags")).rows, (await api("GET", "/api/flags")).rows]; } catch (e) { fail(e); return; }
  renderFlagsTable();
}
// One table for both: llama-server flags (--jinja, -lm dio, --temp …) and environment variables (HIP_VISIBLE_DEVICES …).
// Every row can be edited or removed, and you can add your own. Built-in rows you remove are hidden, not lost:
// "Show removed" lists them with Restore.
const flagSort = { key: null, asc: true };
const FLAGS = { kind: "all", showRemoved: false };
function renderFlagsTable() {
  const q = $("#eSearch").value.trim().toLowerCase();
  const flags = (S.flags || []).map((f) => ({ kind: "flag", id: f.flag, name: f.spellings.join(" · "), category: f.category, description: f.description,
    note: f.notes, profiles: f.profiles || 0, values: f.values || [], raw: f, search: `${f.flag} ${f.spellings.join(" ")} ${f.category} ${f.description} ${f.notes}` }));
  const env = (S.env || []).map((e) => ({ kind: "env", id: e.flag, name: e.flag, category: e.category || "", description: e.description, note: e.recommended,
    profiles: 0, values: [], last: e, raw: e, search: `${e.flag} ${e.category} ${e.description} ${e.recommended}` }));
  const all = [...flags, ...env];
  const removed = all.filter((r) => r.raw.removed);
  const rows = all.filter((r) => (FLAGS.kind === "all" || r.kind === FLAGS.kind) && (!q || r.search.toLowerCase().includes(q))
    && (FLAGS.showRemoved ? r.raw.removed : !r.raw.removed));
  const shown = (k) => all.filter((r) => r.kind === k && !r.raw.removed).length;
  $("#flagCount").textContent = `${shown("flag")} flags · ${shown("env")} environment variables`;
  const toggle = $("#flagRemoved");
  toggle.hidden = !removed.length && !FLAGS.showRemoved;
  toggle.textContent = FLAGS.showRemoved ? "Back to the list" : `Show removed (${removed.length})`;
  const act = async (r, method, suffix = "") => {
    try {
      const res = await api(method, `/api/flags/${r.kind}/${encodeURIComponent(r.id)}${suffix}`);
      toast(suffix ? `Restored ${r.name}.` : res.result === "deleted" ? `Deleted ${r.name}.` : `Removed ${r.name}. Show removed brings it back.`, "ok");
      loadEnv();
    } catch (e) { fail(e); }
  };
  renderTable($("#flagTable"), [
    { key: "name", label: "Name", sort: (r) => r.name.replace(/^-+/, "").toLowerCase(), cell: (r) => h("td", {}, h("code", { class: r.kind === "env" ? "tk-env" : "tk-flag" }, r.name),
      r.raw.custom ? h("span", { class: "pill ok", style: "margin-left:6px" }, "yours") : r.raw.edited ? h("span", { class: "pill", style: "margin-left:6px", title: "You changed this row; Restore puts the original back" }, "edited") : null) },
    { key: "kind", label: "Type", sort: (r) => r.kind, cell: (r) => h("span", { class: `pill${r.kind === "env" ? " accent" : ""}` }, r.kind === "env" ? "env" : "flag") },
    { key: "category", label: "Group", cell: (r) => (r.category ? h("span", { class: "pill" }, r.category) : DASH) },
    { label: "What it does", cell: (r) => h("td", { style: "min-width:260px" }, r.description || h("span", { class: "muted" }, "no description"), r.note ? h("div", { class: "muted mono-sm" }, r.note) : null) },
    { key: "use", label: "Your use", sort: (r) => r.profiles || (r.last && r.last.last_run_at) || 0, cell: (r) => r.kind === "flag"
      ? (r.profiles || r.values.length ? h("td", {}, r.profiles ? h("div", { class: "mono-sm" }, `${r.profiles} profile${r.profiles === 1 ? "" : "s"}`) : null,
        r.values.length ? h("div", { class: "chips" }, r.values.map((v) => h("span", { class: "chip" }, v))) : null) : DASH)
      : (r.last.last_used_for ? h("td", {}, h("div", { class: "mono-sm" }, r.last.last_used_for),
        h("div", { class: "muted mono-sm" }, [r.last.last_tps ? `${num(r.last.last_tps)} t/s gen` : null, r.last.last_pps ? `${num(r.last.last_pps)} prompt` : null,
          r.last.last_run_at ? ago(r.last.last_run_at) : null].filter(Boolean).join(" · "))) : DASH) },
    { label: "", cell: (r) => h("td", { class: "actions" }, r.raw.removed
      ? btn("Restore", () => act(r, "POST", "/restore"), "sm", "refresh")
      : [iconBtn("pencil", "Edit", () => flagForm(r)),
        r.raw.edited ? iconBtn("refresh", "Restore the original text", () => act(r, "POST", "/restore")) : null,
        iconBtn("trash", r.raw.custom ? "Delete" : "Remove from the list", async () => {
          const msg = r.raw.custom ? `Delete ${r.name}? You added it, so it is gone for good.` : `Remove ${r.name} from the list? It is hidden, and Show removed brings it back.`;
          if (await confirmBox(msg, r.raw.custom ? "Delete" : "Remove")) act(r, "DELETE");
        }, "danger")]) },
  ], rows, flagSort, FLAGS.showRemoved ? "Nothing removed." : "No matches.");
}

/** Paste a command or KEY=VALUE line: every flag and variable in it that is not on the list yet is added. */
function flagImport() {
  const text = h("textarea", { rows: 4, spellcheck: "false", placeholder: "GGML_SCHED_N_COPIES=1 HIP_VISIBLE_DEVICES=0,1 HSA_ENABLE_SDMA=0 llama-server --no-warmup -lm dio" });
  modal("Paste several", h("div", { class: "stack" },
    h("p", { class: "hint", style: "margin:0" }, "A whole command, or just the variables. Each one not on the page is added with no description yet: ask the Builder's assistant to describe them, or edit each row."),
    text), [
    { label: "Cancel", run: (c) => c() },
    { label: "Add them", cls: "primary", icon: "plus", run: async (c) => {
      try {
        const r = await api("POST", "/api/flags/import", { text: text.value });
        c(); loadEnv();
        toast(r.added.length ? `Added ${r.added.join(", ")}.${r.known.length ? ` Already listed: ${r.known.join(", ")}.` : ""}` : "Everything there is already on the page.", "ok");
      } catch (e) { fail(e); }
    } }]);
}

/** Add a flag or variable (no row), or edit one. Profiles are not changed: this is the reference list. */
function flagForm(r = null) {
  const kind = h("select", { disabled: !!r }, [["flag", "llama-server flag"], ["env", "Environment variable"]].map(([v, l]) => h("option", { value: v }, l)));
  kind.value = r ? r.kind : FLAGS.kind === "env" ? "env" : "flag";
  const name = h("input", { type: "text", value: r ? r.id : "", disabled: !!r, spellcheck: "false" });
  const spell = h("input", { type: "text", value: r && r.kind === "flag" ? r.raw.spellings.join(" ") : "", placeholder: "-c --ctx-size", spellcheck: "false" });
  const cat = h("input", { type: "text", value: r ? r.category : "", placeholder: "e.g. Speed, gpu-select" });
  const desc = h("textarea", { rows: 3, placeholder: "What it does" }, r ? r.description : "");
  const note = h("textarea", { rows: 2, placeholder: "Your notes: values that work, what to watch out for" }, r ? r.note || "" : "");
  const field = (label, input, hint) => h("label", { class: "field wide" }, h("span", {}, label), input, hint ? h("span", { class: "muted mono-sm" }, hint) : null);
  const spellField = field("Spellings", spell, "Every way it can be written, short first.");
  const syncKind = () => {
    name.placeholder = kind.value === "env" ? "HIP_VISIBLE_DEVICES" : "--temp";
    spellField.hidden = kind.value !== "flag";
  };
  kind.addEventListener("change", syncKind);
  syncKind();
  modal(r ? `Edit ${r.name}` : "Add to the Flags page", h("div", { class: "fields" },
    field("Type", kind), field("Name", name, r ? "" : "For a flag, any spelling works (-c is stored as ctx-size)."), spellField,
    field("Group", cat), field("What it does", desc), field(kind.value === "env" ? "Recommended" : "Notes", note)), [
    { label: "Cancel", run: (c) => c() },
    { label: r ? "Save" : "Add", cls: "primary", run: async (close) => {
      const k = kind.value;
      const b = { category: cat.value, description: desc.value, [k === "env" ? "recommended" : "notes"]: note.value };
      if (k === "flag" && spell.value.trim()) b.spellings = spell.value;
      try {
        if (r) await api("PUT", `/api/flags/${k}/${encodeURIComponent(r.id)}`, b);
        else await api("POST", `/api/flags/${k}`, { ...b, name: name.value });
        close();
        toast(r ? "Saved." : "Added.", "ok");
        loadEnv();
      } catch (e) { fail(e); }
    } }]);
}

// ── Integrations ─────────────────────────────────────────────
function renderIntegrationsNav() {
  const st = ODY.status;
  fill($("#navIntegrations"), st && st.configured ? h("span", { class: `dot ${st.connected ? "on" : "bad"}`, title: st.connected ? "Odysseus connected" : st.error || "" }) : null);
}function commandList(cmds) {
  const table = h("table");
  renderTable(table, [
    { key: "name", label: "Name", cell: (c) => h("span", { class: "strong" }, c.name) },
    { key: "kind", label: "Kind", cell: (c) => h("span", { class: "pill" }, c.kind) },
    { label: "", cell: (c) => h("td", { class: "actions" },
      iconBtn("sliders", "Open in builder", () => openCommand(c.command, { name: c.name, base_model: c.base_model, source: `${c.source} · ${c.kind}` })),
      iconBtn("save", "Save as profile", async () => {
        try { await api("POST", "/api/profiles", { name: c.name, base_model: c.base_model, source: c.source, launch_command: c.command }); toast(`Saved “${c.name}”.`, "ok"); loadProfiles(); } catch (e) { fail(e); }
      })) },
  ], cmds, { key: null, asc: false }, "No launch commands found.");
  return h("div", { class: "table-wrap" }, table);
}
const statusLine = (ok, text) => h("div", { class: "row", style: "margin-bottom:8px; flex-wrap:nowrap; align-items:baseline" },
  h("span", { class: `dot ${ok ? "on" : "bad"}` }), h("span", { class: ok ? "" : "muted", style: "min-width:0; overflow-wrap:anywhere" }, text));
const setupHint = (lines) => h("div", { class: "stack" }, h("p", { class: "hint", style: "margin:0" }, "Not configured. Set these environment variables and restart:"),
  h("pre", { class: "code" }, lines.join("\n")));
// ── Odysseus hub ─────────────────────────────────────────────
const ODY = { status: null, area: "notes", data: {} };
const ODY_AREAS = { notes: "Notes", brain: "Brain", calendar: "Calendar", library: "Library", cookbook: "Cookbook", tasks: "Tasks", gallery: "Gallery", tools: "Tools" };
const ODY_SCOPES = { notes: "todos:read / todos:write", brain: "memory:read / memory:write", calendar: "calendar:read / calendar:write",
  library: "documents:read / documents:write", cookbook: "cookbook:read", tasks: "tasks:read / tasks:run", gallery: "gallery:read", tools: "skills:read" };

async function loadOdyStatus() {
  try { ODY.status = await api("GET", "/api/ody/status"); } catch (e) { ODY.status = { configured: false, areas: {} }; }
  renderIntegrationsNav();
  return ODY.status;
}
function renderIntegrations() {
  const st = ODY.status, o = (S.settings && S.settings.odysseus) || {};
  const url = h("input", { type: "text", value: o.url || "", placeholder: "http://odysseus:7000", spellcheck: "false" });
  const token = h("input", { type: "password", value: o.token || "", placeholder: "ody_… from Odysseus → Settings → API tokens" });
  const brain = h("input", { type: "checkbox", checked: o.brain_in_memory !== false });
  const presets = h("input", { type: "checkbox", checked: o.use_presets !== false });
  const save = async () => {
    try {
      await api("PUT", "/api/settings/odysseus", { url: url.value.trim(), token: token.value, brain_in_memory: brain.checked, use_presets: presets.checked });
      await loadSettings(); await loadOdyStatus(); renderIntegrations(); loadOdyArea(ODY.area);
      toast(ODY.status.connected ? "Connected to Odysseus." : (ODY.status.error || "Saved."), ODY.status.connected ? "ok" : "err");
    } catch (e) { fail(e); }
  };
  const chips = st && st.configured ? Object.entries(ODY_AREAS).map(([k, label]) => {
    const okA = st.areas && st.areas[k];
    const needsUpdate = !okA && ["gallery", "tasks", "tools"].includes(k) && st.connected && !st.updated;
    return h("span", { class: `pill ${okA ? "ok" : needsUpdate ? "warn" : ""}`, title: okA ? "allowed" : needsUpdate ? "this Odysseus needs the update that adds it" : `give the token ${ODY_SCOPES[k]}` },
      `${label}${okA ? "" : needsUpdate ? " · update" : " · no access"}`);
  }) : null;
  const cb = S.integrations && S.integrations.odysseus;
  // Pulling makes Argos profiles out of Odysseus' Cookbook presets. It is idempotent,
  // and it says what it could not use and why: a silent zero is what made this look
  // like it had done nothing.
  const pullOut = h("div", { style: "margin-top:10px" });
  const pullBtn = btn("Pull presets into profiles", async () => {
    pullBtn.disabled = true; pullBtn.textContent = "Pulling…";
    try {
      const r = await api("POST", "/api/ody/pull", undefined, 0);
      const rows = [];
      const add = (title, items, cls, sub) => {
        if (!items || !items.length) return;
        rows.push(h("div", { class: "grp" }, `${title} (${items.length})`));
        for (const x of items) rows.push(h("div", { class: `ody-row ${cls}` },
          h("div", { style: "min-width:0" }, h("div", { class: "t" }, x.label || ""),
            h("div", { class: "s" }, sub ? sub(x) : (x.reason || "")))));
      };
      add("New profiles", r.imported, "ok", (x) => x.model_id || "");
      add("Updated from Odysseus", r.updated, "warn", (x) => (x.renamed_from ? `renamed from ${x.renamed_from} · ` : "") + (x.model_id || ""));
      add("Already here, unchanged", r.skipped, "", (x) => x.reason);
      add("Could not be used", r.failed, "bad", (x) => x.reason);
      fill(pullOut, r.note ? h("p", { class: "hint", style: "margin:0 0 6px" }, r.note) : null, ...rows,
        ((r.imported || []).length || (r.updated || []).length)
          ? h("p", { class: "hint", style: "margin:6px 0 0" },
              "They are under Profiles now. If that page lists fewer, clear its model filter.")
          : null);
      // The Profiles page renders a cached list, so a pull has to refresh it: without
      // this the profiles exist and the page still says zero.
      await loadProfiles();
      if ((r.imported || []).length || (r.updated || []).length) {
        toast(`Pulled ${(r.imported || []).length} new and ${(r.updated || []).length} updated profile(s).`, "ok");
      } else if ((r.failed || []).length) {
        toast("Nothing could be pulled — the reasons are listed below.", "err");
      } else {
        toast("Already up to date.", "");
      }
    } catch (e) { fail(e); } finally { pullBtn.disabled = false; pullBtn.textContent = "Pull presets into profiles"; }
  }, "sm", "download");

  fill($("#oConn"),
    h("div", { class: "card-head" }, h("h2", {}, "Connection"), h("span", { class: "spacer" }),
      st && st.configured ? h("span", { class: `pill ${st.connected ? "ok" : "bad"}` }, st.connected ? "connected" : "not connected") : null),
    h("div", { class: "fields" },
      h("label", { class: "field" }, h("span", {}, "Odysseus URL"), url),
      h("label", { class: "field" }, h("span", {}, "API token"), token),
      h("label", { class: "check wide" }, brain, "Let the assistant's memory include Odysseus' Brain"),
      h("label", { class: "check wide" }, presets, "Use Odysseus' saved Cookbook presets as models")),
    h("div", { class: "row", style: "margin-top:10px" }, btn("Save & connect", save, "primary sm", "save"),
      pullBtn,
      st && st.error ? h("span", { class: "hint", style: "margin:0" }, st.error) : null),
    pullOut,
    chips ? h("div", { class: "chips", style: "margin-top:10px" }, chips) : null,
    h("p", { class: "hint" }, "Make the token in Odysseus → Settings → API tokens with the scopes for what you want here: ",
      Object.values(ODY_SCOPES).join(", "), ". Gallery, tasks and tools need the Odysseus update that adds them to its API."),
    cb && cb.configured ? h("p", { class: "hint" }, cb.ok ? `Cookbook presets from Odysseus: ${cb.commands.length}. They show up under Import in the builder and are served to the engine.` : `Cookbook presets: ${cb.error}`) : null,
    st && st.connected && st.capabilities === false ? h("p", { class: "hint" }, "This Odysseus does not list its capabilities, so Argos tried each area. Anything it lacks is simply left out.") : null);
  loadOdyArea(ODY.area);
}
function odyRow(main, sub, actions) {
  return h("div", { class: "ody-row" }, h("div", { class: "ody-main" }, h("div", { class: "cell-main" }, main), sub ? h("div", { class: "cell-sub" }, sub) : null),
    actions ? h("div", { class: "row nowrap" }, actions) : null);
}
function odyForm(fields, label, send) {
  const inputs = fields.map((f) => (f.type === "textarea" ? h("textarea", { rows: 3, placeholder: f.ph || "" }) : h("input", { type: f.type || "text", placeholder: f.ph || "" })));
  const go = async () => {
    const vals = Object.fromEntries(fields.map((f, i) => [f.k, inputs[i].value]));
    try { await send(vals); inputs.forEach((x) => { x.value = ""; }); toast("Sent to Odysseus.", "ok"); loadOdyArea(ODY.area); } catch (e) { fail(e); }
  };
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, label)),
    h("div", { class: "fields" }, fields.map((f, i) => h("label", { class: `field${f.wide ? " wide" : ""}` }, h("span", {}, f.label), inputs[i]))),
    h("div", { class: "row end", style: "margin-top:8px" }, btn("Send", go, "primary sm", "arrow-up")));
}
async function loadOdyArea(area) {
  ODY.area = area;
  const el = $(`#oArea-${area}`);
  if (!el) return;
  const st = ODY.status;
  if (!st || !st.configured) return fill(el, h("div", { class: "card" }, h("div", { class: "empty" }, "Connect Odysseus above.")));
  if (!st.areas[area]) return fill(el, h("div", { class: "card" }, h("div", { class: "empty" },
    ["gallery", "tasks", "tools"].includes(area) && !st.updated ? "This Odysseus does not offer this to API tokens yet. It needs the update that adds gallery, tasks and tools."
      : `The API token does not allow this. Give it ${ODY_SCOPES[area]} in Odysseus.`)));
  fill(el, h("div", { class: "empty" }, "Loading…"));
  let d;
  try { d = await api("GET", `/api/ody/${area}`); } catch (e) { return fill(el, h("div", { class: "card" }, h("div", { class: "empty" }, e.message))); }
  const w = st.writable || {};
  const list = (items, row, empty) => h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, `${ODY_AREAS[area]} (${items.length})`)),
    items.length ? h("div", { class: "ody-list" }, items.map(row)) : h("div", { class: "empty" }, empty));
  const when = (v) => (v ? new Date(v).toLocaleString() : "");
  if (area === "notes") {
    fill(el, w.notes ? odyForm([{ k: "title", label: "Title" }, { k: "content", label: "Text", type: "textarea", wide: true }], "New note", (v) => api("POST", "/api/ody/notes", v)) : null,
      h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Notes")), h("pre", { class: "pre" }, d.text || "No notes.")));
  } else if (area === "brain") {
    fill(el, w.brain ? odyForm([{ k: "text", label: "Something to remember", wide: true }, { k: "category", label: "Kind", ph: "fact" }], "Teach the Brain", (v) => api("POST", "/api/ody/brain", v)) : null,
      list(d.items, (m) => odyRow(m.text || m.content || JSON.stringify(m), [m.category, when(m.created_at)].filter(Boolean).join(" · ")), "The Brain is empty."));
  } else if (area === "calendar") {
    fill(el, w.calendar ? odyForm([{ k: "summary", label: "Title" }, { k: "start", label: "Starts", type: "datetime-local" }, { k: "end", label: "Ends", type: "datetime-local" },
      { k: "description", label: "Details", type: "textarea", wide: true }], "New event", (v) => api("POST", "/api/ody/calendar", v)) : null,
      list(d.items, (e) => odyRow(e.summary || e.title || "event", [when(e.dtstart || e.start), e.location].filter(Boolean).join(" · ")), "No events from a week ago to a month ahead."));
  } else if (area === "library") {
    fill(el, w.library ? odyForm([{ k: "title", label: "Title" }, { k: "content", label: "Content (markdown)", type: "textarea", wide: true }], "New document", (v) => api("POST", "/api/ody/library", v)) : null,
      list(d.items, (x) => odyRow(x.title || "untitled", [x.language, when(x.updated_at || x.created_at)].filter(Boolean).join(" · ")), "The library is empty."));
  } else if (area === "cookbook") {
    const hidden = d.hidden || [];
    fill(el, list(d.items, (p) => odyRow(p.name || "preset", p.cmd ? p.cmd.slice(0, 160) : p.model,
      p.cmd ? [btn("Open in builder", () => openCommand(p.cmd, { name: p.name || "", source: "odysseus" }), "sm", "sliders"),
        btn("Delete", () => deleteOdyPreset(p.name || "", p.cmd, () => loadOdyArea("cookbook")), "sm danger", "trash")] : null), "No cookbook presets."),
      hidden.length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, `Deleted here (${hidden.length})`), h("span", { class: "spacer" }),
        h("span", { class: "hint" }, "kept out of pulls and the engine; Show again lets the next pull bring it back")),
      h("div", { class: "ody-list" }, hidden.map((x) => odyRow(x.name || "preset", x.cmd.slice(0, 160),
        btn("Show again", async () => {
          try { await api("DELETE", "/api/ody/presets/hidden", { cmd: x.cmd }); toast(`“${x.name || "preset"}” is back in the sync.`, "ok"); } catch (e) { fail(e); }
          loadOdyArea("cookbook");
        }, "sm ghost"))))) : null,
      (d.servers || []).length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Servers")), h("div", { class: "chips" }, d.servers.map((x) => h("span", { class: "chip" }, x.host || x.name || JSON.stringify(x))))) : null);
  } else if (area === "tasks") {
    fill(el, list(d.items, (t) => odyRow(t.name || t.title || t.id, [t.status, t.schedule || t.cron, t.last_run_at ? `last ${when(t.last_run_at)}` : ""].filter(Boolean).join(" · "),
      w.tasks ? btn("Run now", async () => { try { await api("POST", `/api/ody/tasks/${encodeURIComponent(t.id)}/run`); toast(`Started “${t.name || t.id}”.`, "ok"); } catch (e) { fail(e); } }, "sm", "play") : null), "No scheduled tasks."));
  } else if (area === "gallery") {
    const base = (S.settings.odysseus.url || "").replace(/\/$/, "");
    fill(el, list(d.items, (g) => odyRow(g.filename || g.name || g.id, [g.tags, g.model, when(g.created_at)].filter(Boolean).join(" · "),
      base ? h("a", { class: "btn sm ghost", href: `${base}/gallery`, target: "_blank", rel: "noopener" }, "Open in Odysseus") : null), "No images."));
  } else {
    fill(el, list(d.items, (t) => odyRow(t.name || t.id, [t.category, t.description].filter(Boolean).join(" · ")), "No tools."));
  }
}

// Deleting an Odysseus preset: gone from Odysseus when it allows it, and kept out of Argos either way, so the
// next pull or engine refresh cannot bring it back.
async function deleteOdyPreset(name, cmd, done) {
  if (!(await confirmBox(`Delete the Odysseus preset “${name || "preset"}”? It is deleted in Odysseus too, and kept out of later pulls.`))) return;
  try {
    const r = await api("POST", "/api/ody/presets/delete", { name, cmd });
    toast(`Deleted “${name || "preset"}”: ${r.odysseus || "kept out of Argos"}.`, "ok");
  } catch (e) { fail(e); }
  done?.();
}

/** The builder's Odysseus button: send the saved preset as a note, a Brain fact, a document or a calendar reminder. */
async function sendToOdysseus() {
  if (!B.profileId) return toast("Save the preset first.", "err");
  if (!ODY.status) await loadOdyStatus();
  const st = ODY.status;
  if (!st.configured || !st.connected) return toast(st.error || "Connect Odysseus first (the Odysseus page).", "err");
  const when = h("input", { type: "datetime-local" });
  const go = (what, extra = {}) => async (close) => {
    try { await api("POST", "/api/ody/send", { profile_id: B.profileId, what, ...extra }, 0); toast(`Sent to Odysseus as a ${what}.`, "ok"); close(); } catch (e) { fail(e); }
  };
  const w = st.writable || {};
  modal("Send this preset to Odysseus", h("div", { class: "stack" },
    h("p", { class: "hint", style: "margin:0" }, "Sends the launch command and, when there is any, the speeds measured for each launch config of this model."),
    h("label", { class: "field" }, h("span", {}, "Reminder time (for a calendar event)"), when)), [
    w.notes ? { label: "Note", icon: "file-text", run: go("note") } : null,
    w.brain ? { label: "Remember in Brain", icon: "database", run: go("brain") } : null,
    w.library ? { label: "Library document", icon: "file-code", run: go("document") } : null,
    w.calendar ? { label: "Calendar reminder", icon: "plus", run: (c) => go("event", when.value ? { start: when.value } : {})(c) } : null,
    { label: "Cancel", run: (c) => c() }].filter(Boolean));
}

// ── Models: library + prefabs ────────────────────────────────
// binary units throughout: VRAM, the Schedule and the engine all count in GiB, so file sizes do too
const GB = 2 ** 30;
const size = (b) => (b >= GB ? `${(b / GB).toFixed(b >= 10 * GB ? 0 : 2)} GiB` : `${Math.max(1, Math.round(b / 2 ** 20))} MiB`);
const librarySort = { key: null, asc: true };

async function loadLibrary() {
  try { S.library = await api("GET", "/api/library"); } catch (e) { fail(e); return; }
  try { ML.groups = (await api("GET", "/api/library/groups")).groups; } catch (e) { /* groups are optional */ }
  try { ML.listed = new Set((await api("GET", "/api/library/listed")).listed); } catch (e) { ML.listed = new Set(); }
  try { ML.publicList = await api("GET", "/api/library/public-list"); } catch (e) { ML.publicList = null; }
  try { ML.listNames = await api("GET", "/api/library/list-names"); } catch (e) { ML.listNames = null; }
  renderPublicList();
  $("#navModels").textContent = S.library.models.length || "";
  fillProfileSelect();
  if (S.view === "models") renderLibrary();
}
// what apps (Hermes, Codex, LiteLLM...) see in /v1/models: how profiles are named, and which base models show
function renderPublicList() {
  const box = $("#mPublic");
  if (!box) return;
  const P = ML.publicList;
  if (!P || P.reachable === false) return fill(box, h("span", { class: "hint", style: "margin:0" }, "What apps see: the engine is not reachable."));
  const pick = (key, opts, title) => {
    const sel = h("select", { title }, opts.map(([v, l]) => h("option", { value: v, selected: P[key] === v }, l)));
    sel.addEventListener("change", async () => {
      try { ML.publicList = { ...P, ...(await api("PUT", "/api/library/public-list", { [key]: sel.value })) }; renderPublicList();
        toast("Saved. LiteLLM keeps its copy of the list for a few minutes; restart it to see the change now.", "ok"); } catch (e) { fail(e); }
    });
    return sel;
  };
  fill(box, h("span", { class: "hint", style: "margin:0" }, "What apps see:"),
    pick("names", [["label", "profiles by their own name"], ["full", "profiles as model--profile"]],
      "How a profile is named in the list apps get. Either name works when an app calls it."),
    pick("bases", [["profiles", "only profiles (hide models)"], ["unprofiled", "profiles, plus models with no profile"], ["all", "profiles and every model"]],
      "Which base models apps see. Models without a profile shown here can also be called. A single model can also be shown from its ⋯ menu."),
    listNamesPicker());
}
// how names in /v1/models carry their grouping: plain, family/name, or server/family/model/profile (a tree)
function listNamesPicker() {
  const L = ML.listNames;
  if (!L) return null;
  const sel = h("select", { "aria-label": "Grouping in names", title: "OpenAI's /v1/models list is flat: there is no field for folders. Apps group by the parts before a /, so the grouping goes in the name. The plain name still works either way." },
    [["folders", "folders: server/family/profile (default)"], ["tree", "folders with the model: server/family/model/profile"], ["family", "family/ in front (qwen/…)"], ["plain", "plain names, no folders"]].map(([v, l]) => h("option", { value: v, selected: L.mode === v }, l)));
  sel.addEventListener("change", async () => {
    try { ML.listNames = { ...L, ...(await api("PUT", "/api/library/list-names", { mode: sel.value })) }; renderPublicList();
      toast(sel.value === "folders" ? "Names are now folders: llamacpp-rocm/gemma/<profile>. Odysseus and Hermes Studio show them as folders; the old names still work."
        : sel.value === "tree" ? "Names are now folders: llamacpp-rocm/gemma/<model>/<profile>. The old names still work." : "Saved. The old names still work.", "ok"); }
    catch (e) { fail(e); }
  });
  const rename = L.mode === "plain" || !(L.found || []).length ? null : h("details", { class: "inline" },
    h("summary", { class: "hint" }, "server names"),
    ...(L.found || []).map((name) => {
      const input = h("input", { type: "text", value: (L.servers || {})[name] || "", placeholder: name, "aria-label": `Name apps see for ${name}`, style: "width:14em" });
      input.addEventListener("change", async () => {
        const servers = { ...(L.servers || {}), [name]: input.value.trim() };
        try { ML.listNames = { ...L, ...(await api("PUT", "/api/library/list-names", { servers })) }; toast("Saved.", "ok"); renderPublicList(); }
        catch (e) { fail(e); }
      });
      return h("label", { class: "mono-sm", style: "display:block" }, `${name} → `, input);
    }));
  return h("span", {}, sel, rename);
}
async function editModel(m) {
  if (!(await leaveOk())) return;
  const ps = presetsFor(m.id);
  if (ps.length) openProfile(ps[0]); else openPrefab(m);
}
async function openPrefab(m, launchIt = false) {
  try {
    const res = await api("POST", "/api/library/prefab", { path: m.path });
    if (launchIt) launch(res.command, m.name, "");
    else openCommand(res.command, { name: "", base_model: m.name, source: "prefab" });
  } catch (e) { fail(e); }
}
// The library is a tree: grouped by kind, family (all Qwen together), folder, or your own groups, and every group
// collapses. Where you left it (grouping, closed groups) is remembered in this browser.
// grouped by name (Qwen, Gemma, …) with every group closed until opened
const ML = { groups: [], by: "family", g: openGroups("argos.models.open"), files: new Set() /* models expanded to their files */, listed: new Set() /* base models shown to apps */ };
try { ML.by = localStorage.getItem("argos.models.groupby") || "family"; } catch (e) { /* private window: defaults */ }
const mlSave = () => { try { localStorage.setItem("argos.models.groupby", ML.by); } catch (e) { /* ignore */ } };
/** The Kind column: a model with MTP layers inside it, or with an MTP head beside it, is still a chat model. */
const kindLabel = (m) => (m.kind === "mtp" ? "chat+mtp" : (m.mtp_head || []).length && ["chat", "vision"].includes(m.kind) ? `${m.kind}+mtp` : m.kind);
const KIND_GROUPS = [["chat", "Chat"], ["vision", "Vision"], ["mtp", "Chat + MTP"], ["classifier", "Classifier (/v1/systemone)"], ["embedding", "Embedding"], ["reranker", "Reranker"], ["audio", "Audio"], ["image", "Image"]];
const cap1 = (s) => (s ? s.charAt(0).toUpperCase() + s.slice(1) : s);

/** "Qwen" for qwen3.6-35b…, "Hermes" for NousResearch_Hermes-4…, the folder for audio/image models. */
function modelFamily(m) {
  // by the model's name, for audio and image models too (their folder can be a Hugging Face snapshot hash)
  let n = m.name.replace(/^[A-Z][A-Za-z0-9]*_(?=[A-Za-z])/, "").toLowerCase().replace(/^(mtp|mmproj|draft)[-_]/, "");
  return cap1((n.match(/^[a-z]+/) || [m.kind])[0]);
}
function myGroupOf(m) { return ML.groups.find((g) => g.models.includes(m.id)); }
const ownerOf = (m) => (m.origin && m.origin.owner) || "";
const repoOf = (m) => (m.origin && m.origin.repo) || "";
const tagsOf = (m) => (m.tags || []).join(" · ");
function libraryGroupOf(m) {
  if (ML.by === "owner") { const o = ownerOf(m); return { key: o ? `o:${o.toLowerCase()}` : "o:", label: o || "Owner unknown" }; }
  if (ML.by === "version") { const t = tagsOf(m) || "not known"; return { key: `v:${t}`, label: cap1(t) }; }
  if (ML.by === "kind") { const k = KIND_GROUPS.find(([v]) => v === m.kind); return { key: `k:${m.kind}`, label: k ? k[1] : cap1(m.kind) }; }
  if (ML.by === "family") { const f = modelFamily(m); return { key: `f:${f}`, label: f }; }
  if (ML.by === "folder") return { key: `d:${m.dir}`, label: m.dir === "." ? "(top of the models folder)" : m.dir };
  if (ML.by === "pc") {
    // which PC has the file: this machine only, this machine and a node, or only a node (it runs there)
    const on = m.on || ["local"], others = on.filter((n) => n !== "local");
    if (!others.length) return { key: "p:0", label: "This machine only" };
    return on.includes("local") ? { key: `p:1:${others.join(",")}`, label: `This machine and ${others.join(", ")}` }
      : { key: `p:2:${others.join(",")}`, label: `Only on ${others.join(", ")}` };
  }
  const g = myGroupOf(m);
  return g ? { key: `g:${g.name}`, label: g.name } : { key: "g:", label: "Ungrouped" };
}
function libraryGroupOrder(a, b) {
  if (ML.by === "kind") return KIND_GROUPS.findIndex(([v]) => `k:${v}` === a.key) - KIND_GROUPS.findIndex(([v]) => `k:${v}` === b.key);
  if (ML.by === "pc") return a.key.localeCompare(b.key);
  if (ML.by === "owner" && (a.key === "o:") !== (b.key === "o:")) return a.key === "o:" ? 1 : -1;
  if (ML.by === "mine") {
    const i = (g) => (g.key === "g:" ? 1e6 : ML.groups.findIndex((x) => `g:${x.name}` === g.key));
    return i(a) - i(b);
  }
  return a.label.localeCompare(b.label, undefined, { numeric: true, sensitivity: "base" });
}
async function saveGroups(groups, msg) {
  try {
    ML.groups = (await api("PUT", "/api/library/groups", { groups })).groups;
    if (msg) toast(msg, "ok");
    renderLibrary();
  } catch (e) { fail(e); }
}
/** Put the models into groups by family (Qwen, Gemma, …). Models already in one of your groups stay where they are. */
function autoGroup() {
  const lib = S.library;
  const all = [...lib.models, ...(lib.media || [])];
  const groups = ML.groups.map((g) => ({ name: g.name, models: [...g.models] }));
  let moved = 0;
  for (const m of all) {
    if (myGroupOf(m)) continue;
    const f = modelFamily(m);
    let g = groups.find((x) => x.name.toLowerCase() === f.toLowerCase());
    if (!g) { g = { name: f, models: [] }; groups.push(g); }
    g.models.push(m.id);
    moved++;
  }
  ML.by = "mine"; mlSave();
  saveGroups(groups, moved ? `Grouped ${moved} model${moved === 1 ? "" : "s"} by name.` : "Every model is already in a group.");
}
function newGroupBox(m = null) {
  const name = h("input", { type: "text", placeholder: "e.g. Daily drivers", spellcheck: "false" });
  const existing = h("select", {}, [h("option", { value: "" }, "a new group…"), ...ML.groups.map((g) => h("option", { value: g.name }, g.name))]);
  const sync = () => { name.disabled = !!existing.value; };
  existing.addEventListener("change", sync);
  const body = m ? h("div", { class: "fields" },
    h("label", { class: "field wide" }, h("span", {}, "Group"), existing),
    h("label", { class: "field wide" }, h("span", {}, "New group name"), name))
    : h("div", { class: "fields" }, h("label", { class: "field wide" }, h("span", {}, "Name"), name));
  modal(m ? `Move ${m.name}` : "New group", body, [
    { label: "Cancel", run: (c) => c() },
    { label: m ? "Move" : "Create", cls: "primary", run: (close) => {
      const target = (m && existing.value) || name.value.trim();
      if (!target) return toast("Type a name for the group.", "err");
      const groups = ML.groups.map((g) => ({ name: g.name, models: g.models.filter((x) => !m || x !== m.id) }));
      let g = groups.find((x) => x.name.toLowerCase() === target.toLowerCase());
      if (!g) { g = { name: target, models: [] }; groups.push(g); }
      if (m) g.models.push(m.id);
      close();
      ML.by = "mine"; mlSave();
      saveGroups(groups, m ? `Moved ${m.name} to ${g.name}.` : `Made the group ${g.name}. Move models into it with ⋯.`);
    } }]);
  setTimeout(() => (m && ML.groups.length ? existing : name).focus(), 30);
}
async function deleteModel(m) {
  let info;
  try { info = await api("POST", "/api/library/delete/check", { path: m.path }); } catch (e) { return fail(e); }
  const withProj = h("input", { type: "checkbox" });
  const body = h("div", { class: "stack" },
    h("p", { style: "margin:0" }, `Delete ${m.name} (${size(info.size)}) from the models folder? This removes the file${info.files.length > 1 ? "s" : ""} from disk and cannot be undone.`),
    h("pre", { class: "pre", style: "max-height:140px" }, info.files.join("\n")),
    info.profiles.length ? h("p", { class: "hint", style: "margin:0;color:var(--warn)" },
      `${info.profiles.length} profile${info.profiles.length === 1 ? " uses" : "s use"} it and will stop working until the file is back: ${info.profiles.join(", ")}.`) : null,
    info.mmproj.length ? h("label", { class: "check" }, withProj, `Also delete its vision projector (${info.mmproj.map((p) => p.split(/[\\/]/).pop()).join(", ")})`) : null);
  modal("Delete model", body, [
    { label: "Cancel", run: (c) => c() },
    { label: "Delete", cls: "danger", icon: "trash", run: async (close) => {
      close();
      try {
        const r = await api("POST", "/api/library/delete", { path: m.path, with_mmproj: withProj.checked });
        toast(r.problems.length ? `Deleted ${r.removed.length} file(s); ${r.problems[0]}` : `Deleted ${m.name}.`, r.problems.length ? "err" : "ok");
      } catch (e) { fail(e); }
      loadLibrary();
    } }]);
}
function renameModel(m) {
  const input = h("input", { type: "text", value: m.name, style: "width:100%" });
  modal(`Rename ${m.file_name || m.name}`, h("div", {},
    h("p", { class: "hint", style: "margin-top:0" }, "Changes the name shown here and the group it falls in. The file on disk, its id and its profiles stay the same. Empty: back to the name from the file."),
    input), [
    { label: "Cancel", run: (c) => c() },
    { label: "Rename", cls: "primary", run: async (c) => {
      c();
      try { await api("PUT", `/api/library/names/${encodeURIComponent(m.id)}`, { name: input.value.trim() }); await loadLibrary(); toast("Renamed.", "ok"); } catch (e) { fail(e); }
    } }]);
  setTimeout(() => { input.focus(); input.select(); }, 30);
}
function modelMenu(btnEl, m) {
  const g = myGroupOf(m);
  popMenu(btnEl, [
    { label: "Rename…", icon: "pencil", run: () => renameModel(m) },
    { label: "Move to group…", icon: "layers", run: () => newGroupBox(m) },
    { label: "Set where it came from…", icon: "download", run: () => setOrigin(m) },
    m.listed_only || m.remote ? null : { label: "Helpers (vision, MTP)…", icon: "plug", run: () => helpersBox(m) },
    m.listed_only ? null : ML.listed.has(m.id)
      ? { label: "Hide the base model from apps", icon: "x", run: () => setListed(m, false) }
      : { label: "Show the base model to apps", icon: "plug", run: () => setListed(m, true) },
    g ? { label: `Take out of ${g.name}`, icon: "x", run: () => saveGroups(ML.groups.map((x) => ({ name: x.name, models: x.models.filter((id) => id !== m.id) }))) } : null,
    m.remote ? null : { label: "Delete from disk…", icon: "trash", danger: true, run: () => deleteModel(m) },
  ]);
}

const VERSION_HELP = {
  standard: "Nothing in its name says it was abliterated, uncensored, fine-tuned or made with a special quant method.",
  abliterated: "Edited so it refuses less (abliterated).", uncensored: "Its publisher calls it uncensored.",
  "GSQ-RCO quant": "Quantized with the GSQ-RCO method.", "fine-tune": "Trained further from another model (named under it).",
  "has MTP": "Multi-token prediction, inside the file or beside it.", "draft model": "A small helper that drafts tokens for a bigger model.",
};
/** The page the file came from and the model it was made from, as whole links that wrap. */
function originLinks(m) {
  const o = m.origin || {};
  const link = (label, url, text) => h("div", { class: "origin-link" }, h("span", { class: "muted" }, label),
    h("a", { href: url, target: "_blank", rel: "noreferrer" }, text));
  return [o.url ? link("from ", o.url, o.url.replace(/^https?:\/\//, "")) : null,
    o.base_url ? link("made from ", o.base_url, o.base) : null];
}
/** Who published the file, and how sure that is. */
function ownerCell(m) {
  const o = m.origin || {};
  const sure = { cache: "certain", downloaded: "certain", matched: "checked", likely: "likely", hand: "set by you", file: "file says", guess: "guess", unknown: "" }[o.how] || "";
  if (!o.owner) return h("button", { class: "btn sm ghost", title: `${o.detail || ""}. Click to set it.`, onclick: () => setOrigin(m) }, "unknown · set");
  return h("div", { title: o.detail || "" }, h("div", { class: "strong" }, o.owner),
    h("div", { class: `mono-sm ${o.how === "guess" ? "origin-guess" : "muted"}` }, sure));
}
function setOrigin(m) {
  const input = h("input", { type: "text", value: repoOf(m) || ownerOf(m), placeholder: "https://huggingface.co/owner/name", style: "width:100%" });
  modal(`Where ${m.name} came from`, h("div", {},
    h("p", { class: "hint", style: "margin-top:0" }, "Paste its Hugging Face link, or owner/name, or only the owner. Empty forgets what you set. No file is touched."),
    input), [
    { label: "Cancel", run: (c) => c() },
    { label: "Save", cls: "primary", run: async (c) => {
      try { await api("PUT", `/api/library/origin/${encodeURIComponent(m.id)}`, { value: input.value.trim() }); c(); await loadLibrary(); renderLibrary(); toast("Saved.", "ok"); } catch (e) { fail(e); }
    } }]);
  setTimeout(() => { input.focus(); input.select(); }, 30);
}
/** Look up the models that have no page yet, one at a time, on Hugging Face. */
function findOriginsButton(all) {
  if (ML.finding) return h("span", { class: "hint", style: "margin:0" }, `Checking Hugging Face: ${ML.finding}`);
  const todo = all.filter((m) => !m.listed_only && !["cache", "downloaded", "matched", "likely", "hand"].includes((m.origin || {}).how));
  if (!todo.length) return null;
  const b = btn(`Find where ${todo.length} came from`, async () => {
    let found = 0, missed = 0, error = "";
    for (let i = 0; i < todo.length; i++) {
      ML.finding = `${i + 1} of ${todo.length}`;
      renderLibrary();
      try {
        const r = await api("POST", "/api/library/origin/find", { path: todo[i].path, fresh: i === 0 });
        r.found ? found++ : missed++;
      } catch (e) { error = e.message; break; }
    }
    ML.finding = "";
    await loadLibrary(); renderLibrary();
    toast(error ? `Stopped: ${error}` : `Found ${found}.${missed ? ` ${missed} are not on Hugging Face as these exact files.` : ""}`, error ? "err" : "ok");
  }, "sm", "search");
  b.title = "Searches Hugging Face for each file's name. Proven by a download record or checksum shows as checked; name and size alone as likely.";
  return b;
}

/** Apps (Hermes, Codex, your own) see the profiles in the model list, by their names, not the bare models found on
 * disk. One can be shown, and called, as it is. */
async function setListed(m, on) {
  try {
    ML.listed = new Set((await api("PUT", `/api/library/listed/${encodeURIComponent(m.id)}`, { listed: on })).listed);
    toast(on ? `Apps now see ${m.id} in the model list.` : `${m.id} is hidden from apps again; its profiles are still listed.`, "ok");
    renderLibrary();
  } catch (e) { fail(e); }
}

/** The files added onto a model's command: its vision projector (--mmproj) and its MTP head. Automatic is the one
 * beside it (or named like it, for an MTP head); a file picked here, or none, is kept in the models folder. */
async function helpersBox(m) {
  let files;
  try { files = (await api("GET", "/api/library/helpers")).files; } catch (e) { return fail(e); }
  const root = (S.library && S.library.models_dir) || "";
  const rel = (p) => (p && root && p.startsWith(root) ? p.slice(root.length).replace(/^[\\/]/, "") : p || "");
  const byHand = new Set(m.helpers_by_hand || []);
  const found = m.helper_matches || {};
  const pick = (which, list, now) => {
    // the files matched to this model first; every other one is still there, for a file named otherwise
    const mine = (found[which] || []).map(rel), rest = list.filter((f) => !mine.includes(f));
    const opts = (files) => files.map((f) => h("option", { value: f }, f));
    const sel = h("select", {}, h("option", { value: "@auto" }, `Automatic${!byHand.has(which) && now ? ` (now ${now.split(/[\\/]/).pop()})` : !byHand.has(which) ? " (none found)" : ""}`),
      h("option", { value: "" }, "None"),
      mine.length ? h("optgroup", { label: mine.length > 1 ? `Matches this model (${mine.length}, first one used)` : "Matches this model" }, opts(mine)) : null,
      rest.length ? h("optgroup", { label: "Other files in the models folder" }, opts(rest)) : null);
    sel.value = byHand.has(which) ? rel(now) : "@auto";
    return sel;
  };
  const vis = pick("mmproj", files.mmproj, (m.mmproj || [])[0]);
  const mtp = pick("mtp", files.mtp, (m.mtp_head || [])[0]);
  const tmpl = (S.settings && S.settings.prefab) || {};
  modal(`Helpers for ${m.name}`, h("div", { class: "stack" },
    h("p", { class: "hint", style: "margin:0" }, "Files added onto this model's command when Argos builds it (a new profile, the prefab). Automatic finds one in the model's own folder; an MTP head can also be anywhere under the models folder if it is named like the model."),
    h("label", { class: "field" }, h("span", {}, "Vision projector (--mmproj)"), vis),
    h("label", { class: "field" }, h("span", {}, "MTP head (a small …mtp….gguf with the model's multi-token-prediction layers)"), mtp),
    h("p", { class: "hint", style: "margin:0" }, "An MTP head is added as ", h("code", {}, tmpl.mtp_args || "-md {file} --spec-type draft-mtp --spec-draft-n-max 3"),
      tmpl.mtp_env ? [" with ", h("code", {}, tmpl.mtp_env)] : null, ". Change that for your llama.cpp build in Settings → Prefab (MTP head arguments)."),
    files.mtp.length ? null : h("p", { class: "hint", style: "margin:0" }, "No MTP heads found: a head is a GGUF with \"mtp\" in its name and only a few layers. A whole model with its MTP layers inside stays a model.")), [
    { label: "Cancel", run: (c) => c() },
    { label: "Save", cls: "primary", icon: "save", run: async (c) => {
      const v = (sel) => (sel.value === "@auto" ? null : sel.value);
      try {
        await api("PUT", "/api/library/helpers", { path: m.path, mmproj: v(vis), mtp: v(mtp) });
        c(); toast("Saved. New profiles and the prefab use them; existing profiles keep their own command.", "ok");
        await loadLibrary(); renderLibrary();
      } catch (e) { fail(e); }
    } }]);
}

function renderLibrary() {
  const lib = S.library;
  if (!lib) return;
  $("#mSub").textContent = `Every model in ${lib.models_dir}${(lib.machines || []).length ? ` and on ${lib.machines.join(", ")} (GPU nodes)` : ""}. GGUFs get a ready-made prefab command; audio and image models are listed so you can see what you have. Apps only see the profiles you make (by their names); ⋯ → Show the base model to apps lists a model as it is.`;
  const q = $("#mSearch").value.trim().toLowerCase();
  const media = lib.media || [];
  const all = [...lib.models, ...media];
  const rows = all.filter((m) => !q || `${m.name} ${m.dir} ${(m.on || []).join(" ")} ${m.kind} ${kindLabel(m)} ${m.task || ""} ${m.quant} ${m.format || ""} ${modelFamily(m)} ${(myGroupOf(m) || {}).name || ""} ${ownerOf(m)} ${repoOf(m)} ${tagsOf(m)}`.toLowerCase().includes(q));
  // with no column picked, like sits with like: by owner, then version, then name
  rows.sort((a, b) => (ownerOf(a) || "\uffff").localeCompare(ownerOf(b) || "\uffff", undefined, { sensitivity: "base" })
    || tagsOf(a).localeCompare(tagsOf(b)) || a.name.localeCompare(b.name, undefined, { numeric: true }));
  const audio = media.filter((m) => m.kind === "audio").length, image = media.length - audio;
  $("#mCount").textContent = [`${lib.models.length} model${lib.models.length === 1 ? "" : "s"}`, audio ? `${audio} audio` : null, image ? `${image} image` : null].filter(Boolean).join(" · ");

  // grouping controls
  const by = h("select", { title: "Group the list", "aria-label": "Group by" }, [["owner", "Group: owner (who published it)"], ["version", "Group: version (abliterated, GSQ-RCO…)"], ["kind", "Group: kind"], ["family", "Group: name (Qwen, Gemma…)"], ["folder", "Group: folder"],
    ["pc", "Group: PC"], ["mine", "Group: my groups"], ["none", "No groups"]].map(([v, l]) => h("option", { value: v }, l)));
  by.value = ML.by;
  by.addEventListener("change", () => { ML.by = by.value; mlSave(); renderLibrary(); });
  const keys = () => [...new Set(rows.map((m) => libraryGroupOf(m).key))];
  fill($("#mGroupBar"), by, findOriginsButton(all),
    ML.by !== "none" ? [btn("Collapse all", () => { ML.g.closeAll(); renderLibrary(); }, "sm ghost"),
      btn("Expand all", () => { ML.g.openAll(keys()); renderLibrary(); }, "sm ghost")] : null,
    h("span", { class: "spacer" }),
    btn("Auto group", autoGroup, "sm", "layers"), btn("New group", () => newGroupBox(), "sm ghost", "plus"));

  const empty = !lib.exists
    ? h("span", {}, `The models folder ${lib.models_dir} does not exist. Mount your GGUF folder there (e.g. `, h("b", {}, "-v /path/to/LLMBin:/app/models"), ") or change it in Settings.")
    : all.length ? "No models match." : h("span", {}, "No .gguf files yet. Get one from the ", h("b", {}, "Download"), " tab.");
  const groupOpts = ML.by === "none" ? {} : {
    group: libraryGroupOf, groupOrder: libraryGroupOrder, collapsed: q ? ALL_OPEN : ML.g.collapsed,
    onToggle: (k) => { ML.g.toggle(k); renderLibrary(); },
    groupExtra: (g) => {
      const total = g.rows.reduce((a, m) => a + (m.total_size || m.size || 0), 0);
      const mine = ML.by === "mine" && g.key !== "g:" ? ML.groups.find((x) => `g:${x.name}` === g.key) : null;
      return [h("span", { class: "group-meta" }, size(total)), mine ? h("span", { class: "group-actions" },
        iconBtn("pencil", "Rename group", () => {
          const name = h("input", { type: "text", value: mine.name });
          modal("Rename group", h("label", { class: "field wide" }, h("span", {}, "Name"), name), [{ label: "Cancel", run: (c) => c() },
            { label: "Rename", cls: "primary", run: (c) => { c(); saveGroups(ML.groups.map((x) => (x === mine ? { ...x, name: name.value.trim() || x.name } : x))); } }]);
        }, "ghost"),
        iconBtn("x", "Remove the group (its models stay, ungrouped)", async () => {
          if (await confirmBox(`Remove the group ${mine.name}? Its ${mine.models.length} model(s) stay in the library, ungrouped.`, "Remove group")) saveGroups(ML.groups.filter((x) => x !== mine));
        }, "ghost")) : null];
    },
  };
  renderTable($("#mTable"), [
    { key: "name", label: "Model", cell: (m) => h("td", { class: "model-cell", title: m.path },
      (m.helpers || []).length ? h("button", { class: "file-caret", title: ML.files.has(m.path) ? "Hide its files" : "Show the model file and its add-ons, with their sizes",
        "aria-expanded": String(ML.files.has(m.path)), onclick: () => { ML.files.has(m.path) ? ML.files.delete(m.path) : ML.files.add(m.path); renderLibrary(); } },
      ML.files.has(m.path) ? "▾" : "▸") : null, h("span", { class: "strong" }, m.name.replace(/-\d{5}-of-\d{5}$/, "")),
      h("div", { class: "muted mono-sm" }, m.dir === "." ? m.id : `${/(^|[\\/])models--/.test(m.dir) ? "Hugging Face cache" : m.dir} · ${m.id}`), originLinks(m)) },
    { key: "owner", label: "Owner", sort: ownerOf, cell: (m) => h("td", {}, ownerCell(m)) },
    { key: "version", label: "Version", sort: tagsOf, cell: (m) => h("td", {}, h("div", { class: "chips" }, (m.tags || []).map((t) =>
      h("span", { class: t === "standard" ? "chip" : t === "abliterated" || t === "uncensored" ? "pill warn" : "pill accent", title: VERSION_HELP[t] || "" }, t)))) },
    { key: "kind", label: "Kind", cell: (m) => h("td", {}, h("span", { class: `pill${m.kind === "chat" ? "" : m.listed_only ? ` media-${m.kind}` : " accent"}` }, kindLabel(m)),
      m.task ? h("div", { class: "muted mono-sm" }, m.task) : null) },
    { key: "quant", label: "Quant", cell: (m) => (m.quant ? h("span", { class: "chip" }, m.quant) : DASH) },
    { key: "size", label: "Size", num: true, sort: (m) => m.total_size || m.size, cell: (m) => (m.total_size && m.total_size !== m.size
      ? h("td", { class: "num", title: `${size(m.size)} model + ${size(m.total_size - m.size)} add-ons in use` }, size(m.total_size)) : size(m.size)) },
    { label: "Files", cell: (m) => h("div", { class: "chips" },
      m.shards < 0 ? h("span", { class: "pill bad" }, `incomplete ${-m.shards} parts`) : m.shards > 1 ? h("span", { class: "chip" }, `${m.shards} parts`) : null,
      m.mmproj.length ? h("span", { class: "chip", title: `Vision projector (the first is used):\n${m.mmproj.join("\n")}` }, m.mmproj.length > 1 ? `mmproj ×${m.mmproj.length}` : "mmproj") : null,
      (m.mtp_head || []).length ? h("span", { class: "chip", title: `MTP head (the first is used):\n${m.mtp_head.join("\n")}` }, m.mtp_head.length > 1 ? `MTP head ×${m.mtp_head.length}` : "MTP head") : null,
      m.format && m.format !== "gguf" ? h("span", { class: "chip" }, m.format) : null,
      machinePills(m),
      ML.listed && ML.listed.has(m.id) ? h("span", { class: "pill ok", title: "Apps see this base model in the model list and can call it. ⋯ → Hide the base model from apps." }, "shown to apps") : null,
      m.decision ? h("span", { class: "chip", title: "A llama.cpp decision model: apps ask it at POST /v1/systemone" }, `decision: ${m.decision}`) : null) },
    { key: "profiles", label: "Profiles", num: true, cell: (m) => (m.profiles
      ? h("button", { class: "btn sm ghost", onclick: () => showProfilesFor(m.id) }, String(m.profiles)) : DASH) },
    { label: "", cell: (m) => {
      const more = h("button", { class: "icon-btn ghost", title: "More: move to a group, delete", "aria-label": "More actions" }, "⋯");
      more.addEventListener("click", () => modelMenu(more, m));
      return m.listed_only
        ? h("td", { class: "actions" }, mediaStatus(m), more)
        : h("td", { class: "actions" }, btn("Edit", () => editModel(m), "sm primary", "pencil"), btn("Prefab", () => openPrefab(m), "sm", "sliders"),
          iconBtn("play", "Launch the prefab", () => openPrefab(m, true)), more);
    } },
  ], rows, librarySort, empty, { ...groupOpts, subRows: (m) => (ML.files.has(m.path) ? modelFileRows(m) : []) });
}

/** Which PC has a model's file, once a GPU node (argos-node) is connected: "on pc2" for a model whose file is only
 * on that PC (it runs there), "also on pc2" for one this machine has too. Nothing without nodes. */
function machinePills(m) {
  const on = m.on || [];
  if (m.remote) return h("span", { class: "pill accent", title: `The file is only on ${on.join(" and ")}, not on this machine. Its profiles run there; this machine is never used for it.` }, `on ${on.join(", ")}`);
  const others = on.filter((n) => n !== "local");
  return others.length ? h("span", { class: "chip", title: `${others.join(" and ")} ${others.length > 1 ? "have" : "has"} this file too, so its profiles can run there. Pick where in the profile's Runs on.` }, `also on ${others.join(", ")}`) : null;
}

/** What happens to an audio or image model: the runner that serves it, or why none does. llama-server runs
 * neither, so these have no profile; a runner (Engines -> Others) is what serves them. */
function mediaStatus(m) {
  const st = m.runner_status;
  if (!st) return h("span", { class: "muted mono-sm", title: "llama-server does not run audio or image models. A runner on Engines → Others serves them." }, "listed only");
  if (st.state === "served") return h("span", { class: "pill ok", title: st.why }, `served by ${st.label}`);
  const go = () => { show("servers"); const t = document.querySelector(`[data-tabs="servers"] [data-pane="local"]`); if (t) t.click(); };
  if (st.state === "own_model") return h("span", { class: "muted mono-sm", title: st.why }, `${st.label} uses its own model`);
  if (st.state === "unusable") return h("div", { style: "display:flex;flex-direction:column;align-items:flex-end;gap:4px" },
    h("span", { class: "pill warn", title: st.why }, `${st.label} can't read it`),
    st.ggml ? Object.assign(btn("Get ggml copy", async () => {
      try { await api("POST", `/api/runners/${encodeURIComponent(st.runner)}/catalog/download`, { key: st.ggml }); toast(`Downloading ${st.ggml} to your models folder (Models → Downloads). It is served once it lands.`, "ok"); }
      catch (e) { fail(e); }
    }, "sm", "download"), { title: `Download ${st.ggml} from ggerganov/whisper.cpp: the same model in the format whisper.cpp reads` }) : null);
  return h("button", { class: "link-btn muted mono-sm", title: st.why, onclick: go }, st.runner ? `${st.label} is off` : "no runner");
}

/** An expanded model: its own file, then each add-on with its size. The model's row above is still the one that is
 * run; an add-on that is not in use can be switched to here. */
function modelFileRows(m) {
  const label = { mmproj: "vision", mtp: "MTP head" };
  const cell = (...c) => h("td", {}, ...c);
  const row = (name, kind, quant, bytes, tail, title) => h("tr", { class: "model-file-row" },
    h("td", { class: "model-cell", title }, h("span", { class: "file-tree" }, "└"), h("span", { class: "mono-sm" }, name)), cell(), cell(),
    cell(h("span", { class: "pill" }, kind)), cell(quant ? h("span", { class: "chip" }, quant) : DASH),
    h("td", { class: "num" }, size(bytes)), h("td", { colspan: 3 }, tail));
  const use = (hp) => async () => {
    try {
      await api("PUT", "/api/library/helpers", { path: m.path, [hp.kind]: hp.path.slice((S.library.models_dir || "").length).replace(/^[\\/]/, "") });
      toast(`${hp.name} is now used with ${m.name}.`, "ok");
      await loadLibrary(); renderLibrary();
    } catch (e) { fail(e); }
  };
  return [row(m.path.split(/[\\/]/).pop(), "model", m.quant, m.size, h("span", { class: "muted mono-sm" }, m.shards > 1 ? `${m.shards} parts` : "the model itself"), m.path),
    ...m.helpers.map((hp) => row(hp.name, label[hp.kind] || hp.kind, hp.quant, hp.size,
      hp.used ? h("span", { class: "pill ok" }, "in use") : btn("Use this", use(hp), "sm ghost"), hp.path))];
}

// ── Models: Hugging Face downloader ──────────────────────────
const fitPill = { fits: ["ok", "fits"], tight: ["warn", "tight"], "too big": ["bad", "too big"], unknown: ["", "?"] };
let currentRepo = null;

async function hfSearch() {
  const q = $("#dQuery").value.trim();
  if (/^[\w.-]+\/[\w.-]+$/.test(q)) { loadRepo(q); return; }
  fill($("#dResults"), h("div", { class: "empty" }, "Searching…"));
  try {
    const res = await api("GET", `/api/hf/search?q=${encodeURIComponent(q)}`);
    fill($("#dResults"), res.results.length ? res.results.map((r) => h("div", {
      class: `repo${currentRepo === r.id ? " sel" : ""}`, onclick: () => loadRepo(r.id), role: "button", tabindex: "0",
      onkeydown: (e) => { if (e.key === "Enter") loadRepo(r.id); } },
      h("span", { class: "id" }, r.id), r.gated ? h("span", { class: "pill warn" }, "gated") : null,
      h("span", { class: "muted mono-sm" }, `↓ ${num(r.downloads, 0)}`))) : h("div", { class: "empty" }, "No GGUF repos found."));
  } catch (e) { fill($("#dResults"), h("div", { class: "empty" }, e.message)); }
}

async function loadRepo(id) {
  currentRepo = id;
  $$("#dResults .repo").forEach((r) => r.classList.toggle("sel", r.firstChild.textContent === id));
  const card = $("#dRepo");
  fill(card, h("div", { class: "empty" }, `Loading ${id}…`));
  let info;
  try { info = await api("GET", `/api/hf/repo?id=${encodeURIComponent(id)}`); } catch (e) { fill(card, h("div", { class: "empty" }, e.message)); return; }
  $("#dVram").textContent = info.vram_gb ? `fit vs ${info.vram_gb} GB VRAM` : "VRAM unknown — set it in Settings";
  const quantTable = h("table");
  renderTable(quantTable, [
    { label: "Quant", cell: (q) => h("span", { class: "strong", title: q.files.join("\n") }, q.quant) },
    { label: "Size", num: true, cell: (q) => size(q.size) },
    { label: "Parts", num: true, cell: (q) => q.shards },
    { label: "Fit", cell: (q) => { const [c, t] = fitPill[q.fit] || fitPill.unknown; return h("span", { class: `pill ${c}` }, t); } },
    { label: "", cell: (q) => h("td", { class: "actions" }, q.downloaded ? h("span", { class: "pill ok" }, "downloaded")
      : btn("Download", () => startDownload(info.id, q.files), "sm primary", "download")) },
  ], info.quants, { key: null, asc: true }, "No GGUF files in this repo.");
  fill(card,
    h("div", { class: "card-head" }, h("h2", {}, info.id), info.gated ? h("span", { class: "pill warn" }, "gated: needs HF token") : null),
    h("p", { class: "hint" }, `Saves to ${info.dest}. Fit is a rough guide: weights + 15% + 1 GB for cache and buffers.`),
    h("div", { class: "table-wrap" }, quantTable),
    !info.quants.length && (info.all || []).some((f) => /\.safetensors$/i.test(f.name)) ? h("div", { class: "row", style: "margin-top:10px" },
      h("span", { class: "hint", style: "flex:1;margin:0" }, "This repo only has safetensors. Argos can download it and convert it to GGUF."),
      btn("Convert to GGUF…", () => convertRepo(info.id), "sm primary", "refresh")) : null,
    info.mmproj.length ? [h("h2", { style: "font-size:12px;margin:14px 0 6px" }, "Vision projectors"),
      h("div", { class: "stack" }, info.mmproj.map((f) => h("div", { class: "row" },
        h("span", { style: "flex:1" }, f.name), h("span", { class: "muted mono-sm" }, size(f.size)),
        btn("Download", () => startDownload(info.id, [f.name]), "sm", "download"))))] : null);
}

async function startDownload(repo, files) {
  try {
    await api("POST", "/api/downloads", { repo, files });
    toast(`Downloading ${files.length > 1 ? `${files.length} files` : files[0]}…`, "ok");
    loadDownloads();
  } catch (e) { fail(e); }
}

async function loadDownloads() {
  try { S.downloads = (await api("GET", "/api/downloads")).downloads; } catch (e) { return; }
  const active = S.downloads.filter((d) => d.status === "running" || d.status === "queued");
  const meta = $("#navModels");
  if (active.length) meta.textContent = `↓ ${active.length}`;
  else if (S.library) meta.textContent = S.library.models.length || "";
  if (S.settings) $("#dDest").textContent = `into ${S.settings.paths.models_dir}`;
  renderDownloads();
  if (!active.length && S._hadActiveDownloads) {  // something just finished
    loadLibrary();
    if (currentRepo) loadRepo(currentRepo);
  }
  S._hadActiveDownloads = !!active.length;
}
function renderDownloads() {
  const jobs = S.downloads.slice(0, 20);
  fill($("#dJobs"), jobs.length ? jobs.map((d) => {
    const pct = d.bytes_total ? Math.min(100, (d.bytes_done / d.bytes_total) * 100) : 0;
    const running = d.status === "running" || d.status === "queued";
    const eta = running && d.speed > 0 ? Math.round((d.bytes_total - d.bytes_done) / d.speed) : null;
    const cls = d.status === "done" ? "ok" : d.status === "failed" ? "bad" : running ? "accent" : "warn";
    return h("div", { class: "stack", style: "padding:8px 0;border-bottom:1px solid var(--line)" },
      h("div", { class: "row" }, h("span", { class: "strong", style: "flex:1;min-width:0" }, d.repo,
        h("span", { class: "muted mono-sm" }, `  ${d.files.map((f) => f.name.split("/").pop()).join(", ")}`)),
        h("span", { class: `pill ${cls}` }, d.status),
        running ? btn("Cancel", async () => { await api("POST", `/api/downloads/${d.id}/cancel`).catch(fail); loadDownloads(); }, "sm")
          : d.status !== "done" ? btn("Resume", async () => { await api("POST", `/api/downloads/${d.id}/retry`).catch(fail); loadDownloads(); }, "sm") : null),
      h("div", { class: `progress${d.status === "done" ? " done" : ""}` }, h("i", { style: `width:${pct.toFixed(1)}%` })),
      h("div", { class: "muted mono-sm" }, `${size(d.bytes_done || 0)} of ${size(d.bytes_total || 0)}`,
        running && d.speed ? ` · ${size(d.speed)}/s` : "", eta != null ? ` · ${uptime(serverNow() - eta)} left` : ""),
      // Anything that did not finish says why, in its own block: the one-line
      // summary above is too easy to miss, and "it stopped" without a reason is
      // what makes a failed download look like nothing happened.
      (d.status !== "done" || d.error) ? h("div", { class: "note " + (d.error ? "note-pink" : "note-yellow"),
        style: "margin-top:6px;padding:7px 9px;font-size:11.5px;line-height:1.5;" },
        h("div", {}, d.error ? `Error: ${d.error}` : `Did not finish (${d.status})`),
        h("div", { class: "muted" }, `onto ${d.dest || "?"} · last update ${ago(d.updated_at)}`),
        h("div", { class: "muted" }, `expected ${d.bytes_total ? size(d.bytes_total) : "unknown"}, got ${size(d.bytes_done || 0)}`)) : null);
  }) : h("div", { class: "empty" }, "No downloads yet."));
}

// ── Per-GPU VRAM in the top bar ──────────────────────────────
// One bar per card, so the headroom the pool sees is visible from any page
// without opening Logs. The query is small and pauses while the tab is hidden.
let gpuBarsBusy = false;
// What each card and CPU is called ("RaidLab MI50 #2", "codebox CPU"), from the server (places.py), so every page
// says the same. Ids stay what configs and the API use; these are only shown.
let PLACES = { this: "", cards: {}, short: {}, pc: {}, cpu: {} };
const cardFull = (id) => PLACES.cards[String(id)] || `GPU ${id}`;
const cardShort = (id) => PLACES.short[String(id)] || `GPU ${id}`;
const cardsFull = (ids) => ids.map(cardFull).join(" + ");
const thisPc = () => PLACES.this || "This PC";
// a process table's "0" or "0,1" (this PC's GPU numbers) as names
const gpuList = (v) => (v == null || v === "?" || v === "" ? v : String(v).split(",").map((i) => cardFull(i.trim())).join(" + "));
async function loadGpuBars() {
  const box = $("#gpuBars");
  if (!box || document.hidden || gpuBarsBusy) return;  // a slow answer must not stack up the next ones
  let d;
  gpuBarsBusy = true;
  try { d = await api("GET", "/api/gpu/latest"); } catch (e) { return; } finally { gpuBarsBusy = false; }
  const sensors = d.sensors || {};
  const names = d.names || {};
  if (d.places) PLACES = d.places;
  const rows = (d.latest || []).filter((g) => g && (g.mem_total_mb || 0) > 0)
    .map((g) => { const s = sensors[String(g.gpu)] || {}; return { ...g, power_w: g.power_w ?? s.power_w ?? null, sensors: s }; });
  const gb = (mb) => `${(mb / 1024).toFixed(1)}G`;
  // the other PCs (GPU nodes, or peers' own Argos): a group each, its name first, with its own watts
  const others = (d.machines || []).map((m) => ({ name: m.name, gpus: (m.gpus || []).filter((g) => (g.mem_total_mb || 0) > 0) })).filter((m) => m.gpus.length);
  const otherBars = others.flatMap((m) => [
    h("span", { class: "gpu-pc", title: `${m.name}: another PC in the cluster` }, m.name),
    ...m.gpus.map((g) => nodeGpuBar(m.name, g, names)),
    ...wattsMeter(m.gpus, {}, m.name)]);
  const allW = [...rows, ...others.flatMap((m) => m.gpus)].filter((g) => g.power_w != null);
  const total = others.length && allW.length ? [h("span", { class: "gpu-bar watts", title: `Every PC's GPUs together: ${allW.length} cards` },
    h("span", { class: "gpu-bar-label" }, "Σ all"), h("span", { class: "gpu-bar-num" }, `${Math.round(allW.reduce((a, g) => a + (g.power_w || 0), 0))} W`))] : [];
  const here = others.length && rows.length ? [h("span", { class: "gpu-pc", title: "The PC this Argos runs on" }, thisPc())] : [];
  box.classList.toggle("many-pcs", others.length > 0);  // tighter, so every PC fits beside the title
  box.replaceChildren(...here, ...rows.map((g) => {
    const used = g.mem_used_mb || 0, total = g.mem_total_mb || 1;
    const pct = Math.max(0, Math.min(100, (used / total) * 100));
    const s = g.sensors;
    // the hottest sensor: an MI50's junction runs well above its edge, and it is the one that throttles
    const hot = [s.junction, s.mem, s.edge ?? g.temp_c].filter((x) => x != null);
    const temp = hot.length ? Math.max(...hot) : null;
    const which = temp == null ? "" : temp === s.junction ? "junction" : temp === s.mem ? "memory" : "edge";
    const sensorsText = [["edge", s.edge ?? g.temp_c], ["junction", s.junction], ["memory", s.mem]].filter(([, v]) => v != null)
      .map(([k, v]) => `${k} ${Math.round(v)}°C`).join(" · ");
    const label = cardShort(g.gpu);
    const title = `${cardFull(g.gpu)} (id ${g.gpu}${g.name ? `, ${g.name}` : ""}) — ${gb(used)} / ${gb(total)} used (${pct.toFixed(0)}%)`
      + (sensorsText ? `\n${sensorsText}` : "") + (g.power_w != null ? `\n${Math.round(g.power_w)} W` : "")
      + (s.source ? `\n(read with ${s.source})` : "") + "\nClick the name to rename this card.";
    return h("span", { class: "gpu-bar", title },
      h("span", { class: "gpu-bar-label", style: "cursor:pointer", onclick: () => renameGpu(g.gpu, names[String(g.gpu)]) }, label),
      h("span", { class: "gpu-bar-track" }, h("i", { style: `width:${pct.toFixed(1)}%` })),
      h("span", { class: "gpu-bar-num" }, gb(used)),
      temp != null ? h("span", { class: `gpu-bar-num gpu-temp${temp >= 95 ? " hot" : temp >= 85 ? " warm" : ""}`, title: `${which} ${Math.round(temp)}°C, the hottest sensor` }, `${Math.round(temp)}°`) : null);
  }), ...wattsMeter(rows, d.cpu || {}), ...otherBars, ...total);
}

/** One of another PC's cards in the header: its VRAM, hottest reading and use. */
function nodeGpuBar(pc, g, names) {
  const gb = (mb) => `${(mb / 1024).toFixed(1)}G`;
  const used = g.mem_used_mb || 0, total = g.mem_total_mb || 1;
  const pct = Math.max(0, Math.min(100, (used / total) * 100));
  // a PC can have two nodes (codebox: a ROCm node and a CUDA node), so the card's own node keys its name
  const key = `${g.machine || pc}:${g.gpu}`, label = PLACES.short[key] || names[key] || shortGpu(g.name) || `GPU${g.gpu}`;
  const title = `${pc} ${label}${g.name && shortGpu(g.name) !== label ? ` (${g.name})` : ""} — ${gb(used)} / ${gb(total)} used (${pct.toFixed(0)}%)`
    + (g.util != null ? `\n${Math.round(g.util)}% busy` : "") + (g.temp_c != null ? `\n${Math.round(g.temp_c)}°C` : "")
    + (g.power_w != null ? `\n${Math.round(g.power_w)} W` : "") + `\n(read by ${g.source === "peer" ? "its own Argos" : "argos-node"})\nClick the name to rename this card.`;
  const temp = g.temp_c;
  return h("span", { class: "gpu-bar", title },
    h("span", { class: "gpu-bar-label", style: "cursor:pointer", onclick: () => renameGpu(key, names[key]) }, label),
    h("span", { class: "gpu-bar-track" }, h("i", { style: `width:${pct.toFixed(1)}%` })),
    h("span", { class: "gpu-bar-num" }, gb(used)),
    temp != null ? h("span", { class: `gpu-bar-num gpu-temp${temp >= 95 ? " hot" : temp >= 85 ? " warm" : ""}` }, `${Math.round(temp)}°`) : null);
}

/** Your own name for a card ("Left MI50"). Empty goes back to the hardware's name. Another PC's card is "pc2:0". */
async function renameGpu(gpu, custom) {
  const id = String(gpu);
  const name = prompt(`Name for ${cardFull(id)} (empty: back to the card's own name)`, custom || "");
  if (name === null) return;
  try { await api("PUT", "/api/gpu/names", { names: { [id]: name.trim() } }); } catch (e) { alert(e.message || e); return; }
  loadGpuBars();
}

/** The header's power counter: every GPU's draw added up, and the CPU's while a model runs on it. ``pc`` names another PC. */
function wattsMeter(gpus, cpu, pc = "") {
  const withW = gpus.filter((g) => g.power_w != null);
  const out = [];
  const gpuW = withW.reduce((a, g) => a + (g.power_w || 0), 0);
  if (withW.length) {
    out.push(h("span", { class: "gpu-bar watts", title: `${pc ? `${pc}'s ` : ""}GPU power now: ${withW.map((g) => `${PLACES.short[pc ? `${g.machine || pc}:${g.gpu}` : String(g.gpu)] || `GPU${g.gpu}`} ${Math.round(g.power_w)} W`).join(" · ")}${withW.length < gpus.length ? " (some GPUs report none)" : ""}` },
      h("span", { class: "gpu-bar-label" }, "⚡ GPU"), h("span", { class: "gpu-bar-num" }, `${Math.round(gpuW)} W`)));
  }
  if ((cpu.models || []).length) {
    const on = cpu.models.join(", ");
    out.push(h("span", { class: "gpu-bar watts", title: cpu.power_w != null
      ? `CPU package power now (RAPL), shown while a model runs on the CPU: ${on}`
      : `A model runs on the CPU (${on}), but this machine reports no CPU power: no RAPL counters under /sys/class/powercap (a VM, or a container that hides them)` },
      h("span", { class: "gpu-bar-label" }, "⚡ CPU"), h("span", { class: "gpu-bar-num" }, cpu.power_w != null ? `${Math.round(cpu.power_w)} W` : "—")));
    if (cpu.power_w != null && withW.length) out.push(h("span", { class: "gpu-bar watts", title: "GPUs and CPU together" },
      h("span", { class: "gpu-bar-label" }, "Σ"), h("span", { class: "gpu-bar-num" }, `${Math.round(gpuW + cpu.power_w)} W`)));
  }
  return out;
}

// ── Logs: GPU charts ─────────────────────────────────────────
const SVGNS = "http://www.w3.org/2000/svg";
const sv = (tag, attrs = {}) => { const el = document.createElementNS(SVGNS, tag); for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v); return el; };
// range -> [seconds, bucket seconds]. The page keeps the last hour in 2 s buckets and cuts every range from it,
// so changing the range redraws at once instead of starting over.
const SHORT = [["30s", "30s"], ["1m", "1m"], ["2m", "2m"], ["5m", "5m"], ["10m", "10m"], ["15m", "15m"], ["30m", "30m"], ["1h", "1h"]];
// past the hour: the hourly summaries the server keeps (Settings -> Telemetry -> hourly days), fetched on their own
const LONG = [["24h", "24h"], ["7d", "7d"], ["30d", "30d"], ["90d", "90d"], ["1y", "1y"]];
const RANGES = [...SHORT, ...LONG];
const RANGE_SPAN = { "30s": [30, 2], "1m": [60, 2], "2m": [120, 2], "5m": [300, 4], "10m": [600, 6], "15m": [900, 10], "30m": [1800, 16], "1h": [3600, 30],
  "24h": [86400, 3600], "7d": [7 * 86400, 3600], "30d": [30 * 86400, 3 * 3600], "90d": [90 * 86400, 86400], "1y": [365 * 86400, 86400] };
const SHORT_RANGES = new Set(SHORT.map(([v]) => v));

/** A long range from the server's hourly summaries; refreshed at most once a minute. */
async function loadLongGpu(force = false) {
  const r = G.range;
  if (SHORT_RANGES.has(r) || (!force && G.long && G.long.range === r && Date.now() - G.long.at < 60000)) return;
  try {
    const d = await api("GET", `/api/gpu/series?range=${r}`);
    G.long = { range: r, at: Date.now(), rows: d.rows, bucket: d.bucket, source: d.source };
    if (G.range === r) { G.data = gpuView(); renderGpu(); }
  } catch (e) { fail(e); }
}
const BUF_SPAN = 3600, BUF_BUCKET = 2;
const G = { range: (() => { try { const r = localStorage.getItem("gpuRange"); return RANGE_SPAN[r] ? r : "30s"; } catch (e) { return "30s"; } })(),
  data: null, buf: [], meta: null };

/** The kept readings cut to the selected range, averaged into its buckets. */
function gpuView() {
  if (!G.meta) return null;
  if (!SHORT_RANGES.has(G.range)) {  // the server already bucketed it
    return G.long && G.long.range === G.range ? { ...G.meta, rows: G.long.rows, cpu: [], cpu_nodes: [], bucket: G.long.bucket, source: G.long.source } : null;
  }
  const [span, bucket] = RANGE_SPAN[G.range];
  const end = Math.max(serverNow(), ...G.buf.slice(-1).map((r) => r.t)), since = end - span;
  const groups = new Map();
  for (const r of G.buf) {
    if (r.t < since) continue;
    const t = Math.floor(r.t / bucket) * bucket, key = `${t}|${r.machine || ""}|${r.gpu}`;
    let g = groups.get(key);
    if (!g) groups.set(key, g = { t, machine: r.machine || "", gpu: r.gpu, name: r.name, n: 0, sum: {}, cnt: {}, util_max: null, temp_max: null, mem_total_mb: null });
    g.n += r.n || 1;
    for (const k of ["util", "mem_used_mb", "temp_c", "power_w"]) if (r[k] != null) { g.sum[k] = (g.sum[k] || 0) + r[k]; g.cnt[k] = (g.cnt[k] || 0) + 1; }
    for (const k of ["util_max", "temp_max", "mem_total_mb"]) if (r[k] != null) g[k] = Math.max(g[k] ?? r[k], r[k]);
  }
  const rows = [...groups.values()].sort((a, b) => a.t - b.t || cardCmp(a, b)).map((g) => ({
    t: g.t, machine: g.machine, gpu: g.gpu, name: g.name, n: g.n, util_max: g.util_max, temp_max: g.temp_max, mem_total_mb: g.mem_total_mb,
    ...Object.fromEntries(Object.keys(g.sum).map((k) => [k, g.sum[k] / g.cnt[k]])) }));
  // the CPU the same way: one row per bucket
  const cg = new Map();
  for (const r of G.cbuf || []) {
    if (r.t < since) continue;
    const t = Math.floor(r.t / bucket) * bucket;
    let g = cg.get(t);
    if (!g) cg.set(t, g = { t, n: 0, util: 0, un: 0, mem: 0, mn: 0, util_max: null, mem_total_mb: null });
    if (r.util != null) { g.util += r.util; g.un++; g.util_max = Math.max(g.util_max ?? r.util, r.util_max ?? r.util); }
    if (r.mem_used_mb != null) { g.mem += r.mem_used_mb; g.mn++; }
    if (r.mem_total_mb != null) g.mem_total_mb = Math.max(g.mem_total_mb ?? 0, r.mem_total_mb);
  }
  const cpu = [...cg.values()].sort((a, b) => a.t - b.t).map((g) => ({ t: g.t, util: g.un ? g.util / g.un : null, util_max: g.util_max,
    mem_used_mb: g.mn ? g.mem / g.mn : null, mem_total_mb: g.mem_total_mb }));
  // the other PCs' CPU and RAM (from their nodes' heartbeats) the same way, one row per bucket and PC
  const ng = new Map();
  for (const r of G.nbuf || []) {
    if (r.t < since) continue;
    const t = Math.floor(r.t / bucket) * bucket, key = `${t}|${r.machine}`;
    let g = ng.get(key);
    if (!g) ng.set(key, g = { t, machine: r.machine, util: 0, un: 0, mem: 0, mn: 0, util_max: null, mem_total_mb: null, cores: null });
    if (r.util != null) { g.util += r.util; g.un++; g.util_max = Math.max(g.util_max ?? r.util, r.util_max ?? r.util); }
    if (r.mem_used_mb != null) { g.mem += r.mem_used_mb; g.mn++; }
    if (r.mem_total_mb != null) g.mem_total_mb = Math.max(g.mem_total_mb ?? 0, r.mem_total_mb);
    if (r.cores != null) g.cores = r.cores;
  }
  const cpu_nodes = [...ng.values()].sort((a, b) => a.t - b.t).map((g) => ({ t: g.t, machine: g.machine, cores: g.cores,
    util: g.un ? g.util / g.un : null, util_max: g.util_max, mem_used_mb: g.mn ? g.mem / g.mn : null, mem_total_mb: g.mem_total_mb }));
  return { ...G.meta, rows, cpu, cpu_nodes, bucket, source: "raw" };
}
const seriesColor = (i) => `var(--series-${(i % 8) + 1})`;
// a card is (PC, GPU): "" is this PC, else another PC's name; this PC first, then by name, then by card number
const cardKey = (r) => `${r.machine || ""}|${r.gpu}`;
const cardCmp = (a, b) => ((a.machine || "") === (b.machine || "") ? String(a.gpu).localeCompare(String(b.gpu), undefined, { numeric: true })
  : !a.machine ? -1 : !b.machine ? 1 : a.machine.localeCompare(b.machine));
// another PC's readings are filed by GPU node ("codebox-t400"): keep the node's name, two nodes can share a PC
const pcLabel = (m) => (m ? m : thisPc());
// which PC's cards the Usage charts show: "*" every PC, "" this one, else a PC's name; remembered per browser
const G_PC_KEY = "gpuPc";

/** Round tick step for roughly four intervals up to ``max``. */
function niceStep(max) {
  const raw = (max > 0 ? max : 1) / 4, p = 10 ** Math.floor(Math.log10(raw)), n = raw / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 2.5 ? 2.5 : n <= 5 ? 5 : 10) * p;
}
function timeLabel(t, span) {
  const d = new Date(t * 1000);
  if (span <= 86400) return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (span <= 8 * 86400) return d.toLocaleDateString([], { weekday: "short" }) + " " + d.toLocaleTimeString([], { hour: "2-digit" });
  return d.toLocaleDateString([], { month: "short", day: "numeric" });
}

/** One metric, one line per GPU. Crosshair + one tooltip listing every GPU at that time. */
function lineChart(box, { title, unit, xs, series, yMax, digits = 0, bucket }) {
  const W = Math.max(260, box.clientWidth || 400), H = 190, m = { l: 40, r: 12, t: 8, b: 22 };
  const iw = W - m.l - m.r, ih = H - m.t - m.b;
  const all = series.flatMap((s) => s.values).filter((v) => v != null);
  const peak = Math.max(yMax || 0, ...all, 0) || 1, step = niceStep(peak), top = Math.ceil(peak / step) * step;
  const x0 = xs[0], x1 = xs[xs.length - 1], span = Math.max(1, x1 - x0);
  const X = (t) => m.l + ((t - x0) / span) * iw, Y = (v) => m.t + ih - (v / top) * ih;
  const svg = sv("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": `${title} chart`, tabindex: "0" });
  const grid = sv("g", { class: "grid" }), axis = sv("g", { class: "axis" });
  for (let i = 0; i <= Math.round(top / step); i++) {
    const v = step * i, y = Y(v);
    if (i) grid.append(sv("line", { x1: m.l, x2: W - m.r, y1: y, y2: y }));
    const t = sv("text", { x: m.l - 6, y: y + 3, "text-anchor": "end" });
    t.textContent = v >= 1000 ? `${+(v / 1000).toFixed(1)}K` : `${+v.toFixed(step < 1 ? 1 : 0)}`;
    axis.append(t);
  }
  const ticks = Math.min(5, xs.length);
  for (let i = 0; i < ticks; i++) {
    const t = x0 + (span * i) / Math.max(1, ticks - 1);
    const lbl = sv("text", { x: X(t), y: H - 6, "text-anchor": i === 0 ? "start" : i === ticks - 1 ? "end" : "middle" });
    lbl.textContent = timeLabel(t, span);
    axis.append(lbl);
  }
  svg.append(grid, sv("line", { class: "base", x1: m.l, x2: W - m.r, y1: Y(0), y2: Y(0) }), axis);
  const gap = (bucket || 60) * 2.5;
  series.forEach((s, si) => {
    let d = "", prev = null;
    s.values.forEach((v, i) => {
      if (v == null) { prev = null; return; }
      d += `${prev == null || xs[i] - prev > gap ? "M" : "L"}${X(xs[i]).toFixed(1)},${Y(v).toFixed(1)}`;
      prev = xs[i];
    });
    svg.append(sv("path", { class: "series", d, stroke: seriesColor(si) }));
    const last = s.values.map((v, i) => [v, i]).filter(([v]) => v != null).pop();
    if (last) svg.append(sv("circle", { class: "dot", cx: X(xs[last[1]]), cy: Y(last[0]), r: 4, fill: seriesColor(si) }));
  });
  const cross = sv("line", { class: "cross", y1: m.t, y2: m.t + ih, visibility: "hidden" });
  const dots = series.map((_, si) => sv("circle", { class: "dot", r: 4, fill: seriesColor(si), visibility: "hidden" }));
  const hit = sv("rect", { x: m.l, y: m.t, width: iw, height: ih, fill: "transparent" });
  svg.append(cross, ...dots, hit);
  const tip = h("div", { class: "tip" });
  const fmt = (v) => (v == null ? DASH : `${num(v, digits)}${unit ? ` ${unit}` : ""}`);
  const showAt = (i) => {
    const x = X(xs[i]);
    cross.setAttribute("x1", x); cross.setAttribute("x2", x); cross.setAttribute("visibility", "visible");
    series.forEach((s, si) => {
      const v = s.values[i];
      dots[si].setAttribute("visibility", v == null ? "hidden" : "visible");
      if (v != null) { dots[si].setAttribute("cx", x); dots[si].setAttribute("cy", Y(v)); }
    });
    fill(tip, h("div", { class: "t" }, new Date(xs[i] * 1000).toLocaleString()),
      series.map((s, si) => h("div", { class: "r" }, h("span", { class: "key", style: `background:${seriesColor(si)}` }), h("b", {}, fmt(s.values[i])), s.name)));
    tip.style.display = "block";
    const left = (x / W) * box.clientWidth;
    tip.style.left = `${Math.min(Math.max(0, left + 12), box.clientWidth - tip.offsetWidth)}px`;
    tip.style.top = "26px";
  };
  const hide = () => { cross.setAttribute("visibility", "hidden"); dots.forEach((d) => d.setAttribute("visibility", "hidden")); tip.style.display = "none"; };
  const nearest = (px) => { const t = x0 + ((px - m.l) / iw) * span; let best = 0; xs.forEach((x, i) => { if (Math.abs(x - t) < Math.abs(xs[best] - t)) best = i; }); return best; };
  let focusIdx = xs.length - 1;
  hit.addEventListener("pointermove", (e) => { const r = svg.getBoundingClientRect(); focusIdx = nearest(((e.clientX - r.left) / r.width) * W); showAt(focusIdx); });
  hit.addEventListener("pointerleave", hide);
  svg.addEventListener("focus", () => showAt(focusIdx));
  svg.addEventListener("blur", hide);
  svg.addEventListener("keydown", (e) => {
    if (e.key === "ArrowLeft") focusIdx = Math.max(0, focusIdx - 1);
    else if (e.key === "ArrowRight") focusIdx = Math.min(xs.length - 1, focusIdx + 1);
    else return;
    e.preventDefault(); showAt(focusIdx);
  });
  fill(box, h("h3", {}, title, unit ? h("small", {}, unit) : null), svg, tip);
}

function renderGpu() {
  let d = G.data;
  fill($("#gRange"), RANGES.map(([v, l]) => h("button", { class: G.range === v ? "on" : "", onclick: () => {
    G.range = v;
    try { localStorage.setItem("gpuRange", v); } catch (e) { /* private window */ }
    G.data = gpuView(); renderGpu();  // from what is already here: nothing reloads
    loadLongGpu(true);  // a long range: from the hourly summaries
  } }, l)));
  if (!d) return;
  const every = S.settings?.telemetry?.interval_s;
  const days = S.settings?.telemetry?.hourly_days;
  $("#gSource").textContent = !SHORT_RANGES.has(G.range) ? (d.rows.length
    ? `hourly summaries (average, and peak in the table) · kept ${days ? `${num(days, 0)} days` : "for good"} (Settings → Telemetry)` : "") : (d.rows.length
    ? `${d.bucket}s buckets · source: ${d.collector.source || "stored"} · the last ${num((S.settings?.telemetry?.keep_minutes || 120) / 60, 0)} h are kept`
    : "") + (usageLive() ? " · live: read every second while this page is open"
      : (every > 5 ? ` · readings come every ${every}s; turn on Live, or set Settings → Telemetry → Every to 2 s` : "")
        + (SHORT_RANGES.has(G.range) ? " · live" : ""));
  // the PCs in this range; with more than one, a pick: every PC, or one
  const pcs = [...new Set(d.rows.map((r) => r.machine || ""))].sort((a, b) => (a === b ? 0 : !a ? -1 : !b ? 1 : a.localeCompare(b)));
  let pc = (() => { try { return localStorage.getItem(G_PC_KEY) ?? "*"; } catch (e) { return "*"; } })();
  if (pc !== "*" && !pcs.includes(pc)) pc = "*";
  const many = pcs.length > 1;
  fill($("#gPc"), many ? [["*", "Every PC"], ...pcs.map((m) => [m, pcLabel(m)])].map(([v, l]) => h("button", { class: pc === v ? "on" : "", onclick: () => {
    try { localStorage.setItem(G_PC_KEY, v); } catch (e) { /* private window */ }
    renderGpu();
  } }, l)) : null);
  $("#gPc").hidden = !many;
  if (pc !== "*") d = { ...d, rows: d.rows.filter((r) => (r.machine || "") === pc), latest: (d.latest || []).filter((r) => (r.machine || "") === pc) };
  const showPc = many && pc === "*";
  const cardName = (r) => { const k = r.machine ? `${r.machine}:${r.gpu}` : String(r.gpu);
    return PLACES.cards[k] || `${pcLabel(r.machine)} GPU ${r.gpu} ${r.name || ""}`.trim(); };
  const gpus = [...new Map(d.rows.map((r) => [cardKey(r), r])).values()].sort(cardCmp).map((r) => [cardKey(r), cardName(r), r.machine || ""]);
  if (!d.rows.length) {
    fill($("#gLegend"));
    fill($("#gCharts"), h("div", { class: "empty", style: "grid-column:1/-1" },
      d.collector.enabled ? "No GPU readings in this range yet. They come from the engine; otherwise from /sys/class/drm (AMD) or nvidia-smi."
        : h("span", {}, "Telemetry is off. Turn it on in ", h("b", {}, "Settings"), ".")));
    fill($("#gTable"));
    return;
  }
  const xs = [...new Set(d.rows.map((r) => r.t))].sort((a, b) => a - b);
  const idx = new Map(xs.map((t, i) => [t, i]));
  const pick = (key, scale = 1) => gpus.map(([k, name]) => {
    const values = new Array(xs.length).fill(null);
    d.rows.filter((r) => cardKey(r) === k && r[key] != null).forEach((r) => { values[idx.get(r.t)] = r[key] * scale; });
    return { name, values };
  });
  fill($("#gLegend"), gpus.map(([, name], i) => h("span", {}, h("span", { class: "key", style: `background:${seriesColor(i)}` }), name)));
  const vramTop = Math.max(...d.rows.map((r) => (r.mem_total_mb || 0) / 1024));
  const charts = [
    { title: "Utilization", unit: "%", key: "util", yMax: 100 },
    { title: "VRAM used", unit: "GiB", key: "mem_used_mb", scale: 1 / 1024, yMax: vramTop, digits: 1 },
    { title: "Temperature", unit: "°C", key: "temp_c" },
    { title: "Power", unit: "W", key: "power_w" },
  ];
  const boxes = charts.map(() => h("div", { class: "chart" }));
  // the CPU and RAM, beside the GPUs: each PC's whole machine. This PC's from its own reading, the others' from
  // their GPU nodes' heartbeats (a PC with two nodes, like codebox's ROCm and CUDA ones, is one machine).
  const nodePc = (m) => ((d.node_pcs || {})[m] || m);
  const nodeCpu = d.cpu_nodes || [];
  const cpuPcs = [...new Set(nodeCpu.map((r) => r.machine))].sort((a, b) => a.localeCompare(b));
  const cpuShow = [];  // [pc label, rows, says which models run on the CPU]
  if ((d.cpu || []).length && (pc === "*" || pc === "")) cpuShow.push([many || cpuPcs.length ? thisPc() : "", d.cpu, true]);
  for (const m of cpuPcs) if (pc === "*" || (pc !== "" && nodePc(pc).toLowerCase() === m.toLowerCase())) cpuShow.push([m, nodeCpu.filter((r) => r.machine === m), false]);
  const cpuBoxes = cpuShow.map(() => [h("div", { class: "chart" }), h("div", { class: "chart" })]);
  const cpuNote = (label, rows, own) => {
    const last = rows[rows.length - 1] || {};
    return h("div", { class: "hint", style: "grid-column:1/-1;margin:6px 0 0" },
      h("b", {}, label ? `${label}'s CPU and RAM` : "CPU and RAM"), last.cores ? ` · ${last.cores} cores` : "",
      own ? ((d.cpu_models || []).length ? ` · running on the CPU: ${d.cpu_models.join(", ")}` : " · no model runs on the CPU now") : " · from its Argos node's heartbeat",
      own ? " · the whole machine's readings; Schedule → Live shows each CPU model's own" : " · the whole machine's readings");
  };
  fill($("#gCharts"), boxes, cpuShow.flatMap(([label, rows, own], i) => [cpuNote(label, rows, own), ...cpuBoxes[i]]));
  charts.forEach((c, i) => lineChart(boxes[i], { ...c, xs, series: pick(c.key, c.scale), bucket: d.bucket }));
  cpuShow.forEach(([label, rows], i) => {
    const cxs = rows.map((r) => r.t), name = label || "CPU";
    const ramTop = Math.max(...rows.map((r) => (r.mem_total_mb || 0) / 1024));
    lineChart(cpuBoxes[i][0], { title: `${label ? label + " · " : ""}CPU busy`, unit: "%", yMax: 100, xs: cxs, series: [{ name, values: rows.map((r) => r.util) }], bucket: d.bucket });
    lineChart(cpuBoxes[i][1], { title: `${label ? label + " · " : ""}RAM used`, unit: "GiB", yMax: ramTop || undefined, digits: 1, xs: cxs,
      series: [{ name: label ? `${label} RAM` : "RAM", values: rows.map((r) => (r.mem_used_mb == null ? null : r.mem_used_mb / 1024)) }], bucket: d.bucket });
  });
  const stat = (g, key, f) => { const v = d.rows.filter((r) => cardKey(r) === g && r[key] != null).map((r) => r[key]); return v.length ? f(v) : null; };
  const avg = (v) => v.reduce((a, b) => a + b, 0) / v.length, max = (v) => Math.max(...v);
  const latest = new Map((d.latest || []).map((r) => [cardKey(r), r]));
  // with more than one PC: each PC's cards added up, power and VRAM now
  if (many) {
    const per = (pc === "*" ? pcs : [pc]).map((m) => {
      const now = (d.latest || []).filter((r) => (r.machine || "") === m);
      const w = now.filter((r) => r.power_w != null);
      return { m, cards: now.length, w: w.length ? w.reduce((a, r) => a + r.power_w, 0) : null,
        used: now.reduce((a, r) => a + (r.mem_used_mb || 0), 0), total: now.reduce((a, r) => a + (r.mem_total_mb || 0), 0),
        busy: now.filter((r) => r.util != null).length ? avg(now.filter((r) => r.util != null).map((r) => r.util)) : null };
    });
    $("#gPcStats").hidden = false;
    fill($("#gPcStats"), per.map((p) => h("div", { class: "stat" }, h("div", { class: "k" }, pcLabel(p.m), h("small", {}, ` · ${p.cards} GPU${p.cards === 1 ? "" : "s"} now`)),
      h("div", { class: "v" }, p.w != null ? `${num(p.w, 0)}` : DASH, p.w != null ? h("small", {}, " W") : null,
        h("small", {}, ` · ${num(p.used / 1024, 1)} / ${num(p.total / 1024, 0)} GiB${p.busy != null ? ` · ${num(p.busy, 0)}% busy` : ""}`)))));
  } else { $("#gPcStats").hidden = true; fill($("#gPcStats")); }
  renderTable($("#gTable"), [
    { label: "GPU", cell: (r) => h("span", {}, h("span", { class: "key", style: `background:${seriesColor(r.i)};margin-right:8px;vertical-align:middle` }), h("span", { class: "strong" }, r.label)) },
    { label: "Now", num: true, cell: (r) => (r.now ? `${num(r.now.util, 0)}% · ${num((r.now.mem_used_mb || 0) / 1024, 1)} GiB · ${num(r.now.temp_c, 0)}°C` : DASH) },
    { label: "Util avg / max", num: true, cell: (r) => `${num(r.ua, 0)}% / ${num(r.um, 0)}%` },
    { label: "VRAM peak", num: true, cell: (r) => (r.vm != null ? `${num(r.vm / 1024, 1)} / ${num(r.vt / 1024, 1)} GiB` : DASH) },
    { label: "Temp max", num: true, cell: (r) => (r.tm != null ? `${num(r.tm, 0)}°C` : DASH) },
    { label: "Power avg", num: true, cell: (r) => (r.pa != null ? `${num(r.pa, 0)} W` : DASH) },
  ], gpus.map(([g, name], i) => ({ i, label: name, now: latest.get(g),
    ua: stat(g, "util", avg), um: stat(g, "util_max", max) ?? stat(g, "util", max), vm: stat(g, "mem_used_mb", max),
    vt: stat(g, "mem_total_mb", max), tm: stat(g, "temp_max", max) ?? stat(g, "temp_c", max), pa: stat(g, "power_w", avg) })),
  { key: null, asc: false }, "");
}

// Live, this runs every couple of seconds: one fetch at a time (a slow answer must not land after a newer one),
// and the charts are only redrawn when a reading changed, so a hover or a scroll is not thrown away for nothing.
async function loadGpu() {
  if (G.loading) return G.loading;
  const live = usageLive();
  const job = (async () => {
    try {
      // the first time the whole hour, then only the buckets from the newest one kept onward (it may have grown)
      const last = G.buf.length ? G.buf[G.buf.length - 1].t : null;
      const d = await api("GET", `/api/gpu/series?range=1h&bucket=${BUF_BUCKET}${last != null ? `&since=${last}` : ""}${live ? "&live=1" : ""}`);
      const cut = serverNow() - BUF_SPAN;
      G.buf = G.buf.filter((r) => r.t >= cut && (last == null || r.t < last)).concat(d.rows);
      G.cbuf = (G.cbuf || []).filter((r) => r.t >= cut && (last == null || r.t < last)).concat(d.cpu || []);
      G.nbuf = (G.nbuf || []).filter((r) => r.t >= cut && (last == null || r.t < last)).concat(d.cpu_nodes || []);
      G.meta = { latest: d.latest, collector: d.collector, cpu_models: d.cpu_models || [], cpu_latest: d.cpu_latest, node_pcs: d.node_pcs || {} };
      // drawn on every poll, new reading or not: the window moves with the clock, so the lines glide left.
      // While the pointer reads a chart only a new reading redraws it, so the value under it stays put.
      if (!SHORT_RANGES.has(G.range)) { await loadLongGpu(); return; }
      const sig = JSON.stringify([G.buf.length, G.buf[G.buf.length - 1]]);
      if (sig !== G.sig || !$("#gCharts").matches(":hover")) { G.sig = sig; G.data = gpuView(); renderGpu(); }
    } catch (e) { if (!live) fail(e); }
    finally { if (G.loading === job) G.loading = null; }
  })();
  G.loading = job;
  await job;
  loadGpuRequests();
}

// the Recent requests toggle on the GPU charts: remembered per browser
const gpuReqOn = () => { try { return localStorage.getItem("gpuRequests") === "1"; } catch (e) { return false; } };
async function loadGpuRequests() {
  const box = $("#gRequests"), tog = $("#gReqToggle");
  if (!box || !tog) return;
  if (!tog.dataset.wired) {
    tog.dataset.wired = "1";
    tog.checked = gpuReqOn();
    tog.addEventListener("change", () => { try { localStorage.setItem("gpuRequests", tog.checked ? "1" : "0"); } catch (e) { /* private window */ } loadGpuRequests(); });
  }
  if (!tog.checked) return fill(box);
  let r;
  try { r = await api("GET", `/api/requests/recent?limit=${Math.max(reqShow(), 1)}`); } catch (e) { return fill(box, h("div", { class: "card" }, h("div", { class: "empty" }, e.message))); }
  fill(box, requestsCard(r.requests, r.in_flight, { running: r.running, noPc: true, hint: r.source === "engine" ? "newest first · live from the engine" : "newest first · as last synced" }));
}

// ── Logs: requests + events ──────────────────────────────────
/** Usage -> Requests: how each loaded model's time split between its slots (IDs) over the range. */
async function loadSlotUsage(rng, model) {
  const minutes = { "1m": 1, "5m": 5, "10m": 10, "15m": 15, "30m": 30, "1h": 60 }[rng] || 30;
  let models = [];
  try { models = (await api("GET", `/api/slots?minutes=${minutes}`)).models || []; } catch (e) { /* the engine may be down */ }
  models = models.filter((m) => (m.slots || []).length > 1 && (!model || m.model === model));
  const el = $("#rSlots");
  if (!models.length) { fill(el); return; }
  const colors = ["#61afef", "#e5c07b", "#98c379", "#c678dd", "#e06c75", "#56b6c2", "#d19a66", "#abb2bf"];
  fill(el, h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Per slot"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, `loaded models with more than one slot · the last ${minutes < 60 ? `${minutes} min` : "hour"} of each model's log`)),
    h("p", { class: "hint" }, "How much of each model's compute every slot (ID) got: the time it spent reading prompts and writing answers, out of all its slots' time, and the tokens it moved. The slots share the model's GPUs, so this is how its work split, not a separate GPU reading per slot."),
    models.map((m) => {
      const busy = m.slots.filter((x) => x.busy_s > 0);
      return h("div", { style: "margin:10px 0" },
        h("div", { class: "row", style: "gap:8px; margin-bottom:4px" }, h("span", { class: "strong mono-sm", title: m.model }, mname(m.model)), h("span", { class: "spacer" }),
          h("span", { class: "muted mono-sm" }, `${num(m.slots.reduce((a, x) => a + x.busy_s, 0), 0)} s of work`)),
        h("div", { class: "vbar", title: "share of the model's time per slot" }, busy.length
          ? busy.map((x) => h("i", { style: `width:${(x.share || 0) * 100}%; background:${colors[x.id % colors.length]}`, title: `ID ${x.id}: ${num((x.share || 0) * 100, 0)}% · ${num(x.busy_s, 0)} s` }))
          : h("i", { style: "width:0" })),
        h("div", { class: "table-wrap", style: "margin-top:6px" }, simpleTable(["ID", "Share", "Busy", "Requests", "Read (tokens)", "Written (tokens)", "Prefill avg t/s", "Decode avg t/s"],
          m.slots.map((x) => [h("span", {}, h("span", { class: "swatch", style: `--c:${colors[x.id % colors.length]}` }), `ID ${x.id}`),
            x.share != null ? `${num(x.share * 100, 0)}%` : DASH, `${num(x.busy_s, 0)} s`, x.requests || DASH,
            num(x.prefill.tokens, 0), num(x.decode.tokens, 0), x.prefill.avg != null ? num(x.prefill.avg, 0) : DASH, x.decode.avg != null ? num(x.decode.avg) : DASH]))));
    })));
}

async function loadRequests() {
  const rng = $("#rRange").value, model = $("#rModel").value;
  loadSlotUsage(rng, model);
  let res;
  try { res = await api("GET", `/api/requests?range=${rng}&limit=500${model ? `&model=${encodeURIComponent(model)}` : ""}`); } catch (e) { fail(e); return; }
  const url = S.settings?.integrations.engine_url;
  $("#rHint").textContent = url ? "synced from the engine" : "Request history appears once the engine is running.";
  if (!model) {
    const cur = $("#rModel").value;
    fill($("#rModel"), h("option", { value: "" }, "All models"), res.stats.map((s) => h("option", { value: s.model, title: s.model }, mname(s.model))));
    $("#rModel").value = cur;
  }
  const maxTg = Math.max(1, ...res.stats.map((s) => s.tg_avg || 0));
  renderTable($("#rStats"), [
    { key: "model", label: "Model", cell: (s) => h("span", { class: "strong", title: s.model || "" }, s.model ? mname(s.model) : DASH) },
    { key: "requests", label: "Requests", num: true, cell: (s) => num(s.requests, 0) },
    { key: "tg_avg", label: "Gen t/s avg", num: true, cell: (s) => h("div", { class: "bar-cell" }, num(s.tg_avg, 1), h("span", { class: "bar" }, h("i", { style: `width:${Math.round(((s.tg_avg || 0) / maxTg) * 100)}%` }))) },
    { key: "tg_max", label: "max", num: true, cell: (s) => num(s.tg_max, 1) },
    { key: "pp_avg", label: "Prompt t/s", num: true, cell: (s) => num(s.pp_avg, 0) },
    { key: "output_tokens", label: "Tokens in / out", num: true, cell: (s) => `${num(s.input_tokens, 0)} / ${num(s.output_tokens, 0)}` },
    { key: "errors", label: "Errors", num: true, cell: (s) => (s.errors ? h("span", { class: "pill bad" }, String(s.errors)) : "0") },
    { key: "last_ts", label: "Last", cell: (s) => h("span", { class: "muted" }, ago(s.last_ts)) },
  ], res.stats, { key: null, asc: false }, url ? "No requests in this range." : "No request history yet.");
  renderTable($("#rTable"), [
    { key: "ts", label: "When", cell: (r) => h("span", { class: "muted", title: new Date(r.ts * 1000).toLocaleString() }, ago(r.ts)) },
    { key: "model", label: "Model", cell: (r) => (r.model ? h("span", { title: r.model }, mname(r.model)) : DASH) },
    { key: "tokens_per_second", label: "Gen t/s", num: true, cell: (r) => num(r.tokens_per_second, 1) },
    { key: "prompt_per_second", label: "Prompt t/s", num: true, cell: (r) => prefillCell(r.prompt_per_second, r.prefill_high_tps, r.prefill_low_tps) },
    { label: "In / out", num: true, cell: (r) => `${num(r.input_tokens, 0)} / ${num(r.output_tokens, 0)}` },
    { key: "duration_ms", label: "Time", num: true, cell: (r) => (r.duration_ms ? `${num(r.duration_ms / 1000, 1)} s` : DASH) },
    { key: "status", label: "Status", cell: (r) => (r.status || r.error ? h("span", { class: `pill ${r.status >= 400 || r.error ? "bad" : "ok"}`, title: r.error || "" }, String(r.status || "error"))
      : h("span", { class: "muted", title: "the engine did not report a status for this request" }, DASH)) },
  ], res.requests, { key: null, asc: false }, "No requests.");
}

let lastEvents = [];
async function askAboutEvents() {
  const q = $("#eAsk").value.trim();
  if (!q) return toast("Type a question first.", "err");
  const box = $("#eAnswer"), b = $("#eAskBtn");
  b.disabled = true;
  fill(box, h("p", { class: "hint" }, "Asking the assistant… (the first question can take a moment while it loads)"));
  const lines = lastEvents.slice(0, 60).map((e) => `${new Date(e.ts * 1000).toLocaleString()} ${e.level} ${e.kind}: ${e.message}`);
  try {
    const r = await api("POST", "/api/assistant/ask", { question: q, title: "Events on screen", lines });
    fill(box, h("div", { class: "answer" }, h("div", { class: "muted mono-sm" }, `About the ${lines.length} events listed below`), h("div", { style: "white-space:pre-wrap" }, r.answer)));
  } catch (e) { fill(box, h("p", { class: "hint" }, e.message, " — set the assistant up under Assistant.")); } finally { b.disabled = false; }
}
const eventLine = (e) => `${new Date(e.ts * 1000).toLocaleString()} ${e.level} ${e.kind}: ${e.message}`;
function askAboutEvent(ev) {
  const i = lastEvents.indexOf(ev);
  const around = lastEvents.slice(Math.max(0, i - 6), i + 7).filter((x) => x !== ev);
  const q = h("input", { type: "text", value: ev.level === "info" ? "What does this mean?" : "Why did this happen, and what should I change?" });
  const answer = h("div");
  const ask = async () => {
    fill(answer, h("p", { class: "hint" }, "Asking… (the first question can take a moment while the model loads)"));
    try {
      const r = await api("POST", "/api/assistant/ask", { question: q.value, title: "The log entry asked about, then the entries around it",
        lines: [`>>> ${eventLine(ev)}`, ...around.map(eventLine)] });
      fill(answer, h("div", { class: "answer", style: "white-space:pre-wrap" }, r.answer));
    } catch (e) { fill(answer, h("p", { class: "hint" }, e.message)); }
  };
  q.addEventListener("keydown", (e) => { if (e.key === "Enter") ask(); });
  modal("Ask about this log entry", h("div", { class: "stack" },
    h("pre", { class: "pre", style: "white-space:pre-wrap" }, eventLine(ev)),
    h("div", { class: "row nowrap" }, q, btn("Ask", ask, "primary sm", "message")), answer,
    h("p", { class: "hint", style: "margin:0" }, `The assistant also gets the ${around.length} entries around it and everything in its memory about them.`)),
  [{ label: "Close", run: (c) => c() }]);
  ask();
}
// Events: errors and warnings first, the same message folded into one line with its count, routine noise hidden.
const EV_ROUTINE = [/^applied the scheduling plan/, /host facts changed/, /^converted .* -> WAV/, / loaded on GPU /, / unloaded$/,
  /^loaded the assistant's chat model/, /^chat reset/, /^rescanned the models folder/];
const isRoutine = (e) => e.level === "info" && EV_ROUTINE.some((re) => re.test(e.message));
// "GPU codebox:0" and "GPU 0,1" in old messages read with the cards' names now ("codebox · Radeon Pro VII")
const evText = (msg) => (!LIVEPC ? msg : msg.replace(/GPU ((?:[a-z0-9_-]+:)?\d+(?:,(?:[a-z0-9_-]+:)?\d+)*)/g, (_, ids) =>
  ids.split(",").map((id) => `${LIVEPC.cardPc(id).short} ${LIVEPC.cardName(id)}`).join(" + ")));
// the same message with its numbers taken out is the same event ("loaded in 12s" and "loaded in 9s")
const evKey = (e) => `${e.kind}|${e.level}|${e.message.replace(/\d+(\.\d+)?/g, "#").replace(/“[^”]*”/g, "“…”")}`;
let EVK = "";  // the kind chip picked
async function loadEvents() {
  const qs = new URLSearchParams({ limit: "2000" });
  for (const [k, id] of [["level", "#eLevel"], ["q", "#eQuery"]]) if ($(id).value.trim()) qs.set(k, $(id).value.trim());
  if ($("#eKind").value.trim()) EVK = $("#eKind").value.trim();
  let res;
  try { res = await api("GET", `/api/events?${qs}`); } catch (e) { fail(e); return; }
  lastEvents = res.events;
  for (const id of ["#eRoutine", "#eFold"]) { const el = $(id); if (el && !el.dataset.wired) { el.dataset.wired = "1"; el.addEventListener("change", () => loadEvents()); } }
  const routine = $("#eRoutine") && $("#eRoutine").checked, fold = !$("#eFold") || $("#eFold").checked;
  const all = res.events.filter((e) => routine || !isRoutine(e));
  // kind chips, with counts, for what is shown
  const kinds = Object.entries(all.reduce((a, e) => { a[e.kind] = (a[e.kind] || 0) + 1; return a; }, {})).sort((x, y) => y[1] - x[1]);
  const hiddenN = res.events.length - all.length;
  fill($("#eChips"), [["", `All ${all.length}`], ...kinds.map(([k, n]) => [k, `${k} ${n}`])].map(([k, l]) => h("button", { class: `chip${EVK === k ? " on" : ""}`,
    onclick: () => { EVK = k; $("#eKind").value = ""; loadEvents(); } }, l)),
    hiddenN && !routine ? h("span", { class: "muted", style: "margin-left:6px" }, `${hiddenN} routine hidden`) : null);
  const shown = all.filter((e) => !EVK || e.kind === EVK);
  // fold: one row per message, newest first, with how often and when it first and last happened
  let rows = shown.map((e) => ({ ...e, n: 1, first: e.ts, last: e.ts, items: [e] }));
  if (fold) {
    const by = new Map();
    for (const e of shown) { const k = evKey(e); const g = by.get(k);
      if (g) { g.n++; g.first = Math.min(g.first, e.ts); g.items.push(e); } else by.set(k, { ...e, n: 1, first: e.ts, last: e.ts, items: [e] }); }
    rows = [...by.values()];
  }
  const rank = { error: 0, warn: 1, info: 2 };
  const problems = rows.filter((r) => r.level !== "info").sort((x, y) => rank[x.level] - rank[y.level] || y.last - x.last);
  fill($("#eTop"), problems.length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Errors and warnings"), h("span", { class: "spacer" }),
    h("span", { class: "hint", style: "margin:0" }, `${problems.length}${fold ? " different" : ""}, newest first`)),
    h("div", { class: "stack", style: "gap:6px" }, problems.slice(0, 12).map((r) => h("div", { class: "row", style: "gap:8px;align-items:flex-start" },
      h("span", { class: `pill ${r.level === "error" ? "bad" : "warn"}` }, r.level), h("span", { class: "chip" }, r.kind),
      h("span", { style: "flex:1" }, evText(r.message), r.n > 1 ? h("span", { class: "muted" }, ` ×${r.n}`) : null),
      h("span", { class: "muted nowrap", title: new Date(r.last * 1000).toLocaleString() }, ago(r.last)),
      iconBtn("message", "Ask the assistant about this", () => askAboutEvent(r), "ghost"))))) : null);
  const lvl = { error: "bad", warn: "warn", info: "" };
  const detail = (r) => { const d = r.items.slice(0, 20).map((e) => `${new Date(e.ts * 1000).toLocaleString()}  ${e.message}${e.data ? `\n    ${typeof e.data === "string" ? e.data : JSON.stringify(e.data)}` : ""}`).join("\n");
    modal(`${r.kind}: ${r.n} time${r.n === 1 ? "" : "s"}`, h("pre", { class: "pre", style: "max-height:60vh;overflow:auto;white-space:pre-wrap" }, d + (r.n > 20 ? `\n… and ${r.n - 20} more` : "")), [{ label: "Close", run: (c) => c() }]); };
  renderTable($("#evTable"), [
    { key: "last", label: "Last", sort: (r) => r.last, cell: (r) => h("span", { class: "muted nowrap", title: new Date(r.last * 1000).toLocaleString() }, ago(r.last)) },
    { key: "level", label: "", cell: (r) => (r.level === "info" ? h("span", { class: "muted" }, "·") : h("span", { class: `pill ${lvl[r.level] || ""}` }, r.level)) },
    { key: "kind", label: "Kind", cell: (r) => h("span", { class: "chip" }, r.kind) },
    { label: "What happened", cell: (r) => h("td", { style: "white-space:normal;min-width:280px" }, evText(r.message),
      r.n > 1 ? h("span", { class: "muted" }, ` ×${r.n} · first ${ago(r.first)}`) : null) },
    { label: "", cell: (r) => h("td", { class: "actions" }, iconBtn("eye", "Every time it happened, with its details", () => detail(r), "ghost"),
      iconBtn("message", "Ask the assistant about this entry", () => askAboutEvent(r), "ghost")) },
  ], rows, { key: "last", asc: false }, routine ? "Nothing logged yet." : "Nothing but routine events. Turn on Show routine to see them.");
}

// ----- Usage → Overview: what the models were asked for, by whom, over a range -------------------------------
const UO = { range: (() => { try { return localStorage.getItem("usageRange") || "24h"; } catch (e) { return "24h"; } })(), data: null };
const UO_RANGES = [["1h", "1 hour"], ["6h", "6 hours"], ["24h", "24 hours"], ["7d", "7 days"], ["30d", "30 days"]];
const kfmt = (n) => (n >= 1e6 ? `${num(n / 1e6, 1)}M` : n >= 1e4 ? `${num(n / 1e3, 0)}k` : num(n || 0, 0));
async function loadUsageOverview() {
  fill($("#uoRange"), UO_RANGES.map(([v, l]) => h("button", { class: UO.range === v ? "on" : "", onclick: () => {
    UO.range = v; try { localStorage.setItem("usageRange", v); } catch (e) { /* private window */ } loadUsageOverview(); } }, l)));
  try { UO.data = await api("GET", `/api/usage?range=${UO.range}`); } catch (e) { fill($("#uoBody"), h("div", { class: "card" }, h("p", { class: "hint" }, e.message))); return; }
  if (!LIVEPC) { try { const L = await api("GET", "/api/schedule/live"); LIVEPC = pcIndex(L, L.pool); } catch (e) { /* names stay ids */ } }
  renderUsageOverview();
}
function renderUsageOverview() {
  const d = UO.data, t = d.total;
  const tile = (label, value, sub = "") => h("div", { class: "stat" }, h("div", { class: "k" }, label), h("div", { class: "v" }, value), sub ? h("div", { class: "muted", style: "font-size:11px" }, sub) : null);
  const tiles = h("div", { class: "stats", style: "grid-template-columns:repeat(auto-fill,minmax(170px,1fr));margin-bottom:12px" },
    tile("Requests", kfmt(t.requests), `${t.models} model${t.models === 1 ? "" : "s"} · ${t.apps} app${t.apps === 1 ? "" : "s"}`),
    tile("Tokens in", kfmt(t.input_tokens), "prompts, documents, audio"),
    tile("Tokens out", kfmt(t.output_tokens), "answers"),
    tile("Errors", t.errors ? h("span", { style: "color:var(--red)" }, kfmt(t.errors)) : "0", t.requests ? `${num((t.errors / t.requests) * 100, 1)}% of requests` : ""),
    tile("Busiest model", t.busiest ? mname(t.busiest) : DASH, t.busiest && d.models[0] ? `${kfmt(d.models[0].requests)} requests` : ""));
  // requests over time, stacked by model
  const tl = d.timeline, n = tl.series.length ? tl.series[0].counts.length : 0;
  const tot = Array.from({ length: n }, (_, i) => tl.series.reduce((a, s) => a + s.counts[i], 0));
  const peak = Math.max(1, ...tot);
  const colOf = (m) => (m === "other" ? "var(--muted, #888)" : segColor(m));
  const when = (i) => new Date((tl.start + i * tl.step) * 1000);
  const fmtWhen = (dt) => (tl.step * n > 2 * 86400 ? dt.toLocaleDateString([], { month: "short", day: "numeric" }) : dt.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }));
  const bars = h("div", { class: "uo-bars" }, Array.from({ length: n }, (_, i) => h("div", { class: "uo-bar", title: `${fmtWhen(when(i))}: ${tot[i]} request${tot[i] === 1 ? "" : "s"}\n` +
      tl.series.filter((s) => s.counts[i]).map((s) => `${s.model === "other" ? "other models" : mname(s.model)}: ${s.counts[i]}`).join("\n") },
    tl.series.map((s) => (s.counts[i] ? h("i", { style: `height:${(s.counts[i] / peak) * 100}%;background:${colOf(s.model)}` }) : null)))));
  const legend = h("div", { class: "vbar-legend" }, tl.series.map((s) => h("span", { style: `--c:${colOf(s.model)}`, "data-model": s.model === "other" ? null : s.model }, s.model === "other" ? "other models" : mname(s.model))));
  const timeline = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Requests over time"), h("span", { class: "spacer" }),
    h("span", { class: "hint", style: "margin:0" }, n ? `${fmtWhen(when(0))} – now · peak ${peak} per ${tl.step >= 3600 ? `${num(tl.step / 3600, 0)} h` : `${num(tl.step / 60, 0)} min`}` : "")),
    t.requests ? [bars, legend] : h("p", { class: "hint" }, "No requests in this range."));
  // per model
  const where = (id) => { const m = ((SC.live && SC.live.pool && SC.live.pool.models) || []).find((x) => x.id === id);
    return m && m.state !== "stopped" && LIVEPC ? placeCell(LIVEPC.modelPlace(id), LIVEPC, { none: DASH }) : h("span", { class: "muted" }, m ? "not loaded" : DASH); };
  const mt = h("table");
  renderTable(mt, [
    { key: "model", label: "Model", sort: (r) => r.model, cell: (r) => h("td", { class: "cell-model", "data-model": r.model, title: r.model }, h("span", { class: "swatch", style: `--c:${segColor(r.model)}` }), mname(r.model),
      r.apps.length ? h("div", { class: "cell-sub" }, `from ${r.apps.join(", ")}`) : null) },
    { key: "requests", label: "Requests", num: true, sort: (r) => r.requests, cell: (r) => kfmt(r.requests) },
    { key: "tin", label: "Tokens in", num: true, sort: (r) => r.input_tokens, cell: (r) => kfmt(r.input_tokens) },
    { key: "tout", label: "Tokens out", num: true, sort: (r) => r.output_tokens, cell: (r) => (r.output_tokens ? kfmt(r.output_tokens) : DASH) },
    { key: "tps", label: "Speed", num: true, sort: (r) => r.tps_avg || 0, cell: (r) => (r.tps_avg ? `${num(r.tps_avg, 0)} t/s` : DASH) },
    { key: "p95", label: "Slowest 5%", num: true, sort: (r) => r.seconds_p95 || 0, cell: (r) => (r.seconds_p95 != null ? `${num(r.seconds_p95, r.seconds_p95 < 10 ? 1 : 0)} s` : DASH) },
    { key: "err", label: "Errors", num: true, sort: (r) => r.errors, cell: (r) => (r.errors ? h("span", { class: "bad" }, r.errors) : DASH) },
    { label: "Running on", cell: (r) => h("td", {}, where(r.model)) },
    { key: "last", label: "Last", sort: (r) => r.last_ts, cell: (r) => ago(r.last_ts) },
  ], d.models, { key: "requests", asc: false }, "No requests in this range.");
  const at = h("table");
  renderTable(at, [
    { key: "app", label: "App", sort: (r) => r.app, cell: (r) => h("b", {}, r.app) },
    { key: "requests", label: "Requests", num: true, sort: (r) => r.requests, cell: (r) => kfmt(r.requests) },
    { key: "tokens", label: "Tokens", num: true, sort: (r) => r.tokens, cell: (r) => kfmt(r.tokens) },
    { key: "err", label: "Errors", num: true, sort: (r) => r.errors, cell: (r) => (r.errors ? h("span", { class: "bad" }, r.errors) : DASH) },
    { label: "Mostly asks", cell: (r) => h("td", { style: "white-space:normal" }, r.models.map((m) => h("span", { class: "chip", style: "margin:1px" }, `${mname(m.model)} ${kfmt(m.requests)}`))) },
    { key: "last", label: "Last", sort: (r) => r.last_ts, cell: (r) => ago(r.last_ts) },
  ], d.apps, { key: "requests", asc: false }, "No apps in this range.");
  $("#uoNote").textContent = "from the engine's request history · right-click a model for its menu";
  bindLiveContextMenu($("#uoBody"));
  fill($("#uoBody"), tiles, timeline,
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Models")), h("div", { class: "table-wrap capped" }, mt)),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Apps"), h("span", { class: "spacer" }), h("span", { class: "hint", style: "margin:0" }, "who calls what, by each request's app name or address")),
      h("div", { class: "table-wrap" }, at)));
}

async function refreshLogsNav() {
  try {
    const res = await api("GET", "/api/events?level=error&hours=24&limit=100");
    fill($("#navLogs"), res.events.length ? [String(res.events.length), h("span", { class: "dot bad", title: "errors in the last 24h" })] : null);
  } catch (e) { /* ignore */ }
}

// Live: the Usage page refreshes every 2 seconds instead of only on short ranges. Remembered per browser.
const usageLive = () => { try { return localStorage.getItem("usageLive") === "1"; } catch (e) { return false; } };
function wireUsageControls() {
  const live = $("#uLive"), btn = $("#uRefresh");
  if (!live || live.dataset.wired) return;
  live.dataset.wired = "1";
  live.checked = usageLive();
  live.addEventListener("change", () => {
    try { localStorage.setItem("usageLive", live.checked ? "1" : "0"); } catch (e) { /* private window */ }
    if (live.checked) loadLogs();  // the poll loop picks the faster pace on its next round
  });
  btn.onclick = async () => {
    btn.disabled = true;
    try { await loadLogs(); } finally { btn.disabled = false; }
  };
}
function loadLogs() {
  const pane = $(".tabs[data-tabs=logs] button.on")?.dataset.pane || "overview";
  wireUsageControls();
  if (pane === "overview") return loadUsageOverview();
  if (pane === "gpu") return loadGpu();
  if (pane === "requests") return loadRequests();
  if (pane === "offargos") return loadOffArgos();
  return loadEvents();
}

// ── Usage → Off-Argos: GPU memory Argos did not start ────────
// Stop and Kill always show their dry run first: what would be sent to which process, and what it frees.
async function stopPlan(p, hard) {
  let plan;
  try { plan = await api("POST", `/api/gpu/processes/${p.pid}/kill`, { hard, dry_run: true }); } catch (e) { return fail(e); }
  const lines = [h("p", { style: "margin-top:0" }, h("b", {}, "Dry run, nothing has been done. "), `Argos would ${plan.would}.`),
    plan.note ? h("p", { class: "hint" }, plan.note) : null,
    plan.host_command ? h("pre", { class: "pre" }, plan.host_command) : null];
  const actions = [{ label: "Close", run: (c) => c() }];
  if (plan.allowed) actions.push({ label: hard ? "Kill it now" : "Stop it now", cls: "danger", run: async (c) => {
    c();
    try { const x = await api("POST", `/api/gpu/processes/${p.pid}/kill`, { hard, force: true }); toast(`${p.name}: ${x.result}.`, "ok"); } catch (e) { fail(e); }
    setTimeout(loadOffArgos, 1500);
  } });
  modal(`${hard ? "Kill" : "Stop"} · PID ${p.pid}`, h("div", {}, lines), actions);
}

const OW = { pid: null, timer: 0 };
function watchProc(pid) {
  OW.pid = pid;
  clearInterval(OW.timer);
  const tick = async () => {
    if (OW.pid !== pid || S.view !== "logs") { clearInterval(OW.timer); return; }
    let r;
    try { r = (await api("GET", `/api/gpu/processes/${pid}`)).process; } catch (e) { fill($("#oaWatch"), h("div", { class: "card" }, h("div", { class: "empty" }, `PID ${pid}: ${e.message}`))); clearInterval(OW.timer); return; }
    const I = r.info || {}, V = r.server;
    const up = I.started_at ? dur(serverNow() - I.started_at) : DASH;
    fill($("#oaWatch"), h("div", { class: "card" },
      h("div", { class: "card-head" }, h("h2", {}, `Watching PID ${r.host_pid || r.pid} · ${r.name}`),
        h("span", { class: `pill ${I.alive === false ? "bad" : "ok"}` }, I.alive === false ? "gone" : "running"),
        h("span", { class: "spacer" }), h("span", { class: "hint", style: "margin:0" }, "refreshes every 3 s · read only"),
        btn("Stop watching", () => { OW.pid = null; clearInterval(OW.timer); fill($("#oaWatch")); }, "sm ghost")),
      h("div", { class: "stats" },
        h("div", { class: "stat" }, h("div", { class: "k" }, "Up for"), h("div", { class: "v" }, up)),
        h("div", { class: "stat" }, h("div", { class: "k" }, "GPU"), h("div", { class: "v" }, r.gpu || DASH)),
        h("div", { class: "stat" }, h("div", { class: "k" }, "VRAM"), h("div", { class: "v" }, r.vram_gib != null ? num(r.vram_gib, 2) : "—", h("small", {}, r.vram_gib != null ? "GiB" : "not reported"))),
        h("div", { class: "stat" }, h("div", { class: "k" }, "RAM"), h("div", { class: "v" }, I.ram_gib != null ? num(I.ram_gib, 2) : DASH, h("small", {}, "GiB"))),
        V ? h("div", { class: "stat" }, h("div", { class: "k" }, "Doing"), h("div", { class: "v" }, V.slots_busy ? `${V.slots_busy} of ${V.slots} busy` : V.slots != null ? "idle" : (V.health || "?"))) : null),
      kvTable([
        ["Command", h("span", { class: "mono-sm" }, r.cmd || DASH)],
        ["Started by", I.parent ? `${I.parent} (PID ${I.parent_pid})` : I.alive === null ? "outside this container" : DASH],
        ["Started", I.started_at ? new Date(I.started_at * 1000).toLocaleString() : DASH],
        ["Listens on", r.port ? `port ${r.port}` : DASH],
        ["Server", V ? `${V.health} at ${V.url}${V.model ? ` · model ${V.model}` : ""}${V.n_ctx ? ` · ${num(V.n_ctx, 0)} context` : ""}${V.build ? ` · build ${V.build}` : ""}` : "does not answer HTTP on its port"],
        V && (V.work || []).length ? ["Working on", (V.work || []).map((w) => `slot ${w.slot}: ${w.prompt_total ? `prompt ${num(w.prompt_done || 0, 0)} of ${num(w.prompt_total, 0)} tokens read` : "a request"}${w.decoded ? `, ${num(w.decoded, 0)} tokens written` : ""}`).join(" · ")] : null,
        ...(() => { const X = r.extra || {}; if (!Object.keys(X).length) return [];
          return [
            ["Container", X.container || DASH],
            ["User", X.user || DASH],
            ["Folder", X.cwd ? h("span", { class: "mono-sm" }, X.cwd) : DASH],
            ["CPU", X.cpu_pct != null ? `${num(X.cpu_pct, 1)}%${X.threads ? ` · ${X.threads} threads` : ""}` : DASH],
            ["Model files open", (X.model_files || []).length ? h("span", { class: "mono-sm" }, X.model_files.join("\n")) : DASH],
            ["Listening on", (X.listening || []).length ? X.listening.map((p) => `port ${p}`).join(", ") : DASH],
            ["GPU settings", Object.keys(X.gpu_env || {}).length ? h("span", { class: "mono-sm" }, Object.entries(X.gpu_env).map(([k, v]) => `${k}=${v}`).join("  ")) : "none set"],
          ]; })(),
        ["Logs", r.logs],
      ].filter(Boolean)),
      r.log ? h("pre", { class: "log", style: "max-height:260px;margin-top:8px" }, r.log.text || "(empty)") : null,
      h("div", { class: "row", style: "margin-top:10px;gap:6px" },
        h("span", { class: "hint", style: "margin:0" }, "To end it (both show a dry run first):"),
        r.visible === false ? null : btn("Stop…", () => stopPlan(r, false), "sm ghost"),
        r.visible === false ? null : btn("Kill…", () => stopPlan(r, true), "sm danger"))));
  };
  tick();
  OW.timer = setInterval(tick, 3000);
}

async function loadOffArgos() {
  const table = $("#oaTable");
  fill($("#oaNote"), "reading…");
  let r;
  try { r = await api("GET", "/api/gpu/processes"); } catch (e) { fill(table, h("tbody", {}, h("tr", {}, h("td", {}, e.message)))); fill($("#oaNote")); return; }
  const all = r.processes || [], off = all.filter((p) => !p.argos);
  const sum = (xs) => xs.reduce((a, p) => a + (p.vram_gib || 0), 0);
  const stat = (k, v, unit) => h("div", { class: "stat" }, h("div", { class: "k" }, k), h("div", { class: "v" }, v, unit && h("small", {}, unit)));
  fill($("#oaNote"), r.tool ? `read from ${r.tool}` : "");
  fill($("#oaStats"), stat("Off-Argos", off.some((p) => p.vram_gib == null) ? "?" : num(sum(off), 1), off.some((p) => p.vram_gib == null) ? "not reported" : "GiB"), stat("Processes", off.length), stat("Argos's own", num(sum(all.filter((p) => p.argos)), 1), "GiB"));
  const hostCmds = (p) => `ps -o pid,ppid,etime,comm,args -p ${p.host_pid || p.pid}
cat /proc/${p.host_pid || p.pid}/cgroup
kill ${p.host_pid || p.pid}`;
  const stop = async (p, hard) => {
    if (!(await confirmBox(`${hard ? "Kill" : "Stop"} ${p.name} (PID ${p.pid})${p.vram_gib ? `, holding ${num(p.vram_gib, 1)} GiB` : ""}? Argos did not start it.`, hard ? "Kill" : "Stop"))) return;
    try { const x = await api("POST", `/api/gpu/processes/${p.pid}/kill`, { hard }); toast(`${p.name}: ${x.result}.`, "ok"); } catch (e) { fail(e); }
    setTimeout(loadOffArgos, 1500);
  };
  renderTable(table, [
    { label: "PID", num: true, cell: (p) => h("td", { class: "num", title: p.local_pid && p.host_pid && p.local_pid !== p.host_pid ? `host PID ${p.host_pid}` : "" }, String(p.host_pid || p.pid)) },
    { label: "Process", cell: (p) => (p.visible === false ? h("span", { class: "muted", title: "outside this container: only its PID and memory are known here" }, "not visible from Argos") : p.name) },
    { label: "GPU", cell: (p) => gpuList(p.gpu) },
    { label: "VRAM", num: true, cell: (p) => (p.vram_gib != null ? gib(p.vram_gib) : DASH) },
    { label: "Doing anything?", cell: (p) => (p.busy == null ? DASH : p.busy ? h("span", { class: "pill warn", title: `GPU compute units in use: ${p.cu_occupancy || 0}` }, "working") : h("span", { class: "pill", title: "no GPU work and no memory transfers in the last moment: idle, or left behind" }, "idle")) },
    { label: "Command", cell: (p) => h("td", { class: "mono-sm", title: p.cmd || "", style: "max-width:260px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" }, p.cmd || DASH) },
    { label: "", cell: (p) => h("td", { class: "actions nowrap" }, p.visible === false
      ? btn("Commands for the host", () => modal(`PID ${p.host_pid || p.pid} on the host`, h("div", {},
          h("p", { class: "hint", style: "margin-top:0" }, "Run these on the Unraid host (or any shell that sees all processes): the first names it, the second shows which container it belongs to, the third stops it."),
          h("pre", { class: "pre" }, hostCmds(p))), [{ label: "Copy", run: () => copyText(hostCmds(p)) }, { label: "Close", run: (c) => c() }]), "sm")
      : [btn("Watch", () => watchProc(p.pid), "sm primary", "eye"), " ", btn("Stop…", () => stopPlan(p, false), "sm ghost"), " ", btn("Kill…", () => stopPlan(p, true), "sm danger")]) },
  ], off, { key: null }, "Nothing outside Argos is using the GPUs.");

  fill($("#oaHint"), off.some((p) => p.visible === false)
    ? "Some of these run in another container or on the host. Argos sees them through the kernel, so it knows their PID, card, memory and whether they are working, but not their name. Give the Argos container the host's PID namespace (pid: host in docker-compose) and it shows their names and can stop them here."
    : r.note || "");
}

// ── Logs: what is really on the GPUs ─────────────────────────
async function loadGpuProcs() {
  const table = $("#gpuProcs");
  let r;
  try { r = await api("GET", "/api/gpu/processes"); } catch (e) { fill(table, h("tbody", {}, h("tr", {}, h("td", {}, e.message)))); return; }
  const total = (r.processes || []).reduce((a, p) => a + (p.vram_gib || 0), 0);
  $("#gpuProcNote").textContent = r.tool ? `read with ${r.tool}${total ? ` · ${num(total, 1)} GiB across ${r.processes.length} process(es)` : ""}` : "";
  const kill = async (p, hard) => {
    const what = `${p.name} (PID ${p.pid})${p.vram_gib ? `, ${num(p.vram_gib, 1)} GiB` : ""}`;
    const owned = (p.owner || "").startsWith("model ");
    if (!(await confirmBox(owned ? `${what} is ${p.owner}, loaded by the engine. Unload it from Schedule → Live instead. Kill it anyway?` : `Stop ${what}? ${p.owner || "Argos did not start it."}`, hard ? "Kill" : "Stop"))) return;
    try { const res = await api("POST", `/api/gpu/processes/${p.pid}/kill`, { force: owned, hard }); toast(`${p.name}: ${res.result}.`, "ok"); } catch (e) { fail(e); }
    setTimeout(loadGpuProcs, 1200);
  };
  // a model the engine started over SSH runs in the llama.cpp container: Argos names it from the cards and
  // memory it holds, and unloads it through the engine (it cannot signal a process it cannot see)
  const unload = async (p) => {
    if (!(await confirmBox(`Unload ${mname(p.model)}? The engine stops it and frees its ${num(p.vram_gib || 0, 1)} GiB.`, "Unload"))) return;
    try { await api("POST", `/api/schedule/live/${encodeURIComponent(p.model)}/unload`); toast(`Unloading ${mname(p.model)}.`, "ok"); } catch (e) { fail(e); }
    setTimeout(loadGpuProcs, 2000);
  };
  renderTable(table, [
    { label: "PID", num: true, cell: (p) => h("td", { class: "num", title: p.local_pid && p.host_pid && p.local_pid !== p.host_pid ? `host PID ${p.host_pid}` : "" }, String(p.host_pid || p.pid)) },
    { label: "Process", cell: (p) => (p.visible === false
      ? h("span", { class: "muted", title: "in another container: only its PID, cards and memory are known here" }, p.matched ? "llama-server (other container)" : "not visible from Argos")
      : p.name) },
    { label: "GPU", cell: (p) => gpuList(p.gpu) },
    { label: "VRAM", num: true, cell: (p) => (p.vram_gib != null ? gib(p.vram_gib) : DASH) },
    { label: "Started by", cell: (p) => (p.self ? "this app" : p.owner
      ? h("span", { class: "pill ok", title: p.matched ? `Argos started it over SSH, in the llama.cpp container: matched ${p.matched}, since its command cannot be read from here` : "" }, p.owner, p.matched ? " · over SSH" : "")
      : p.seen_on ? h("span", { class: "pill", title: "Seen over SSH in that server's container (same card and memory). Argos did not start it." }, `in ${p.seen_on}`)
      : h("span", { class: "pill warn", title: "Argos does not know this process: another container, a leftover, or something you started by hand." }, "unknown")) },
    { label: "Command", cell: (p) => h("td", { class: "mono-sm", title: p.cmd, style: "max-width:220px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" }, p.cmd || DASH) },
    { label: "", cell: (p) => (p.self ? "" : p.matched
      ? h("td", { class: "actions nowrap" }, btn("Unload", () => unload(p), "sm ghost"))
      : h("td", { class: "actions nowrap" }, btn("Stop", () => kill(p, false), "sm ghost"), " ", btn("Kill", () => kill(p, true), "sm danger"))) },
  ], r.processes || [], { key: null }, r.note || "Nothing is using the GPUs.");
}

// ── Logs: every llama-server's own output ───────────────────
const SL = { sel: null, len: -1, auto: true, slot: "", slots: [], pc: "*" };
try { SL.perSlot = localStorage.getItem("argos.logs.perSlot") === "1"; } catch (e) { SL.perSlot = false; }
function slSources() {
  const engine = S.launches.filter((l) => l.engine), local = S.launches.filter((l) => !l.engine);
  return { engine, local, all: [...engine, ...local, { launch_id: "proxy", base_model: "Engine: routing and loads", special: true },
    { launch_id: "upstream", base_model: "Engine: all model output", special: true }] };
}
function renderServerLogSources() {
  const { engine, local, all } = slSources();
  // until you pick one, show the first running model (the launches may arrive after the first render)
  if (!SL.sel || SL.auto || !all.some((x) => x.launch_id === SL.sel)) {
    const pick = (engine[0] || local.find((l) => l.running) || all[0]).launch_id;
    if (pick !== SL.sel) SL.len = -1;
    SL.sel = pick; SL.auto = true;
  }
  const item = (l, sub) => {
    const [dot] = l.special ? ["", ""] : launchState(l);
    return h("div", { class: `src${l.launch_id === SL.sel ? " sel" : ""}`, onclick: () => { SL.sel = l.launch_id; SL.auto = false; SL.len = -1; renderServerLogSources(); loadServerLogs(true); } },
      h("span", { class: `dot ${dot}` }), h("div", { style: "min-width:0" }, h("div", { class: "t", title: l.base_model }, l.profile_name || mname(l.base_model) || l.launch_id), h("div", { class: "s" }, sub)));
  };
  // one group per PC when models run on more than one (GPU nodes): this PC first, then by name
  const pcs = [...new Set(engine.map((l) => l.machine || ""))].sort((a, b) => (a === b ? 0 : !a ? -1 : !b ? 1 : a.localeCompare(b)));
  const pcPick = $("#slPc");
  if (pcPick) {
    const keep = SL.pc && pcs.includes(SL.pc) ? SL.pc : "*";
    SL.pc = keep;
    const sig = pcs.join("|");  // refilled only when the PCs change: a poll must not close the open list
    if (pcPick.dataset.sig !== sig) {
      pcPick.dataset.sig = sig;
      fill(pcPick, [["*", "Every PC"], ...pcs.map((m) => [m, m ? m : thisPc()])].map(([v, l]) => h("option", { value: v }, l)));
    }
    pcPick.value = keep;
    pcPick.hidden = pcs.length < 2;
    if (!pcPick.dataset.wired) { pcPick.dataset.wired = "1"; pcPick.addEventListener("change", () => { SL.pc = pcPick.value; renderServerLogSources(); }); }
  }
  const shown = pcs.filter((m) => !SL.pc || SL.pc === "*" || SL.pc === m);
  const engineItems = (list) => list.map((l) => item(l, `${launchState(l)[1]} · ${uptime(l.started_at)}`));
  fill($("#slSources"),
    h("div", { class: "grp" }, "Running in the engine"),
    !engine.length ? h("div", { class: "hint", style: "margin:0 8px" }, "No model loaded.")
      : pcs.length < 2 ? engineItems(engine)
        : shown.map((m) => [h("div", { class: "grp pc", title: m ? `Models the engine runs on ${m}` : "Models the engine runs on this PC" }, `On ${m || "this PC"}`),
          engineItems(engine.filter((l) => (l.machine || "") === m))]),
    local.length ? [h("div", { class: "grp" }, "Launched here"), local.map((l) => item(l, `:${l.port} · ${launchState(l)[1]}`))] : null,
    h("div", { class: "grp" }, "Engine"), all.filter((x) => x.special).map((l) => item(l, l.launch_id)));
  fill($("#navServerLogs"), engine.length ? String(engine.length) : null);
}
const SL_ERR = /error|failed|out of memory|exception|invalid argument|abort|fatal|cannot|unable/i;
// llama.cpp finding no GPU: expected for a model kept off the GPUs (CPU only), a real problem for any other
const SL_NO_GPU = /no (ROCm|CUDA)-capable device|failed to initialize (ROCm|CUDA)|no usable GPU found|gpu-layers option will be ignored|compiled without GPU support|consult docs\/build\.md/i;
const runsOnCpu = (src) => !!src && (src.on_cpu || /(HIP|CUDA|ROCR)_VISIBLE_DEVICES=-1\b|(^|\s)(-ngl|--n-gpu-layers|--gpu-layers)[ =]0\b/.test(src.command || ""));
const slErr = (line, cpu) => SL_ERR.test(line) && !(cpu && SL_NO_GPU.test(line));
const SL_PERF = /eval time|tokens per second|t\/s|prompt eval/i;
async function loadServerLogs(force) {
  renderServerLogSources();
  const id = SL.sel;
  if (!id) return;
  const special = id === "proxy" || id === "upstream";
  const url = special ? `/api/engine/log/${id}?tail=400000` : `/api/launches/${encodeURIComponent(id)}/log?tail=400000`;
  try {
    const res = await fetch(url);
    const text = res.ok ? await res.text() : `(no log: HTTP ${res.status})`;
    if (id !== SL.sel || (!force && text.length === SL.len)) return;
    SL.len = text.length;
    const src = slSources().all.find((x) => x.launch_id === id);
    $("#slTitle").textContent = (src ? (src.profile_name || src.base_model || id) : id) + (src && src.machine ? ` · on ${src.machine}` : "");
    const q = $("#slFilter").value.trim().toLowerCase(), errOnly = $("#slErrors").checked;
    const cpu = runsOnCpu(src) || /(HIP|CUDA|ROCR)_VISIBLE_DEVICES=-1\b/.test(text);
    const slotRe = SL.perSlot && SL.slot !== "" ? new RegExp(`\\bid\\s+${SL.slot}\\s*\\|`) : null;
    const lines = text.split("\n").filter((l) => (!q || l.toLowerCase().includes(q)) && (!errOnly || slErr(l, cpu)) && (!slotRe || slotRe.test(l)));
    const pre = $("#slLog");
    const atBottom = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
    fill(pre, lines.length ? lines.map((line) => {
      const cls = slErr(line, cpu) ? "ln-err" : cpu && SL_NO_GPU.test(line) ? "muted" : SL_PERF.test(line) ? "ln-perf" : /listening|all slots are idle|model loaded/i.test(line) ? "ln-ok" : "";
      return [cls ? h("span", { class: cls }, line) : line, "\n"];
    }) : h("span", { class: "muted" }, text ? "No line matches." : "Nothing logged yet."));
    if ($("#slFollow").checked && (atBottom || force)) pre.scrollTop = pre.scrollHeight;
    // per-request speeds, as llama-server printed them. Lines can carry a timestamp and a slot prefix
    // ("2.59.000 I slot print_timing: id 1 | task 0 | eval time = ..."), so "eval time" is matched anywhere
    // on the line, except as part of "prompt eval time". A build that prints no timing block at the end
    // still reports each request's speed as it goes (n_gen = N, tg = X t/s): its last value per task.
    let dec = [...text.matchAll(/(?<!prompt )\beval time.*?([\d.]+) tokens per second/gi)].map((m) => +m[1]);
    if (!dec.length) {
      const byTask = new Map();
      for (const m of text.matchAll(/task\s+(\d+)\s*\|\s*n_gen\s*=\s*\d+,\s*tg\s*=\s*([\d.]+)/g)) byTask.set(m[1], +m[2]);
      dec = [...byTask.values()];
    }
    const pre_ = [...text.matchAll(/prompt eval time.*?([\d.]+) tokens per second/gi)].map((m) => +m[1]);
    const errs = text.split("\n").filter((l) => slErr(l, cpu)).length;
    const stat = (k, v, unit) => h("div", { class: "stat" }, h("div", { class: "k" }, k), h("div", { class: "v" }, v, unit && h("small", {}, unit)));
    if (!special && SL.perSlot) {
      try { SL.slots = (await api("GET", `/api/launches/${encodeURIComponent(id)}/slots`)).slots || []; } catch (e) { SL.slots = []; }
    } else SL.slots = [];
    renderSlotPick();
    const one = SL.perSlot && SL.slot !== "" ? SL.slots.find((x) => String(x.id) === String(SL.slot)) : null;
    if (one) {
      fill($("#slStats"), [
        stat(`ID ${one.id}`, slotState(one)),
        stat("Requests", one.requests || DASH),
        stat("Decode last", one.decode.last != null ? num(one.decode.last) : DASH, one.decode.last != null ? "t/s" : ""),
        stat("Decode low–high", one.decode.low != null ? `${num(one.decode.low)}–${num(one.decode.high)}` : DASH, one.decode.low != null ? "t/s" : ""),
        stat("Prefill last", one.prefill.last != null ? num(one.prefill.last, 0) : DASH, one.prefill.last != null ? "t/s" : ""),
        stat("Context used", one.ctx_used != null ? `${num(one.ctx_used / 1000, 1)}k${one.n_ctx ? ` / ${num(one.n_ctx / 1000, 0)}k` : ""}` : DASH),
        stat("Share of the time", one.share != null ? `${num(one.share * 100, 0)}%` : DASH),
      ]);
      renderSlotTable();
      return;
    }
    renderSlotTable();
    fill($("#slStats"), special ? null : [
      stat("Requests", dec.length || DASH),
      stat("Decode last", dec.length ? num(dec[dec.length - 1]) : DASH, dec.length ? "t/s" : ""),
      stat("Decode low–high", dec.length ? `${num(Math.min(...dec))}–${num(Math.max(...dec))}` : DASH, dec.length ? "t/s" : ""),
      stat("Prefill last", pre_.length ? num(pre_[pre_.length - 1], 0) : DASH, pre_.length ? "t/s" : ""),
      stat("Error lines", errs ? h("span", { style: "color:var(--danger)" }, String(errs)) : "0"),
    ]);
  } catch (e) { /* the engine may be restarting */ }
}
// ── Logs → Saved runs: engine output on persistent disk (model runs, benchmarks, checklist runs) ──
const RL = { data: null, sel: null, len: -1, closed: new Set(), sort: { key: null, asc: false }, busy: false };
const RL_ORDER = ["model", "bench", "checklist"];
function rlSize(b) {
  if (b == null) return DASH;
  return b < 1024 ? `${b} B` : b < 1 << 20 ? `${num(b / 1024, 0)} KB` : b < 1 << 30 ? `${num(b / (1 << 20), 1)} MB` : `${num(b / (1 << 30), 2)} GB`;
}
function rlWhen(ts) { return ts ? new Date(ts * 1000).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" }) : DASH; }
function rlStatus(r) {
  const cls = { ok: "ok", running: "", failed: "bad", "not-closed": "warn" }[r.status] ?? "";
  const label = { ok: "closed", running: "running", failed: "failed", "not-closed": "never closed" }[r.status] || r.status;
  return h("span", { class: `pill ${cls}`, title: r.status_text || "" }, label);
}
async function loadRunLogs() {
  if (RL.busy) return;
  RL.busy = true;
  try { RL.data = await api("GET", "/api/runlogs"); } catch (e) { RL.data = null; } finally { RL.busy = false; }
  renderRunLogs();
  if (RL.sel) loadRunLog(false);
}
function renderRunLogs() {
  const D = RL.data;
  if (!D) { fill($("#rlTable"), h("tbody", {}, h("tr", {}, h("td", {}, h("div", { class: "empty" }, "Could not read the saved runs."))))); return; }
  fill($("#rlNote"), D.dir ? `${D.dir} · last ${D.keep} of each` : "off: ARGOS_ENGINE_LOG_DIR is not set");
  const rows = RL_ORDER.flatMap((c) => (D.logs[c] || []));
  renderTable($("#rlTable"), [
    { key: "model", label: "Model", cell: (r) => h("td", { class: "mono-sm", title: `${r.model}${r.run ? `\nrun ${r.run}` : ""}\n${r.command || ""}` }, mname(r.model) || r.name) },
    { key: "started", label: "Started", cell: (r) => h("td", { title: r.name }, rlWhen(r.started)) },
    { key: "dur", label: "Ran", num: true, sort: (r) => (r.ended || r.last_write || 0) - (r.started || 0),
      cell: (r) => h("td", { class: "num", title: r.ended ? `ended ${rlWhen(r.ended)}` : `last written ${rlWhen(r.last_write)}` }, dur((r.ended || r.last_write || r.started) - r.started)) },
    { key: "size", label: "Size", num: true, cell: (r) => rlSize(r.size) },
    { key: "gpus", label: "GPUs", cell: (r) => h("td", { class: "mono-sm", title: r.gpus }, (r.gpus || "").startsWith("not pinned") ? "any" : (r.gpus || DASH).replace(/_VISIBLE_DEVICES/g, "")) },
    { key: "status", label: "Status", cell: (r) => h("td", {}, rlStatus(r), r.exit && r.status !== "ok" ? h("span", { class: "muted mono-sm", style: "margin-left:6px" }, r.exit) : null) },
  ], rows, RL.sort, "No saved runs yet: the next model start, benchmark or checklist run writes one.", {
    group: (r) => ({ key: r.category, label: D.labels[r.category] || r.category }),
    groupOrder: (a, b) => RL_ORDER.indexOf(a.key) - RL_ORDER.indexOf(b.key),
    collapsed: RL.closed,
    onToggle: (k) => { RL.closed.has(k) ? RL.closed.delete(k) : RL.closed.add(k); renderRunLogs(); },
    onRow: (r) => { RL.sel = { category: r.category, name: r.name, model: r.model }; RL.len = -1; renderRunLogs(); loadRunLog(true); },
    rowClass: (r) => (RL.sel && RL.sel.category === r.category && RL.sel.name === r.name ? "sel" : ""),
  });
}
async function loadRunLog(force) {
  const sel = RL.sel;
  const box = $("#rlViewer");
  if (!sel) { box.style.display = "none"; return; }
  box.style.display = "";
  const url = `/api/runlogs/${encodeURIComponent(sel.category)}/${encodeURIComponent(sel.name)}`;
  $("#rlDownload").href = `${url}?download=1`;
  $("#rlTitle").textContent = `${RL.data?.labels?.[sel.category] || sel.category} · ${sel.name}`;
  try {
    const res = await fetch(`${url}${$("#rlTail").checked ? "?tail=400000" : ""}`);
    const text = res.ok ? await res.text() : `(no log: HTTP ${res.status}: it may have been rotated out)`;
    if (sel !== RL.sel || (!force && text.length === RL.len)) return;
    RL.len = text.length;
    const q = $("#rlFilter").value.trim().toLowerCase();
    const lines = text.split("\n").filter((l) => !q || l.toLowerCase().includes(q));
    const pre = $("#rlLog");
    const atBottom = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
    fill(pre, lines.length ? lines.map((line) => {
      const cls = line.startsWith("#argos ") || line.startsWith("[argos]") ? "muted" : SL_ERR.test(line) ? "ln-err" : SL_PERF.test(line) ? "ln-perf"
        : /listening|all slots are idle|model loaded/i.test(line) ? "ln-ok" : "";
      return [cls ? h("span", { class: cls }, line) : line, "\n"];
    }) : h("span", { class: "muted" }, text ? "No line matches." : "Empty."));
    if ($("#rlFollow").checked && (atBottom || force)) pre.scrollTop = pre.scrollHeight;
  } catch (e) { /* the app may be restarting */ }
}
function initRunLogs() {
  $("#rlRefresh").onclick = () => loadRunLogs();
  $("#rlClose").onclick = () => { RL.sel = null; renderRunLogs(); loadRunLog(true); };
  $("#rlTail").addEventListener("change", () => loadRunLog(true));
  $("#rlFilter").addEventListener("input", debounce(() => loadRunLog(true), 150));
}
/** Schedule -> Live: the loop guard. A client sending the same request again and again is flagged, and its
 * requests to that model stopped when set to; let it run, or stop one by hand. */
function guardCard(G) {
  if (!G) return null;
  const g = G.settings || {}, loops = G.loops || [];
  const mode = h("select", { "aria-label": "Loop guard", style: "width:auto" }, [["stop", "Stop the client's requests"], ["warn", "Only warn"], ["off", "Off"]]
    .map(([v, l]) => h("option", { value: v }, l)));
  mode.value = g.enabled === false ? "off" : g.action || "stop";
  const repeats = h("input", { type: "number", min: "5", step: "5", value: g.repeats || 25, style: "width:70px" });
  const save = async () => {
    try {
      await api("PUT", "/api/settings/guard", { enabled: mode.value !== "off", action: mode.value === "off" ? g.action || "stop" : mode.value, repeats: repeats.value });
      toast("Loop guard saved.", "ok"); loadLive();
    } catch (e) { fail(e); }
  };
  mode.addEventListener("change", save);
  repeats.addEventListener("change", save);
  const act = (l, action) => async () => {
    try { await api("POST", `/api/guard/${action}`, { src: l.src, client: l.client || "", model: l.model }); loadLive(); } catch (e) { fail(e); }
  };
  const status = (l) => l.status === "stopped" ? h("span", { class: "pill bad" }, "stopped")
    : l.status === "allowed" ? h("span", { class: "pill" }, "let run") : h("span", { class: "pill warn" }, "looping");
  const going = loops.filter((l) => l.status !== "allowed");
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Loop guard"),
      going.length ? h("span", { class: "pill bad", style: "margin-left:8px" }, `${going.length} loop${going.length > 1 ? "s" : ""}`) : null,
      h("span", { class: "spacer" }), mode, h("span", { class: "hint", style: "margin:0 4px" }, "after"), repeats,
      h("span", { class: "hint", style: "margin:0" }, "same requests in a row")),
    h("p", { class: "hint", style: "margin:0 0 6px" }, "A client sending the same request again and again (an agent stuck repeating a tool call) is a loop: the same answer size every time, and about the same prompt. Another chat of the same client in between does not hide it. "
      + (mode.value === "stop" ? "Argos then refuses that client's requests to that model (HTTP 429 with the reason, which also ends most agent loops) until you let it run. Other clients and models are not touched."
        : mode.value === "warn" ? "Argos only says so, here and in the event log." : "The guard is off.")),
    loops.length ? h("div", { class: "table-wrap" }, simpleTable(["Client", "App", "Model", "Each request", "Repeats", "Since", "Now", ""],
      loops.map((l) => [l.src.replace(/^ip:/, ""), h("span", { class: "mono-sm" }, l.client || DASH), h("span", { class: "mono-sm", title: l.model }, mname(l.model)), `${l.in_low != null && l.in_low !== l.in_high ? `${l.in_low}–${l.in_high}` : l.in} in / ${l.out} out`, String(l.count),
        l.since ? ago(l.since) : DASH, status(l),
        h("div", { class: "row", style: "gap:6px; flex-wrap:nowrap" },
          l.status === "stopped" ? btn("Let it run", act(l, "allow"), "sm") : null,
          l.status === "flagged" ? btn("Stop it", act(l, "stop"), "sm danger") : null,
          l.status === "flagged" ? btn("Let it run", act(l, "allow"), "sm ghost") : null,
          l.status === "allowed" ? btn("Forget", act(l, "forget"), "sm ghost") : null)])))
      : h("div", { class: "muted mono-sm" }, "No loops: every client's requests change size as they should."));
}

/** Schedule -> Live: each loaded model that has more than one slot, every slot side by side. */
function slotsCard(models) {
  const multi = models.filter((m) => (m.slots || []).length > 1);
  if (!multi.length) return null;
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Slots"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, "each ID of a model run with -np, from its log · Logs → per slot for one ID's lines")),
    multi.map((m) => h("div", { style: "margin-bottom:10px" },
      h("div", { class: "row", style: "gap:8px; margin:4px 0" }, h("span", { class: "swatch", style: `--c:${segColor(m.model)}` }), h("span", { class: "strong mono-sm", "data-model": m.model, title: `${m.model}\nRight-click: the model's menu` }, mname(m.model))),
      h("div", { class: "table-wrap" }, slotTable(m.slots)))));
}
/** "prefill 40%", "generating" or "idle": what a slot is doing as of its log's last line. */
function slotState(sl) {
  if (sl.state === "prefill") return h("span", { class: "pill warn" }, sl.progress != null ? `prefill ${pct(sl.progress)}` : "prefill");
  if (sl.state === "generating") return h("span", { class: "pill ok" }, "generating");
  return h("span", { class: "muted" }, "idle");
}
/** The slot switch above the Logs boxes: All, or one ID. */
function renderSlotPick() {
  const el = $("#slSlotPick");
  if (!SL.perSlot || !SL.slots.length) { fill(el); return; }
  if (SL.slot !== "" && !SL.slots.some((x) => String(x.id) === String(SL.slot))) SL.slot = "";
  const chip = (v, label) => h("button", { class: `chip ${String(SL.slot) === String(v) ? "on" : ""}`, onclick: () => { SL.slot = v; SL.len = -1; loadServerLogs(true); } }, label);
  fill(el, chip("", "All slots"), SL.slots.map((x) => chip(x.id, `ID ${x.id}`)));
}
/** Every slot side by side: the same numbers as the boxes, one row per ID. */
function renderSlotTable() {
  const el = $("#slSlots");
  if (!SL.perSlot || SL.slots.length < 1) { fill(el); return; }
  fill(el, h("div", { class: "table-wrap", style: "margin:0 0 10px" }, slotTable(SL.slots, (x) => { SL.slot = x.id; loadServerLogs(true); })),
    h("p", { class: "hint", style: "margin:-4px 0 10px" }, "Each ID is one slot (-np / --parallel). Its slots share the model's GPUs: llama.cpp puts all of them in each batch, so a slot reading a long prompt slows the others' answers. Share = the time a slot spent reading prompts and writing answers, out of all its slots' time."));
}
/** Every slot side by side, one row per ID: plain text, each value under its header (Logs and Schedule). */
function slotTable(slots, onPick) {
  const t = h("table", { class: "dense slot-table" });
  const pair = (a, b, d = 1) => (a != null ? `${num(a, d)} · ${num(b, d)}` : DASH);
  renderTable(t, [
    { label: "ID", cell: (x) => (onPick ? h("a", { href: "#", onclick: (e) => { e.preventDefault(); onPick(x); } }, String(x.id)) : String(x.id)) },
    { label: "Now", cell: (x) => slotState(x) },
    { label: "Requests", cell: (x) => String(x.requests || 0) },
    { label: "Prefill t/s (last · avg)", cell: (x) => pair(x.prefill.last, x.prefill.avg, 0) },
    { label: "Decode t/s (last · avg)", cell: (x) => pair(x.decode.last, x.decode.avg) },
    { label: "Decode range", cell: (x) => (x.decode.low != null ? `${num(x.decode.low)}–${num(x.decode.high)}` : DASH) },
    { label: "Tokens read · written", cell: (x) => `${num(x.prefill.tokens, 0)} · ${num(x.decode.tokens, 0)}` },
    { label: "Context", cell: (x) => (x.ctx_used != null ? `${num(x.ctx_used / 1000, 1)}k${x.n_ctx ? ` / ${num(x.n_ctx / 1000, 0)}k` : ""}` : DASH) },
    { label: "Share", cell: (x) => (x.share != null ? `${num(x.share * 100, 0)}%` : DASH) },
  ], slots, { key: null }, "");
  return t;
}
function initServerLogs() {
  const per = $("#slPerSlot");
  per.checked = SL.perSlot;
  per.addEventListener("change", () => { SL.perSlot = per.checked; SL.slot = ""; try { localStorage.setItem("argos.logs.perSlot", per.checked ? "1" : "0"); } catch (e) { /* ignore */ } loadServerLogs(true); });
  $("#slFilter").addEventListener("input", debounce(() => loadServerLogs(true), 150));
  $("#slErrors").addEventListener("change", () => loadServerLogs(true));
  $("#slCopy").onclick = () => { navigator.clipboard?.writeText($("#slLog").textContent || "").then(() => toast("Copied.", "ok"), () => toast("Could not copy.", "err")); };
  $("#gpuProcRefresh").onclick = () => loadGpuProcs();
  $("#oaRefresh").onclick = () => loadOffArgos();
  $("#scRefresh").onclick = async (e) => {
    const b = e.currentTarget;
    b.disabled = true;
    try { await Promise.all([loadSchedule(), loadLive(true)]); } finally { b.disabled = false; }
  };
}

// ── Assistant ────────────────────────────────────────────────
const A = { state: null, busy: false };
const SUGGESTIONS = ["How did my GPUs do today?", "Which model is fastest here?", "Any errors in the last day?", "How can I fit a bigger context?"];

/** Tiny markdown: paragraphs, lists, `code`, ```blocks```, **bold** — built as DOM, never HTML. */
function markdown(text) {
  const out = [];
  const inline = (line) => {
    const parts = [];
    line.split(/(`[^`]+`|\*\*[^*]+\*\*)/g).forEach((p) => {
      if (/^`[^`]+`$/.test(p)) parts.push(h("code", {}, p.slice(1, -1)));
      else if (/^\*\*[^*]+\*\*$/.test(p)) parts.push(h("strong", {}, p.slice(2, -2)));
      else if (p) parts.push(p);
    });
    return parts;
  };
  const blocks = text.split(/```/);
  blocks.forEach((block, bi) => {
    if (bi % 2) { out.push(h("pre", {}, h("code", {}, block.replace(/^\w*\n/, "")))); return; }
    let list = null;
    block.split("\n").forEach((line) => {
      const m = line.match(/^\s*(?:[-*]|(\d+)\.)\s+(.*)$/);
      if (m) {
        const tag = m[1] ? "ol" : "ul";
        if (!list || list.tagName.toLowerCase() !== tag) { list = h(tag); out.push(list); }
        list.append(h("li", {}, inline(m[2])));
        return;
      }
      list = null;
      if (line.trim()) out.push(h("p", {}, inline(line)));
    });
  });
  return out;
}

function msgEl(m) {
  if (m.role === "user") return h("div", { class: `msg user${m.compacted ? " compacted" : ""}` }, m.content);
  return h("div", { class: `msg assistant${m.compacted ? " compacted" : ""}` }, h("div", { class: "who" }, "assistant"), markdown(m.content));
}

async function loadAssistant() {
  try { A.state = await api("GET", "/api/assistant"); } catch (e) { fail(e); return; }
  renderAssistant();
}

function assistantNav() {
  const chat = A.state?.models?.chat;
  const state = chat && chat.state;
  fill($("#navAssistant"), state === "ready" || state === "starting" ? h("span", { class: `dot ${state === "ready" ? "on" : "warn"}`, title: `assistant model ${state}` }) : null);
}

/** The chat model and the memory's embedding model: what each is, whether it is loaded, and Load / Unload. */
function renderAssistantModels(models) {
  const el = $("#aModels");
  if (!models) return fill(el);
  const STATES = { ready: ["on", "loaded"], starting: ["warn", "loading"], stopping: ["warn", "unloading"], stopped: ["", "not loaded"],
    unknown: ["", "state unknown"], none: ["", "off"] };
  const part = (which, label, m) => {
    const [dot, text] = STATES[m.state] || STATES.unknown;
    const loaded = m.state === "ready" || m.state === "starting";
    const act = async (action) => {
      try {
        fill(el.querySelector(`[data-m="${which}"] .assist-model-act`), h("span", { class: "muted mono-sm" }, action === "load" ? "loading…" : "unloading…"));
        const r = await api("POST", `/api/assistant/models/${which}/${action}`);
        A.state.models = r.models;
        toast(`${action === "load" ? "Loaded" : "Unloaded"} ${mname(r.model.model)}.`, "ok");
      } catch (e) { fail(e); }
      renderAssistantModels(A.state.models);
      assistantNav();
    };
    const name = m.model || (which === "embed" ? "none (search by words)" : "no model set");
    const where = m.where && m.where !== "engine" && m.where !== "here" ? ` @ ${m.where}` : "";
    return h("div", { class: "assist-model", dataset: { m: which }, title: m.last_used ? `last used ${ago(m.last_used)}` : "" },
      h("span", { class: "muted mono-sm" }, label),
      h("span", { class: "strong ellipsis", style: "max-width:220px" }, name + where),
      m.model ? h("span", { class: "status-line" }, h("span", { class: `dot ${dot}` }), text) : null,
      h("span", { class: "assist-model-act" }, m.controllable
        ? (loaded ? btn("Unload", () => act("unload"), "sm ghost", "square") : btn("Load", () => act("load"), "sm ghost", "play"))
        : null));
  };
  fill(el, part("chat", "Chat", models.chat), part("embed", "Memory", models.embed),
    h("span", { class: "muted mono-sm", title: "Change it under Settings" }, models.idle_unload_min ? `unloads after ${models.idle_unload_min} min unused` : "never unloads by itself"));
}

function renderAssistant() {
  const st = A.state;
  if (!st) return;
  const sv = st.server;
  renderAssistantModels(st.models);
  $("#aCompact").disabled = st.messages.filter((m) => !m.compacted).length <= 2;
  $("#aTokens").textContent = `${num(st.tokens, 0)} / ${num(st.budget, 0)} tokens`;
  $("#aMeter").style.width = `${Math.min(100, (st.tokens / st.budget) * 100).toFixed(0)}%`;
  assistantNav();
  const box = $("#aMessages");
  const msgs = st.messages;
  const needsSetup = (sv.mode === "managed" && !sv.profile) || (sv.mode === "engine" && !sv.model);
  const kids = [];
  if (!msgs.length) {
    kids.push(h("div", { class: "hero", style: "padding-top:4vh" },
      h("div", { class: "logo" }, icon("message"), "assistant"),
      h("div", { class: "tag" }, "Ask about your GPUs, speeds, models and profiles. It reads this app's logs."),
      needsSetup ? h("div", { class: "stack", style: "align-items:center;margin-top:16px" },
        h("p", { class: "hint", style: "margin:0;max-width:520px" }, "The assistant runs a small model beside your others: Qwen3-0.6B (Q8_0, under 1 GB). It is reused if it's already in your models folder, otherwise downloaded from Hugging Face."),
        h("div", { class: "row" }, btn("Set up Qwen3-0.6B", setupAssistant, "primary", "download"), btn("Pick a model…", () => openAssistantSettings(true), ""))) :
        h("div", { class: "suggest" }, SUGGESTIONS.map((q) => h("button", { onclick: () => { $("#aInput").value = q; sendChat(); } }, q)))));
  }
  let shownDivider = false;
  msgs.forEach((m, i) => {
    if (!m.compacted && i > 0 && msgs[i - 1].compacted && !shownDivider) {
      shownDivider = true;
      kids.push(h("details", { class: "divider-box" }, h("summary", { class: "divider" }, "earlier messages compacted into a summary — click to read it"),
        h("div", { class: "msg assistant", style: "margin-top:8px" }, markdown(st.summary || "(empty)"))));
    }
    kids.push(msgEl(m));
  });
  fill(box, kids);
  box.lastElementChild?.scrollIntoView({ block: "end" });
}

async function setupAssistant() {
  try {
    const res = await api("POST", "/api/assistant/setup", {}, 0);
    toast(res.download ? "Downloading Qwen3-0.6B — the assistant starts once it lands." : `Assistant set to ${res.profile.name}.`, "ok");
    loadDownloads();
    loadProfiles();
    loadAssistant();
  } catch (e) { fail(e); }
}

// ACTION lines are how the assistant asks for a model action; they are a
// contract with the backend, not something to show in the answer.
function visibleAnswer(t) {
  return (t || "").replace(/^ACTION\s+.*$/gm, "").replace(/\n{3,}/g, "\n\n").trim();
}

// One proposed action, with the confirmation it requires. The assistant never
// performs these itself, so a wrong model id costs a click, not a launch.
function actionEl(a) {
  if (a.verb === "tune") return tuneActionEl(a);
  const what = a.verb === "keep"
    ? `${a.on ? "Keep loaded" : "Allow unloading"}: ${mname(a.model)}`
    : `${a.verb === "load" ? "Load" : "Unload"}: ${mname(a.model)}`;
  const btn = h("button", { class: "btn sm" }, "Apply");
  const row = h("div", { class: "assistant-action", style: "display:flex;gap:8px;align-items:center;"
    + "margin-top:6px;padding:6px 8px;border:1px solid var(--border);border-radius:6px;" },
    h("span", { style: "flex:1;min-width:0;font-size:12px;" }, what), btn);
  btn.onclick = async () => {
    btn.disabled = true;
    btn.textContent = "…";
    try {
      await api("POST", `/api/schedule/live/${encodeURIComponent(a.model)}/${a.verb}`,
                a.verb === "keep" ? { on: a.on } : {});
      btn.textContent = "Done";
      row.style.opacity = "0.6";
      toast(`${what} — done`, "");
    } catch (e) {
      btn.disabled = false;
      btn.textContent = "Retry";
      toast(e.message, "");
    }
  };
  return row;
}

// "ACTION tune <model> <what for>": open Playground -> Auto-tune with it filled in; the person presses Start.
function tuneActionEl(a) {
  const row = h("div", { class: "assistant-action", style: "display:flex;gap:8px;align-items:center;"
    + "margin-top:6px;padding:6px 8px;border:1px solid var(--border);border-radius:6px;" },
    h("span", { style: "flex:1;min-width:0;font-size:12px;" }, `Auto-tune: ${mname(a.model)}${a.value ? ` for ${a.value}` : ""}`),
    h("button", { class: "btn sm", onclick: () => atOpenWith(a.model, a.value) }, "Set it up"));
  return row;
}
async function atOpenWith(modelId, text) {
  try { AT.opts = await api("GET", "/api/autotune/options"); } catch (e) { fail(e); return; }
  const g = AT.opts.models.find((x) => x.quants.some((q) => q.id === modelId));
  if (!g) { toast("That model is not in the models folder any more.", "err"); return; }
  Object.assign(AT.form, { family: g.family, models: [modelId], text: text || "", frames: {}, base_profile: "" });
  atSaveForm();
  show("playground");
  $(".tabs[data-tabs=playground] button[data-pane=autotune]").click();
  toast("Check the form, then press Start auto-tune.", "ok");
}

async function sendChat() {
  const input = $("#aInput");
  const text = input.value.trim();
  if (!text || A.busy) return;
  A.busy = true;
  $("#aSend").disabled = true;
  input.value = "";
  const box = $("#aMessages");
  if (!A.state?.messages.length) fill(box);
  box.append(msgEl({ role: "user", content: text }));
  const status = h("div", { class: "status-line" }, h("span", { class: "dot warn" }), "thinking…");
  const body = h("div");
  const bubble = h("div", { class: "msg assistant" }, h("div", { class: "who" }, "assistant"), status, body);
  box.append(bubble);
  bubble.scrollIntoView({ block: "end" });
  let answer = "";
  try {
    const res = await fetch("/api/assistant/chat", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ message: text }) });
    const reader = res.body.getReader(), dec = new TextDecoder();
    let buf = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let cut;
      while ((cut = buf.indexOf("\n\n")) >= 0) {
        const line = buf.slice(0, cut).trim();
        buf = buf.slice(cut + 2);
        if (!line.startsWith("data:")) continue;
        const ev = JSON.parse(line.slice(5));
        if (ev.type === "status") fill(status, h("span", { class: "dot warn" }), ev.text);
        else if (ev.type === "compacted") toast("Older messages were compacted into a summary.", "");
        else if (ev.type === "reset") { answer = ""; body.textContent = ""; body.append(status); }  // a bigger model answers instead
        else if (ev.type === "delta") { status.remove(); answer += ev.text; body.textContent = visibleAnswer(answer); bubble.scrollIntoView({ block: "end" }); }
        else if (ev.type === "action") { status.remove(); body.append(actionEl(ev.action)); bubble.scrollIntoView({ block: "end" }); }
        else if (ev.type === "error") { status.remove(); body.append(h("p", { style: "color:var(--danger)" }, ev.error)); }
      }
    }
  } catch (e) { status.remove(); body.append(h("p", { style: "color:var(--danger)" }, e.message)); }
  A.busy = false;
  $("#aSend").disabled = false;
  await loadAssistant();
  input.focus();
}

// ── Settings -> Security: the web page password, API keys for apps ─────────────
/** The header's "default password" warning, while the password is still the "admin" a new install starts with. */
async function checkDefaultPassword() {
  try {
    const st = await api("GET", "/api/auth/status");
    const w = $("#pwWarn");
    if (w) {
      w.hidden = !st.default_password;
      w.onclick = () => { setTimeout(() => $(".tabs[data-tabs=settings] button[data-pane=security]")?.click(), 50); };
    }
  } catch (e) { /* not logged in yet */ }
}
async function loadSecurity() {
  let st;
  try { st = await api("GET", "/api/security"); } catch (e) { fill($("#sSecurity"), h("p", { class: "hint" }, e.message)); return; }
  const base = `${location.origin}/v1`;
  const field = (label, input, hint, wide) => h("label", { class: `field${wide ? " wide" : ""}` }, h("span", {}, label), input, hint ? h("span", { class: "muted mono-sm" }, hint) : null);
  // the password
  const cur = h("input", { type: "password", autocomplete: "current-password", placeholder: "current password" });
  const pw1 = h("input", { type: "password", autocomplete: "new-password", placeholder: "new password (8 characters or more)" });
  const pw2 = h("input", { type: "password", autocomplete: "new-password", placeholder: "the new password again" });
  const savePw = async (remove) => {
    if (!remove && pw1.value !== pw2.value) return toast("The two new passwords differ.", "err");
    if (remove && !(await confirmBox("Remove the password? Anyone who can reach Argos can then use it without logging in.", "Remove"))) return;
    try {
      await api("PUT", "/api/security/password", { current: cur.value, new: remove ? "" : pw1.value });
      toast(remove ? "Password removed: Argos opens without logging in." : "Password saved. Other browsers are signed out; this one stays logged in.", "ok");
      loadSecurity(); checkDefaultPassword();
    } catch (e) { fail(e); }
  };
  const pwCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Web page password"), h("span", { class: "spacer" }),
      h("span", { class: `pill ${st.default_password ? "bad" : st.password_set ? "ok" : "warn"}` },
        st.default_password ? "still the default, admin: change it" : st.password_set ? "set" : "none: anyone who can reach Argos can use it"),
      st.password_set ? btn("Log out", () => { location.href = "/logout"; }, "sm ghost") : null),
    h("p", { class: "hint" }, `For people in a browser: Argos asks for it once and stays logged in for ${st.session_days} days. It guards the whole page and its /api, including starting and stopping models. Changing it signs every other browser out.`),
    h("div", { class: "fields" },
      st.password_set ? field("Current password", cur, "", true) : null,
      field(st.password_set ? "New password" : "Password", pw1, "", true), field("Again", pw2, "", true),
      h("div", { class: "row wide", style: "gap:8px" }, btn(st.password_set ? "Change password" : "Set password", () => savePw(false), "sm primary", "save"),
        st.password_set ? btn("Remove password", () => savePw(true), "sm ghost danger") : null)),
    h("p", { class: "hint", style: "margin-top:8px" }, "Forgot it? On the server: ", h("code", {}, "docker compose exec argos argos-password clear"), " removes it, then set a new one here."));
  // API keys
  const name = h("input", { type: "text", placeholder: "who it is for: Hermes, Codex, Odysseus…", style: "flex:1" });
  const make = async () => {
    try {
      const r = await api("POST", "/api/security/keys", { name: name.value.trim() });
      const k = r.key.key;
      const box = h("input", { type: "text", value: k, readonly: true, style: "width:100%", onfocus: (e) => e.target.select() });
      modal(`Key for ${r.key.name}`, h("div", { class: "stack" },
        h("p", { class: "hint", style: "margin:0" }, h("b", {}, "Copy it now: "), "Argos keeps only a fingerprint of it and cannot show it again."), box,
        btn("Copy", () => navigator.clipboard?.writeText(k).then(() => toast("Copied.", "ok"), () => box.select()), "sm"),
        h("p", { class: "hint" }, "Give it to the app as its OpenAI API key, with Argos as the base URL:"),
        h("pre", { class: "pre" }, `OPENAI_BASE_URL=${base}\nOPENAI_API_KEY=${k}\n\n# or as a header\nAuthorization: Bearer ${k}`)),
        [{ label: "Done", run: (c) => c() }]);
      name.value = "";
      loadSecurity();
    } catch (e) { fail(e); }
  };
  const revoke = (k) => async () => {
    if (!(await confirmBox(`Revoke the key for ${k.name} (${k.prefix}…)? Anything using it gets "not valid" from now on.`, "Revoke"))) return;
    try { await api("DELETE", `/api/security/keys/${k.id}`); loadSecurity(); } catch (e) { fail(e); }
  };
  const req = h("input", { type: "checkbox", checked: st.require_key, disabled: !st.keys.length && !st.require_key });
  req.addEventListener("change", async () => {
    try { await api("PUT", "/api/security/require-key", { on: req.checked }); toast(req.checked ? "The model API now needs a key." : "The model API is open again.", "ok"); loadSecurity(); }
    catch (e) { req.checked = !req.checked; fail(e); }
  });
  const keyCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "API keys"), h("span", { class: "spacer" }),
      h("span", { class: `pill ${st.require_key ? "ok" : ""}` }, st.require_key ? "required for the model API" : "not required")),
    h("p", { class: "hint" }, "For apps: one per app, so one can be revoked without touching the others. An app sends it as its OpenAI API key (Authorization: Bearer, or x-api-key). It also opens Argos's /api for scripts and dashboards, but never this Security tab."),
    h("label", { class: "check wide" }, req, "Require a key for the model API (", h("code", {}, base), " and every other engine path)",
      !st.keys.length && !st.require_key ? h("span", { class: "muted" }, " · make a key first") : null),
    h("p", { class: "hint", style: "margin:2px 0 8px" }, "A browser logged in to Argos (the Playground, the assistant) does not need one."),
    st.keys.length ? h("div", { class: "table-wrap" }, simpleTable(["Name", "Starts with", "May use", "Limits", "Made", "Last used", ""],
      st.keys.map((k) => [k.name, h("code", {}, `${k.prefix}…`), keyScope(k.rules), keyLimits(k.rules), ago(k.created_at),
        k.last_used_at ? ago(k.last_used_at) : "never",
        h("span", { class: "nowrap" }, btn("Edit", () => editKey(k), "sm ghost", "pencil"), " ", btn("Revoke", revoke(k), "sm ghost danger"))]))) : h("div", { class: "muted mono-sm" }, "No keys yet."),
    h("div", { class: "row", style: "gap:8px; margin-top:10px; flex-wrap:nowrap" }, name, btn("Make a key", make, "sm primary", "plus")));
  fill($("#sSecurity"), pwCard, keyCard, await keyUsageCard());
}

// tips from advice.py: how a profile splits over the cards, and how much a prompt slows the chats beside it
function profileTips(p) {
  const tips = (((S.profileEst || {})[p.profile_id] || {}).advice) || [];
  if (!tips.length) return h("span", { class: "muted" }, DASH);
  return h("button", { class: "pill warn", style: "cursor:pointer;border:0", title: tips.map((t) => `${t.title}\n${t.why}`).join("\n\n"),
    onclick: (e) => { e.stopPropagation(); modal(`Tips for ${p.name}`, h("div", { class: "stack" },
      tips.map((t) => h("div", {}, h("b", {}, t.title), h("p", { class: "hint", style: "margin:4px 0 0" }, t.why))))); } },
    `${tips.length} tip${tips.length > 1 ? "s" : ""}`);
}

// ── Profiles → MoE offload: one setting per MoE model, for all its profiles but the exempt ones ──
const MOE = { data: null, timer: null };
async function loadMoe() {
  try { MOE.data = await api("GET", "/api/moe"); } catch (e) { fill($("#pMoe"), h("div", { class: "card" }, h("div", { class: "empty" }, e.message))); return; }
  renderMoe();
}
function moeSplit(m, p, pct) {
  // what this profile holds on the GPU and in RAM with pct of the MoE layers' experts in RAM
  const k = Math.round(m.moe_layers * Math.max(0, Math.min(100, pct)) / 100);
  const moved = m.cum_gib[k] || 0;
  const gpu = Math.max(0, (p.full_gib || 0) - moved * 1.1); // the buffer estimate is 10% of the weights on the GPU
  return { gpu, cpu: moved, k };
}
function renderMoe() {
  const D = MOE.data;
  clearTimeout(MOE.timer);
  if (!D.models.length) return fill($("#pMoe"), h("div", { class: "card" }, h("div", { class: "empty" }, "No mixture-of-experts model has a profile yet. Once one does (Qwen3 MoE, GLM, gpt-oss, DeepSeek…), its offload is set here.")));
  const ram = D.ram || {};
  const master = h("input", { type: "checkbox", checked: D.enabled, "aria-label": "MoE offload on" });
  master.addEventListener("change", async () => {
    try { MOE.data = await api("PUT", "/api/moe/enabled", { on: master.checked }); toast(master.checked ? "MoE offload on: each model's setting applies again." : "MoE offload off: every profile runs with its own setting.", "ok"); renderMoe(); }
    catch (e) { master.checked = !master.checked; fail(e); }
  });
  const waiting = D.models.some((m) => m.profiles.some((p) => p.next));
  fill($("#pMoe"),
    h("div", { class: "card" }, h("div", { class: "card-head" },
      h("label", { class: "check", style: "font-weight:600" }, master, "MoE offload"),
      h("span", { class: `pill ${D.enabled ? "ok" : ""}` }, D.enabled ? "on" : "off: every profile runs with its own setting"),
      h("span", { class: "spacer" }), moeIdleField(D),
      ram.total ? h("span", { class: "hint", style: "margin:0 0 0 14px;padding-left:14px;border-left:1px solid var(--line)" }, `${ram.available} GiB of ${ram.total} GiB RAM free`) : null),
      h("p", { class: "hint", style: "margin:0" }, "Keep some of a MoE model's expert weights in system RAM to free VRAM, for every profile of that model at once. Your saved profiles do not change; a profile ticked as exempt, a model not switched on, or this switch off runs each profile with its own setting, which Save to profile sets for good. ",
        `A model that is running and was used in the last ${D.idle_s} s keeps its old setting until it has been quiet that long, then reloads with the new one: llama-server cannot move experts while it runs.`)),
    D.models.map(moeCard));
  if (waiting) MOE.timer = setTimeout(async () => { if (!document.querySelector("#pMoe") || !$("#pMoe").offsetParent) return; try { MOE.data = await api("GET", "/api/moe"); renderMoe(); } catch (e) { /* next time */ } }, 5000);
}
function moeIdleField(D) {
  // how long a running model must go unused before it reloads with a new setting
  const inp = h("input", { type: "number", min: 0, max: D.idle_max || 3600, step: 5, value: D.idle_s, style: "width:8ch", "aria-label": "Reload a busy model after (seconds)" });
  inp.addEventListener("change", async () => {
    try { MOE.data = await api("PUT", "/api/moe/idle", { seconds: Number(inp.value) }); toast(Number(inp.value) ? `A model in use now reloads after ${inp.value} s unused.` : "A model in use now reloads at once, even mid-chat.", "ok"); renderMoe(); }
    catch (e) { inp.value = D.idle_s; fail(e); }
  });
  return h("label", { class: "row", style: "gap:6px;align-items:center;margin:0", title: "A model that is running and was used within this many seconds keeps its old setting until it has gone unused this long. 0: reload at once, even mid-chat." },
    h("span", { class: "hint", style: "margin:0" }, "Reload a model in use after"), inp, h("span", { class: "hint", style: "margin:0" }, "s unused"));
}
function moeCard(m) {
  // the card's own state: what is on screen, saved with Apply. Switching the model off keeps the slider and the
  // exempt profiles, so switching it on again brings them back (the server keeps them too, as last_pct).
  const D = MOE.data;
  const st = m._ui || (m._ui = {
    on: m.pct != null,
    pct: m.pct != null ? m.pct : (m.last_pct != null ? m.last_pct : 0),
    exempt: new Set(m.profiles.filter((p) => p.exempt).map((p) => p.profile_id)),
  });
  const saved = { on: m.pct != null, pct: m.pct, exempt: m.profiles.filter((p) => p.exempt).map((p) => p.profile_id).sort().join(",") };
  const slider = h("input", { type: "range", min: 0, max: 100, step: 1, value: st.pct, style: "flex:1", "aria-label": "Share of MoE layers in RAM" });
  const out = h("b", { class: "mono-sm", style: "min-width:18ch" });
  const bars = h("div", { class: "stack", style: "gap:8px" });
  const warn = h("span", { class: "warn-text" });
  const note = h("span", { class: "hint", style: "margin:0" });
  const ramFree = (D.ram || {}).available;
  const active = () => D.enabled && st.on;
  const save = btn("Apply", async () => {
    try {
      MOE.data = await api("PUT", "/api/moe", { path: m.path, pct: st.on ? st.pct : null, last_pct: st.pct, exempt: [...st.exempt] });
      toast(st.on ? "Applied. A model in use switches once it has been quiet for a while." : "Off for this model: each profile runs with its own setting. The slider and exempt profiles are kept for next time.", "ok");
      renderMoe();
    } catch (e) { fail(e); }
  }, "sm primary", "save");
  const changed = () => st.on !== saved.on || (st.on && st.pct !== saved.pct) || [...st.exempt].sort().join(",") !== saved.exempt;
  const draw = () => {
    const k = Math.round(m.moe_layers * st.pct / 100);
    out.textContent = st.on ? `${st.pct}% · ${k} of ${m.moe_layers} layers` : `off (${st.pct}% kept)`;
    slider.disabled = !st.on || !D.enabled;
    const rows = m.profiles.map((p) => {
      const mine = !active() || st.exempt.has(p.profile_id) ? p.own_pct : st.pct;
      return { p, s: moeSplit(m, p, mine), mine };
    });
    const max = Math.max(1, ...rows.map((r) => r.s.gpu + r.s.cpu));
    fill(bars, rows.map(({ p, s, mine }) => {
      const ex = st.exempt.has(p.profile_id);
      const box = h("input", { type: "checkbox", checked: ex, "data-exempt": p.name, title: "Exempt: this profile keeps its own MoE setting" });
      box.addEventListener("change", () => { box.checked ? st.exempt.add(p.profile_id) : st.exempt.delete(p.profile_id); draw(); });
      const tag = !D.enabled ? "switch off: its own" : ex ? "exempt: its own" : !st.on ? "its own" : "this model's setting";
      // the profile's own value, saved into its command: it runs with it whenever the model's setting does not apply
      const own = h("input", { type: "number", min: 0, max: 100, value: p.own_pct, style: "width:8ch", "data-own": p.name, title: "This profile's own share, saved into its command" });
      const keep = btn("Save to profile", async () => {
        try { MOE.data = await api("PUT", "/api/moe/profile", { profile_id: p.profile_id, pct: Number(own.value || 0) }); toast(`${p.name} now keeps ${Number(own.value || 0)}% of its MoE layers in RAM on its own.`, "ok"); renderMoe(); } catch (e) { fail(e); }
      }, "sm ghost", "save");
      keep.dataset.keep = p.name;
      return h("div", { style: `display:grid;grid-template-columns:24ch 1fr 46ch;gap:4px 10px;align-items:center;${ex ? "opacity:.8" : ""}` },
        h("label", { class: "check" }, box, h("span", { class: "mono-sm", title: p.name }, p.name), ex ? h("span", { class: "pill", style: "margin-left:6px" }, "exempt") : null),
        h("div", { style: "display:flex;height:18px;border-radius:4px;overflow:hidden;background:var(--bg)" },
          h("div", { style: `width:${(s.gpu / max) * 100}%;background:var(--green);transition:width .15s`, title: `GPU ${s.gpu.toFixed(1)} GiB` }),
          h("div", { style: `width:${(s.cpu / max) * 100}%;background:var(--purple, #bd93f9);transition:width .15s`, title: `CPU + RAM ${s.cpu.toFixed(1)} GiB` })),
        h("span", { class: "mono-sm nowrap", style: "text-align:right" }, p.ok ? `GPU ${s.gpu.toFixed(1)} · RAM ${s.cpu.toFixed(1)} GiB` : p.error, h("span", { class: "muted" }, ` (${mine}%, ${tag})`)),
        h("span", {}),
        h("div", { class: "row", style: "gap:6px;align-items:center;font-size:12px" }, h("span", { class: "muted" }, "own:"), own, h("span", { class: "muted" }, "%"), keep),
        h("div", { class: "muted", style: "font-size:11px;text-align:right" }, "engine runs it with: ", h("code", {}, p.runs_with || "?"),
          p.next ? h("div", { class: "warn-text" }, `→ ${p.next} once quiet ${D.idle_s} s (in use ${p.quiet_s} s ago)`) : null));
    }));
    const worst = Math.max(0, ...rows.map((r) => r.s.cpu));
    warn.textContent = ramFree != null && worst > ramFree ? `Needs up to ${worst.toFixed(1)} GiB of RAM, only ${ramFree} GiB is free.` : "";
    const dirty = changed();
    save.disabled = !dirty;
    note.textContent = dirty ? "not applied yet" : "applied";
  };
  slider.addEventListener("input", () => { st.pct = Number(slider.value); draw(); });
  const onBox = h("input", { type: "checkbox", checked: st.on, "aria-label": "On for this model", disabled: !D.enabled });
  onBox.addEventListener("change", () => { st.on = onBox.checked; draw(); });
  const card = h("div", { class: "card", style: D.enabled ? "" : "opacity:.85" },
    h("div", { class: "card-head" }, h("h2", { title: m.path }, m.name), h("span", { class: "chip" }, `${m.moe_layers} MoE layers · ${m.expert_gib} GiB experts · ${m.other_gib} GiB rest`),
      h("span", { class: "spacer" }), note, save),
    h("div", { class: "row", style: "gap:10px;flex-wrap:nowrap;align-items:center;margin:6px 0" },
      h("label", { class: "check", title: "Off: each profile runs with its own setting. The slider and exempt profiles are kept for when you switch it on." }, onBox, "On for this model"),
      h("span", { class: "hint", style: "margin:0" }, "GPU"), slider, h("span", { class: "hint", style: "margin:0" }, "RAM"), out),
    h("div", { class: "row", style: "gap:12px;margin-bottom:6px" },
      h("span", { class: "hint", style: "margin:0" }, h("span", { style: "display:inline-block;width:10px;height:10px;background:var(--green);border-radius:2px" }), " GPU VRAM"),
      h("span", { class: "hint", style: "margin:0" }, h("span", { style: "display:inline-block;width:10px;height:10px;background:var(--purple, #bd93f9);border-radius:2px" }), " CPU + RAM"), warn),
    bars);
  draw();
  return card;
}

// ── Profiles → Power: a power cap (and top clock) per profile, set on the GPUs while it runs ──
const PW = { data: null, timer: null };
async function loadPower() {
  try { PW.data = await api("GET", "/api/power"); } catch (e) { fill($("#pPower"), h("div", { class: "card" }, h("div", { class: "empty" }, e.message))); return; }
  renderPower();
}
const pwTemp = (c) => (c == null ? DASH : `${num(c, 0)} °C`);
function pwSettingEditor(cur, onApply, applyLabel = "Apply") {
  // preset + cap (W) + top clock (MHz); "on" off keeps the values for next time
  const D = PW.data;
  const st = { on: !!cur.on, cap_w: cur.cap_w ?? null, sclk_mhz: cur.sclk_mhz ?? null };
  const on = h("input", { type: "checkbox", checked: st.on, "aria-label": "On" });
  const preset = h("select", { style: "width:auto", "aria-label": "Power preset" },
    D.presets.map((p) => h("option", { value: p.cap_w == null ? "" : String(p.cap_w) }, p.label)), h("option", { value: "custom" }, "Custom…"));
  const cap = h("input", { type: "number", min: 50, max: 400, step: 1, placeholder: "W", style: "width:8ch", "aria-label": "Power cap in watts" });
  const levels = [...new Set(D.cards.flatMap((c) => c.sclk_levels_mhz || []))].sort((a, b) => a - b);
  const sclk = h("select", { style: "width:auto", "aria-label": "Top core clock" }, h("option", { value: "" }, "all clocks"),
    levels.slice(0, -1).map((m) => h("option", { value: String(m) }, `≤ ${m} MHz`)));
  if (st.sclk_mhz != null && !levels.includes(st.sclk_mhz)) sclk.append(h("option", { value: String(st.sclk_mhz) }, `≤ ${st.sclk_mhz} MHz`));
  sclk.value = st.sclk_mhz == null ? "" : String(st.sclk_mhz);
  const known = D.presets.some((p) => (p.cap_w ?? null) === st.cap_w);
  preset.value = known ? (st.cap_w == null ? "" : String(st.cap_w)) : "custom";
  cap.value = st.cap_w ?? "";
  const sync = () => { cap.hidden = preset.value !== "custom"; [preset, cap, sclk].forEach((x) => (x.disabled = !on.checked)); };
  [on, preset, cap, sclk].forEach((x) => x.addEventListener("input", () => { PW.dirty = true; }));
  preset.addEventListener("change", () => { if (preset.value !== "custom") cap.value = preset.value; sync(); });
  on.addEventListener("change", sync);
  sync();
  const apply = btn(applyLabel, () => onApply({ on: on.checked, cap_w: preset.value === "custom" ? (cap.value === "" ? null : Number(cap.value)) : (preset.value === "" ? null : Number(preset.value)),
    sclk_mhz: sclk.value === "" ? null : Number(sclk.value) }), "sm primary", "save");
  return h("div", { class: "row", style: "gap:8px;align-items:center;flex-wrap:wrap" }, h("label", { class: "check" }, on, "on"), preset, cap, sclk, apply);
}
function renderPower() {
  const D = PW.data;
  clearTimeout(PW.timer);
  PW.dirty = false;
  const put = async (path, b, msg) => { try { PW.data = await api("PUT", path, b); toast(msg, "ok"); renderPower(); } catch (e) { fail(e); } };
  const master = h("input", { type: "checkbox", checked: D.enabled, "aria-label": "Power profiles on" });
  master.addEventListener("change", () => put("/api/power/enabled", { on: master.checked },
    master.checked ? "Power profiles on: each running profile's setting applies." : "Power profiles off: the cards go back to stock, then Argos leaves them alone."));
  const last = D.last || {};
  const fans = D.fans || {};
  const fanBy = Object.fromEntries((fans.gpus || []).map((g) => [g.pci, g]));
  const head = h("div", { class: "card" },
    h("div", { class: "card-head" }, h("label", { class: "check", style: "font-weight:600" }, master, "GPU power profiles"),
      h("span", { class: `pill ${D.enabled ? "ok" : ""}` }, D.enabled ? "on" : "off"),
      h("span", { class: `pill ${D.writable ? "" : "warn"}`, title: "How Argos sets the cards (Settings: power.backend)" }, D.writable ? `writes through ${last.backend || D.source}` : "read only"),
      D.hold ? h("span", { class: "pill warn" }, `benchmark holds ${D.hold.cap_w ? D.hold.cap_w + " W" : "stock"}`) : null,
      h("span", { class: "spacer" }), btn("Apply now", async () => { try { PW.data = await api("POST", "/api/power/apply"); renderPower(); } catch (e) { fail(e); } }, "sm ghost", "zap")),
    h("p", { class: "hint", style: "margin:0" }, "A power cap (and, if you want, a top core clock) for each profile. While a profile runs, its GPUs run at its setting; two running profiles with different settings get the higher one, so neither is slowed by the other. "
      + "Generation on an MI50 is memory-bound: a lower cap costs little there and mostly slows prompt reading. Run a benchmark at each setting (Playground → llama-bench → GPU power) and compare tokens per watt below. "
      + "A raise waits while a GPU is hotter than the guard temperature; a cut never waits."),
    !D.writable ? h("p", { class: "warn-text", style: "margin:6px 0 0" }, "Argos cannot write power settings here. Set Settings → power → fan_bridge_url to fan-bridge (it has the GPUs' sysfs mounted writable), or mount the cards' sysfs read-write, or give Argos a rocm-smi that can write.") : null,
    last.why ? h("p", { class: "hint", style: "margin:6px 0 0" }, `Now: ${last.why}${last.ts ? ` (checked ${ago(last.ts)})` : ""}`) : null,
    (last.held || []).concat(last.errors || []).map((x) => h("p", { class: "warn-text", style: "margin:2px 0 0" }, x)),
    D.error ? h("p", { class: "warn-text" }, D.error) : null);
  const cards = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "GPUs"), h("span", { class: "spacer" }),
      fans.error ? h("span", { class: "warn-text", title: fans.error }, "fan monitor not reachable")
        : fans.phase ? h("span", { class: "chip", title: fans.reason || "" }, `fans: ${fans.phase}${fans.floor_pct != null ? `, floor ${fans.floor_pct}%` : ""}${fans.fan_avg_pct != null ? `, running ${fans.fan_avg_pct}%` : ""}`) : null),
    D.cards.length ? h("div", { class: "table-wrap" }, h("table", {},
      h("thead", {}, h("tr", {}, ["GPU", "Cap", "Range", "Now", "Clock", "Edge", "Junction", "HBM"].map((x) => h("th", {}, x)))),
      h("tbody", {}, D.cards.map((c) => {
        const f = fanBy[c.pci] || {};
        const junction = f.junction_c ?? c.junction_c;
        const hot = junction != null && junction >= ((D.settings || {}).guard_c || 95);
        return h("tr", {},
          // GPU numbers follow the PCI order, so the card's place in that order is its number here
          h("td", { class: "mono-sm", title: `${c.card || ""} · ${c.pci}` }, cardFull(D.cards.map((x) => x.pci).sort().indexOf(c.pci))),
          h("td", { class: "num" }, c.cap_w != null ? `${num(c.cap_w, 0)} W` : DASH, c.cap_default_w && Math.abs((c.cap_w || 0) - c.cap_default_w) <= 1 ? h("div", { class: "cell-sub" }, "stock") : null),
          h("td", { class: "num muted" }, c.cap_min_w != null ? `${num(c.cap_min_w, 0)}–${num(c.cap_max_w, 0)} W` : DASH),
          h("td", { class: "num" }, (f.power_w ?? c.power_w) != null ? `${num(f.power_w ?? c.power_w, 0)} W` : DASH),
          h("td", { class: "num" }, c.sclk_mhz ? `${c.sclk_mhz} MHz` : DASH, c.sclk_limited ? h("div", { class: "cell-sub" }, c.sclk_limit_mhz ? `≤ ${c.sclk_limit_mhz} MHz` : "limited") : null),
          h("td", { class: "num" }, pwTemp(f.edge_c ?? c.edge_c)),
          h("td", { class: `num ${hot ? "warn-text" : ""}`, title: f.junction_c != null ? "from the fan monitor" : "" }, pwTemp(junction)),
          h("td", { class: "num" }, pwTemp(f.memory_c ?? c.mem_c)));
      })))) : h("div", { class: "empty" }, "No AMD GPU found to read."));
  const idleRow = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "While nothing with a setting runs"),
    h("span", { class: "spacer" }), h("span", { class: "hint", style: "margin:0" }, "off: stock, but only on cards Argos changed")),
    pwSettingEditor(D.idle || {}, (b) => put("/api/power/idle", b, b.on ? "Idle power saved." : "Idle power off.")));
  const list = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Profiles")),
    D.profiles.length ? h("div", { class: "stack", style: "gap:6px" }, D.profiles.map((p) => h("div", { style: "display:grid;grid-template-columns:minmax(16ch,28ch) 1fr;gap:4px 10px;align-items:center" },
      h("div", {}, h("span", { class: "mono-sm", title: p.base_model }, p.name), p.running ? h("span", { class: "pill ok", style: "margin-left:6px" }, "running") : null,
        p.label ? h("div", { class: "cell-sub" }, p.label) : (p.cap_w != null || p.sclk_mhz != null) ? h("div", { class: "cell-sub muted" }, "off (kept)") : null),
      pwSettingEditor(p, (b) => put("/api/power/profile", { profile_id: p.profile_id, ...b }, b.on ? `${p.name}: saved. It applies while ${p.name} runs.` : `${p.name}: off. Its values are kept for next time.`))))) : h("div", { class: "empty" }, "No profiles yet."));
  const cmp = D.compare || [];
  const compare = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Compare"), h("span", { class: "spacer" }),
      h("span", { class: "hint", style: "margin:0" }, "best speed per profile and power setting, from benchmarks with watts")),
    cmp.length ? h("div", { class: "table-wrap" }, h("table", {},
      h("thead", {}, h("tr", {}, ["Profile", "Power", "Gen t/s", "W", "Gen t/W", "Prompt t/s", "Prompt t/W", "Hottest", "Runs"].map((x) => h("th", {}, x)))),
      h("tbody", {}, cmp.map((g, i) => {
        const best = !cmp.some((o, j) => j !== i && o.profile === g.profile && (o.tok_per_w || 0) > (g.tok_per_w || 0));
        return h("tr", {}, h("td", { class: "mono-sm" }, g.profile), h("td", {}, g.power, best && g.tok_per_w ? h("span", { class: "pill ok", style: "margin-left:6px" }, "most per watt") : null),
          h("td", { class: "num" }, g.tg != null ? num(g.tg, 1) : DASH), h("td", { class: "num" }, g.tg_w != null ? num(g.tg_w, 0) : g.pp_w != null ? num(g.pp_w, 0) : DASH),
          h("td", { class: "num" }, g.tok_per_w != null ? num(g.tok_per_w, 3) : DASH), h("td", { class: "num" }, g.pp != null ? num(g.pp, 0) : DASH),
          h("td", { class: "num" }, g.pp_per_w != null ? num(g.pp_per_w, 2) : DASH), h("td", { class: "num" }, pwTemp(g.temp_c)), h("td", { class: "num" }, g.runs));
      })))) : h("div", { class: "empty" }, "No benchmark with watts yet. Run llama-bench with GPU telemetry on; each result records the watts it drew."));
  fill($("#pPower"), head, cards, idleRow, list, compare);
  // the temperatures and caps refresh; not while a setting is being edited
  const again = async () => {
    if (!$("#pPower") || !$("#pPower").offsetParent) return;
    if (PW.dirty) { PW.timer = setTimeout(again, 15000); return; }
    try { PW.data = await api("GET", "/api/power"); renderPower(); } catch (e) { PW.timer = setTimeout(again, 15000); }
  };
  PW.timer = setTimeout(again, 15000);
}

// ── API key rules (gateway.py): models, MCP servers, expiry, limits ──
function keyScope(r = {}) {
  const bits = [];
  if (r.blocked) bits.push(h("span", { class: "pill bad" }, "blocked"));
  if (r.expires_at) bits.push(h("span", { class: `pill ${r.expires_at * 1000 < Date.now() ? "bad" : ""}` }, `until ${new Date(r.expires_at * 1000).toLocaleDateString()}`));
  bits.push((r.models || []).length ? h("span", { title: r.models.join(", ") }, `${r.models.length} model rule${r.models.length > 1 ? "s" : ""}`) : "every model");
  const mm = r.mcp_mode || "all";
  bits.push(" · ", mm === "all" ? "every MCP" : mm === "none" ? "no MCP" : `${mm === "only" ? "only" : "not"} ${(r.mcps || []).join(", ") || "—"}`);
  const sc = r.scheduler || "read";
  bits.push(" · ", sc === "control" ? "controls the schedule" : sc === "none" ? "model API only" : "reads the schedule");
  return h("span", { class: "mono-sm" }, ...bits.map((b) => (typeof b === "string" ? b : [b, " "])).flat());
}
function keyLimits(r = {}) {
  const l = [["rpm", "req/min"], ["tpm", "tok/min"], ["parallel", "at once"], ["daily_tokens", "tok/day"], ["monthly_tokens", "tok/month"]]
    .filter(([k]) => r[k]).map(([k, u]) => `${Number(r[k]).toLocaleString()} ${u}`);
  return l.length ? h("span", { class: "mono-sm" }, l.join(" · ")) : h("span", { class: "muted" }, "none");
}
async function editKey(k) {
  const r = k.rules || {};
  let mcps = [];
  try { mcps = (await api("GET", "/api/mcp/servers")).servers.map((x) => x.name); } catch (e) { /* none yet */ }
  let groups = {};
  try { groups = (await api("GET", "/api/gateway")).groups || {}; } catch (e) { /* none */ }
  const name = h("input", { type: "text", value: k.name });
  const models = h("textarea", { rows: 3, placeholder: "blank = every model\nqwen3.8-27b-uncen-mtp-2chat-512k\ngemma*\n@coding", spellcheck: "false" }, (r.models || []).join("\n"));
  const mode = h("select", {}, [["all", "every MCP server"], ["only", "only these"], ["except", "every one except these"], ["none", "no MCP"]]
    .map(([v, l]) => h("option", { value: v, selected: (r.mcp_mode || "all") === v }, l)));
  const picks = mcps.map((n) => h("label", { class: "check" }, h("input", { type: "checkbox", value: n, checked: (r.mcps || []).includes(n) }), n));
  const num = (key, ph) => h("input", { type: "number", min: 0, value: r[key] || "", placeholder: ph });
  const f = { rpm: num("rpm", "0 = none"), tpm: num("tpm", "0 = none"), parallel: num("parallel", "0 = none"),
    daily_tokens: num("daily_tokens", "0 = none"), monthly_tokens: num("monthly_tokens", "0 = none") };
  const exp = h("input", { type: "date", value: r.expires_at ? new Date(r.expires_at * 1000).toISOString().slice(0, 10) : "" });
  const blocked = h("input", { type: "checkbox", checked: !!r.blocked });
  const note = h("input", { type: "text", value: r.note || "", placeholder: "what it is for" });
  const sched = h("select", {}, [["read", "read: see what is loaded, running and waiting"], ["control", "control: also load, unload, keep, hold, go next"],
    ["none", "none: the model API only"]].map(([v, l]) => h("option", { value: v, selected: (r.scheduler || "read") === v }, l)));
  const usd = (key) => h("input", { type: "number", min: 0, step: "0.01", value: r[key] || "", placeholder: "0 = none" });
  const dayUsd = usd("daily_usd"), monthUsd = usd("monthly_usd");
  const tools = h("textarea", { rows: 2, spellcheck: "false", placeholder: "blank = every tool of the servers above\nfiles__read_*\ngithub__*" }, (r.mcp_tools || []).join("\n"));
  const toolsDeny = h("textarea", { rows: 2, spellcheck: "false", placeholder: "files__delete*\n*__rm" }, (r.mcp_tools_deny || []).join("\n"));
  const field = (label, el, hint) => h("label", { class: "field wide" }, h("span", {}, label), el, hint ? h("small", { class: "hint" }, hint) : null);
  modal(`Key ${k.name}`, h("div", { class: "fields" },
    field("Name", name),
    field("Models it may use", models, `One per line: a name as apps see it, a pattern with *, or @group (Settings → Gateway${Object.keys(groups).length ? `: ${Object.keys(groups).map((g) => "@" + g).join(", ")}` : ""}). Blank: every model. Apps using it see only these in their model list.`),
    field("MCP servers it may use", mode, "For the all-in-one /mcp link and MCP tools in chat. A single /mcp/<name> link it may not use answers 403."),
    picks.length ? h("div", { class: "row wide", style: "gap:10px;flex-wrap:wrap" }, picks) : h("small", { class: "hint wide" }, "No MCP servers yet (Settings → MCP)."),
    field("Scheduler access", sched, "What it may do outside the model API, for apps that plan their calls: read /api/schedule/status, /running, /api/callers; control also loads, unloads, keeps models and holds or sends on requests (and may send X-Argos-Priority: high). Keys never reach Settings → Security, Providers or MCP."),
    h("label", { class: "field" }, h("span", {}, "Requests a minute"), f.rpm), h("label", { class: "field" }, h("span", {}, "Tokens a minute"), f.tpm),
    h("label", { class: "field" }, h("span", {}, "Requests at once"), f.parallel), h("label", { class: "field" }, h("span", {}, "Tokens a day"), f.daily_tokens),
    h("label", { class: "field" }, h("span", {}, "Tokens a month"), f.monthly_tokens), h("label", { class: "field" }, h("span", {}, "Expires on"), exp),
    feat("mcp_tools") ? field(featOn("mcp_tools") ? "Only these MCP tools" : "Only these MCP tools (off: not used)", tools, "<server>__<tool>, * allowed, one per line. The /mcp links and chat offer only these; calling another is refused.") : null,
    feat("mcp_tools") ? field("Never these MCP tools", toolsDeny, "Taken out even when allowed above (a delete or shell tool, say).") : null,
    feat("budgets") ? [h("label", { class: "field" }, h("span", {}, "Dollars a day"), dayUsd), h("label", { class: "field" }, h("span", {}, "Dollars a month"), monthUsd),
      h("small", { class: "hint wide" }, offPill("budgets"), " ", "Dollar budgets count cloud models (Settings → Providers, cloud fallbacks) at their price; once spent, cloud requests are refused and local models still answer.")] : null,
    field("Note", note), h("label", { class: "check wide" }, blocked, "Blocked: refused until unticked")),
  [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (close) => {
    const rules = { models: models.value, mcp_mode: mode.value, mcps: picks.map((p) => p.querySelector("input")).filter((i) => i.checked).map((i) => i.value),
      expires_at: exp.value ? new Date(exp.value + "T23:59:59").getTime() / 1000 : 0, blocked: blocked.checked, note: note.value, scheduler: sched.value,
      mcp_tools: tools.value, mcp_tools_deny: toolsDeny.value, daily_usd: Number(dayUsd.value || 0), monthly_usd: Number(monthUsd.value || 0) };
    for (const [key, el] of Object.entries(f)) rules[key] = Number(el.value || 0);
    try { await api("PUT", `/api/security/keys/${k.id}`, { name: name.value, rules }); close(); toast("Saved: it applies to the next request.", "ok"); loadSecurity(); } catch (e) { fail(e); }
  } }]);
}
async function keyUsageCard() {
  let u;
  try { u = await api("GET", "/api/security/usage?days=30"); } catch (e) { return null; }
  const per = {};
  for (const r of u.rows) {
    const p = (per[r.key_id] ||= { requests: 0, input: 0, output: 0, today: 0, models: {}, usd: 0 });
    p.requests += r.requests; p.input += r.input_tokens; p.output += r.output_tokens; p.usd += r.cost_usd || 0;
    if (r.day === new Date().toISOString().slice(0, 10)) p.today += r.input_tokens + r.output_tokens;
    p.models[r.model] = (p.models[r.model] || 0) + r.input_tokens + r.output_tokens;
  }
  const rows = Object.entries(u.keys).map(([id, name]) => {
    const p = per[id] || { requests: 0, input: 0, output: 0, today: 0, models: {}, usd: 0 }, live = u.live[id] || {};
    const top = Object.entries(p.models).sort((a, b) => b[1] - a[1]).slice(0, 3).map(([m, n]) => `${mname(m)} ${n.toLocaleString()}`).join(", ");
    return [name, p.requests.toLocaleString(), p.input.toLocaleString(), p.output.toLocaleString(), p.today.toLocaleString(),
      ...(feat("budgets") ? [p.usd ? `$${p.usd.toFixed(p.usd < 1 ? 4 : 2)}` : DASH] : []), `${live.requests_last_minute || 0} req · ${(live.tokens_last_minute || 0).toLocaleString()} tok · ${live.in_flight || 0} now`, h("span", { class: "mono-sm" }, top || DASH)];
  });
  const usage = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Usage per key"), h("span", { class: "spacer" }), h("span", { class: "hint" }, "last 30 days")),
    rows.length ? h("div", { class: "table-wrap" }, simpleTable(["Key", "Requests", "Tokens in", "Tokens out", "Today", ...(feat("budgets") ? ["Cloud cost"] : []), "Last minute", "Most used"], rows))
      : h("div", { class: "muted mono-sm" }, "No keys yet."));
  let keys = [];
  try { keys = (await api("GET", "/api/security")).keys || []; } catch (e) { /* the card shows no rules */ }
  return [usage, feat("app_rules") ? keyAppsCard(u, keys) : null];
}

// One app's own rules under a key: the same limits as a key's, on top of them.
function editAppRules(k, appName) {
  const r = ((k.rules || {}).apps || {})[appName] || {};
  const name = h("input", { type: "text", value: appName || "", placeholder: "codex (as listed, or its LiteLLM key alias)" });
  const models = h("textarea", { rows: 2, spellcheck: "false", placeholder: "blank = what the key allows\nqwen*coder*" }, (r.models || []).join("\n"));
  const num = (key, ph = "0 = none", step) => h("input", { type: "number", min: 0, step, value: r[key] || "", placeholder: ph });
  const f = { rpm: num("rpm"), tpm: num("tpm"), parallel: num("parallel"), daily_tokens: num("daily_tokens"), monthly_tokens: num("monthly_tokens"),
    daily_usd: num("daily_usd", "0 = none", "0.01"), monthly_usd: num("monthly_usd", "0 = none", "0.01") };
  const deny = h("textarea", { rows: 2, spellcheck: "false", placeholder: "files__delete*" }, (r.mcp_tools_deny || []).join("\n"));
  const blocked = h("input", { type: "checkbox", checked: !!r.blocked });
  const fl = (label, el) => h("label", { class: "field" }, h("span", {}, label), el);
  const wide = (label, el, hint) => h("label", { class: "field wide" }, h("span", {}, label), el, hint ? h("small", { class: "hint" }, hint) : null);
  modal(appName ? `${k.name} / ${appName}` : `Rules for an app on ${k.name}`, h("div", { class: "fields" },
    appName ? null : wide("App", name, "Its name as Argos knows it: the key's app list shows them."),
    wide("Models", models, "Within the key's models; blank: all of the key's."),
    fl("Requests a minute", f.rpm), fl("Tokens a minute", f.tpm), fl("Requests at once", f.parallel), fl("Tokens a day", f.daily_tokens),
    fl("Tokens a month", f.monthly_tokens), feat("budgets") ? [fl("Dollars a day", f.daily_usd), fl("Dollars a month", f.monthly_usd)] : null,
    feat("mcp_tools") ? wide("Never these MCP tools", deny, "On top of the key's own.") : null,
    h("label", { class: "check wide" }, blocked, "Blocked: this app's requests are refused, the key's other apps go on")),
  [{ label: "Cancel", run: (c) => c() },
    appName && Object.keys(r).length ? { label: "Remove rules", cls: "ghost danger", run: async (close) => {
      try { await api("DELETE", `/api/security/keys/${k.id}/apps/${encodeURIComponent(appName)}/rules`); close(); loadSecurity(); } catch (e) { fail(e); } } } : null,
    { label: "Save", cls: "primary", run: async (close) => {
      const app = (appName || name.value).trim();
      if (!app) { toast("Name the app.", "err"); return; }
      const body = { models: models.value, mcp_tools_deny: deny.value, blocked: blocked.checked };
      for (const [key, el] of Object.entries(f)) body[key] = Number(el.value || 0);
      try { await api("PUT", `/api/security/keys/${k.id}/apps/${encodeURIComponent(app)}`, body); close(); toast("Saved: it applies to the app's next request.", "ok"); loadSecurity(); } catch (e) { fail(e); }
    } }].filter(Boolean));
}

// The apps seen through each key: one key for a group of apps (all the apps behind LiteLLM, say) still shows who
// is using it, and the loop guard and the waiting line tell them apart (apps.py).
function keyAppsCard(u, keys = []) {
  const byKey = {}, keyById = Object.fromEntries(keys.map((k) => [String(k.id), k]));
  for (const a of u.apps || []) (byKey[a.key_id] ||= []).push(a);
  // apps that have rules but have not come yet are listed too
  for (const k of keys) for (const name of Object.keys((k.rules || {}).apps || {}))
    if (!(byKey[k.id] || []).some((a) => a.app === name)) (byKey[k.id] ||= []).push({ key_id: k.id, app: name, how: "", requests: 0, input_tokens: 0, output_tokens: 0 });
  const ruleText = (r) => !r ? "" : [r.blocked ? "blocked" : "", (r.models || []).length ? `${r.models.length} model pattern${r.models.length > 1 ? "s" : ""}` : "",
    r.rpm ? `${r.rpm}/min` : "", r.tpm ? `${r.tpm} tok/min` : "", r.parallel ? `${r.parallel} at once` : "", r.daily_tokens ? `${r.daily_tokens} tok/day` : "",
    r.monthly_tokens ? `${r.monthly_tokens} tok/month` : "", r.daily_usd ? `$${r.daily_usd}/day` : "", r.monthly_usd ? `$${r.monthly_usd}/month` : "",
    (r.mcp_tools_deny || []).length ? `${r.mcp_tools_deny.length} tool${r.mcp_tools_deny.length > 1 ? "s" : ""} denied` : ""].filter(Boolean).join(", ") || "none";
  const forget = async (id, app) => {
    try { await api("DELETE", `/api/security/keys/${id}/apps${app ? `?app=${encodeURIComponent(app)}` : ""}`); loadSecurity(); } catch (e) { fail(e); }
  };
  const how = { "X-Argos-App": "X-Argos-App header", "LiteLLM key": "its LiteLLM key", "LiteLLM team": "its LiteLLM team", "X-Title": "X-Title header", "User-Agent": "User-Agent" };
  const blocks = Object.entries(u.keys).filter(([id]) => byKey[id] || keyById[id]).map(([id, name]) => h("div", { style: "margin-top:10px" },
    h("div", { class: "row", style: "gap:8px;align-items:center" }, h("strong", {}, name), h("span", { class: "hint" }, `${(byKey[id] || []).length} app${(byKey[id] || []).length === 1 ? "" : "s"}`),
      h("span", { style: "flex:1" }), keyById[id] ? btn("Rules for an app", () => editAppRules(keyById[id], ""), "sm ghost", "plus") : null, byKey[id] ? btn("Forget all", () => forget(id), "sm ghost") : null),
    byKey[id] ? h("div", { class: "table-wrap" }, simpleTable(["App", "Known by", "Requests", "Tokens in", "Tokens out", "Last seen", "Last model", "Its rules", ""],
      byKey[id].map((a) => {
        const rr = (((keyById[id] || {}).rules || {}).apps || {})[a.app];
        return [h("strong", {}, a.app), h("span", { class: "hint" }, how[a.how] || a.how || DASH), a.requests.toLocaleString(),
          a.input_tokens.toLocaleString(), a.output_tokens.toLocaleString(), a.last_seen ? ago(a.last_seen) : DASH, h("span", { class: "mono-sm" }, a.last_model ? mname(a.last_model) : DASH),
          h("span", { class: rr ? "mono-sm" : "hint" }, ruleText(rr)),
          h("span", { class: "nowrap" }, keyById[id] ? btn("Rules", () => editAppRules(keyById[id], a.app), "sm ghost", "pencil") : null, " ", a.requests ? btn("Forget", () => forget(id, a.app), "sm ghost") : null)];
      }))) : null));
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Apps through each key"), offPill("app_rules")),
    h("p", { class: "hint" }, "One key can stand for a group of apps (all the apps behind LiteLLM, say): Argos tells them apart, so the loop guard stops only the app that loops and each app gets its turn in a busy model's line. ",
      "An app is known by an X-Argos-App header, else its LiteLLM key's alias (LiteLLM: litellm_settings: add_user_information_to_llm_headers: true and general_settings: forward_client_headers_to_llm_api: true), else an X-Title header, else its User-Agent. ",
      "Behind LiteLLM the User-Agent is LiteLLM's own, the same for every app."),
    blocks.length ? blocks : h("div", { class: "muted mono-sm" }, "No app has used a key yet."));
}

// ── Settings → Gateway: model groups, answer cache, cloud fallback ──
async function loadGateway() {
  let G;
  try { G = await api("GET", "/api/gateway"); } catch (e) { fill($("#sGateway"), h("p", { class: "hint" }, e.message)); return; }
  const groupsText = h("textarea", { rows: 4, spellcheck: "false", placeholder: "coding: qwen*coder*, codex\nsmall: *-4b*, *-1.7b*" },
    Object.entries(G.groups || {}).map(([n, p]) => `${n}: ${p.join(", ")}`).join("\n"));
  const saveGroups = async () => {
    const groups = {};
    for (const line of groupsText.value.split("\n")) { const [n, rest] = line.split(/:(.*)/s); if (n && n.trim()) groups[n.trim()] = (rest || "").split(",").map((x) => x.trim()).filter(Boolean); }
    try { await api("PUT", "/api/gateway/groups", { groups }); toast("Groups saved.", "ok"); loadGateway(); } catch (e) { fail(e); }
  };
  const groupsCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Model groups")),
    h("p", { class: "hint" }, "Named sets of models. A key's model list can say @name instead of listing them all. One group a line: name: model, pattern*, …"),
    groupsText, h("div", { class: "row", style: "margin-top:8px" }, btn("Save groups", saveGroups, "sm primary", "save")));

  const c = G.cache || {};
  const on = h("input", { type: "checkbox", checked: !!c.enabled });
  const ttl = h("input", { type: "number", min: 1, value: c.ttl_s || 3600 });
  const max = h("input", { type: "number", min: 1, value: c.max_entries || 500 });
  const cm = h("input", { type: "text", value: (c.models || []).join(", "), placeholder: "blank = every model" });
  const saveCache = async () => { try { await api("PUT", "/api/gateway/cache", { enabled: on.checked, ttl_s: Number(ttl.value), max_entries: Number(max.value), models: cm.value.split(",") }); toast("Saved.", "ok"); loadGateway(); } catch (e) { fail(e); } };
  const cacheCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Answer cache"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, `${c.entries || 0} answers kept · ${c.hits || 0} hits · ${c.misses || 0} misses`)),
    h("p", { class: "hint" }, "The exact same request asked again is answered from memory without the GPU. Only requests with temperature 0 (the same answer every time anyway) and embeddings, never streamed ones."),
    h("div", { class: "fields" }, h("label", { class: "check wide" }, on, "Keep answers"), h("label", { class: "field" }, h("span", {}, "Keep for (seconds)"), ttl),
      h("label", { class: "field" }, h("span", {}, "At most (answers)"), max), h("label", { class: "field wide" }, h("span", {}, "Only these models (comma separated, * allowed)"), cm)),
    h("div", { class: "row", style: "gap:8px;margin-top:8px" }, btn("Save", saveCache, "sm primary", "save"),
      btn("Empty it", async () => { try { await api("POST", "/api/gateway/cache/clear"); loadGateway(); } catch (e) { fail(e); } }, "sm ghost")));

  const fbRows = (G.fallbacks || []).map((r) => [r.name, h("code", {}, r.match), h("span", { class: "mono-sm" }, `${r.url}${r.model ? ` · ${r.model}` : ""}`),
    [r.on_down ? "down" : "", r.on_too_long ? "prompt too long" : "", r.wait_s ? `no answer in ${r.wait_s}s` : ""].filter(Boolean).join(", ") || DASH,
    r.has_key ? "saved" : "none", h("span", { class: "nowrap" }, btn("Edit", () => editFallback(r), "sm ghost"), " ",
      btn("Remove", async () => { try { await api("DELETE", `/api/gateway/fallbacks/${encodeURIComponent(r.name)}`); loadGateway(); } catch (e) { fail(e); } }, "sm ghost danger"))]);
  const fbCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Cloud fallback"), h("span", { class: "spacer" }), btn("Add", () => editFallback(null), "sm primary", "plus")),
    h("p", { class: "hint" }, "When a local model cannot answer, send the request to another OpenAI-compatible server instead (OpenAI, OpenRouter, another Argos). The app gets the answer as usual, with an X-Argos-Fallback header, and the Logs say so."),
    fbRows.length ? h("div", { class: "table-wrap" }, simpleTable(["Name", "Models", "Goes to", "When", "Key", ""], fbRows)) : h("div", { class: "muted mono-sm" }, "No fallback: a local model that fails answers with its error."));
  // retries and cooldown
  const R = G.retry || {};
  const rn = (k, min, max) => h("input", { type: "number", min, max, value: R[k] ?? "" });
  const rf = { retries: rn("retries", 0, 3), fails: rn("fails", 1, 100), window_s: rn("window_s", 5, 3600), cooldown_s: rn("cooldown_s", 0, 3600) };
  const saveRetry = async () => { const b = {}; for (const [k, el] of Object.entries(rf)) b[k] = Number(el.value); try { await api("PUT", "/api/gateway/retry", b); toast("Saved.", "ok"); loadGateway(); } catch (e) { fail(e); } };
  const cooling = G.cooling || [];
  const retryCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Retries and cooldown"), offPill("retries")),
    h("p", { class: "hint" }, "A model or provider that fails before answering (500, 502, 503, 504; a provider's 429 too) is asked again. One that keeps failing rests for a while: its requests go straight to its cloud fallback, or a resting provider answers 503 at once. Requests Argos stopped itself (the loop guard, a cancel) and models stopped after crashes are never retried."),
    h("div", { class: "fields" }, h("label", { class: "field" }, h("span", {}, "Try again (times)"), rf.retries), h("label", { class: "field" }, h("span", {}, "Rest after (failures)"), rf.fails),
      h("label", { class: "field" }, h("span", {}, "…within (seconds)"), rf.window_s), h("label", { class: "field" }, h("span", {}, "Rest for (seconds, 0 = never)"), rf.cooldown_s)),
    h("div", { class: "row", style: "gap:8px;margin-top:8px" }, btn("Save", saveRetry, "sm primary", "save")),
    cooling.length ? h("div", { class: "table-wrap", style: "margin-top:10px" }, simpleTable(["Resting", "For", "Last failure", ""], cooling.map((c) => [h("strong", {}, c.target), `${c.seconds_left} s`,
      h("span", { class: "mono-sm" }, c.why || DASH), btn("End now", async () => { try { await api("POST", "/api/gateway/cooling/reset", { target: c.target }); loadGateway(); } catch (e) { fail(e); } }, "sm ghost")])))
      : h("div", { class: "muted mono-sm", style: "margin-top:8px" }, "Nothing is resting."));

  // API formats
  const C = G.convert || {};
  const sel = (v) => h("select", {}, [["auto", "auto"], ["always", "always"], ["never", "never"]].map(([x, l]) => h("option", { value: x, selected: v === x }, l)));
  const cResp = sel(C.responses || "auto"), cMsg = sel(C.messages || "auto");
  const convertCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "API formats"), offPill("formats")),
    h("p", { class: "hint" }, "Apps that speak OpenAI's Responses API (/v1/responses: Codex) or Anthropic's Messages API (/v1/messages: Claude apps) can use any model: Argos turns the request into a chat completion and the answer back, streamed or not, tool calls included. Auto: for a cloud provider's model, and for a local model whose server answers that it does not know the path (llama-server answers both itself). Always: every model. The answer carries an X-Argos-Converted header."),
    h("div", { class: "fields" }, h("label", { class: "field" }, h("span", {}, "Responses API"), cResp), h("label", { class: "field" }, h("span", {}, "Messages API"), cMsg)),
    h("div", { class: "row", style: "gap:8px;margin-top:8px" }, btn("Save", async () => { try { await api("PUT", "/api/gateway/convert", { responses: cResp.value, messages: cMsg.value }); toast("Saved.", "ok"); loadGateway(); } catch (e) { fail(e); } }, "sm primary", "save")));

  // request traces
  const T = G.traces || {}, st = T.stats || {};
  const tOn = h("input", { type: "checkbox", checked: !!T.enabled });
  const tKind = h("select", {}, [["otlp", "OpenTelemetry (OTLP/HTTP)"], ["langfuse", "Langfuse"]].map(([v, l]) => h("option", { value: v, selected: (T.kind || "otlp") === v }, l)));
  const tUrl = h("input", { type: "text", value: T.endpoint || "", placeholder: "http://otel-collector:4318  ·  https://cloud.langfuse.com" });
  const tHead = h("textarea", { rows: 2, spellcheck: "false", placeholder: "Authorization: Bearer …" }, Object.entries(T.headers || {}).filter(([k]) => !(T.kind === "langfuse" && k.toLowerCase() === "authorization")).map(([k, v]) => `${k}: ${v}`).join("\n"));
  const tPub = h("input", { type: "text", value: T.public_key || "", placeholder: "pk-lf-…" });
  const tSec = h("input", { type: "password", value: T.secret_key ? "••••" : "", placeholder: "sk-lf-…" });
  const tContent = h("input", { type: "checkbox", checked: !!T.content });
  const tSample = h("input", { type: "number", min: 0, max: 1, step: "0.05", value: T.sample ?? 1 });
  const tBody = () => ({ enabled: tOn.checked, kind: tKind.value, endpoint: tUrl.value, headers: tHead.value, public_key: tPub.value, secret_key: tSec.value, content: tContent.checked, sample: Number(tSample.value) });
  const lf = h("div", { class: "fields wide" }, h("label", { class: "field" }, h("span", {}, "Langfuse public key"), tPub), h("label", { class: "field" }, h("span", {}, "Langfuse secret key"), tSec));
  const showLf = () => { lf.style.display = tKind.value === "langfuse" ? "" : "none"; };
  tKind.addEventListener("change", showLf); showLf();
  const tracesCard = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Request traces"), offPill("traces"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, `${st.sent || 0} sent · ${st.failed || 0} failed · ${st.dropped || 0} dropped${st.last_error ? ` · last error: ${st.last_error}` : ""}`)),
    h("p", { class: "hint" }, "Each model request as an OpenTelemetry span (model, key, app, tokens, cost, time, status, fallback) to a collector, Grafana Tempo, Jaeger, Phoenix or Langfuse, sent in the background. Prompts and answers only when ticked."),
    h("div", { class: "fields" }, h("label", { class: "check wide" }, tOn, "Send traces"), h("label", { class: "field" }, h("span", {}, "To"), tKind),
      h("label", { class: "field wide" }, h("span", {}, "Endpoint"), tUrl), lf, h("label", { class: "field wide" }, h("span", {}, "Headers (one per line)"), tHead),
      h("label", { class: "field" }, h("span", {}, "Share of requests (0-1)"), tSample), h("label", { class: "check wide" }, tContent, "Include prompts and answers (cut to 32 KB)")),
    h("div", { class: "row", style: "gap:8px;margin-top:8px" },
      btn("Save", async () => { try { await api("PUT", "/api/gateway/traces", tBody()); toast("Saved.", "ok"); loadGateway(); } catch (e) { fail(e); } }, "sm primary", "save"),
      btn("Send a test span", async () => { try { await api("POST", "/api/gateway/traces/test", tBody()); toast("Sent: the endpoint took it.", "ok"); } catch (e) { fail(e); } }, "sm ghost")));
  fill($("#sGateway"), groupsCard, cacheCard, fbCard, feat("retries") ? retryCard : null, feat("formats") ? convertCard : null, feat("traces") ? tracesCard : null);
}
function editFallback(r) {
  const v = r || { on_down: true, on_too_long: true, wait_s: 0 };
  const inp = (val, ph, type = "text") => h("input", { type, value: val ?? "", placeholder: ph, spellcheck: "false" });
  const name = inp(v.name, "openai"), match = inp(v.match, "qwen* (or one model name)"), url = inp(v.url, "https://api.openai.com/v1");
  const model = inp(v.model, "gpt-4o-mini (blank = the same name)"), key = inp("", v.has_key ? "saved: leave blank to keep it" : "sk-…", "password");
  const down = h("input", { type: "checkbox", checked: v.on_down !== false }), long = h("input", { type: "checkbox", checked: v.on_too_long !== false });
  const wait = inp(v.wait_s || "", "0 = wait as long as it takes", "number");
  const price = inp((v.price || []).join(", "), "0.15, 0.60 (blank = not counted)");
  const field = (label, el, hint) => h("label", { class: "field wide" }, h("span", {}, label), el, hint ? h("small", { class: "hint" }, hint) : null);
  modal(r ? `Fallback ${r.name}` : "Add a cloud fallback", h("div", { class: "fields" },
    field("Name", name), field("For the models", match, "The name an app asks for, or a pattern with *."), field("Server URL", url, "Its OpenAI-compatible base, ending in /v1."),
    field("Model there", model), field("API key there", key, "Kept in Argos's database and never shown again."),
    h("label", { class: "check wide" }, down, "when the local model fails to start or errors (5xx)"),
    h("label", { class: "check wide" }, long, "when the prompt does not fit the local model's context"),
    field("…or when it has not started answering after (seconds)", wait, "Covers a model that is still loading or waiting behind others. Blank: never."),
    feat("budgets") ? field("Its price (dollars per million tokens in, out)", price, "For keys' dollar budgets: a key whose budget is spent is not sent to it.") : null),
  [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (close) => {
    try { await api("POST", "/api/gateway/fallbacks", { replace: r ? r.name : "", name: name.value, match: match.value, url: url.value, model: model.value, api_key: key.value,
      on_down: down.checked, on_too_long: long.checked, wait_s: Number(wait.value || 0), price: price.value }); close(); loadGateway(); } catch (e) { fail(e); }
  } }]);
}

// ── Settings → Providers: cloud models served next to the local ones ──
async function loadProviders() {
  let P;
  try { P = await api("GET", "/api/providers"); } catch (e) { fill($("#sProviders"), h("p", { class: "hint" }, e.message)); return; }
  const head = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Cloud providers"), h("span", { class: "spacer" }),
      btn("Add a provider", () => editProvider(null), "sm primary", "plus")),
    h("p", { class: "hint" }, "OpenAI-compatible servers (OpenRouter, OpenAI, Groq, another Argos) whose models Argos offers next to yours, as <provider>/<model>. Key rules, limits, usage per key, the answer cache and MCP tools in chat work for them too. They use no VRAM, and come last in the list apps see."));
  const cards = P.providers.map((p) => {
    const pick = btn("Pick models", async () => {
      pick.disabled = true;
      let cat;
      try { cat = await api("GET", `/api/providers/${encodeURIComponent(p.name)}/catalog`); } catch (e) { pick.disabled = false; return fail(e); }
      pick.disabled = false;
      providerPicker(p, cat);
    }, "sm", "search");
    const drop = async () => {
      if (!(await confirmBox(`Take ${p.name} and its ${p.models.length} model(s) off Argos?`, "Take off"))) return;
      try { await api("DELETE", `/api/providers/${encodeURIComponent(p.name)}`); loadProviders(); } catch (e) { fail(e); }
    };
    return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, p.name), h("span", { class: "chip mono-sm" }, p.url),
        p.has_key ? h("span", { class: "pill ok" }, "key saved") : h("span", { class: "pill warn" }, "no key"), p.enabled ? null : h("span", { class: "pill" }, "off"),
        h("span", { class: "spacer" }), pick, btn("Edit", () => editProvider(p), "sm ghost", "pencil"), btn("Take off", drop, "sm ghost danger")),
      p.models.length ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, p.models.map((m) => h("span", { class: "chip mono-sm" }, `${p.name}/${m}`)))
        : h("div", { class: "muted mono-sm" }, "No models offered yet: Pick models."));
  });
  fill($("#sProviders"), head, ...cards);
}
function providerPicker(p, cat) {
  const picked = new Set(cat.picked || []);
  const q = h("input", { type: "search", placeholder: `Filter ${cat.models.length} models…`, style: "width:100%" });
  const onlyTools = h("input", { type: "checkbox" });
  const list = h("div", { style: "max-height:55dvh;overflow:auto" });
  const count = h("span", { class: "hint", style: "margin:0" }, `${picked.size} picked`);
  const price = (v) => (v == null ? "" : v === 0 ? "free" : `$${v}`);
  const draw = () => {
    const f = q.value.trim().toLowerCase();
    const rows = cat.models.filter((m) => (!f || m.id.toLowerCase().includes(f) || (m.name || "").toLowerCase().includes(f)) && (!onlyTools.checked || m.tools)).slice(0, 300);
    fill(list, rows.map((m) => {
      const box = h("input", { type: "checkbox", checked: picked.has(m.id) });
      box.addEventListener("change", () => { box.checked ? picked.add(m.id) : picked.delete(m.id); count.textContent = `${picked.size} picked`; });
      return h("label", { class: "check", style: "display:flex;gap:8px;padding:3px 0" }, box, h("span", { class: "mono-sm", style: "flex:1" }, m.id),
        h("span", { class: "muted mono-sm" }, [m.context ? `${Math.round(m.context / 1000)}K` : "", m.tools ? "tools" : "",
          m.prompt_price != null ? `${price(m.prompt_price)} / ${price(m.completion_price)} per M` : ""].filter(Boolean).join(" · ")));
    }));
  };
  q.addEventListener("input", draw);
  onlyTools.addEventListener("change", draw);
  draw();
  modal(`Models from ${p.name}`, h("div", { class: "stack" }, q, h("div", { class: "row", style: "gap:12px" }, h("label", { class: "check" }, onlyTools, "only ones with tool calling"), count), list),
    [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (close) => {
      try { await api("POST", "/api/providers", { ...p, replace: p.name, api_key: "", models: [...picked] }); close(); toast(`${picked.size} model(s) from ${p.name} offered. Apps that keep the list (LiteLLM) see them after their refresh.`, "ok"); loadProviders(); } catch (e) { fail(e); }
    } }]);
}
function editProvider(p) {
  const v = p || { enabled: true };
  const inp = (val, ph, type = "text") => h("input", { type, value: val ?? "", placeholder: ph, spellcheck: "false" });
  const name = inp(v.name, "openrouter"), url = inp(v.url, "https://openrouter.ai/api/v1"), key = inp("", v.has_key ? "saved: leave blank to keep it" : "sk-…", "password");
  const on = h("input", { type: "checkbox", checked: v.enabled !== false });
  const prices = h("textarea", { rows: 2, spellcheck: "false", placeholder: "tencent/hy4-flash: 0.15, 0.60" }, Object.entries(v.prices || {}).map(([m, pr]) => `${m}: ${pr.join(", ")}`).join("\n"));
  const field = (label, el, hint) => h("label", { class: "field wide" }, h("span", {}, label), el, hint ? h("small", { class: "hint" }, hint) : null);
  modal(p ? `Provider ${p.name}` : "Add a provider", h("div", { class: "fields" },
    field("Name", name, "Starts each of its models' names: openrouter/tencent/hy4-flash."), field("URL", url, "Its OpenAI-compatible base, ending in /v1 (OpenRouter: https://openrouter.ai/api/v1)."),
    field("API key", key, "Kept in Argos's database and never shown again."),
    feat("budgets") ? field("Prices (dollars per million tokens in, out)", prices, "One model a line. Only needed when its model list says no price (OpenRouter's does): keys' dollar budgets count what each request cost.") : null,
    h("label", { class: "check wide" }, on, "On")),
  [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (close) => {
    try { await api("POST", "/api/providers", { replace: p ? p.name : "", name: name.value, url: url.value, api_key: key.value, enabled: on.checked, models: p ? p.models : [], prices: prices.value }); close(); toast("Saved. Now Pick models.", "ok"); loadProviders(); } catch (e) { fail(e); }
  } }]);
}

// ── Settings → MCP: the gateway's MCP servers, and the links apps use ──
async function loadMcp() {
  let M;
  try { M = await api("GET", "/api/mcp/servers"); } catch (e) { fill($("#sMcp"), h("p", { class: "hint" }, e.message)); return; }
  const base = location.origin;
  const link = (path, what) => h("div", { class: "row", style: "gap:8px;flex-wrap:nowrap" }, h("code", { style: "flex:1;overflow:hidden;text-overflow:ellipsis" }, base + path),
    btn("Copy", () => copyText(base + path), "sm ghost"), what ? h("span", { class: "hint", style: "margin:0" }, what) : null);
  const head = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "MCP gateway"), h("span", { class: "spacer" }), btn("Add a server", () => editMcp(null), "sm primary", "plus")),
    h("p", { class: "hint" }, "Your MCP servers behind Argos, so every app is set up once. Apps send their Argos API key; what a key may reach is set on its Edit (Settings → Security)."),
    h("p", { class: "hint", style: "margin-bottom:4px" }, h("b", {}, "All in one:"), ` every server, tools named <server>${M.separator}<tool>. Add ?skip=a,b or ?only=a,b to leave some out for one app.`),
    link("/mcp"),
    h("p", { class: "hint", style: "margin:10px 0 4px" }, h("b", {}, "In a chat request:"), " Argos runs the tools itself. Add to ", h("code", {}, "tools"), ":"),
    h("pre", { class: "pre" }, '{"type": "mcp", "server_url": "argos", "require_approval": "never"}\n{"type": "mcp", "server_url": "argos/<server>", "require_approval": "never"}'),
    h("p", { class: "hint", style: "margin:0" }, "Without require_approval \"never\" the model's tool calls go back to the app to decide. max_tool_rounds (default 5) caps the rounds."));
  const cards = M.servers.map((s) => {
    const st = s.status || {};
    const pill = st.at ? (st.ok ? h("span", { class: "pill ok" }, `${st.tools} tool${st.tools === 1 ? "" : "s"}${st.all_tools !== st.tools ? ` of ${st.all_tools}` : ""} · ${st.ms} ms`) : h("span", { class: "pill bad", title: st.error }, "not answering"))
      : h("span", { class: "pill" }, "not checked");
    const out = h("div", { class: "hint" });
    const test = btn("Test", async () => {
      test.disabled = true;
      try { const r = await api("POST", `/api/mcp/servers/${encodeURIComponent(s.name)}/test`); fill(out, r.tools.map((t) => h("div", { class: "mono-sm" }, h("b", {}, t.name), t.description ? ` — ${t.description}` : ""))); }
      catch (e) { fill(out, h("span", { class: "warn-text" }, e.message)); }
      test.disabled = false;
    }, "sm", "check");
    return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, s.name), pill, h("span", { class: "chip" }, s.transport === "stdio" ? "command" : "URL"),
        s.enabled ? null : h("span", { class: "pill warn" }, "off"), h("span", { class: "spacer" }), test,
        btn("Edit", () => editMcp(s), "sm ghost", "pencil"),
        btn("Remove", async () => { if (!(await confirmBox(`Remove the MCP server ${s.name}?`, "Remove"))) return; try { await api("DELETE", `/api/mcp/servers/${encodeURIComponent(s.name)}`); loadMcp(); } catch (e) { fail(e); } }, "sm ghost danger")),
      s.description ? h("p", { class: "hint", style: "margin-top:0" }, s.description) : null,
      h("p", { class: "hint mono-sm", style: "margin-top:0" }, s.transport === "stdio" ? [s.command, ...(s.args || [])].join(" ") : s.url,
        (s.disabled_tools || []).length ? ` · off: ${s.disabled_tools.join(", ")}` : "", (s.allowed_tools || []).length ? ` · only: ${s.allowed_tools.join(", ")}` : ""),
      h("p", { class: "hint", style: "margin-bottom:4px" }, h("b", {}, "Its own link:")), link(`/mcp/${s.name}`), out);
  });
  fill($("#sMcp"), head, ...(cards.length ? cards : [h("div", { class: "card" }, h("div", { class: "empty" }, "No MCP servers yet. Add one: a command Argos starts (npx, uvx, a script) or the URL of one already running."))]),
    feat("mcp_tools") ? await mcpCallsCard() : null);
}

// Every tool call through Argos: who (key, app), which tool, how it went.
async function mcpCallsCard() {
  let calls = [];
  try { calls = (await api("GET", "/api/mcp/calls?limit=100")).calls || []; } catch (e) { return null; }
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Tool calls"), offPill("mcp_tools"), h("span", { class: "spacer" }), h("span", { class: "hint" }, "the latest 100")),
    h("p", { class: "hint" }, "Through the /mcp links and MCP tools run in chat. Which tools a key (or an app behind it) may call is set on the key: Settings → Security → Edit, and an app's Rules."),
    calls.length ? h("div", { class: "table-wrap" }, simpleTable(["When", "Key / app", "Tool", "Via", "Result", "Time", "Arguments"], calls.map((c) => [
      ago(c.ts), h("span", { class: "mono-sm" }, [c.key_name || "no key", c.app].filter(Boolean).join(" / ")), h("strong", {}, `${c.server}${"__"}${c.tool}`), c.via,
      c.ok ? h("span", { class: "pill ok" }, "ok") : h("span", { class: "pill bad", title: c.error }, (c.error || "failed").slice(0, 60)), `${c.ms} ms`,
      h("span", { class: "mono-sm", title: c.args }, (c.args || "").slice(0, 80))])))
      : h("div", { class: "muted mono-sm" }, "No tool calls yet."));
}
function editMcp(s) {
  const v = s || { transport: "stdio", enabled: true };
  const inp = (val, ph) => h("input", { type: "text", value: val ?? "", placeholder: ph, spellcheck: "false" });
  const name = inp(v.name, "github"), desc = inp(v.description, "what it is for");
  const transport = h("select", {}, [["stdio", "a command Argos starts (stdio)"], ["http", "a URL (streamable HTTP)"]].map(([x, l]) => h("option", { value: x, selected: v.transport === x }, l)));
  const cmd = inp(v.command ? [v.command, ...(v.args || [])].map((a) => (/\s/.test(a) ? JSON.stringify(a) : a)).join(" ") : "", "npx -y @modelcontextprotocol/server-filesystem /data");
  const url = inp(v.url, "http://mcp-github:8000/mcp");
  const kv = (obj, ph) => h("textarea", { rows: 2, placeholder: ph, spellcheck: "false" }, Object.entries(obj || {}).map(([k, x]) => `${k}${ph.includes("=") ? "=" : ": "}${x}`).join("\n"));
  const headers = kv(v.headers, "Authorization: Bearer ${GITHUB_TOKEN}"), env = kv(v.env, "GITHUB_TOKEN=${GITHUB_TOKEN}");
  const off = inp((v.disabled_tools || []).join(", "), "delete_repo, push"), only = inp((v.allowed_tools || []).join(", "), "blank = every tool");
  const on = h("input", { type: "checkbox", checked: v.enabled !== false });
  const field = (label, el, hint) => h("label", { class: "field wide" }, h("span", {}, label), el, hint ? h("small", { class: "hint" }, hint) : null);
  const stdioBox = h("div", { class: "fields wide" }, field("Command", cmd, "Started by Argos when first used, kept running. It runs inside the Argos container, so the program (npx, uvx, python) must be there."),
    field("Environment (NAME=value a line)", env, "${NAME} takes the value from Argos's own environment (.env), so a token need not be stored here."));
  const httpBox = h("div", { class: "fields wide" }, field("URL", url), field("Headers (Name: value a line)", headers, "${NAME} reads Argos's environment. Saved values show as ••••; leave them so to keep them."));
  const sync = () => { stdioBox.hidden = transport.value !== "stdio"; httpBox.hidden = transport.value !== "http"; };
  transport.addEventListener("change", sync); sync();
  const pairs = (t, sep) => Object.fromEntries(t.value.split("\n").map((l) => l.split(sep)).filter((p) => p.length > 1 && p[0].trim()).map(([k, ...r]) => [k.trim(), r.join(sep).trim()]));
  modal(s ? `MCP server ${s.name}` : "Add an MCP server", h("div", { class: "fields" },
    field("Name", name, "Lowercase: it is the link /mcp/<name> and the tool prefix."), field("What it is for", desc), field("How Argos reaches it", transport), stdioBox, httpBox,
    field("Turn off these tools", off, "Comma separated. Small local models do better with fewer tools."), field("Or allow only these tools", only),
    h("label", { class: "check wide" }, on, "On")),
  [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (close) => {
    const d = { replace: s ? s.name : "", name: name.value, description: desc.value, transport: transport.value, enabled: on.checked,
      disabled_tools: off.value, allowed_tools: only.value };
    if (transport.value === "stdio") { d.command = cmd.value; d.env = pairs(env, "="); } else { d.url = url.value; d.headers = pairs(headers, ":"); }
    try { await api("POST", "/api/mcp/servers", d); close(); toast("Saved. Press Test to see its tools.", "ok"); loadMcp(); } catch (e) { fail(e); }
  } }]);
}

// ── Assistant settings: its own page ─────────────────────────
// The chat model and the embedding model are picked from what Argos has: your profiles, the models in the library,
// and anything else the engine lists. Another OpenAI-compatible server is under Advanced, for the rare case.
// The assistant's settings live on the Settings page (its Assistant tab), with everything else; the assistant's
// own Settings button takes you there.
async function openAssistantSettings(open = true) {
  if (!open) return show("assistant");
  show("settings");
  $(".tabs[data-tabs=settings] button[data-pane=assistant]").click();
}
async function loadSettingsAssistant() {
  try { await loadSettings(); A.choices = await api("GET", "/api/assistant/choices"); } catch (e) { A.choices = null; }
  renderAssistantSettings();
}

/** A <select> of model choices grouped like the API returns them, with a first "none" option when asked. */
function modelSelect(items, value, { none = null, connected = true } = {}) {
  const sel = h("select", {});
  if (none) sel.append(h("option", { value: "" }, none));
  const groups = {};
  items.forEach((c) => { (groups[c.group] = groups[c.group] || []).push(c); });
  Object.entries(groups).forEach(([g, cs]) => sel.append(h("optgroup", { label: g }, cs.map((c) =>
    h("option", { value: c.id }, `${c.label}${c.label !== c.id ? ` · ${c.id}` : ""}${connected && !c.listed ? " (engine has not listed it yet)" : ""}`)))));
  if (value && !items.some((c) => c.id === value)) sel.append(h("optgroup", { label: "Currently set" }, h("option", { value }, value)));
  sel.value = value || "";
  return sel;
}

function renderAssistantSettings() {
  const cfg = S.settings.assistant, mem = S.settings.memory;
  const ch = A.choices || { chat: [], embed: [], engine_connected: false };
  const field = (label, input, hint, wide) => h("label", { class: `field${wide ? " wide" : ""}` }, h("span", {}, label), input, hint ? h("span", { class: "muted mono-sm" }, hint) : null);

  // the chat model: one of Argos's models, or (Advanced) another server
  let current = cfg.mode === "engine" ? cfg.model : "";
  if (cfg.mode === "managed" && cfg.profile_id) {  // older setups started a profile beside the engine: show its engine model
    const p = S.profiles.find((x) => x.profile_id === cfg.profile_id);
    const c = p && ch.chat.find((x) => x.group === "Profiles" && x.label === p.name);
    current = c ? c.id : "";
  }
  const chat = modelSelect(ch.chat, current, { none: "choose a model…", connected: ch.engine_connected });
  const useOther = h("input", { type: "checkbox", checked: cfg.mode === "endpoint" });
  const endpoint = h("input", { type: "text", value: cfg.endpoint || "", placeholder: "http://other-box:8080/v1", spellcheck: "false" });
  const endpointModel = h("input", { type: "text", value: cfg.mode === "endpoint" ? cfg.model || "" : "", placeholder: "model id on that server", spellcheck: "false" });
  // when the GPUs are full, per model: wait for them, run the same model on the CPU, or switch to a CPU model
  const cpuNote = "Pick a CPU-only profile (GPUs hidden or -ngl 0). Used when the GPU model would have to wait for VRAM or unload something; whichever of the two is already loaded is kept.";
  const fb = (current) => {
    const sel = h("select", {}, [["off", "Wait for the GPUs (no CPU fallback)"], ["same", "Run this model on the CPU instead"],
      ["model", "Switch to a CPU model (below)"]].map(([v, l]) => h("option", { value: v }, l)));
    sel.value = current || "off";
    return sel;
  };
  const fbField = (sel, cpuSel, label, extra) => {
    const cpuWrap = field(label, cpuSel, cpuNote, true);
    const sync = () => { cpuWrap.style.display = sel.value === "model" ? "" : "none"; };
    sel.addEventListener("change", sync); sync();
    return [field("When the GPUs are full", sel, extra || "Run on the CPU: the engine starts it with every GPU hidden when it does not fit (needs Schedule's pool router), so nothing you are using is unloaded for it. Slower, but now.", true), cpuWrap];
  };
  const fbOf = (set, cpu, legacy) => set || (cpu ? "model" : legacy ? "same" : "off");
  const chatFb = fb(fbOf(cfg.fallback, cfg.model_cpu, cfg.cpu_fallback !== false));
  const escFb = fb(fbOf(cfg.escalate_fallback, cfg.escalate_model_cpu, false));
  const embedFb = fb(fbOf(mem.fallback, mem.model_cpu, cfg.cpu_fallback !== false));
  const chatCpu = modelSelect(ch.chat, cfg.model_cpu || "", { none: "choose a CPU model…", connected: ch.engine_connected });
  const syncOther = () => { chat.disabled = useOther.checked; chatCpu.disabled = chatFb.disabled = useOther.checked; };
  useOther.addEventListener("change", syncOther);
  syncOther();

  // escalation: what a hard question is handed to
  const escalate = modelSelect(ch.chat, cfg.escalate_model || "", { none: "none: the small model answers everything", connected: ch.engine_connected });
  const escalateCpu = modelSelect(ch.chat, cfg.escalate_model_cpu || "", { none: "choose a CPU model…", connected: ch.engine_connected });
  const toLoaded = h("input", { type: "checkbox", checked: cfg.escalate_to_loaded !== false });
  const escalateQuant = h("select", {}, ["Q4_K_M", "Q5_K_M", "Q6_K", "Q8_0"].map((q) => h("option", { value: q }, q)));
  escalateQuant.value = cfg.escalate_quant || "Q4_K_M";
  const escalateFetch = h("button", { class: "btn sm", type: "button" }, "Fetch it");
  escalateFetch.onclick = async () => {
    escalateFetch.disabled = true; escalateFetch.textContent = "…";
    try {
      const r = await api("POST", "/api/assistant/setup", { which: "escalate" }, 0);
      if (r && r.model) escalate.value = r.model;
      toast("Fetching the bigger model. It shows up as an engine model once the models folder is scanned.", "ok");
    } catch (e) { fail(e); } finally { escalateFetch.disabled = false; escalateFetch.textContent = "Fetch it"; }
  };

  // the conversation
  const ctx = h("input", { type: "number", value: cfg.context_tokens });
  const keep = h("input", { type: "number", value: cfg.keep_recent });
  const temp = h("input", { type: "number", step: "0.1", value: cfg.temperature });
  const idle = h("select", {}, [[0, "Never"], [5, "5 minutes"], [10, "10 minutes"], [15, "15 minutes"], [30, "30 minutes"], [60, "1 hour"], [240, "4 hours"]]
    .map(([v, l]) => h("option", { value: v }, l)));
  idle.value = String(cfg.idle_unload_min ?? 15);
  if (idle.value === "") idle.append(h("option", { value: cfg.idle_unload_min, selected: true }, `${cfg.idle_unload_min} minutes`));
  const idleCpu = h("select", {}, [[0, "Never: keep it loaded"], [15, "15 minutes"], [30, "30 minutes"], [60, "1 hour"], [240, "4 hours"], [1440, "1 day"]]
    .map(([v, l]) => h("option", { value: v }, l)));
  idleCpu.value = String(cfg.idle_unload_min_cpu ?? 60);
  if (idleCpu.value === "") idleCpu.append(h("option", { value: cfg.idle_unload_min_cpu, selected: true }, `${cfg.idle_unload_min_cpu} minutes`));

  // memory
  const memOn = h("input", { type: "checkbox", checked: !!mem.enabled });
  const memLinks = h("input", { type: "checkbox", checked: mem.links !== false });
  // how it searches: no model at all (words, or the link graph), or an embedding model (with the links)
  const by0 = (mem.search_by || "embed") === "embed" && !mem.model ? "words" : (mem.search_by || "embed");
  const searchBy = h("select", {}, [["words", "Words only: no model, no links"],
    ["links", "Link graph: what records share (model, flag, GPU, failure…), no model runs"],
    ["embed", "Embedding model: also finds what means the same in other words"]]
    .map(([v, l]) => h("option", { value: v }, l)));
  searchBy.value = by0;
  const when0 = mem.embed_when || (mem.background === false ? "search" : "auto");
  const embedWhen = h("select", {}, [["quiet", "Only in downtime: at start and a minute after the models go quiet, never while one works (GPU or CPU)"],
    ["auto", "On the CPU in downtime; on a GPU when a search needs it"],
    ["search", "Only when the bigger model searches"]].map(([v, l]) => h("option", { value: v }, l)));
  embedWhen.value = when0;
  const embed = modelSelect(ch.embed, mem.model, { none: "choose an embedding model…", connected: ch.engine_connected });
  const embedCpu = modelSelect(ch.embed, mem.model_cpu || "", { none: "choose a CPU model…", connected: ch.engine_connected });
  const results = h("input", { type: "number", value: mem.results });
  const embedBox = h("div", { class: "fields wide" });
  const linksRow = h("label", { class: "check wide", title: "No model: each record is linked to the models, profiles, flags, environment variables, GPUs, failures and days it names; records sharing rare things are alike. API: GET /api/assistant/memory/similar?q=… or ?source=…&key=…" },
    memLinks, "Also use the link graph beside the embeddings");
  const syncSearchBy = () => { const e = searchBy.value === "embed"; embedBox.style.display = e ? "" : "none"; linksRow.style.display = e ? "" : "none"; };
  searchBy.addEventListener("change", syncSearchBy);
  syncSearchBy();
  const memEndpoint = h("input", { type: "text", value: mem.endpoint || "", placeholder: "blank = the engine (normal)", spellcheck: "false" });

  const save = async () => {
    try {
      const body = { context_tokens: ctx.value, keep_recent: keep.value, temperature: temp.value, idle_unload_min: idle.value, idle_unload_min_cpu: idleCpu.value,
        escalate_model: escalate.value, escalate_to_loaded: toLoaded.checked,
        escalate_quant: escalateQuant.value, escalate_fallback: escFb.value, escalate_model_cpu: escFb.value === "model" ? escalateCpu.value : "" };
      if (useOther.checked) {
        if (!endpoint.value.trim()) throw new Error("Type the other server's URL, or untick “Use another server”.");
        Object.assign(body, { mode: "endpoint", endpoint: endpoint.value.trim(), model: endpointModel.value.trim() });
      } else {
        Object.assign(body, { mode: "engine", model: chat.value, fallback: chatFb.value, model_cpu: chatFb.value === "model" ? chatCpu.value : "" });
      }
      await api("PUT", "/api/settings/assistant", body);
      if (searchBy.value === "embed" && !embed.value) throw new Error("Choose an embedding model, or search by words or the link graph.");
      await api("PUT", "/api/settings/memory", { enabled: memOn.checked, model: embed.value, fallback: embedFb.value, model_cpu: embedFb.value === "model" ? embedCpu.value : "",
        embed_when: embedWhen.value, links: memLinks.checked || searchBy.value === "links", search_by: searchBy.value, endpoint: memEndpoint.value.trim(), results: results.value });
      await loadSettings();
      toast("Saved the assistant settings.", "ok");
      renderAssistantSettings();
    } catch (e) { fail(e); }
  };

  const engineNote = ch.engine_connected ? null
    : h("p", { class: "hint" }, "The engine is not answering right now, so these lists come from your library and profiles. They load once the engine is up.");
  fill($("#sAssistant"),
    h("div", { class: "row", style: "margin-bottom:12px" }, h("p", { class: "sub", style: "margin:0" }, "A small model that knows your GPUs, speeds and history. Pick it from the models Argos has."),
      h("span", { class: "spacer" }), btn("Open the assistant", () => show("assistant"), "", "message"), btn("Save", save, "primary", "save")),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Chat model")),
      h("p", { class: "hint" }, "Any of your models or profiles. The engine loads it on the first message (or with Load on the chat page) and it shares the GPUs like any other model. A small one is plenty: Qwen3-0.6B fits in under 1 GB."),
      engineNote,
      h("div", { class: "fields" },
        field("GPU model", chat, ch.chat.length ? `${ch.chat.length} to choose from` : "No models yet: add one under Models, or set up Qwen3-0.6B.", true),
        ...fbField(chatFb, chatCpu, "CPU model"),
        h("div", { class: "row wide" }, btn("Set up Qwen3-0.6B", async () => { await setupAssistant(); openAssistantSettings(true); }, "sm", "download"),
          h("span", { class: "muted mono-sm" }, "Uses the file if it is already in your models folder, otherwise downloads it, saves a profile for it and picks it."))),
      h("details", { class: "advanced", open: cfg.mode === "endpoint" }, h("summary", {}, "Advanced: use a model on another server"),
        h("div", { class: "fields", style: "margin-top:8px" },
          h("label", { class: "check wide" }, useOther, "Use another OpenAI-compatible server instead of Argos"),
          field("URL", endpoint, "Its /v1 address.", true), field("Model id", endpointModel)))),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Hard questions")),
      h("p", { class: "hint" }, "The small model reads off the live data. A question about the past, or one wanting advice or a comparison, goes to a bigger model, which also searches the memory; so does one the small model hands over, or an answer of its with numbers that are not in Argos's data. Which bigger model: one loaded and idle already (below), else the escalation model: its GPU version when it fits in the free VRAM, else its CPU version. If neither can start without waiting or unloading something, the chat says so and the small model answers."),
      h("div", { class: "fields" },
        h("label", { class: "check wide", title: "No load and nothing unloaded: a model already in memory that nothing is using answers" },
          toLoaded, "Use a bigger chat model that is already loaded and idle (the coder between prompts, say) before loading the escalation model"),
        field("Escalation model (GPU)", escalate, "empty: no model is loaded for hard questions", true),
        ...fbField(escFb, escalateCpu, "Escalation model (CPU)", "Off: a hard question the GPUs have no room for gets the small model's answer, and the chat says why. Run on the CPU: the escalation model starts on the CPU instead (slow for a big model)."),
        field("Download it at", h("div", { class: "row", style: "gap:8px" }, escalateQuant, escalateFetch), "used only when fetching it"))),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Conversation")),
      h("div", { class: "fields" },
        field("Context window (tokens)", ctx, "Must match the -c of the model above. At about 70% full, or when you press Compact, older turns are summarised."),
        field("Messages kept as written", keep, "The newest ones are never summarised."),
        field("Temperature", temp, "Lower is steadier for questions about numbers."),
        field("Unload when unused for (on a GPU)", idle, "Frees the GPU memory. Only models the assistant itself used are unloaded; Load brings one back.", true),
        field("Unload when unused for (on the CPU)", idleCpu, "A model on the CPU holds RAM, not VRAM, and takes long to start again on the CPU: it can stay. CPU-only profiles and models fallen back to the CPU.", true))),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Memory"), h("span", { class: "spacer" }),
        h("span", { class: `pill ${mem.enabled ? "ok" : ""}` }, !mem.enabled ? "off" : by0 === "embed" ? "searching by meaning" : by0 === "links" ? "searching by links" : "searching by words")),
      h("p", { class: "hint" }, "The assistant remembers your events, notes, profiles, benchmarks and loads. Only the bigger model's questions about the past (what happened, what was tried, why it was slow) search it; nothing else does."),
      h("p", { class: "hint" }, "Words and the link graph need no model at all. An embedding model (nomic-embed, bge, e5, gte…) also finds records that mean the same in other words, at the cost of running it: the engine serves it like any other model."),
      h("div", { class: "fields" },
        h("label", { class: "check wide" }, memOn, "Use the memory"),
        field("Search by", searchBy, "", true),
        linksRow,
        (fill(embedBox,
          field("Embedding model", embed, ch.embed.length ? `${ch.embed.length} to choose from: embedding models and their profiles` : "No embedding models or profiles yet. Download one under Models (search “nomic-embed”), or save a profile with --embedding.", true),
          field("When to embed", embedWhen, "New records wait until then. A search always embeds its own question. A burst starts an unloaded embedder only for 25 new records or more, so it can unload on its idle timer (Conversation → Unload when unused). Records whose numbers move (speeds, open loads) are refreshed only while it is loaded.", true),
          ...fbField(embedFb, embedCpu, "Embedding model (CPU)", "Best another profile of the same embedding model for the CPU model, so the memory's vectors fit both and switching re-embeds nothing.")), embedBox),
        field("Records per question", results)),
      h("details", { class: "advanced" }, h("summary", {}, "Advanced: embeddings from another server"),
        h("div", { class: "fields", style: "margin-top:8px" },
          field("Embeddings URL", memEndpoint, "Leave blank. Only set this if the embedding model runs somewhere other than Argos.", true)))));
}

function initAssistant() {
  $("#aSettingsBtn").onclick = () => openAssistantSettings(true);
  $("#aSend").onclick = sendChat;
  $("#aInput").addEventListener("keydown", (e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendChat(); } });
  $("#aReset").onclick = async () => {
    if (!(await confirmBox("Clear the whole conversation and its summary?", "Reset chat"))) return;
    try { await api("POST", "/api/assistant/reset"); toast("Chat cleared.", "ok"); loadAssistant(); } catch (e) { fail(e); }
  };
  $("#aCompact").onclick = async () => {
    const b = $("#aCompact");
    b.disabled = true;
    try {
      const r = await api("POST", "/api/assistant/compact");
      toast(r.compacted ? `Compacted ${r.compacted} messages into the summary.` : "Nothing to compact yet.", "ok");
    } catch (e) { fail(e); }
    loadAssistant();
  };
  $("#aDigest").onclick = async () => {
    try {
      const res = await api("GET", "/api/assistant/digest");
      modal("What the assistant sees each turn", h("div", { class: "stack" },
        h("p", { class: "hint", style: "margin:0" }, "Built fresh from the database for every message, after the system prompt."),
        h("pre", { class: "code wrap" }, res.digest)));
    } catch (e) { fail(e); }
  };
}

// ── Settings ─────────────────────────────────────────────────
const SETTINGS_FORM = [
  { group: "paths", title: "Paths", fields: [
    { k: "models_dir", label: "Models folder", hint: "Library and download target. In Docker, mount your GGUF folder here (Argos scans /app/models)." }] },
  { group: "odysseus", title: "Odysseus", hint: "Also on the Odysseus page, where you can see what the token may do.", fields: [
    { k: "url", label: "Odysseus URL", ph: "http://odysseus:7000" },
    { k: "token", label: "API token", type: "password", hint: "ody_… from Odysseus → Settings → API tokens." },
    { k: "brain_in_memory", label: "Let the assistant's memory include Odysseus' Brain", type: "check" },
    { k: "use_presets", label: "Use Odysseus' saved Cookbook presets as models", type: "check" }] },
  { group: "always", title: "Always set", hint: "Added to every model the engine starts and every launch here, when the command does not set them already. A preset's own value wins.", fields: [
    { k: "env", label: "Environment (KEY=VALUE per line)", type: "textarea", ph: "HSA_OVERRIDE_GFX_VERSION=9.0.6" },
    { k: "flags", label: "Flags", ph: "-lm dio --no-warmup", wide: true },
    { k: "on_launch", label: "Apply to launches here (playground, measure)", type: "check" },
    { k: "on_export", label: "Apply to every model the engine starts", type: "check" }] },
  { group: "builder", title: "Builder", fields: [
    { k: "command_format", label: "Command format", type: "select", wide: true, options: [["odysseus", "Odysseus (Cookbook shape)"], ["plain", "As written"]] }] },
  { group: "prefab", title: "Prefab defaults", hint: "Every model's prefab starts from these; embedding, vision and MTP models get their extras on top.", fields: [
    { k: "program", label: "Launch program", wide: true, ph: "/app/bin/remote-llama rocm" },
    { k: "host", label: "Host" }, { k: "port", label: "Port" }, { k: "ngl", label: "GPU layers (-ngl)" }, { k: "ctx", label: "Context (-c)" },
    { k: "flash_attn", label: "Flash attention", type: "select", options: [["", "default"], ["on", "on"], ["off", "off"], ["auto", "auto"]] },
    { k: "cache_type", label: "KV cache type", type: "select", options: KV_TYPES.map((t) => [t, t || "default"]) },
    { k: "load_mode", label: "Load mode (-lm)", list: "list-loadmode", ph: "dio" },
    { k: "split_mode", label: "Split mode", type: "select", options: [["", "default"], ["none", "none"], ["layer", "layer"], ["row", "row"]] },
    { k: "jinja", label: "--jinja for chat models", type: "check" },
    { k: "env", label: "Environment (KEY=VALUE per line)", type: "textarea", ph: "HIP_VISIBLE_DEVICES=0" },
    { k: "extra", label: "Extra flags", ph: "--no-warmup" },
    { k: "mtp_args", label: "MTP head arguments", ph: "-md {file} --spec-type draft-mtp --spec-draft-n-max 3", hint: "added for a model with a separate MTP head; {file} is the head. A plain llama.cpp build: -md {file} --spec-type draft" },
    { k: "mtp_env", label: "MTP head environment", ph: "LLAMA_ENABLE_MTP_OPT=1", hint: "set in front of a model with an MTP head; blank for none" }] },
  { group: "gpu", title: "GPU tools", hint: "Where the GPU toolkits are. Blank uses whatever is on PATH inside Argos, which is all most setups need. For a custom ROCm (a TheRock build for gfx906, say) or a second CUDA: mount its folder into the Argos container (a volume in docker-compose, e.g. /mnt/user/appdata/rocm-gfx906:/opt/rocm-gfx906:ro), then put the mounted path here. Runner builds then use its compiler, and runners started by the engine use its libraries.", fields: [
    { k: "rocm_path", label: "ROCm location", ph: "/opt/rocm-gfx906" },
    { k: "cuda_path", label: "CUDA location", ph: "/usr/local/cuda-12.4" },
    { k: "rocm_smi", label: "rocm-smi to use", ph: "/opt/rocm-gfx906/bin/rocm-smi", hint: "blank = the one in the ROCm location, else on PATH" },
    { k: "nvidia_smi", label: "nvidia-smi to use", ph: "/usr/bin/nvidia-smi", hint: "blank = on PATH" },
    { k: "smi_on", label: "Run them on", type: "smiserver", hint: "rocm-smi and nvidia-smi need not be in Argos: a server it reaches over SSH (your llama.cpp container) can run them. Auto uses Argos' own when it has them, else the first connected server whose Check found them. Restart Argos once after the first change so the engine picks it up." }] },
  { group: "kv", title: "KV cache types", hint: "Cache types the VRAM estimate does not know yet, as name=bits per value, comma separated. Bits per value = bytes per block × 8 ÷ values per block: q8_0 is 34 bytes per 32 values = 8.5, q4_0 is 18 per 32 = 4.5. Built in: f32 f16 bf16 f8_e4m3 q8_0 q5_1 q5_0 q4_1 q4_0 iq4_nl turbo6 (6.125) turbo5 (5.125) turbo4 (4.25) turbo3 (3.5) turbo2 (2.5); a name here overrides those.", fields: [
    { k: "custom_types", label: "Custom cache types", wide: true, ph: "turbo5=3.0, mykv=4.25" }] },
  { group: "ttft", title: "Time to first token", hint: "Used by the Builder's TTFT card until a model has measured loads (Argos records each load's time and uses those instead).", fields: [
    { k: "disk_gbps", label: "Model read speed (GB/s)", ph: "2.0", hint: "where your GGUFs live: NVMe behind PCIe 3.0 about 2-3, SATA SSD 0.5, HDD array 0.2" },
    { k: "start_s", label: "Server start (s)", ph: "10", hint: "GPU init, graph reserve and warmup, on top of reading the file" }] },
  { group: "power", title: "GPU power", hint: "How Profiles → Power sets each card's power cap and top clock. fan-bridge (ilofanmonitorgpu) already has the GPUs' sysfs mounted writable and shows their temperatures here.", fields: [
    { k: "backend", label: "Write through", type: "select", options: [["auto", "auto (fan-bridge, sysfs, rocm-smi, amd-smi)"], ["fan-bridge", "fan-bridge"], ["sysfs", "sysfs"], ["rocm-smi", "rocm-smi"], ["amd-smi", "amd-smi"]] },
    { k: "fan_bridge_url", label: "fan-bridge URL", ph: "http://192.168.1.10:5000", hint: "its dashboard address; http://fan-bridge:5000 only if both containers share a Docker network" },
    { k: "fan_bridge_token", label: "fan-bridge power token", type: "password", hint: "FAN_BRIDGE_POWER_TOKEN, if fan-bridge has one set." },
    { k: "rocm_smi_path", label: "rocm-smi", ph: "on PATH" },
    { k: "amd_smi_path", label: "amd-smi", ph: "on PATH" },
    { k: "guard_c", label: "Guard temperature (°C)", type: "number", hint: "a raise waits while any GPU's junction is this hot; a cut never waits" },
    { k: "interval_s", label: "Check every (s)", type: "number" }] },
  { group: "playground", title: "Playground", fields: [
    { k: "llama_bench", label: "llama-bench tab", type: "check", hint: "llama.cpp's own benchmark in the Playground, run where your llama-server runs. Off hides the tab." }] },
  { group: "features", title: "Features", custom: () => featuresCard() },
  { group: "downloads", title: "Downloads", fields: [
    { k: "hf_endpoint", label: "Hugging Face endpoint", ph: "https://huggingface.co" },
    { k: "hf_token", label: "HF token", type: "password", hint: "Only for gated or private repos." },
    { k: "vram_gb", label: "VRAM for fit (GB)", type: "number", hint: "0 = detect from telemetry / sysfs / nvidia-smi." }] },
  { group: "telemetry", title: "Telemetry", hint: "GPU readings for Logs, Inventory and the Schedule. Everything stays on this machine: the engine samples the GPUs it runs on, and Argos reads them from it.", fields: [
    { k: "enabled", label: "Record GPU history", type: "check" },
    { k: "source", label: "Source", type: "select", wide: true, options: [["auto", "Auto: the engine, else this machine directly"], ["engine", "The engine (rocm-smi / nvidia-smi / sysfs)"], ["local", "This machine directly (sysfs / nvidia-smi)"], ["off", "Off"]] },
    { k: "interval_s", label: "Every (seconds)", type: "number" },
    { k: "keep_minutes", label: "Keep readings (minutes)", type: "number", hint: "Older raw GPU readings are deleted; each finished hour is kept as an hourly summary first." },
    { k: "hourly_days", label: "Keep hourly GPU history (days)", type: "number", hint: "Usage's 24h to 1y ranges, the GPU busy and VRAM peak of old loads, and the assistant's last 7 days read these. 24 rows a day per card. 0 = keep for good." }] },
];

function settingsField(f, val) {
  let input;
  if (f.type === "smiserver") {
    // auto, here, then each SSH server whose Check found rocm-smi or nvidia-smi
    const fillOpts = (servers) => {
      const named = servers.filter((sv) => sv.kind !== "local" && Object.values((sv.engines || {}).smi || {}).some(Boolean))
        .map((sv) => [sv.name, `${sv.name} (${Object.entries(sv.engines.smi).filter(([, p]) => p).map(([t]) => t).join(", ")})`]);
      const opts = [["auto", "Auto: Argos' own, else a server that has them"], ["here", "Only Argos' own"], ...named];
      if (val && !opts.some(([v]) => v === val)) opts.push([val, `${val} (not found: Check it)`]);
      fill(input, opts.map(([v, l]) => h("option", { value: v }, l)));
      input.value = val || "auto";
    };
    input = h("select", {});
    fillOpts(SV.servers);
    if (!SV.servers.length) api("GET", "/api/servers").then((r) => { SV.servers = r.servers; fillOpts(SV.servers); }).catch(() => {});
  } else if (f.type === "select" || f.type === "profile") {
    const opts = f.type === "profile" ? [["", "none"], ...S.profiles.map((p) => [p.profile_id, p.name])] : f.options;
    input = h("select", {}, opts.map(([v, l]) => h("option", { value: v }, l)));
    input.value = val ?? "";
  } else if (f.type === "check") {
    input = h("input", { type: "checkbox", checked: !!val });
    return { input, el: h("label", { class: "check wide" }, input, f.label) };
  } else if (f.type === "textarea") {
    input = h("textarea", { rows: 3, placeholder: f.ph || "", spellcheck: "false" }, val || "");
  } else {
    input = h("input", { type: f.type || "text", value: val ?? "", placeholder: f.ph || "", list: f.list || null, step: f.step || null, spellcheck: "false" });
  }
  const wide = f.wide || ["textarea", "check"].includes(f.type) || (f.hint && f.hint.length > 40) || /dir|file|config|cookbook|endpoint|url/.test(f.k);
  return { input, el: h("label", { class: `field${wide ? " wide" : ""}` }, h("span", {}, f.label), input, f.hint ? h("span", { class: "muted mono-sm" }, f.hint) : null) };
}

/** Settings -> GPU tools -> Find ROCm: every ROCm folder Argos can see and what it can do. A runtime-only ROCm (no
 * compiler) runs builds but cannot make them; a runner install needs one that can. */
async function findRocm(box, use) {
  fill(box, h("p", { class: "hint" }, "Looking…"));
  let found;
  try { found = (await api("GET", "/api/gputools/rocm")).found; } catch (e) { fill(box, h("p", { class: "hint" }, e.message)); return; }
  if (!found.length) {
    fill(box, h("p", { class: "hint" }, "No ROCm folder inside Argos. Mount one into the container (a volume, e.g. /mnt/user/appdata/rocm-gfx906:/opt/rocm-gfx906:ro), restart Argos and look again."));
    return;
  }
  const yes = (v, label) => h("span", { class: `pill ${v ? "ok" : ""}`, title: v || `no ${label}` }, `${v ? "✓" : "✗"} ${label}`);
  fill(box, found.map((r) => h("div", { class: "row", style: "gap:8px;flex-wrap:wrap;align-items:center" },
    h("b", { class: "mono-sm" }, r.path), r.version ? h("span", { class: "muted mono-sm" }, r.version) : null,
    yes(r.compiler, "compiler (builds)"), yes(r.rocm_smi || r.amd_smi, r.rocm_smi ? "rocm-smi" : r.amd_smi ? "amd-smi" : "rocm-smi"),
    r.archs.length ? h("span", { class: "chip", title: "the GPUs its math libraries were built for" }, r.archs.slice(0, 6).join(" ") + (r.archs.length > 6 ? " …" : "")) : null,
    r.configured ? h("span", { class: "pill ok" }, "in use") : btn("Use this", () => use(r.path), "sm ghost"))),
    found.some((r) => r.can_build) ? null : h("p", { class: "hint" }, "None of these has a compiler: they can run ROCm programs but not build them. A runner install (whisper.cpp, stable-diffusion.cpp) needs a full ROCm SDK mounted into Argos."));
}

function renderSettings() {
  if (!S.settings) return;
  fill($("#sGrid"), SETTINGS_FORM.map((g) => {
    if (g.custom) return g.custom(g);
    const vals = S.settings[g.group] || {};
    const fields = g.fields.map((f) => ({ f, ...settingsField(f, vals[f.k]) }));
    const save = async () => {
      const out = {};
      fields.forEach(({ f, input }) => { out[f.k] = f.type === "check" ? input.checked : input.value; });
      try {
        await api("PUT", `/api/settings/${g.group}`, out);
        await loadSettings();
        toast(`Saved ${g.title.toLowerCase()}.`, "ok");
        if (g.group === "builder") B.format = S.settings.builder.command_format;
        if (g.group === "paths") loadLibrary();
        if (g.group === "playground") applyPlaygroundTabs();
      } catch (e) { fail(e); }
    };
    const tools = g.group === "gpu" ? h("div", { id: "sToolsLine" }) : null;
    if (tools) api("GET", "/api/runners/torch-builds").then((r) => { LC.torch = r; fill(tools, toolsLine()); }).catch(() => {});
    const scan = g.group === "gpu" ? h("div", { class: "stack", style: "margin-top:10px" }) : null;
    const scanBtn = scan ? btn("Find ROCm", () => findRocm(scan, (path) => {
      const f = fields.find((x) => x.f.k === "rocm_path"); if (f) f.input.value = path; save();
    }), "sm", "search") : null;
    return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, g.title), h("span", { class: "spacer" }), scanBtn, btn("Save", save, "sm primary", "save")),
      g.hint ? h("p", { class: "hint" }, g.hint) : null, h("div", { class: "fields" }, fields.map((x) => x.el)), tools, scan);
  }));
}



// ── Servers ──────────────────────────────────────────────────
// Laid out like Odysseus' Cookbook → Settings → Servers: one card per machine, split into Connection, Environment,
// Model directories (tags with a download-target check and a remove ✖) and Status, plus an inline key panel.
// Local is this container; the rest are reached over SSH.
const SV = { servers: [], draft: null, keyOpen: new Set(), keys: {} };
const SV_COLORS = [["", "Auto"], ["#ff5555", "Red"], ["#ffb86c", "Orange"], ["#f1fa8c", "Yellow"], ["#50fa7b", "Green"],
  ["#8be9fd", "Cyan"], ["#6c8cff", "Blue"], ["#bd93f9", "Purple"], ["#ff79c6", "Pink"]];
const svAuto = (i) => SV_COLORS[1 + (i % (SV_COLORS.length - 1))][0];
const blankServer = () => ({ id: null, name: "", kind: "ssh", host: "", port: 22, gpu: "auto", env_kind: "none", env_value: "", llama_server: "",
  model_dirs: [], download_dir: "", color: "", status: "unknown", engines: {}, has_key: false, is_default: false });

// ── Engines → Others: whisper, Kokoro, sd-server and custom runners, here or elsewhere ──
const LC = { data: null, polling: {}, open: new Set(), catalog: {}, pick: {} };
/** The models a runner can download: a dropdown of every choice (grouped) and a Download button. */
function catalogRow(r) {
  if (!["whisper", "kokoro", "sdcpp"].includes(r.kind)) return null;
  const C = LC.catalog[r.id];
  if (!C) {
    LC.catalog[r.id] = { loading: true, choices: [] };
    api("GET", `/api/runners/${encodeURIComponent(r.id)}/catalog`).then((x) => { LC.catalog[r.id] = x; renderLocal(); })
      .catch((e) => { LC.catalog[r.id] = { choices: [], error: e.message }; renderLocal(); });
    return h("p", { class: "hint" }, "Loading the models it can download…");
  }
  if (C.loading) return h("p", { class: "hint" }, "Loading the models it can download…");
  if (!C.choices.length) return C.error ? h("p", { class: "hint" }, C.error) : null;
  const groups = [];
  for (const c of C.choices) { let g = groups.find((x) => x.name === c.group); if (!g) groups.push(g = { name: c.group, items: [] }); g.items.push(c); }
  const cur = LC.pick[r.id] || (C.choices.find((c) => !c.have && /turbo|^model$|sd-v1-5/.test(c.key)) || C.choices[0]).key;
  const sel = h("select", { style: "min-width:280px;flex:1" }, groups.map((g) => h("optgroup", { label: g.name },
    g.items.map((c) => h("option", { value: c.key, selected: c.key === cur }, `${c.have ? "✓ " : ""}${c.label} · ~${size(c.approx || 0)}`)))));
  const chosen = () => C.choices.find((c) => c.key === sel.value) || C.choices[0];
  const note = h("small", { class: "hint", style: "display:block" });
  const showNote = () => { const c = chosen(); note.textContent = [c.note, c.have ? "already downloaded" : c.missing < c.parts.length ? `${c.missing} of ${c.parts.length} files still to get` : "", `to ${c.folder}`].filter(Boolean).join(" · "); };
  sel.addEventListener("change", () => { LC.pick[r.id] = sel.value; showNote(); });
  showNote();
  const go = btn("Download", async () => {
    const c = chosen();
    try {
      const x = await api("POST", `/api/runners/${encodeURIComponent(r.id)}/catalog/download`, { key: c.key });
      if (x.have) return toast(`${c.label} is already here.`, "ok");
      toast(`Downloading ${c.label} (Models → Downloads shows progress).${x.model ? ` Its sd-server arguments are set on ${x.model}.` : ""} It shows up here once it is done.`, "ok");
      delete LC.catalog[r.id];
      loadLocal();
    } catch (e) { fail(e); }
  }, "sm primary", "download");
  return h("div", { class: "field wide", style: "margin:10px 0 0" },
    h("span", {}, r.kind === "kokoro" ? "Get the model or a voice" : "Get a model"),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, sel, go,
      btn("Refresh", () => { delete LC.catalog[r.id]; renderLocal(); }, "sm ghost")),
    note, h("small", { class: "hint", style: "display:block" }, `List from ${C.source}.`));
}
async function loadLocal() {
  if (!LC.torch) api("GET", "/api/runners/torch-builds").then((r) => { LC.torch = r; if (LC.data) renderLocal(); }).catch(() => {});
  try { LC.data = await api("GET", "/api/runners"); } catch (e) { fill($("#lcList"), h("div", { class: "card" }, h("div", { class: "empty" }, e.message))); return; }
  renderLocal();
  loadOthersUsage();
  if (!LC.usageTimer) LC.usageTimer = setInterval(() => {
    const pane = document.querySelector('.pane[data-pane="local"]');
    if (pane && pane.classList.contains("on") && pane.offsetParent) loadOthersUsage();
  }, 30000);
  for (const r of LC.data.runners) if (r.job && r.job.state === "running") pollInstall(r.id);
}
async function saveRunner(id, patch) {
  try { LC.data = await api("PUT", `/api/runners/${encodeURIComponent(id)}`, patch); renderLocal(); } catch (e) { fail(e); }
}
function pollInstall(id) {
  if (LC.polling[id]) return;
  LC.polling[id] = setInterval(async () => {
    let j;
    try { j = (await api("GET", `/api/runners/${encodeURIComponent(id)}/install`)).job; } catch { return; }
    const pre = document.querySelector(`[data-runner-log="${CSS.escape(id)}"]`);
    if (pre) { pre.textContent = j.log || ""; pre.scrollTop = pre.scrollHeight; }
    if (j.state !== "running") {
      clearInterval(LC.polling[id]); delete LC.polling[id];
      toast(j.state === "done" ? `${id} installed.` : `${id}: ${j.error || "install failed"}`, j.state === "done" ? "ok" : "err");
      loadLocal();
    }
  }, 1500);
}
async function installRunner(r) {
  const steps = (r.steps || []).map((s) => (s.download ? `download ${s.download}\n  → unpack to ${s.unzip}` : `${s.cwd ? `(in ${s.cwd}) ` : ""}${s.run}`));
  if (!steps.length) return toast("Nothing to install yet: add an install command first.", "err");
  const ok = await confirmBox(h("div", {}, h("p", {}, `Install ${r.label} for ${r.device.toUpperCase()} into ${r.folder}. These steps run, in this order:`),
    h("pre", { class: "pre", style: "max-height:40dvh;white-space:pre-wrap" }, steps.join("\n\n"))), "Install");
  if (!ok) return;
  try { await api("POST", `/api/runners/${encodeURIComponent(r.id)}/install`); toast(`Installing ${r.label}…`, "ok"); LC.open.add(r.id); await loadLocal(); pollInstall(r.id); } catch (e) { fail(e); }
}
async function checkRunner(r, button) {
  button.disabled = true; button.textContent = "Starting…";
  try { const res = await api("POST", `/api/runners/${encodeURIComponent(r.id)}/check`); toast(`${res.model} started and answered (${res.seconds}s).`, "ok"); }
  catch (e) { fail(e); }
  button.disabled = false; button.textContent = "Check";
}
const TASK_LABEL = { "speech-to-text": "speech to text", "text-to-speech": "text to speech", image: "image", "": "—" };
function runnerCard(r) {
  const pill = r.job && r.job.state === "running" ? h("span", { class: "pill warn" }, `installing ${r.job.step}/${r.job.steps}…`)
    : r.remote === "url" ? h("span", { class: "pill ok" }, "external service")
    : r.remote === "server" ? h("span", { class: `pill ${r.installed ? "ok" : "warn"}` }, r.installed ? "over SSH" : "server missing")
    : r.installed ? h("span", { class: "pill ok" }, "installed") : h("span", { class: "pill" }, "not installed");
  const device = h("select", { title: "What it runs on" }, (LC.data.devices || []).map((d) => h("option", { value: d, selected: d === r.device }, d.toUpperCase())));
  device.addEventListener("change", () => saveRunner(r.id, { device: device.value }));
  const on = h("input", { type: "checkbox", checked: r.enabled !== false });
  on.addEventListener("change", () => saveRunner(r.id, { enabled: on.checked }));
  const o = r.opts || {};
  const opt = (k, label, ph, hint) => {
    const i = h("input", { type: "text", value: o[k] || "", placeholder: ph, spellcheck: "false" });
    i.addEventListener("change", () => saveRunner(r.id, { opts: { [k]: i.value.trim() } }));
    return h("label", { class: "field wide" }, h("span", {}, label), i, hint ? h("small", { class: "hint" }, hint) : null);
  };
  const rocm = r.device === "rocm";
  const remote = r.remote || "";  // "url" or "server": nothing is installed in Argos
  const extra = remote ? [r.kind === "whisper" && remote === "server" ? opt("args", "Extra arguments (optional)", "--threads 8 --beam-size 5", "Added to every whisper-server Argos starts there.") : null]
    : r.kind === "blender" ? []
    : r.addon ? [opt("program", "Use your own ffmpeg instead", "/opt/ffmpeg/bin/ffmpeg", "blank = the one installed here, else ffmpeg on PATH")]
    : r.kind === "kokoro" ? [opt("repo", "Git repository (optional)", "https://github.com/someone/Kokoro-FastAPI-fork", "blank = the official Kokoro-FastAPI"),
      rocm ? torchPicker(r) : null,
      rocm ? opt("torch_index", "…or paste a link to a build", "https://example.org/torch-builds/index.txt",
        "Paste where the build lives, one of: an index.txt that lists wheel files (how ML-gfx906 publishes its MI50 builds: copy the URL from its Wheels table for your ROCm version); a pip index URL; or .whl files or links, comma separated. Install creates the environment in that build's Python (3.12 for ML-gfx906), installs the build, then Kokoro without the stock ROCm PyTorch. Blank: the stock one.") : null]
    : r.kind === "sdcpp" ? [opt("program", "Use an sd-server you already built (optional)", "/opt/sdcpp/build/bin/sd-server", "With this set Argos uses that file and never compiles."),
      opt("repo", "Git repository (optional)", "https://github.com/someone/stable-diffusion.cpp-fork", "blank = the latest prebuilt release on Windows, the official repo built from source elsewhere"),
      rocm ? opt("gpu_target", "GPU architecture (optional)", "detected", "Blank: Install asks rocminfo which chip families this machine has (gfx906 for MI50/MI60) and builds for them.") : null]
    : r.kind === "whisper" ? [opt("program", "Use a whisper-server you already built (optional)", "/opt/whisper/build/bin/whisper-server",
        "A built program, not a repo: with this set Argos uses that file and never compiles. Leave blank to install from a repository below."),
      opt("args", "Extra arguments (optional)", "--threads 8 --beam-size 5",
        "Added to every whisper-server this runner starts. Argos already passes the host, port, model and the OpenAI path, and starts and stops the server itself, so a fork's own --lazy-load and --idle-timeout are best left out: they are off unless you add them here."),
      opt("repo", "Git repository (optional)", "https://github.com/someone/whisper.cpp-fork", "blank = prebuilt on Windows, the official whisper.cpp elsewhere; a fork builds from source"),
      rocm ? opt("gpu_target", "GPU architecture (optional)", "detected", "ROCm compiles the GPU code ahead of time for each chip family, with no generic fallback, so the build has to name yours. Blank: Install asks rocminfo which this machine has (gfx906 for MI50/MI60) and builds for all of them. Fill it only to build for other cards, comma separated.") : null]
    : [];
  const models = (r.models || []).map((m) => {
    const sel = h("select", { title: "Which runner serves this model" }, [["", `automatic (${r.label})`], ["none", "do not serve"]].map(([v, l]) => h("option", { value: v }, l)));
    sel.addEventListener("change", async () => { try { await api("PUT", `/api/runners/overrides/${encodeURIComponent(m.id)}`, { runner: sel.value }); loadLocal(); } catch (e) { fail(e); } });
    const alias = r.kind === "whisper" && m.id === ((o.default_model) || (r.models.slice().sort((a, b) => a.size - b.size)[0] || {}).id) ? "whisper-1"
      : r.kind === "kokoro" ? "tts-1, tts-1-hd" : r.kind === "sdcpp" && m === r.models[0] ? "dall-e-3" : "";
    let args = null;
    if (r.kind === "sdcpp") {
      args = h("input", { type: "text", value: (o.model_args || {})[m.id] || "", placeholder: "--vae /models/vae/ae.safetensors --steps 20", spellcheck: "false", style: "min-width:220px",
        title: "Added to this model's sd-server command: the VAE, text encoder (--llm, --clip_l, --t5xxl) or defaults it needs" });
      args.addEventListener("change", () => saveRunner(r.id, { opts: { model_args: { ...(o.model_args || {}), [m.id]: args.value.trim() } } }));
    }
    return h("tr", {}, h("td", { class: "mono-sm" }, m.id), h("td", {}, TASK_LABEL[m.task] || m.task || DASH),
      h("td", { class: "mono-sm" }, alias || DASH), h("td", { class: "num" }, m.size ? size(m.size) : DASH), h("td", {}, m.path ? sel : ""),
      r.kind === "sdcpp" ? h("td", {}, args) : null);
  });
  const log = h("pre", { class: "log", style: "max-height:240px", "data-runner-log": r.id }, (r.job && r.job.log) || "");
  const open = LC.open.has(r.id) || (r.job && r.job.state === "running");
  const details = h("details", { open }, h("summary", { class: "hint" }, "Install steps and log"),
    h("pre", { class: "pre", style: "white-space:pre-wrap" }, (r.steps || []).map((s) => (s.download ? `download ${s.download}` : s.run)).join("\n") || "(none)"), log);
  details.addEventListener("toggle", () => { details.open ? LC.open.add(r.id) : LC.open.delete(r.id); });
  const actions = remote ? [] : [btn(r.installed ? "Reinstall" : "Install", () => installRunner(r), r.installed ? "sm" : "sm primary", "download")];
  if (!r.addon) { const cb = btn("Check", () => checkRunner(r, cb), "sm", "check"); actions.push(cb); }
  if (r.kind === "custom") actions.push(btn("Scan again", async () => { try { await api("POST", `/api/runners/${encodeURIComponent(r.id)}/scan`); loadLocal(); } catch (e) { fail(e); } }, "sm ghost"),
    btn("Remove", async () => { if (!(await confirmBox(`Forget the runner ${r.id}? Its folder stays on disk.`, "Remove"))) return; try { const x = await api("DELETE", `/api/runners/${encodeURIComponent(r.id)}`); toast(`Removed. Files left in ${x.folder}.`, "ok"); loadLocal(); } catch (e) { fail(e); } }, "sm danger"));
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, r.label), pill, r.task ? h("span", { class: "chip" }, TASK_LABEL[r.task] || r.task) : null,
      r.endpoint ? h("span", { class: "chip mono-sm" }, r.endpoint) : null, h("span", { class: "spacer" }),
      h("label", { class: "check" }, on, "on"), r.addon ? null : device, ...actions),
    h("p", { class: "hint", style: "margin-top:0" }, r.about, r.detail ? ` · found: ${r.detail}` : "", " · ",
      h("span", { title: r.folder, class: "mono-sm" }, `runners/${r.id}`)),
    r.kind === "custom" ? customFields(r) : null,
    RUNS_ELSEWHERE[r.kind] ? whereFields(r) : null,
    extra.some(Boolean) ? h("div", { class: "fields" }, extra.filter(Boolean)) : null,
    r.addon ? null : h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, ["Model", "Does", "Also answers to", "Size", "Served by", ...(r.kind === "sdcpp" ? ["Extra arguments"] : [])].map((x) => h("th", {}, x)))),
      h("tbody", {}, models.length ? models : h("tr", {}, h("td", { colspan: 5 }, h("span", { class: "muted" },
        r.kind === "whisper" ? ((r.skipped || []).length ? "No whisper model it can read yet: see below."
          : "No whisper model yet. Put a ggml-*.bin file in the models folder Argos uses (the same one as your chat models).")
          : r.kind === "sdcpp" ? "No image model yet. Put a .gguf, .safetensors or .ckpt image model in the models folder Argos uses."
          : r.kind === "custom" ? "One model: this runner's start command. Give a model-file pattern and ${MODEL_PATH} in the start command to serve one model per file."
          : r.installed ? "—" : "Install it first.")))))),
    r.addon || remote === "url" ? null : catalogRow(r),
    // whisper models it found but cannot read: a Hugging Face copy is not the ggml file whisper.cpp needs
    (r.skipped || []).length ? h("div", { class: "card", style: "margin:10px 0 0;background:var(--bg)" },
      h("p", { class: "hint", style: "margin-top:0" }, "Found in your models folder but not usable by whisper.cpp: these are the Hugging Face (Transformers) copies, and whisper.cpp reads only ggml-*.bin files. The same model as a ggml file comes from ggerganov/whisper.cpp; once it is downloaded it shows up above."),
      h("div", { class: "ody-list" }, r.skipped.map((m) => h("div", { class: "ody-row" },
        h("div", { class: "ody-main" }, h("div", { class: "cell-main" }, m.name), h("div", { class: "cell-sub mono-sm", title: m.path }, `${m.format || "?"} · ${m.why}`)),
        btn(`Download ${m.ggml}`, async () => {
          try { await api("POST", `/api/runners/${encodeURIComponent(r.id)}/catalog/download`, { key: m.ggml }); toast(`Downloading ${m.ggml} to your models folder (Models → Downloads).`, "ok"); }
          catch (e) { fail(e); }
        }, "sm primary", "download"))))) : null,
    details);
}
// whisper, Kokoro and sd-server can run in a container of their own, so rebuilding Argos does not rebuild them
const RUNS_ELSEWHERE = { whisper: { ssh: true, prog: "/app/whisper-server", url: "http://whisper:8080" },
  kokoro: { ssh: false, url: "http://kokoro:8880" }, sdcpp: { ssh: true, prog: "/app/sd-server", url: "http://sdcpp:1234" },
  blender: { ssh: false, url: "http://argos-blender:8161", cpu: true } };
function whereFields(r) {
  const o = r.opts || {}, R = RUNS_ELSEWHERE[r.kind], servers = LC.data.servers || [];
  const cur = o.where === "url" || (o.where === "server" && R.ssh) ? o.where : "here";
  const sel = h("select", {}, [["here", "here, installed inside Argos"], ...(R.ssh ? [["server", "in another container, over SSH (like your llama.cpp one)"]] : []),
    ["url", "a service that is already running (its URL)"]].map(([v, l]) => h("option", { value: v, selected: v === cur }, l)));
  sel.addEventListener("change", () => saveRunner(r.id, { opts: { where: sel.value } }));
  const text = (k, label, ph, hint) => {
    const i = h("input", { type: "text", value: o[k] || "", placeholder: ph, spellcheck: "false" });
    i.addEventListener("change", () => saveRunner(r.id, { opts: { [k]: i.value.trim() } }));
    return h("label", { class: "field wide" }, h("span", {}, label), i, hint ? h("small", { class: "hint" }, hint) : null);
  };
  const out = [h("label", { class: "field wide" }, h("span", {}, "Where it runs"), sel)];
  if (cur === "server") {
    const pick = h("select", {}, h("option", { value: "" }, servers.length ? "pick a server…" : "no SSH server yet: add one on the Servers page"),
      servers.map((x) => h("option", { value: String(x.id), selected: String(x.id) === String(o.server || "") }, `${x.name} (${x.host})`)));
    pick.addEventListener("change", () => saveRunner(r.id, { opts: { server: pick.value } }));
    out.push(h("label", { class: "field wide" }, h("span", {}, "Server (from the Servers page)"), pick,
      h("small", { class: "hint" }, "Argos starts and stops it there per model over SSH, the same way as llama-server, so VRAM is freed when it unloads. That container needs sshd with Argos's key, and the models folder mounted at the same path as in Argos.")),
      text("remote_program", "Program in that container", R.prog, `blank = ${r.kind === "whisper" ? "whisper-server" : "sd-server"} on its PATH`));
  } else if (cur === "url" && R.cpu) {
    out.push(text("url", "Service URL (as Argos reaches it)", R.url,
      "An argos-blender container (docker/blender in the Argos repo). Argos sends it each batch and gets the models back; it keeps nothing. Set the same ARGOS_BLENDER_TOKEN on both containers."));
    return h("div", { class: "fields" }, out);
  } else if (cur === "url") {
    const mon = h("select", {}, h("option", { value: "" }, "none: find it among the GPU processes"),
      servers.map((x) => h("option", { value: String(x.id), selected: String(x.id) === String(o.monitor_server || "") }, `${x.name} (${x.host})`)));
    mon.addEventListener("change", () => saveRunner(r.id, { opts: { monitor_server: mon.value } }));
    out.push(h("label", { class: "field wide" }, h("span", {}, "Measure its VRAM on (optional)"), mon,
        h("small", { class: "hint" }, "A server from the Servers page that is this service's own container (or runs only it): Argos adds up the GPU memory there over SSH. Without one, Argos looks for its process on the GPUs: by its address when Argos runs with pid: host, else by the size hint, else as the only process left that Argos did not start.")),
      text("vram_hint", "Size hint (GiB, optional)", "1.5", "About how much VRAM it holds, to tell it apart from other processes outside Argos."));
    out.push(text("url", "Service URL (as Argos reaches it)", R.url,
      r.kind === "whisper" ? "A whisper-server you run yourself, started with --inference-path /v1/audio/transcriptions. Argos only sends it requests: it never starts or stops it, so its VRAM stays in use."
        : r.kind === "kokoro" ? "A Kokoro-FastAPI container, e.g. http://kokoro:8880 on the same Docker network. Argos only sends it requests: it never starts or stops it, so its VRAM stays in use."
        : "An sd-server you run yourself. Argos only sends it requests: it never starts or stops it, so its VRAM stays in use."));
  }
  if (cur !== "here") out.push(othersUsage(r));
  return h("div", { class: "fields" }, out);
}
// what a runner outside Argos holds on the GPUs, read every 30 s (others_vram.Monitor)
function othersUsage(r) {
  const u = ((LC.usage || {}).runners || {})[r.id];
  const box = h("div", { class: "wide hint", style: "margin:0", "data-usage": r.id });
  if (!u) { box.append("VRAM: measuring… (every 30 s)"); return box; }
  const cards = Object.entries(u.cards || {}).map(([c, g]) => `${cardFull(c)} ${gib(g)}`).join(", ");
  box.append(h("b", {}, "VRAM now: "), u.vram_gib == null ? "unknown" : gib(u.vram_gib), cards ? ` (${cards})` : "",
    u.peak_gib != null ? ` · peak in the last hour ${gib(u.peak_gib)}` : "",
    u.server_total_gib != null ? ` · ${u.server} holds ${gib(u.server_total_gib)} in all` : "",
    ` · ${u.how}`, u.error ? h("span", { class: "warn-text" }, ` · ${u.error}`) : "");
  return box;
}
async function loadOthersUsage() {
  try { LC.usage = await api("GET", "/api/runners/usage"); } catch { return; }
  // in place: a full redraw would take the cursor out of a field being typed in
  for (const el of document.querySelectorAll("[data-usage]")) {
    const r = ((LC.data || {}).runners || []).find((x) => x.id === el.dataset.usage);
    if (r) el.replaceWith(othersUsage(r));
  }
}
function toolsLine() {
  const t = (LC.torch || {}).tools;
  if (!t) return null;
  const u = t.using || {};
  const item = (name, path, need) => h("span", { class: `pill ${path ? "ok" : need ? "warn" : ""}`, title: path || "not found" }, `${name} ${path ? "✓" : "—"}`);
  return h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:0 0 8px" },
    h("span", { class: "hint", style: "margin:0" }, "Tools here:"),
    item("git", u.git), item("cmake", u.cmake), item("C++ compiler", u["c++"]), item("ROCm compiler", u.hipconfig), item("CUDA compiler", u.nvcc),
    item("rocm-smi", u["rocm-smi"]), item("nvidia-smi", u["nvidia-smi"]),
    h("span", { class: "hint", style: "margin:0" }, "Install fetches git, cmake and a C++ compiler itself when they are missing. A GPU compiler comes from the ROCm or CUDA SDK: Settings → GPU tools."));
}
function torchPicker(r) {
  const T = LC.torch || { builds: [], archs: [] };
  const cur = (r.opts || {}).torch_index || "";
  const sel = h("select", {}, h("option", { value: "" }, T.builds.length ? "the stock ROCm PyTorch" : "no list available (offline): paste a link below"),
    T.builds.map((b) => h("option", { value: b.url, selected: b.url === cur }, `PyTorch ${b.torch} · ROCm ${b.rocm} · ${b.gpu} · ${b.source}`)),
    cur && !T.builds.some((b) => b.url === cur) ? h("option", { value: cur, selected: true }, "the link pasted below") : null);
  sel.addEventListener("change", () => saveRunner(r.id, { opts: { torch_index: sel.value } }));
  const archs = T.archs.length ? `This machine reports ${T.archs.join(", ")}.` : "rocminfo did not answer here, so the cards are unknown.";
  return h("label", { class: "field wide" }, h("span", {}, "Custom PyTorch build (optional)"), sel,
    h("small", { class: "hint" }, `${archs} Stock ROCm PyTorch may not support older cards like the MI50 (gfx906). Pick the build for your card whose ROCm version matches the ROCm on this machine (rocminfo shows it as "Runtime Version"). Install then makes Kokoro's environment in that build's Python, installs the build, and installs Kokoro without the stock one.`));
}
function customFields(r) {
  const o = r.opts || {}, sc = r.scan || { install: [], start: [] };
  const area = (k, label, ph, found) => {
    const t = h("textarea", { rows: 2, placeholder: ph, spellcheck: "false" }, o[k] || "");
    t.addEventListener("change", () => saveRunner(r.id, { opts: { [k]: t.value.trim() } }));
    const pick = found.length ? h("select", { title: "Found by Scan" }, h("option", { value: "" }, `found by Scan (${found.length})…`),
      found.map((f) => h("option", { value: f.cmd }, `${f.cmd.slice(0, 90)} — ${f.source}`))) : null;
    if (pick) pick.addEventListener("change", () => { if (pick.value) { t.value = pick.value; saveRunner(r.id, { opts: { [k]: pick.value } }); } });
    return h("label", { class: "field wide" }, h("span", {}, label), t, pick);
  };
  const task = h("select", {}, [["", "what does it do?"], ["speech-to-text", "speech to text"], ["text-to-speech", "text to speech"], ["image", "image"], ["chat", "chat"]]
    .map(([v, l]) => h("option", { value: v, selected: v === (o.task || "") }, l)));
  task.addEventListener("change", () => saveRunner(r.id, { opts: { task: task.value } }));
  const small = (k, label, ph) => { const i = h("input", { type: "text", value: o[k] || "", placeholder: ph }); i.addEventListener("change", () => saveRunner(r.id, { opts: { [k]: i.value.trim() } })); return h("label", { class: "field" }, h("span", {}, label), i); };
  return h("div", { class: "fields" },
    h("label", { class: "field" }, h("span", {}, "Repository"), h("input", { type: "text", value: o.repo || "", disabled: true })),
    h("label", { class: "field" }, h("span", {}, "Does"), task),
    area("install", "Install command (one per line, runs in the runner's folder)", "uv venv .venv && uv pip install --python .venv -r requirements.txt", sc.install || []),
    area("start", "Start command (${PORT} is the port Argos gives it; it must listen on 127.0.0.1)", ".venv/bin/python server.py --host 127.0.0.1 --port ${PORT}", sc.start || []),
    small("models_glob", "Model files (optional)", "**/*.onnx"),
    h("p", { class: "hint wide", style: "margin:0" }, "Like your llama.cpp box: one program, many models. With a pattern here and ${MODEL_PATH} in the start command, every matching file in the models folder Argos uses (the same one llama.cpp reads, e.g. your LLMBin) becomes its own model, each started on demand and able to run beside the others. Without it, the start command is one model."),
    small("check", "Ready check path", "/health"), small("alias", "Also answers to (comma separated)", "e.g. tts-1"), small("vram", "VRAM (GiB)", "0.1 for CPU; per file it is worked out from the size"));
}
function renderLocal() {
  const D = LC.data;
  if (!D) return fill($("#lcList"), h("div", { class: "empty" }, "Loading…"));
  const runners = D.runners.filter((r) => !r.addon), addons = D.runners.filter((r) => r.addon);
  const url = h("input", { type: "text", placeholder: "https://github.com/you/some-server", style: "flex:1", spellcheck: "false" });
  const scanBtn = btn("Clone and scan", async () => {
    if (!url.value.trim()) return;
    scanBtn.disabled = true; scanBtn.textContent = "Cloning…";
    try { const res = await api("POST", "/api/runners/custom", { repo: url.value.trim() }); LC.data = res; LC.open.add(res.runner);
      toast(`Cloned. Scan found ${res.scan.install.length} install and ${res.scan.start.length} start command(s): check them below.`, "ok"); renderLocal(); }
    catch (e) { fail(e); scanBtn.disabled = false; scanBtn.textContent = "Clone and scan"; }
  }, "primary", "search");
  fill($("#lcList"),
    h("p", { class: "hint" }, "Others are the servers for models llama-server cannot run: installed inside Argos, in a container of their own over SSH, or a service that is already running (Where it runs, on each card). You never pick one per model: the model's type does (a speech-to-text file goes to whisper, Kokoro serves its own voices), and a model's row lets you change it. Argos writes the engine's entries itself",
      D.engine_file ? h("span", { title: D.engine_file }, " (runners.generated.yaml in the engine's config folder).") : ". It cannot here: the engine's config folder is not known (ARGOS_SCHEDULE_FILE)."),
    h("p", { class: "hint" }, "Each runner has its own folder in the ", h("span", { title: D.root, class: "mono-sm" }, "runners"),
      " folder (hover for where). Clients call the usual OpenAI paths on this Argos with the model name, or the standard names: whisper-1 for transcription, tts-1 for speech."),
    runners.filter((r) => r.kind !== "custom").map(runnerCard),
    h("h3", { style: "margin:18px 0 6px" }, "Custom"),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Add from a git repository")),
      h("p", { class: "hint" }, "Argos clones it and reads its README, build files and Dockerfile for the install and start commands. Nothing runs until you press Install, and every command is shown first."),
      h("div", { class: "row" }, url, scanBtn)),
    runners.filter((r) => r.kind === "custom").map(runnerCard),
    h("h3", { style: "margin:18px 0 6px" }, "Add-ons"),
    addons.map(runnerCard));
}

async function loadServers() {
  try {
    SV.servers = (await api("GET", "/api/servers")).servers;
    KVC.servers = SV.servers; KVC.at = Date.now(); renderKvWarn();
    $("#navServers").textContent = SV.servers.length > 1 ? SV.servers.length : "";
    renderServers();
  } catch (e) { fail(e); }
}

const svSmall = (text, title) => h("span", { class: "sv-msg", title: title || text }, text);

function svStatusText(s) {
  if (s.id == null) return "";
  if (s.status === "connected") return `Connected · ${num(s.latency_ms, 0)} ms`;
  if (s.status === "no-key") return "Key needed";
  if (s.status === "failed") return `Failed · ${s.last_error || "no answer"}`;
  return "";
}

function svModels(s) {
  const m = (s.engines || {}).models;
  if (!m || s.status !== "connected") return null;
  const ok = m.same && !(m.dirs_missing || []).length;
  const bits = [`${m.found} model file${m.found === 1 ? "" : "s"} in ${m.folders || 0} folder${m.folders === 1 ? "" : "s"}`];
  bits.push(m.argos ? (m.same ? `sees all ${m.argos} that Argos sees` : `missing ${m.argos - m.common} of the ${m.argos} Argos sees`) : "Argos sees none yet");
  const detail = [
    (m.dirs_missing || []).length ? `Folder not found on the server: ${m.dirs_missing.join(", ")}` : "",
    (m.missing_here || []).length ? `Not on the server: ${m.missing_here.join(", ")}` : "",
    (m.differ_in_size || []).length ? `Same name, different size: ${m.differ_in_size.join(", ")}` : "",
    (m.only_here || []).length ? `Only on the server: ${m.only_here.join(", ")}` : ""].filter(Boolean).join("\n");
  return h("div", { class: `sv-models ${ok ? "ok" : "warn"}`, title: detail || "Same model files as Argos" },
    h("span", { class: `dot ${ok ? "on" : "warn"}` }), bits.join(" · "), detail ? h("span", { class: "muted" }, " — hover for the list") : null);
}

function svEngines(s) {
  const e = s.engines || {};
  if (s.id == null || s.status !== "connected") return null;
  const chip = (label, value) => h("span", { class: `pill ${value ? "ok" : ""}`, title: value || "not found on this server" }, `${label} ${value ? "✓" : "—"}`);
  return h("div", { class: "chips sv-engines" }, chip("llama.cpp", e.llama_server), chip("vLLM", e.vllm), chip("SGLang", e.sglang), chip("Docker", e.docker),
    h("span", { class: `pill ${e.gpu && e.gpu !== "none" ? "ok" : ""}` }, `GPU: ${e.gpu || "none"}${(e.gpus || []).length ? ` (${[...new Set(e.gpus)].join(", ")})` : ""}`),
    (e.kv_pairs || []).length ? h("span", { class: "pill ok", title: `KV cache pairs (-ctk / -ctv) with a FlashAttention decode kernel in this build:\n${e.kv_pairs.map((p) => p.replace("-", " / ")).join("\n")}` }, `KV pairs: ${e.kv_pairs.length}`) : null);
}

function serverCard(s, index) {
  const local = s.kind === "local";
  const isNew = s.id == null;
  const color = s.color || svAuto(index);
  const dirs = (s.model_dirs || []).map((d) => d.path);
  if (!dirs.length) dirs.push("/app/models");
  let target = s.download_dir || "";
  const name = h("input", { class: "sv-name", value: s.name || (local ? "Local" : ""), placeholder: "Name", disabled: local, spellcheck: "false" });
  const colorSel = h("select", { class: "sv-color", title: "Server colour" }, SV_COLORS.map(([v, l]) => h("option", { value: v }, v ? l : `Auto · ${SV_COLORS.find((c) => c[0] === svAuto(index))[1]}`)));
  colorSel.value = s.color || "";
  const host = h("input", { class: "sv-host", value: s.host || "", placeholder: "e.g. user@ip", readonly: local, spellcheck: "false" });
  const port = h("input", { class: "sv-port", value: local ? "" : s.port || 22, placeholder: "Port", title: "SSH port (default 22)", readonly: local });
  const envKind = h("select", { class: "sv-env" }, [["none", "None"], ["venv", "venv"], ["conda", "conda"], ["custom", "custom"]].map(([v, l]) => h("option", { value: v }, l)));
  envKind.value = s.env_kind || "none";
  const envValue = h("input", { class: "sv-path", value: s.env_value || "", placeholder: "~/venv or conda-env", spellcheck: "false" });
  const bin = h("input", { class: "sv-bin", value: s.llama_server || "", placeholder: (s.engines || {}).llama_server ? `llama-server: ${s.engines.llama_server}` : "llama-server path (blank = find it)", spellcheck: "false" });
  const read = () => ({
    name: name.value.trim(), host: host.value.trim(), port: Number(port.value) || 22, gpu: s.gpu || "auto", env_kind: envKind.value, env_value: envValue.value.trim(),
    llama_server: bin.value.trim(), model_dirs: dirs.map((path) => ({ path })),
    download_dir: target && dirs.includes(target) ? target : "", color: colorSel.value });
  // Model directories, as Odysseus draws them: a tag per folder; the circled check marks where downloads go
  // (click a tag to move it there), ✖ removes the folder.
  const tags = h("div", { class: "sv-dirs" });
  const newDir = h("input", { class: "sv-dir-input", placeholder: "/path/to/models", spellcheck: "false", "aria-label": "Add a model directory" });
  const addDir = () => { const v = newDir.value.trim().replace(/\/+$/, "") || ""; if (v && !dirs.includes(v)) dirs.push(v); newDir.value = ""; drawDirs(); };
  newDir.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); addDir(); } });
  const drawDirs = () => {
    fill(tags, dirs.map((d, j) => {
      const on = (target || dirs[0]) === d;
      return h("span", { class: `sv-dir${on ? " target" : ""}`, title: on ? "Downloads go here" : "Click to send downloads here", dataset: { dir: d },
        onclick: () => { target = d; drawDirs(); } },
        h("span", { class: `sv-dl${on ? " active" : ""}` }, dlCheck(on)),
        h("span", { class: "sv-dir-path" }, d),
        dirs.length === 1 ? null : h("span", { class: "sv-rm", title: "Remove", onclick: (e) => { e.stopPropagation(); dirs.splice(j, 1); if (target === d) target = ""; drawDirs(); } }, "✖"));
    }));
  };
  const save = async () => {
    try {
      const body = read();
      if (isNew) { await api("POST", "/api/servers", { ...body, kind: "ssh" }); SV.draft = null; }
      else await api("PUT", `/api/servers/${s.id}`, local ? { llama_server: body.llama_server, model_dirs: body.model_dirs, download_dir: body.download_dir, color: body.color, name: undefined } : body);
      toast(`Saved ${body.name || "server"}.`, "ok");
      await loadServers();
    } catch (x) { fail(x); }
  };
  const check = async () => {
    try {
      const r = (await api("POST", `/api/servers/${s.id}/check`)).server;
      toast(r.status === "connected" ? `${r.name}: connected.` : `${r.name}: ${r.last_error || r.status}`, r.status === "connected" ? "ok" : "err");
      await loadServers();
    } catch (x) { fail(x); }
  };
  const toggleKey = () => { SV.keyOpen.has(s.id) ? SV.keyOpen.delete(s.id) : SV.keyOpen.add(s.id); renderServers(); };
  const del = async () => {
    if (isNew) { SV.draft = null; return renderServers(); }
    if (!(await confirmBox(`Remove the server “${s.name}”? Models on it are not touched.`, "Remove"))) return;
    try { await api("DELETE", `/api/servers/${s.id}`); await loadServers(); } catch (x) { fail(x); }
  };
  const makeDefault = async () => { if (isNew || s.is_default) return; try { await api("POST", `/api/servers/${s.id}/default`); await loadServers(); } catch (x) { fail(x); } };
  const ico = (n) => icon(n);
  const small = (label, fn, iconName, cls = "") => h("button", { class: `sv-btn ${cls}`, onclick: fn }, ico(iconName), label);

  const keyPanel = !local && !isNew && SV.keyOpen.has(s.id) ? (() => {
    const cmd = h("textarea", { class: "sv-key-cmd", rows: 3, readonly: true, spellcheck: "false" }, SV.keys[s.id] || (s.has_key ? "Loading…" : "Click Generate key."));
    const copy = h("button", { class: "sv-btn", disabled: !(SV.keys[s.id]), onclick: () => copyText(cmd.value) }, "Copy command");
    const genBtn = h("button", { class: "sv-btn", onclick: async () => {
      const replacing = !!(s.has_key && SV.keys[s.id]);
      if (replacing && !(await confirmBox("Replace this server's key? The old one stops working.", "Replace"))) return;
      try {
        const r = await api("POST", `/api/servers/${s.id}/key`, { force: replacing });
        SV.keys[s.id] = r.command; cmd.value = r.command; copy.disabled = false; genBtn.textContent = "New key";
        if (!s.has_key) loadServers();
      } catch (x) { fail(x); }
    } }, s.has_key ? "New key" : "Generate key");
    if (s.has_key && !SV.keys[s.id]) api("GET", `/api/servers/${s.id}/key`).then((r) => { SV.keys[s.id] = r.command; cmd.value = r.command; copy.disabled = false; }).catch(fail);
    return h("div", { class: "sv-key" },
      h("div", { class: "sv-key-row" }, genBtn, copy, h("span", { class: "muted" }, "Run this command in your terminal once, then click Check.")), cmd);
  })() : null;

  const section = (title, hint, ...kids) => h("div", { class: "sv-section" },
    h("div", { class: "sv-section-title" }, title, hint ? h("span", { class: "muted" }, ` — ${hint}`) : null), ...kids);
  const card = h("div", { class: "sv", style: `--sv-color:${color}` },
    h("div", { class: "sv-head" },
      h("span", { class: `dot ${s.status === "connected" ? "on" : s.status === "failed" ? "bad" : s.status === "no-key" ? "warn" : ""}` }),
      h("span", { class: "sv-title" }, s.name || (isNew ? "New server" : "Local")),
      svSmall(svStatusText(s)),
      h("span", { class: "spacer" }),
      isNew ? null : small("Check", check, "check"),
      !local && !isNew && /host key/i.test(s.last_error || "") ? small("Forget host key", async () => {
        if (!(await confirmBox(`Forget the saved SSH host key of “${s.name}” and save the one it shows now? Do this when you know its container was recreated; a key that changed for no reason can mean something else is answering at that address.`, "Forget and check"))) return;
        try {
          const r = await api("POST", `/api/servers/${s.id}/forget-host-key`);
          toast(r.server.status === "connected" ? `${s.name}: new host key saved, connected.` : `${s.name}: ${r.server.last_error || r.server.status}`, r.server.status === "connected" ? "ok" : "err");
          await loadServers();
        } catch (x) { fail(x); }
      }, "key") : null,
      !local && !isNew ? small("Key", toggleKey, "key", SV.keyOpen.has(s.id) ? "on" : "") : null,
      isNew ? small("Cancel", del, "x") : h("span", { class: `sv-default${s.is_default ? " on" : ""}`, title: s.is_default ? "Default server" : "Make this the default server", onclick: makeDefault },
        s.is_default ? h("span", { class: "sv-tick" }, "✓") : null, "default")),
    section("Connection", local ? "this container" : "SSH: user@host and port", h("div", { class: "sv-row" }, name, colorSel, host, port)),
    section("Environment", "what runs before llama-server, and where it is", h("div", { class: "sv-row" }, envKind, envValue, bin)),
    section("Model directories", "the circled check is where downloads go; click a folder to move it",
      tags, h("div", { class: "sv-row sv-add-row" }, newDir, h("button", { class: "sv-btn", onclick: addDir }, icon("plus"), "Add directory"))),
    isNew ? null : section("Status", null, svEngines(s) || h("span", { class: "muted mono-sm" }, s.status === "connected" ? "" : "Check to see what this server has."), svModels(s)),
    keyPanel,
    h("div", { class: "sv-foot" }, !(local && s.name === "Local") && !isNew ? small("Delete", del, "trash", "danger") : null, small("Save", save, "save")));
  drawDirs();
  return card;
}

/** Odysseus' download-target mark: a circle, with a check inside on the folder downloads go to. */
function dlCheck(on) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  for (const [k, v] of Object.entries({ width: 13, height: 13, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": 2.6,
    "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" })) svg.setAttribute(k, v);
  svg.innerHTML = '<circle cx="12" cy="12" r="9"></circle>' + (on ? '<polyline points="8 12 11 15 16 9"></polyline>' : "");
  return svg;
}

function renderServers() {
  fill($("#svList"), [SV.draft ? serverCard(SV.draft, SV.servers.length) : null, ...SV.servers.map((s, i) => serverCard(s, i))]);
}
document.addEventListener("DOMContentLoaded", () => {
  $("#svAdd").addEventListener("click", () => { SV.draft = blankServer(); renderServers(); });
  $("#svImport").addEventListener("click", async () => {
    try {
      const r = await api("POST", "/api/servers/import/odysseus");
      toast(r.created.length ? `Imported ${r.created.join(", ")}. Open Key on each, then Check.` : "Nothing new to import from Odysseus.", "ok");
      SV.servers = r.servers; renderServers();
    } catch (x) { fail(x); }
  });
});

// ── GPU nodes ────────────────────────────────────────────────
// Other PCs running argos-node lend their GPUs to this Argos. The pool plans with their cards too and runs a model
// on the first machine in its list where it fits; this tab shows each machine's cards and lets you pick the list.
const ND = { data: null, timer: null };

async function loadNodes() {
  try { ND.mode = await api("GET", "/api/cluster/mode"); } catch (e) { ND.mode = null; }
  try { ND.files = Object.fromEntries((await api("GET", "/api/nodes/files")).nodes.map((n) => [n.name, n.files])); } catch (e) { ND.files = {}; }
  try {
    try { ND.names = (await api("GET", "/api/gpu/latest")).names || {}; } catch (e) { ND.names = ND.names || {}; }
    ND.data = await api("GET", "/api/nodes");
    const on = ND.data.nodes.filter((n) => n.online && !n.disabled && !n.taken_offline).length;
    $("#navNodes").textContent = ND.data.nodes.length ? ` ${on}/${ND.data.nodes.length}` : "";
    renderNodes();
  } catch (e) { fail(e); }
  // training nodes: asked apart, so a trainer that is slow to answer never holds up the page
  api("GET", "/api/train").then((r) => { ND.trainers = r.nodes; renderNodes(); }).catch(() => {});
  clearTimeout(ND.timer);
  // keep it live while the tab is open
  if (S.view === "cluster") ND.timer = setTimeout(loadNodes, 5000);
}

const ndShare = (m, c) => (c.models.length ? c.used_gib / c.models.length : 0);

/** Take a PC's node or one GPU offline, or put it back. Offline is stronger than Switch off: a model's own command
 * may not use the GPU either. */
async function ndSetOffline(target, label, offline) {
  let note = "";
  if (offline) {
    const inp = h("input", { type: "text", maxlength: "200", placeholder: "fan is broken" });
    const ok = await new Promise((resolve) => {
      let yes = false;
      modal(`Take ${label} offline`, h("div", { class: "stack" },
        h("p", { style: "margin:0" }, `Argos starts nothing on ${label} until you put it back online. Models running there unload now.`),
        h("p", { class: "hint", style: "margin:0" }, "Requests go to another GPU, or to the next model in their selector, when there is one. A model with nowhere else to run gives an error that says why. Models that run on the CPU keep going."),
        h("label", { class: "field" }, h("span", {}, "Reason (optional, shown in the error)"), inp)), [
        { label: "Cancel", run: (c) => c() },
        { label: "Take offline", cls: "danger", icon: "power", run: (c) => { yes = true; c(); } }], () => resolve(yes));
      inp.focus();
    });
    if (!ok) return;
    note = inp.value.trim();
  }
  try {
    const r = await api("PUT", "/api/nodes/offline", { target, offline, note });
    toast(offline ? `${label} is offline${r.unloaded.length ? `; unloaded ${r.unloaded.join(", ")}` : ""}.${r.blocked.length ? ` ${r.blocked.length} model${r.blocked.length === 1 ? " has" : "s have"} nowhere else to run.` : ""}`
      : `${label} is back online.`, "ok");
    if (!r.saved) toast(r.save_error ? `Not saved, so it ends when Argos restarts: ${r.save_error}` : "This ends when Argos restarts: set pool.nodes.prefsFile to keep it.", "err");
    loadNodes();
  } catch (e) { fail(e); }
}

const ndOfflineBtn = (target, label, off) => btn(off ? "Put back online" : "Take offline", () => ndSetOffline(target, label, !off), off ? "sm primary" : "sm", "power");

/** What is offline now, why, and what that leaves without a GPU. */
function ndOfflineCard(d) {
  const off = Object.entries(d.offline || {}).sort();
  if (!off.length) return null;
  const stuck = d.models.filter((m) => m.blocked).map((m) => m.id);
  const loose = Object.entries(d.unlinked_launchers || {}).sort();
  return h("div", { class: "card", role: "status" },
    h("div", { class: "card-head" }, h("h2", {}, "Taken offline")),
    h("div", { class: "stack" },
      off.map(([t, note]) => h("div", { class: "row", style: "gap:8px;flex-wrap:wrap" }, h("span", { class: "strong" }, ndTarget(t)), h("span", { class: "muted" }, note || "no reason given"),
        h("span", { class: "spacer" }), ndOfflineBtn(t, ndTarget(t), true))),
      stuck.length ? h("p", { class: "hint", style: "margin:0" }, `Nowhere else to run: ${stuck.join(", ")}. Apps asking for these get an error that says why.`) : null,
      loose.length ? h("p", { class: "hint", style: "margin:0" }, "Argos can't tell which PC these remote-llama backends use, so being offline does not stop them: "
        + loose.map(([b, ms]) => `${b} (${ms.length} model${ms.length === 1 ? "" : "s"})`).join(", ") + ". If one uses an offline GPU, add it under pool.nodes.launchers.") : null));
}
const ndTarget = (t) => (/^\d+$/.test(t) || t.includes(":") ? cardFull(t) : t);

function ndMachine(title, sub, cards, extra, more, action) {
  return h("div", { class: "card" },
    h("div", { class: "sv-head" }, h("span", { class: "sv-title" }, title), sub, h("span", { class: "spacer" }), extra),
    more,
    cards.length ? cardBars(cards, ndShare, {}, null, false, action) : h("p", { class: "hint" }, "No GPU cards reported."));
}

const upFor = (s) => (s >= 86400 ? `${Math.floor(s / 86400)} d` : s >= 3600 ? `${Math.floor(s / 3600)} h` : `${Math.floor(s / 60)} min`);

/** What a node reports about itself beyond its VRAM: CPU, memory, disk, each card's heat and power, its model files. */
function ndDetails(n) {
  const sys = n.system, chips = [];
  if (sys) {
    if (sys.cores) chips.push(h("span", { class: "chip", title: "CPU use since the last heartbeat, and the 1-minute load" }, `CPU ${num(sys.cpu_percent, 0)}% of ${sys.cores} cores · load ${num(sys.load1, 1)}`));
    if (sys.ram_total_gib) chips.push(h("span", { class: `chip${sys.ram_used_gib / sys.ram_total_gib > 0.9 ? " warn" : ""}` }, `RAM ${num(sys.ram_used_gib, 1)} of ${num(sys.ram_total_gib, 0)} GiB`));
    if (sys.disk_total_gib) chips.push(h("span", { class: `chip${sys.disk_free_gib / sys.disk_total_gib < 0.1 ? " warn" : ""}`, title: "the disk of its models folder" }, `disk ${num(sys.disk_free_gib, 0)} GiB free of ${num(sys.disk_total_gib, 0)}`));
    if (sys.uptime_s) chips.push(h("span", { class: "chip" }, `up ${upFor(sys.uptime_s)}`));
  }
  if (n.rpc) chips.push(h("span", { class: "chip ok", title: "ggml-rpc-server found: this PC can hold layers of a model split across PCs" }, "lends GPUs over RPC"));
  for (const g of n.gpus || []) {
    const bits = [g.temp_c ? `${num(g.temp_c, 0)}°C` : null, g.power_w ? `${num(g.power_w, 0)} W` : null, g.busy_pct != null && (g.temp_c || g.power_w) ? `${num(g.busy_pct || 0, 0)}% busy` : null].filter(Boolean);
    if (bits.length) chips.push(h("span", { class: `chip${g.temp_c >= 90 ? " warn" : ""}`, title: g.name || "" }, `${cardShort(`${n.name}:${g.id}`)}: ${bits.join(" · ")}`));
  }
  const files = (ND.files || {})[n.name] || [];
  const total = files.reduce((a, f) => a + (f.bytes || 0), 0);
  const list = files.length ? h("details", { class: "nd-files" }, h("summary", {}, `${files.length} model file${files.length === 1 ? "" : "s"} · ${size(total)}`),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" }, h("tbody", {}, files.map((f) => h("tr", {}, h("td", { class: "mono-sm" }, f.path), h("td", { class: "num" }, size(f.bytes)))))))) : null;
  if (!chips.length && !list) return n.online && !sys ? h("p", { class: "hint" }, "This argos-node is older: update it to see its CPU, memory, disk and GPU heat here.") : null;
  return h("div", { class: "stack", style: "gap:8px;margin:6px 0 10px" }, chips.length ? h("div", { class: "chips" }, chips) : null, list);
}

/** The choices for one model: follow the config, or a list of machines in order. */
/** What a profile with no pick of its own follows: the default set on this page, else the config. */
const ndDefault = (m) => {
  const def = (ND.data && ND.data.default_pick) || [];
  return def.length ? `Nodes default (${def.map(machineName).join(" → ")})` : `Follow config (${(m.configured || ["local"]).map(machineName).join(" → ")})`;
};

function ndChoices(m, names) {
  const opts = [{ v: "", l: ndDefault(m) }];
  if (names.length) opts.push({ v: "auto", l: "Any PC: Argos picks the best one" });
  opts.push({ v: "local", l: "This machine only" });
  for (const n of names) {
    opts.push({ v: `${n},local`, l: `${n} first, else this machine` });
    opts.push({ v: `local,${n}`, l: `This machine first, else ${n}` });
    opts.push({ v: n, l: `Only ${n}` });
  }
  if (names.length > 1) opts.push({ v: "local,*", l: "This machine first, then any node" });
  const withFile = names.filter((n) => (m.file_on || []).includes(n));
  if (withFile.length) opts.push({ v: `spread:local,${withFile.join(",")}`, l: `All at once: this machine and ${withFile.join(" and ")}` });
  const rpc = ((ND.data && ND.data.nodes) || []).filter((n) => n.online && !n.disabled && !n.taken_offline && n.rpc).map((n) => n.name);
  if (m.file && rpc.length) {
    for (const n of rpc) opts.push({ v: `split:local,${n}`, l: `Split across PCs: this machine + ${n}` });
    if (rpc.length > 1) opts.push({ v: `split:local,${rpc.join(",")}`, l: `Split across PCs: this machine + ${rpc.join(" + ")}` });
  }
  return opts;
}

function ndModelRow(m, names) {
  const cur = runPrefix(m) + (m.pick || []).join(",");
  const sel = h("select", { "aria-label": `Where ${m.id} runs` });
  const opts = ndChoices(m, names);
  if (cur && !opts.some((o) => o.v === cur)) opts.push({ v: cur, l: runLabel({ ...m, pick: m.pick || [] }) });
  opts.forEach((o) => sel.append(h("option", { value: o.v }, o.l)));
  sel.value = cur;
  sel.addEventListener("change", async () => {
    try {
      const spread = sel.value.startsWith("spread:"), split = sel.value.startsWith("split:"), v = sel.value.replace(/^(spread|split):/, "");
      const r = await api("PUT", `/api/nodes/models/${encodeURIComponent(m.id)}`, { machines: v ? v.split(",") : [], spread, split });
      toast(`${m.id}: ${r.pick && r.pick.length ? r.pick.map(machineName).join(spread ? " and " : split ? " + " : " → ") + (spread ? " at once" : split ? ", split across them" : "") : "follows the default"}. ${r.note}.`, "ok");
      loadNodes();
    } catch (e) { fail(e); }
  });
  const where = m.machine ? h("span", { class: "pill ok", title: m.split ? "one copy, its layers on each of these PCs (RPC)" : "" }, m.machine.split(" + ").map(machineName).join(" + "))
    : m.blocked ? h("span", { class: "pill bad", title: m.blocked }, "nowhere to run") : h("span", { class: "muted" }, m.state);
  const files = m.split ? h("span", { class: "muted", title: "the other PCs get the weights over the network" }, "here (sent over RPC)") : m.file ? (m.file_on.length ? m.file_on.join(", ") : h("span", { class: "muted", title: m.file }, "no node has the file")) : h("span", { class: "muted" }, "no -m file");
  // a saved profile is its own Argos model, <model>--<profile>: show the profile's name over its model
  const [base, label] = m.id.includes("--") ? [m.id.slice(0, m.id.indexOf("--")), m.id.slice(m.id.indexOf("--") + 2)] : [m.id, ""];
  const name = label ? h("td", { title: m.id }, h("span", { class: "strong" }, label), h("div", { class: "muted mono-sm" }, base))
    : h("td", { title: m.id }, base, h("div", { class: "muted mono-sm" }, "the model's own command"));
  return h("tr", {}, name, h("td", {}, m.size_gib ? gib(m.size_gib) : DASH), h("td", {}, files), h("td", {}, sel), h("td", {}, where), h("td", {}, ndSpeeds(m)));
}

/** The profile's measured writing speed on each PC it answered on: what "Any PC" goes by. */
function ndSpeeds(m) {
  const sp = Object.entries(m.speeds || {}).sort((a, b) => b[1] - a[1]);
  if (!sp.length) return h("span", { class: "muted", title: "Learned from real answers of 16 tokens or more" }, "not measured yet");
  return h("span", { class: "row", style: "gap:4px;flex-wrap:wrap" }, sp.map(([pc, v], i) =>
    h("span", { class: `chip${i === 0 && sp.length > 1 ? " ok" : ""}`, title: "tokens a second, a running average of its answers there" }, `${machineName(pc)} ${num(v, 1)} t/s`)));
}

/** Where profiles with no pick of their own run: this machine (the config), or Any PC for the whole cluster. */
function ndDefaultCard(d, names) {
  const sel = h("select", { id: "ndDefault", "aria-label": "Where profiles with no pick run" });
  const opts = [{ v: "", l: `Follow config (${(d.config_default && d.config_default.length ? d.config_default : ["local"]).map(machineName).join(" → ")})` },
    { v: "auto", l: "Any PC: Argos picks the best one" }, { v: "local", l: "This machine only" }];
  if (names.length) opts.push({ v: "local,*", l: "This machine first, then any node" });
  const cur = (d.default_pick || []).join(",");
  if (cur && !opts.some((o) => o.v === cur)) opts.push({ v: cur, l: d.default_pick.map(machineName).join(" → ") });
  opts.forEach((o) => sel.append(h("option", { value: o.v }, o.l)));
  sel.value = cur;
  sel.addEventListener("change", async () => {
    try {
      const r = await api("PUT", "/api/nodes/default", { machines: sel.value ? sel.value.split(",") : [] });
      toast(`Profiles with no pick run on ${r.default_pick.length ? r.default_pick.map(machineName).join(" → ") : "what the config says"}. It applies on their next load.`, "ok");
      loadNodes();
    } catch (e) { fail(e); }
  });
  // a rank per PC: Any PC tries the highest rank that has room first
  const prio = d.priority || {};
  const levels = [[2, "First"], [1, "High"], [0, "Neutral"], [-1, "Low"], [-2, "Last"]];
  const prioRow = h("div", { class: "row", style: "gap:12px;flex-wrap:wrap;margin-top:8px" },
    ["local", ...names].map((pc) => {
      const ps = h("select", { "aria-label": `Any PC priority for ${machineName(pc)}` });
      levels.forEach(([v, l]) => ps.append(h("option", { value: String(v) }, l)));
      ps.value = String(Math.max(-2, Math.min(2, prio[pc] || 0)));
      ps.addEventListener("change", async () => {
        const next = { ...prio, [pc]: Number(ps.value) };
        try {
          await api("PUT", "/api/nodes/priority", { priority: next });
          toast(`${machineName(pc)}: ${levels.find(([v]) => String(v) === ps.value)[1]} for Any PC. It applies on the next load.`, "ok");
          loadNodes();
        } catch (e) { fail(e); }
      });
      return h("label", { class: "row", style: "gap:6px" }, h("span", {}, machineName(pc)), ps);
    }));
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Default for profiles"), h("span", { class: "spacer" }), h("label", { class: "row", style: "gap:8px" }, h("span", {}, "Profiles with no pick run on"), sel)),
    h("p", { class: "hint" }, "Any PC: each time a profile loads, Argos looks at every PC with its file and room for it, and picks the one where it writes "
      + "fastest (measured from its real answers), sharing that speed with the requests already running there. Speeds within 10% count as a tie: "
      + "then the PC running fewer models wins, then the one with the most free VRAM. A PC it never ran on counts as average, so it gets tried. "
      + "A loaded model stays where it is until it unloads."),
    h("p", { class: "hint", style: "margin-bottom:0" }, "Priority: Any PC tries the highest-ranked PCs that have room first; speed, load and free VRAM only choose between PCs of the same rank. All neutral by default."),
    prioRow);
}

/** How the other PCs are used: one pool (argos-node, Argos picks the PC) or peers (each PC its own Argos, picked by
 * name as <pc>/<model>). One is on at a time: they would compete for the same GPUs. */
function clusterModeCard() {
  const m = ND.mode;
  if (!m) return null;
  const pick = async (mode) => {
    if (mode === m.mode) return;
    const why = mode === "peers"
      ? "Switch to picking the PC by name? The GPU nodes are switched off (their models unload), and each peer PC's models are listed as <pc>/<model>."
      : "Switch to one pool? Argos picks the PC for each profile again: the GPU nodes switched off for peers come back on, and the peers' models leave the list.";
    if (!(await confirmBox(why, "Switch"))) return;
    try {
      const r = await api("PUT", "/api/cluster/mode", { mode });
      toast(`${mode === "peers" ? "Peers: pick the PC by name" : "One pool: Argos picks the PC"}${r.nodes.length ? `. Switched ${mode === "peers" ? "off" : "on"}: ${r.nodes.join(", ")}` : ""}.`, r.problems.length ? "err" : "ok");
      if (r.problems.length) toast(r.problems.join("; "), "err");
      loadNodes();
    } catch (e) { fail(e); }
  };
  const opt = (v, title, sub) => h("button", { type: "button", class: m.mode === v ? "on" : "", "aria-pressed": String(m.mode === v), onclick: () => pick(v) },
    h("b", {}, title), h("div", { class: "muted mono-sm" }, sub));
  const peers = m.mode === "peers" ? h("div", { class: "stack", style: "margin-top:12px" },
    m.peers.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, ["PC", "Its Argos", "Models", ""].map((t) => h("th", {}, t)))),
      h("tbody", {}, m.peers.map((p) => h("tr", {}, h("td", {}, h("span", { class: "strong" }, p.name)), h("td", { class: "mono-sm" }, p.url),
        h("td", {}, p.model_count == null ? h("span", { class: "muted" }, "reading…") : `${p.model_count} as ${p.name}/…`),
        h("td", { class: "actions" }, iconBtn("trash", `Remove ${p.name}`, async () => {
          if (!(await confirmBox(`Remove ${p.name}? Its models leave the list; apps calling ${p.name}/… get an error.`, "Remove"))) return;
          try { await api("DELETE", `/api/providers/${encodeURIComponent(p.name)}`); loadNodes(); } catch (e) { fail(e); }
        }, "ghost"))))))) : h("p", { class: "hint" }, "No peer PCs yet. Add each PC that runs its own Argos."),
    btn("Add a PC", addPeerBox, "sm primary", "plus")) : null;
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "How the other PCs are used")),
    h("div", { class: "seg cluster-mode", role: "group", "aria-label": "Nodes mode" },
      opt("pool", "One pool: Argos picks the PC", "Other PCs run argos-node. Profiles go to a PC with the file and room; apps see one name."),
      opt("peers", "Peers: pick the PC by name", "Other PCs run their own Argos. Their models show here as pc2/model; apps pick the PC.")),
    peers);
}

function addPeerBox() {
  const name = h("input", { type: "text", placeholder: "codebox", spellcheck: "false" });
  const url = h("input", { type: "text", placeholder: "http://192.168.1.20:8080/v1", spellcheck: "false" });
  const key = h("input", { type: "password", placeholder: "its API key, if it has keys on", autocomplete: "off" });
  modal("Add a PC by name", h("div", { class: "stack" },
    h("p", { class: "hint", style: "margin:0" }, "A PC that runs its own Argos. Every model it lists shows here as <name>/<model>, and requests for those go to it."),
    h("label", { class: "field" }, h("span", {}, "Name (starts its models' names)"), name),
    h("label", { class: "field" }, h("span", {}, "Its Argos, ending in /v1"), url),
    h("label", { class: "field" }, h("span", {}, "API key"), key)), [
    { label: "Cancel", run: (c) => c() },
    { label: "Add", cls: "primary", icon: "plus", run: async (c) => {
      try {
        await api("POST", "/api/providers", { name: name.value.trim(), url: url.value.trim(), api_key: key.value, peer: true, all_models: true, label: "peer PC" });
        c(); toast(`${name.value.trim()} added. Its models show up within a minute.`, "ok"); setTimeout(loadNodes, 1500);
      } catch (e) { fail(e); }
    } }]);
}

/** The training nodes of Models -> Train, listed with the other nodes. Added and picked there, not here. */
function ndTrainCard(nodes) {
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Training nodes"), h("span", { class: "spacer" }),
      h("p", { class: "hint" }, "They make LoRAs. Add one and start a run in Models → Train.")),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" }, h("thead", {}, h("tr", {}, ["Node", "State", "Trains with", "PC", "Address"].map((t) => h("th", {}, t)))),
      h("tbody", {}, nodes.map((n) => h("tr", {}, h("td", {}, n.name),
        h("td", {}, h("span", { class: `pill ${!n.up ? "bad" : n.busy ? "warn" : "ok"}` }, !n.up ? "not answering" : n.busy ? "training" : "ready")),
        h("td", {}, n.engine === "unsloth" ? "Unsloth" : n.engine ? "PEFT" : "–"),
        h("td", {}, n.remote ? "another PC" : "this PC"),
        h("td", {}, n.url)))))));
}

function renderNodes() {
  const d = ND.data;
  if (!d) return;
  const out = [clusterModeCard(), ndOfflineCard(d)];
  if (!d.enabled) {
    out.push(h("div", { class: "card" }, h("h2", {}, "Nodes are off"),
      h("p", { class: "hint" }, "Set ARGOS_NODE_TOKEN in Argos's .env (any long random string) and restart Argos. "
        + "Then run argos-node on the other PC with the same token, ARGOS_URL pointing here and ARGOS_NODE_ADVERTISE set to that PC's address. "
        + "The guide is in Help → GPU nodes (docs/kb/guides/routing/gpu-nodes.md).")));
  }
  if (!d.placement) out.push(h("p", { class: "hint" }, "The pool does not place models on cards (no pool router, or placement: off), so nodes are not used."));
  // one PC per heading: a node names its PC (ARGOS_NODE_PC); this PC's own nodes (the P4's CUDA node) come right
  // after it, then the other PCs, each PC's nodes together, so "codebox" and "codebox-t400" read as one PC
  const thisName = (ND.names && ND.names["@this"]) || "";
  const pcOf = (n) => (n.host && !/^[0-9a-f]{12}$/.test(n.host) ? n.host : n.name);
  const onThis = (n) => thisName && pcOf(n).toLowerCase() === thisName.toLowerCase();
  const gpuLabel = (n, g) => PLACES.short[`${n.name}:${g.id}`] || (ND.names && ND.names[`${n.name}:${g.id}`]) || shortGpu(g.name) || `GPU ${g.id}`;
  out.push(ndMachine(`${thisName || "This PC"} · ${(d.local || []).length} GPU${(d.local || []).length === 1 ? "" : "s"}`, h("span", { class: "pill ok" }, "main: runs Argos"), d.local, null, null,
    d.placement ? (c) => ndOfflineBtn(c.id, ndTarget(c.id), !!c.offline) : null));
  const sorted = [...d.nodes].sort((a, b) => (onThis(b) - onThis(a)) || pcOf(a).localeCompare(pcOf(b)) || a.name.localeCompare(b.name));
  for (const n of sorted) {
    const sub = [h("span", { class: `pill ${n.online ? "ok" : "bad"}` }, n.online ? (n.taken_offline ? "connected" : "online") : `not connected · last seen ${ago(Date.parse(n.last_seen) / 1000)}`),
      svSmall(`${n.url}${n.backend ? ` · ${n.backend}` : ""}${n.version ? ` · argos-node ${n.version}` : ""}`),
      n.problem ? h("span", { class: "pill bad", title: n.problem }, n.problem) : null];
    const forget = btn("Forget", async () => { try { await api("DELETE", `/api/nodes/${encodeURIComponent(n.name)}`); loadNodes(); } catch (e) { fail(e); } }, "sm");
    const sw = btn(n.disabled ? "Switch on" : "Switch off", async () => {
      if (!n.disabled && !(await confirmBox(`Stop using ${n.name}? Models running there unload, and their next request runs on this machine (or another node in their list).`, "Switch off"))) return;
      try {
        const r = await api("PUT", `/api/nodes/${encodeURIComponent(n.name)}`, { enabled: !!n.disabled });
        toast(r.enabled ? `${n.name} is in use again.` : `${n.name} is switched off${r.unloaded && r.unloaded.length ? `; unloaded ${r.unloaded.join(", ")}` : ""}${r.saved ? "" : " until Argos restarts (set pool.nodes.prefsFile to keep it)"}.`, "ok");
        loadNodes();
      } catch (e) { fail(e); }
    }, n.disabled ? "sm primary" : "sm danger", "power");
    if (n.disabled) sub.unshift(h("span", { class: "pill bad" }, "switched off"));
    if (n.taken_offline) sub.unshift(h("span", { class: "pill bad" }, "taken offline"));
    const nodeOff = Object.hasOwn(d.offline || {}, n.name);
    // one GPU: the node's own button is enough. A whole node offline: its cards have no switch of their own.
    const perCard = (n.gpus || []).length > 1 && !nodeOff ? (c) => ndOfflineBtn(c.id, ndTarget(c.id), !!c.offline) : null;
    const cards = n.cards.length ? n.cards : n.gpus.map((g) => ({ id: `${n.name}:${g.id}`, cap_gib: g.total_gib, used_gib: 0, other_gib: g.used_gib, models: [] }));
    const title = `${pcOf(n)} · ${(n.gpus || []).map((g) => gpuLabel(n, g)).join(" + ") || n.name}`;
    sub.unshift(h("span", { class: "muted", title: "the argos-node agent that lends this GPU; picks on this page use its name" }, `node ${n.name}${onThis(n) ? " (on this PC)" : ""}`));
    out.push(ndMachine(title, sub, cards, h("span", { class: "row", style: "gap:6px" }, ndOfflineBtn(n.name, n.name, nodeOff), sw, n.online ? null : forget), ndDetails(n), perCard));
  }
  if (!d.nodes.length && d.enabled) out.push(h("p", { class: "hint" }, "No node has connected yet. Start argos-node on the other PC; it shows up here within 5 seconds."));
  const names = d.nodes.filter((n) => n.online && !n.disabled && !n.taken_offline).map((n) => n.name);
  if (d.enabled) out.push(ndDefaultCard(d, names));
  if ((ND.trainers || []).length) out.push(ndTrainCard(ND.trainers));
  out.push(h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Where each profile runs"), h("span", { class: "spacer" }),
      h("p", { class: "hint" }, `Profiles work on any PC with the model file. Each goes to the first PC in its list with room (Any PC: the best one with room). Split across PCs runs one copy over several PCs' GPUs through llama.cpp RPC; the file only has to be here. A change applies on its next load${d.picks_save ? "" : " and lasts until Argos restarts (set pool.nodes.prefsFile to keep it)"}.`)),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" }, h("thead", {}, h("tr", {}, ["Profile", "VRAM", "File on", "May run on", "Now", "Speed"].map((t) => h("th", {}, t)))),
      h("tbody", {}, d.models.map((m) => ndModelRow(m, names)))))));
  fill($("#ndList"), out);
}

// ── Serving switch and Callers ───────────────────────────────
// The sidebar switch stops Argos answering model requests without stopping the container: until it is switched back
// on, apps' requests are held in line or get a clear refusal (503 argos_paused). The Callers page lists every machine that asked for a
// model, with endpoint and per-machine switches (callers.py).
const CL = { state: null, data: null, busy: false };

function renderServing() {
  const st = CL.state;
  if (!st) return;
  const on = st.serving.on;
  const t = $("#serveToggle");
  t.setAttribute("aria-checked", on ? "true" : "false");
  $("#serveBox").classList.toggle("off", !on);
  $("#serveLabel").textContent = on ? "Serving models" : "Serving is OFF";
  const offEps = st.endpoints.filter((e) => !e.on).length;
  $("#serveSub").textContent = on
    ? (offEps ? `${offEps} endpoint${offEps > 1 ? "s" : ""} off` : st.blocked.length ? `${st.blocked.length} machine${st.blocked.length > 1 ? "s" : ""} blocked` : "apps get answers")
    : `${st.serving.mode === "hold" ? `holding ${st.held || 0} request${st.held === 1 ? "" : "s"}` : "requests refused"} · ${ago(st.serving.since)}`;
  if (S.view === "callers") renderCallerBanner();
}

async function loadServing() {
  try { CL.state = await api("GET", "/api/serving"); renderServing(); } catch (e) { /* the switch shows its last state */ }
}

async function setServing(on) {
  if (CL.busy) return;
  let unload = false, mode, hold_minutes;
  if (!on) {
    const box = h("input", { type: "checkbox", id: "serveUnload" });
    const yes = await new Promise((resolve) => {
      let ok = false;
      const sv = CL.state?.serving || {};
      const pick = (value, label, help) => {
        const radio = h("input", { type: "radio", name: "serveMode", value });
        radio.checked = value === (sv.mode_set ? sv.mode : "hold");
        return h("label", { class: "row", style: "gap:8px;margin:0 0 8px" }, radio, h("span", {}, h("b", {}, label), h("span", { class: "muted" }, ` ${help}`)));
      };
      const minutes = h("input", { type: "number", min: "1", max: "720", value: sv.hold_minutes || 30, style: "width:6em" });
      const modes = h("fieldset", { style: "border:0;padding:0;margin:0 0 10px" }, h("legend", { class: "sr-only" }, "What requests get while serving is off"),
        pick("hold", "Hold them.", "Each request waits in line and is answered when you switch serving on."),
        pick("refuse", "Turn them away.", "Each request gets a clear refusal (503, argos_paused) at once."),
        h("label", { class: "row", style: "gap:8px" }, "Hold each request for at most", minutes, "minutes"));
      modal("Switch off model serving?", h("div", {},
        h("p", { style: "margin:0 0 10px" }, "No model request on Argos's port reaches a model until you switch it back on. "
          + "Requests already running finish. This page, the API and GPU nodes keep working."),
        modes,
        h("label", { class: "row", style: "gap:8px" }, box, "Also unload the loaded models (frees the GPUs; the next request after switching on loads them again)")), [
        { label: "Cancel", run: (close) => close() },
        { label: "Switch off", cls: "danger", icon: "power", run: (close) => {
          ok = true; unload = box.checked;
          mode = modes.querySelector("input[name=serveMode]:checked").value;
          hold_minutes = Math.min(720, Math.max(1, Math.round(Number(minutes.value) || 30)));
          close();
        } },
      ], () => resolve(ok));
    });
    if (!yes) return;
  }
  CL.busy = true;
  $("#serveToggle").disabled = true;
  try {
    const r = await api("PUT", "/api/serving", { on, unload, mode, hold_minutes }, 150000);
    CL.state = r;
    renderServing();
    if (r.unload_problem) toast(`Serving is off, but unloading failed: ${r.unload_problem}`, "err");
    else toast(on ? "Serving models again." : `Model serving is off${unload ? " and models are unloaded" : ""}. Requests are ${mode === "hold" ? "held" : "refused"}.`, on ? "ok" : "");
    if (S.view === "callers") loadCallers();
  } catch (e) { fail(e); }
  CL.busy = false;
  $("#serveToggle").disabled = false;
}

function renderCallerBanner() {
  const st = CL.state;
  fill($("#clBanner"), st && !st.serving.on
    ? h("div", { class: "card cl-banner", role: "status" }, h("div", { class: "card-head" },
      h("span", { class: "pill bad" }, "serving off"),
      h("span", {}, `Model requests have been ${st.serving.mode === "hold" ? "held" : "refused"} since ${new Date(st.serving.since * 1000).toLocaleString()}.`),
      h("span", { class: "spacer" }), btn("Switch serving on", () => setServing(true), "primary sm", "power")))
    : null);
}

async function loadCallers() {
  try {
    const days = $("#clDays").value || 7;
    CL.data = await api("GET", `/api/callers?days=${encodeURIComponent(days)}&limit=300`);
    CL.state = { serving: CL.data.serving, endpoints: CL.data.endpoints, blocked: CL.data.blocked, held: CL.data.held };
    renderServing();
    $("#navCallers").textContent = CL.data.machines.length ? String(CL.data.machines.length) : "";
    renderCallers();
  } catch (e) { fail(e); }
}

const clWhy = { argos_paused: "serving off", gave_up: "gave up waiting", endpoint_off: "endpoint off", caller_blocked: "machine blocked", bad_key: "wrong key" };
function clWho(addr, name, host) {
  return h("span", {}, name ? h("b", {}, name) : null, name ? " " : null, h("span", { class: name ? "muted" : "" }, addr),
    host && host !== name ? h("span", { class: "muted" }, ` · ${host}`) : null);
}
function clStatus(r) {
  if (r.outcome) return h("span", { class: "pill bad", title: `refused: ${r.outcome}` }, clWhy[r.outcome] || r.outcome);
  return h("span", { class: `pill ${r.status < 400 ? "ok" : "warn"}` }, String(r.status));
}

function clMachineRow(m) {
  const name = h("input", { type: "text", value: m.name, placeholder: "Name this machine", "aria-label": `Name for ${m.addr}`, style: "width:14em" });
  name.addEventListener("change", async () => {
    try { await api("PUT", `/api/callers/${encodeURIComponent(m.addr)}`, { name: name.value }); toast("Saved.", "ok"); loadCallers(); } catch (e) { fail(e); }
  });
  const block = btn(m.blocked ? "Unblock" : "Block", async () => {
    if (!m.blocked && !(await confirmBox(`Refuse every model request from ${m.name || m.addr}? Other machines keep working.`, "Block"))) return;
    try { await api("PUT", `/api/callers/${encodeURIComponent(m.addr)}`, { blocked: !m.blocked }); loadCallers(); } catch (e) { fail(e); }
  }, m.blocked ? "sm primary" : "sm danger");
  const models = m.models.slice(0, 4).map((x) => `${mname(x.model)} (${x.requests})`).join(", ") + (m.models.length > 4 ? ` +${m.models.length - 4}` : "");
  const show = btn("Requests", () => { CL.addr = m.addr; $(".tabs[data-tabs=callers] button[data-pane=requests]").click(); }, "sm ghost");
  return h("tr", {},
    h("td", {}, h("div", {}, m.addr, m.host ? h("span", { class: "muted" }, ` · ${m.host}`) : null), m.blocked ? h("span", { class: "pill bad" }, "blocked") : null),
    h("td", {}, name),
    h("td", {}, models || DASH),
    h("td", {}, [...m.keys.map((k) => `key ${k}`), ...m.apps].join(", ") || DASH),
    h("td", { class: "num" }, num(m.requests, 0), m.refused ? h("span", { class: "muted" }, ` (${num(m.refused, 0)} refused)`) : null),
    h("td", { title: m.last_ts ? new Date(m.last_ts * 1000).toLocaleString() : "" }, ago(m.last_ts)),
    h("td", {}, h("div", { class: "row", style: "gap:6px" }, show, block)));
}

function renderCallers() {
  const d = CL.data;
  if (!d) return;
  renderCallerBanner();
  fill($("#clMachines"), h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Machines"), h("span", { class: "spacer" }),
      h("p", { class: "hint" }, "Grouped by the address the request came from. Apps behind one proxy share its address; their key and app name tell them apart.")),
    d.machines.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, ["Address", "Name", "Models", "Keys and apps", "Requests", "Last", ""].map((t) => h("th", {}, t)))),
      h("tbody", {}, d.machines.map(clMachineRow))))
      : h("p", { class: "hint" }, "No machine has asked for a model in this time.")));

  const rows = CL.addr ? d.requests.filter((r) => r.addr === CL.addr) : d.requests;
  const filterNote = CL.addr ? h("span", { class: "row", style: "gap:6px" }, h("span", { class: "pill accent" }, CL.addr),
    btn("Show all", () => { CL.addr = ""; renderCallers(); }, "sm ghost")) : null;
  fill($("#clRequests"), h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Newest requests"), filterNote, h("span", { class: "spacer" }),
      h("p", { class: "hint" }, `The newest ${num(d.keep, 0)} are kept. A refused request never reached a model.`)),
    rows.length ? h("div", { class: "table-wrap capped" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, ["When", "Machine", "Model", "Endpoint", "Key / app", "Result"].map((t) => h("th", {}, t)))),
      h("tbody", {}, rows.map((r) => h("tr", {},
        h("td", { title: new Date(r.ts * 1000).toLocaleString() }, ago(r.ts)),
        h("td", {}, clWho(r.addr, r.name, "")),
        h("td", { title: r.model || "" }, r.model ? mname(r.model) : DASH),
        h("td", { title: r.agent || "" }, `${r.method} ${r.path}`),
        h("td", {}, [r.key_name && `key ${r.key_name}`, r.app].filter(Boolean).join(" · ") || DASH),
        h("td", {}, clStatus(r)))))))
      : h("p", { class: "hint" }, "No requests logged yet.")));

  fill($("#clEndpoints"), h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Endpoints"), h("span", { class: "spacer" }),
      h("p", { class: "hint" }, "Off, requests to that endpoint get 503 endpoint_off and never reach a model. The sidebar switch stops all of them at once.")),
    h("div", { class: "table-wrap" }, h("table", { class: "dense" }, h("tbody", {}, d.endpoints.map((e) => {
      const sw = h("button", { class: "switch sm", role: "switch", "aria-checked": e.on ? "true" : "false", "aria-label": `${e.label}: ${e.on ? "on" : "off"}` }, h("span", { class: "knob" }));
      sw.addEventListener("click", async () => {
        sw.disabled = true;
        try { CL.state = await api("PUT", `/api/serving/endpoints/${encodeURIComponent(e.id)}`, { on: !e.on }); loadCallers(); } catch (err) { fail(err); sw.disabled = false; }
      });
      return h("tr", {}, h("td", {}, sw), h("td", {}, e.label), h("td", {}, h("span", { class: `pill ${e.on ? "ok" : "bad"}` }, e.on ? "on" : "off")));
    }))))));
}

function initCallers() {
  $("#serveToggle").addEventListener("click", () => setServing(!(CL.state ? CL.state.serving.on : true)));
  $("#clRefresh").onclick = loadCallers;
  $("#clDays").addEventListener("change", loadCallers);
  loadServing();
  setInterval(() => { if (!document.hidden) { if (S.view === "callers") loadCallers(); else loadServing(); } }, 10000);
}

// ── Inventory ────────────────────────────────────────────────
// Long-term history. New quants, cache types, flags and models are recorded as "new" and shown under New & unknown.
const IV = { pane: "models", data: null, sessions: [], traits: [], showAll: false, suggestions: null, assistNote: "", busy: false,
  filter: "", days: 30, model: "", sortM: { key: null, asc: false }, sortS: { key: null, asc: false },
  selected: null, page: null, pageDays: 7, byFamily: true, g: openGroups("argos.inventory.open") };

function dur(sec) {
  if (sec == null) return DASH;
  const s = Math.max(0, Math.round(sec));
  if (s < 90) return `${s}s`;
  if (s < 5400) return `${Math.round(s / 60)}m`;
  if (s < 86400 * 2) return `${num(s / 3600, 1)} h`;
  return `${num(s / 86400, 1)} d`;
}
const chips = (xs) => (xs && xs.length ? h("div", { class: "chips" }, xs.map((x) => h("span", { class: "chip" }, x))) : DASH);

let inventoryLoading = false;  // a slow server must not get another request piled on the last one
async function loadInventory() {
  if (inventoryLoading) return;
  inventoryLoading = true;
  try {
    IV.data = await api("GET", "/api/inventory");
    fill($("#navInventory"), IV.data.pending ? h("span", { class: "pill warn", title: "new settings waiting for review" }, String(IV.data.pending)) : null);
    fill($("#ivPending"), IV.data.pending ? h("span", { class: "pill warn", style: "margin-left:6px" }, String(IV.data.pending)) : null);
    const last = IV.data.last_refresh && IV.data.last_refresh.at;
    $("#ivRefreshed").textContent = last ? `scanned ${ago(last)}` : "not scanned yet";
    renderInvPane();
  } catch (e) { fail(e); } finally { inventoryLoading = false; }
}
function invPane() { return $(".tabs[data-tabs=inventory] button.on")?.dataset.pane || "models"; }
function renderInvPane() {
  const p = invPane();
  if (p === "models") renderInvModels();
  else if (p === "host") renderInvHost();
  else if (p === "sessions") loadInvSessions();
  else if (p === "compare") loadCompare();
  else loadInvReview();
}
async function refreshInventory() {
  const b = $("#ivRefresh");
  b.disabled = true;
  try {
    const r = (await api("POST", "/api/inventory/refresh")).result;
    const bits = [];
    if (r.models_new.length) bits.push(`${r.models_new.length} new model${r.models_new.length > 1 ? "s" : ""}`);
    if (r.models_gone.length) bits.push(`${r.models_gone.length} gone`);
    if (r.traits_new.length) bits.push(`${r.traits_new.length} new setting${r.traits_new.length > 1 ? "s" : ""} to review`);
    if (r.host_changed) bits.push("host facts changed");
    toast(bits.length ? `Scanned: ${bits.join(", ")}.` : "Scanned: nothing new.", "ok");
    if (r.problems.length) toast(r.problems[0], "err");
    await loadInventory();
  } catch (e) { fail(e); } finally { b.disabled = false; }
}

// ----- models ------------------------------------------------------------------------------
function statTiles(items) {
  // a word (a model name) gets the smaller one-line style; numbers stay large
  return h("div", { class: `stats${items.filter(Boolean).length > 6 ? " tight" : ""}`, style: "margin-bottom:14px" }, items.filter(Boolean).map(([k, v, small, title]) => {
    const text = typeof v === "string" && !/^[\d.,\s]+[a-zA-Z]{0,3}$/.test(v) && v !== DASH;
    return h("div", { class: "stat", title: title || (text ? v : null) }, h("div", { class: "k" }, k),
      h("div", { class: `v${text ? " text" : ""}` }, v ?? DASH, small ? h("small", {}, small) : null));
  }));
}
function modelCell(main, sub, title) {
  return h("td", { class: "cell-model", title: title || main }, h("div", { class: "cell-main" }, main), sub ? h("div", { class: "cell-sub" }, sub) : null);
}
/** "62 – 205" lowest to highest speed, over 90 days of requests and benchmarks. */
/** Prefill as the average, with the fastest stretch (the start of the prompt) and the slowest (the end) under it. */
function prefillCell(avg, high, low, cls = "num") {
  const range = high || low ? h("div", { class: "cell-sub nowrap", title: "Within the prompt: fastest stretch (the start) ↑ and slowest (the end, with the context full) ↓, between llama-server's progress reports. The big number is the average." },
    `↑${num(high, 0)} ↓${num(low, 0)}`) : null;
  return h("td", { class: cls }, avg == null || avg === 0 ? DASH : num(avg, 0), range);
}
function speedRange(r, d) {
  if (!r) return DASH;
  return h("td", { class: "num nowrap", title: `lowest ${num(r.min, d)} · highest ${num(r.max, d)} t/s over ${r.n} requests and benchmarks (90 days)` },
    r.min === r.max ? num(r.max, d) : [h("span", { class: "muted" }, `${num(r.min, d)} – `), h("b", { class: "strong" }, num(r.max, d))]);
}
function renderInvModels() {
  const el = $("#ivModels");
  if (IV.selected) return renderInvModelPage();
  if (!IV.data) return fill(el, h("div", { class: "empty" }, "Loading…"));
  const all = IV.data.models;
  const q = IV.filter.toLowerCase();
  const rows = all.filter((m) => !q || `${m.name} ${m.model_id} ${m.quants.join(" ")} ${m.arch} ${m.cache.join(" ")}`.toLowerCase().includes(q));
  const table = h("table", { class: "dense" });
  renderTable(table, [
    { key: "name", label: "Model", sort: (m) => m.name.toLowerCase(), cell: (m) => modelCell(m.name,
      [m.open ? "● loaded" : null, m.origin, m.arch, !m.present ? "gone" : null].filter(Boolean).join(" · "), m.model_id) },
    { label: "Settings seen", cell: (m) => chips([...m.quants, ...m.cache.map((c) => `kv ${c}`), ...m.split_modes.map((x) => `sm ${x}`), ...m.spec_types].slice(0, 6)) },
    { label: "GPUs", cell: (m) => (m.gpus.length ? cardsFull(m.gpus) : DASH) },
    { key: "prefill", label: "Prefill t/s", num: true, sort: (m) => (m.prefill ? m.prefill.max : 0), cell: (m) => {
      const td = speedRange(m.prefill, 0), st = m.prefill_stretch;
      if (!st || !(st.high || st.low)) return td;
      const cell = td === DASH ? h("td", { class: "num nowrap" }, DASH) : td;
      cell.append(h("div", { class: "cell-sub nowrap", title: "Within one prompt: the fastest stretch seen (the start) ↑ and the slowest (the end, the context full) ↓, over 90 days" },
        `↑${num(st.high, 0)} ↓${num(st.low, 0)}`));
      return cell;
    } },
    { key: "loaded", label: "Loaded", num: true, sort: (m) => m.loaded_seconds, cell: (m) => (m.loaded_seconds ? dur(m.loaded_seconds) : DASH) },
    { key: "last", label: "Last", sort: (m) => m.last_loaded || 0, cell: (m) => h("td", { class: "nowrap" }, ago(m.last_loaded)) },
    { key: "vram", label: "VRAM", num: true, sort: (m) => m.vram_gib_avg || 0, cell: (m) => (m.vram_gib_avg ? `${num(m.vram_gib_avg)} GiB` : DASH) },
    { key: "tps", label: "Decode t/s", num: true, sort: (m) => (m.decode ? m.decode.max : 0), cell: (m) => speedRange(m.decode, 1) },
  ], rows, IV.sortM, "Nothing here yet. Press Scan, or load a model.", { onRow: (m) => openModel(m.model_id), ...(IV.byFamily ? {
    group: (m) => { const f = modelFamily({ name: m.name || m.model_id, kind: "other" }); return { key: f, label: f }; },
    groupOrder: (a, b) => a.label.localeCompare(b.label), collapsed: q ? ALL_OPEN : IV.g.collapsed,
    onToggle: (k) => { IV.g.toggle(k); renderInvModels(); },
    groupExtra: (g) => h("span", { class: "group-meta" }, `${g.rows.reduce((a, m) => a + (m.sessions || 0), 0)} loads · ${dur(g.rows.reduce((a, m) => a + (m.loaded_seconds || 0), 0))} loaded`),
  } : {}) });
  const famBox = h("input", { type: "checkbox", checked: !!IV.byFamily });
  famBox.addEventListener("change", () => { IV.byFamily = famBox.checked; renderInvModels(); });
  const search = h("input", { type: "search", placeholder: "Filter by name, quant, cache…", value: IV.filter, style: "width:260px" });
  search.addEventListener("input", debounce(() => { IV.filter = search.value; renderInvModels(); }, 150));
  const used = all.filter((m) => m.sessions);
  fill(el,
    statTiles([
      ["Models", all.filter((m) => m.present).length, `of ${all.length} seen`],
      ["Loads", all.reduce((a, m) => a + m.sessions, 0), IV.data.open_sessions ? `${IV.data.open_sessions} now` : null],
      ["Time loaded", dur(all.reduce((a, m) => a + m.loaded_seconds, 0))],
      ["Requests", num(all.reduce((a, m) => a + (m.requests || 0), 0), 0), "90 days"],
      ["Most used", used.length ? used[0].name : DASH, null, "longest time loaded"],
      ["To review", IV.data.pending, null, "new settings under New & unknown"],
    ]),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, `Models (${rows.length})`), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, "click a model for its speeds by launch config"), h("label", { class: "check" }, famBox, "group by name"), search),
      h("div", { class: "table-wrap" }, table)));
}

// ----- one model -------------------------------------------------------------------------
const cfgColor = (c) => (!c || c.id === "untracked" || c.slot >= 8 ? "var(--muted)" : seriesColor(c.slot));
const niceTop = (v) => { const st = niceStep(Math.max(v, 1)); return Math.ceil(Math.max(v, 1) / st) * st; };

async function openModel(id) {
  IV.selected = id; IV.page = null;
  if (invPane() !== "models") $(".tabs[data-tabs=inventory] button[data-pane=models]").click();
  renderInvModels();
  try { IV.page = await api("GET", `/api/inventory/model/${encodeURIComponent(id)}?days=${IV.pageDays}`); } catch (e) { fail(e); IV.selected = null; }
  renderInvModels();
}

function renderInvModelPage() {
  const el = $("#ivModels"), P = IV.page;
  const back = btn("All models", () => { IV.selected = null; IV.page = null; renderInvModels(); }, "sm ghost", "arrow-left");
  const range = h("div", { class: "seg", role: "group", "aria-label": "Range" }, [[1 / 24, "1h"], [0.25, "6h"], [0.5, "12h"], [1, "1d"], [7, "7d"], [30, "30d"], [90, "90d"], [365, "1y"]].map(([v, l]) =>
    h("button", { class: IV.pageDays === v ? "on" : "", onclick: () => { IV.pageDays = v; openModel(IV.selected); } }, l)));
  const compareAll = P && P.configs.filter((c) => c.id !== "untracked").length > 1
    ? btn("Compare its configs", () => { CMP.items = P.configs.filter((c) => c.id !== "untracked").slice(0, 6).map((c) => ({ model_id: IV.selected, config: c.id })); CMP.result = null; openCompare(); }, "sm", "layers") : null;
  const head = h("div", { class: "row", style: "margin-bottom:12px" }, back, h("h2", { style: "margin:0; font-size:14px", class: "strong" }, P?.model?.name || IV.selected), h("span", { class: "spacer" }), compareAll, range);
  if (!P) return fill(el, head, h("div", { class: "empty" }, "Loading…"));
  const S = P.summary, cfgs = P.configs, byId = Object.fromEntries(cfgs.map((c) => [c.id, c]));
  const m = P.model || {};
  const tiles = statTiles([
    ["Decode", S.decode_median != null ? num(S.decode_median) : DASH, "t/s median"],
    ["Prefill", S.prefill_median != null ? num(S.prefill_median, 0) : DASH, "t/s median"],
    ["Requests", num(S.requests, 0), S.benchmarks ? `+ ${S.benchmarks} bench` : null],
    ["Launch configs", S.configs],
    ["Loaded", dur(S.loaded_s), null, `${S.sessions} loads`],
    m.vram_gib_avg ? ["VRAM", num(m.vram_gib_avg), "GiB"] : null,
  ]);
  if (!cfgs.length) return fill(el, head, tiles, h("div", { class: "card" }, h("div", { class: "empty" }, "No requests, loads or benchmarks for this model in this range.")));
  const legend = cfgs.length > 1 ? h("div", { class: "legend" }, cfgs.map((c) => h("span", {}, h("span", { class: "key", style: `background:${cfgColor(c)}` }), c.label))) : null;
  const pointsFor = (k) => P.points.filter((p) => p[k] != null).map((p) => ({ ...p, y: p[k] }));
  const decBox = h("div", { class: "chart" }), preBox = h("div", { class: "chart" });
  const table = h("table", { class: "dense" });
  const range3 = (st, d = 1) => (st.median == null ? DASH : h("span", { title: `p10 ${num(st.p10, d)} · p90 ${num(st.p90, d)} · ${st.n} samples` }, h("b", { class: "strong" }, num(st.median, d)), h("span", { class: "muted" }, ` ${num(st.p10, d)}–${num(st.p90, d)}`)));
  renderTable(table, [
    { label: "Launch config", cell: (c) => h("td", { class: "cell-model", title: c.command || c.label }, h("div", { class: "cell-main" }, h("span", { class: "swatch", style: `--c:${cfgColor(c)}` }), c.label),
      h("div", { class: "cell-sub" }, [c.gpus.length ? cardsFull(c.gpus) : null, c.vram_gib ? `${num(c.vram_gib)} GiB` : null, c.sessions ? `${c.sessions} loads · ${dur(c.loaded_s)}` : null].filter(Boolean).join(" · "))) },
    { label: "-np", num: true, cell: (c) => c.parallel_setting ?? (c.id === "untracked" ? DASH : "1") },
    { label: "Requests", num: true, cell: (c) => `${c.requests}${c.benchmarks ? ` +${c.benchmarks}b` : ""}` },
    { label: "Prefill t/s", num: true, cell: (c) => range3(c.prefill, 0) },
    { label: "Decode t/s", num: true, cell: (c) => range3(c.decode) },
    { label: "Last used", cell: (c) => ago(c.last_used) },
    { label: "", cell: (c) => (c.command ? h("td", { class: "actions nowrap" }, iconBtn("layers", "Add to Compare", () => addToCompare({ model_id: IV.selected, config: c.id })),
      iconBtn("copy", "Copy the launch command", () => copyText(c.command), "ghost")) : "") },
  ], cfgs, { key: null }, "");
  fill(el, head, tiles,
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Speed by launch config"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, "dot = median, line = 10th to 90th percentile")), configStrips(cfgs)),
    h("div", { class: "card" }, legend, h("div", { class: "charts" }, decBox, preBox)),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Launch configs"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, `prefill counts prompts of ${P.thresholds.min_prompt_tokens}+ tokens, decode ${P.thresholds.min_output_tokens}+ tokens`)),
      h("div", { class: "table-wrap" }, table)));
  const simBox = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Similar models")), h("div", { class: "muted mono-sm" }, "Looking…"));
  el.append(simBox);
  api("GET", `/api/inventory/similar/${encodeURIComponent(IV.selected)}`).then((r) => {
    fill(simBox, h("div", { class: "card-head" }, h("h2", {}, "Similar models"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, r.results.some((x) => x.similarity != null) ? "by meaning" : "by words; add an embedding model in Settings for meaning")),
      r.results.length ? r.results.map((x) => h("div", { class: "row nowrap mono-sm", style: "padding:3px 0" },
        h("a", { href: "#", onclick: (e) => { e.preventDefault(); openModel(x.model_id); } }, x.model_id),
        h("span", { class: "muted" }, x.similarity != null ? `${Math.round(x.similarity * 100)}% alike` : ""))) : h("div", { class: "muted mono-sm" }, "Nothing similar yet."));
  }).catch(() => simBox.remove());
  scatterChart(decBox, { title: "Decode speed per request", unit: "t/s", points: pointsFor("decode"), byId });
  scatterChart(preBox, { title: "Prefill speed per request", unit: "t/s", points: pointsFor("prefill"), byId, digits: 0 });

}

/** One row per config: a dot-and-whisker strip for prefill and one for decode, each with its own axis. */
function configStrips(cfgs) {
  const W = 300, metrics = [["prefill", "Prefill t/s", 0], ["decode", "Decode t/s", 1]];
  const tops = Object.fromEntries(metrics.map(([k]) => [k, niceTop(Math.max(...cfgs.map((c) => c[k].p90 ?? c[k].median ?? 0)))]));
  const X = (k, v) => 8 + (v / tops[k]) * (W - 16);
  const axis = (k, title) => {
    const svg = sv("svg", { viewBox: `0 0 ${W} 30`, class: "strip-axis", "aria-hidden": "true" });
    const t = sv("text", { x: 8, y: 11, class: "strip-title" }); t.textContent = title; svg.append(t);
    [0, 0.5, 1].forEach((f) => { const v = tops[k] * f, x = X(k, v);
      const lbl = sv("text", { x, y: 27, "text-anchor": f === 0 ? "start" : f === 1 ? "end" : "middle" }); lbl.textContent = num(v, 0); svg.append(lbl); });
    return svg;
  };
  const strip = (c, k, d) => {
    const st = c[k], svg = sv("svg", { viewBox: `0 0 ${W} 22`, role: "img", "aria-label": `${c.label} ${k}` });
    [0, 0.5, 1].forEach((f) => svg.append(sv("line", { x1: X(k, tops[k] * f), x2: X(k, tops[k] * f), y1: 0, y2: 22, class: "strip-grid" })));
    if (st.median == null) { const t = sv("text", { x: 8, y: 15, class: "strip-none" }); t.textContent = "no data"; svg.append(t); return svg; }
    const tip = sv("title"); tip.textContent = `${c.label}\n${k}: median ${num(st.median, d)} t/s (p10 ${num(st.p10, d)}, p90 ${num(st.p90, d)}, max ${num(st.max, d)}) · ${st.n} samples`;
    svg.append(sv("line", { x1: X(k, st.p10), x2: X(k, st.p90), y1: 11, y2: 11, stroke: cfgColor(c), "stroke-width": 2, "stroke-linecap": "round" }),
      sv("circle", { cx: X(k, st.median), cy: 11, r: 5, fill: cfgColor(c), class: "dot" }), tip);
    return svg;
  };
  return h("div", { class: "strips" },
    h("div", { class: "strips-row head" }, h("div", {}), metrics.map(([k, t]) => h("div", {}, axis(k, t)))),
    cfgs.map((c) => h("div", { class: "strips-row" },
      h("div", { class: "strip-label", title: c.command || c.label }, h("span", { class: "swatch", style: `--c:${cfgColor(c)}` }), c.label,
        h("span", { class: "muted" }, ` ${c.requests + c.benchmarks}`)),
      metrics.map(([k, , d]) => h("div", {}, strip(c, k, d))))));
}

/** Each request as a dot over time, colored by its launch config; benchmarks are squares. */
function scatterChart(box, { title, unit, points, byId, digits = 1 }) {
  if (!points.length) return fill(box, h("h3", {}, title), h("div", { class: "empty" }, "No samples."));
  const W = Math.max(260, box.clientWidth || 400), H = 200, m = { l: 44, r: 12, t: 8, b: 22 };
  const iw = W - m.l - m.r, ih = H - m.t - m.b;
  const top = niceTop(Math.max(...points.map((p) => p.y))), step = niceStep(top);
  let x0 = Math.min(...points.map((p) => p.ts)), x1 = Math.max(...points.map((p) => p.ts));
  if (x1 - x0 < 600) { x0 -= 300; x1 += 300; }
  const span = x1 - x0, X = (t) => m.l + ((t - x0) / span) * iw, Y = (v) => m.t + ih - (v / top) * ih;
  const svg = sv("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": `${title} chart`, tabindex: "0" });
  const grid = sv("g", { class: "grid" }), axis = sv("g", { class: "axis" });
  for (let i = 0; i <= Math.round(top / step); i++) {
    const v = step * i, y = Y(v);
    if (i) grid.append(sv("line", { x1: m.l, x2: W - m.r, y1: y, y2: y }));
    const t = sv("text", { x: m.l - 6, y: y + 3, "text-anchor": "end" }); t.textContent = v >= 1000 ? `${+(v / 1000).toFixed(1)}K` : `${+v.toFixed(0)}`; axis.append(t);
  }
  for (let i = 0; i < 4; i++) {
    const t = x0 + (span * i) / 3, lbl = sv("text", { x: X(t), y: H - 6, "text-anchor": i === 0 ? "start" : i === 3 ? "end" : "middle" });
    lbl.textContent = timeLabel(t, span); axis.append(lbl);
  }
  svg.append(grid, sv("line", { class: "base", x1: m.l, x2: W - m.r, y1: Y(0), y2: Y(0) }), axis);
  const marks = points.map((p) => {
    const c = byId[p.config], color = cfgColor(c), cx = X(p.ts), cy = Y(p.y);
    const mark = p.source === "bench" ? sv("rect", { x: cx - 4, y: cy - 4, width: 8, height: 8, rx: 1.5, fill: color, class: "dot" })
      : sv("circle", { cx, cy, r: 3.5, fill: color, class: "dot" });
    svg.append(mark);
    return { p, cx, cy, c };
  });
  const ring = sv("circle", { r: 7, fill: "none", stroke: "var(--strong)", "stroke-width": 1.5, visibility: "hidden" });
  const hit = sv("rect", { x: m.l, y: m.t, width: iw, height: ih, fill: "transparent" });
  svg.append(ring, hit);
  const tip = h("div", { class: "tip" });
  const show = (k) => {
    const { p, cx, cy, c } = marks[k];
    ring.setAttribute("cx", cx); ring.setAttribute("cy", cy); ring.setAttribute("visibility", "visible");
    fill(tip, h("div", { class: "t" }, new Date(p.ts * 1000).toLocaleString()),
      h("div", { class: "r" }, h("span", { class: "key", style: `background:${cfgColor(c)}` }), h("b", {}, `${num(p.y, digits)} ${unit}`), c ? c.label : p.config),
      h("div", { class: "r muted" }, p.source === "bench" ? "benchmark" : `${p.concurrent} at once · ${num(p.input_tokens, 0)} in / ${num(p.output_tokens, 0)} out`));
    tip.style.display = "block";
    tip.style.left = `${Math.min(Math.max(0, (cx / W) * box.clientWidth + 12), box.clientWidth - tip.offsetWidth)}px`;
    tip.style.top = "26px";
  };
  const hide = () => { ring.setAttribute("visibility", "hidden"); tip.style.display = "none"; };
  let cur = marks.length - 1;
  hit.addEventListener("pointermove", (e) => {
    const r = svg.getBoundingClientRect(), px = ((e.clientX - r.left) / r.width) * W, py = ((e.clientY - r.top) / r.height) * H;
    let best = -1, bd = 400;
    marks.forEach((mk, i) => { const d = (mk.cx - px) ** 2 + (mk.cy - py) ** 2; if (d < bd) { bd = d; best = i; } });
    if (best < 0) hide(); else { cur = best; show(best); }
  });
  hit.addEventListener("pointerleave", hide);
  svg.addEventListener("focus", () => show(cur));
  svg.addEventListener("blur", hide);
  svg.addEventListener("keydown", (e) => {
    if (e.key === "ArrowLeft") cur = Math.max(0, cur - 1); else if (e.key === "ArrowRight") cur = Math.min(marks.length - 1, cur + 1); else return;
    e.preventDefault(); show(cur);
  });
  fill(box, h("h3", {}, title, h("small", {}, unit)), svg, tip);
}

/** Median decode speed by how many requests were being served at once, one line per launch config. */
function concurrencyChart(box, cfgs) {
  const series = cfgs.map((c) => ({ c, pts: Object.entries(c.decode_by_concurrency).map(([k, v]) => ({ x: Number(k), y: v.median, n: v.n })).filter((p) => p.y != null) }))
    .filter((s) => s.pts.length);
  const maxX = Math.max(1, ...series.flatMap((s) => s.pts.map((p) => p.x)));
  const title = h("h3", {}, "Decode speed by requests at once", h("small", {}, "t/s median"));
  const note = h("p", { class: "hint", style: "margin:6px 0 0" },
    "How much each extra simultaneous request costs. --parallel sets how many can run at once; this shows how many actually did. Only requests the engine served count, not benchmarks.");
  if (maxX < 2) return fill(box, title, h("div", { class: "empty" }, "Every request so far ran alone, so there is nothing to compare yet."), note);
  const W = Math.max(260, box.clientWidth || 400), H = 190, m = { l: 44, r: 16, t: 10, b: 24 };
  const iw = W - m.l - m.r, ih = H - m.t - m.b;
  const top = niceTop(Math.max(...series.flatMap((s) => s.pts.map((p) => p.y)))), step = niceStep(top);
  const X = (x) => m.l + ((x - 1) / Math.max(1, maxX - 1)) * iw, Y = (v) => m.t + ih - (v / top) * ih;
  const svg = sv("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": "Decode speed by concurrent requests" });
  const grid = sv("g", { class: "grid" }), axis = sv("g", { class: "axis" });
  for (let i = 0; i <= Math.round(top / step); i++) {
    const v = step * i, y = Y(v);
    if (i) grid.append(sv("line", { x1: m.l, x2: W - m.r, y1: y, y2: y }));
    const t = sv("text", { x: m.l - 6, y: y + 3, "text-anchor": "end" }); t.textContent = `${+v.toFixed(0)}`; axis.append(t);
  }
  for (let x = 1; x <= maxX; x++) { const t = sv("text", { x: X(x), y: H - 6, "text-anchor": "middle" }); t.textContent = `${x} at once`; axis.append(t); }
  svg.append(grid, sv("line", { class: "base", x1: m.l, x2: W - m.r, y1: Y(0), y2: Y(0) }), axis);
  series.forEach(({ c, pts }) => {
    const color = cfgColor(c);
    if (pts.length > 1) svg.append(sv("path", { class: "series", stroke: color, d: pts.map((p, i) => `${i ? "L" : "M"}${X(p.x).toFixed(1)},${Y(p.y).toFixed(1)}`).join("") }));
    pts.forEach((p) => {
      const dot = sv("circle", { cx: X(p.x), cy: Y(p.y), r: 5, fill: color, class: "dot" });
      const t = sv("title"); t.textContent = `${c.label}\n${p.x} at once: ${num(p.y)} t/s median (${p.n} requests)`; dot.append(t);
      svg.append(dot);
    });
  });
  fill(box, title, svg, note);
}

// ----- compare -----------------------------------------------------------------------------
// Two to six launch configs side by side: only what differs (flags, env vars, the model file) and what it did.
const CMP = { items: [], options: null, result: null, showSame: false, answer: "" };
const cmpKey = (it) => (it.run_id ? `run:${it.run_id}` : `${it.model_id}|${it.config}`);

/** Add a config (or a benchmark run) to Compare; with two or more picked, open the Compare tab. */
function addToCompare(item, open = false) {
  if (CMP.items.some((x) => cmpKey(x) === cmpKey(item))) return toast("Already in Compare.", "");
  CMP.items = [...CMP.items, item].slice(-6);
  CMP.result = null;
  if (open || CMP.items.length >= 2) openCompare();
  else toast("Added to Compare. Pick one more to compare with.", "ok");
}
function openCompare() {
  if (S.view !== "inventory") show("inventory");
  $(".tabs[data-tabs=inventory] button[data-pane=compare]").click();
}
async function loadCompare() {
  const el = $("#ivCompare");
  if (!CMP.options) {
    fill(el, h("div", { class: "empty" }, "Loading the launch configs…"));
    try { CMP.options = (await api("GET", "/api/compare/options")).options; } catch (e) { return fill(el, h("div", { class: "empty" }, e.message)); }
  }
  if (CMP.items.length >= 2 && !CMP.result) {
    try {
      CMP.result = await api("POST", "/api/compare", { items: CMP.items });
      CMP.answer = "";
    } catch (e) { CMP.result = { error: e.message }; }
  }
  renderCompare();
}
function renderCompare() {
  const el = $("#ivCompare"), opts = CMP.options || [];
  const byModel = {};
  opts.forEach((o) => { (byModel[o.model_id] = byModel[o.model_id] || []).push(o); });
  const picker = (it, i) => {
    const sel = h("select", { "aria-label": `Config ${String.fromCharCode(65 + i)}` }, h("option", { value: "" }, "choose a launch config…"),
      Object.entries(byModel).map(([mid, list]) => h("optgroup", { label: mid }, list.map((o) =>
        h("option", { value: `${o.model_id}|${o.config}` }, `${mname(o.model_id)} › ${o.label}${o.decode ? ` · ${num(o.decode)} t/s` : ""}`)))));
    if (it && it.run_id) sel.append(h("option", { value: cmpKey(it) }, `benchmark run ${it.label || it.run_id}`));
    sel.value = it ? cmpKey(it) : "";
    sel.addEventListener("change", () => {
      const [model_id, config] = sel.value.split("|");
      const items = [...CMP.items];
      if (sel.value) items[i] = { model_id, config }; else items.splice(i, 1);
      CMP.items = items.filter(Boolean); CMP.result = null; loadCompare();
    });
    return h("div", { class: "cmp-pick" }, h("span", { class: "cmp-letter" }, String.fromCharCode(65 + i)), sel,
      it ? iconBtn("x", "Remove", () => { CMP.items = CMP.items.filter((_, j) => j !== i); CMP.result = null; loadCompare(); }, "ghost") : null);
  };
  const quick = h("select", { "aria-label": "Compare every config of a model" }, h("option", { value: "" }, "every config of one model…"),
    Object.entries(byModel).filter(([, l]) => l.length > 1).map(([mid, l]) => h("option", { value: mid }, `${mid} (${l.length})`)));
  quick.addEventListener("change", () => {
    if (!quick.value) return;
    CMP.items = byModel[quick.value].slice(0, 6).map((o) => ({ model_id: o.model_id, config: o.config })); CMP.result = null; loadCompare();
  });
  const pickers = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Compare launch configs"), h("span", { class: "spacer" }), quick),
    h("p", { class: "hint" }, "A launch config is one way a model was started: its flags and env vars (port and host do not count). Pick two or more, of one model or of different ones. Benchmark runs and model pages have Compare buttons too."),
    h("div", { class: "cmp-picks" }, [...CMP.items, null].slice(0, 6).map((it, i) => (it || i < 2 || CMP.items.length === i ? picker(it, i) : null)).filter(Boolean)));
  if (!opts.length) return fill(el, pickers, h("div", { class: "card" }, h("div", { class: "empty" }, "Nothing to compare yet: models need loads or benchmarks first.")));
  const R = CMP.result;
  if (!R || CMP.items.length < 2) return fill(el, pickers);
  if (R.error) return fill(el, pickers, h("div", { class: "card" }, h("div", { class: "empty" }, R.error)));

  const letters = R.items.map((_, i) => String.fromCharCode(65 + i));
  const head = h("tr", {}, h("th", {}, "Setting"), h("th", {}, ""), R.items.map((it, i) => h("th", { title: it.command }, `${letters[i]} · ${it.label}`)));
  const shown = R.settings.filter((r) => r.differs || CMP.showSame);
  const setRows = shown.map((r) => h("tr", { class: r.differs ? "cmp-diff" : "cmp-same" },
    h("td", {}, h("code", { class: r.kind === "env" ? "tk-env" : "tk-flag" }, r.kind === "flag" ? `--${r.key}` : r.key)),
    h("td", {}, h("span", { class: `pill${r.kind === "env" ? " accent" : ""}` }, r.kind)),
    r.values.map((v, i) => h("td", { class: r.differs && v !== r.values[0] ? "cmp-changed" : v === "not set" ? "muted" : "" }, v))));
  const same = h("input", { type: "checkbox", checked: CMP.showSame });
  same.addEventListener("change", () => { CMP.showSame = same.checked; renderCompare(); });
  const pctCell = (x, better) => {
    if (x == null || Math.abs(x) < 1) return null;
    const good = better === 0 ? null : (x > 0) === (better > 0);
    return h("span", { class: `cmp-pct ${good == null ? "" : good ? "good" : "bad"}` }, `${x > 0 ? "+" : ""}${num(x, 0)}%`);
  };
  const resRows = R.results.map((r) => h("tr", {}, h("td", { class: "strong" }, r.label),
    r.values.map((v, i) => h("td", { class: "num" }, v == null ? DASH : num(v, r.key === "prefill" ? 0 : 1), i ? [" ", pctCell(r.change_pct[i], r.better)] : null))));
  const resHead = h("tr", {}, h("th", {}, "Result"), R.items.map((it, i) => h("th", { class: "num" }, `${letters[i]}${i ? ` vs A` : ""}`)));
  const ask = btn("Ask the assistant why", async () => {
    ask.disabled = true; CMP.answer = "Thinking…"; renderCompare();
    try {
      const lines = R.summary.concat(R.settings.filter((r) => r.differs).map((r) => `${r.key} (${r.kind}): ${r.values.map((v, i) => `${letters[i]}=${v}`).join(", ")}`));
      CMP.answer = (await api("POST", "/api/assistant/ask", { question: "These launch configs differ only in the settings listed. What explains the change in speed and memory, and which should I keep?",
        lines, title: "Compared launch configs" })).answer;
    } catch (e) { CMP.answer = e.message; }
    renderCompare();
  }, "sm", "message");
  fill(el, pickers,
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, R.differences ? `What is different (${R.differences})` : "Nothing is different"),
      h("span", { class: "spacer" }), h("label", { class: "check" }, same, "show unchanged settings too")),
      R.summary.map((s) => h("p", { class: "hint", style: "margin:0 0 6px" }, s)),
      h("div", { class: "table-wrap" }, h("table", { class: "dense cmp-table" }, h("thead", {}, head), h("tbody", {}, setRows.length ? setRows : h("tr", {}, h("td", { colspan: 2 + R.items.length }, h("div", { class: "empty" }, "Same settings."))))))),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Results"), h("span", { class: "spacer" }), ask),
      h("p", { class: "hint" }, "Medians over every request and benchmark of each config. Green is better, red is worse, compared with A."),
      h("div", { class: "table-wrap" }, h("table", { class: "dense cmp-table" }, h("thead", {}, resHead), h("tbody", {}, resRows))),
      CMP.answer ? h("div", { class: "answer" }, markdown(CMP.answer)) : null),
    h("details", { class: "card" }, h("summary", { class: "strong" }, "Full launch commands"),
      R.items.map((it, i) => h("div", { style: "margin-top:8px" }, h("div", { class: "muted mono-sm" }, `${letters[i]} · ${mname(it.model_id)}`), h("pre", { class: "pre" }, it.command || "(not recorded)")))));
}

// ----- loads (sessions) --------------------------------------------------------------------
function invSessionQuery() {
  return new URLSearchParams({ days: IV.days, ...(IV.model ? { model: IV.model } : {}),
    ...(IV.from ? { from: IV.from } : {}), ...(IV.to ? { to: IV.to } : {}) });
}
async function loadInvSessions(older) {
  try {
    const qs = invSessionQuery();
    const last = older && IV.sessions.length ? IV.sessions[IV.sessions.length - 1] : null;
    if (last) qs.set("before", last.started_at);
    const r = await api("GET", `/api/inventory/sessions?${qs}`);
    IV.sessions = last ? IV.sessions.concat(r.sessions) : r.sessions;
    IV.moreSessions = r.more;
    renderInvSessions();
  } catch (e) { fail(e); }
}
function renderInvSessions() {
  const el = $("#ivSessions"), qs = invSessionQuery();
  const range = h("select", { style: "width:auto" }, [[1, "Last day"], [7, "Last 7 days"], [30, "Last 30 days"], [90, "Last 90 days"], [365, "Last year"], [3650, "Everything"]].map(([v, l]) => h("option", { value: v }, l)));
  range.value = String(IV.days);
  range.disabled = !!IV.from;
  range.title = IV.from ? "The From date is in use. Clear it to use this." : "";
  range.addEventListener("change", () => { IV.days = Number(range.value); loadInvSessions(); });
  const date = (key, label) => {
    const i = h("input", { type: "date", style: "width:auto", "aria-label": label, title: label });
    i.value = IV[key] || "";
    i.addEventListener("change", () => { IV[key] = i.value; loadInvSessions(); });
    return h("label", { class: "check" }, label, i);
  };
  const clear = IV.from || IV.to ? h("button", { class: "btn sm", onclick: () => { IV.from = IV.to = ""; loadInvSessions(); } }, "Clear dates") : null;
  const older = IV.moreSessions ? h("div", { style: "margin-top:8px" }, h("button", { class: "btn sm", onclick: () => loadInvSessions(true) }, "Load older loads")) : null;
  const models = h("select", { style: "width:auto; max-width:260px" }, [h("option", { value: "" }, "All models"), ...(IV.data ? IV.data.models.filter((m) => m.sessions).map((m) => h("option", { value: m.model_id }, m.name)) : [])]);
  models.value = IV.model;
  models.addEventListener("change", () => { IV.model = models.value; loadInvSessions(); });
  const table = h("table", { class: "dense" });
  const settings = (s) => chips([s.quant, s.ctx ? `ctx ${num(s.ctx, 0)}` : null, s.cache_k || s.cache_v ? `kv ${s.cache_k || "f16"}/${s.cache_v || "f16"}` : null,
    s.parallel ? `np ${s.parallel}` : null, s.split_mode ? `sm ${s.split_mode}` : null, s.spec_type || null].filter(Boolean));
  const gpus = (s) => (s.gpu_stats.length ? h("div", { class: "stack", style: "gap:0" }, s.gpu_stats.map((g) => h("span", { class: "mono-sm" },
    `${cardFull(g.gpu)} ${num(g.util_avg, 0)}% · ${num((g.mem_max_mb || 0) / 1024, 1)} GiB`))) : DASH);
  renderTable(table, [
    { key: "t", label: "Started", sort: (s) => s.started_at, cell: (s) => h("td", { title: new Date(s.started_at * 1000).toLocaleString() }, ago(s.started_at), s.observed_running ? " ≈" : "") },
    { key: "d", label: "For", num: true, sort: (s) => s.duration_s, cell: (s) => (s.open ? h("span", { class: "pill ok" }, dur(s.duration_s)) : dur(s.duration_s)) },
    { key: "m", label: "Model", sort: (s) => s.model_id, cell: (s) => modelCell(s.model_id, [s.gpus.length ? cardsFull(s.gpus) : null,
      s.measured_gib || s.size_gib ? `${num(s.measured_gib || s.size_gib)} GiB` : null].filter(Boolean).join(" · ")) },
    { label: "Settings", cell: settings },
    { label: "GPU busy · VRAM peak", cell: gpus },
    { key: "r", label: "Requests", num: true, sort: (s) => s.requests.requests, cell: (s) => (s.requests.requests ? `${s.requests.requests} · ${num(s.requests.tg_avg)} t/s` : DASH) },
  ], IV.sessions, IV.sortS, "No loads recorded in this range. Loads are recorded while the engine is running.",
  { onRow: (s) => openModel(s.model_id) });
  fill(el, h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, `Loads (${IV.sessions.length}${IV.moreSessions ? "+" : ""})`), h("span", { class: "spacer" }), models, range, date("from", "From"), date("to", "To"), clear,
    h("a", { class: "btn sm", href: `/api/inventory/sessions.csv?${qs}`, download: "model-sessions.csv" }, icon("download"), "CSV")),
    h("p", { class: "hint" }, "One row each time a model was loaded. GPU busy and VRAM peak are per card, from the GPU history while it was loaded. ≈ = it was already running when first seen."),
    h("div", { class: "table-wrap" }, table), older));
}

// ----- new & unknown -----------------------------------------------------------------------
async function loadInvReview() {
  try {
    IV.traits = (await api("GET", "/api/inventory/traits")).traits;
    renderInvReview();
  } catch (e) { fail(e); }
}
async function setTrait(t, body, msg) {
  try {
    await api("PUT", `/api/inventory/traits/${t.id}`, body);
    toast(msg, "ok");
    IV.suggestions = IV.suggestions && IV.suggestions.filter((s) => s.trait_id !== t.id);
    await loadInventory();
  } catch (e) { fail(e); }
}
async function askAssistant() {
  IV.busy = true; renderInvReview();
  try {
    const r = await api("POST", "/api/inventory/assist");
    IV.suggestions = r.suggestions; IV.assistNote = r.assistant;
  } catch (e) { fail(e); } finally { IV.busy = false; renderInvReview(); }
}
async function applySuggestion(s) {
  const t = IV.traits.find((x) => x.id === s.trait_id);
  if (!t) return;
  const body = s.action === "alias" ? { status: "alias", canonical: s.canonical } : { status: s.action === "ignore" ? "ignored" : "known" };
  await setTrait(t, body, `${t.kind} ${t.value}: ${body.status}${s.canonical ? ` → ${s.canonical}` : ""}`);
}
function renderInvReview() {
  const el = $("#ivReview"), all = IV.traits;
  const pending = all.filter((t) => t.status === "new");
  const shown = IV.showAll ? all : pending;
  const table = h("table");
  renderTable(table, [
    { label: "Kind", cell: (t) => h("span", { class: "chip" }, t.kind.replace("_", " ")) },
    { label: "Value", cell: (t) => h("span", {}, t.value, t.status === "alias" ? ` → ${t.canonical}` : "") },
    { label: "Status", cell: (t) => h("span", { class: `pill ${t.status === "new" ? "warn" : t.status === "known" ? "ok" : ""}` }, t.status) },
    { label: "Uses", num: true, cell: (t) => t.count },
    { label: "First seen", cell: (t) => ago(t.first_seen) },
    { label: "Where", cell: (t) => (t.example ? h("span", { class: "muted mono-sm" }, t.example) : DASH) },
    { label: "", cell: (t) => {
      const others = all.filter((o) => o.kind === t.kind && o.id !== t.id && o.status !== "alias" && o.status !== "ignored");
      const pick = h("select", { style: "width:auto; max-width:160px", title: "fold this into another value" }, [h("option", { value: "" }, "same as…"), ...others.map((o) => h("option", { value: o.value }, o.value))]);
      pick.addEventListener("change", () => pick.value && setTrait(t, { status: "alias", canonical: pick.value }, `${t.value} → ${pick.value}`));
      return h("td", {}, h("div", { class: "row end nowrap" }, others.length ? pick : null,
        t.status !== "known" ? btn("Known", () => setTrait(t, { status: "known" }, `${t.value}: known`), "sm") : null,
        t.status !== "ignored" ? btn("Ignore", () => setTrait(t, { status: "ignored" }, `${t.value}: ignored`), "sm ghost") : null));
    } },
  ], shown, { key: null }, IV.showAll ? "Nothing recorded yet." : "Nothing waiting for review.");
  const sug = IV.suggestions && IV.suggestions.length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Suggestions"), h("span", { class: "spacer" }),
      h("span", { class: "hint" }, IV.assistNote && IV.assistNote !== "ok" ? `assistant: ${IV.assistNote}` : "checked before they are shown; nothing changes until you apply"),
      btn("Apply all", async () => { for (const s of IV.suggestions.slice()) await applySuggestion(s); }, "sm primary")),
    h("div", { class: "table-wrap" }, simpleTable(["Value", "Suggestion", "Why", "From", ""], IV.suggestions.map((s) => [
      `${s.kind.replace("_", " ")}: ${s.value}`, s.action === "alias" ? `same as ${s.canonical}` : s.action === "ignore" ? "ignore" : "mark known", s.reason || DASH,
      h("span", { class: `pill ${s.source === "assistant" ? "accent" : ""}` }, s.source), btn("Apply", () => applySuggestion(s), "sm")])))) : null;
  const only = h("input", { type: "checkbox", checked: IV.showAll });
  only.addEventListener("change", () => { IV.showAll = only.checked; renderInvReview(); });
  fill(el, sug, h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, IV.showAll ? `Everything seen (${all.length})` : `Waiting for review (${pending.length})`), h("span", { class: "spacer" }),
      h("label", { class: "check" }, only, "show all"),
      btn(IV.busy ? "Asking…" : "Ask the assistant", askAssistant, "sm", "message")),
    h("p", { class: "hint" }, "The first time a quant, cache type, split mode, speculative type, load mode, flag or env var appears it is logged here. Familiar ones are marked known on their own; the rest wait. A new value never breaks anything: it is stored as text, along with the whole command."),
    h("div", { class: "table-wrap" }, table)));
  if (IV.busy) $$("button", el).forEach((b) => { if (b.textContent === "Asking…") b.disabled = true; });
}

// ----- host --------------------------------------------------------------------------------
function renderInvHost() {
  const el = $("#ivHost");
  if (!IV.data) return fill(el, h("div", { class: "empty" }, "Loading…"));
  const H = IV.data.host, app = H.app && H.app.data, ls = H["engine"] && H["engine"].data;
  const kv = (rows) => kvTable(rows.filter((r) => r[1] != null && r[1] !== ""));
  const accel = ls && ls.hardware && ls.hardware.accelerators ? ls.hardware.accelerators : [];
  const hw = ls && ls.hardware;
  fill(el,
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "This app"), h("span", { class: "spacer" }),
        h("span", { class: "hint" }, `${IV.data.host_changes.app || 0} change(s) recorded`)),
      app ? kv([["Host", app.hostname], ["In a container", app.container ? "yes" : "no"], ["Platform", app.platform], ["Python", app.python], ["CPUs", app.cpus], ["Memory", app.mem_gib ? `${app.mem_gib} GiB` : ""]])
        : h("div", { class: "empty" }, "Press Scan to record this host.")),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Engine"), h("span", { class: "spacer" }),
        h("span", { class: "hint" }, `${IV.data.host_changes["engine"] || 0} change(s) recorded`)),
      ls ? h("div", { class: "stack" },
        kv([["Version", ls.version && ls.version.version], ["Commit", ls.version && ls.version.commit], ["Built", ls.version && ls.version.build_date],
          ["OS", hw && hw.operating_system && `${hw.operating_system.name || hw.operating_system.family} ${hw.operating_system.version || ""}`],
          ["Environment", hw && hw.environment && `${hw.environment.kind}${hw.environment.name ? ` (${hw.environment.name})` : ""}`],
          ["CPU", hw && hw.cpu && `${hw.cpu.model || ""} · ${hw.cpu.logical_thread_count || "?"} threads`],
          ["Memory", hw && hw.memory && hw.memory.capacity_bytes ? `${num(hw.memory.capacity_bytes / 2 ** 30, 0)} GiB` : ""]]),
        accel.length ? simpleTable(["GPU", "Model", "Architecture", "Memory", "Driver", "Power limit"], accel.map((a) => [a.index, a.model || a.kind, a.architecture || DASH,
          a.memory && a.memory.capacity_bytes ? `${num(a.memory.capacity_bytes / 2 ** 30, 1)} GiB` : DASH, a.driver ? `${a.driver.name || ""} ${a.driver.version || ""}` : DASH, a.power_limit_watts ? `${a.power_limit_watts} W` : DASH])) : null,
        h("details", {}, h("summary", { class: "muted" }, "raw snapshot"), h("pre", { class: "pre" }, JSON.stringify(ls, null, 2))))
        : h("div", { class: "empty" }, "No engine facts yet. Press Scan once the engine is running.")));
}

// ── Schedule ─────────────────────────────────────────────────
// The plan is made here and applied to the engine's pool router; Live shows what the router is doing.
const SC = {
  pane: "live", data: null, live: null,
  plan: null, sizes: {}, persistent: new Set(), answerFirst: new Set(), oneAtATime: new Set(), rules: [], dirty: false,   // the Plan form, kept until Save
  filter: "", onlyProfiles: false, sort: { key: null, asc: true },
  steps: [{ op: "request", model: "" }], sim: null, simAt: 0,
};

function segColor(id) {
  let x = 0;
  for (const ch of id) x = (x * 31 + ch.charCodeAt(0)) >>> 0;
  return `hsl(${x % 360} 55% 58%)`;
}
// "20 s" below two minutes, else "10 min": rounding 20 s to "0 min" read as no protection at all
const span = (s) => (s < 120 ? `${num(s, 0)} s` : `${num(s / 60, 0)} min`);
const gib = (v) => (v == null ? DASH : `${num(v, 1)} GiB`);
const statePill = (s) => h("span", { class: `pill ${s === "ready" ? "ok" : s === "starting" || s === "stopping" ? "warn" : ""}` }, s);
const resultPill = (r) => h("span", { class: `pill ${["loaded", "served", "finished", "unloaded"].includes(r) ? "ok" : r === "queued" ? "warn" : r === "error" ? "bad" : ""}` }, r);

// ----- PCs: which PC each card, model and request is on ------------------------------------
// The pool's cards are "0" (this PC) and "<node>:<id>" (a GPU node). Two nodes on one PC (an MI50 node and a CUDA
// node) are reached at the same address, so they show as one PC. A node at the address this page was opened on is
// on this PC. Peers (another PC's own Argos) have models named "<pc>/<model>".
const PCV_KEY = "argos.schedule.pcView";  // "pc": a section per PC, "all": every card in one grid
const pcView = () => { try { return localStorage.getItem(PCV_KEY) === "all" ? "all" : "pc"; } catch (e) { return "pc"; } };
const PC_HUES = [200, 30, 140, 280, 340, 90, 250, 10];
const pcColor = (pc) => (pc.key === "" ? "var(--series-1)" : `hsl(${PC_HUES[(pc.i || 0) % PC_HUES.length]} 60% 58%)`);
// "AMD Instinct MI50" -> "MI50", "NVIDIA T400" -> "T400": short enough for a card's head
const shortGpu = (n) => String(n || "").replace(/^(AMD|NVIDIA)\s+/i, "").replace(/^(Radeon\s+)?Instinct\s+/i, "").replace(/^Tesla\s+/i, "").replace(/\s*\(.*\)$/, "").replace(/\s+\d+\s*GB$/i, "").trim();
let LIVEPC = null;  // the index for the page now: the request, model and slot cards read it
function pcIndex(L, P) {
  const M = (L && L.machines) || {}, names = M.names || {};
  const PL = (L && L.places) || (PLACES.this ? PLACES : null);
  const here = (location.hostname || "").toLowerCase();
  const local = (host) => !host || host === here || host === "localhost" || host.startsWith("127.");
  const thisName = (M.this && M.this.name) || "";
  const list = [{ key: "", kind: "this", label: thisName ? `${thisName} (this PC)` : "This PC", short: thisName || "This PC", nodes: [], gpus: (M.this && M.this.gpus) || [] }];
  const byKey = new Map([["", list[0]]]), ofNode = new Map(), gpuName = new Map();
  for (const g of list[0].gpus) gpuName.set(String(g.id), g.name);
  // nodes the pool lists cards for but /api/nodes did not (it timed out): their own PC each
  const nodes = [...((M.nodes || []))];
  for (const c of (P && P.cards) || []) if (c.node && !nodes.some((n) => n.name === c.node)) nodes.push({ name: c.node, host: "", online: true, gpus: [] });
  // a node names its PC in "host" (ARGOS_NODE_PC); one named like this PC is on this PC (the P4 node on RaidLab).
  // A bare container id ("8548b8a0eaa6") names nothing, so such a node is its own PC until its PC is set.
  const containerId = (h) => /^[0-9a-f]{12}$/.test(h || "");
  const samePc = (h) => thisName && h && h.toLowerCase() === thisName.toLowerCase();
  for (const n of nodes) {
    const named = n.pc || "";
    const key = named ? (samePc(named) ? "" : `host:${named.toLowerCase()}`)
      : (local(n.host) && n.host) ? "" : n.host && !containerId(n.host) ? `host:${n.host.toLowerCase()}` : `node:${n.name}`;
    let pc = byKey.get(key);
    if (!pc) { pc = { key, kind: "node", nodes: [], gpus: [], online: false }; byKey.set(key, pc); list.push(pc); }
    pc.nodes.push(n); pc.online = pc.online || n.online;
    if (n.system && !pc.system) pc.system = n.system;
    ofNode.set(n.name, key);
    for (const g of n.gpus || []) gpuName.set(`${n.name}:${g.id}`, g.name);
  }
  for (const pc of list) if (pc.kind === "node") {
    // the PC's own name when its nodes send one; else "codebox" for "codebox" + "codebox-t400" (the name the others start with)
    const ns = pc.nodes.map((n) => n.name).sort((a, b) => a.length - b.length || a.localeCompare(b));
    const host = pc.key.startsWith("host:") ? (pc.nodes[0].pc || pc.nodes[0].host) : "";
    pc.short = host || (ns.every((x) => x.startsWith(ns[0])) ? ns[0] : ns.join(" + "));
    pc.label = pc.short + (pc.online ? "" : " (offline)");
  }
  for (const p of M.peers || []) {
    const key = `peer:${p.name}`;
    const pc = { key, kind: "peer", label: p.name, short: p.name, nodes: [], gpus: p.gpus || [], peer: p };
    byKey.set(key, pc); list.push(pc);
  }
  list.forEach((pc, i) => { pc.i = i; pc.color = pcColor(pc); });
  const many = list.length > 1;
  const cardPc = (id) => { const s = String(id), k = s.indexOf(":"); return k < 0 ? byKey.get("") : byKey.get(ofNode.get(s.slice(0, k)) ?? `node:${s.slice(0, k)}`) || byKey.get(""); };
  // one name per card: the name you gave it, else its model ("MI50", "T400"), numbered when its PC has two alike
  // ("MI50 #1", "MI50 #2"); "GPU 0" only for a card with neither. Which node runs it is not part of the name.
  const pcCards = new Map();
  for (const c of (P && P.cards) || []) { const pc = cardPc(c.id); if (!pcCards.has(pc)) pcCards.set(pc, []); pcCards.get(pc).push(String(c.id)); }
  const baseName = (s) => (PL && PL.short[s]) || names[s] || shortGpu(gpuName.get(s)) || `GPU ${s.includes(":") ? s.slice(s.indexOf(":") + 1) : s}`;
  const cardName = (id) => {
    const s = String(id), base = baseName(s);
    const alike = (pcCards.get(cardPc(s)) || [s]).filter((x) => baseName(x) === base);
    return alike.length > 1 && !(PL && PL.short[s]) ? `${base} #${alike.indexOf(s) + 1}` : base;
  };
  // where a model runs: its cards (or "cpu"), as [{pc, cards: [ids]}] per PC; a peer's model is on that peer
  // the PC whose CPU a model runs on: this one, unless it was started over SSH on another (L.cpu_pcs, by PC name)
  const cpuPc = (modelId) => {
    const name = String(((L && L.cpu_pcs) || {})[modelId] || "").toLowerCase();
    if (!name) return byKey.get("");
    if (thisName && name === thisName.toLowerCase()) return byKey.get("");
    return list.find((pc) => pc.kind !== "this" && ((pc.short || "").toLowerCase() === name
      || pc.nodes.some((n) => (n.pc || "").toLowerCase() === name || n.name.toLowerCase() === name))) || byKey.get("");
  };
  const placeOf = (cards, modelId) => {
    if (cards === "cpu") {
      const pc = cpuPc(modelId), said = PL && (PL.cpu || {})[modelId];
      // "RaidLab CPU (both)" -> "CPU (both)": the PC's tag says the machine
      return [{ pc, cpu: true, cpuName: said ? said.slice(said.lastIndexOf("CPU")) : "CPU", cards: [] }];
    }
    const ids = Array.isArray(cards) ? cards : String(cards || "").split(",").filter(Boolean);
    if (!ids.length) {
      const pre = String(modelId || "").split("/")[0];
      const peer = byKey.get(`peer:${pre}`);
      return peer && String(modelId).includes("/") ? [{ pc: peer, cards: [] }] : [];
    }
    const out = [];
    for (const id of ids) { const pc = cardPc(id); let g = out.find((x) => x.pc === pc); if (!g) out.push(g = { pc, cards: [] }); g.cards.push(id); }
    return out;
  };
  const modelPlace = (id) => { const m = ((P && P.models) || []).find((x) => x.id === id);
    if (!m || m.state === "stopped") return placeOf([], id);
    return m.on_cpu ? placeOf("cpu", id) : placeOf(m.cards || [], id); };
  return { list, byKey, many, cardPc, cardName, placeOf, modelPlace };
}
/** A PC's name as a coloured tag, so the same PC reads the same everywhere on the page. */
function pcTag(pc, extra = "") {
  if (!pc) return null;
  const why = pc.kind === "this" ? "the PC this Argos runs on" : pc.kind === "peer" ? "another PC with its own Argos (peers mode)"
    : `another PC: GPU node${pc.nodes.length > 1 ? "s" : ""} ${pc.nodes.map((n) => n.name).join(", ")}`;
  return h("span", { class: "pc-tag", style: `--c:${pc.color}`, title: `${pc.label}: ${why}${extra ? `\n${extra}` : ""}` }, pc.short);
}
/** "This PC · GPU 0 + 1" or "codebox · CPU": where a model or request runs, one line, tagged by PC. */
function placeCell(place, ix, { none = DASH, title = "" } = {}) {
  if (!place.length) return h("span", { class: "muted", title }, none);
  return h("span", { class: "place", title }, place.map((g, i) => h("span", { class: "nowrap" }, i ? " + " : null, ix.many || g.pc.kind !== "this" ? pcTag(g.pc) : null, " ",
    g.cpu ? g.cpuName : g.cards.length ? g.cards.map((c) => ix.cardName(c)).join(" + ") : g.pc.kind === "peer" ? "its own Argos" : "")));
}
/** By PC / All together, on the status line. */
function pcViewSwitch() {
  const v = pcView();
  const b = (val, label, title) => h("button", { class: `chip${v === val ? " on" : ""}`, "aria-pressed": String(v === val), title,
    onclick: () => { try { localStorage.setItem(PCV_KEY, val); } catch (e) { /* private window */ } renderLive(); } }, label);
  return h("span", { class: "row", style: "gap:4px", role: "group", "aria-label": "How to show the PCs" },
    b("pc", "By PC", "A section per PC: its GPUs, CPU and RAM, and the models running there"),
    b("all", "All together", "Every GPU in one row, each labelled with its PC"));
}
/** The head of a PC's section: its name, what it is, and what runs there now. */
function pcHead(pc, ix, P, L) {
  const running = (P.models || []).filter((m) => m.state !== "stopped" && ix.modelPlace(m.id).some((g) => g.pc === pc));
  const req = running.reduce((a, m) => a + (m.in_flight || 0), 0);
  const sys = pc.kind === "this" ? (L.cpu ? { cpu_percent: L.cpu.util, cores: L.cpu.cores, ram_used_gib: (L.cpu.mem_used_mb || 0) / 1024, ram_total_gib: (L.cpu.mem_total_mb || 0) / 1024 } : null) : pc.system;
  const what = pc.kind === "this" ? "runs Argos" : pc.kind === "peer" ? "its own Argos · peers mode"
    : `GPU node${pc.nodes.length > 1 ? "s" : ""} ${pc.nodes.map((n) => `${n.name}${n.backend ? ` (${n.backend})` : ""}${n.disabled ? " switched off" : ""}`).join(", ")}`;
  const tag = pc.kind === "this"
    ? h("button", { class: "pc-tag big", style: `--c:${pc.color}`, title: "Click to name this PC (it shows on every label here)", "aria-label": `${pc.label}: rename this PC`, onclick: renameThisPc }, pc.label)
    : h("span", { class: "pc-tag big", style: `--c:${pc.color}` }, pc.label);
  return h("div", { class: "pc-head" }, tag,
    h("span", { class: "muted" }, what),
    h("span", { class: "spacer" }),
    sys && sys.cpu_percent != null ? h("span", { class: "muted", title: "the whole PC: CPU busy, RAM in use" },
      `CPU ${num(sys.cpu_percent, 0)}%${sys.cores ? ` of ${sys.cores} cores` : ""}${sys.ram_total_gib ? ` · RAM ${num(sys.ram_used_gib || 0, 1)} / ${num(sys.ram_total_gib, 0)} GiB` : ""}`) : null,
    h("span", { class: `pill ${running.length ? "ok" : ""}` }, `${running.length} model${running.length === 1 ? "" : "s"} running`),
    req ? h("span", { class: "pill warn" }, `${req} request${req === 1 ? "" : "s"} now`) : null);
}
/** Name the PC this Argos runs on ("RaidLab"); empty goes back to "This PC". Kept with the GPU names. */
async function renameThisPc() {
  const cur = (SC.live && SC.live.machines && SC.live.machines.this && SC.live.machines.this.name) || "";
  const name = prompt("Name for this PC (empty: back to “This PC”)", cur);
  if (name === null) return;
  try { await api("PUT", "/api/gpu/names", { names: { "@this": name.trim() } }); loadLive(true); } catch (e) { fail(e); }
}
/** A peer's cards, as its own Argos last reported them: it schedules them itself, so there is no plan to show. */
function peerBars(pc) {
  if (!pc.gpus.length) return h("p", { class: "hint", style: "margin:4px 0 0" }, "No readings from its Argos in the last 30 s. Is it on, and is its key right on the Nodes page?");
  return h("div", { class: "gpu-cards" }, pc.gpus.map((g) => h("div", { class: "gpu-card", style: `--c:${pc.color}` },
    h("div", { class: "head" }, h("b", {}, `GPU ${g.id}`), h("span", { class: "muted" }, shortGpu(g.name)), h("span", { class: "spacer" }),
      g.util != null ? h("span", { class: "pill" }, `${num(g.util, 0)}% busy`) : null),
    h("div", { class: "vbar", title: `${num(g.used_gib)} of ${num(g.total_gib)} GiB in use` },
      h("i", { style: `width:${g.total_gib ? Math.min(100, (g.used_gib / g.total_gib) * 100) : 0}%; background:${pc.color}` })),
    h("div", { class: "hint", style: "margin:8px 0 0" }, `${num(g.used_gib)} / ${num(g.total_gib)} GiB in use · its own Argos plans this card`))));
}

/** One bar per GPU: a segment per model, sized by the VRAM it holds there. cards: [{id, cap_gib, used_gib, models}]
 *  ix (pcIndex) labels each card with its PC; showPc puts the PC's tag on the card too (All together). */
function cardBars(cards, usage, real = {}, ix = null, showPc = false, action = null) {
  return h("div", { class: "gpu-cards" }, cards.map((c) => {
    const parts = c.models.map((m) => ({ id: m, gib: usage(m, c) })).filter((p) => p.gib > 0);
    // VRAM held by something other than Argos's models (another app), read live by the engine; the pool plans around it
    const live = c.live_used_gib ?? (real && real[c.id]);
    // an engine that does not read the cards itself: what the GPU reports beyond the models Argos placed
    const otherGib = c.other_gib ?? (live != null && c.id !== "pool" ? Math.max(live - c.used_gib, 0) : 0);
    const other = otherGib >= 0.25 ? otherGib : 0;
    const OTHER = "repeating-linear-gradient(45deg, var(--muted, #888) 0 4px, transparent 4px 8px)";
    const free = c.free_gib ?? Math.max(c.cap_gib - c.used_gib - other, 0);
    // Say each part by name. "0 / 31 GiB · in use 29" read as a contradiction when another app held the 29.
    const pc = ix && c.id !== "pool" ? ix.cardPc(c.id) : null;
    const nums = h("div", { class: "card-nums", title: `Argos's models (planned) · other apps · free for Argos, of ${num(c.cap_gib)} GiB the pool may use`
        + (live != null ? `\nThe card reports ${num(live)} GiB in use now, by Argos and anything else.` : "") },
      `Argos ${num(c.used_gib)}`, other ? ` · other ${num(other)}` : null, ` · free ${num(free)} of ${num(c.cap_gib)} GiB`);
    return h("div", { class: `gpu-card${pc && ix.many ? " pc-tinted" : ""}`, style: pc ? `--c:${pc.color}` : "" },
      showPc && pc ? h("div", { style: "margin-bottom:6px" }, pcTag(pc, `card ${c.id}`)) : null,
      h("div", { class: "head" },
        h("b", c.id === "pool" ? {} : { title: `the pool's id for this card: ${c.id}. Click to rename it.`, style: "cursor:pointer", onclick: () => renameGpu(c.id) },
          c.id === "pool" ? "Pool" : ix ? `${pc && !(showPc && ix.many) ? `${pc.short} ` : ""}${ix.cardName(c.id)}` : cardFull(c.id)),
        h("span", { class: "spacer" }),
        c.busy_pct != null ? h("span", { class: `pill ${c.busy ? "warn" : ""}`,
          title: c.busy ? `Other work keeps this card ${num(c.other_busy_pct, 0)}% busy while no Argos model on it is working. New models go to another GPU when one has room.`
            : `Compute in use now, by Argos and anything else. Other work: ${num(c.other_busy_pct ?? 0, 0)}%.` },
          c.busy ? `busy with other work ${num(c.other_busy_pct, 0)}%` : `${num(c.busy_pct, 0)}% busy`) : null,
        c.offline ? h("span", { class: "pill bad", title: "Taken offline on the Nodes page: Argos starts nothing on this GPU" }, "taken offline") : null,
        action ? action(c) : null),
      nums,
      h("div", { class: "vbar", title: `${num(free)} GiB free for Argos` },
        parts.map((p) => h("i", { "data-model": p.id, style: `width:${Math.min(100, (p.gib / c.cap_gib) * 100)}%; background:${segColor(p.id)}`, title: `${mname(p.id)}: ${num(p.gib)} GiB\n${p.id}\nRight-click: the model's menu` })),
        other ? h("i", { style: `width:${Math.min(100, (other / c.cap_gib) * 100)}%; background:${OTHER}`,
          title: `other apps: ${num(other)} GiB in use on this card that is not an Argos model (see GPU processes). Argos plans around it.` }) : null),
      parts.length || other ? h("div", { class: "vbar-legend" }, parts.map((p) => h("span", { "data-model": p.id, style: `--c:${segColor(p.id)}`, title: `${p.id}\nRight-click: the model's menu` }, `${mname(p.id)} ${num(p.gib)}`)),
        other ? h("span", { style: "--c:var(--muted, #888)", title: "not started by Argos: another container or app" }, `other apps ${num(other)}`) : null,
        other && !c.node ? h("button", { class: "link-btn", title: "Open the monitor on rocm-smi --showpids: which processes hold this card",
          onclick: () => toggleSysmon(true, "rocm-smi") }, "who?") : null)
        : h("div", { class: "hint", style: "margin:8px 0 0" }, c.offline ? "Argos puts nothing here" : "empty"));
  }));
}

// ----- data ------------------------------------------------------------------------------
async function loadSchedule() {
  try {
    SC.data = await api("GET", "/api/schedule");
    if (!SC.dirty) syncPlanForm();
    renderSchedule();
  } catch (e) { fail(e); }
}
function syncPlanForm() {
  const p = SC.data.plan;
  SC.plan = { enabled: p.enabled, cards: p.cards.join(", "), reserve: !!p.reserve, reserve_gib: p.reserve_gib, buffer_gib: p.buffer_gib ?? 1, buffer_percent: p.buffer_percent ?? 10, protect_seconds: p.protect_seconds, protect_waits: p.protect_waits !== false,
    protect_wait_s: p.protect_wait_s ?? 15, max_wait_s: p.max_wait_s ?? 60,
    placement: p.placement, idle_unload_min: p.idle_unload_min ?? 30,
    answer_first_min_tokens: p.answer_first_min_tokens ?? 4000, answer_first_max_wait_s: p.answer_first_max_wait_s ?? 300,
    share_guard: !!p.share_guard, share_guard_slowdown: p.share_guard_slowdown ?? 50, share_guard_max_wait_s: p.share_guard_max_wait_s ?? 120,
    busy_guard: p.busy_guard !== false, busy_guard_percent: p.busy_guard_percent ?? 50,
    dip_guard: p.dip_guard !== false, dip_guard_percent: p.dip_guard_percent ?? 50, dip_guard_min_chats: p.dip_guard_min_chats ?? 1,
    dip_guard_max_wait_s: p.dip_guard_max_wait_s ?? 60,
    hold_back: p.hold_back !== false, hold_back_temp_c: p.hold_back_temp_c ?? 80, hold_back_cpu_percent: p.hold_back_cpu_percent ?? 90,
    hold_back_ram_percent: p.hold_back_ram_percent ?? 92,
    auto_hold: !!p.auto_hold, auto_hot_requests: p.auto_hot_requests ?? 5, auto_hot_minutes: p.auto_hot_minutes ?? 10,
    auto_idle_s: p.auto_idle_s ?? 60, auto_give_up_s: p.auto_give_up_s ?? 300,
    timezone: p.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || "" };
  SC.rules = (p.rules || []).map((r) => ({ ...r, models: [...r.models], apps: r.apps.join(", ") }));
  SC.sizes = { ...p.sizes };
  SC.persistent = new Set(p.persistent);
  SC.answerFirst = new Set(p.answer_first || []);
  SC.oneAtATime = new Set(p.one_at_a_time || []);
}
const planBody = () => ({ ...SC.plan, persistent: [...SC.persistent], answer_first: [...SC.answerFirst], one_at_a_time: [...SC.oneAtATime], rules: SC.rules, sizes: SC.sizes });

let liveBusy = null;  // the refresh in flight: a slow one is not joined by another every tick
async function loadLive(force = false) {
  if (liveBusy && !force) return liveBusy;
  const t0 = performance.now();
  liveBusy = (async () => { try {
    const [live, slots, guard, now] = await Promise.all([api("GET", `/api/schedule/live?requests=${Math.max(reqShow(), 1)}`),
      api("GET", "/api/slots").catch(() => ({ models: [] })), api("GET", "/api/guard").catch(() => null),
      api("GET", "/api/slots/live").catch(() => ({ models: [] }))]);
    SC.live = live; SC.slots = slots.models || []; SC.guard = guard; SC.slotsNow = now.models || [];
    SC.live.refresh_s = (performance.now() - t0) / 1000;
  } catch (e) { SC.live = { connected: false, error: e.message, pool: null, refresh_s: (performance.now() - t0) / 1000 }; }
  if (S.view === "schedule" && SC.pane === "live") renderLive();
  refreshScheduleNav(); })();
  try { await liveBusy; } finally { liveBusy = null; }
}
/** "updated just now · 0.4 s": how old the Live data is and how long it took to fetch, the slowest part on hover. */
function liveFreshness(L) {
  const took = L.took || {};
  const parts = Object.entries(took).filter(([k]) => k !== "total").sort((a, b) => b[1] - a[1]);
  const slow = (L.refresh_s || 0) > 5;
  return h("span", { class: `hint${slow ? " warn-text" : ""}`, style: "margin:0",
    title: `This refresh took ${num(L.refresh_s || 0, 1)} s in the browser${took.total != null ? `, ${num(took.total, 1)} s on the server` : ""}.${parts.length ? `\nSlowest: ${parts.slice(0, 3).map(([k, v]) => `${k} ${num(v, 2)} s`).join(", ")}` : ""}` },
    `updated ${ago(L.at)} · ${num(L.refresh_s || 0, 1)} s${slow && parts.length ? ` (slow: ${parts[0][0]})` : ""}`);
}
function refreshScheduleNav() {
  const P = SC.live && SC.live.connected && SC.live.pool;
  fill($("#navSchedule"), P && P.enabled ? h("span", { class: "dot on", title: "the pool router is running" }) : null);
}
async function savePlan(msg = "Saved the plan.") {
  try {
    SC.data = await api("PUT", "/api/schedule", planBody());
    SC.dirty = false;
    syncPlanForm();
    renderSchedule();
    toast(msg, "ok");
  } catch (e) { fail(e); }
}

function renderSchedule() {
  if (!SC.data) return;
  renderPlan();
  renderSim();
}

// ----- requests: what the GPUs are working on --------------------------------------------
// The engine's newest requests, as llama-swap's Activity page shows them: chat, embeddings, benchmarks, audio,
// whoever sent them, with the context that went in and what came out. Shown on Schedule -> Live and, with a
// toggle, under the GPU charts in Usage.
const REQ_KIND = [[/chat\/completions/, "chat"], [/embeddings/, "embeddings"], [/^\/(v1\/)?completions?$/, "completion"],
  [/transcriptions/, "transcribe"], [/speech/, "speech"], [/rerank/, "rerank"], [/responses/, "responses"], [/messages/, "messages"],
  [/infill/, "infill"], [/images|sdapi/, "image"]];
const reqKind = (path) => (REQ_KIND.find(([re]) => re.test(path || "")) || [null, path || DASH])[1];
// when each request was first seen, so one that just arrived stays lit for a few refreshes
const seenReq = { primed: false, at: new Map() };
const runClock = (ms) => (ms < 60000 ? `${num(ms / 1000, 1)} s` : `${Math.floor(ms / 60000)}m ${String(Math.floor(ms / 1000) % 60).padStart(2, "0")}s`);
const bytesShort = (b) => (b < 1024 ? `${b} B` : b < 1048576 ? `${num(b / 1024, 1)} KB` : `${num(b / 1048576, 1)} MB`);
// one clock for every running request on the page, between refreshes
setInterval(() => {
  for (const el of document.querySelectorAll("[data-run-start]")) el.textContent = runClock(Date.now() - Number(el.dataset.runStart));
}, 500);
/** What a person can do to a running request: cancel it; hold one still waiting (so it unloads nothing) or release
 *  it; send a waiting one on now (Go next: past a hold, the one-at-a-time line or a protected model). */
function reqActions(r, working) {
  const act = (action, done) => async (e) => {
    e.target.disabled = true;
    try { await api("POST", `/api/requests/${encodeURIComponent(r.id)}/${action}`); toast(done, "ok"); loadLive(); }
    catch (err) { e.target.disabled = false; fail(err); }
  };
  const held = /^held/.test(r.held || "");
  const b = (label, title, run, cls = "ghost") => h("button", { class: `btn sm ${cls}`, style: "margin-left:6px", title, onclick: run }, label);
  return h("span", { class: "nowrap" },
    r.held ? b("Go next", "Send it now: to the front of the line, past a hold, or past a model that is only protected (that model unloads)", act("next", "It goes next.")) : null,
    !working ? (held ? b("Release", "Let it go on as it would have: it may unload a model that is idle", act("release", "Released."))
      : b("Hold", "Keep it waiting: it will not make any model unload. A loaded model with room still serves it.", act("hold", "Held: it will not unload anything."))) : null,
    b("Cancel", "Stop this request: the client gets an error, and the model stops working on it", async (e) => {
      if (!(await confirmBox(`Cancel this ${r.model || ""} request? The client (${r.src || "?"}) gets an error.`, "Cancel request"))) return;
      act("cancel", "Cancelled.")(e);
    }, "danger"));
}

/** The Runs on cell of a request: where it ran (filed by the engine), or for one still running, where its model is.
 *  A request from before the engine filed it shows where its model is now, marked so. */
function reqWhere(r, model) {
  const ix = LIVEPC;
  if (!ix) return h("td", { class: "muted" }, DASH);
  if (r && r.cards) return h("td", {}, placeCell(ix.placeOf(r.cards, model), ix, { title: `ran on ${r.cards === "cpu" ? "the CPU" : `card ${r.cards}`}` }));
  const now = ix.modelPlace(model);
  if (!r) return h("td", {}, placeCell(now, ix, { none: "not placed yet" }));
  return h("td", { class: "faded" }, placeCell(now, ix, { title: "This engine did not file where the request ran (it is older than the builder, or the model was not loaded). Shown: where its model is now." }));
}
/** Which PC's requests the card lists, "*" for every PC; remembered per browser. */
const REQ_PC_KEY = "argos.requests.pc";
const reqPc = () => { try { return localStorage.getItem(REQ_PC_KEY) || "*"; } catch (e) { return "*"; } };
function reqOnPc(r, model, pick) {
  if (pick === "*" || !LIVEPC) return true;
  const where = r && r.cards ? LIVEPC.placeOf(r.cards, model) : LIVEPC.modelPlace(model);
  return where.some((g) => g.pc.key === pick);
}
// how many finished requests the Requests card lists (0: only the ones running); remembered per browser
const REQ_SHOW = [[0, "running only"], [5, "5"], [10, "10"], [25, "25"], [50, "50"], [100, "100"]];
const reqShow = () => { try { const v = localStorage.getItem("argos.requests.show"); return v == null ? 25 : Number(v); } catch (e) { return 25; } };
function requestsCard(rows, inFlight, opts = {}) {
  const args = [rows, inFlight, opts];
  const pick = LIVEPC && LIVEPC.many && !opts.noPc ? reqPc() : "*";
  rows = (rows || []).filter((r) => reqOnPc(r, r.model, pick)).slice(0, reqShow());
  const now = Date.now();
  for (const r of rows) if (!seenReq.at.has(r.source_id)) seenReq.at.set(r.source_id, seenReq.primed ? now : 0);
  seenReq.primed = true;
  if (seenReq.at.size > 500) seenReq.at = new Map([...seenReq.at].slice(-200));
  const fresh = (r) => now - (seenReq.at.get(r.source_id) || 0) < 6000;
  const running = Object.entries(inFlight || {}).filter(([, n]) => n > 0);
  // requests still running sit on top with a clock that counts up, so a long prompt shows while it works
  // Each request the engine is serving is matched to a llama-server slot of its model, oldest to oldest: a slot
  // reads the request's prompt (prefill), then generates its answer. Two chats on one model are two slots. A
  // request with no slot free waits; a busy slot with no request here came from a client that skipped Argos
  // (or hung up while the model kept working). The engine lists running requests oldest first.
  const slotsOf = opts.slots || {};
  const slotFor = {}, used = {};
  for (const r of opts.running || []) {
    if (r.held) continue; // still in Argos, not in a slot
    const free = (slotsOf[r.model] || []).filter((s) => !(used[r.model] || new Set()).has(s.id));
    if (free.length) { slotFor[r.id] = free[0]; (used[r.model] = used[r.model] || new Set()).add(free[0].id); }
  }
  const slotLabel = (s) => (s.phase === "prefill"
    ? [s.total ? `prefill ${pct(s.progress)}` : "prefill", `slot ${s.id} is reading this prompt${s.total ? `: ${num(s.tokens, 0)} of ${num(s.total, 0)} tokens at ${num(s.tokens_per_second, 0)} t/s` : ""}`]
    : [`generating${s.generated ? ` ${num(s.generated, 0)}` : ""}`, `slot ${s.id} is writing the answer: ${num(s.generated || 0, 0)} tokens so far, ${num(s.gen_tokens_per_second || 0, 1)} t/s now`]);
  const status = (r) => {
    // the engine says why a request waits: held by a person, or queued for a model to load or a protected one
    if (r.held) return [/^held/.test(r.held) ? "held" : "waiting", r.held];
    const s = slotFor[r.id];
    if (s) return slotLabel(s);
    if (r.resp_bytes) return ["generating", "sending its answer"];
    if ((slotsOf[r.model] || []).length) return ["waiting", `every slot of ${mname(r.model)} is busy; this one starts when one frees up`];
    return ["prompt", "reading the prompt; nothing sent back yet"];
  };
  // busy slots no request of ours accounts for
  const orphans = Object.entries(slotsOf).flatMap(([model, list]) => list.filter((s) => !(used[model] || new Set()).has(s.id)).map((s) => ({ model, s })));
  // a client that hung up on this model since the slot started: the slot is still working for it (llama-server
  // notices only when it starts to send the answer)
  const goneFor = (model, s) => (opts.gone || []).filter((g) => g.model === model && Date.parse(g.at) >= Date.parse(s.started) - 2000).slice(-1)[0];
  const orphanRows = orphans.filter(({ model }) => reqOnPc(null, model, pick)).map(({ model, s }) => { const g = goneFor(model, s); return h("tr", { class: "req-running" },
    h("td", { class: "muted" }, "now"), h("td", { class: "strong", title: model }, mname(model)), reqWhere(null, model), h("td", {}, DASH),
    g ? h("td", { title: `${g.src} hung up ${ago(Date.parse(g.at) / 1000)} while this slot was ${s.phase === "prefill" ? "reading its prompt" : "answering"}. llama-server only notices once it starts sending the answer, so the slot keeps working for nobody until then. Its client probably timed out: raise its request timeout.` },
      h("span", { class: "pill bad" }, "client gone"), h("div", { class: "muted mono-sm" }, g.src))
      : h("td", { class: "muted", title: "Argos is not serving a request for this slot: a client sent it straight to the llama-server port, bypassing Argos" }, "not through Argos"),
    h("td", { class: "num" }, s.total ? num(s.total, 0) : DASH), h("td", { class: "num" }, s.generated ? num(s.generated, 0) : DASH),
    h("td", { class: "num" }, s.tokens_per_second ? num(s.tokens_per_second, 0) : DASH), h("td", { class: "num" }, s.gen_tokens_per_second ? num(s.gen_tokens_per_second, 1) : DASH),
    h("td", { class: "num", "data-run-start": String(Date.parse(s.started) - CLOCK_SKEW * 1000) }, runClock(serverNow() * 1000 - Date.parse(s.started))),
    h("td", { class: "nowrap" }, (([label, why]) => h("span", { class: "pill warn", title: why }, g ? `${label} for nobody` : label))(slotLabel(s)), h("span", { class: "muted mono-sm", style: "margin-left:6px" }, `slot ${s.id}`))); });
  const live = (opts.running || []).filter((r) => reqOnPc(null, r.model, pick)).map((r) => h("tr", { class: "req-running" },
    h("td", { class: "muted" }, "now"),
    h("td", { class: "strong", title: r.model || "" }, r.model ? mname(r.model) : DASH), reqWhere(null, r.model), h("td", {}, reqKind(r.path)), h("td", { class: "muted" }, r.src || DASH),
    h("td", { class: "num", title: "the prompt's length, once its slot reports it" }, slotFor[r.id]?.total ? num(slotFor[r.id].total, 0) : DASH),
    h("td", { class: "num", title: "tokens of the answer so far (or bytes sent back)" }, slotFor[r.id]?.generated ? num(slotFor[r.id].generated, 0) : r.resp_bytes ? bytesShort(r.resp_bytes) : DASH),
    slotFor[r.id]?.tokens_per_second ? prefillCell(slotFor[r.id].tokens_per_second, slotFor[r.id].high_tokens_per_second, slotFor[r.id].low_tokens_per_second)
      : h("td", { class: "num" }, DASH),
    h("td", { class: "num" }, slotFor[r.id]?.gen_tokens_per_second ? num(slotFor[r.id].gen_tokens_per_second, 1) : DASH),
    h("td", { class: "num", "data-run-start": String(Date.now() - (r.elapsed_ms || 0)) }, runClock(r.elapsed_ms || 0)),
    h("td", { class: "nowrap" }, (([label, why]) => h("span", { class: `pill ${label === "waiting" || label === "held" ? "" : "warn"}`, title: why }, label))(status(r)),
      slotFor[r.id] ? h("span", { class: "muted mono-sm", style: "margin-left:6px" }, `slot ${slotFor[r.id].id}`) : null,
      reqActions(r, !!slotFor[r.id]))));
  live.push(...orphanRows);
  const table = rows.length || live.length ? h("div", { class: "table-wrap" }, h("table", { class: "dense" },
    h("thead", {}, h("tr", {}, ["When", "Model", "Runs on", "Kind", "From", "Context in", "Out", "Prompt t/s", "Gen t/s", "Time", "Status"]
      .map((x, i) => h("th", { class: i >= 5 && i <= 9 ? "num" : "" }, x)))),
    h("tbody", {}, live, rows.map((r) => {
      // a failed request processed nothing: its zeros mean "none", not a measurement
      const failed = r.status >= 400 || !!r.error;
      const n = (v, d) => (v == null || (failed && !v) ? DASH : num(v, d));
      return h("tr", { class: fresh(r) ? "req-new" : "" },
      h("td", { class: "muted", title: new Date(r.ts * 1000).toLocaleString() }, ago(r.ts)),
      h("td", { class: "strong", title: r.model || "" }, r.model ? mname(r.model) : DASH), reqWhere(r, r.model), h("td", {}, reqKind(r.path)), h("td", { class: "muted", title: r.client ? `app: ${r.client}` : "" }, r.src || DASH, r.client ? h("div", { class: "mono-sm" }, r.client) : null),
      h("td", { class: "num" }, n(r.input_tokens, 0)),
      h("td", { class: "num" }, n(r.output_tokens, 0)),
      failed ? h("td", { class: "num" }, DASH) : prefillCell(r.prompt_per_second, r.prefill_high_tps, r.prefill_low_tps),
      h("td", { class: "num" }, n(r.tokens_per_second, 1)),
      h("td", { class: "num" }, r.duration_ms == null ? DASH : r.duration_ms < 1000 ? `${num(r.duration_ms, 0)} ms` : `${num(r.duration_ms / 1000, 1)} s`),
      h("td", {}, r.status >= 400 || r.error ? h("span", { class: "pill bad", title: r.error || "" }, String(r.status || "error"))
        : r.status ? h("span", { class: "pill ok" }, String(r.status)) : DASH));
    }))))
    : h("div", { class: "empty" }, "No requests yet. Chat, embeddings, a benchmark or a transcription through the engine shows up here as soon as it starts.");
  // with more than one PC: list every PC's requests, or one PC's
  const pcPicker = pick !== "*" || (LIVEPC && LIVEPC.many && !opts.noPc) ? h("span", { class: "row", style: "gap:4px;margin-right:10px", role: "group", "aria-label": "Which PC's requests" },
    [{ key: "*", short: "Every PC" }, ...LIVEPC.list].map((pc) => h("button", { class: `chip${pick === pc.key ? " on" : ""}`, "aria-pressed": String(pick === pc.key),
      style: pc.color ? `--c:${pc.color}` : "", title: pc.key === "*" ? "every PC's requests" : `only requests that ran on ${pc.label}`,
      onclick: () => { try { localStorage.setItem(REQ_PC_KEY, pc.key); } catch (e) { /* private window */ } card.replaceWith(requestsCard(...args)); } }, pc.short))) : null;
  const show = h("select", { "aria-label": "How many to show", title: "How many finished requests to list; the running ones are always shown", style: "width:auto" },
    REQ_SHOW.map(([v, l]) => h("option", { value: String(v), selected: v === reqShow() }, l)));
  const card = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Requests"),
    running.length ? h("span", { class: "row", style: "gap:6px;margin-left:10px" },
      running.map(([m, n]) => { const where = LIVEPC ? LIVEPC.modelPlace(m) : [];
        return h("span", { class: "pill warn", title: `${m}\nrequests the GPU is working on now` }, `${mname(m)} · ${n} running`,
          where.length && LIVEPC.many ? ` on ${where.map((g) => g.pc.short).join(" + ")}` : ""); })) : null,
    h("span", { class: "spacer" }), pcPicker, h("span", { class: "hint" }, opts.hint || "newest first · live from the engine"),
    h("label", { class: "row", style: "gap:6px;margin-left:10px" }, h("span", { class: "hint", style: "margin:0" }, "Show"), show)), table);
  show.onchange = () => {
    try { localStorage.setItem("argos.requests.show", show.value); } catch (e) { /* private window */ }
    card.replaceWith(requestsCard(...args));  // at once, from what is here; the next refresh fetches as many
  };
  return card;
}

// ----- live ------------------------------------------------------------------------------
// What a loaded model is doing with its requests: reading the prompt (prefill, from its llama-server log) or
// writing the answer. The scheduler holds declared decodes behind a prefill; this is where to watch it.
const pct = (f) => `${num(Math.min(Math.max(f || 0, 0), 1) * 100, 0)}%`;
function workPill(m) {
  const pills = (m.slots || []).map((sl) => sl.phase === "prefill"
    ? h("span", { class: "pill warn", title: `slot ${sl.id}: ${sl.total ? `${num(sl.tokens, 0)} of ${num(sl.total, 0)} prompt tokens` : "reading the prompt"}` }, sl.total ? `prefill ${pct(sl.progress)}` : "prefill")
    : h("span", { class: "pill ok", title: `slot ${sl.id}: ${num(sl.generated || 0, 0)} tokens of the answer so far, ${num(sl.gen_tokens_per_second || 0, 1)} t/s now` }, "generating"));
  if (!pills.length && m.prefill) pills.push(h("span", { class: "pill warn" }, m.prefill.total ? `prefill ${pct(m.prefill.progress)}` : "prefill"));
  if (!pills.length && m.in_flight && m.state === "ready") pills.push(h("span", { class: "pill ok", title: "answering: the prompt is read" }, "generating"));
  if (m.on_cpu) pills.push(h("span", { class: "pill", title: "It did not fit on the GPUs, so it runs on the CPU (cpu fallback) and holds no VRAM. Its next load goes back to the GPUs if they have room." }, "on CPU"));
  if (m.update_pending) pills.push(h("span", { class: "pill warn", title: `Its profile changed while it was busy (since ${new Date(m.update_pending).toLocaleTimeString()}). It restarts with the new settings once its requests are done; checked every 30 s.` }, "update waiting"));
  if (m.crash) pills.push(h("span", { class: "pill bad", title: `${m.crash.line}\n${m.crash.recent} crash(es) in the last 10 minutes${m.crash.blocked ? ". Requests no longer start it: fix its command, or Load it from ⋯ to try again." : ""}` },
    m.crash.blocked ? "crash loop: stopped" : `crashed${m.crash.recent > 1 ? ` ×${m.crash.recent}` : ""}`));
  return pills.length ? pills : null;
}
// How much each model slows beside the others on its GPUs, as the logs showed it: what the share guard acts on.
function sharingCard(models, plan) {
  const rows = models.flatMap((m) => (m.slowdowns || []).map((sd) => ({ m, sd })));
  if (!rows.length) return null;
  const guard = plan && plan.share_guard, keep = 1 - ((plan && plan.share_guard_slowdown) || 50) / 100;
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Sharing a GPU"), h("span", { class: "spacer" }),
    h("span", { class: "hint" }, `learned from the logs: answer speed alone, and beside another busy model on the same GPU${guard ? " · share guard on" : " · share guard off (Plan)"}`)),
  h("div", { class: "table-wrap" }, simpleTable(["Model", "Alone", "Beside", "Speed beside it", "Seen", ""], rows.map(({ m, sd }) => [
    h("span", { class: "strong" }, m.id), m.solo_tps ? `${num(m.solo_tps, 1)} t/s` : DASH, sd.beside,
    `${m.solo_tps ? `${num(m.solo_tps * sd.ratio, 1)} t/s · ` : ""}${pct(sd.ratio)} (−${num((1 - sd.ratio) * 100, 0)}%)`, `${sd.samples}×`,
    sd.ratio < keep ? h("span", { class: `pill ${guard ? "warn" : ""}`, title: guard ? `a request for ${mname(sd.beside)} waits while ${mname(m.id)} answers` : "turn the share guard on in Plan to hold it" }, guard ? `holds ${mname(sd.beside)}` : "would hold") : DASH]))));
}
// How fast each chat of a model answers with several at once, as the logs showed it: what the dip guard acts on.
function crowdCard(models, plan) {
  const rows = models.flatMap((m) => (m.crowds || []).map((c) => ({ m, c })));
  if (!rows.length) return null;
  const guard = !plan || plan.dip_guard !== false, keep = 1 - ((plan && plan.dip_guard_percent) || 50) / 100;
  const room = (m) => { const ok = (m.crowds || []).filter((c) => c.ratio >= keep).map((c) => c.chats); return ok.length ? Math.max(...ok) : 1; };
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Chats at once"), h("span", { class: "spacer" }),
    h("span", { class: "hint" }, `each chat's answer speed with several at once, learned from the logs${guard ? ` · dip guard on, keeps ${num(keep * 100, 0)}%` : " · dip guard off (Plan)"}`)),
  h("div", { class: "table-wrap" }, simpleTable(["Model", "Alone", "Chats", "Each chat", "All together", "Seen", ""], rows.map(({ m, c }) => [
    h("span", { class: "strong" }, m.id), m.solo_tps ? `${num(m.solo_tps, 1)} t/s` : DASH, `${c.chats}`,
    `${m.solo_tps ? `${num(m.solo_tps * c.ratio, 1)} t/s · ` : ""}${pct(c.ratio)} (−${num(Math.max(0, 1 - c.ratio) * 100, 0)}%)`,
    m.solo_tps ? `${num(m.solo_tps * c.ratio * c.chats, 1)} t/s` : DASH, `${c.samples}×`,
    c.ratio < keep ? h("span", { class: `pill ${guard ? "warn" : ""}`, title: guard ? `a new chat waits while ${mname(m.id)} has ${c.chats - 1}; it runs ${room(m)} at once` : "turn the dip guard on in Plan to hold it" }, guard ? `holds the ${c.chats}${c.chats === 2 ? "nd" : c.chats === 3 ? "rd" : "th"}` : "would hold") : DASH]))));
}
/** The CPU, once a model runs on it (CPU only, or fallen back from the GPUs): how busy it is, the RAM the models
 *  take beside everything else, and what each of them is doing. The readings are the whole machine's. */
/** What the assistant's embedder is doing, for its row: embedding now (how many texts, and why), or its last batch. */
function embedderPill(m, emb) {
  if (!emb || !emb.model || (emb.model !== m.id && emb.model.split("--")[0] !== m.id.split("--")[0])) return null;
  const when = { quiet: "embeds only in downtime", auto: "embeds in downtime on the CPU", search: "embeds only for a search" }[emb.embed_when] || "";
  if (emb.now) return h("span", { class: "pill warn", title: `${when}. Started ${ago(emb.now.since)}.` }, `embedding ${emb.now.texts} ${emb.now.why}`);
  if (emb.last) return h("span", { class: "muted mono-sm", title: `${when}. Took ${num(emb.last.seconds, 1)} s.` }, `last: ${emb.last.texts} text${emb.last.texts === 1 ? "" : "s"} ${emb.last.why}, ${ago(emb.last.at)}`);
  return h("span", { class: "muted mono-sm", title: when }, `assistant's embedder: nothing embedded since Argos started`);
}

function cpuCard(models, cpu, procs = {}, errors = {}, embedder = {}, pc = null) {
  if (!models.length && !cpu) return null;  // every PC with a reading shows its CPU and RAM, models or not
  const gibOf = (mb) => (mb || 0) / 1024;
  const total = cpu ? gibOf(cpu.mem_total_mb) : 0, used = cpu ? gibOf(cpu.mem_used_mb) : 0;
  // each model's own process when it was found (its RAM, the cores it keeps busy), else the planned size
  const parts = models.map((m) => ({ id: m.id, gib: (procs[m.id] && procs[m.id].rss_gib) || m.size_gib || 0 })).filter((p) => p.gib > 0);
  const theirs = parts.reduce((a, p) => a + p.gib, 0);
  const other = Math.max(used - theirs, 0);
  const util = cpu && cpu.util != null ? cpu.util : null;
  return h("div", { class: "gpu-cards", style: "margin-top:-4px" }, h("div", { class: `gpu-card${pc ? " pc-tinted" : ""}`, style: `grid-column:1/-1${pc ? `;--c:${pc.color}` : ""}` },
    h("div", { class: "head" }, pc ? pcTag(pc, "the models below run on this PC's CPU") : null, h("b", {}, pc ? "CPU and RAM" : "CPU"),
      h("span", { class: "spacer" }),
      h("span", { title: "the whole machine: busy share of every core, RAM in use, load average" },
        util != null ? `${num(util, 0)}% busy` : "busy: no reading yet",
        cpu && cpu.cores ? h("small", { class: "muted" }, ` · ${cpu.cores} cores${cpu.load1 != null ? ` · load ${num(cpu.load1, 1)}` : ""}`) : null)),
    h("div", { class: "vbar", title: `${num(util || 0, 0)}% of the CPU is busy` },
      h("i", { style: `width:${Math.min(100, util || 0)}%; background:var(--yellow, #e5c07b)` })),
    total ? [h("div", { class: "head", style: "margin-top:8px" }, h("span", { class: "muted" }, "RAM"),
      h("span", {}, `${num(used, 1)} / ${num(total, 0)} GiB`, cpu.swap_used_mb ? h("small", { class: "muted", title: "swap in use: the machine is short of RAM, and a model in swap is very slow" }, ` · swap ${num(gibOf(cpu.swap_used_mb), 1)}`) : null)),
      h("div", { class: "vbar", title: `${num(Math.max(total - used, 0), 1)} GiB free` },
        parts.map((p) => h("i", { style: `width:${Math.min(100, (p.gib / total) * 100)}%; background:${segColor(p.id)}`, title: `${mname(p.id)}: about ${num(p.gib)} GiB\n${p.id}` })),
        other ? h("i", { style: `width:${Math.min(100, (other / total) * 100)}%; background:repeating-linear-gradient(45deg, var(--muted, #888) 0 4px, transparent 4px 8px)`, title: `everything else: ${num(other, 1)} GiB` }) : null)] : null,
    !models.length ? h("p", { class: "hint", style: "margin:6px 0 0" }, "No model runs on this CPU now.") :
    h("div", { class: "table-wrap", style: "margin-top:8px" }, h("table", { class: "dense" },
      h("thead", {}, h("tr", {}, ["Model", "RAM (its own)", "CPU (its own)", "Planned", "Now"].map((x, i) => h("th", { class: i && i < 4 ? "num" : "" }, x)))),
      h("tbody", {}, models.map((m) => {
        const p = procs[m.id];
        const cores = p && p.cores != null ? p.cores : null;
        const share = cores != null && cpu && cpu.cores ? cores / cpu.cores * 100 : null;
        return h("tr", {},
          h("td", { class: "nowrap", title: m.id }, h("span", { class: "swatch", style: `--c:${segColor(m.id)}` }), h("span", { class: "strong" }, m.id)),
          h("td", { class: "num", title: p ? `resident memory of its llama-server (pid ${p.pid}${p.where !== "local" ? `, in the ${p.where} container` : ""})` : `its process was not found${errors[m.id] || errors["*"] ? `: ${errors[m.id] || errors["*"]}` : ""}. The planned size is the estimate.` },
            p ? `${num(p.rss_gib, 2)} GiB` : h("span", { class: "muted" }, DASH, errors[m.id] || errors["*"] ? " ⓘ" : "")),
          h("td", { class: "num", title: "cores its process kept busy since the last reading; 100% of one core = 1.0" },
            cores != null ? `${num(cores, 1)} cores${share != null ? ` · ${num(share, share < 10 ? 1 : 0)}% of the CPU` : ""}` : p ? "measuring…" : DASH),
          h("td", { class: "num muted", title: "the size the scheduler plans with (an estimate)" }, m.size_gib ? `~${num(m.size_gib)} GiB` : DASH),
          h("td", {}, h("div", { class: "row", style: "gap:6px; flex-wrap:wrap" }, workPill(m) || h("span", { class: "muted" }, "idle"), embedderPill(m, embedder))));
      })))),
    (() => { // why a model's own reading is missing, once, in words
      const why = [...new Set(models.filter((m) => !procs[m.id] && (errors[m.id] || errors["*"])).map((m) => errors[m.id] || errors["*"]))];
      return why.length ? h("p", { class: "hint", style: "margin:6px 0 0" }, `Its own RAM and CPU could not be read: ${why.join("; ")}`) : null;
    })()));
}

// A model that died: the line it died on, so nobody has to dig through the log for it.
function crashCard(models) {
  const hit = models.filter((m) => m.crash);
  if (!hit.length) return null;
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Crashes and failed starts"), h("span", { class: "spacer" }),
    h("span", { class: "hint" }, "kept until the model starts again, or Dismiss · 3 in 10 minutes and requests stop starting it; Load it from ⋯ to try again")),
  h("div", { class: "table-wrap" }, simpleTable(["Model", "When", "Times", "Died on", "", ""], hit.map((m) => [
    h("span", { class: "strong" }, m.id), ago(Date.parse(m.crash.at) / 1000), String(m.crash.recent),
    h("div", {}, h("code", { class: "mono-sm", style: "white-space:normal;word-break:break-all" }, m.crash.line),
      (m.crash.tail || []).length > 1 ? h("details", {}, h("summary", { class: "hint" }, "its last lines"),
        h("pre", { class: "pre mono-sm", style: "white-space:pre-wrap;margin:4px 0 0" }, m.crash.tail.join("\n"))) : null),
    m.crash.blocked ? h("span", { class: "pill bad", title: "requests for it get an error instead of starting it again" }, "not restarted") : h("span", { class: "pill warn" }, "restarts on the next request"),
    h("button", { class: "btn sm ghost", title: "Clear this note (the model is not started)", onclick: async () => {
      try { await api("POST", `/api/schedule/live/${encodeURIComponent(m.id)}/dismiss`); loadLive(); } catch (e) { fail(e); } } }, "Dismiss")]))));
}
function prefillCard(models) {
  const busy = models.flatMap((m) => (m.slots || []).map((sl) => ({ m, sl })));
  if (!busy.length) return null;
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Working now"), h("span", { class: "spacer" }),
    h("span", { class: "hint" }, "each llama-server slot busy with a request, from the model's log · two chats on one model are two slots")),
  h("div", { class: "table-wrap" }, simpleTable(["Model", "Runs on", "Slot", "Doing", "Progress", "Tokens", "Speed", "Running", "Left"], busy.map(({ m, sl }) => {
    const started = Date.parse(sl.started) - CLOCK_SKEW * 1000, pre = sl.phase === "prefill";  // in this browser's clock
    const left = pre && sl.tokens_per_second > 0 && sl.total ? (sl.total - sl.tokens) / sl.tokens_per_second : null;
    return [h("span", { class: "strong" }, m.id), LIVEPC ? placeCell(LIVEPC.modelPlace(m.id), LIVEPC) : DASH, String(sl.id),
      h("span", { class: `pill ${pre ? "warn" : "ok"}` }, pre ? "reading the prompt" : "generating"),
      pre ? h("span", { class: "meter" }, h("div", { class: "progress" }, h("i", { style: `width:${pct(sl.progress)}` })), pct(sl.progress)) : DASH,
      pre ? (sl.total ? `${num(sl.tokens, 0)} / ${num(sl.total, 0)}` : "starting") : `${num(sl.generated || 0, 0)} out`,
      pre ? (sl.tokens_per_second ? `${num(sl.tokens_per_second, 0)} t/s` : DASH) : `${num(sl.gen_tokens_per_second || 0, 1)} t/s`,
      h("span", { "data-run-start": String(started) }, runClock(Date.now() - started)),
      left == null ? DASH : `~${runClock(left * 1000)}`];
  }))));
}
// What each model's slots are doing this second: reading a prompt (with how far) or writing an answer (how fast).
// llama-server puts every busy slot in each step, so a slot reading a long prompt slows the answers next to it.
function chatsNowCard() {
  const rows = (SC.slotsNow || []).filter((m) => m.slots.length || m.parallel > 1);
  if (!rows.length) return null;
  const tps = (v) => (v ? `${num(v, v < 10 ? 1 : 0)} t/s` : DASH);
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Chats right now"), h("span", { class: "spacer" }),
      h("span", { class: "hint", style: "margin:0" }, "every busy slot, live: reading a prompt or writing an answer")),
    rows.map((m) => {
      const answering = m.slots.filter((x) => x.phase === "generating");
      const reading = m.slots.filter((x) => x.phase === "prefill");
      const speeds = answering.map((x) => x.gen_tokens_per_second).filter(Boolean);
      const spread = speeds.length > 1 ? Math.max(...speeds) / Math.max(Math.min(...speeds), 0.01) : 1;
      return h("div", { style: "margin:8px 0 12px" },
        h("div", { class: "row", style: "gap:8px;align-items:center" }, h("b", { class: "mono-sm", "data-model": m.model, title: `${m.model}\nRight-click: the model's menu` }, mname(m.model)),
          LIVEPC ? placeCell(LIVEPC.modelPlace(m.model), LIVEPC, { none: "" }) : null,
          h("span", { class: "chip" }, `${m.slots.length} of ${m.parallel} slot${m.parallel > 1 ? "s" : ""} busy`),
          m.answer_first ? h("span", { class: "chip", title: "A long new prompt waits while another chat on this model answers (Plan → answer first)" }, "answer first") : null,
          m.prefill_tps ? h("span", { class: "hint", style: "margin:0" }, `reads prompts at ~${num(m.prefill_tps, 0)} t/s`) : null,
          reading.length && answering.length ? h("span", { class: "pill warn", title: "A slot reading a prompt makes every step longer, so the answers next to it slow down until it is done." }, "a prompt is slowing the answers") : null,
          spread > 1.5 ? h("span", { class: "pill warn" }, `answers uneven (${num(spread, 1)}×)`) : null),
        m.slots.length ? h("div", { class: "stack", style: "gap:4px;margin-top:6px" }, m.slots.map((x) => {
          const isRead = x.phase === "prefill";
          const pct = isRead ? Math.round((x.progress || 0) * 100) : 100;
          return h("div", { style: "display:grid;grid-template-columns:7ch 11ch 1fr 26ch;gap:8px;align-items:center" },
            h("span", { class: "mono-sm" }, `ID ${x.id}`),
            h("span", { class: `pill ${isRead ? "warn" : "ok"}` }, isRead ? "reading" : "answering"),
            h("div", { style: "height:10px;border-radius:4px;background:var(--bg);overflow:hidden" },
              h("div", { style: `width:${pct}%;height:100%;background:${isRead ? "var(--warn)" : "var(--green)"};transition:width .3s` })),
            h("span", { class: "mono-sm nowrap", style: "text-align:right" }, isRead
              ? `${num(x.tokens || 0, 0)}${x.total ? ` / ${num(x.total, 0)}` : ""} tokens · ${tps(x.tokens_per_second)}`
              : `${num(x.generated || 0, 0)} tokens · ${tps(x.gen_tokens_per_second)}`));
        })) : h("div", { class: "muted mono-sm" }, "idle"));
    }));
}
/** The GPUs and CPU: a section per PC (By PC), or every card in one grid with its PC on it (All together). */
function machinesBlock(ix, P, L, cards, usage) {
  const cpuModels = P.models.filter((m) => m.on_cpu && m.state !== "stopped");
  // each PC's CPU and RAM: this one from its own reading, a GPU node's PC from its last heartbeat; and the
  // models on that PC's CPU (one started over SSH on codebox is on codebox's, not this PC's)
  const reading = (pc) => {
    if (pc.kind === "this") return L.cpu || null;
    const s = pc.system;
    return s ? { util: s.cpu_percent, cores: s.cores, load1: s.load1, mem_used_mb: (s.ram_used_gib || 0) * 1024,
      mem_total_mb: (s.ram_total_gib || 0) * 1024 } : null;
  };
  const cpuOf = (pc) => cpuCard(cpuModels.filter((m) => (ix.modelPlace(m.id)[0] || {}).pc === pc), reading(pc),
    L.procs || {}, L.proc_errors || {}, L.embedder || {}, ix.many ? pc : null);
  const cpu = () => ix.list.filter((pc) => pc.kind !== "peer").map(cpuOf);
  if (!ix.many) return [cardBars(cards, usage, L.real_gib, ix), cpu()];
  if (pcView() === "all") return [cardBars(cards, usage, L.real_gib, ix, true), cpu()];
  return ix.list.map((pc) => {
    const mine = cards.filter((c) => c.id !== "pool" && ix.cardPc(c.id) === pc);
    return h("section", { class: "pc-section", style: `--c:${pc.color}`, "aria-label": pc.label },
      pcHead(pc, ix, P, L),
      pc.kind === "peer" ? peerBars(pc)
        : mine.length ? cardBars(mine, usage, L.real_gib, ix)
        : h("p", { class: "hint", style: "margin:4px 0 8px" }, pc.kind === "node" ? (pc.online ? "Its cards are not in the pool: switched off on the Nodes page, or it has none." : "Offline: no heartbeat in the last 20 s. Models placed there move when they are next asked for.") : "No GPU in the pool on this PC."),
      pc.kind !== "peer" ? cpuOf(pc) : null);
  });
}
function renderLive() {
  const el = $("#scLive"), L = SC.live;
  bindLiveContextMenu(el);
  if (slidingIn(el)) return;  // the next tick draws it
  if (!L) return fill(el, h("div", { class: "empty" }, "Loading…"));
  if (!L.connected) {
    return fill(el, h("div", { class: "card" }, h("div", { class: "empty" }, h("b", {}, "Not connected."), h("br"), L.error || "",
      h("br"), "This view reads the engine's /api/pool once it is running.")));
  }
  const P = L.pool;
  const ix = LIVEPC = pcIndex(L, P && P.enabled ? P : null);
  if (!P.enabled) {
    return fill(el, h("div", { class: "card" }, h("div", { class: "empty" }, h("b", {}, `The engine is using the “${P.router || "group"}” router.`), h("br"),
      "Turn scheduling on in the Plan tab. The engine switches to the pool router when it reloads.")), chatsNowCard(), requestsCard(L.requests, {}, { running: L.running }));
  }
  for (const m of P.models) m.blocked = (L.blocked || []).includes(m.id);
  const byId = Object.fromEntries(P.models.map((m) => [m.id, m]));
  const running = P.models.filter((m) => m.state !== "stopped");
  // a model with no card of its own spreads over every card (llama.cpp's default split), as the engine counts it
  const usage = (id, c) => { const m = byId[id]; return m && m.size_gib ? m.size_gib / Math.max(m.cards.length || P.cards.length, 1) : c.cap_gib; };
  const cards = P.cards.length ? P.cards : [{ id: "pool", cap_gib: P.budget_gib, used_gib: running.reduce((a, m) => a + m.size_gib, 0), models: running.map((m) => m.id) }];
  const rows = P.models.slice().sort((a, b) => (a.state === "stopped") - (b.state === "stopped") || a.id.localeCompare(b.id));
  const table = h("table");
  renderTable(table, [
    { label: "Model", cell: (m) => h("td", { class: "cell-model", "data-model": m.id, title: `${m.id}\nRight-click: the model's menu` }, h("div", { class: "cell-main" }, h("span", { class: "swatch", style: `--c:${segColor(m.id)}` }), mname(m.id))) },
    { label: "Block", cell: (m) => h("td", { class: "actions" }, btn(m.blocked ? "Unblock" : "Block", () => blockModel(m), m.blocked ? "sm primary" : "sm")) },
    { label: "State", cell: (m) => h("div", { class: "row", style: "gap:6px;flex-wrap:nowrap" }, statePill(m.state), workPill(m),
      m.blocked ? h("span", { class: "pill bad", title: "Nothing may load it until you press Unblock" }, "blocked") : null) },
    { label: "Runner", cell: (m) => { const r = (L.runners || {})[m.id];
      return r ? h("span", { class: "chip", title: `${r.task || ""} · ${(r.device || "").toUpperCase()} · Engines → Others` }, `${r.runner}${r.device ? ` · ${r.device}` : ""}`)
        : h("span", { class: "chip", title: "llama-server, on the default server" }, "llama.cpp"); } },
    { label: "Runs on", cell: (m) => m.state === "stopped" ? h("span", { class: "muted" }, DASH)
      : placeCell(ix.modelPlace(m.id), ix, { none: "not placed", title: m.cards.length ? `cards ${m.cards.join(", ")}` : "" }) },
    { label: "Size", num: true, cell: (m) => m.size_known ? gib(m.size_gib) : h("span", { class: "pill warn", title: "no size: this model runs alone" }, "unknown") },
    { label: "In flight", num: true, cell: (m) => h("td", { class: "num nowrap", title: (m.slots || []).map((sl) => `slot ${sl.id}: ${sl.phase}`).join("\n") },
      m.in_flight || DASH, (m.slots || []).length ? h("div", { class: "cell-sub" }, `slot${m.slots.length > 1 ? "s" : ""} ${m.slots.map((sl) => sl.id).join(", ")}`) : null) },
    { label: "Last used", cell: (m) => (m.last_used ? ago(Date.parse(m.last_used) / 1000) : DASH) },
    { label: "Load time", num: true, cell: (m) => (m.load_seconds ? `${num(m.load_seconds, 0)}s` : DASH) },
    { label: "", cell: (m) => h("div", { class: "chips" }, m.persistent && h("span", { class: "chip" }, "kept loaded"),
      m.one_at_a_time && h("span", { class: "chip", title: "one request at a time; the rest wait in Argos, in order" }, "one at a time"),
      m.answer_first && h("span", { class: "chip", title: "a long new prompt waits while another chat on this model is answering" }, "answer first"), m.protected && h("span", { class: "chip", title: `Used in the last ${span(P.protect_seconds)}: ${P.protect_waits === false ? "it is evicted last when another model needs room" : "it stays loaded, and a request for another model that needs its room waits (Go next sends it anyway)"}. Ends on its own once the model sits idle that long.` }, "recently used")) },
    { label: "", cell: (m) => { const b = h("button", { class: "icon-btn ghost", title: "Load, unload, keep loaded, logs, edit", "aria-label": `Actions for ${mname(m.id)}` }, "⋯");
      b.addEventListener("click", () => liveMenu(b, m)); return h("td", { class: "actions" }, b); } },
  ], rows, { key: null }, "No models.");
  const swaps = P.swaps.length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Loading")),
    h("div", { class: "table-wrap" }, simpleTable(["Model", "Evicting", "Waiting requests", "Elapsed"],
      P.swaps.map((s) => [mname(s.model), s.evict.length ? s.evict.map(mname).join(", ") : DASH, s.waiters, `${num(s.elapsed_seconds, 0)}s`])))) : null;
  const queue = P.queue.length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Queue"),
    h("span", { class: "spacer" }), h("span", { class: "hint" }, "waiting for room, or for a busy model to finish")),
    h("div", { class: "table-wrap" }, simpleTable(["#", "Model", "Waited"], P.queue.map((q) => [q.position, mname(q.model), `${num(q.waited_seconds, 0)}s`])))) : null;
  // what the scheduler decided, newest first: each load says which models it pushed out and why
  const feed = (L.activity || []).filter((a) => !/^applied the scheduling plan/.test(a.message)).slice(0, 12);
  const activity = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "What the scheduler did"),
    h("span", { class: "spacer" }), h("span", { class: "hint" }, "newest first · loads, evictions, measured sizes")),
    feed.length ? h("div", { class: "table-wrap" }, simpleTable(["When", "What happened"],
      feed.map((a) => [ago(a.ts), h("span", { class: a.level === "info" ? "" : `pill ${a.level === "error" ? "bad" : "warn"}` }, a.message)])))
      : h("div", { class: "empty" }, "Nothing yet. Send a request to a model that is not loaded and the decision shows up here."));
  fill(el,
    chatsNowCard(),
    h("div", { class: "status-line" }, h("span", { class: "pill ok" }, "pool router"),
      h("span", { class: `pill ${P.placement ? "ok" : "warn"}`, title: P.placement ? "each model is placed on a card" : "no per-card sizes: planning by total VRAM" }, P.placement ? "placement on" : "placement off"),
      h("span", { class: "muted" }, `${num(P.budget_gib)} GiB usable · ${(() => { const pl = (SC.data && SC.data.plan) || {};
        if (pl.protect_waits === false) return `models used in the last ${span(P.protect_seconds)} are evicted last`;
        const gap = pl.protect_wait_s ?? 15, most = pl.max_wait_s ?? 60;
        return `an idle model keeps its room ${gap ? `${gap} s` : span(P.protect_seconds)} for its next prompt; another model's request waits ${most ? `${most} s at most` : "while it is used"}`; })()}`),
      h("span", { class: "spacer" }), ix.many ? pcViewSwitch() : null, liveFreshness(L)),
    machinesBlock(ix, P, L, cards, usage),
    guardCard(SC.guard),
    slotsCard(SC.slots || []),
    h("p", { class: "hint", style: "margin:-4px 0 12px" }, "Bars are the planned sizes the scheduler fits models by; “in use” is what the GPU reports. After a model loads once, Argos measures its real size and the plan uses that."),
    swaps, queue, crashCard(P.models), prefillCard(P.models), sharingCard(P.models, SC.data && SC.data.plan), crowdCard(P.models, SC.data && SC.data.plan),
    requestsCard(L.requests, Object.fromEntries(P.models.filter((m) => m.in_flight).map((m) => [m.id, m.in_flight])),
      { running: L.running, gone: L.gone || [], slots: Object.fromEntries(P.models.filter((m) => (m.slots || []).length).map((m) => [m.id, m.slots])) }),
    activity,
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Models")), h("div", { class: "table-wrap capped" }, table)));
}
function kvTable(rows) {
  return h("table", {}, h("tbody", {}, rows.map(([k, v]) => h("tr", {}, h("td", { class: "muted", style: "width:34%" }, k), h("td", {}, v)))));
}
function simpleTable(head, rows) {
  return h("table", {}, h("thead", {}, h("tr", {}, head.map((x) => h("th", {}, x)))),
    h("tbody", {}, rows.map((r) => h("tr", {}, r.map((c) => h("td", {}, c))))));
}

// ----- plan ------------------------------------------------------------------------------
function renderPlan() {
  const D = SC.data, P = SC.plan, el = $("#scPlan");
  const touch = () => { SC.dirty = true; head(); };
  // a number box with its unit; the hint says what it does in plain words
  const field = (label, key, unit, hint = "", attrs = {}) => {
    const input = h("input", { type: "number", value: P[key], spellcheck: "false", ...attrs });
    input.addEventListener("input", () => { P[key] = input.value; touch(); });
    return h("label", { class: "field" }, h("span", {}, label),
      h("span", { class: "row", style: "gap:6px;flex-wrap:nowrap" }, input, unit ? h("span", { class: "muted" }, unit) : null),
      hint ? h("span", { class: "muted mono-sm" }, hint) : null);
  };
  const toggle = (key, label, title = "", rerender = false) => {
    const c = h("input", { type: "checkbox", checked: !!P[key] });
    c.addEventListener("change", () => { P[key] = c.checked; touch(); if (rerender) renderPlan(); });
    return h("label", { class: "check wide", title }, c, label);
  };
  const more = (...kids) => h("details", { class: "plan-more" }, h("summary", { class: "muted" }, "More"), h("div", { class: "fields" }, ...kids));
  const section = (title, hint, ...kids) => h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, title)),
    hint ? h("p", { class: "hint" }, hint) : null, ...kids);

  // the save bar: what is unsaved, and whether the engine has the plan
  const headBox = h("div", { class: "row", style: "gap:8px;align-items:center" });
  const head = () => fill(headBox,
    SC.dirty ? h("span", { class: "pill warn" }, "unsaved changes") : appliedPill(D),
    Object.assign(btn("Defaults", () => {
      const d = D.defaults || {};
      Object.keys(d).forEach((k) => { if (k in SC.plan && k !== "enabled") SC.plan[k] = d[k]; });
      SC.dirty = true; renderPlan();
      toast("Every rule is back to its default; your model sizes and per-model settings stay. Save to use them.", "ok");
    }, "sm ghost", "refresh"), { title: "Every number on this page back to its default. Sizes and the per-model settings stay." }),
    btn("Save", () => savePlan(), "sm primary", "save"));
  head();

  // 1. how a GPU is picked: the PCs in order, from the Nodes page
  const N = SC.nodesInfo;
  if (N === undefined) { SC.nodesInfo = null; api("GET", "/api/nodes").then((d) => { SC.nodesInfo = d; renderPlan(); }).catch(() => { SC.nodesInfo = false; }); }
  const thisName = (SC.live && SC.live.machines && SC.live.machines.this && SC.live.machines.this.name) || "This PC";
  const pickLine = (() => {
    if (!N) return "Each model goes to the first PC in its list with room.";
    const prio = N.priority || {};
    const pcOf = (n) => (n.pc || (n.host && !/^[0-9a-f]{12}$/.test(n.host) ? n.host : n.name));
    const pcs = new Map([[thisName, prio.local || 0]]);
    for (const n of N.nodes || []) { const pc = pcOf(n); pcs.set(pc, Math.max(pcs.get(pc) ?? -99, prio[n.name] || 0)); }
    const order = [...pcs].sort((x, y) => y[1] - x[1]).map(([pc]) => pc);
    const def = (N.default_pick || []).includes("auto") ? "Models without a PC of their own" : "Models set to Any PC";
    return `${def} go to ${order.join(", then ")}: the first one with room, skipping a PC that is too hot or too busy (below). A model you pinned to a PC goes there.`;
  })();
  const pick = section("How Argos picks a GPU", null,
    h("p", { style: "margin:0 0 8px" }, pickLine),
    h("div", { class: "row", style: "gap:8px" }, btn("PC order and pins: Nodes page", () => show("cluster"), "sm ghost", "server"),
      h("span", { class: "muted mono-sm" }, "Within a PC: the card with the fewest models and the most free memory. A model too big for one card is split over the PC's cards.")));

  // 2. room on the GPUs
  const room = section("Room on the GPUs", "How much memory Argos keeps free, and the margin it adds to every size it estimates from a model's file. A measured size replaces the estimate.",
    h("div", { class: "fields" },
      toggle("reserve", "Keep VRAM free (reserve)", "Off: every card, on this PC and each node, offers all of its memory. What other apps use still counts.", true),
      P.reserve ? field("Keep free on each PC", "reserve_gib", "GiB", "for the driver, a desktop and caches growing; nodes keep their own ARGOS_NODE_RESERVE_GIB", { step: "0.5", min: "0" }) : null,
      field("Estimate margin", "buffer_gib", "GiB", "added to every estimate", { step: "0.25", min: "0" }),
      field("plus", "buffer_percent", "% of the weights", "", { step: "1", min: "0", max: "100" })),
    more(h("label", { class: "field wide" }, h("span", {}, "Card list (only to override what Argos finds)"),
      (() => { const i = h("input", { type: "text", value: P.cards, placeholder: "blank: found automatically on every PC" }); i.addEventListener("input", () => { P.cards = i.value; touch(); }); return i; })(),
      h("span", { class: "muted mono-sm" }, "GiB per card on this PC, numbered from 0. Leave it blank: the cards on every PC are found by themselves.")),
      (() => { const sel = h("select", {}, [["auto", "Place each model on a card"], ["off", "Plan by total VRAM only (no cards)"]].map(([v, l]) => h("option", { value: v }, l)));
        sel.value = P.placement; sel.addEventListener("change", () => { P.placement = sel.value; touch(); });
        return h("label", { class: "field" }, h("span", {}, "Placement"), sel); })()));

  // 3. heat and load (the engine's hold-back)
  const heat = section("Heat and load", "A PC is skipped for new models while one of its cards is this hot, or its CPU or RAM this busy, as long as another PC has room. When every PC is past a limit, the order above decides.",
    toggle("hold_back", "Skip a hot or overloaded PC"),
    P.hold_back ? h("div", { class: "fields" },
      field("Card temperature", "hold_back_temp_c", "°C", "edge temperature", { step: "1", min: "40", max: "110" }),
      field("CPU use", "hold_back_cpu_percent", "%", "the whole PC", { step: "5", min: "10", max: "100" }),
      field("RAM use", "hold_back_ram_percent", "%", "the whole PC", { step: "1", min: "10", max: "100" })) : null);

  // 4. keeping models loaded
  const keep = section("Keeping models loaded", "A model that was just used keeps its place for its next prompt. Another model's request waits for it a short while, then goes ahead.",
    h("div", { class: "fields" },
      field("A used model keeps its place for", "protect_seconds", "s", P.protect_waits ? "it is not unloaded for another model in this time" : "it is unloaded last in this time", { step: "30", min: "0" }),
      P.protect_waits ? field("Another model's request waits", "protect_wait_s", "s", "after the model's last prompt; 0 = the whole time above", { step: "5", min: "0" }) : null,
      P.protect_waits ? field("…but never longer than", "max_wait_s", "s", "then it goes next; 0 = no limit", { step: "15", min: "0" }) : null,
      field("Unload a model unused for", "idle_unload_min", "min", "0 = never", { step: "5", min: "0" })),
    more(toggle("protect_waits", "A request for another model waits instead of unloading a model used a moment ago",
      "Off: a just-used model is only the last one unloaded, and goes as soon as it is idle", true)));

  // 4a. auto mode
  const auto = section("Auto hold", "Argos decides by itself from how much each model is used. A busy model stays on its GPU: other work uses another GPU with room, or waits, and is told to try later if it waits too long. A quiet model is unloaded when something else needs the room, and its chats are saved first (needs --slot-save-path). Go next on Live overrides it.",
    toggle("auto_hold", "Hold busy models, swap out quiet ones", "", true),
    P.auto_hold ? h("div", { class: "fields" },
      field("Busy from", "auto_hot_requests", "requests", "low priority ones do not count", { step: "1", min: "1" }),
      field("…within", "auto_hot_minutes", "min", "", { step: "1", min: "1" }),
      field("A quiet model stays at least", "auto_idle_s", "s", "after its last request, or twice its load time (up to 5 min); replaces the wait above", { step: "15", min: "0" }),
      field("Turn a waiting request away after", "auto_give_up_s", "s", "it gets a 429; 0 = no limit, at most 540", { step: "30", min: "0", max: "540" })) : null);

  // 4b. schedule rules
  const bind = (rule, key, attrs) => {
    const check = attrs.type === "checkbox";
    const input = h("input", { spellcheck: "false", ...attrs, ...(check ? { checked: !!rule[key] } : { value: rule[key] || "" }) });
    input.addEventListener(check ? "change" : "input", () => { rule[key] = check ? input.checked : input.value; touch(); });
    return input;
  };
  const labelled = (label, input, hint) => h("label", { class: "field" }, h("span", {}, label), input, hint ? h("span", { class: "muted mono-sm" }, hint) : null);
  const ruleBox = (rule, i) => {
    const summary = h("summary", {});
    const count = () => fill(summary, rule.models.length ? `Models: ${rule.models.map(mname).join(", ")}` : "Models: any");
    count();
    const known = [...new Set([...D.rows.map((r) => r.id), ...rule.models])];
    return h("div", { class: "guard" },
      h("div", { class: "fields" }, labelled("Rule name", bind(rule, "name", { type: "text", placeholder: "e.g. long sessions" })),
        labelled("Apps", bind(rule, "apps", { type: "text", placeholder: "any" }), "API key or app names, comma separated")),
      h("details", { class: "plan-more" }, summary, h("div", { class: "stack" }, known.map((id) => {
        const c = h("input", { type: "checkbox", checked: rule.models.includes(id) });
        c.addEventListener("change", () => { rule.models = c.checked ? [...rule.models, id] : rule.models.filter((x) => x !== id); count(); touch(); });
        return h("label", { class: "check wide", title: id }, c, mname(id));
      }))),
      h("div", { class: "fields" },
        labelled("Stay on the GPU while in use (min)", bind(rule, "keep_minutes", { type: "number", min: "0", step: "5" }), "after the last request; 0 or blank = off"),
        h("label", { class: "check wide", title: "Needs --slot-save-path on the model" }, bind(rule, "save_context", { type: "checkbox" }), "Save chats around a swap"),
        labelled("Load only from", bind(rule, "from", { type: "text", placeholder: "any hour" }), "HH:MM"),
        labelled("to", bind(rule, "to", { type: "text", placeholder: "any hour" }), "HH:MM"),
        h("label", { class: "check wide" }, bind(rule, "low_priority_only", { type: "checkbox" }), "Hours hold only low-priority requests")),
      btn("Remove rule", () => { SC.rules.splice(i, 1); touch(); renderPlan(); }, "sm ghost", "x"));
  };
  const rulesCard = section("Schedule rules", "A rule picks models, apps or both, and says how their requests are treated. A model that stays on its GPU is not swapped out by a request no such rule covers: that request uses another GPU with room, or waits. Go next on Live overrides a rule.",
    ...SC.rules.map(ruleBox),
    SC.rules.length ? h("div", { class: "fields" }, labelled("Time zone for the hours", (() => { const i = h("input", { type: "text", value: P.timezone, spellcheck: "false" }); i.addEventListener("input", () => { P.timezone = i.value; touch(); }); return i; })(), "blank: the engine's clock, usually UTC")) : null,
    btn("Add rule", () => { SC.rules.push({ name: "", models: [], apps: "", keep_minutes: 30, save_context: false, from: "", to: "", low_priority_only: false }); touch(); renderPlan(); }, "sm ghost"));

  // 5. sharing a GPU: the guards, one switch and one number each
  const guard = (key, label, title, mainField, rest) => h("div", { class: "guard" }, toggle(key, label, title, true),
    P[key] ? h("div", { class: "fields" }, mainField) : null, P[key] && rest.length ? more(...rest) : null);
  const share = section("Sharing a GPU", "When two models or two chats share a GPU they slow each other down. Each of these holds a request back for a moment so the one already answering keeps its speed.",
    guard("dip_guard", "Keep chats fast: hold a new chat while a model's chats already answer much slower than one alone",
      "For models that answer several chats at once (--parallel 2 or more). Speeds are read from the model's log.",
      field("Allowed slowdown", "dip_guard_percent", "%", "lower keeps each chat fast, higher lets more run at once", { step: "5", min: "1", max: "99" }),
      [field("Always let in", "dip_guard_min_chats", "chats", "this many run together however slow", { step: "1", min: "1" }),
       field("Longest hold", "dip_guard_max_wait_s", "s", "then the chat goes anyway", { step: "10", min: "1" })]),
    guard("share_guard", "Keep models apart: hold a model's request while another model on the same GPU answers, if it slows that one down a lot",
      "Learned from the logs: each model's speed alone and beside each other model (Live → Sharing a GPU).",
      field("Slowdown that counts", "share_guard_slowdown", "%", "", { step: "5", min: "1", max: "99" }),
      [field("Longest hold", "share_guard_max_wait_s", "s", "then it goes anyway", { step: "30", min: "1" })]),
    guard("busy_guard", "Avoid busy cards: put a new model on a card another app keeps busy only when no other card has room",
      "Read live, only while no Argos model on the card is working.",
      field("Busy from", "busy_guard_percent", "%", "for about 20 s", { step: "5", min: "1", max: "100" }), []),
    h("div", { class: "guard" }, h("b", {}, "Answer first"), h("span", { class: "muted" }, ` · on for ${SC.answerFirst.size} model${SC.answerFirst.size === 1 ? "" : "s"} (each model's menu)`),
      more(field("Counts as a long prompt from", "answer_first_min_tokens", "tokens", "a shorter one goes straight in", { step: "500", min: "1" }),
        field("Longest hold", "answer_first_max_wait_s", "s", "then it goes anyway", { step: "30", min: "1" }))));

  // 6. model sizes: one size each, where it came from, and Measure
  const rows = D.rows.filter((r) => (!SC.onlyProfiles || r.kind === "profile") &&
    (!SC.filter || `${r.id} ${r.name}`.toLowerCase().includes(SC.filter.toLowerCase())));
  const table = h("table");
  const sizeInput = (r) => {
    const input = h("input", { type: "number", class: "size-input", min: "0", step: "0.5", value: SC.sizes[r.id] ?? "", placeholder: "auto", title: "Your own size. Blank: the measured size, else the estimate." });
    input.addEventListener("input", () => { const v = parseFloat(input.value); if (v > 0) SC.sizes[r.id] = v; else delete SC.sizes[r.id]; touch(); });
    return h("td", { class: "num" }, input);
  };
  const pool = (SC.live && SC.live.pool && SC.live.pool.models) || [];
  const where = (r) => { const m = pool.find((x) => x.id === r.id);
    if (!m || m.state === "stopped" || !LIVEPC) return h("span", { class: "muted" }, DASH);
    return placeCell(LIVEPC.modelPlace(r.id), LIVEPC, { none: DASH }); };
  const flags = (r) => [...SC.rules.filter((x) => x.models.includes(r.id)).map((x) => `rule: ${x.name || "unnamed"}`), SC.persistent.has(r.id) && "kept loaded", SC.oneAtATime.has(r.id) && "one at a time", SC.answerFirst.has(r.id) && "answer first"].filter(Boolean);
  renderTable(table, [
    { key: "name", label: "Model", sort: (r) => r.id, cell: (r) => h("td", { class: "cell-model", "data-model": r.id, title: `${r.id}\nRight-click: keep loaded, one at a time, answer first and the rest` },
      h("span", { class: "swatch", style: `--c:${segColor(r.id)}` }), mname(r.id),
      r.known === false ? h("span", { class: "pill warn", style: "margin-left:6px", title: "The engine has not listed it yet (it reloads its list every few seconds); the plan skips it until then." }, "not in the engine yet") : null,
      flags(r).length ? h("div", { class: "cell-sub" }, flags(r).join(" · ")) : null) },
    { label: "Running on", cell: (r) => h("td", {}, where(r)) },
    { key: "eff", label: "Size", num: true, sort: (r) => r.effective_gib, cell: (r) => r.effective_gib
      ? h("td", { class: "num nowrap", title: [r.estimate ? `estimate ${num(r.estimate.gib)} GiB: weights ${r.estimate.weights_gib} + KV cache ${r.estimate.kv_gib} + margin ${r.estimate.overhead_gib}` : "",
          r.measured ? `measured ${num(r.measured.gib)} GiB, ${ago(r.measured.at)}` : ""].filter(Boolean).join("\n") },
        gib(r.effective_gib), " ", h("span", { class: `pill ${r.source === "measured" ? "ok" : r.source === "plan" ? "warn" : ""}` }, { plan: "yours", measured: "measured", estimate: "estimate" }[r.source] || r.source))
      : r.missing ? h("span", { class: "pill bad", title: `The model file is not on disk:\n${r.path}` }, "file missing")
      : h("span", { class: "pill warn", title: "no size: it runs alone" }, "unknown") },
    { label: "Your size", num: true, cell: sizeInput },
    { label: "", cell: (r) => h("td", {}, h("div", { class: "row end" },
      r.measured && SC.sizes[r.id] != null && r.measured.gib !== SC.sizes[r.id] ? btn("Use measured", async () => { try { SC.data = await api("POST", `/api/schedule/measured/${encodeURIComponent(r.id)}/use`); syncPlanForm(); SC.dirty = false; renderSchedule(); } catch (e) { fail(e); } }, "sm ghost") : null,
      btn("Measure", () => startMeasure(r), "sm ghost", "gauge"))) },
  ], rows, SC.sort, "No models yet. Scan the Models folder or save a profile first.");
  const search = h("input", { type: "search", placeholder: "Filter models…", value: SC.filter, style: "width:220px" });
  search.addEventListener("input", debounce(() => { SC.filter = search.value; renderPlan(); }, 150));
  const only = h("input", { type: "checkbox", checked: SC.onlyProfiles });
  only.addEventListener("change", () => { SC.onlyProfiles = only.checked; renderPlan(); });
  const sizes = h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Model sizes"), h("span", { class: "spacer" }), search, h("label", { class: "check" }, only, "profiles only")),
    h("p", { class: "hint" }, "What each model needs on a GPU. Argos measures it every time a model loads; until then it estimates from the file. Type a size only to override both. Right-click a model for keep loaded, one at a time and answer first."),
    D.skipped.length ? h("p", { class: "hint" }, "Waiting for the engine to list ", D.skipped.join(", "), ".") : null,
    h("div", { class: "table-wrap capped" }, table));

  const off = !P.enabled ? h("div", { class: "card" }, h("p", { class: "hint", style: "margin:0" }, "Scheduling is off: the engine keeps its own router and nothing on this page applies."),
    toggle("enabled", "Use the pool router")) : null;
  bindLiveContextMenu(el);
  fill(el,
    h("div", { class: "plan-bar" }, h("h2", { style: "margin:0" }, "Plan"), h("span", { class: "muted" }, "how models share your GPUs"), h("span", { class: "spacer" }), headBox),
    off, pick, room, heat, keep, auto, rulesCard, share, sizes,
    h("details", { class: "card" }, h("summary", { class: "strong" }, "Advanced: the engine's settings file"),
      P.enabled ? toggle("enabled", "Use the pool router (off: the engine keeps its own router)") : null,
      h("div", { class: "row", style: "margin:8px 0" }, h("span", { class: "hint", style: "flex:1;margin:0" }, D.known_from
        ? "Model ids are checked against the engine's live list." : "The engine is not answering, so model ids are not checked."), btn("Copy", () => copyText(D.fragment), "sm", "copy")),
      h("pre", { class: "pre" }, D.fragment)));
}
/** Whether the saved plan reached the engine. */
function appliedPill(D) {
  const a = D.applied || {};
  if (!a.connected) return h("span", { class: "pill warn", title: "Argos is running without its engine (outside Docker), so the plan only feeds the simulator." }, "no engine");
  if (a.error) return h("span", { class: "pill bad", title: a.error }, "not applied");
  return a.at ? h("span", { class: "pill ok", title: new Date(a.at * 1000).toLocaleString() }, `applied ${ago(a.at)}`) : h("span", { class: "pill" }, "saved");
}

// ----- measuring -------------------------------------------------------------------------
async function startMeasure(row) {
  let job;
  try { job = (await api("POST", "/api/schedule/measure", { id: row.id }, 0)).job; } catch (e) { return fail(e); }
  const msg = h("p", { style: "margin:0 0 10px" }, "Starting…");
  const bar = h("div", { class: "progress" }, h("i", { style: "width:5%" }));
  const note = h("p", { class: "hint", style: "margin:10px 0 0" },
    "Launches this command here, waits for it to load, and reads the GPU memory and llama.cpp's own buffer sizes. Other models loading at the same time add noise.");
  let stopped = false;
  const close = modal(`Measuring ${mname(row.id)}`, h("div", {}, msg, bar, note), [
    { label: "Cancel measurement", cls: "danger", run: async () => { try { await api("POST", `/api/schedule/measure/${job.job_id}/cancel`); } catch (e) { fail(e); } } },
    { label: "Close", run: (c) => c() },
  ], () => { stopped = true; });
  const pct = { queued: 5, baseline: 10, loading: 45, settling: 85, done: 100, error: 100, cancelled: 100 };
  while (!stopped) {
    await new Promise((r) => setTimeout(r, 1000));
    let j;
    try { j = (await api("GET", `/api/schedule/measure/${job.job_id}`)).job; } catch (e) { msg.textContent = e.message; break; }
    msg.textContent = j.message;
    bar.firstChild.style.width = `${pct[j.state] || 50}%`;
    if (["done", "error", "cancelled"].includes(j.state)) {
      if (j.state === "done") {
        const r = j.result;
        msg.textContent = `${num(r.gib)} GiB (from the ${r.source === "gpu" ? "GPU memory" : "launch log"}), loaded in ${num(r.load_seconds, 0)}s` +
          (r.per_card.length ? ` · per GPU: ${r.per_card.map((x) => num(x)).join(" / ")} GiB` : "");
        loadSchedule();
      }
      if (j.state !== "done") bar.firstChild.style.background = "var(--danger)";
      break;
    }
  }
  if (stopped) close();
}

// ----- simulate --------------------------------------------------------------------------
// Three ways to try the plan, all through the engine's own router (nothing loads): pick models and see where each
// lands; replay the last hour of real requests, with the saved plan and with the Plan tab's changes; or type steps.
function renderSim() {
  const D = SC.data, el = $("#scSim");
  if (!SC.pick) SC.pick = { models: [], live: true, busy: false };
  const ids = D.rows.map((r) => r.id);
  const draftPlan = () => { const P = SC.plan; return { reserve: P.reserve, reserve_gib: P.reserve_gib, protect_seconds: P.protect_seconds, idle_unload_min: P.idle_unload_min, persistent: [...SC.persistent] }; };

  // 1. what if I load...
  const chosen = h("div", { class: "chips" }, SC.pick.models.map((m, i) => h("span", { class: "chip", style: `--c:${segColor(m)}` },
    h("span", { class: "swatch", style: `--c:${segColor(m)}` }), mname(m),
    iconBtn("x", `Take ${mname(m)} out`, () => { SC.pick.models.splice(i, 1); renderSim(); }, "ghost"))));
  const add = h("input", { type: "text", list: "scModels", placeholder: "add a model…", spellcheck: "false", style: "width:280px" });
  const addIt = () => { const v = add.value.trim(); if (!v) return; if (!ids.includes(v)) return toast(`${v} is not one of the models.`, "err");
    SC.pick.models.push(v); renderSim(); };
  add.addEventListener("change", addIt);
  add.addEventListener("keydown", (e) => { if (e.key === "Enter") addIt(); });
  const opt = (key, label, title) => { const c = h("input", { type: "checkbox", checked: SC.pick[key] });
    c.addEventListener("change", () => { SC.pick[key] = c.checked; }); return h("label", { class: "check", title }, c, label); };
  const runPick = async () => {
    if (!SC.pick.models.length) return toast("Add a model first.", "err");
    const steps = SC.pick.models.flatMap((m) => SC.pick.busy ? [{ op: "request", model: m }] : [{ op: "request", model: m }, { op: "finish", model: m }]);
    try { SC.sim = { kind: "pick", ...(await api("POST", "/api/schedule/simulate", { steps, plan: draftPlan(), sizes: SC.sizes, live: SC.pick.live })) }; SC.simAt = null; renderSim(); }
    catch (e) { fail(e); }
  };
  const pick = h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "What if I load…"), h("span", { class: "spacer" }), btn("Run", runPick, "sm primary", "play")),
    h("p", { class: "hint" }, "Pick models in the order they would be asked for. You see which PC and GPU each one lands on, what gets unloaded for it, and what has to wait."),
    h("datalist", { id: "scModels" }, ids.map((m) => h("option", { value: m }))),
    h("div", { class: "row", style: "gap:8px;flex-wrap:wrap" }, add, btn("Add", addIt, "sm", "plus"),
      opt("live", "start from what is loaded now", "Off: start with every GPU empty"),
      opt("busy", "keep them all answering", "Each stays busy, so nothing it holds can be unloaded: shows what would wait")),
    SC.pick.models.length ? chosen : null);

  // 2. replay real traffic
  if (!SC.replay) SC.replay = { minutes: 60 };
  const mins = h("select", {}, [[15, "last 15 minutes"], [60, "last hour"], [240, "last 4 hours"], [1440, "last day"]].map(([v, l]) => h("option", { value: v }, l)));
  mins.value = String(SC.replay.minutes);
  mins.addEventListener("change", () => { SC.replay.minutes = Number(mins.value); });
  const runReplay = async () => {
    try { SC.sim = { kind: "replay", ...(await api("POST", "/api/schedule/replay", { minutes: SC.replay.minutes, ...(SC.dirty ? { plan: draftPlan() } : {}) }, 0)) }; SC.simAt = null; renderSim(); }
    catch (e) { fail(e); }
  };
  const replay = h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "Replay real traffic"), h("span", { class: "spacer" }), mins, btn("Run", runReplay, "sm primary", "play")),
    h("p", { class: "hint" }, SC.dirty
      ? "Runs the requests your apps really sent through the engine's router twice: with the saved plan, and with your unsaved changes on the Plan tab, side by side."
      : "Runs the requests your apps really sent through the engine's router, with the saved plan: how often models were loaded and unloaded, and what had to wait. Change something on the Plan tab to compare."));

  // 3. custom steps (the old editor)
  const steps = h("div", { class: "steps" }, SC.steps.map((st, i) => {
    const op = h("select", {}, [["request", "a request arrives for"], ["finish", "a request finishes on"], ["unload", "unload"], ["wait", "wait (minutes)"]].map(([v, l]) => h("option", { value: v }, l)));
    op.value = st.op;
    op.addEventListener("change", () => { st.op = op.value; renderSim(); });
    const model = h("input", { type: "text", class: "model", list: "scModels", value: st.model || "", placeholder: "model id", spellcheck: "false" });
    model.addEventListener("input", () => { st.model = model.value; });
    const m = h("input", { type: "number", min: "0", step: "1", value: st.minutes ?? 10 });
    m.addEventListener("input", () => { st.minutes = parseFloat(m.value) || 0; });
    return h("div", { class: "step" }, h("span", { class: "n" }, `${i + 1}.`), op, st.op === "wait" ? m : model,
      iconBtn("x", "Remove step", () => { SC.steps.splice(i, 1); if (!SC.steps.length) SC.steps.push({ op: "request", model: "" }); renderSim(); }, "ghost"));
  }));
  const custom = h("details", { class: "card" }, h("summary", { class: "strong" }, "Custom steps"),
    h("div", { class: "row", style: "gap:8px;margin:8px 0" }, btn("Add step", () => { SC.steps.push({ op: "request", model: "" }); renderSim(); }, "sm", "plus"),
      btn("Run", runSim, "sm primary", "play")), steps);

  fill(el, pick, replay, custom, SC.sim ? renderSimResult() : null);
}
async function runSim() {
  const clean = SC.steps.filter((s) => s.op === "wait" || (s.model || "").trim());
  if (!clean.length) return toast("Add a model to a step first.", "err");
  const P = SC.plan;
  try {
    SC.sim = { kind: "custom", ...(await api("POST", "/api/schedule/simulate", { steps: clean.map((s) => ({ op: s.op, model: (s.model || "").trim(), minutes: s.minutes ?? 10 })),
      plan: { cards: P.cards, reserve: P.reserve, reserve_gib: P.reserve_gib, protect_seconds: P.protect_seconds, idle_unload_min: P.idle_unload_min, placement: P.placement, persistent: [...SC.persistent] }, sizes: SC.sizes })) };
    SC.simAt = null; renderSim();
  } catch (e) { fail(e); }
}
/** The result: a summary, then one lane per GPU (grouped by PC) across the steps, then what each step did. */
function renderSimResult() {
  const S = SC.sim;
  if (S.kind === "replay") {
    if (!S.saved) return h("div", { class: "card" }, h("p", { class: "hint", style: "margin:0" }, S.note || "Nothing to replay."));
    const sum = (x) => x && x.summary;
    const row = (label, k, unit = "") => [label, `${sum(S.saved)[k]}${unit}`, S.draft ? `${sum(S.draft)[k]}${unit}` : null].filter((v) => v !== null);
    const head = ["", "Saved plan", ...(S.draft ? ["Your changes"] : [])];
    const info = S.info || {};
    const which = S.draft && SC.simSide === "draft" ? S.draft : S.saved;
    return h("div", {},
      h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, `Replay: ${info.requests || 0} requests, last ${S.minutes >= 60 ? `${num(S.minutes / 60, 0)} h` : `${S.minutes} min`}`)),
        h("p", { class: "hint" }, `${(info.models || []).length} models, ${info.stretches} busy stretches (requests to a model less than a minute apart count as one)${info.trimmed ? " · trimmed to the first 480 steps" : ""}.`),
        h("div", { class: "table-wrap" }, simpleTable(head, [row("Model loads", "loads"), row("Models unloaded for another", "evictions"),
          row("Requests that waited for room", "waits"), row("Time spent loading", "load_seconds", " s"), row("Loaded on the CPU", "on_cpu")])),
        S.draft ? h("div", { class: "row", style: "gap:6px;margin-top:8px" }, ["saved", "draft"].map((k) => h("button", { class: `chip${(SC.simSide || "saved") === k ? " on" : ""}`,
          onclick: () => { SC.simSide = k; renderSim(); } }, k === "saved" ? "Show the saved plan" : "Show your changes"))) : null),
      simLanes(which.results));
  }
  return simLanes(S.results || []);
}
/** One lane per GPU, grouped by PC, a column per step: who is on the card after it, and how full it is. */
function simLanes(R) {
  if (!R.length) return null;
  const ix = LIVEPC;
  const cards = (R[0].state && R[0].state.cards) || [];
  const pcName = (id) => (ix ? ix.cardPc(id).short : (String(id).includes(":") ? String(id).split(":")[0] : "This PC"));
  const cardLabel = (id) => (ix ? ix.cardName(id) : cardShort(id));
  const at = SC.simAt == null ? R.length - 1 : Math.min(SC.simAt, R.length - 1);
  const col = (i) => h("div", { class: `sim-col${i === at ? " sel" : ""}`, title: `${R[i].step}. ${R[i].op === "wait" ? R[i].note : `${R[i].op} ${R[i].model}`}: ${R[i].result}${R[i].note && R[i].op !== "wait" ? ` · ${R[i].note}` : ""}`,
    onclick: () => { SC.simAt = i; renderSim(); } });
  const resultMark = (r) => ({ loaded: "▲", queued: "⏸", error: "✕", unloaded: "▼" }[r.result] || "");
  const groups = [];
  for (const c of cards) { const pc = pcName(c.id); let g = groups.find((x) => x.pc === pc); if (!g) groups.push(g = { pc, cards: [] }); g.cards.push(c.id); }
  const lane = (cid) => h("div", { class: "sim-lane" }, h("div", { class: "sim-lane-name", title: cid }, cardLabel(cid)),
    h("div", { class: "sim-cells" }, R.map((r, i) => {
      const c = (r.state.cards || []).find((x) => x.id === cid) || { cap_gib: 1, use: {}, models: [] };
      const cell = col(i);
      for (const m of c.models || []) {
        const g = (c.use || {})[m] ?? 0;
        cell.append(h("i", { style: `height:${Math.max(6, Math.min(100, (g / (c.cap_gib || 1)) * 100))}%; background:${segColor(m)}`, title: `${mname(m)}: ${num(g)} GiB` }));
      }
      return cell;
    })));
  const marks = h("div", { class: "sim-lane marks" }, h("div", { class: "sim-lane-name muted" }, "step"),
    h("div", { class: "sim-cells" }, R.map((r, i) => { const c = col(i); c.textContent = resultMark(r); return c; })));
  const cur = R[at];
  const table = h("table");
  renderTable(table, [
    { label: "#", num: true, cell: (r) => r.step },
    { label: "Step", cell: (r) => (r.op === "wait" ? r.note : h("span", {}, `${r.op} `, h("span", { class: "swatch", style: `--c:${segColor(r.model)}` }), mname(r.model))) },
    { label: "Result", cell: (r) => resultPill(r.result) },
    { label: "Where", cell: (r) => (r.on_cpu ? PLACES.cpu[r.id] || "CPU" : r.cards && r.cards.length ? r.cards.map((c) => `${pcName(c)} ${cardLabel(c)}`).join(" + ") : DASH) },
    { label: "What happened", cell: (r) => [r.op === "wait" ? "" : r.note, ...(r.drained || []).map((d) => ` · then ${d}`)].join("") },
  ], R, { key: null }, "", { onRow: (r) => { SC.simAt = R.indexOf(r); renderSim(); }, rowClass: (r) => (r === cur ? "sel" : "") });
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, "GPUs over the steps"), h("span", { class: "spacer" }),
      h("span", { class: "hint", style: "margin:0" }, `▲ loaded · ▼ unloaded · ⏸ waited · ✕ error · click a column or row · clock ${num((cur.state.clock_s || 0) / 60, 1)} min`)),
    h("div", { class: "sim-grid" }, marks, groups.flatMap((g) => [h("div", { class: "sim-pc" }, g.pc), ...g.cards.map(lane)])),
    h("p", { class: "hint", style: "margin:8px 0 4px" }, `After step ${cur.step}: `, cur.state.queue && cur.state.queue.length ? `waiting: ${cur.state.queue.map(mname).join(", ")} · ` : "",
      `${(cur.state.running || []).length} model(s) loaded`),
    h("div", { class: "table-wrap capped" }, table));
}

/** The ⋯ menu on a Live row. */
/** After "Load now": say when the model is ready, or that it never started (the request itself only starts the load). */
async function watchLoad(id) {
  const t0 = Date.now();
  while (Date.now() - t0 < 300000) {
    await new Promise((r) => setTimeout(r, 1500));
    try {
      const L = await api("GET", "/api/schedule/live");
      const m = L.pool && L.pool.models.find((x) => x.id === id);
      if (!m) return;
      if (m.state === "ready") { toast(`${id} is ready (${num((Date.now() - t0) / 1000, 0)}s).`, "ok"); loadLive(); return; }
      if (m.state === "stopped" && Date.now() - t0 > 8000) { toast(`${id} did not start. Check its log: ⋯ → Check logs.`, "err"); loadLive(); return; }
    } catch { return; }
  }
}
/** Right-click a model's name anywhere on the Live view (the GPU cards, Chats right now, the models table):
 * the same menu as its ⋯ button. Bound once to the view; each name carries data-model. */
function bindLiveContextMenu(el) {
  if (!el || el.dataset.ctxBound) return;
  el.dataset.ctxBound = "1";
  el.addEventListener("contextmenu", (e) => {
    const t = e.target.closest("[data-model]");
    const P = SC.live && SC.live.pool;
    const m = t && P && (P.models || []).find((x) => x.id === t.dataset.model);
    if (!m) return;  // not a model, or one the engine does not list: the browser's own menu
    e.preventDefault();
    liveMenu(t, m);
  });
}
/** Block a model (nothing may load it: requests, schedules and Load are refused) or unblock it. */
async function blockModel(m, after = null) {
  const on = !m.blocked;
  if (on && m.state && m.state !== "stopped"
    && !(await confirmBox(`Block ${mname(m.id)}? It unloads now${m.in_flight || m.busy ? " and the request it is answering is cut off" : ""}, and nothing can load it until you unblock it.`, "Block"))) return;
  try {
    await api("POST", `/api/schedule/live/${encodeURIComponent(m.id)}/block`, { on });
    toast(on ? `${mname(m.id)} is blocked.` : `${mname(m.id)} can load again.`, "ok");
  } catch (e) { fail(e); }
  loadLive(true);
  if (after) after();
}
function liveMenu(anchor, m, after = null) {  // after: what else to refresh once an action is done (Overview)
  const loaded = m.state === "ready" || m.state === "starting";
  const act = async (action, body, msg) => {
    try {
      const r = await api("POST", `/api/schedule/live/${encodeURIComponent(m.id)}/${action}`, body);
      toast(r.already ? r.message : msg, r.already ? "" : "ok");
      if (action === "load" && !r.already) watchLoad(m.id);
    } catch (e) { fail(e); }
    setTimeout(loadLive, action === "load" ? 1500 : 300);
    if (after) setTimeout(after, action === "load" ? 1500 : 300);
    if (["keep", "answer_first", "one_at_a_time"].includes(action)) loadSchedule();
  };
  // what each llama-server slot is doing right now (two chats on one model are two slots)
  const slotRows = (m.slots || []).map((sl) => ({ label: `Slot ${sl.id}: ${sl.phase === "prefill"
    ? `reading a prompt${sl.total ? ` ${pct(sl.progress)} of ${num(sl.total, 0)}` : ""}` : `generating${sl.generated ? `, ${num(sl.generated, 0)} out at ${num(sl.gen_tokens_per_second || 0, 1)} t/s` : ""}`}`, icon: "activity", run: () => {} }));
  popMenu(anchor, [
    ...slotRows,
    m.blocked ? { label: "Unblock (let it load again)", icon: "check", run: () => blockModel(m, after) }
      : { label: "Block (nothing may load it)", icon: "x", run: () => blockModel(m, after) },
    loaded ? { label: "Unload model", icon: "square", run: () => act("unload", undefined, `Unloaded ${mname(m.id)}.`) }
      : { label: "Load now", icon: "play", run: () => act("load", undefined, `Loading ${mname(m.id)}…`) },
    m.persistent ? { label: "Keep loaded: off (may be unloaded for others)", icon: "x", run: () => act("keep", { on: false }, `${mname(m.id)} can be unloaded again.`) }
      : { label: "Keep loaded: on (never unload it for others)", icon: "check", run: () => act("keep", { on: true }, `${mname(m.id)} stays loaded.`) },
    m.one_at_a_time ? { label: "One at a time: off (requests go in together)", icon: "x", run: () => act("one_at_a_time", { on: false }, `${mname(m.id)}: requests go in together again.`) }
      : { label: "One at a time: on (the rest wait, in order)", icon: "check", run: () => act("one_at_a_time", { on: true }, `${mname(m.id)}: one request at a time now.`) },
    m.answer_first ? { label: "Answer first: off (every request goes straight in)", icon: "x", run: () => act("answer_first", { on: false }, `${mname(m.id)}: every request goes straight in.`) }
      : { label: "Answer first: on (a long prompt waits while another chat answers)", icon: "check", run: () => act("answer_first", { on: true }, `${mname(m.id)}: a long new prompt now waits while another chat is answering.`) },
    { label: pgMine.has(m.id) ? "Open in Playground" : "Add to Playground", icon: "play", run: async () => {
      rememberMine(m.id);
      if (!loaded) await act("load", undefined, `Loading ${mname(m.id)} for the Playground…`);
      S.sel = `engine:${m.id}`;
      show("playground");
      await refreshLaunches();
    } },
    { label: "Check logs", icon: "file-text", run: () => liveLog(m.id) },
    { label: "Edit launch command", icon: "pencil", run: () => liveEdit(m.id) },
  ]);
}
async function liveLog(id) {
  const pre = h("pre", { class: "log", style: "max-height:65dvh" }, "Reading…");
  const read = async () => {
    try { const r = await api("GET", `/api/schedule/live/${encodeURIComponent(id)}/log`); pre.textContent = r.log || "(nothing logged yet)"; pre.scrollTop = pre.scrollHeight; }
    catch (e) { pre.textContent = e.message; }
  };
  modal(`Log · ${id}`, pre, [{ label: "Refresh", icon: "refresh", run: () => read() }, { label: "Close", run: (c) => c() }]);
  read();
}
async function liveEdit(id) {
  try {
    const r = await api("GET", `/api/schedule/live/${encodeURIComponent(id)}/command`);
    if (!(await leaveOk())) return;
    openCommand(r.command, { name: r.name || "", base_model: r.base_model || "", source: r.source === "profile" ? "profile" : r.source, profileId: r.profile_id });
    if (r.source !== "profile") toast(r.source === "prefab" ? "This is the library prefab. Save it as a profile to change how the engine starts it." : "Opened the running command. Save it as a profile to keep the change.", "");
  } catch (e) { fail(e); }
}

// ── Sticky notes & movable panels ────────────────────────────
// Every card can be dragged by its ⠿ grip; the order is saved per page on the server.
// Notes are one set for the whole app. An open note floats over every page and stays where you put it while you
// switch pages; minimizing sends it to the Notes menu in the top bar; deleting removes it for good.
const NOTE_COLORS = ["yellow", "blue", "green", "pink", "gray"];
const LAYOUT = { data: {}, drag: null, loaded: false };
const NOTES = { list: [], menu: null, z: 1 };
/** Raise a note above the others. (Moving the element in the DOM would cancel the click that is in progress.) */
const raiseNote = (card) => { card.style.zIndex = String(++NOTES.z); };
/** Keep a note on screen: a spot saved on a wider window is pulled back inside this one (the saved spot is kept). */
function fitNote(card) {
  const layer = noteLayer(), w = layer.clientWidth, hgt = layer.clientHeight;
  if (!w || !card.dataset.x) return;
  const x = Number(card.dataset.x), y = Number(card.dataset.y);
  card.style.left = `${Math.max(0, Math.min(x, w - Math.min(card.offsetWidth, w) - 4))}px`;
  card.style.top = `${Math.max(0, Math.min(y, Math.max(0, hgt - 60)))}px`;
}
window.addEventListener("resize", debounce(() => $$("#noteLayer .note").forEach(fitNote), 100));

async function loadNotes() {
  try { NOTES.list = (await api("GET", "/api/notes")).notes; } catch (e) { return; /* notes are optional */ }
  const layer = noteLayer();
  layer.replaceChildren();
  NOTES.list.filter((n) => n.is_open).forEach((n, i) => layer.append(noteCard(n, i)));
  noteChanged();
}
function noteLayer() {
  let layer = $("#noteLayer");
  if (!layer) { layer = h("div", { id: "noteLayer", class: "note-layer" }); $(".main").append(layer); }
  return layer;
}
/** Keep the local list, the menu badge and an open menu in step after any change. */
function noteChanged(n, removed = false) {
  if (n) {
    const i = NOTES.list.findIndex((x) => x.id === n.id);
    if (removed) { if (i >= 0) NOTES.list.splice(i, 1); }
    else if (i >= 0) NOTES.list[i] = n; else NOTES.list.push(n);
  }
  const hidden = NOTES.list.filter((x) => !x.is_open).length;
  $("#notesCount").textContent = hidden || "";
  $("#notesBtn").title = hidden ? `Notes: ${hidden} minimized` : "Notes";
  if (NOTES.menu) renderNotesMenu();
}
const noteName = (n) => n.title || (n.body || "").split("\n").find((l) => l.trim()) || "Untitled note";
async function putNote(id, fields) {
  const n = (await api("PUT", `/api/notes/${id}`, fields)).note;
  noteChanged(n);
  return n;
}
function noteCard(n, i = 0) {
  let current = n;
  const title = h("input", { type: "text", class: "note-title", value: n.title, placeholder: "Note" });
  const text = h("textarea", { class: "note-body", placeholder: "Write anything: what you tried, what to try next…" }, n.body);
  const meta = h("span", { class: "muted mono-sm" });
  const card = h("div", { class: `note note-${n.color}`, dataset: { note: n.id } });
  const layer = noteLayer();
  const box = () => layer.getBoundingClientRect();
  // default spot: stacked down the right edge
  const x0 = n.x != null ? n.x : Math.max(8, box().width - 300 - 24 - i * 18), y0 = n.y != null ? n.y : 12 + i * 28;
  Object.assign(card.style, { left: `${x0}px`, top: `${y0}px`, width: `${n.w || 280}px`, height: `${n.h || 200}px` });
  Object.assign(card.dataset, { x: x0, y: y0 });
  requestAnimationFrame(() => fitNote(card));
  const showMeta = () => { meta.textContent = `saved ${ago(current.updated_at)}`; };
  const put = async (fields) => { try { current = await putNote(n.id, fields); showMeta(); } catch (e) { fail(e); } };
  const save = debounce(() => put({ title: title.value, body: text.value }), 700);
  title.addEventListener("input", save);
  text.addEventListener("input", save);
  const colors = h("div", { class: "note-colors" }, NOTE_COLORS.map((c) => h("button", { class: `swatch-btn note-${c}`, title: c, "aria-label": `Color ${c}`,
    onclick: async () => { await put({ color: c }); card.className = `note note-${c}`; } })));
  const minimize = iconBtn("minus", "Minimize to the Notes menu", async () => {
    await put({ title: title.value, body: text.value, is_open: false });
    card.remove();
  }, "ghost");
  const del = iconBtn("trash", "Delete for good", async () => {
    if (!(await confirmBox("Delete this note for good? It cannot be brought back. Minimize it instead to keep it in the Notes menu."))) return;
    try { await api("DELETE", `/api/notes/${n.id}`); card.remove(); noteChanged(current, true); } catch (e) { fail(e); }
  }, "ghost danger");
  const head = h("div", { class: "note-head", title: "Drag to move" }, h("span", { class: "grip" }, "⠿"), title, colors, minimize, del);
  // the last note touched sits on top
  card.addEventListener("pointerdown", () => raiseNote(card), true);
  // drag by the head with pointer events (works with mouse, pen and touch)
  head.addEventListener("pointerdown", (e) => {
    if (e.target.closest("input, button")) return;
    e.preventDefault();
    const b = box(), startX = e.clientX, startY = e.clientY, left = card.offsetLeft, top = card.offsetTop;
    card.classList.add("moving");
    head.setPointerCapture(e.pointerId);
    const move = (ev) => {
      card.style.left = `${Math.min(Math.max(0, left + ev.clientX - startX), b.width - 80)}px`;
      card.style.top = `${Math.min(Math.max(0, top + ev.clientY - startY), b.height - 40)}px`;
    };
    const up = () => {
      head.removeEventListener("pointermove", move); head.removeEventListener("pointerup", up);
      card.classList.remove("moving");
      Object.assign(card.dataset, { x: card.offsetLeft, y: card.offsetTop });
      put({ x: card.offsetLeft, y: card.offsetTop });
    };
    head.addEventListener("pointermove", move); head.addEventListener("pointerup", up);
  });
  // remember a resize
  let lastSize = `${card.style.width}x${card.style.height}`;
  if (window.ResizeObserver) new ResizeObserver(debounce(() => {
    const size = `${card.offsetWidth}x${card.offsetHeight}`;
    if (size !== lastSize && card.isConnected) { lastSize = size; put({ w: card.offsetWidth, h: card.offsetHeight }); }
  }, 500)).observe(card);
  // Resize by an explicit corner grip rather than relying on the browser's
  // own (near-invisible) handle. Whatever it produces is persisted by the
  // ResizeObserver below.
  const gripEl = h("span", { class: "note-resize", title: "Drag to resize" });
  gripEl.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    raiseNote(card);
    const from = { x: e.clientX, y: e.clientY, w: card.offsetWidth, h: card.offsetHeight };
    const move = (ev) => {
      card.style.width = `${Math.max(200, from.w + (ev.clientX - from.x))}px`;
      card.style.height = `${Math.max(120, from.h + (ev.clientY - from.y))}px`;
    };
    const up = () => {
      gripEl.removeEventListener("pointermove", move);
      gripEl.removeEventListener("pointerup", up);
      put({ w: card.offsetWidth, h: card.offsetHeight });
    };
    gripEl.addEventListener("pointermove", move);
    gripEl.addEventListener("pointerup", up);
  });
  fill(card, head, text, h("div", { class: "note-foot" }, meta), gripEl);
  showMeta();
  return card;
}
/** Bring a minimized note out. Several can be open at once. */
async function openNote(id, focus = false) {
  const layer = noteLayer();
  const existing = layer.querySelector(`[data-note="${id}"]`);
  if (existing) { raiseNote(existing); return existing; }
  try {
    const n = await putNote(id, { is_open: true });
    const card = noteCard(n, layer.children.length);
    layer.append(card);
    if (focus) card.querySelector(".note-body").focus();
    return card;
  } catch (e) { fail(e); return null; }
}
async function addNote() {
  try {
    const n = (await api("POST", "/api/notes", { color: "yellow" })).note;
    noteChanged(n);
    const layer = noteLayer();
    const card = noteCard(n, layer.children.length);
    layer.append(card);
    card.querySelector(".note-body").focus();
  } catch (e) { fail(e); }
}
// ── System monitor pop-out ───────────────────────────────────
// Raw rocm-smi, nvidia-smi and a top-style process list in a floating card like the notes. It reads only
// while it is open and the tab is visible; closing it stops every call. Where it sits is kept per browser.
const SM = { card: null, tab: "", timer: null, busy: false, paused: false, el: null };
const SM_TABS = [["top", "top"], ["rocm-smi", "rocm-smi"], ["nvidia-smi", "nvidia-smi"]];
const SM_EVERY = { top: 2000, "rocm-smi": 3000, "nvidia-smi": 3000 };
const SM_KEY = "argos.sysmon";
function smSaved() { try { return JSON.parse(localStorage.getItem(SM_KEY) || "{}") || {}; } catch (e) { return {}; } }
function smSave(v) { try { localStorage.setItem(SM_KEY, JSON.stringify({ ...smSaved(), ...v })); } catch (e) { /* private window: not kept */ } }

/** Open or close the monitor; tab picks what it shows (the Live tab's "other apps" opens it on rocm-smi). */
function toggleSysmon(force, tab) {
  const want = force != null ? force : !SM.card;
  if (!want) { closeSysmon(); return; }
  if (tab) { SM.tab = tab; smSave({ tab }); }
  if (SM.card) { raiseNote(SM.card); smShow(); return; }
  openSysmon();
}
function closeSysmon() {
  clearTimeout(SM.timer); SM.timer = null;
  if (SM.card) SM.card.remove();
  SM.card = null;
  $("#sysmonBtn").classList.remove("on");
  smSave({ open: false });
}
function openSysmon() {
  const saved = smSaved();
  if (!SM_EVERY[SM.tab]) SM.tab = SM_EVERY[saved.tab] ? saved.tab : "top";
  const layer = noteLayer(), b = layer.getBoundingClientRect();
  const w = saved.w || Math.min(760, Math.max(320, b.width - 48)), hh = saved.h || 420;
  const x0 = saved.x != null ? saved.x : Math.max(8, b.width - w - 24), y0 = saved.y != null ? saved.y : 12;
  const card = h("div", { class: "note note-gray sysmon", role: "dialog", "aria-label": "System monitor" });
  Object.assign(card.style, { left: `${x0}px`, top: `${y0}px`, width: `${w}px`, height: `${hh}px` });
  Object.assign(card.dataset, { x: x0, y: y0 });
  const tabs = h("div", { class: "sysmon-tabs", role: "tablist" }, SM_TABS.map(([id, label]) =>
    h("button", { class: "sysmon-tab", role: "tab", dataset: { tab: id }, onclick: () => { SM.tab = id; smSave({ tab: id }); smShow(); } }, label)));
  const pause = iconBtn("square", "Pause reading", () => { SM.paused = !SM.paused; smShow(); }, "ghost");
  const close = iconBtn("x", "Close: stops reading", closeSysmon, "ghost");
  const head = h("div", { class: "note-head", title: "Drag to move" }, h("span", { class: "grip" }, "⠿"),
    h("b", { class: "strong", style: "margin-right:6px" }, "Monitor"), tabs, h("span", { class: "spacer" }), pause, close);
  const body = h("div", { class: "sysmon-body" });
  const foot = h("div", { class: "note-foot muted mono-sm" });
  const grip = h("span", { class: "note-resize", title: "Drag to resize" });
  fill(card, head, body, foot, grip);
  SM.el = { body, foot, pause };
  card.addEventListener("pointerdown", () => raiseNote(card), true);
  head.addEventListener("pointerdown", (e) => {
    if (e.target.closest("input, button")) return;
    e.preventDefault();
    const bx = layer.getBoundingClientRect(), sx = e.clientX, sy = e.clientY, left = card.offsetLeft, top = card.offsetTop;
    card.classList.add("moving");
    head.setPointerCapture(e.pointerId);
    const move = (ev) => {
      card.style.left = `${Math.min(Math.max(0, left + ev.clientX - sx), bx.width - 80)}px`;
      card.style.top = `${Math.min(Math.max(0, top + ev.clientY - sy), bx.height - 40)}px`;
    };
    const up = () => {
      head.removeEventListener("pointermove", move); head.removeEventListener("pointerup", up);
      card.classList.remove("moving");
      Object.assign(card.dataset, { x: card.offsetLeft, y: card.offsetTop });
      smSave({ x: card.offsetLeft, y: card.offsetTop });
    };
    head.addEventListener("pointermove", move); head.addEventListener("pointerup", up);
  });
  grip.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    const from = { x: e.clientX, y: e.clientY, w: card.offsetWidth, h: card.offsetHeight };
    const move = (ev) => {
      card.style.width = `${Math.max(320, from.w + (ev.clientX - from.x))}px`;
      card.style.height = `${Math.max(200, from.h + (ev.clientY - from.y))}px`;
    };
    const up = () => {
      grip.removeEventListener("pointermove", move); grip.removeEventListener("pointerup", up);
      smSave({ w: card.offsetWidth, h: card.offsetHeight });
    };
    grip.addEventListener("pointermove", move); grip.addEventListener("pointerup", up);
  });
  layer.append(card);
  raiseNote(card);
  requestAnimationFrame(() => fitNote(card));
  SM.card = card; SM.paused = false;
  $("#sysmonBtn").classList.add("on");
  smSave({ open: true, tab: SM.tab });
  smShow();
}
/** Switch the tab and read it now. The next reading is set after this one answers, so a slow tool never stacks up. */
function smShow() {
  if (!SM.card) return;
  SM.card.querySelectorAll(".sysmon-tab").forEach((b) => {
    const on = b.dataset.tab === SM.tab;
    b.classList.toggle("on", on);
    b.setAttribute("aria-selected", on ? "true" : "false");
  });
  SM.el.pause.title = SM.paused ? "Resume reading" : "Pause reading";
  SM.el.pause.setAttribute("aria-label", SM.el.pause.title);
  SM.el.pause.replaceChildren(icon(SM.paused ? "play" : "square"));
  if (!SM.el.body.firstChild || SM.el.body.dataset.tab !== SM.tab) SM.el.body.replaceChildren(h("div", { class: "empty" }, "Reading…"));
  SM.el.body.dataset.tab = SM.tab;
  clearTimeout(SM.timer);
  SM.timer = null;
  smTick();
}
async function smTick() {
  SM.timer = null;
  if (!SM.card) return;
  const tab = SM.tab;
  if (!SM.paused && !document.hidden && !SM.busy) {
    SM.busy = true;
    const t0 = performance.now();
    try {
      const d = await api("GET", `/api/sysmon?tab=${encodeURIComponent(tab)}`);
      if (SM.card && SM.tab === tab) smRender(d, (performance.now() - t0) / 1000);
    } catch (e) {
      if (SM.card && SM.tab === tab) { fill(SM.el.body, h("div", { class: "empty" }, `Could not read ${tab}: ${e.message}`)); SM.el.foot.textContent = ""; }
    } finally { SM.busy = false; }
  }
  // paused or hidden: nothing is read; the timer only notices a resume (visibilitychange also wakes it)
  if (SM.card && SM.tab === tab && !SM.paused && !document.hidden) SM.timer = setTimeout(smTick, SM_EVERY[tab]);
}
function smRender(d, took) {
  const when = `read ${new Date().toLocaleTimeString()} in ${num(took, 1)} s`;
  if (d.tab !== "top") {
    const keep = SM.el.body.querySelector("pre");
    const top = keep ? keep.scrollTop : 0, left = keep ? keep.scrollLeft : 0;
    const pre = h("pre", { class: "sysmon-raw" }, d.text || "");
    fill(SM.el.body, pre);
    pre.scrollTop = top; pre.scrollLeft = left;
    SM.el.foot.textContent = `${d.found ? d.path : "not found"} · ${when}`;
    return;
  }
  const pct = (v) => (v == null ? "…" : `${num(v, 0)}%`);
  const meter = (v) => h("span", { class: "sysmon-meter" }, h("i", { style: `width:${Math.max(0, Math.min(100, v || 0))}%` }));
  const memPct = d.mem_total_mb ? (d.mem_used_mb / d.mem_total_mb) * 100 : 0;
  const cores = h("div", { class: "sysmon-cores" }, (d.cores || []).map((v, i) =>
    h("span", { class: "sysmon-core", title: `CPU ${i}: ${pct(v)}` }, h("small", {}, String(i)), meter(v), h("small", { class: "num" }, pct(v)))));
  const summary = h("div", { class: "sysmon-summary mono-sm" },
    h("span", {}, h("b", {}, "CPU "), meter(d.cpu), ` ${pct(d.cpu)}`),
    h("span", {}, h("b", {}, "Mem "), meter(memPct), ` ${num(d.mem_used_mb / 1024, 1)} / ${num(d.mem_total_mb / 1024, 1)} GiB`),
    d.swap_total_mb ? h("span", {}, h("b", {}, "Swap "), `${num(d.swap_used_mb / 1024, 1)} / ${num(d.swap_total_mb / 1024, 1)} GiB`) : null,
    d.load && d.load.length ? h("span", {}, h("b", {}, "Load "), d.load.map((x) => num(x, 2)).join(" ")) : null,
    h("span", {}, h("b", {}, "Tasks "), `${d.tasks}, ${d.running} running`));
  const rows = (d.processes || []).map((p) => h("tr", {},
    h("td", { class: "num" }, String(p.pid)), h("td", { class: "num" }, p.cpu == null ? "…" : num(p.cpu, 1)),
    h("td", { class: "num" }, num(p.rss_mb, 0)), h("td", {}, p.state), h("td", { class: "num" }, String(p.threads)),
    h("td", { class: "sysmon-cmd", title: p.cmd }, p.cmd)));
  const keep = SM.el.body.scrollTop;
  fill(SM.el.body, summary, cores,
    h("table", { class: "sysmon-procs mono-sm" },
      h("thead", {}, h("tr", {}, ["PID", "CPU %", "RES MiB", "S", "THR", "Command"].map((x) => h("th", {}, x)))), h("tbody", {}, rows)));
  SM.el.body.scrollTop = keep;
  SM.el.foot.textContent = `${d.first ? "CPU % shows from the next reading · " : ""}busiest ${(d.processes || []).length} of ${d.tasks} · ${when}`;
}
// The Notes menu: every note, open or minimized. Open brings one out, Minimize puts one away.
function toggleNotesMenu(force) {
  const want = force != null ? force : !NOTES.menu;
  if (!want) {
    if (NOTES.menu) NOTES.menu.remove();
    NOTES.menu = null;
    document.removeEventListener("pointerdown", notesMenuOutside, true);
    $("#notesBtn").classList.remove("on");
    return;
  }
  if (!NOTES.menu) {
    NOTES.menu = h("div", { class: "notes-menu", role: "dialog", "aria-label": "Notes" });
    $(".main").append(NOTES.menu);
    document.addEventListener("pointerdown", notesMenuOutside, true);
  }
  $("#notesBtn").classList.add("on");
  renderNotesMenu();
}
function notesMenuOutside(e) {
  if (!NOTES.menu || NOTES.menu.contains(e.target) || e.target.closest("#notesBtn")) return;
  toggleNotesMenu(false);
}
function renderNotesMenu() {
  const menu = NOTES.menu;
  if (!menu) return;
  const hidden = NOTES.list.filter((n) => !n.is_open), open = NOTES.list.filter((n) => n.is_open);
  const row = (n) => h("div", { class: `notes-menu-row note-${n.color}` },
    h("span", { class: "notes-dot" }),
    h("div", { class: "notes-menu-main", onclick: () => openNote(n.id, true) },
      h("div", { class: "strong ellipsis" }, noteName(n)),
      h("div", { class: "muted mono-sm ellipsis" }, `${ago(n.updated_at)}${n.body ? ` · ${n.body.replace(/\s+/g, " ").slice(0, 70)}` : ""}`)),
    n.is_open
      ? iconBtn("minus", "Minimize", async () => {
        try { await putNote(n.id, { is_open: false }); const c = noteLayer().querySelector(`[data-note="${n.id}"]`); if (c) c.remove(); } catch (e) { fail(e); }
      }, "ghost")
      : iconBtn("eye", "Open", () => openNote(n.id, true), "ghost"),
    iconBtn("trash", "Delete for good", async () => {
      if (!(await confirmBox(`Delete “${noteName(n)}” for good? It cannot be brought back.`))) return;
      try { await api("DELETE", `/api/notes/${n.id}`); const c = noteLayer().querySelector(`[data-note="${n.id}"]`); if (c) c.remove(); noteChanged(n, true); } catch (e) { fail(e); }
    }, "ghost danger"));
  fill(menu,
    h("div", { class: "notes-menu-head" }, h("b", { class: "strong" }, "Notes"), h("span", { class: "spacer" }),
      hidden.length > 1 ? btn("Open all", async () => { for (const n of hidden) await openNote(n.id); }, "sm ghost") : null,
      btn("New note", () => { addNote(); }, "sm", "plus")),
    NOTES.list.length ? null : h("div", { class: "empty" }, "No notes yet. New note makes one; it stays on screen as you move between pages."),
    hidden.length ? [h("div", { class: "notes-menu-label" }, `Minimized (${hidden.length})`), hidden.map(row)] : null,
    open.length ? [h("div", { class: "notes-menu-label" }, `On screen (${open.length})`), open.map(row)] : null);
}
function panelId(card) {
  if (card.dataset.panel) return card.dataset.panel;
  const t = card.querySelector(":scope > .card-head h2, :scope > h2, :scope > .card-head h3");
  const id = t ? t.textContent.replace(/\(.*?\)/g, "").trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") : "";
  if (id) card.dataset.panel = id;
  return id;
}
function containerKey(parent) {
  const view = parent.closest(".view");
  return `${view ? view.id.replace("view-", "") : "page"}/${parent.id || parent.dataset.pane || [...parent.classList].join(".") || "main"}`;
}
/** Simple / Explain on panels marked data-explain: Simple (the default) shows only the controls. Kept per panel. */
function decorateExplain(root) {
  root.querySelectorAll(".card[data-explain]").forEach((card) => {
    const head = card.querySelector(":scope > .card-head");
    if (!head || head.querySelector(".explain-seg")) return;
    const key = `argos.explain.${panelId(card)}`;
    const seg = h("div", { class: "seg explain-seg", role: "group", "aria-label": "Detail" });
    const set = (on) => {
      card.classList.toggle("explain", on);
      $$("button", seg).forEach((b) => { const sel = (b.dataset.v === "1") === on; b.classList.toggle("on", sel); b.setAttribute("aria-pressed", String(sel)); });
      lsSet(key, on ? "1" : "0");
    };
    seg.append(h("button", { type: "button", dataset: { v: "0" }, title: "Just the controls", onclick: () => set(false) }, "Simple"),
      h("button", { type: "button", dataset: { v: "1" }, title: "Show what each setting does, with examples, tips and tables", onclick: () => set(true) }, "Explain"));
    const title = head.querySelector("h2");
    if (title) title.after(seg); else head.append(seg);
    set(lsGet(key) === "1");
  });
}
function decoratePanels(root) {
  decorateExplain(root);
  root.querySelectorAll(".card").forEach((card) => {
    if (card.closest(".modal") || !panelId(card)) return;
    const head = card.querySelector(":scope > .card-head") || card;
    if (head.querySelector(":scope > .grip")) return;
    const grip = h("span", { class: "grip", title: "Drag to move this panel, or click for Move up / down / to the top / to the bottom", draggable: "true", role: "button", tabindex: "0" }, "⠿");
    grip.addEventListener("dragstart", (e) => { LAYOUT.drag = card; card.classList.add("dragging"); e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", panelId(card)); });
    grip.addEventListener("dragend", () => {
      card.classList.remove("dragging");
      const parent = card.parentElement;
      LAYOUT.drag = null;
      if (parent) savePanelOrder(parent);
    });
    // A panel taller than the screen cannot be dragged past the others (the page does not scroll while
    // dragging), so the grip also opens a menu that moves it without dragging.
    const menu = () => {
      const [i, n] = panelPlace(card);
      popMenu(grip, [
        i > 0 ? { label: "Move up", icon: "arrow-up", run: () => movePanel(card, "up") } : null,
        i < n - 1 ? { label: "Move down", run: () => movePanel(card, "down") } : null,
        i > 1 ? { label: "Move to the top", run: () => movePanel(card, "top") } : null,
        i < n - 2 ? { label: "Move to the bottom", run: () => movePanel(card, "bottom") } : null,
      ]);
    };
    grip.addEventListener("click", menu);
    grip.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); menu(); } });
    head.prepend(grip);
  });
}
/** The panels a card can be moved among (its siblings), and where it is: [index, count]. */
function panelPlace(card) {
  const cards = card.parentElement ? [...card.parentElement.children].filter((c) => c.classList.contains("card") && panelId(c)) : [card];
  return [cards.indexOf(card), cards.length];
}
/** Save a container's panel order (the same as after a drag), so it is kept when the page is drawn again. */
function savePanelOrder(parent) {
  const key = containerKey(parent), order = [...parent.children].filter((c) => c.classList.contains("card")).map(panelId).filter(Boolean);
  LAYOUT.data[key] = order;
  api("PUT", "/api/layout", { [key]: order }).catch(() => {});
}
/** Move a panel without dragging: "up", "down", "top" or "bottom" among its sibling panels. */
function movePanel(card, where) {
  const parent = card.parentElement;
  if (!parent) return;
  const cards = [...parent.children].filter((c) => c.classList.contains("card") && panelId(c));
  const i = cards.indexOf(card), last = cards.length - 1;
  const to = where === "top" ? 0 : where === "bottom" ? last : Math.max(0, Math.min(last, i + (where === "up" ? -1 : 1)));
  if (i < 0 || to === i) return;
  const rest = cards.filter((c) => c !== card);
  parent.insertBefore(card, rest[to] || rest[rest.length - 1].nextSibling);
  savePanelOrder(parent);
  card.scrollIntoView({ block: "nearest", behavior: "smooth" });
}
function applyLayout(root) {
  const parents = new Set([...root.querySelectorAll(".card")].map((c) => c.parentElement).filter(Boolean));
  for (const parent of parents) {
    const saved = LAYOUT.data[containerKey(parent)];
    if (!saved) continue;
    const cards = [...parent.children].filter((c) => c.classList.contains("card") && panelId(c));
    const rank = (c) => { const i = saved.indexOf(panelId(c)); return i < 0 ? saved.length + cards.indexOf(c) : i; };
    const want = cards.slice().sort((a, b) => rank(a) - rank(b));
    if (want.every((c, i) => c === cards[i])) continue;  // already in order: no DOM change, so no loop
    const anchor = cards[cards.length - 1].nextSibling;
    want.forEach((c) => parent.insertBefore(c, anchor));
  }
}
function initPanels() {
  api("GET", "/api/layout").then((r) => { LAYOUT.data = r.layout || {}; LAYOUT.loaded = true; const v = $(".view.active"); if (v) applyLayout(v); }).catch(() => {});
  document.addEventListener("dragover", (e) => {
    const drag = LAYOUT.drag;
    if (!drag) return;
    const over = e.target.closest(".card");
    if (!over || over === drag || over.parentElement !== drag.parentElement) return;
    e.preventDefault();
    const r = over.getBoundingClientRect();
    const sideways = getComputedStyle(over.parentElement).display === "grid" && Math.abs(e.clientX - (r.left + r.width / 2)) > r.width / 4;
    const after = sideways ? e.clientX > r.left + r.width / 2 : e.clientY > r.top + r.height / 2;
    over.parentElement.insertBefore(drag, after ? over.nextSibling : over);
  });
  document.addEventListener("drop", (e) => { if (LAYOUT.drag) e.preventDefault(); });
  let queued = false;
  new MutationObserver(() => {
    if (queued || LAYOUT.drag) return;
    queued = true;
    requestAnimationFrame(() => {
      queued = false;
      const v = $(".view.active");
      if (!v) return;
      decoratePanels(v);
      if (LAYOUT.loaded) applyLayout(v);
    });
  }).observe($(".content"), { childList: true, subtree: true });
}

async function showMemory() {
  let st;
  try { st = await api("GET", "/api/assistant/memory"); } catch (e) { return fail(e); }
  const when = (ts) => ts ? new Date(ts * 1000).toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : DASH;
  const info = h("div");
  // every embedding model that has vectors kept: switching back to one embeds nothing again
  const kept = h("div");
  const showStatus = (x) => {
    st = x;
    fill(info, h("div", { class: "chips" },
      h("span", { class: "chip" }, `${num(x.records, 0)} records`),
      h("span", { class: "chip" }, x.vectors_on ? `${num(x.embedded, 0)} embedded by ${x.model}${x.waiting ? `, ${num(x.waiting, 0)} waiting` : ""}` : "words and links only: no embedding model set"),
      x.links_on ? h("span", { class: "chip", title: "the link graph: records joined by the models, profiles, flags, variables, GPUs, failures and days they share" }, `${num(x.links, 0)} links over ${num(x.linked_things, 0)} things`) : null),
      x.error ? h("p", { class: "hint" }, x.error) : null);
    const others = (x.vector_models || []).filter((m) => !m.in_use);
    fill(kept, others.length ? h("div", { class: "stack", style: "gap:4px" },
      h("p", { class: "hint", style: "margin:0" }, "Vectors kept from other embedding models. Switch back to one and nothing is embedded again; free one to get its space back."),
      others.map((m) => h("div", { class: "row nowrap" }, h("span", { class: "mono-sm" }, m.model), h("span", { class: "muted mono-sm" }, `${num(m.vectors, 0)} vectors, ${m.dims} dims, last ${ago(m.last_indexed)}`),
        h("span", { class: "spacer" }), btn("Free", async () => {
          if (!(await confirmBox(`Delete the ${num(m.vectors, 0)} vectors ${m.model} made? Switching back to it would embed every record again.`, "Free"))) return;
          try { showStatus(await api("POST", "/api/assistant/memory/rebuild", { model: m.model })); toast(`Freed ${m.model}'s vectors.`, "ok"); } catch (e) { fail(e); }
        }, "sm")))) : null);
  };
  const row = (x, extra) => h("div", { class: "answer" },
    h("div", { class: "muted mono-sm" }, `${when(x.ts)} · ${x.source}`, extra ? ` · ${extra}` : ""), x.text);

  // Search: by meaning, words and links, as the assistant does
  const q = h("input", { type: "search", placeholder: "Search the memory, e.g. why did the coder crash", "aria-label": "Search the memory" });
  const results = h("div", { class: "stack" });
  const search = async () => {
    if (!q.value.trim()) return;
    try {
      const r = await api("POST", "/api/assistant/memory/search", { q: q.value, k: 12 });
      fill(results, r.results.length ? r.results.map((x) => row(x, `found by ${x.matched_by.join(" + ")}${x.similarity != null ? `, similarity ${x.similarity}` : ""}`))
        : h("div", { class: "empty" }, "Nothing found."));
    } catch (e) { fail(e); }
  };
  q.addEventListener("keydown", (e) => { if (e.key === "Enter") search(); });
  const searchPane = h("div", { class: "stack" }, h("div", { class: "row nowrap" }, q, btn("Search", search, "primary sm", "search")), results);

  // Browse: the records as stored, newest first, a page at a time
  const src = h("select", { "aria-label": "Kind of record" }, h("option", { value: "" }, "Every kind"),
    Object.entries(st.by_source || {}).sort().map(([k, v]) => h("option", { value: k }, `${k} (${num(v, 0)})`)));
  const filt = h("input", { type: "search", placeholder: "Containing…", "aria-label": "Records containing" });
  const list = h("div", { class: "stack" });
  const count = h("span", { class: "muted mono-sm", role: "status", "aria-live": "polite" });
  const more = btn("Older", () => page(false), "sm");
  let before = null;
  const page = async (fresh) => {
    if (fresh) { before = null; fill(list); }
    try {
      const qs = new URLSearchParams({ limit: "40" });
      if (src.value) qs.set("source", src.value);
      if (filt.value.trim()) qs.set("q", filt.value.trim());
      if (before != null) qs.set("before", String(before));
      const r = await api("GET", `/api/assistant/memory/records?${qs}`);
      list.append(...r.records.map((x) => row(x, x.embedded_by.length ? `embedded by ${x.embedded_by.join(", ")}` : "not embedded yet")));
      if (!list.children.length) fill(list, h("div", { class: "empty" }, "No records."));
      before = r.next_before;
      more.style.display = before == null ? "none" : "";
      count.textContent = `${num(list.querySelectorAll(".answer").length, 0)} of ${num(r.total, 0)}`;
    } catch (e) { fail(e); }
  };
  src.onchange = () => page(true);
  filt.addEventListener("keydown", (e) => { if (e.key === "Enter") page(true); });
  const browsePane = h("div", { class: "stack", style: "display:none" },
    h("div", { class: "row nowrap" }, src, filt, btn("Show", () => page(true), "sm")), count, list, more);

  const tabs = h("div", { class: "seg", role: "tablist", style: "align-self:flex-start" });
  const show = (which) => {
    searchPane.style.display = which === "search" ? "" : "none";
    browsePane.style.display = which === "browse" ? "" : "none";
    tabs.querySelectorAll("button").forEach((b) => { const on = b.dataset.pane === which; b.classList.toggle("on", on); b.setAttribute("aria-selected", on ? "true" : "false"); });
    if (which === "browse" && !list.children.length) page(true);
  };
  tabs.append(h("button", { "data-pane": "search", role: "tab", onclick: () => show("search") }, "Search"),
    h("button", { "data-pane": "browse", role: "tab", onclick: () => show("browse") }, "Browse"));
  showStatus(st);
  show("search");
  modal("The assistant's memory", h("div", { class: "stack" }, info, kept, tabs, searchPane, browsePane,
    h("p", { class: "hint", style: "margin:0" }, "Every question the assistant gets also searches this, and it sees the closest records. Each record is plain text from Argos's own tables (events, notes, profiles, benchmarks, checklist runs, loads, speeds). Set the embedding model in Settings → Assistant memory.")), [
    { label: "Update now", icon: "refresh", run: async () => { try { const r = await api("POST", "/api/assistant/memory/sync", { budget: 512 }); showStatus(r); toast(`Added ${r.result.added}, embedded ${r.result.embedded}.`, "ok"); } catch (e) { fail(e); } } },
    { label: "Re-embed everything", run: async () => { try { showStatus(await api("POST", "/api/assistant/memory/rebuild")); toast("This model's vectors were cleared; they rebuild in the background.", "ok"); } catch (e) { fail(e); } } },
    { label: "Close", run: (c) => c() }]);
}

// ── Boot ─────────────────────────────────────────────────────
function themeLabel() { $("#themeLabel").textContent = ArgosTheme.label(ArgosTheme.current()); }

function showThemes() {
  const T = ArgosTheme;
  const grid = h("div", { class: "stack" });
  const draft = { ...T.all()[T.current()] };
  const name = h("input", { type: "text", placeholder: "Name your theme", maxlength: 24, "aria-label": "Theme name" });
  const pickers = h("div", { class: "theme-pick" });
  const labels = { bg: "Background", fg: "Text", panel: "Panels", border: "Borders", red: "Accent" };
  // a tiny Argos window: sidebar, a card with two lines of text, the accent on the active page and a button
  const swatch = (c) => {
    const light = T.isLight(c);
    const side = `color-mix(in srgb, ${c.bg} ${light ? 55 : 70}%, ${light ? c.panel : "#000"})`;
    return h("span", { class: "theme-sw", style: `background:${c.bg}; border-color:${c.border}` },
      h("span", { class: "sw-side", style: `background:${side}` },
        h("i", { class: "sw-dot", style: `top:9px; background:${c.red}` }),
        h("i", { class: "sw-dot", style: `top:17px; background:${c.fg}; opacity:.45` }),
        h("i", { class: "sw-dot", style: `top:25px; background:${c.fg}; opacity:.45` })),
      h("span", { class: "sw-card", style: `background:${c.panel}; border-color:${c.border}` },
        h("i", { class: "sw-line", style: `top:6px; width:55%; background:${c.fg}` }),
        h("i", { class: "sw-line", style: `top:13px; width:35%; background:${c.fg}; opacity:.5` }),
        h("i", { class: "sw-btn", style: `background:${c.red}` })));
  };
  const card = (id, c) => h("button", {
    class: `theme-card${id === T.current() ? " on" : ""}`, title: T.label(id), "aria-pressed": String(id === T.current()),
    onclick: () => { T.choose(id); Object.assign(draft, c); name.value = T.isCustom(id) ? id : ""; themeLabel(); draw(); drawPick(); },
  }, swatch(c),
    h("span", { class: "theme-name" }, T.label(id), id === T.current() && h("span", { class: "on-word" }, "in use")),
    T.isCustom(id) && h("span", { class: "theme-del", title: "Delete", "aria-label": `Delete ${id}`, onclick: (e) => { e.stopPropagation(); T.remove(id); themeLabel(); draw(); } }, "×"));
  const draw = () => {
    const ids = Object.entries(T.all());
    const group = (title, list) => list.length && [h("h4", { class: "theme-group" }, title),
      h("div", { class: "theme-grid" }, list.map(([id, c]) => card(id, c)))];
    fill(grid, [
      group("Dark", ids.filter(([id, c]) => !T.isCustom(id) && !T.isLight(c))),
      group("Light", ids.filter(([id, c]) => !T.isCustom(id) && T.isLight(c))),
      group("Yours", ids.filter(([id]) => T.isCustom(id))),
    ].flat().filter(Boolean));
  };
  const drawPick = () => fill(pickers, T.KEYS.map((k) => h("label", { class: "theme-field" },
    h("input", { type: "color", value: draft[k], oninput: (e) => { draft[k] = e.target.value; T.apply("custom", draft); } }),
    h("span", {}, labels[k]))));
  const font = h("select", { onchange: (e) => T.setFont(e.target.value) },
    Object.keys(T.FONTS).map((f) => h("option", { value: f, selected: f === T.font() }, f)));
  draw(); drawPick();
  modal("Theme", h("div", { class: "stack" }, grid,
    h("h4", { class: "theme-h" }, "Make your own"), pickers,
    h("div", { class: "row nowrap" }, name, btn("Save", () => {
      const n = name.value.trim().toLowerCase().replace(/[^a-z0-9 _-]/g, "");
      if (!n) { toast("Give it a name.", "err"); return; }
      const r = T.save(n, draft);
      if (r === "limit") toast(`At most ${T.MAX_CUSTOM} of your own.`, "err");
      else if (r === "builtin") toast("That name is a built-in theme.", "err");
      else { toast("Saved.", "ok"); themeLabel(); draw(); }
    }, "primary sm", "check")),
    h("label", { class: "field" }, h("span", {}, "Font"), font),
    h("p", { class: "hint", style: "margin:0" }, "Yours are kept in this browser. Keep Text near white or black and put the colour in Accent; that reads best.")),
    [{ label: "Close", run: (c) => { T.apply(T.current()); c(); } }], () => ArgosTheme.apply(ArgosTheme.current()));
}

async function migrateBrowserProfiles() {
  // The first version kept profiles in localStorage; move them to the server once.
  let old;
  try { old = JSON.parse(localStorage.getItem("profiles") || "null"); } catch (e) { return; }
  if (!Array.isArray(old) || !old.length) return;
  let moved = 0;
  for (const p of old) {
    if (!p || !p.command) continue;
    try { await api("POST", "/api/profiles", { name: p.name || p.base_model || "profile", base_model: p.base_model || "", source: p.copied_from || "browser", launch_command: p.command }); moved++; } catch (e) { /* skip bad rows */ }
  }
  try { localStorage.removeItem("profiles"); } catch (e) { /* ignore */ }
  if (moved) { toast(`Moved ${moved} browser-saved profile(s) to the server.`, "ok"); await loadProfiles(); }
}

let pollTimer = null;
let tickCount = 0;
async function tick() {
  clearTimeout(pollTimer);
  let busy = false;
  tickCount++;
  try {
    await refreshLaunches();
    busy = S.launches.some((l) => l.running && !l.engine);
    if (S.view === "serverlogs") {
      loadServerLogs(false);
      if (RL.sel && $("#rlFollow").checked) loadRunLog(false);  // a log still being written grows here
      if (tickCount % 5 === 0) loadRunLogs();
    }
    if (S.view === "playground") await pollSelected(false);
    const downloading = S.downloads.some((d) => d.status === "running" || d.status === "queued");
    if (downloading || (S.view === "models" && tickCount % 4 === 0)) { await loadDownloads(); busy = busy || downloading; }
    const logsPane = $(".tabs[data-tabs=logs] button.on")?.dataset.pane;
    if (S.view === "logs" && (usageLive() || (logsPane === "gpu" && SHORT_RANGES.has(G.range)) || (logsPane === "requests" && SHORT_RANGES.has($("#rRange").value)) || tickCount % 10 === 0)) loadLogs();
    if (S.view === "schedule" && SC.pane === "live") loadLive();
    else if (tickCount % 20 === 3) loadLive();
    if (S.view === "inventory" && tickCount % 10 === 0) loadInventory();
    else if (tickCount % 40 === 5) loadInventory();
    if (tickCount % 20 === 1) refreshLogsNav();
    if (S.view === "assistant" && !A.busy && tickCount % 3 === 0) loadAssistant();
  } catch (e) { /* server restarting; try again */ }
  const liveLogs = S.view === "logs" && (SHORT_RANGES.has(G.range) || SHORT_RANGES.has($("#rRange").value));
  const usageLiveNow = S.view === "logs" && usageLive();
  if (document.hidden) { pollTimer = setTimeout(tick, 30000); return; }  // nobody is looking: poll rarely
  const usageGpu = S.view === "logs" && ($(".tabs[data-tabs=logs] button.on")?.dataset.pane || "gpu") === "gpu";
  pollTimer = setTimeout(tick, usageGpu ? (usageLiveNow ? 1000 : 2000)
    : busy || ["playground", "models", "assistant", "serverlogs"].includes(S.view) || (S.view === "schedule" && SC.pane === "live") || usageLiveNow ? 1500 : liveLogs ? 3000 : 8000);
}

function initTabs() {
  $$(".tabs[data-tabs]").forEach((bar) => bar.addEventListener("click", (e) => {
    const b = e.target.closest("button[data-pane]");
    if (!b) return;
    $$("button", bar).forEach((x) => x.classList.toggle("on", x === b));
    $$(".pane", bar.parentElement).forEach((p) => p.classList.toggle("on", p.dataset.pane === b.dataset.pane));
    if (e.isTrusted) lsSet(`argos.tab.${bar.dataset.tabs}`, b.dataset.pane);
    if (bar.dataset.tabs === "logs") loadLogs();
    else if (bar.dataset.tabs === "models" && b.dataset.pane === "loras") loadLoraTab();
    else if (bar.dataset.tabs === "models" && b.dataset.pane === "convert") loadConvertTab();
    else if (bar.dataset.tabs === "models" && b.dataset.pane === "train") loadTrainTab();
    else if (bar.dataset.tabs === "inventory") renderInvPane();
    else if (bar.dataset.tabs === "odysseus") loadOdyArea(b.dataset.pane);
    else if (bar.dataset.tabs === "schedule") { SC.pane = b.dataset.pane; if (SC.pane === "live") loadLive(); else loadSchedule(); }
    else if (bar.dataset.tabs === "servers" && b.dataset.pane === "local") loadLocal();
    else if (bar.dataset.tabs === "profiles" && b.dataset.pane === "defaults") loadServed();
    else if (bar.dataset.tabs === "profiles" && b.dataset.pane === "moe") loadMoe();
    else if (bar.dataset.tabs === "profiles" && b.dataset.pane === "temps") loadTemps();
    else if (bar.dataset.tabs === "profiles" && b.dataset.pane === "power") loadPower();
    else if (bar.dataset.tabs === "playground" && b.dataset.pane === "bench") loadBenchTab();
    else if (bar.dataset.tabs === "playground" && b.dataset.pane === "checklists") loadChecklistsTab();
    else if (bar.dataset.tabs === "playground" && b.dataset.pane === "autotune") loadAutotuneTab();
    else if (bar.dataset.tabs === "settings" && b.dataset.pane === "assistant") loadSettingsAssistant();
    else if (bar.dataset.tabs === "settings" && b.dataset.pane === "security") loadSecurity();
    else if (bar.dataset.tabs === "settings" && b.dataset.pane === "gateway") loadGateway();
    else if (bar.dataset.tabs === "settings" && b.dataset.pane === "mcp") loadMcp();
    else if (bar.dataset.tabs === "settings" && b.dataset.pane === "providers") loadProviders();
    else if (bar.dataset.tabs === "settings" && b.dataset.pane === "addons") loadAddons();
    else if (bar.dataset.tabs === "images" && b.dataset.pane === "draw") loadDraw();
  }));
}

function boot() {
  hydrateIcons();
  document.addEventListener("click", (e) => {
    const nav = e.target.closest("[data-view]");
    if (nav) { show(nav.dataset.view); return; }
    const act = e.target.closest("[data-action]");
    if (!act) return;
    const a = act.dataset.action;
    if (a === "new") resetBuilder();
    else if (a === "theme") showThemes();
    else if (a === "open-nav") document.body.classList.add("nav-open");
    else if (a === "close-nav") document.body.classList.remove("nav-open");
  });
  // Back / Forward (and a typed #view): show that page without adding another entry
  // a Back fires both events: only the first one shows the page, so its data is not fetched twice
  const fromHistory = () => { const v = location.hash.slice(1) || "overview"; if (v !== S.view) show(v, { replace: true }); };
  window.addEventListener("popstate", fromHistory);
  window.addEventListener("hashchange", fromHistory);
  themeLabel();
  $("#pSearch").addEventListener("input", debounce(renderProfiles, 120));
  $("#pModel").addEventListener("change", renderProfiles);
  $("#fSearch").addEventListener("input", debounce(renderPerf, 120));
  $("#fModel").addEventListener("change", renderPerf);
  $("#fCsv").onclick = exportCsv;
  $("#eSearch").addEventListener("input", debounce(renderFlagsTable, 120));
  $("#flagKinds").addEventListener("click", (e) => {
    const b = e.target.closest("button[data-k]");
    if (!b) return;
    FLAGS.kind = b.dataset.k;
    $$("#flagKinds button").forEach((x) => x.classList.toggle("on", x === b));
    renderFlagsTable();
  });
  $("#flagAdd").onclick = () => flagForm();
  $("#flagImport").onclick = flagImport;
  $("#flagRemoved").onclick = () => { FLAGS.showRemoved = !FLAGS.showRemoved; renderFlagsTable(); };
  $("#iRefresh").onclick = loadIntegrations;
  fill($("#ivRefresh"), icon("refresh"), "Scan");
  $("#ivRefresh").onclick = refreshInventory;
  $("#mSearch").addEventListener("input", debounce(renderLibrary, 120));
  $("#mRescan").onclick = async () => {
    const b = $("#mRescan");
    b.disabled = true;
    try {
      const r = await api("POST", "/api/library/rescan");
      const e = r.engine;
      toast(e && e.ok ? `${r.models} model files here · the engine lists ${e.models}${e.changed ? " (updated)" : ""}`
        : e ? `${r.models} model files here · engine: ${e.error || "no answer"}` : `${r.models} model files here`, e && !e.ok ? "err" : "ok");
    } catch (err) { fail(err); }
    b.disabled = false;
    loadLibrary(); loadDownloads();
    if (typeof loadLoraTab === "function") { LB.key = null; loadLoraTab(); }
  };
  $("#dSearch").onclick = hfSearch;
  $("#dQuery").addEventListener("keydown", (e) => { if (e.key === "Enter") hfSearch(); });
  $("#rRange").addEventListener("change", loadRequests);
  $("#rModel").addEventListener("change", loadRequests);
  $("#eKind").addEventListener("change", loadEvents);
  $("#eLevel").addEventListener("change", loadEvents);
  $("#eQuery").addEventListener("input", debounce(loadEvents, 250));
  $("#eAskBtn").onclick = askAboutEvents;
  $("#eAsk").addEventListener("keydown", (e) => { if (e.key === "Enter") askAboutEvents(); });
  if (window.ResizeObserver) new ResizeObserver(debounce(() => { if (S.view === "logs" && G.data) renderGpu(); }, 150)).observe($("#gCharts"));
  initTabs();
  $$(".tabs[data-tabs]").forEach((bar) => {  // back to the tab the page was refreshed on
    const want = lsGet(`argos.tab.${bar.dataset.tabs}`);
    const b = want && bar.querySelector(`button[data-pane="${CSS.escape(want)}"]`);
    if (!b) return;  // only the markup: the view's own loader runs when it is shown, not fourteen at boot
    $$("button", bar).forEach((x) => x.classList.toggle("on", x === b));
    $$(".pane", bar.parentElement).forEach((p) => p.classList.toggle("on", p.dataset.pane === want));
    if (bar.dataset.tabs === "schedule") SC.pane = want;
  });
  initPanels();
  $("#aMemory").onclick = showMemory;
  $("#bOdysseus").onclick = sendToOdysseus;
  $("#addNote").onclick = addNote;
  $("#notesBtn").onclick = () => toggleNotesMenu();
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && NOTES.menu) toggleNotesMenu(false); });
  $("#sysmonBtn").onclick = () => toggleSysmon();
  document.addEventListener("visibilitychange", () => { if (!document.hidden && SM.card && !SM.timer && !SM.busy) smTick(); });
  if (smSaved().open) toggleSysmon(true);
  loadNotes();
  loadGpuBars();
  setInterval(loadGpuBars, 8000);
  checkDefaultPassword();
  document.addEventListener("visibilitychange", () => { if (!document.hidden) loadGpuBars(); });
  initBuilder();
  initPlayground();
  initServerLogs();
  initRunLogs();
  initCallers();
  initAssistant();
  fillImportSelect();
  loadSettings().then((st) => { B.format = st.builder.command_format; }).catch(() => {})
    .finally(() => show(location.hash.slice(1) || "overview", { replace: true }));
  // Only what every page shows. The library, catalog, downloads, traits and integrations wait for the page that
  // uses them (onShow); the two nav badges follow a few seconds later, one after the other.
  Promise.all([loadProfiles(), loadModels()]).then(migrateBrowserProfiles).catch(fail);
  setTimeout(async () => {
    try {
      const st = await api("GET", "/api/assistant/status");
      A.state = A.state ? { ...A.state, models: st.models } : { messages: [], models: st.models };
      assistantNav();
    } catch (e) { /* the dot is optional */ }
    // Just the number. Asking for every run made the first page load carry the whole history for a badge.
    try { const r = await api("GET", "/api/runs?limit=1"); $("#navPerf").textContent = (r.total ?? r.runs.length) || ""; } catch (e) { /* ignore */ }
  }, 4000);
  tick();
}

// after every page script (images.js adds its view and icons) has run
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot); else boot();


// ── Profiles → Temperature: each profile's sampling (no reload) and temperature sweeps (temps.py) ──
let tempsTimer = null;
async function loadTemps() {
  let D;
  try { D = await api("GET", "/api/temps"); } catch (e) { fill($("#pTemps"), h("p", { class: "hint" }, e.message)); return; }
  clearTimeout(tempsTimer);
  const running = (D.sweeps || []).find((s) => s.state === "running");
  if (running && $("#pTemps").offsetParent) tempsTimer = setTimeout(loadTemps, 3000);
  const head = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Temperature"), offPill("temperature")),
    h("p", { class: "hint" }, "How much a model gambles on each word. Low: the same, likeliest answer every time (code, facts, tool calls). High: more varied writing, and more slips: a test of Gemma writing code passed 87 of 92 hidden checks at 0.2 and 52 at 1.0. Many apps send 1.0 whatever the model, so a profile can force its own."),
    h("p", { class: "hint", style: "margin:0" }, `A sweep asks the model ${D.questions} questions with one right answer (smart) and one short story several times (creative: how different the stories are) at each temperature, and draws both. It runs on the loaded model through the engine, one sweep at a time.`));
  fill($("#pTemps"), head, ...D.profiles.map((p) => tempsCard(p, D.sweeps || [], !!running)));
}

function tempsCard(p, sweeps, busy) {
  const r = p.sampling || {};
  const mode = h("select", {}, [["", "as the app sends"], ["default", "when the app sends none"], ["force", "always (replace the app's)"]]
    .map(([v, l]) => h("option", { value: v, selected: (r.mode || "") === v && (v !== "" || !r.mode) }, l)));
  const t = r.temperature ?? 0.6;
  const slider = h("input", { type: "range", min: 0, max: 2, step: 0.05, value: t, style: "flex:1;min-width:140px" });
  const num = h("input", { type: "number", min: 0, max: 2, step: 0.05, value: r.temperature ?? "", placeholder: "0.6", style: "width:80px" });
  slider.addEventListener("input", () => { num.value = slider.value; });
  num.addEventListener("input", () => { if (num.value !== "") slider.value = num.value; });
  const opt = (k, ph) => h("input", { type: "number", min: 0, step: k === "top_k" ? 1 : 0.01, value: r[k] ?? "", placeholder: ph, style: "width:80px" });
  const topP = opt("top_p", "top-p"), topK = opt("top_k", "top-k"), minP = opt("min_p", "min-p");
  const save = async (temp) => {
    if (temp != null) { num.value = temp; slider.value = temp; if (!mode.value) mode.value = "force"; }
    const b = mode.value ? { model: p.label, mode: mode.value, temperature: num.value, top_p: topP.value, top_k: topK.value, min_p: minP.value } : { model: p.label, clear: true };
    try { await api("PUT", "/api/temps/sampling", b); toast(mode.value ? `Saved: ${p.name}'s next request uses it, no reload.` : "Back to what apps send.", "ok"); loadTemps(); } catch (e) { fail(e); }
  };
  const live = sweeps.find((s) => s.model === p.model || s.model === p.label);
  const sweep = live && live.state === "running"
    ? h("div", { class: "row", style: "gap:8px;align-items:center" }, h("span", { class: "pill" }, `sweeping ${live.done}/${live.total}`),
        btn("Stop", async () => { try { await api("POST", `/api/temps/sweep/${live.id}/stop`); loadTemps(); } catch (e) { fail(e); } }, "sm ghost"))
    : btn("Run a sweep", () => runSweep(p), "sm", "play");
  if (busy && !(live && live.state === "running")) sweep.disabled = true;
  const results = [...(p.results || [])].reverse();
  if (live && live.state === "running" && live.points.length) results.unshift({ kind: "sweep", points: live.points, best: live.best, at: live.started, partial: true });
  return h("div", { class: "card" },
    h("div", { class: "card-head" }, h("h2", {}, p.name), h("span", { class: "hint", style: "margin-left:8px" }, p.model),
      h("span", { class: "spacer" }), p.running ? h("span", { class: "pill ok" }, "loaded") : h("span", { class: "pill" }, "not loaded")),
    h("div", { class: "fields" },
      h("label", { class: "field" }, h("span", {}, "Use a temperature"), mode),
      h("label", { class: "field wide" }, h("span", {}, "Temperature (0 = always the likeliest word; 1+ = gambles more)"), h("div", { class: "row", style: "gap:8px;align-items:center" }, slider, num)),
      h("label", { class: "field" }, h("span", {}, "Also (optional)"), h("div", { class: "row", style: "gap:6px" }, topP, topK, minP))),
    h("div", { class: "row", style: "gap:8px;margin-top:8px;flex-wrap:wrap" }, btn("Save", () => save(), "sm primary", "save"), sweep,
      btn("Add my own results", () => addTempResults(p), "sm ghost", "plus"),
      live && live.state === "failed" ? h("span", { class: "warn-text" }, live.error) : null),
    ...results.slice(0, 3).map((res) => tempsResult(p, res, r.temperature, save)));
}

function runSweep(p) {
  const temps = h("input", { type: "text", value: "0, 0.2, 0.4, 0.6, 0.8, 1.0, 1.2" });
  const samples = h("input", { type: "number", min: 1, max: 5, value: 1 });
  const think = h("input", { type: "checkbox" });
  modal(`Sweep ${p.name}`, h("div", { class: "fields" },
    h("label", { class: "field wide" }, h("span", {}, "Temperatures"), temps),
    h("label", { class: "field" }, h("span", {}, "Ask each question (times)"), samples),
    h("label", { class: "check wide" }, think, "Let it think first (slower; for models that reason before answering)"),
    h("small", { class: "hint wide" }, `${p.running ? "" : "It is not loaded: the engine loads it first. "}Each temperature is 16 questions and 4 stories; at a few seconds each, 7 temperatures take a few minutes. Chats on this model wait their turn meanwhile.`)),
  [{ label: "Cancel", run: (c) => c() }, { label: "Run", cls: "primary", run: async (close) => {
    try { await api("POST", "/api/temps/sweep", { model: p.model, temps: temps.value.split(",").map(Number).filter((x) => !Number.isNaN(x)), samples: Number(samples.value), thinking: think.checked }); close(); loadTemps(); } catch (e) { fail(e); }
  } }]);
}

function addTempResults(p) {
  const label = h("input", { type: "text", placeholder: "coding test, hidden checks" });
  const rows = h("textarea", { rows: 4, spellcheck: "false", placeholder: "0.2: 87/92, 0 broken\n0.6: 85/92\n1.0: 52/92, 2 broken" });
  modal(`Your results for ${p.name}`, h("div", { class: "fields" },
    h("label", { class: "field wide" }, h("span", {}, "What you measured"), label),
    h("label", { class: "field wide" }, h("span", {}, "One temperature a line: temp: passed/total (, N broken)"), rows)),
  [{ label: "Cancel", run: (c) => c() }, { label: "Add", cls: "primary", run: async (close) => {
    const points = rows.value.split("\n").map((l) => l.match(/^\s*([\d.]+)\s*:\s*(\d+)\s*\/\s*(\d+)(?:.*?(\d+)\s*broken)?/i)).filter(Boolean)
      .map((m) => ({ temp: Number(m[1]), passed: Number(m[2]), total: Number(m[3]), broken: Number(m[4] || 0) }));
    try { await api("POST", "/api/temps/results", { model: p.model, label: label.value, points }); close(); loadTemps(); } catch (e) { fail(e); }
  } }]);
}

function tempsResult(p, res, now, save) {
  const pts = res.points || [];
  const sweep = res.kind === "sweep";
  const series = [{ key: "accuracy", name: sweep ? "Right answers (smart)" : `Passed (${res.label || "my test"})`, color: "var(--s1)" }];
  if (sweep) series.push({ key: "variety", name: "Variety (creative)", color: "var(--s2)" });
  const when = res.at ? new Date(res.at * 1000).toLocaleString() : "";
  const title = sweep ? `Sweep${res.partial ? " (running)" : ""}${res.thinking ? ", thinking" : ""} · ${when}` : `${res.label || "My results"} · ${when}`;
  const tableRows = pts.map((q) => [q.temp, `${q.correct}/${q.total} (${Math.round(q.accuracy * 100)}%)`,
    sweep ? (q.variety == null ? "not measured" : `${Math.round(q.variety * 100)}%`) : (q.broken ? `${q.broken} broken` : DASH),
    sweep ? (q.cut ? `${q.cut} ran out of room` : DASH) : null].filter((v) => v !== null));
  return h("div", { style: "margin-top:12px" },
    h("div", { class: "row", style: "gap:8px;align-items:center" }, h("strong", {}, title), h("span", { class: "spacer", style: "flex:1" }),
      res.best != null ? btn(`Use ${res.best}`, () => save(res.best), "sm", "check") : null,
      res.id ? btn("Remove", async () => { try { await api("DELETE", `/api/temps/results/${res.id}`); loadTemps(); } catch (e) { fail(e); } }, "sm ghost") : null),
    tempChart(pts, series, res.best, now),
    h("details", {}, h("summary", { class: "hint" }, "Table"), simpleTable(sweep ? ["Temperature", "Right answers", "Variety", "Cut off while thinking"] : ["Temperature", "Passed", "Broken"], tableRows)),
    sweep && pts.some((q) => q.cut) ? h("p", { class: "hint" }, "Some answers used all their tokens before saying anything: a thinking model that thinks longer the hotter it runs. They count as wrong.") : null);
}

// One 0-100% axis for both series (both are shares), temperature along the bottom; hover shows each temperature.
function tempChart(pts, series, best, now) {
  const NS = "http://www.w3.org/2000/svg";
  const s = (tag, attrs, ...kids) => { const e = document.createElementNS(NS, tag); for (const [k, v] of Object.entries(attrs || {})) e.setAttribute(k, v); kids.forEach((k) => k && e.append(k)); return e; };
  const W = 640, H = 220, L = 38, R = 120, T = 10, B = 28;
  const maxT = Math.max(1.2, ...pts.map((p) => p.temp)), x = (t) => L + (t / maxT) * (W - L - R), y = (v) => T + (1 - v) * (H - T - B);
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": `${series.map((q) => q.name).join(" and ")} by temperature` });
  const grid = s("g", { class: "grid" }), axis = s("g", { class: "axis" });
  for (const v of [0, 0.25, 0.5, 0.75, 1]) {
    grid.append(s("line", { x1: L, x2: W - R, y1: y(v), y2: y(v) }));
    axis.append(s("text", { x: L - 6, y: y(v) + 3, "text-anchor": "end" }, document.createTextNode(`${v * 100}%`)));
  }
  for (let t = 0; t <= maxT + 1e-9; t += 0.2) axis.append(s("text", { x: x(t), y: H - 10, "text-anchor": "middle" }, document.createTextNode(t.toFixed(1))));
  axis.append(s("text", { x: (L + W - R) / 2, y: H, "text-anchor": "middle" }, document.createTextNode("temperature")));
  svg.append(grid, axis);
  const marks = s("g", { class: "mark" });
  const vline = (t, text) => { if (t == null || t > maxT) return; marks.append(s("line", { x1: x(t), x2: x(t), y1: T, y2: H - B }), s("text", { class: "lbl", x: x(t) + 4, y: H - B - 6 }, document.createTextNode(text))); };
  vline(best, `best ${best}`);
  if (now != null && now !== best) vline(now, `now ${now}`);
  svg.append(marks);
  for (const q of series) {
    const pp = pts.filter((p) => p[q.key] != null);
    if (!pp.length) continue;
    svg.append(s("path", { class: "ser", stroke: q.color, d: pp.map((p, i) => `${i ? "L" : "M"}${x(p.temp)},${y(p[q.key])}`).join(" ") }));
    pp.forEach((p) => svg.append(s("circle", { class: "dot", cx: x(p.temp), cy: y(p[q.key]), r: 4, fill: q.color })));
    const last = pp[pp.length - 1];  // direct label at the line's end, in text ink
    svg.append(s("text", { class: "lbl", x: x(last.temp) + 8, y: y(last[q.key]) + 3 }, document.createTextNode(q.name.split(" (")[0])));
  }
  const hair = s("line", { class: "hair", y1: T, y2: H - B, visibility: "hidden" });
  svg.append(hair);
  const tip = h("div", { class: "tip" });
  const box = h("div", { class: "tchart" }, svg, tip,
    h("div", { class: "tkey" }, series.map((q) => h("span", {}, h("i", { style: `background:${q.color}` }), q.name))));
  const hit = s("rect", { x: L, y: T, width: W - L - R, height: H - T - B, fill: "transparent" });
  svg.append(hit);
  hit.addEventListener("mousemove", (ev) => {
    if (!pts.length) return;
    const r = svg.getBoundingClientRect(), mx = (ev.clientX - r.left) * (W / r.width);
    const p = pts.reduce((a, b) => (Math.abs(x(b.temp) - mx) < Math.abs(x(a.temp) - mx) ? b : a));
    hair.setAttribute("x1", x(p.temp)); hair.setAttribute("x2", x(p.temp)); hair.setAttribute("visibility", "visible");
    fill(tip, h("div", {}, h("b", {}, `temperature ${p.temp}`)), ...series.filter((q) => p[q.key] != null).map((q) =>
      h("div", {}, h("i", { style: `display:inline-block;width:10px;height:2px;margin-right:6px;vertical-align:middle;background:${q.color}` }),
        q.key === "accuracy" ? `${p.correct}/${p.total} right` : `${Math.round(p[q.key] * 100)}% varied`)),
      p.broken ? h("div", {}, `${p.broken} broken`) : null, p.cut ? h("div", {}, `${p.cut} cut off while thinking`) : null);
    tip.style.display = "block";
    tip.style.left = `${Math.min((x(p.temp) / W) * r.width + 12, r.width - 150)}px`; tip.style.top = "8px";
  });
  hit.addEventListener("mouseleave", () => { tip.style.display = "none"; hair.setAttribute("visibility", "hidden"); });
  return box;
}
