"use strict";
/* Argos UI: Images -> From a drawing. Your drawing into rigged, coloured 3D models with Blender (fixed
   algorithms, no AI), many versions at a time; your stars teach a small taste model which settings to try
   next. The engine answers /api/draw/* (internal/draw). "Keep in gallery" copies a model into the Images
   gallery marked "Blender · no AI"; "3D figure" sends its picture on to ComfyUI, and what that makes is AI.
   Nothing comes back from the gallery into this panel. Loaded after images.js (h, fill, api, toast, icon,
   imgStars, imgToTray, imgRefresh). */

Object.assign(ICONS, {
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v12"/>',
});

const DRAW_SOURCES = { manual: "Exactly the settings you set by hand", start: "First batch: the defaults and spread around them",
  taste: "Picked by the taste model from your stars", anchor: "A small change to the model you picked with More like this",
  tweak: "Exactly the settings your words asked for", wild: "Fully random settings, to try something new" };
const DRAW_SIDES = ["front", "back", "side"];

const DR = { me: null, space: [], list: [], p: null, poll: null, view: "batch", flipped: {}, selecting: false, picked: new Set(),
  sliders: null, err: "" };

const drawFile = (pid, vid, name) => `/api/draw/files/${pid}/${vid}/${name}`;
const drawLabel = (k) => (DR.space.find((x) => x.name === k) || {}).label || k;
function drawFmt(k, v) { const p = DR.space.find((x) => x.name === k); return p && p.options ? (p.options[v] ?? v) : v; }

async function loadDraw() {
  const box = $("#drawPanel");
  if (!box) return;
  try {
    if (!DR.me) { DR.me = await api("GET", "/api/draw/me"); DR.space = await api("GET", "/api/draw/space"); }
    DR.list = await api("GET", "/api/draw/projects");
    DR.err = "";
  } catch (e) { DR.err = e.message; }
  if (DR.p) { await drawOpen(DR.p.id); return; }
  renderDrawHome();
}

function drawBlenderNote() {
  if (!DR.me || DR.me.blender) return null;
  return h("div", { class: "card" }, h("p", { class: "hint", style: "margin:0" }, "Blender isn't installed yet. ",
    h("a", { href: "#servers", onclick: () => setTimeout(() => { const t = document.querySelector('[data-tabs="servers"] [data-pane="local"]'); if (t) t.click(); }, 50) }, "Engines → Others → Blender"),
    ": press Install (about 400 MB, CPU only), or point it at an argos-blender container."));
}

function renderDrawHome() {
  clearInterval(DR.poll);
  const box = $("#drawPanel");
  const name = h("input", { type: "text", maxlength: 80, placeholder: "Goblin scout", "aria-label": "Name" });
  const file = h("input", { type: "file", accept: "image/png,image/jpeg,image/webp", "aria-label": "Drawing" });
  const up = btn("Upload", async () => {
    if (!file.files[0]) { toast("Pick a drawing first.", "err"); return; }
    const fd = new FormData(); fd.append("name", name.value); fd.append("drawing", file.files[0]);
    up.disabled = true;
    try {
      const r = await fetch("/api/draw/projects", { method: "POST", body: fd, credentials: "same-origin" });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || `HTTP ${r.status}`);
      await drawOpen(j.id);
    } catch (e) { fail(e); }
    up.disabled = false;
  }, "primary", "upload");
  fill(box,
    DR.err ? h("div", { class: "card" }, h("p", { class: "warn-text", style: "margin:0" }, DR.err)) : null,
    drawBlenderNote(),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "New drawing"), h("span", { class: "pill ok" }, "Blender · no AI")),
      h("p", { class: "hint", style: "margin-top:0" }, "Draw one character or object, front view, arms away from the body, on plain paper. Blender fills the outline, gives it depth, paints your drawing on and adds bones. No AI makes the shape, colours or rig, so these models need no Steam AI disclosure. Your stars only teach it which settings to try next."),
      h("div", { class: "row", style: "gap:8px;flex-wrap:wrap" }, h("label", { class: "field" }, h("span", {}, "Name"), name),
        h("label", { class: "field" }, h("span", {}, "Drawing (PNG, JPEG or WebP)"), file), up)),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Your drawings")),
      DR.list.length ? h("div", { class: "img-grid" }, DR.list.map((p) => h("div", { class: "img-card" },
        h("div", { class: "img-name" }, p.name),
        h("button", { class: "img-pic", "aria-label": `Open ${p.name}`, onclick: () => drawOpen(p.id) },
          h("img", { src: p.best ? drawFile(p.id, p.best, "front.png") : `/api/draw/files/${p.id}/drawing`, alt: "", loading: "lazy" })),
        h("div", { class: "img-foot" }, h("span", { class: "muted mono-sm" }, `${p.variants} models · ${p.rated} rated`)))))
        : h("p", { class: "empty" }, "Nothing yet. Upload a drawing above.")));
}

function drawRunning() { return DR.p && DR.p.batches.some((b) => b.status === "queued" || b.status === "running"); }
const drawLast = () => (DR.p.batches.length ? DR.p.batches[DR.p.batches.length - 1] : null);

async function drawOpen(id) {
  if (!DR.p || DR.p.id !== id) { DR.view = "batch"; DR.selecting = false; DR.picked.clear(); DR.sliders = null; }
  try { DR.p = await api("GET", `/api/draw/projects/${id}`); } catch (e) { DR.p = null; fail(e); renderDrawHome(); return; }
  renderDrawProject();
  clearInterval(DR.poll);
  DR.poll = setInterval(async () => {
    if (!drawRunning() || !document.getElementById("drawPanel")?.offsetParent) return;
    try { DR.p = await api("GET", `/api/draw/projects/${id}`); } catch (e) { return; }
    if (!drawRunning()) { DR.view = "batch"; renderDrawProject(); toast("Batch finished. Rate the new models: 1 to 5 on a focused card.", "ok"); }
    else drawStatus();
  }, 1500);
}

function drawShown() {
  let v = DR.p.variants.filter((x) => x.status !== "pending" && x.status !== "deleted");
  const lb = drawLast();
  if (DR.view === "batch" && lb) v = v.filter((x) => x.batch === lb.n);
  if (DR.view.startsWith("b:")) v = v.filter((x) => x.batch === +DR.view.slice(2));
  if (DR.view === "unrated") v = v.filter((x) => x.status === "ok" && !x.stars);
  if (DR.view === "top") v = v.filter((x) => x.stars >= 4).sort((a, b) => b.stars - a.stars);
  return DR.view === "top" ? v : v.slice().reverse();
}

function drawStatus() {
  const el = $("#drawStatus");
  if (!el) return;
  const b = drawLast();
  if (!b) fill(el, h("p", { class: "hint", style: "margin:0" }, "No models yet. Make a first batch."));
  else if (b.status === "queued" || b.status === "running")
    fill(el, h("p", { style: "margin:0 0 6px" }, `Making batch ${b.n}: ${b.done} of ${b.total}`),
      h("div", { class: "draw-bar", role: "progressbar", "aria-valuemin": 0, "aria-valuemax": b.total, "aria-valuenow": b.done },
        h("div", { style: `width:${b.total ? (100 * b.done) / b.total : 0}%` })));
  else if (b.status === "failed") fill(el, h("p", { class: "warn-text", style: "margin:0" }, `Batch ${b.n} failed: ${b.error}`));
  else fill(el, h("p", { class: "hint", style: "margin:0" }, `Batch ${b.n} done${b.note ? ": " + b.note : ""}.`));
  const mk = $("#drawMake");
  if (mk) mk.disabled = drawRunning();
}

function drawBest() {
  let b = null;
  for (const v of DR.p.variants) if (v.status === "ok" && v.stars && (!b || v.stars > b.stars)) b = v;
  const d = {};
  DR.space.forEach((p) => { d[p.name] = p.default; });
  return b ? { ...d, ...b.params } : d;
}

async function drawMakeBatch(body) {
  try { DR.p = await api("POST", `/api/draw/projects/${DR.p.id}/batches`, body); DR.view = "batch"; renderDrawProject(); }
  catch (e) { fail(e); }
}

function renderDrawProject() {
  const P = DR.p, box = $("#drawPanel");
  const live = P.variants.filter((v) => v.status !== "deleted"), rated = live.filter((v) => v.stars).length;
  const count = h("select", { "aria-label": "How many" }, [6, 12, 24, 48, 100].filter((n) => n <= (DR.me?.max_batch || 100)).map((n) => h("option", { value: n, selected: n === 12 }, String(n))));
  const explore = h("input", { type: "range", min: 0, max: 1, step: 0.05, value: 0.3, "aria-label": "Refine favourites or try new things" });
  const wild = h("input", { type: "number", min: 0, max: 20, value: 2, style: "width:80px", "aria-label": "Wild cards" });
  const tweak = DR.me?.tweak ? h("textarea", { rows: 2, placeholder: "bigger head, chunkier low poly, darker colours", "aria-label": "Tweak in words" }) : null;
  const hand = h("details", {}, h("summary", { class: "hint" }, "Set settings by hand (optional)"));
  const sliders = h("div", {});
  const vals = DR.sliders || drawBest();
  for (const [g, t] of [["shape", "Shape"], ["colour", "Colour"], ["rig", "Rig"]]) {
    sliders.append(h("h4", { style: "margin:10px 0 4px" }, t));
    for (const p of DR.space.filter((x) => x.group === g)) {
      const out = h("output", {}, String(drawFmt(p.name, vals[p.name])));
      const i = h("input", { type: "range", min: p.min, max: p.max, step: p.kind === "float" ? 0.01 : 1, value: vals[p.name], style: "width:100%", "aria-label": p.label, dataset: { name: p.name } });
      i.addEventListener("input", () => { out.textContent = drawFmt(p.name, +i.value); });
      sliders.append(h("label", { class: "field wide", title: p.help }, h("span", {}, p.label, ": ", out), i, h("small", { class: "hint" }, p.help)));
    }
  }
  hand.append(h("p", { class: "hint" }, "Starts from your best-rated model. The first model uses exactly these; the rest vary a little around them."), sliders,
    btn("Reset to my best", () => { DR.sliders = null; renderDrawProject(); }, "sm ghost"));
  const make = btn("Make batch", () => {
    const body = { count: +count.value, explore: +explore.value, wild: +wild.value, tweak: tweak ? tweak.value.trim() : "" };
    if (hand.open) { body.params = {}; sliders.querySelectorAll("input").forEach((i) => { body.params[i.dataset.name] = +i.value; }); DR.sliders = body.params; }
    drawMakeBatch(body);
  }, "primary", "play");
  make.id = "drawMake";
  const locks = Object.entries(P.locks || {});
  const shared = h("input", { type: "checkbox", checked: !!P.shared });
  shared.addEventListener("change", async () => { try { DR.p = await api("PATCH", `/api/draw/projects/${P.id}`, { shared: shared.checked }); drawTaste(); } catch (e) { fail(e); } });
  const switcher = DR.list.length > 1 ? h("select", { "aria-label": "Switch drawing", style: "flex:1;min-width:0" }, DR.list.map((d) => h("option", { value: d.id, selected: d.id === P.id }, d.name))) : null;
  if (switcher) switcher.addEventListener("change", () => drawOpen(switcher.value));
  let delArmed = false;
  const del = btn("Delete this drawing", async () => {
    if (!delArmed) { delArmed = true; del.lastChild.textContent = "Press again: delete it and every model"; return; }
    try { await api("DELETE", `/api/draw/projects/${P.id}`); DR.p = null; loadDraw(); } catch (e) { fail(e); }
  }, "sm ghost danger", "trash");

  const side = h("div", { class: "img-form stack" },
    drawBlenderNote(),
    h("div", { class: "card" }, h("div", { class: "row", style: "gap:8px;margin-bottom:8px" },
        btn("All drawings", () => { DR.p = null; clearInterval(DR.poll); loadDraw(); }, "sm ghost", "chevron-left"), switcher),
      h("div", { class: "card-head" }, h("h2", {}, P.name), h("span", { class: "pill ok" }, "Blender · no AI")),
      h("img", { src: `/api/draw/files/${P.id}/drawing`, alt: "Your drawing", class: "draw-drawing" }),
      h("p", { class: "hint", style: "margin-bottom:0" }, `${live.length} models, ${rated} rated`)),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Next batch")),
      h("label", { class: "field" }, h("span", {}, "How many"), count),
      h("label", { class: "field" }, h("span", {}, "Refine favourites ↔ try new things"), explore),
      h("label", { class: "field" }, h("span", {}, "Wild cards (fully random models added)"), wild),
      tweak ? h("label", { class: "field" }, h("span", {}, "Tweak in words (optional, the Assistant's model picks the numbers)"), tweak) : null,
      hand, h("div", { class: "row", style: "margin-top:8px" }, make)),
    h("div", { class: "card", id: "drawStatus" }),
    h("div", { class: "card", id: "drawTaste" }, h("div", { class: "card-head" }, h("h2", {}, "What you like so far")), h("p", { class: "hint" }, "Rate a few models first.")),
    h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Locked settings")),
      locks.length ? h("ul", { style: "margin:0;padding-left:18px" }, locks.map(([k, v]) => h("li", {}, `${drawLabel(k)}: ${drawFmt(k, v)} `,
        btn("Unlock", async () => { const l = { ...P.locks }; delete l[k]; try { DR.p = await api("PUT", `/api/draw/projects/${P.id}/locks`, { locks: l }); renderDrawProject(); } catch (e) { fail(e); } }, "sm ghost"))))
        : h("p", { class: "hint", style: "margin:0" }, "None. Lock a setting from a model's Settings to keep it in every batch."),
      h("label", { class: "check", style: "margin-top:8px" }, shared, "Learn from my ratings on other drawings too")),
    del);

  const tabs = h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" },
    [["batch", "Latest batch"], ["unrated", "Unrated"], ["top", "4★ and up"], ["all", "All"]].map(([k, t]) =>
      btn(t, () => { DR.view = k; renderDrawProject(); }, DR.view === k ? "sm primary" : "sm")));
  if (P.batches.length) {
    const pick = h("select", { "aria-label": "Pick a batch" }, h("option", { value: "" }, "Pick a batch…"),
      P.batches.slice().reverse().map((b) => h("option", { value: `b:${b.n}`, selected: DR.view === `b:${b.n}` },
        `Batch ${b.n} · ${new Date(b.created).toLocaleDateString()}${b.note ? " · " + b.note.slice(0, 40) : ""}`)));
    pick.addEventListener("change", () => { if (pick.value) { DR.view = pick.value; renderDrawProject(); } });
    tabs.append(pick);
  }
  tabs.append(h("span", { class: "spacer" }), btn(DR.selecting ? "Done selecting" : "Select", () => { DR.selecting = !DR.selecting; DR.picked.clear(); renderDrawProject(); }, "sm"));
  const selbar = DR.selecting ? h("div", { class: "row", style: "gap:6px;margin:8px 0" }, h("span", {}, `${DR.picked.size} selected`),
    btn("Select all shown", () => { drawShown().forEach((v) => DR.picked.add(v.id)); renderDrawProject(); }, "sm"),
    btn("Delete selected", async () => {
      if (!DR.picked.size) return;
      if (!(await confirmBox(`Delete ${DR.picked.size} model(s)? Their files go; their stars still teach the taste model.`, "Delete"))) return;
      try { await api("POST", `/api/draw/projects/${P.id}/variants/delete`, { ids: [...DR.picked] }); DR.picked.clear(); await drawOpen(P.id); } catch (e) { fail(e); }
    }, "sm danger", "trash")) : null;
  const vs = drawShown();
  const grid = h("div", { class: "draw-grid", id: "drawGrid" }, vs.length ? vs.map((v) => drawCard(v)) : h("p", { class: "empty" }, drawRunning() ? "Blender is making this batch." : "Nothing here."));
  const results = h("div", { class: "img-results stack" }, h("div", { class: "card" }, tabs, selbar, grid,
    h("p", { class: "hint", style: "margin-bottom:0" }, "Keys on a focused model: 1 to 5 rate and go on, 0 clears, arrows move, f turns, m makes more like it.")));
  fill(box, h("div", { class: "img-layout" }, side, results));
  drawStatus();
  drawTaste();
}

function drawCard(v) {
  const P = DR.p;
  if (v.status === "failed") return h("div", { class: "img-card", dataset: { id: v.id } }, h("p", { class: "warn-text" }, `This one failed: ${v.error}`));
  const side = DRAW_SIDES[(DR.flipped[v.id] || 0) % 3], inf = v.info || {};
  const sel = DR.selecting && DR.picked.has(v.id);
  const img = h("img", { src: drawFile(P.id, v.id, `${side}.png`), alt: `${side} view of model ${v.id}`, loading: "lazy" });
  const card = h("div", { class: `img-card draw-card${sel ? " sel" : ""}`, tabindex: 0, dataset: { id: v.id }, "aria-label": `Model ${v.id}, ${v.stars ? v.stars + " stars" : "not rated"}` },
    h("button", { class: "img-pic", "aria-label": DR.selecting ? `${sel ? "Unselect" : "Select"} model ${v.id}` : `Turn model ${v.id}`,
      onclick: () => { if (DR.selecting) { sel ? DR.picked.delete(v.id) : DR.picked.add(v.id); renderDrawProject(); } else drawFlip(v.id); } }, img),
    h("div", { class: "row", style: "gap:4px;flex-wrap:wrap;margin:4px 0" }, h("span", { class: "chip", title: DRAW_SOURCES[v.source] || "" }, v.source),
      h("span", { class: "muted mono-sm" }, `${inf.bones || 0} bones · ${inf.faces || 0} faces${v.guess ? ` · guess ${v.guess}★` : ""}`)),
    imgStars(v.stars || 0, (n) => drawRate(v, n)),
    h("div", { class: "row", style: "gap:4px;flex-wrap:wrap;margin-top:4px" },
      btn(`Turn (${side})`, () => drawFlip(v.id), "sm ghost"),
      btn("3D view", () => drawView(v), "sm ghost", "box"),
      btn("More like this", () => drawMakeBatch({ count: 12, explore: 0.3, wild: 0, anchor: v.id }), "sm ghost", "wand"),
      DR.me?.keep ? btn("Keep in gallery", () => drawKeep(v, "mesh"), "sm", "bookmark") : null,
      DR.me?.keep ? btn("3D figure (AI)", () => drawToFigure(v), "sm ghost", "image-plus") : null,
      h("a", { class: "btn sm ghost", href: drawFile(P.id, v.id, "model.glb"), download: "" }, icon("download"), "GLB"),
      btn(".blend", async () => { try { const r = await api("POST", `/api/draw/projects/${P.id}/variants/${v.id}/blend`, {}); location.href = r.url; } catch (e) { fail(e); } }, "sm ghost")),
    h("details", {}, h("summary", { class: "hint" }, "Settings"), h("table", { class: "dense" }, DR.space.map((p) => h("tr", {},
      h("td", {}, p.label), h("td", { class: "mono-sm" }, String(drawFmt(p.name, v.params[p.name]))),
      h("td", {}, btn("lock", async () => { const l = { ...(P.locks || {}), [p.name]: v.params[p.name] }; try { DR.p = await api("PUT", `/api/draw/projects/${P.id}/locks`, { locks: l }); renderDrawProject(); toast(`${p.label} locked`, "ok"); } catch (e) { fail(e); } }, "sm ghost")))))));
  return card;
}

function drawFlip(id) { DR.flipped[id] = ((DR.flipped[id] || 0) + 1) % 3; renderDrawProject(); document.querySelector(`.draw-card[data-id="${id}"]`)?.focus(); }

async function drawRate(v, n) {
  try { Object.assign(v, await api("POST", `/api/draw/projects/${DR.p.id}/variants/${v.id}/stars`, { stars: n })); renderDrawProject(); document.querySelector(`.draw-card[data-id="${v.id}"]`)?.focus(); }
  catch (e) { fail(e); }
}

async function drawKeep(v, as) {
  try {
    const r = await api("POST", `/api/draw/projects/${DR.p.id}/variants/${v.id}/keep`, { as });
    toast(`Kept in the gallery as "${DR.p.name} #${v.id}", marked Blender · no AI.`, "ok");
    if (typeof imgRefresh === "function") imgRefresh();
    return r.id;
  } catch (e) { fail(e); return ""; }
}

// One way: the model's front picture goes into Your pictures with 3D figure picked. What ComfyUI makes from it is AI.
async function drawToFigure(v) {
  const id = await drawKeep(v, "picture");
  if (!id) return;
  const mesh = (IMG.workflows || []).find((w) => w.kind === "mesh" && w.needs_image);
  await imgRefresh();
  const e = IMG.gallery.find((x) => x.id === id);
  if (e) imgToTray(e);
  if (mesh) { IMG.wf = mesh.id; imgSave(); }
  document.querySelector('.tabs[data-tabs="images"] button[data-pane="make"]')?.click();
  renderImgForm();
  toast("The picture is in Your pictures with 3D figure picked. What ComfyUI makes from it is AI 3D: disclose it on Steam if it ships.", "ok");
}

function drawView(v) {
  const holder = h("div", { class: "img-mesh", style: "height:60dvh" });
  let dispose = null;
  modal(`${DR.p.name} #${v.id}`, h("div", { class: "stack" }, holder, h("p", { class: "hint", style: "margin:0" }, "Drag to turn, scroll to zoom. Made by Blender from your drawing: no AI.")),
    [{ label: "Close", run: (c) => c() }], () => { if (dispose) dispose(); });
  import("/static/vendor/meshview.js").then((m) => { dispose = m.showMesh(holder, drawFile(DR.p.id, v.id, "model.glb"), () => fill(holder, h("p", { class: "empty" }, "This GLB didn't load."))); });
}

async function drawTaste() {
  const el = $("#drawTaste");
  if (!el || !DR.p) return;
  let t;
  try { t = await api("GET", `/api/draw/projects/${DR.p.id}/taste`); } catch (e) { return; }
  const head = h("div", { class: "card-head" }, h("h2", {}, "What you like so far"));
  if (!t.effects || !t.effects.length) { fill(el, head, h("p", { class: "hint", style: "margin:0" }, "Rate a few models first.")); return; }
  fill(el, head, h("p", { class: "hint" }, `From ${t.own} ratings here${t.other ? ` and ${t.other} on other drawings` : ""}. Settings that move your stars most:`),
    h("table", { class: "dense" }, t.effects.map((e) => h("tr", {}, h("td", {}, e.label), h("td", {}, `±${e.swing}★`), h("td", {}, `best ≈ ${drawFmt(e.name, e.best)}`)))));
}

document.addEventListener("keydown", (e) => {
  const card = document.activeElement?.closest?.(".draw-card");
  if (!card || !DR.p || /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) return;
  const cards = [...document.querySelectorAll("#drawGrid .draw-card")], i = cards.indexOf(card);
  const v = DR.p.variants.find((x) => x.id === card.dataset.id);
  if (e.key >= "0" && e.key <= "5" && v && v.status === "ok") {
    e.preventDefault();
    const next = cards[i + 1]?.dataset.id;
    drawRate(v, +e.key).then(() => { if (e.key !== "0" && next) document.querySelector(`.draw-card[data-id="${next}"]`)?.focus(); });
  } else if (e.key === "ArrowRight" || e.key === "ArrowDown") { e.preventDefault(); cards[Math.min(cards.length - 1, i + 1)]?.focus(); }
  else if (e.key === "ArrowLeft" || e.key === "ArrowUp") { e.preventDefault(); cards[Math.max(0, i - 1)]?.focus(); }
  else if (e.key === "f" && v) drawFlip(v.id);
  else if (e.key === "m" && v) drawMakeBatch({ count: 12, explore: 0.3, wild: 0, anchor: v.id });
});
