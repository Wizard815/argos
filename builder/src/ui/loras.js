"use strict";
/* Argos UI: LoRA adapters. Models -> LoRAs lists every LoRA GGUF in the models folder (found by its header, whatever
   it is called), says what each one does (your note, its Hugging Face card, its header), and finds and downloads
   more. Builder -> LoRAs adds them to a profile with a strength: one --lora-scaled FILE:STRENGTH,... flag.
   Loaded after app.js and uses its helpers (h, fill, api, toast, btn, iconBtn, renderTable, modal, edit, argValue). */

const LORA_FLAG_NAMES = ["lora", "lora-scaled", "lora-init-without-apply"];
LORA_FLAG_NAMES.forEach((n) => KEY_NAMES.add(n));  // their own card, not Other flags

const FIT_TEXT = {
  made: ["ok", "made for this model"],
  family: ["warn", "same kind of model, trained on another"],
  other: ["bad", "won't load: made for another kind of model"],
  unknown: ["", "couldn't read the model to check"],
};
const loraAbout = (l) => l.note || l.about || "";
const loraFor = (l) => l.base || (l.arch ? `any ${l.arch} model` : "unknown");

// ── Models -> LoRAs ─────────────────────────────────────────
const LT = { rows: null, sort: { key: "name", asc: true }, group: lsGet("argos.loras.group") || "base", groups: openGroups("argos.loras.open") };

async function loadLoraTab() {
  try { LT.rows = (await api("GET", "/api/loras")).loras; } catch (e) { fill($("#lTable"), h("tr", {}, h("td", {}, h("div", { class: "empty" }, e.message)))); return; }
  renderLoraTab();
}

function renderLoraTab() {
  if (!LT.rows) return;
  const q = $("#lSearch").value.trim().toLowerCase();
  const rows = LT.rows.filter((l) => !q || `${l.name} ${l.file} ${l.base} ${l.arch} ${l.note} ${l.about} ${(l.tags || []).join(" ")} ${l.repo}`.toLowerCase().includes(q));
  $("#lCount").textContent = `${rows.length} of ${LT.rows.length} LoRA${LT.rows.length === 1 ? "" : "s"}`;
  $$("#lGroup button").forEach((b) => b.classList.toggle("on", b.dataset.v === LT.group));
  const groupOf = {
    base: (l) => ({ key: l.base || l.arch || "?", label: l.base ? `${l.base}` : `${l.arch || "unknown"} (no base model in its header)` }),
    arch: (l) => ({ key: l.arch || "?", label: l.arch || "unknown kind" }),
    folder: (l) => ({ key: l.dir, label: l.dir === "." ? "(models folder)" : l.dir }),
  }[LT.group];
  const cols = [
    { key: "name", label: "LoRA", cell: (l) => h("td", {}, h("div", {}, l.name), h("div", { class: "muted mono-sm", title: l.rel }, l.file)) },
    { key: "base", label: "Made for", cell: (l) => h("td", {}, h("div", {}, loraFor(l)), h("div", { class: "muted mono-sm" }, [l.arch, l.alpha != null ? `alpha ${l.alpha}` : "", l.invocation ? "aLoRA" : ""].filter(Boolean).join(" · "))) },
    { key: "about", label: "What it does", sort: (l) => loraAbout(l).toLowerCase() || null, cell: (l) => h("td", { style: "max-width:460px" },
      l.note ? h("div", {}, l.note) : null,
      l.about ? h("div", { class: l.note ? "muted mono-sm" : "" }, l.about, h("span", { class: "muted mono-sm" }, l.about_source === "card" ? "  · from its card" : "  · from its file")) : null,
      !l.note && !l.about ? h("span", { class: "muted" }, "Not written yet. ", h("a", { href: "#", onclick: (e) => { e.preventDefault(); editLora(l); } }, "Add a note")) : null,
      (l.tags || []).length ? h("div", { class: "chips", style: "margin-top:4px" }, l.tags.slice(0, 6).map((t) => h("span", { class: "chip" }, t))) : null) },
    { key: "size", label: "Size", num: true, cell: (l) => h("td", { class: "num" }, size(l.size)) },
    { key: "mtime", label: "Added", num: true, cell: (l) => h("td", { class: "num muted" }, ago(l.mtime)) },
    { key: "used", label: "Used by", num: true, sort: (l) => l.used_by.length, cell: (l) => h("td", { class: "num", title: l.used_by.join("\n") }, l.used_by.length ? `${l.used_by.length} profile${l.used_by.length === 1 ? "" : "s"}` : "—") },
    { label: "", cell: (l) => h("td", { class: "actions" },
      iconBtn("pencil", "Note and card", () => editLora(l), "ghost"),
      iconBtn("trash", "Delete this LoRA", () => deleteLora(l), "ghost danger")) },
  ];
  renderTable($("#lTable"), cols, rows, LT.sort, LT.rows.length ? "No LoRA matches that filter."
    : "No LoRAs in the models folder yet. Use Find LoRAs, or copy a LoRA .gguf anywhere under the models folder and press Rescan.",
    groupOf ? { group: groupOf, collapsed: { has: (k) => LT.groups.collapsed.has(k) && rows.length > 12 }, onToggle: (k) => { LT.groups.toggle(k); renderLoraTab(); } } : {});
}

function editLora(l) {
  const note = h("textarea", { rows: 4, spellcheck: "true", placeholder: "What it does and when to use it: \"Pirate voice for the kids' story bot\"" });
  note.value = l.note || "";
  const repo = h("input", { type: "text", value: l.repo || "", placeholder: "org/name on Hugging Face", spellcheck: "false" });
  const about = h("div", { class: "hint", style: "margin:0" }, l.about ? `${l.about_source === "card" ? "Its card" : "Its file"} says: ${l.about}` : "Nothing from its card or file yet.");
  const readCard = async () => {
    try {
      const r = await api("POST", "/api/loras/about", { rel: l.rel, repo: repo.value.trim() });
      about.textContent = r.about ? `Its card says: ${r.about}` : "That card has no description to show.";
      loadLoraTab();
    } catch (e) { fail(e); }
  };
  modal(l.name, h("div", { class: "stack" },
    h("div", { class: "muted mono-sm" }, l.rel),
    h("label", { class: "field" }, h("span", {}, "Your note"), note),
    h("label", { class: "field" }, h("span", {}, "Hugging Face repo"), h("div", { class: "row nowrap" }, repo, btn("Read its card", readCard, "sm", "download"))),
    about,
    h("div", { class: "muted mono-sm" }, `Made for: ${loraFor(l)}${l.used_by.length ? ` · used by ${l.used_by.join(", ")}` : ""}`)),
  [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (c) => {
    try { await api("PUT", "/api/loras/note", { rel: l.rel, note: note.value }); c(); toast("Saved.", "ok"); loadLoraTab(); } catch (e) { fail(e); }
  } }]);
}

async function deleteLora(l) {
  const warn = l.used_by.length ? ` ${l.used_by.join(", ")} load${l.used_by.length === 1 ? "s" : ""} it and won't start until you take it out.` : "";
  if (!(await confirmBox(`Delete ${l.file} from the models folder?${warn}`))) return;
  try { await api("POST", "/api/loras/delete", { rel: l.rel }); toast(`Deleted ${l.file}.`, "ok"); loadLoraTab(); } catch (e) { fail(e); }
}

/** Find GGUF LoRAs on Hugging Face: for one of your models (its base repo, from its header) or by words. */
function findLoras(forModel) {
  const libModels = () => ((S.library && S.library.models) || []).map((m) => ({ value: m.name, label: m.name, sub: m.quant }));
  const modelIn = h("input", { type: "text", placeholder: "Which of your models", spellcheck: "false", value: forModel || "" });
  const baseIn = h("input", { type: "text", placeholder: "org/name, e.g. Qwen/Qwen3-8B", spellcheck: "false" });
  const q = h("input", { type: "search", placeholder: "words, e.g. pirate, sql, roleplay", spellcheck: "false" });
  const results = h("div", { class: "file-list" }), files = h("div", { class: "file-list" });
  const baseHint = h("div", { class: "hint", style: "margin:0" }, "LoRAs are trained on one model. Pick yours and Argos reads which Hugging Face model it was made from.");
  const fromModel = async () => {
    const m = ((S.library && S.library.models) || []).find((x) => x.name === modelIn.value.trim());
    if (!m) return;
    try {
      const r = await api("GET", `/api/loras?model=${encodeURIComponent(m.path)}&model_id=${encodeURIComponent(m.id)}`);
      const repos = (r.model && r.model.base_repos) || [];
      baseIn.value = repos[0] || "";
      baseHint.textContent = repos.length ? `Made from ${repos.join(", ")} (read from its file).`
        : "Its file doesn't say what it was made from. Type the original model's repo, or search by words.";
      if (repos.length) search();
    } catch (e) { fail(e); }
  };
  modelIn.addEventListener("change", fromModel);
  const openRepo = async (id) => {
    fill(files, h("div", { class: "empty" }, "Loading…"));
    try {
      const r = await api("GET", `/api/loras/repo?id=${encodeURIComponent(id)}`);
      fill(files, h("div", { class: "stack", style: "padding:6px 8px" }, h("b", {}, id), h("div", { class: "hint", style: "margin:0" }, r.about || "Its card has no description.")),
        r.files.length ? r.files.map((f) => h("div", { class: "file-row" }, h("span", {}, f.name), h("span", { class: "row nowrap" }, h("span", { class: "muted mono-sm" }, size(f.size)),
          f.downloaded ? h("span", { class: "pill ok" }, "have it") : btn("Download", async (e) => {
            e.target.disabled = true;
            try {
              const d = await api("POST", "/api/loras/download", { repo: id, file: f.name, about: r.about });
              toast(`Downloading ${f.name} into ${r.dest.split(/[\\/]/).slice(-2).join("/")}.`, "ok");
              watchLoraDownload(d.download.id);
            } catch (err) { fail(err); e.target.disabled = false; }
          }, "sm primary"))))
          : r.has_safetensors ? h("div", { class: "row", style: "padding:6px 8px" }, h("span", { class: "hint", style: "flex:1;margin:0" }, "Only safetensors here. Argos can convert it to GGUF."),
            btn("Convert to GGUF…", () => convertRepo(id), "sm primary", "refresh"))
            : h("div", { class: "empty" }, "No .gguf or .safetensors files in that repo."));
    } catch (e) { fill(files, h("div", { class: "empty" }, e.message)); }
  };
  const search = async () => {
    const base = baseIn.value.trim(), words = q.value.trim();
    if (/^[\w.-]+\/[\w.-]+$/.test(words)) return openRepo(words);
    if (!base && words.length < 2) return fill(results, h("div", { class: "empty" }, "Pick a model or type some words."));
    fill(results, h("div", { class: "empty" }, "Searching…"));
    try {
      const r = await api("GET", `/api/loras/find?${new URLSearchParams({ base, q: words })}`);
      fill(results, r.results.length ? r.results.map((x) => h("div", { class: "file-row", onclick: () => openRepo(x.id) }, h("span", {}, x.id),
        h("span", { class: "muted mono-sm" }, `${num(x.downloads, 0)} downloads`))) : h("div", { class: "empty" }, "No GGUF LoRAs found. Try other words, or a bigger family name."));
    } catch (e) { fill(results, h("div", { class: "empty" }, e.message)); }
  };
  [q, baseIn].forEach((el) => el.addEventListener("keydown", (e) => { if (e.key === "Enter") search(); }));
  modal("Find LoRAs on Hugging Face", h("div", { class: "stack" },
    h("div", { class: "fields" },
      h("label", { class: "field wide" }, h("span", {}, "For my model"), attachCombo(modelIn, libModels)),
      h("label", { class: "field wide" }, h("span", {}, "Made from (Hugging Face)"), baseIn),
      h("label", { class: "field wide" }, h("span", {}, "Words"), h("div", { class: "row nowrap" }, q, btn("Search", search, "sm primary", "search")))),
    baseHint, results, files), [{ label: "Close", run: (c) => c() }]);
  if (forModel) fromModel();
}

function watchLoraDownload(id) {
  const tick = async () => {
    let job;
    try { job = (await api("GET", "/api/downloads")).downloads.find((d) => d.id === id); } catch (e) { return; }
    if (job && (job.status === "running" || job.status === "queued")) { setTimeout(tick, 1500); return; }
    if (job && job.status === "done") toast(`LoRA downloaded: ${(job.files[0] || {}).name || ""}`, "ok");
    else if (job) toast(`LoRA download ${job.status}: ${job.error || ""}`, "err");
    loadLoraTab();
    LB.key = null;
    if (S.view === "builder" && B.parsed) renderBuilderLoras();
  };
  setTimeout(tick, 1000);
}

// ── Builder -> LoRAs card ──────────────────────────────────
// The picks live in the command itself: one --lora-scaled a.gguf:0.8,b.gguf:1 (a --lora list counts as strength 1).
const LB = { key: null, data: null, busy: false };

function lorasInCommand() {
  const out = [];
  (B.parsed?.args || []).forEach((a) => {
    if ((a.name !== "lora" && a.name !== "lora-scaled") || a.value == null) return;
    String(a.value).split(",").map((x) => x.trim()).filter(Boolean).forEach((item) => {
      let file = item, scale = 1;
      if (a.name === "lora-scaled") {
        const i = item.lastIndexOf(":");
        if (i > 0 && !Number.isNaN(Number(item.slice(i + 1)))) { file = item.slice(0, i); scale = Number(item.slice(i + 1)); }
      }
      out.push({ file, scale });
    });
  });
  return out;
}

function writeLoras(picks, off) {
  const drop = {};
  (B.parsed?.args || []).forEach((a, i) => { if (a.name === "lora" || a.name === "lora-scaled") drop[i] = null; });
  const value = picks.filter((p) => p.file).map((p) => `${p.file}:${+Number(p.scale).toFixed(2)}`).join(",");
  return edit({ "lora-scaled": value || null, "lora-init-without-apply": value && off ? true : null }, undefined, drop);
}

async function renderBuilderLoras() {
  const box = $("#bLoras");
  if (!box || !B.parsed) return;
  const model = argValue("model") || "", key = `${model}|${B.parsed.model_id || ""}`;
  if (LB.key !== key && !LB.busy) {
    LB.busy = true;
    try { LB.data = await api("GET", `/api/loras?model=${encodeURIComponent(model)}&model_id=${encodeURIComponent(B.parsed.model_id || "")}`); LB.key = key; }
    catch (e) { LB.data = null; fill(box, h("p", { class: "hint" }, e.message)); }
    LB.busy = false;
  }
  if (!LB.data) return;
  const all = LB.data.loras || [];
  const picks = lorasInCommand();
  const off = argValue("lora-init-without-apply") != null;
  const byPath = (p) => all.find((l) => l.path === p) || all.find((l) => p.endsWith(`/${l.rel}`)) || all.find((l) => p.split(/[\\/]/).pop() === l.file);
  const order = { made: 0, family: 1, unknown: 2, other: 3 };
  const options = (cur) => {
    const groups = [["made", "Made for this model"], ["family", `Same kind of model (${(all.find((l) => l.fit === "family") || {}).arch || ""})`], ["unknown", "Couldn't check"], ["other", "Won't load: another kind of model"]];
    const known = byPath(cur.file);
    return [
      known ? null : h("option", { value: cur.file, selected: true }, `${cur.file.split(/[\\/]/).pop()} (not in the models folder)`),
      ...groups.map(([fit, label]) => {
        const list = all.filter((l) => (l.fit || "unknown") === fit).sort((a, b) => a.name.localeCompare(b.name));
        return list.length ? h("optgroup", { label }, list.map((l) => h("option", { value: l.path, selected: known === l, disabled: fit === "other" && known !== l },
          `${l.name}${loraAbout(l) ? ` · ${loraAbout(l).slice(0, 60)}${loraAbout(l).length > 60 ? "…" : ""}` : ""}`))) : null;
      }),
    ];
  };
  const set = (i, patch) => writeLoras(picks.map((p, j) => (j === i ? { ...p, ...patch } : p)), off);
  const rows = picks.map((p, i) => {
    const l = byPath(p.file);
    const [cls, fitText] = FIT_TEXT[(l && l.fit) || "unknown"];
    const sel = h("select", { "aria-label": `LoRA ${i + 1}`, style: "flex:1;min-width:0", onchange: (e) => set(i, { file: e.target.value }) }, options(p));
    const strength = h("input", { type: "range", min: "0", max: "2", step: "0.05", value: String(p.scale), "aria-label": "Strength", style: "width:110px",
      onchange: (e) => set(i, { scale: Number(e.target.value) }) });
    const exact = h("input", { type: "number", min: "-4", max: "4", step: "0.05", value: String(p.scale), "aria-label": "Strength", style: "width:64px",
      onchange: (e) => set(i, { scale: Number(e.target.value) || 0 }) });
    const word = h("span", { class: "muted mono-sm", style: "min-width:84px" }, strengthWord(p.scale));
    strength.addEventListener("input", () => { exact.value = strength.value; word.textContent = strengthWord(Number(strength.value)); });
    return h("div", { class: "stack", style: "gap:4px;padding:6px 0;border-bottom:1px solid var(--line)" },
      h("div", { class: "row", style: "flex-wrap:nowrap" }, h("span", { class: "muted mono-sm", title: off ? "the id apps use to turn it on" : "" }, `#${i}`), sel,
        iconBtn("x", "Take this LoRA out", () => writeLoras(picks.filter((_, j) => j !== i), off), "ghost")),
      h("div", { class: "row", style: "flex-wrap:nowrap" }, h("span", { class: "muted mono-sm" }, "strength"), strength, exact, word,
        h("span", { class: `pill ${cls}`, style: "margin-left:auto" }, l ? fitText : "not found")),
      h("div", { class: "hint", style: "margin:0" }, l ? (loraAbout(l) || "No description yet. Add a note under Models → LoRAs.") : "This file isn't in the models folder: llama-server won't start until it is."));
  });
  const unused = all.filter((l) => l.fit !== "other" && !picks.some((p) => byPath(p.file) === l)).sort((a, b) => (order[a.fit] ?? 2) - (order[b.fit] ?? 2));
  const add = () => {
    if (!unused.length) return toast(all.length ? "Every LoRA that fits this model is on already." : "No LoRAs yet. Use Find LoRAs.", all.length ? "" : "err");
    writeLoras([...picks, { file: unused[0].path, scale: 1 }], off);
  };
  const modelName = $("#bBase").value.trim();
  const offBox = h("input", { type: "checkbox", checked: off, disabled: !picks.length, onchange: (e) => writeLoras(picks, e.target.checked) });
  fill(box,
    picks.length ? rows : h("p", { class: "hint", style: "margin:0" }, all.length
      ? `${all.filter((l) => l.fit === "made").length} made for this model, ${all.filter((l) => l.fit === "family").length} for the same kind. A LoRA changes how the model answers: a style, a skill or a character.`
      : "No LoRAs in the models folder yet."),
    h("div", { class: "row", style: "margin-top:8px" },
      btn("Add LoRA", add, "sm", "plus"),
      btn("Find LoRAs…", () => findLoras(modelName), "sm ghost", "search"),
      btn("All LoRAs", () => { show("models"); $('.tabs[data-tabs=models] button[data-pane="loras"]').click(); }, "sm ghost")),
    picks.length > 1 ? h("p", { class: "hint", style: "margin:6px 0 0" }, `${picks.length} LoRAs stacked: their changes add up and can fight each other. Start each around 0.5 to 0.8 and raise the one you want more of.`) : null,
    h("details", { class: "hint", style: "margin-top:6px" }, h("summary", {}, "What does strength do?"),
      h("p", { style: "margin:4px 0" }, "Strength is how much the LoRA changes the model's answers."),
      h("ul", { style: "margin:0;padding-left:18px" },
        h("li", {}, h("b", {}, "0"), ": off, the plain model."),
        h("li", {}, h("b", {}, "0.5"), ": half the change. A lighter touch."),
        h("li", {}, h("b", {}, "1"), ": as trained. Start here with one LoRA."),
        h("li", {}, h("b", {}, "above 1"), ": exaggerated. Often makes answers worse."),
        h("li", {}, h("b", {}, "below 0"), ": pushes the other way. Rarely useful.")),
      h("p", { style: "margin:4px 0 0" }, "You can stack several LoRAs. Each one's change adds to the others, so lower them a bit when you use two or more.")),
    h("details", { class: "hint", style: "margin-top:4px" }, h("summary", {}, "One model, several LoRA profiles"),
      h("p", { style: "margin:4px 0 0" }, "Save each LoRA mix as its own profile of the same model (and one without LoRAs if you want the plain model too). "
        + "When profiles only differ in their LoRAs, Argos runs the model once with all of their LoRAs loaded, and each request gets the strengths of the profile it picked. "
        + "Switching profiles in an app then never reloads the model. Anything else that differs (context size, cache type, GPUs) makes a separate copy."),
      h("p", { style: "margin:4px 0 0" }, "The profile decides the LoRAs: on these profiles Argos replaces any LoRA setting an app sends.")),
    picks.length ? h("label", { class: "check", style: "margin-top:8px" }, offBox, "Load switched off: apps turn each on per request") : null,
    picks.length && off ? h("p", { class: "hint", style: "margin:4px 0 0" }, "Apps add ", h("code", {}, `"lora": [{"id": 0, "scale": 1.0}]`),
      " to a chat request to turn LoRA #0 on for that answer, at the strength they ask for. Without it the model answers as if no LoRA were loaded.") : null);
}

/** A strength in plain words, shown beside the slider. */
function strengthWord(v) {
  v = Number(v) || 0;
  if (v === 0) return "off";
  if (v < 0) return "reversed";
  if (v < 0.45) return "a hint";
  if (v < 0.9) return "light";
  if (v <= 1.1) return "as trained";
  if (v <= 1.5) return "strong";
  return "too strong?";
}

$("#lFind").onclick = () => findLoras("");
$("#lSearch").addEventListener("input", debounce(renderLoraTab, 120));
$$("#lGroup button").forEach((b) => (b.onclick = () => { LT.group = b.dataset.v; lsSet("argos.loras.group", LT.group); renderLoraTab(); }));
