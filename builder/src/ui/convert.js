"use strict";
/* Argos UI: Models -> Convert. Safetensors models and LoRAs to GGUF through argos-convert (docker/convert): from a
   Hugging Face repo (Argos downloads it first) or a folder already in the models folder. Loaded after app.js and
   uses its helpers (h, fill, api, toast, btn, iconBtn, renderTable, modal, size, ago). */

const CV = { data: null, plan: null, timer: 0 };
const CV_MODEL_QUANTS = [["Q4_K_M", "most used: small, good"], ["Q5_K_M", "a bit bigger, a bit better"], ["Q6_K", "close to the original"],
  ["Q8_0", "nearly lossless, twice Q4"], ["Q4_0", "fastest on old GPUs"], ["IQ4_XS", "smaller than Q4_K_M"], ["Q3_K_M", "tight on VRAM"],
  ["Q2_K", "last resort"], ["F16", "the full converted file"], ["BF16", "full, bfloat16"]];
const CV_LORA_QUANTS = [["Q8_0", "half the size, same answers"], ["F16", "as trained"], ["BF16", "as trained, bfloat16"]];
const CV_STATUS = { downloading: "accent", sending: "accent", converting: "accent", done: "ok", failed: "bad", cancelled: "warn", interrupted: "warn" };

async function loadConvertTab() {
  try { CV.data = await api("GET", "/api/convert"); } catch (e) { fill($("#cvJobs"), h("div", { class: "empty" }, e.message)); return; }
  renderConvert();
  clearTimeout(CV.timer);
  if (CV.data.jobs.some((j) => ["downloading", "sending", "converting"].includes(j.status))) {
    CV.timer = setTimeout(() => { if (S.view === "models" && $('.tabs[data-tabs=models] button[data-pane="convert"]').classList.contains("on")) loadConvertTab(); }, 2000);
  }
}

function quantPicker(kind, picked) {
  const list = kind === "lora" ? CV_LORA_QUANTS : CV_MODEL_QUANTS;
  const want = new Set(picked && picked.length ? picked : (kind === "lora" ? ["Q8_0"] : String((CV.data && CV.data.settings.quants) || "Q4_K_M").split(",")));
  const boxes = list.map(([q, why]) => {
    const input = h("input", { type: kind === "lora" ? "radio" : "checkbox", name: `cvq-${kind}`, value: q, checked: want.has(q) });
    return h("label", { class: "check", title: why, style: "min-width:150px" }, input, h("span", {}, q, " ", h("span", { class: "muted mono-sm" }, why)));
  });
  const el = h("div", { class: "row", style: "flex-wrap:wrap;gap:6px 14px" }, boxes);
  el.value = () => $$("input:checked", el).map((i) => i.value);
  return el;
}

function renderConvert() {
  const d = CV.data, c = d.converter;
  const url = h("input", { type: "text", value: d.settings.url || "", placeholder: "http://argos-convert:8190", spellcheck: "false", style: "flex:1" });
  const token = h("input", { type: "password", value: d.settings.token || "", placeholder: "CONVERT_TOKEN", spellcheck: "false", style: "flex:1" });
  const delSrc = h("input", { type: "checkbox", checked: !!d.settings.delete_sources });
  const save = async () => {
    try { await api("PUT", "/api/settings/convert", { url: url.value.trim(), token: token.value, delete_sources: delSrc.checked }); toast("Saved.", "ok"); loadConvertTab(); }
    catch (e) { fail(e); }
  };
  const state = !c.configured ? h("span", { class: "pill warn" }, "not set up")
    : c.ok ? h("span", { class: "pill ok" }, `ready · ${c.threads} threads · ${size(c.free_bytes || 0)} free${c.llama_cpp ? ` · llama.cpp ${c.llama_cpp.slice(0, 7)}` : ""}`)
      : h("span", { class: "pill bad", title: c.error || "" }, "not answering");
  fill($("#cvSetup"),
    h("div", { class: "card-head" }, h("h2", {}, "Converter"), state),
    h("p", { class: "hint" }, "argos-convert is a small container beside Argos (docker/convert) built from your llama.cpp, so the GGUFs match the llama-server that runs them. It mounts the same models folder. ",
      c.configured && !c.ok && c.error ? h("b", {}, c.error) : null),
    h("div", { class: "row", style: "flex-wrap:nowrap" }, url, token, btn("Save", save, "sm primary")),
    h("label", { class: "check", style: "margin-top:6px" }, delSrc, "Delete the downloaded safetensors once converted"));

  const folders = h("table", { class: "dense" });
  renderTable(folders, [
    { key: "rel", label: "Folder", cell: (f) => h("td", { class: "mono-sm" }, f.rel) },
    { key: "kind", label: "Kind", cell: (f) => f.kind === "lora" ? "LoRA" : "model" },
    { key: "size", label: "Size", num: true, cell: (f) => h("td", { class: "num" }, size(f.size)) },
    { label: "", cell: (f) => h("td", { class: "actions" }, btn("Convert…", () => convertFolder(f), "sm", "refresh")) },
  ], d.folders, { key: "rel", asc: true }, "No safetensors folders in the models folder. Copy one in (config.json or adapter_config.json beside the .safetensors files).");
  fill($("#cvFolders"), h("div", { class: "card-head" }, h("h2", {}, "From a folder here")), h("div", { class: "table-wrap" }, folders));

  const jobs = h("table", { class: "dense" });
  renderTable(jobs, [
    { label: "What", cell: (j) => h("td", {}, h("div", {}, j.name, " ", h("span", { class: "muted mono-sm" }, j.kind === "lora" ? "LoRA" : j.quants.join(", "))),
      h("div", { class: "muted mono-sm" }, j.repo || j.source)) },
    { label: "Status", cell: (j) => h("td", {}, h("span", { class: `pill ${CV_STATUS[j.status] || ""}` }, j.status), j.step ? h("div", { class: "muted mono-sm" }, j.step) : null,
      j.error ? h("div", { class: "mono-sm", style: "color:var(--danger);max-width:420px" }, j.error) : null) },
    { label: "Made", cell: (j) => h("td", { class: "mono-sm" }, (j.outputs || []).map((o) => h("div", {}, o))) },
    { label: "", num: true, cell: (j) => h("td", { class: "num muted" }, ago(j.created_at)) },
    { label: "", cell: (j) => h("td", { class: "actions" },
      (j.log || []).length ? iconBtn("file-text", "Log", () => modal(`Log: ${j.name}`, h("pre", { class: "code", style: "max-height:60vh;overflow:auto" }, j.log.join("\n")))) : null,
      ["downloading", "sending", "converting"].includes(j.status) ? iconBtn("x", "Cancel", async () => { try { await api("POST", `/api/convert/${j.id}/cancel`); loadConvertTab(); } catch (e) { fail(e); } }, "ghost danger") : null) },
  ], d.jobs, { key: null }, "Nothing converted yet.");
  fill($("#cvJobs"), h("div", { class: "card-head" }, h("h2", {}, "Conversions")), h("div", { class: "table-wrap" }, jobs));
}

async function checkConvertRepo() {
  const repo = $("#cvRepo").value.trim();
  const box = $("#cvPlan");
  if (!/^[\w.-]+\/[\w.-]+$/.test(repo)) return fill(box, h("div", { class: "empty" }, "Paste a repo as org/name, e.g. HuggingFaceTB/SmolLM2-135M-Instruct."));
  fill(box, h("div", { class: "empty" }, "Reading the repo…"));
  let p;
  try { p = (await api("GET", `/api/convert/plan?repo=${encodeURIComponent(repo)}`)).plan; } catch (e) { fill(box, h("div", { class: "empty" }, e.message)); return; }
  const quants = quantPicker(p.kind);
  const name = h("input", { type: "text", value: p.name, spellcheck: "false" });
  const go = async (e) => {
    e.target.disabled = true;
    try {
      await api("POST", "/api/convert", { repo: p.repo, quants: quants.value(), name: name.value.trim() });
      toast(`Downloading ${p.repo}, then converting it.`, "ok");
      fill(box); $("#cvRepo").value = "";
      loadConvertTab();
    } catch (err) { fail(err); e.target.disabled = false; }
  };
  fill(box, h("div", { class: "stack" },
    h("div", {}, h("b", {}, p.kind === "lora" ? "A LoRA" : "A model"), ` · ${p.files.length} files · ${size(p.size)} to download`,
      p.kind === "lora" ? ` · made for ${p.base || "unknown (its adapter_config.json doesn't say)"}` : "",
      p.gguf_too ? h("span", { class: "pill warn", style: "margin-left:8px" }, "this repo has GGUF files too") : null),
    p.about ? h("p", { class: "hint", style: "margin:0" }, p.about) : null,
    p.base_error ? h("p", { class: "hint", style: "margin:0;color:var(--danger)" }, p.base_error) : null,
    h("label", { class: "field" }, h("span", {}, p.kind === "lora" ? "Type" : "Quants to make"), quants),
    h("label", { class: "field" }, h("span", {}, "Name"), name),
    h("p", { class: "hint", style: "margin:0" }, p.kind === "lora"
      ? `Lands in loras/${p.name}/ and shows up under LoRAs.` : `Lands in ${p.name}-GGUF/ in the models folder. Needs about ${size(p.size * 2.1)} free while it works.`),
    h("div", { class: "row end" }, btn("Convert to GGUF", go, "primary sm", "refresh"))));
}

function convertFolder(f) {
  const quants = quantPicker(f.kind);
  const name = h("input", { type: "text", value: f.name, spellcheck: "false" });
  const base = h("input", { type: "text", placeholder: "org/name, only if its adapter_config.json doesn't say", spellcheck: "false" });
  modal(`Convert ${f.rel}`, h("div", { class: "stack" },
    h("label", { class: "field" }, h("span", {}, f.kind === "lora" ? "Type" : "Quants to make"), quants),
    h("label", { class: "field" }, h("span", {}, "Name"), name),
    f.kind === "lora" ? h("label", { class: "field" }, h("span", {}, "Base model on Hugging Face"), base) : null,
    h("p", { class: "hint", style: "margin:0" }, "The folder is kept; only the GGUF files are added.")),
  [{ label: "Cancel", run: (c) => c() }, { label: "Convert", cls: "primary", run: async (c) => {
    try { await api("POST", "/api/convert", { folder: f.rel, quants: quants.value(), name: name.value.trim(), base: base.value.trim() }); c(); toast("Converting.", "ok"); loadConvertTab(); }
    catch (e) { fail(e); }
  } }]);
}

/** From Download or Find LoRAs: open Convert with this repo checked. */
function convertRepo(repo) {
  $$(".modal-back").forEach((m) => m.remove());
  show("models");
  $('.tabs[data-tabs=models] button[data-pane="convert"]').click();
  $("#cvRepo").value = repo;
  checkConvertRepo();
}

$("#cvCheck").onclick = checkConvertRepo;
$("#cvRepo").addEventListener("keydown", (e) => { if (e.key === "Enter") checkConvertRepo(); });
