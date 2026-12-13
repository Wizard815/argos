"use strict";
/* Argos UI: the Images page. Pictures and 3D models from ComfyUI workflows (served by argos-comfy), kept in a
   gallery with stars. The engine answers /api/images/*; the builder adds /api/images/assist (the Assistant's
   chat model rewrites the prompt). Loaded after app.js and uses its helpers (h, fill, api, toast, icon). */

Object.assign(ICONS, {
  images: '<path d="M18 22H4a2 2 0 0 1-2-2V6"/><path d="m22 13-1.3-1.3a2.4 2.4 0 0 0-3.4 0L11 18"/><circle cx="12" cy="8" r="2"/><rect width="16" height="16" x="6" y="2" rx="2"/>',
  box: '<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>',
  wand: '<path d="m21.64 3.64-1.28-1.28a1.21 1.21 0 0 0-1.72 0L2.36 18.64a1.21 1.21 0 0 0 0 1.72l1.28 1.28a1.2 1.2 0 0 0 1.72 0L21.64 5.36a1.2 1.2 0 0 0 0-1.72"/><path d="m14 7 3 3"/><path d="M5 6v4M19 14v4M10 2v2M7 8H3M21 16h-4M11 3H9"/>',
  "image-plus": '<path d="M16 5h6M19 2v6"/><path d="M21 11.5V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h7.5"/><path d="m21 15-3.09-3.09a2 2 0 0 0-2.82 0L6 21"/><circle cx="9" cy="9" r="2"/>',
  "chevron-left": '<path d="m15 18-6-6 6-6"/>',
  "chevron-right": '<path d="m9 18 6-6-6-6"/>',
  "chevron-down": '<path d="m6 9 6 6 6-6"/>',
  external: '<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
});

const IMG_UPLOAD = "upload";

// One-tap prompts to start from (added to the prompt text).
const IMG_PRESETS = [
  { name: "One figure, white background", text: "one character, full body, standing, centered, plain white background" },
  { name: "Tabletop mini", text: "tabletop miniature figure, heroic pose, full body, painted, on a round base" },
  { name: "Pixel sprite", text: "pixel art sprite, 16-bit, game asset, simple shading" },
  { name: "Character sheet", text: "character turnaround sheet, front view and side view, full body, plain background" },
  { name: "Portrait", text: "head and shoulders portrait, detailed face" },
  { name: "Item / prop", text: "single object, game item icon, centered, plain background" },
];

// Add-ons: toggles kept beside the prompt and added when a picture is made. One pick per group.
const IMG_ADDONS = [
  { group: "Style", items: [
    ["Oil painting", "oil painting, visible brush strokes"], ["Watercolor", "watercolor painting, soft edges"],
    ["Ink drawing", "ink drawing, line art, cross-hatching"], ["Anime", "anime style, cel shading"],
    ["Comic book", "comic book art, bold outlines, flat colors"], ["Low poly", "low poly 3D render, flat shading"],
    ["Clay / mini", "painted miniature, clay texture"], ["Photo", "photograph, realistic, 35mm"],
    ["Pixel art", "pixel art, limited palette"] ] },
  { group: "Art reference", items: [
    ["Fantasy book art", "classic fantasy rulebook illustration"], ["Old woodcut", "medieval woodcut print"],
    ["Concept art", "game concept art, design sheet"], ["Storybook", "children's storybook illustration"],
    ["Retro game", "16-bit console game art"], ["Dark fantasy", "grim dark fantasy painting, muted colors"] ] },
  { group: "Point of view", items: [
    ["Front", "front view"], ["Three-quarter", "three-quarter view"], ["Side", "side view, profile"],
    ["Back", "back view"], ["Top-down", "top-down view"], ["Isometric", "isometric view"],
    ["Close-up", "close-up"], ["Low angle", "low angle shot, heroic"] ] },
  { group: "Lighting", items: [
    ["Soft", "soft even lighting"], ["Dramatic", "dramatic rim lighting"], ["Torchlight", "warm torchlight"],
    ["Moonlight", "cold moonlight"], ["Studio", "studio lighting, neutral"] ] },
  { group: "Mood", items: [
    ["Heroic", "heroic, confident"], ["Grim", "grim, menacing"], ["Cute", "cute, friendly"], ["Mysterious", "mysterious, shadowy"] ] },
];

const IMG_SIZES = [["512x512", "512 square"], ["768x768", "768 square"], ["1024x1024", "1024 square"],
  ["832x1216", "832 x 1216 portrait"], ["1216x832", "1216 x 832 landscape"], ["896x1152", "896 x 1152 portrait"], ["1152x896", "1152 x 896 landscape"]];

const imgLS = {
  get(k, d) { try { const v = localStorage.getItem(`argos.images.${k}`); return v == null ? d : JSON.parse(v); } catch (e) { return d; } },
  set(k, v) { try { localStorage.setItem(`argos.images.${k}`, JSON.stringify(v)); } catch (e) { /* full or blocked */ } },
};

const IMG = {
  workflows: [], problems: [], loaded: false, loadError: "",
  wf: imgLS.get("wf", "img-pixel"), prompt: imgLS.get("prompt", ""), negative: imgLS.get("negative", ""),
  size: imgLS.get("size", "1024x1024"), n: imgLS.get("n", 4), vars: imgLS.get("vars", {}), seed: "",
  addons: imgLS.get("addons", {}), myAddons: imgLS.get("myAddons", []), presets: imgLS.get("presets", []),
  tray: imgLS.get("tray", []),
  running: false, started: 0, ctl: null, lastRun: [], runError: "", runWarning: "",
  gallery: [], total: 0, galleryWarning: "", fKind: "", fStars: 0, fModel: "",
  selecting: false, selected: new Set(), confirmBulk: false, bulkStatus: "",
  showCleanup: false, cleanup: { cleanup_stars: 0, cleanup_days: 7 }, wouldPrune: 0, cleanupStatus: "",
  asking: false, assistError: "", showMore: false,
};

function imgSave() {
  for (const k of ["wf", "prompt", "negative", "size", "n", "vars", "addons", "myAddons", "presets", "tray"]) imgLS.set(k, IMG[k]);
}
const imgLabel = (id) => (id === IMG_UPLOAD ? "Your picture" : (IMG.workflows.find((w) => w.id === id) || {}).label || id);
const imgName = (e) => e.title || (e.kind === "mesh" ? "3D model" : "Picture");
const imgFile = (e, dl = false) => `/api/images/${encodeURIComponent(e.id)}/file${dl ? "?download=1" : ""}`;
const imgThumb = (e) => (e.kind === "image" ? imgFile(e) : e.preview ? `/api/images/${encodeURIComponent(e.id)}/preview` : null);
const imgWf = () => IMG.workflows.find((w) => w.id === IMG.wf) || IMG.workflows[0];
const imgVals = (wf) => ({ ...wf.defaults, ...(IMG.vars[wf.id] || {}) });
const imgOwn = new Set(["prompt", "negative", "seed", "width", "height", "image"]);
const imgExtra = (wf) => Object.keys(wf.defaults).filter((k) => !imgOwn.has(k)).sort();
const imgVarLabel = (k) => { const s = k.replaceAll("_", " "); return s.charAt(0).toUpperCase() + s.slice(1); };
const imgUsesSize = (wf) => wf.vars.includes("width") || wf.vars.includes("height");

/** Add text to a prompt once, joined with a comma. */
function imgJoin(prompt, text) {
  const p = (prompt || "").trim().replace(/,\s*$/, "");
  if (!text || p.toLowerCase().includes(text.toLowerCase())) return p;
  return p ? `${p}, ${text}` : text;
}
function imgAddonGroups() {
  return IMG.myAddons.length ? [...IMG_ADDONS, { group: "Mine", items: IMG.myAddons.map((a) => [a.name, a.text]) }] : IMG_ADDONS;
}
/** The prompt that is sent: what was written plus the add-ons switched on. */
function imgFullPrompt() {
  let p = IMG.prompt.trim();
  for (const g of imgAddonGroups()) {
    const on = IMG.addons[g.group];
    const item = g.items.find((i) => i[0] === on);
    if (item) p = imgJoin(p, item[1]);
  }
  return p;
}
function imgChanged(wf) {
  const vals = imgVals(wf), out = {};
  for (const k of imgExtra(wf)) {
    const v = vals[k];
    if (v === undefined || v === "" || v === wf.defaults[k]) continue;
    if (typeof wf.defaults[k] === "number") { const n = Number(v); if (Number.isFinite(n) && n !== wf.defaults[k]) out[k] = n; } else out[k] = v;
  }
  return out;
}

async function loadImages() {
  try {
    const r = await api("GET", "/api/images/workflows");
    IMG.workflows = r.workflows || [];
    IMG.problems = r.problems || [];
    IMG.comfy = r.comfy || [];
    if (!IMG.workflows.find((w) => w.id === IMG.wf) && IMG.workflows.length) IMG.wf = IMG.workflows[0].id;
    IMG.loadError = "";
  } catch (e) {
    IMG.loadError = e.message;
  }
  IMG.loaded = true;
  renderImgForm();
  await imgRefresh();
  try {
    const c = await api("GET", "/api/images/settings");
    IMG.cleanup = { cleanup_stars: c.settings.cleanup_stars, cleanup_days: c.settings.cleanup_days || 7 };
    IMG.wouldPrune = c.would_prune;
    renderImgGallery();
  } catch (e) { /* no gallery folder: the gallery says so */ }
}

async function imgRefresh(more = false) {
  const q = new URLSearchParams({ limit: "60" });
  if (IMG.fKind) q.set("kind", IMG.fKind);
  if (IMG.fModel) q.set("model", IMG.fModel);
  if (IMG.fStars) q.set("min_stars", String(IMG.fStars));
  if (IMG.fSafe) q.set("steam_safe", "1");
  if (more && IMG.gallery.length) q.set("before", IMG.gallery[IMG.gallery.length - 1].id);
  try {
    const r = await api("GET", `/api/images?${q}`);
    IMG.gallery = more ? [...IMG.gallery, ...r.entries] : r.entries;
    if (!more) IMG.total = r.total;
    IMG.galleryWarning = r.warning || "";
  } catch (e) {
    IMG.galleryWarning = e.message;
  }
  renderImgGallery();
}

// ── the form ──
function imgSelect(value, options, onchange, label) {
  const s = h("select", { "aria-label": label, onchange: (e) => onchange(e.target.value) },
    options.map((o) => (o.group ? h("optgroup", { label: o.group }, o.items.map(([v, t]) => h("option", { value: v, selected: v === value }, t)))
      : h("option", { value: o[0], selected: o[0] === value }, o[1]))));
  s.value = value;
  return s;
}
function imgField(label, ...control) { return h("label", { class: "field" }, h("span", {}, label), ...control); }

function renderImgForm() {
  const box = $("#imgForm");
  if (!box) return;
  keepFocus(() => fill(box, imgFormKids()));
}

/** The address of ComfyUI's own page for this browser. Argos reaches it as e.g. http://comfyui:8188 inside Docker,
    which a browser can't open, so by default it's this page's host on ComfyUI's port. Changeable under More options. */
function imgComfyLink() {
  const own = imgLS.get("comfyLink", "");
  if (own) return own;
  const link = (IMG.comfy || [])[0];
  let port = "8188";
  if (link) { try { const u = new URL(link.url); port = u.port || port; if (u.hostname.includes(".") && !/^127\.|^localhost$/.test(u.hostname)) return u.origin; } catch (e) { /* keep the default */ } }
  return `${location.protocol}//${location.hostname}:${port}`;
}

function imgComfyStatus() {
  const links = IMG.comfy || [];
  if (!links.length) return null;
  const down = links.filter((l) => !l.up);
  const open = h("a", { class: "btn sm", href: imgComfyLink(), target: "_blank", rel: "noopener", title: "Build and tune workflows in ComfyUI itself" }, icon("external"), "Open ComfyUI");
  if (!down.length) return h("div", { class: "row img-status" }, h("span", { class: "dot on", "aria-hidden": "true" }), h("span", { class: "muted" }, "ComfyUI connected"), h("span", { class: "spacer" }), open);
  return h("div", { class: "card img-status-down", role: "alert" },
    h("div", { class: "row" }, h("span", { class: "dot bad", "aria-hidden": "true" }), h("b", {}, "ComfyUI isn't connected"), h("span", { class: "spacer" }),
      btn("Try again", () => loadImages(), "sm ghost", "refresh")),
    h("p", { class: "hint", style: "margin:4px 0 0" }, `Start the comfyui container. Argos looks for it at ${down[0].url}.`),
    h("details", {}, h("summary", { class: "muted mono-sm" }, "Details"), h("p", { class: "mono-sm muted", style: "margin:4px 0 0;word-break:break-all" }, down[0].error || "")));
}

function imgKindChips(wf) {
  const pics = IMG.workflows.filter((w) => w.kind === "image"), meshes = IMG.workflows.filter((w) => w.kind === "mesh");
  const chip = (w) => h("button", { class: `btn sm${w.id === wf.id ? " on" : ""}`, "aria-pressed": String(w.id === wf.id), title: w.description || "",
    onclick: () => { IMG.wf = w.id; imgSave(); renderImgForm(); } }, w.label || w.id);
  const row = (name, list) => list.length ? h("div", { class: "row", style: "gap:6px;align-items:flex-start" },
    h("span", { class: "muted mono-sm", style: "width:64px;flex:none;padding-top:5px" }, name), h("div", { class: "chips", role: "group", "aria-label": name }, list.map(chip))) : null;
  return h("div", { class: "field" }, h("span", {}, "Make"), row("Pictures", pics), row("3D", meshes));
}

function imgFormKids() {
  if (!IMG.loaded) return h("p", { class: "hint", role: "status" }, "Loading…");
  const out = [];
  if (IMG.loadError) out.push(h("div", { class: "card", role: "alert" }, `Argos couldn't list the workflows: ${IMG.loadError}`));
  const status = imgComfyStatus();
  if (status) out.push(status);
  const wf = imgWf();
  if (!wf) {
    out.push(h("div", { class: "card" }, h("b", {}, "No image workflows yet. "),
      "Add the ComfyUI model to the engine's config (a model whose cmd runs argos-comfy serve, with the workflows as its aliases). Help: search \"ComfyUI\"."));
    return out;
  }
  out.push(imgKindChips(wf));

  if (wf.uses_prompt) {
    out.push(imgField("What to make", h("textarea", { rows: 3, value: IMG.prompt, placeholder: "a dwarf cleric with a lantern", dataset: { fk: "imgPrompt" },
      oninput: (e) => { IMG.prompt = e.target.value; imgSave(); imgUpdatePreview(); },
      onkeydown: (e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) imgRun(); } })));
  }
  if (wf.needs_image || IMG.tray.length) out.push(imgTrayBox(wf));

  const grid = h("div", { class: "fields" });
  grid.append(imgField("How many", h("input", { type: "number", min: "1", max: "16", value: IMG.n, dataset: { fk: "imgN" },
    oninput: (e) => { IMG.n = Math.max(1, Math.min(16, Number(e.target.value) || 1)); imgSave(); imgUpdateMake(); } })));
  out.push(grid);

  const adv = imgLS.get("advanced", false);
  const changed = Object.keys(imgChanged(wf)).length + Object.values(IMG.addons).filter(Boolean).length + (IMG.negative.trim() ? 1 : 0) + (IMG.seed.trim() ? 1 : 0);
  out.push(h("button", { class: "btn ghost sm", style: "align-self:flex-start", "aria-expanded": String(adv),
    onclick: () => { imgLS.set("advanced", !adv); renderImgForm(); } }, icon(adv ? "chevron-down" : "chevron-right"), "More options",
    changed ? h("span", { class: "muted" }, ` (${changed} set)`) : null));
  if (adv) out.push(h("div", { class: "stack img-advanced" }, imgAdvancedKids(wf)));

  out.push(h("div", { class: "row", id: "imgMakeRow" }));
  out.push(h("p", { class: "sr-only", role: "status", "aria-live": "polite", id: "imgLive" }));
  if (IMG.runError) out.push(h("p", { class: "warn-text", role: "alert" }, IMG.runError));
  if (IMG.runWarning) out.push(h("p", { class: "hint", role: "status" }, IMG.runWarning));
  if (wf.kind === "mesh") out.push(h("p", { class: "hint" }, "Takes a few minutes. No bones: rig it under From a drawing, or in Blender."));
  queueMicrotask(imgUpdateMake);
  return out;
}

/** Everything past "make me a model": presets, add-ons, the assistant, size, seed and the workflow's own settings. */
function imgAdvancedKids(wf) {
  const out = [];
  if (wf.description) out.push(h("p", { class: "hint", style: "margin:0" }, wf.description));
  IMG.problems.forEach((p) => out.push(h("p", { class: "hint warn-text" }, p)));
  if (wf.uses_prompt) {
    out.push(imgPresetsBox(), imgAddonsBox(), imgAssistBox());
    if (wf.vars.includes("negative")) {
      out.push(imgField("Leave out", h("input", { type: "text", value: IMG.negative, placeholder: String(wf.defaults.negative || ""), dataset: { fk: "imgNeg" },
        oninput: (e) => { IMG.negative = e.target.value; imgSave(); } })));
    }
  }
  const grid = h("div", { class: "fields" });
  if (imgUsesSize(wf)) grid.append(imgField("Size", imgSelect(IMG.size, IMG_SIZES, (v) => { IMG.size = v; imgSave(); }, "Size")));
  grid.append(imgField("Seed", h("input", { type: "text", inputmode: "numeric", value: IMG.seed, placeholder: "random", dataset: { fk: "imgSeed" },
    oninput: (e) => { IMG.seed = e.target.value; } })));
  out.push(grid);
  const extra = imgExtra(wf);
  if (extra.length) {
    const changed = Object.keys(imgChanged(wf)).length;
    const more = h("div", { class: "card", style: "padding:0" },
      h("button", { class: "btn ghost", style: "width:100%;justify-content:space-between", "aria-expanded": String(IMG.showMore),
        onclick: () => { IMG.showMore = !IMG.showMore; renderImgForm(); } }, "More settings", h("span", { class: "muted" }, changed ? `${changed} changed` : "defaults")));
    if (IMG.showMore) {
      const vals = imgVals(wf);
      const set = (k, v) => { IMG.vars = { ...IMG.vars, [wf.id]: { ...(IMG.vars[wf.id] || {}), [k]: v } }; imgSave(); };
      const body = h("div", { class: "stack", style: "padding:10px 12px" });
      for (const k of extra) {
        const def = wf.defaults[k], choices = (wf.choices || {})[k];
        let ctl;
        if (choices && choices.length) {
          const opts = choices.map((c) => [c, c]);
          if (!choices.includes(String(vals[k]))) opts.push([String(vals[k]), `${vals[k]} (not in ComfyUI)`]);
          ctl = imgSelect(String(vals[k]), opts, (v) => set(k, v), imgVarLabel(k));
        } else if (typeof def === "boolean") {
          ctl = h("input", { type: "checkbox", checked: Boolean(vals[k]), onchange: (e) => set(k, e.target.checked) });
        } else if (typeof def === "number") {
          ctl = h("input", { type: "number", step: "any", value: vals[k], dataset: { fk: `imgVar-${k}` }, oninput: (e) => set(k, e.target.value) });
        } else {
          ctl = h(String(def).length > 60 ? "textarea" : "input", { type: "text", value: String(vals[k]), dataset: { fk: `imgVar-${k}` }, oninput: (e) => set(k, e.target.value) });
        }
        body.append(imgField(`${imgVarLabel(k)}${vals[k] !== def ? " (changed)" : ""}`, ctl));
      }
      body.append(btn("Back to the defaults", () => { const v = { ...IMG.vars }; delete v[wf.id]; IMG.vars = v; imgSave(); renderImgForm(); }, "sm ghost"));
      more.append(body);
    }
    out.push(more);
  }

  out.push(imgField("ComfyUI address for your browser", h("input", { type: "text", value: imgLS.get("comfyLink", ""), placeholder: imgComfyLink(), dataset: { fk: "imgComfyLink" },
    onchange: (e) => { imgLS.set("comfyLink", e.target.value.trim()); renderImgForm(); } })));
  return out;
}

function imgUpdateMake() {
  const row = $("#imgMakeRow"), wf = imgWf();
  if (!row || !wf) return;
  if (IMG.running) {
    const secs = Math.round((Date.now() - IMG.started) / 1000);
    fill(row, h("button", { class: "btn primary", style: "flex:1", disabled: true }, icon("wand"), `Making… ${secs}s`), btn("Stop", () => IMG.ctl && IMG.ctl.abort()));
  } else {
    const each = wf.needs_image && IMG.tray.length > 1 ? ` for each of ${IMG.tray.length} pictures` : "";
    fill(row, h("button", { class: "btn primary", style: "flex:1", onclick: () => imgRun() }, icon("wand"), `Make ${IMG.n > 1 ? IMG.n : ""}${each}`));
  }
}
setInterval(() => { if (IMG.running) imgUpdateMake(); }, 1000);

/** A saved setup: everything in the form, so one tap brings it all back. */
function imgSetupNow(name) {
  return { name, wf: IMG.wf, prompt: IMG.prompt, negative: IMG.negative, addons: { ...IMG.addons }, size: IMG.size, n: IMG.n, vars: { ...(IMG.vars[IMG.wf] || {}) } };
}
function imgSaveSetup(setup) {
  if (!setup.name) { toast("Give the preset a name first.", "err"); return false; }
  IMG.presets = [...IMG.presets.filter((p) => p.name !== setup.name), setup];
  imgSave();
  toast(`Saved the preset “${setup.name}”.`, "ok");
  return true;
}
function imgApplySetup(p) {
  if (p.text && !p.wf) { IMG.prompt = imgJoin(IMG.prompt, p.text); }  // an older text-only preset
  else {
    if (IMG.workflows.some((w) => w.id === p.wf)) IMG.wf = p.wf;
    IMG.prompt = p.prompt || ""; IMG.negative = p.negative || ""; IMG.addons = { ...(p.addons || {}) };
    if (p.size) IMG.size = p.size;
    if (p.n) IMG.n = p.n;
    IMG.vars = { ...IMG.vars, [IMG.wf]: { ...(p.vars || {}) } };
  }
  imgSave(); renderImgForm();
}

function imgPresetsBox() {
  const add = (text) => { IMG.prompt = imgJoin(IMG.prompt, text); imgSave(); renderImgForm(); };
  const nameIn = h("input", { type: "text", placeholder: "preset name, e.g. Red army minis", "aria-label": "Preset name", style: "flex:1;min-width:140px", dataset: { fk: "imgPresetName" } });
  return h("div", { class: "stack", style: "gap:6px" },
    imgField("Starters (tap to add to the prompt)", h("div", { class: "chips" },
      IMG_PRESETS.map((p) => h("button", { class: "btn sm", title: p.text, onclick: () => add(p.text) }, icon("plus"), p.name)))),
    imgField("My presets (tap to load the whole setup)", h("div", { class: "chips" },
      IMG.presets.length ? IMG.presets.map((p, i) => h("span", { class: "row", style: "gap:0" },
        h("button", { class: "btn sm", title: p.wf ? `${imgLabel(p.wf)}: ${p.prompt}` : p.text, onclick: () => imgApplySetup(p) }, icon("bookmark"), p.name),
        iconBtn("x", `Remove preset ${p.name}`, () => { IMG.presets = IMG.presets.filter((_, j) => j !== i); imgSave(); renderImgForm(); }, "ghost")))
        : h("span", { class: "muted mono-sm" }, "none yet: set things up, name it below and save"))),
    h("div", { class: "row" }, nameIn, btn("Save as preset", () => { if (imgSaveSetup(imgSetupNow(nameIn.value.trim()))) renderImgForm(); }, "sm", "save")));
}

function imgAddonsBox() {
  const groups = imgAddonGroups();
  const on = Object.values(IMG.addons).filter(Boolean).length;
  const body = h("div", { class: "stack" });
  for (const g of groups) {
    body.append(h("div", { class: "row", style: "gap:4px;align-items:flex-start" },
      h("span", { class: "muted mono-sm", style: "width:92px;flex:none;padding-top:4px" }, g.group),
      h("div", { class: "chips", role: "group", "aria-label": g.group, style: "flex:1" },
        g.items.map(([name, text]) => {
          const active = IMG.addons[g.group] === name;
          return h("button", { class: `btn sm${active ? " on" : ""}`, "aria-pressed": String(active), title: text,
            onclick: () => { IMG.addons = { ...IMG.addons, [g.group]: active ? "" : name }; imgSave(); renderImgForm(); } },
          active ? icon("check") : null, name);
        }),
        g.group === "Mine" ? iconBtn("trash", "Remove all my add-ons", () => { IMG.myAddons = []; const a = { ...IMG.addons }; delete a.Mine; IMG.addons = a; imgSave(); renderImgForm(); }, "ghost") : null)));
  }
  const nameIn = h("input", { type: "text", placeholder: "name, e.g. My DnD style", "aria-label": "New add-on name", style: "flex:1;min-width:120px" });
  const textIn = h("input", { type: "text", placeholder: "what it adds to the prompt", "aria-label": "New add-on text", style: "flex:2;min-width:160px" });
  body.append(h("div", { class: "row" }, nameIn, textIn, btn("Add", () => {
    const name = nameIn.value.trim(), text = textIn.value.trim();
    if (!name || !text) { toast("Give the add-on a name and the words it adds.", "err"); return; }
    IMG.myAddons = [...IMG.myAddons.filter((a) => a.name !== name), { name, text }];
    imgSave(); renderImgForm();
  }, "sm", "plus")));
  body.append(h("p", { class: "hint", id: "imgPreview", style: "margin:0" }));
  const det = h("details", { class: "card", style: "padding:8px 10px", open: imgLS.get("addonsOpen", true) },
    h("summary", { style: "cursor:pointer;color:var(--strong)" }, `Add-ons: style, art reference, point of view, lighting, mood${on ? ` (${on} on)` : ""}`), body);
  det.addEventListener("toggle", () => imgLS.set("addonsOpen", det.open));
  queueMicrotask(imgUpdatePreview);
  return det;
}
function imgUpdatePreview() {
  const p = $("#imgPreview");
  if (!p) return;
  const full = imgFullPrompt();
  fill(p, full && full !== IMG.prompt.trim() ? [h("b", {}, "Sent: "), full] : "Switch add-ons on to add them to the prompt when you press Make. One per row.");
}

function imgAssistBox() {
  const input = h("input", { type: "text", placeholder: "e.g. make him older, blue cloak, no helmet", "aria-label": "What should change", dataset: { fk: "imgAsk" },
    onkeydown: (e) => { if (e.key === "Enter") go(); } });
  const go = async () => { if (await imgAsk(input.value)) input.value = ""; };
  return h("div", { class: "card", style: "padding:8px 10px" },
    h("div", { class: "row" }, icon("message"), h("b", { style: "color:var(--strong)" }, "Assistant"),
      h("span", { class: "muted mono-sm" }, "uses the chat model from Settings → Assistant")),
    h("div", { class: "row", style: "margin-top:6px" }, input, h("button", { class: "btn", disabled: IMG.asking, onclick: go }, IMG.asking ? "Asking…" : "Fix my prompt")),
    h("p", { class: "hint", style: "margin:4px 0 0" }, "Write a rough idea or what to change. It writes a better prompt and keeps your add-ons."),
    IMG.assistError ? h("p", { class: "warn-text", role: "alert", style: "margin:4px 0 0" }, IMG.assistError) : null);
}

async function imgAsk(note, kindLabel) {
  IMG.assistError = "";
  if (!note.trim() && !IMG.prompt.trim()) { IMG.assistError = "Write a rough idea or what should change first."; renderImgForm(); return false; }
  IMG.asking = true; renderImgForm();
  try {
    const wf = imgWf();
    const r = await api("POST", "/api/images/assist", { prompt: IMG.prompt, negative_prompt: IMG.negative, note,
      kind: kindLabel || (wf ? wf.label || wf.id : ""), addons: imgFullPrompt() !== IMG.prompt.trim() ? imgFullPrompt().slice(IMG.prompt.trim().length).replace(/^,\s*/, "") : "" }, 0);
    IMG.prompt = r.prompt;
    if (r.negative_prompt) IMG.negative = r.negative_prompt;
    imgSave();
    const ex = r.examples || {};
    const used = ex.liked || ex.disliked ? ` It looked at ${ex.liked || 0} past pictures you liked and ${ex.disliked || 0} you didn't.` : "";
    toast(`The assistant (${r.model || "chat model"}) rewrote the prompt.${used}`, "ok");
    return true;
  } catch (e) {
    IMG.assistError = e.message;
    return false;
  } finally {
    IMG.asking = false; renderImgForm();
  }
}

function imgTrayBox(wf) {
  const input = h("input", { type: "file", accept: "image/png,image/jpeg,image/webp", multiple: true, class: "sr-only", onchange: imgUpload });
  const note = !wf.needs_image && IMG.tray.length ? ` · not used by ${imgLabel(wf.id)}: pick "Pixel art from a photo" or "3D from a picture"` : "";
  return h("div", { class: "field" }, h("span", {}, `Your pictures${IMG.tray.length ? ` (${IMG.tray.length})` : ""}${note}`),
    IMG.tray.length ? h("div", { class: "row" }, IMG.tray.map((t) => h("div", { style: "position:relative" },
      h("img", { src: t.thumb, alt: t.name, title: t.name, style: "width:72px;height:72px;object-fit:contain;border:1px solid var(--line);border-radius:6px" }),
      h("button", { class: "icon-btn", style: "position:absolute;top:-8px;right:-8px", "aria-label": `Take ${t.name} out`,
        onclick: () => { IMG.tray = IMG.tray.filter((x) => x.source !== t.source); imgSave(); renderImgForm(); } }, icon("x"))))) : null,
    h("label", { class: "btn", style: "justify-content:flex-start;height:auto;min-height:36px;border-style:dashed" }, icon("image-plus"),
      IMG.uploading ? "Adding…" : "Add pictures (several at once is fine), or pick them in the gallery", input),
    wf.needs_image && IMG.tray.length > 1 ? h("p", { class: "hint", style: "margin:0" }, "Make runs each picture in turn. They stay here until they've been used.") : null);
}

async function imgUpload(ev) {
  const files = [...(ev.target.files || [])];
  ev.target.value = "";
  IMG.uploading = true; renderImgForm();
  try {
    for (const f of files) {
      if (f.size > 30 * 1024 * 1024) { toast(`${f.name} is over 30 MB. Use a smaller picture.`, "err"); continue; }
      const data = await new Promise((res, rej) => { const r = new FileReader(); r.onload = () => res(String(r.result)); r.onerror = () => rej(r.error); r.readAsDataURL(f); });
      imgToTray(await api("POST", "/api/images/upload", { image: data, title: f.name }));
    }
  } catch (e) { fail(e); }
  IMG.uploading = false; renderImgForm(); imgRefresh();
}
function imgToTray(e) {
  const thumb = imgThumb(e);
  if (e.kind !== "image" || !thumb || IMG.tray.some((t) => t.source === e.id)) return;
  IMG.tray = [...IMG.tray, { source: e.id, thumb, name: imgName(e) }];
  imgSave();
}

async function imgRun(opts = {}) {
  const wf = imgWf();
  if (!wf || IMG.running) return;
  IMG.runError = "";
  if (wf.uses_prompt && !IMG.prompt.trim()) { IMG.runError = "Write what you want first."; renderImgForm(); return; }
  const fromTray = opts.source === undefined && wf.needs_image;
  const sources = opts.source !== undefined ? [opts.source] : wf.needs_image ? IMG.tray.map((t) => t.source) : [undefined];
  if (wf.needs_image && !sources.length) { IMG.runError = "This one needs a picture: add one under Your pictures, or open a picture and press Add to my pictures."; renderImgForm(); return; }
  const seedText = opts.seed !== undefined ? String(opts.seed) : IMG.seed.trim();
  const seed = seedText === "" ? undefined : Number(seedText);
  if (seed !== undefined && !Number.isInteger(seed)) { IMG.runError = "The seed must be a whole number, or empty for a random one."; renderImgForm(); return; }
  IMG.running = true; IMG.started = Date.now(); IMG.runWarning = ""; IMG.lastRun = []; IMG.ctl = new AbortController();
  renderImgForm(); renderImgGallery();
  try {
    for (const source of sources) {
      const res = await fetch("/api/images/generate", { method: "POST", headers: { "Content-Type": "application/json" }, signal: IMG.ctl.signal,
        body: JSON.stringify({ model: wf.id, prompt: imgFullPrompt(), negative_prompt: IMG.negative.trim() || undefined, n: opts.n || IMG.n,
          size: imgUsesSize(wf) ? IMG.size : undefined, seed, vars: imgChanged(wf), source }) });
      const r = await res.json().catch(() => ({}));
      if (!res.ok || r.ok === false) throw new Error(r.error || `Argos answered ${res.status}`);
      IMG.lastRun = [...IMG.lastRun, ...r.entries];
      IMG.runWarning = r.warning || "";
      if (fromTray) { IMG.tray = IMG.tray.filter((t) => t.source !== source); imgSave(); }
      await imgRefresh();
    }
    $("#imgLive") && ($("#imgLive").textContent = `${IMG.lastRun.length} made`);
  } catch (e) {
    if (e.name !== "AbortError") IMG.runError = e.message;
  } finally {
    IMG.running = false; IMG.ctl = null;
    renderImgForm(); renderImgGallery();
  }
}

// ── results and gallery ──
function imgCard(e, list) {
  const thumb = imgThumb(e), sel = IMG.selecting && IMG.selected.has(e.id);
  return h("div", { class: `img-card${sel ? " sel" : ""}` },
    h("div", { class: "img-name", title: e.prompt }, imgName(e)),
    h("button", { class: "img-pic", "aria-pressed": IMG.selecting ? String(sel) : null,
      "aria-label": `${IMG.selecting ? (sel ? "Unselect" : "Select") : "Open"} ${e.kind === "mesh" ? "3D model" : "picture"}: ${imgName(e)}`,
      onclick: () => (IMG.selecting ? imgToggle(e.id) : imgOpen(e, list)) },
    thumb ? h("img", { src: thumb, alt: "", loading: "lazy", class: e.model.includes("pixel") ? "pixelated" : "" }) : icon("box")),
    e.kind === "mesh" ? h("span", { class: "img-badge" }, "3D") : null,
    e.made_by === "blender" ? h("span", { class: "img-badge from safe", title: "Made by Blender from your drawing" }, e.rigged ? "No AI · rigged" : "No AI")
      : e.from ? h("span", { class: "img-badge from", title: e.ref ? `${e.from}: ${e.ref}` : e.from }, `from ${e.from}`) : null,
    IMG.selecting ? h("span", { class: "img-check", "aria-hidden": "true" }, sel ? icon("check") : null) : null,
    h("div", { class: "img-foot" }, imgStars(e.stars, (n) => imgRate(e, n)), h("span", { class: "muted mono-sm ellipsis" }, e.model === IMG_UPLOAD ? "yours" : e.model === "blender" ? "your drawing" : imgLabel(e.model))));
}

function imgStars(value, onrate, big = false) {
  return h("span", { class: `img-stars${big ? " big" : ""}`, role: "group", "aria-label": `Stars: ${value} of 5` },
    [1, 2, 3, 4, 5].map((n) => h("button", { class: n <= value ? "on" : "", "aria-label": `${n} star${n > 1 ? "s" : ""}`, title: n === value ? "Press again to clear" : `${n} stars`,
      onclick: (ev) => { ev.stopPropagation(); onrate(n === value ? 0 : n); } }, icon("star"))));
}

function renderImgGallery() {
  const box = $("#imgGallery");
  if (!box) return;
  const kids = [];
  if (IMG.running || IMG.lastRun.length) {
    kids.push(h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, IMG.running ? "Making…" : "Just made"),
      h("span", { class: "hint" }, "Open one and press 1 to 5 to rate it and go to the next.")),
    IMG.lastRun.length ? h("div", { class: "img-grid" }, IMG.lastRun.map((e) => imgCard(e, IMG.lastRun))) : h("p", { class: "empty" }, "Working on it. Pictures take seconds to a minute; 3D models take minutes.")));
  }
  const head = h("div", { class: "card-head" }, h("h2", {}, "Gallery"), h("span", { class: "muted" }, String(IMG.total)),
    h("span", { class: "muted mono-sm" }, "Show"), h("div", { class: "seg", role: "group", "aria-label": "Show" }, [["", "All"], ["image", "Pictures"], ["mesh", "3D"]].map(([k, t]) =>
      h("button", { class: IMG.fKind === k ? "on" : "", "aria-pressed": String(IMG.fKind === k), onclick: () => { IMG.fKind = k; imgRefresh(); } }, t))),
    imgSelect(String(IMG.fStars), [0, 1, 2, 3, 4, 5].map((n) => [String(n), n ? `${n}+ stars` : "Any stars"]), (v) => { IMG.fStars = Number(v); imgRefresh(); }, "Fewest stars"),
    imgSelect(IMG.fModel || "*", [["*", "Every kind"], ...IMG.workflows.map((w) => [w.id, w.label || w.id]), ["blender", "From a drawing (Blender)"], [IMG_UPLOAD, "Your pictures"]], (v) => { IMG.fModel = v === "*" ? "" : v; imgRefresh(); }, "Kind filter"),
    h("label", { class: "check", title: "Only what no AI made: Blender models from your drawings and your own pictures" },
      h("input", { type: "checkbox", checked: !!IMG.fSafe, onchange: (ev) => { IMG.fSafe = ev.target.checked; imgRefresh(); } }), "Steam-safe only"),
    h("span", { class: "spacer" }),
    h("button", { class: `btn sm${IMG.selecting ? " on" : ""}`, "aria-pressed": String(IMG.selecting),
      onclick: () => { IMG.selecting = !IMG.selecting; IMG.selected = new Set(); IMG.bulkStatus = ""; IMG.confirmBulk = false; renderImgGallery(); } }, icon("check"), IMG.selecting ? "Done selecting" : "Select"),
    h("button", { class: "btn sm", "aria-expanded": String(IMG.showCleanup), onclick: () => { IMG.showCleanup = !IMG.showCleanup; renderImgGallery(); } }, icon("trash"),
      `Clean-up${IMG.cleanup.cleanup_stars ? `: ${IMG.cleanup.cleanup_stars === 1 ? "1 star" : `1–${IMG.cleanup.cleanup_stars} stars`}` : ""}`));
  const card = h("div", { class: "card" }, head);
  if (IMG.selecting) card.append(imgSelectBar());
  if (IMG.showCleanup) card.append(imgCleanupBox());
  if (IMG.galleryWarning) card.append(h("p", { class: "hint", role: "status" }, IMG.galleryWarning));
  if (!IMG.gallery.length) card.append(h("p", { class: "empty" }, "Nothing here yet. What you make is kept here with its prompt and seed."));
  else {
    card.append(h("div", { class: "img-grid" }, IMG.gallery.map((e) => imgCard(e, IMG.gallery))));
    if (IMG.gallery.length < IMG.total) card.append(btn(`Show more (${IMG.total - IMG.gallery.length} left)`, () => imgRefresh(true), "", null));
  }
  kids.push(card);
  fill(box, kids);
}

function imgToggle(id) {
  if (IMG.selected.has(id)) IMG.selected.delete(id); else IMG.selected.add(id);
  IMG.confirmBulk = false;
  renderImgGallery();
}

function imgSelectBar() {
  const ids = [...IMG.selected];
  return h("div", { class: "row img-bar", role: "toolbar", "aria-label": "Selected" },
    h("b", {}, `${ids.length} selected`),
    btn(`Select all shown (${IMG.gallery.length})`, () => { IMG.selected = new Set(IMG.gallery.map((e) => e.id)); renderImgGallery(); }, "sm"),
    btn("Clear", () => { IMG.selected = new Set(); renderImgGallery(); }, "sm ghost"),
    ids.length ? [
      h("span", { class: "muted mono-sm" }, "Rate all:"),
      imgStars(0, async (n) => { try { const r = await api("POST", "/api/images/bulk", { ids, action: "rate", stars: n }); IMG.bulkStatus = `Rated ${r.done}.`; } catch (e) { fail(e); } imgRefresh(); }),
      h("a", { class: "btn sm", href: `/api/images/zip?ids=${ids.map(encodeURIComponent).join(",")}`, download: "" }, icon("download"), "Download zip"),
      btn("Add to my pictures", () => { IMG.gallery.filter((e) => IMG.selected.has(e.id)).forEach(imgToTray); IMG.bulkStatus = "Added to Your pictures."; renderImgForm(); renderImgGallery(); }, "sm", "image-plus"),
      btn(IMG.confirmBulk ? `Press again to delete ${ids.length}` : "Delete", async () => {
        if (!IMG.confirmBulk) { IMG.confirmBulk = true; renderImgGallery(); return; }
        IMG.confirmBulk = false;
        try { const r = await api("POST", "/api/images/bulk", { ids, action: "delete" }); IMG.bulkStatus = `Deleted ${r.done}.`; } catch (e) { fail(e); }
        IMG.selected = new Set(); IMG.lastRun = IMG.lastRun.filter((x) => !ids.includes(x.id)); imgRefresh();
      }, `sm ${IMG.confirmBulk ? "danger" : "ghost"}`, "trash"),
    ] : null,
    h("span", { class: "muted mono-sm", role: "status", "aria-live": "polite" }, IMG.bulkStatus));
}

function imgCleanupBox() {
  const names = ["Off", "1 star", "1 and 2 stars", "1 to 3 stars", "1 to 4 stars"];
  return h("div", { class: "img-bar stack" },
    h("p", { class: "hint", style: "margin:0" }, "Deletes the files of low-rated results after a while. Their prompt, settings and stars stay, as \"not this\" examples for training later. Unrated results are never touched."),
    h("div", { class: "row", style: "align-items:flex-end" },
      imgField("Clean up", imgSelect(String(IMG.cleanup.cleanup_stars), names.map((t, i) => [String(i), t]), (v) => { IMG.cleanup.cleanup_stars = Number(v); }, "Which stars to clean up")),
      imgField("after (days)", h("input", { type: "number", min: "0", max: "3650", value: IMG.cleanup.cleanup_days, style: "width:90px",
        oninput: (e) => { IMG.cleanup.cleanup_days = Math.max(0, Math.min(3650, Number(e.target.value) || 0)); } })),
      btn("Save", async () => {
        try {
          const r = await api("POST", "/api/images/settings", IMG.cleanup);
          IMG.wouldPrune = r.would_prune;
          IMG.cleanupStatus = IMG.cleanup.cleanup_stars ? `Saved. ${r.would_prune} would go now.` : "Saved. Clean-up is off.";
        } catch (e) { IMG.cleanupStatus = e.message; }
        renderImgGallery();
      }, "sm primary"),
      IMG.cleanup.cleanup_stars && IMG.wouldPrune ? btn(`Clean up ${IMG.wouldPrune} now`, async () => {
        try { const r = await api("POST", "/api/images/cleanup", {}); IMG.cleanupStatus = `Cleaned up ${r.pruned}.`; IMG.wouldPrune = 0; } catch (e) { IMG.cleanupStatus = e.message; }
        imgRefresh();
      }, "sm") : null),
    h("span", { class: "muted mono-sm", role: "status", "aria-live": "polite" }, IMG.cleanupStatus));
}

function imgPatch(updated) {
  const p = (list) => list.map((x) => (x.id === updated.id ? updated : x));
  IMG.gallery = p(IMG.gallery); IMG.lastRun = p(IMG.lastRun);
  if (IMG.view) IMG.view.list = p(IMG.view.list);
}
async function imgRate(e, stars) {
  try { const u = await api("POST", `/api/images/${encodeURIComponent(e.id)}`, { stars }); imgPatch(u); renderImgGallery(); return u; } catch (err) { fail(err); return e; }
}

// ── the viewer ──
function imgOpen(e, list) {
  if (IMG.view) IMG.view.close(true);
  let disposeMesh = null, confirmDel = false, cur = e;
  const back = h("div", { class: "modal-back", onclick: (ev) => { if (ev.target === back) close(); } });
  const onKey = (ev) => {
    if (ev.key === "Escape") return close();
    if (ev.target.closest && ev.target.closest("textarea,input")) return;
    if (ev.key >= "0" && ev.key <= "5") { imgRate(cur, Number(ev.key)).then(() => go(1)); }
    else if (ev.key === "ArrowRight") go(1);
    else if (ev.key === "ArrowLeft") go(-1);
  };
  function close(keepView) {
    disposeMesh && disposeMesh();
    back.remove();
    document.removeEventListener("keydown", onKey);
    if (!keepView) IMG.view = null;
  }
  const neighbour = (step) => { const l = IMG.view.list; const i = l.findIndex((x) => x.id === cur.id); return l[i + step] || null; };
  function go(step) { const n = neighbour(step); if (n) { cur = n; confirmDel = false; paint(); } }
  function paint() {
    disposeMesh && disposeMesh(); disposeMesh = null;
    const v = (IMG.view.list.find((x) => x.id === cur.id)) || cur;
    cur = v;
    const own = v.model === IMG_UPLOAD;
    const stage = h("div", { class: "img-stage" });
    if (v.kind === "mesh") {
      const holder = h("div", { class: "img-mesh", "aria-label": `3D model: ${imgName(v)}. Drag to turn, scroll to zoom.`, role: "img" });
      stage.append(holder);
      import("/static/vendor/meshview.js").then((m) => { if (IMG.view && cur.id === v.id) disposeMesh = m.showMesh(holder, imgFile(v), () => fill(holder, h("p", { class: "empty" }, "This GLB didn't load. Download it and open it in Blender."))); })
        .catch(() => fill(holder, h("p", { class: "empty" }, "The 3D viewer didn't load. Reload the page.")));
    } else {
      stage.append(h("img", { src: imgFile(v), alt: v.prompt || imgName(v), class: v.model.includes("pixel") ? "pixelated" : "" }));
    }
    stage.append(h("button", { class: "icon-btn img-nav left", "aria-label": "Previous", disabled: !neighbour(-1), onclick: () => go(-1) }, icon("chevron-left")),
      h("button", { class: "icon-btn img-nav right", "aria-label": "Next", disabled: !neighbour(1), onclick: () => go(1) }, icon("chevron-right")));

    const nameIn = h("input", { type: "text", value: v.title || "", maxlength: "80", placeholder: "e.g. Red soldier", "aria-label": "Name",
      onkeydown: (ev) => { if (ev.key === "Enter") ev.target.blur(); },
      onblur: async (ev) => { const t = ev.target.value.trim(); if (t === (v.title || "")) return; try { const u = await api("POST", `/api/images/${encodeURIComponent(v.id)}`, { title: t }); imgPatch(u); cur = u; renderImgGallery(); paintHead(); } catch (er) { fail(er); } } });
    const noteIn = h("textarea", { rows: 2, value: v.note || "", placeholder: "what's good or wrong about it", "aria-label": "Note",
      onblur: async (ev) => { if (ev.target.value === (v.note || "")) return; try { const u = await api("POST", `/api/images/${encodeURIComponent(v.id)}`, { note: ev.target.value }); imgPatch(u); cur = u; } catch (er) { fail(er); } } });
    const dl = h("dl", { class: "img-dl" });
    const row = (k, val) => dl.append(h("dt", {}, k), h("dd", {}, val));
    if (v.size) row("Size", v.size);
    if (v.negative) row("Left out", v.negative);
    Object.entries(v.vars || {}).forEach(([k, val]) => row(imgVarLabel(k), String(val)));
    if (v.duration_ms) row("Took", `${(v.duration_ms / 1000).toFixed(1)} s`);
    row("Made", new Date(v.created).toLocaleString());
    if (v.from) row("From", v.ref ? `${v.from} (${v.ref})` : v.from);
    row("Made by", v.made_by === "blender" ? "Blender, from your drawing" + (v.rigged ? " (rigged)" : "") : v.made_by === "you" ? "you (your own picture)" : "ComfyUI");
    row("Steam", v.made_by === "ai" ? "AI content: disclose it on Steam if it ships." : v.made_by === "blender" ? "No AI: no disclosure needed." : "Yours, as far as Argos knows.");
    if (!own) row("Seed", String(v.seed));

    const meshWfs = IMG.workflows.filter((w) => w.kind === "mesh" && w.needs_image);
    const photo = IMG.workflows.find((w) => w.kind === "image" && w.needs_image);
    const side = h("div", { class: "img-side" },
      imgField("Name", nameIn),
      imgStars(v.stars, async (n) => { cur = await imgRate(v, n); paint(); }, true),
      h("p", { class: "hint", style: "margin:0" }, "Keys: 1 to 5 rate and go on, 0 clears, arrows move."),
      v.prompt ? h("p", { class: "muted", style: "margin:0;white-space:pre-wrap" }, v.prompt) : null,
      dl,
      imgField("Note", noteIn),
      own ? null : h("button", { class: "btn", disabled: IMG.asking || IMG.running, title: "The Assistant rewrites the prompt from your note, then makes a new batch",
        onclick: async () => {
          const note = noteIn.value.trim();
          if (!note) { toast("Write a note first: what should change?", "err"); return; }
          imgLoadSettings(v); IMG.seed = "";
          if (await imgAsk(note)) { close(); imgRun({ source: v.source }); }
          else if (IMG.assistError) toast(IMG.assistError, "err");
        } }, icon("message"), IMG.asking ? "Asking the assistant…" : "Use my note to make a new one"),
      own ? null : h("div", { class: "img-actions" },
        btn("Make again", () => { imgLoadSettings(v); close(); imgRun({ seed: v.seed, n: 1, source: v.source }); }, "sm", "refresh"),
        btn("More like it", () => { imgLoadSettings(v); IMG.seed = ""; close(); imgRun({ source: v.source }); }, "sm", "wand"),
        h("button", { class: "btn sm", title: "Puts this result's kind, prompt, size, seed and settings in the form so you can change one thing", onclick: () => { imgLoadSettings(v); close(); renderImgForm(); } }, icon("copy"), "Copy settings to the form")),
      own ? null : btn("Save these settings as a preset", () => {
        const name = (v.title || imgName(v)).slice(0, 40);
        imgSaveSetup({ name, wf: v.model, prompt: v.prompt, negative: v.negative || "", addons: {}, size: v.size || "", n: IMG.n, vars: { ...(v.vars || {}) } });
        renderImgForm();
      }, "sm", "bookmark"),
      h("a", { class: "btn sm", href: imgFile(v, true), download: "" }, icon("download"), "Download"),
      v.kind === "image" && meshWfs.length ? h("div", { class: "stack" }, h("span", { class: "muted mono-sm" }, "Turn into 3D (works best with one figure on a plain background)"),
        meshWfs.map((m) => btn(m.label || m.id, () => { IMG.wf = m.id; imgSave(); close(); imgRun({ source: v.id, n: 1 }); }, "sm primary", "box"))) : null,
      v.kind === "image" && photo ? h("button", { class: "btn sm", title: "Puts this picture under Your pictures with Pixel art from a photo; press Make to redraw it",
        onclick: () => { imgToTray(v); IMG.wf = photo.id; imgSave(); close(); renderImgForm(); } }, "Redo as pixel art") : null,
      v.kind === "image" ? btn(IMG.tray.some((t) => t.source === v.id) ? "In your pictures" : "Add to my pictures", () => { imgToTray(v); renderImgForm(); paint(); }, "sm ghost", "image-plus") : null,
      v.source ? h("p", { class: "hint", style: "margin:0" }, `Made from picture ${v.source}`) : null,
      h("span", { class: "spacer", style: "flex:1" }),
      btn(confirmDel ? "Press again to delete" : "Delete", async () => {
        if (!confirmDel) { confirmDel = true; paint(); return; }
        try { await api("DELETE", `/api/images/${encodeURIComponent(v.id)}`); } catch (er) { fail(er); return; }
        const next = neighbour(1) || neighbour(-1);
        IMG.view.list = IMG.view.list.filter((x) => x.id !== v.id);
        IMG.gallery = IMG.gallery.filter((x) => x.id !== v.id); IMG.lastRun = IMG.lastRun.filter((x) => x.id !== v.id); IMG.total = Math.max(0, IMG.total - 1);
        renderImgGallery();
        if (next) { cur = next; confirmDel = false; paint(); } else close();
      }, confirmDel ? "sm danger" : "sm ghost", "trash"));
    fill(bodyEl, stage, side);
    paintHead();
  }
  const titleEl = h("h3", {});
  function paintHead() { fill(titleEl, imgName(cur), " ", h("span", { class: "muted", style: "font-weight:400" }, imgLabel(cur.model) + (cur.model === IMG_UPLOAD ? "" : `, seed ${cur.seed}`))); }
  const bodyEl = h("div", { class: "img-view" });
  back.append(h("div", { class: "modal wide img-modal", role: "dialog", "aria-modal": "true", "aria-label": "Viewer" },
    h("header", {}, titleEl, iconBtn("x", "Close", () => close(), "ghost")), bodyEl));
  document.body.append(back);
  document.addEventListener("keydown", onKey);
  IMG.view = { list, close };
  paint();
}

function imgLoadSettings(e) {
  IMG.wf = e.model;
  IMG.prompt = e.prompt;  // already holds the add-ons it was made with
  IMG.addons = {};
  IMG.negative = e.negative || "";
  if (e.size) IMG.size = e.size;
  IMG.vars = { ...IMG.vars, [e.model]: { ...(e.vars || {}) } };
  IMG.seed = String(e.seed);
  imgSave();
}

VIEWS.images = "Images";
onShow.images = () => {
  if ($(".tabs[data-tabs=images] button.on")?.dataset.pane === "draw" && typeof loadDraw === "function") loadDraw();
  const args = S.viewArgs || new URLSearchParams();
  S.viewArgs = null;
  const ready = !IMG.loaded ? loadImages() : (renderImgForm(), imgRefresh());
  if (args.get("pic") || args.get("kind")) Promise.resolve(ready).then(() => imgFromLink(args.get("pic"), args.get("kind")));
};

// Another app's link (drawtoasset's "Continue to 3D figure"): its picture goes in the tray with a kind picked.
function imgFromLink(pic, kind) {
  if (kind && IMG.workflows.find((w) => w.id === kind)) { IMG.wf = kind; imgSave(); }
  if (pic) {
    const e = IMG.gallery.find((x) => x.id === pic);
    if (e) { imgToTray(e); toast(`${imgName(e)}${e.from ? ` from ${e.from}` : ""} is in Your pictures. Press Make when you're ready.`, "ok"); }
    else toast("That picture isn't in the gallery any more.", "err");
  }
  renderImgForm();
}
