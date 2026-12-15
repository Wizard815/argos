"use strict";
/* Argos UI: Models -> Convert. Safetensors models and LoRAs to GGUF, run inside Argos by the converter add-on
   (Install on this tab): from a Hugging Face repo (Argos downloads it first) or a folder already in the models folder. Loaded after app.js and
   uses its helpers (h, fill, api, toast, btn, iconBtn, renderTable, modal, size, ago). */

const CV = { data: null, plan: null, timer: 0, install: null, installTimer: 0 };
const CV_MODEL_QUANTS = [["Q4_K_M", "most used: small, good"], ["Q5_K_M", "a bit bigger, a bit better"], ["Q6_K", "close to the original"],
  ["Q8_0", "nearly lossless, twice Q4"], ["Q4_0", "fastest on old GPUs"], ["IQ4_XS", "smaller than Q4_K_M"], ["Q3_K_M", "tight on VRAM"],
  ["Q2_K", "last resort"], ["F16", "the full converted file"], ["BF16", "full, bfloat16"]];
const CV_LORA_QUANTS = [["Q8_0", "half the size, same answers"], ["F16", "as trained"], ["BF16", "as trained, bfloat16"]];
const CV_STATUS = { downloading: "accent", sending: "accent", converting: "accent", done: "ok", failed: "bad", cancelled: "warn", interrupted: "warn" };

async function loadConvertTab() {
  try { CV.data = await api("GET", "/api/convert"); } catch (e) { fill($("#cvJobs"), h("div", { class: "empty" }, e.message)); return; }
  if (!CV.install) {
    try { CV.install = (await api("GET", "/api/runners/convert/install")).job; } catch { CV.install = null; }
    if (CV.install && CV.install.state === "running") watchConverterInstall();
  }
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

async function installConverter() {
  const ok = await confirmBox(h("div", {}, h("p", {}, "Install the GGUF converter inside Argos? It downloads llama.cpp's convert scripts (Wizard's mx-llama.cpp fork, pinned), "
    + "a Python with PyTorch for the CPU (about 1.5 GB), and builds llama-quantize. It takes 5 to 15 minutes and lands in runners/convert, so it survives an image rebuild.")), "Install");
  if (!ok) return;
  try { await api("POST", "/api/runners/convert/install"); toast("Installing the converter…", "ok"); watchConverterInstall(); } catch (e) { fail(e); }
}

function watchConverterInstall() {
  clearTimeout(CV.installTimer);
  const tick = async () => {
    try { CV.install = (await api("GET", "/api/runners/convert/install")).job; } catch { CV.install = null; }
    if (CV.install && CV.install.state === "running") { renderConverterCard(); CV.installTimer = setTimeout(tick, 2000); return; }
    if (CV.install && CV.install.state === "failed") toast(`Converter install failed: ${CV.install.error || "see the log"}`, "err");
    if (CV.install && CV.install.state === "done") toast("Converter installed.", "ok");
    loadConvertTab();
  };
  tick();
}

function renderConverterCard() {
  const d = CV.data, c = d.converter, job = CV.install;
  const installing = job && job.state === "running";
  const delSrc = h("input", { type: "checkbox", checked: !!d.settings.delete_sources });
  delSrc.onchange = async () => { try { await api("PUT", "/api/settings/convert", { delete_sources: delSrc.checked }); d.settings.delete_sources = delSrc.checked; } catch (e) { fail(e); } };
  const state = installing ? h("span", { class: "pill accent" }, `installing · step ${job.step} of ${job.steps}`)
    : !c.installed ? h("span", { class: "pill warn" }, c.detail && c.detail.startsWith("half") ? "half installed" : "not installed")
      : c.ok ? h("span", { class: "pill ok" }, `ready · ${c.threads} threads · ${size(c.free_bytes || 0)} free${c.llama_cpp ? ` · llama.cpp ${c.llama_cpp}` : ""}`)
        : h("span", { class: "pill bad", title: c.error || "" }, "not working");
  const log = job && job.log ? h("pre", { class: "code", style: "max-height:220px;overflow:auto;margin-top:8px" }, job.log.split("\n").slice(-40).join("\n")) : null;
  if (log) setTimeout(() => { log.scrollTop = log.scrollHeight; });
  fill($("#cvSetup"),
    h("div", { class: "card-head" }, h("h2", {}, "Converter"), state),
    !c.installed || installing
      ? h("div", {},
        h("p", { class: "hint" }, "Argos turns safetensors into GGUF itself, with llama.cpp's own scripts from your mx-llama.cpp fork, so the files match the llama-server that runs them. "
          + "Install it once: it runs on the CPU and needs about 1.5 GB in runners/convert.", !installing && c.detail && c.detail.startsWith("half") ? h("b", {}, " " + c.detail) : null),
        installing ? null : h("div", { class: "row" }, btn("Install the converter", installConverter, "primary sm", "download")),
        job && job.state === "failed" ? h("p", { class: "hint", style: "color:var(--danger)" }, job.error || "The install failed: the log says where.") : null,
        log)
      : h("div", {},
        h("p", { class: "hint" }, "Installed in runners/convert (", c.detail || "", "). It converts one thing at a time, on the CPU. ",
          c.ok ? null : h("b", {}, c.error || "")),
        h("div", { class: "row" },
          h("label", { class: "check" }, delSrc, "Delete the downloaded safetensors once converted"),
          h("span", { style: "flex:1" }),
          btn("Reinstall", installConverter, "sm ghost", "refresh"))));
}

function convertedCell(f) {
  if (!f.converted || !f.converted.length) return h("td", {}, h("span", { class: "pill warn" }, "not converted"));
  return h("td", {}, h("span", { class: "pill ok", title: f.converted.join("\n") }, "converted"),
    h("div", { class: "muted mono-sm" }, f.converted.map((o) => o.split("/").pop()).join(", ")));
}

async function deleteConvertedFolder(f) {
  const ok = await confirmBox(h("div", {}, h("p", {}, `Delete ${f.rel} (${size(f.size)})? Its GGUF files stay:`),
    h("pre", { class: "pre" }, f.converted.join("\n")), h("p", { class: "hint" }, "This removes the safetensors folder from disk. You can download it again from Hugging Face if it came from there.")), "Delete");
  if (!ok) return;
  try { const r = await api("POST", "/api/convert/folder/delete", { folder: f.rel }); toast(`Deleted ${f.rel}, ${size(r.freed)} freed.`, "ok"); loadConvertTab(); } catch (e) { fail(e); }
}

async function retryConvert(j, fix) {
  try { await api("POST", `/api/convert/${j.id}/retry`, { fix }); toast(fix ? "Fixed, converting again." : "Trying again.", "ok"); loadConvertTab(); } catch (e) { fail(e); }
}

async function clearConvert(j) {
  if (j.status !== "done") {
    const ok = await confirmBox(`Remove this job${j.source && j.source.startsWith(".convert/") ? " and the files it downloaded" : ""}?`, "Remove");
    if (!ok) return;
  }
  try { await api("DELETE", `/api/convert/${j.id}`); loadConvertTab(); } catch (e) { fail(e); }
}

function renderConvert() {
  const d = CV.data;
  renderConverterCard();

  const folders = h("table", { class: "dense" });
  renderTable(folders, [
    { key: "rel", label: "Folder", cell: (f) => h("td", { class: "mono-sm" }, f.rel) },
    { key: "kind", label: "Kind", cell: (f) => f.kind === "lora" ? "LoRA" : "model" },
    { key: "size", label: "Size", num: true, cell: (f) => h("td", { class: "num" }, size(f.size)) },
    { label: "GGUF", cell: convertedCell },
    { label: "", cell: (f) => h("td", { class: "actions" },
      f.converted && f.converted.length ? btn("Delete safetensors", () => deleteConvertedFolder(f), "sm ghost danger", "trash") : null,
      btn(f.converted && f.converted.length ? "Convert again…" : "Convert…", () => convertFolder(f), "sm", "refresh")) },
  ], d.folders.slice().sort((a, b) => (a.converted.length > 0) - (b.converted.length > 0)), { key: null }, "No safetensors folders in the models folder. Copy one in (config.json or adapter_config.json beside the .safetensors files).");
  fill($("#cvFolders"), h("div", { class: "card-head" }, h("h2", {}, "From a folder here")), h("div", { class: "table-wrap" }, folders));

  const jobs = h("table", { class: "dense" });
  renderTable(jobs, [
    { label: "What", cell: (j) => h("td", {}, h("div", {}, j.name, " ", h("span", { class: "muted mono-sm" }, j.kind === "lora" ? "LoRA" : j.quants.join(", "))),
      h("div", { class: "muted mono-sm" }, j.repo || j.source)) },
    { label: "Status", cell: (j) => h("td", {}, h("span", { class: `pill ${CV_STATUS[j.status] || ""}` }, j.status), j.step ? h("div", { class: "muted mono-sm" }, j.step) : null,
      j.status === "failed" && j.help ? h("div", { style: "min-width:240px;max-width:340px;margin-top:4px" }, j.help.why) : null,
      (j.fixed || []).length ? h("div", { class: "muted mono-sm" }, "fixed ", j.fixed.join("; ")) : null,
      ["failed", "cancelled", "interrupted"].includes(j.status) ? h("div", { class: "row", style: "margin-top:6px;gap:6px" },
        j.status === "failed" && j.help && j.help.fix ? btn("Fix and retry", () => retryConvert(j, true), "sm primary", "check") : null,
        btn("Retry", () => retryConvert(j, false), "sm", "refresh")) : null,
      j.error ? h("details", { style: "max-width:460px" }, h("summary", { class: "muted mono-sm" }, "the error"), h("div", { class: "mono-sm", style: "color:var(--danger)" }, j.error)) : null) },
    { label: "Made", cell: (j) => h("td", { class: "mono-sm" }, (j.outputs || []).map((o) => h("div", {}, o))) },
    { label: "", num: true, cell: (j) => h("td", { class: "num muted" }, ago(j.created_at)) },
    { label: "", cell: (j) => h("td", { class: "actions" },
      (j.log || []).length ? iconBtn("file-text", "Log", () => modal(`Log: ${j.name}`, h("pre", { class: "code", style: "max-height:60vh;overflow:auto" }, j.log.join("\n")))) : null,
      ["downloading", "sending", "converting"].includes(j.status) ? iconBtn("x", "Cancel", async () => { try { await api("POST", `/api/convert/${j.id}/cancel`); loadConvertTab(); } catch (e) { fail(e); } }, "ghost danger")
        : iconBtn("trash", j.status === "done" ? "Remove from the list" : "Remove, with its downloaded files", () => clearConvert(j), "ghost")) },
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
