"use strict";
/* Argos UI: Models -> Train. Make a LoRA from your own conversations (Overseer's training set or a .jsonl file) on
   one card, through the argos-train container. The finished LoRA lands in Models -> LoRAs with a note.
   Loaded after app.js and uses its helpers (h, fill, api, toast, fail, btn, iconBtn, modal, attachCombo, ago, size). */

const TR = { state: null, job: null, timer: null, data: null, filename: "" };

async function loadTrainTab() {
  try { TR.state = await api("GET", "/api/train"); } catch (e) { fill($("#trMain"), h("div", { class: "empty" }, e.message)); return; }
  const cur = (TR.state.nodes.find((n) => n.busy) || {}).job;
  if (cur && (!TR.job || TR.job.id !== cur.id)) TR.job = cur;
  if (!TR.job && TR.state.jobs.length) TR.job = TR.state.jobs[0];
  renderTrainTab();
  if (TR.job && ["queued", "downloading", "running"].includes(TR.job.state)) watchTrainJob(TR.job.id);
}

function trainPaneOn() {
  const b = $('.tabs[data-tabs=models] button[data-pane="train"]');
  return b && b.classList.contains("on") && !document.hidden;
}

function watchTrainJob(id) {
  clearTimeout(TR.timer);
  const tick = async () => {
    if (!trainPaneOn()) { TR.timer = setTimeout(tick, 4000); return; }
    try {
      const r = await api("GET", `/api/train/jobs/${encodeURIComponent(id)}`);
      const was = TR.job && TR.job.id === r.job.id ? TR.job.state : "";
      TR.job = r.job;
      renderTrainJob();
      if (["queued", "downloading", "running"].includes(r.job.state)) { TR.timer = setTimeout(tick, 2000); return; }
      if (r.job.state === "done" && ["queued", "downloading", "running"].includes(was)) toast(`LoRA “${r.job.name}” is ready in Models -> LoRAs.`, "ok");
      loadTrainTab();
    } catch (e) { TR.timer = setTimeout(tick, 5000); }
  };
  tick();
}

function trainSwitch(on, label, onchange) {
  const sw = h("button", { class: "switch", role: "switch", "aria-checked": on ? "true" : "false", "aria-label": `${label}: ${on ? "on" : "off"}` }, h("span", { class: "knob" }));
  sw.addEventListener("click", async () => { sw.disabled = true; try { await onchange(sw.getAttribute("aria-checked") !== "true"); } finally { sw.disabled = false; } });
  return sw;
}

function renderTrainTab() {
  const st = TR.state, s = st.settings, t = st.trainer || {};
  const save = async (patch, msg) => {
    try { TR.state.settings = (await api("PUT", "/api/train/settings", patch)).settings; if (msg) toast(msg, "ok"); renderTrainTab(); } catch (e) { fail(e); }
  };
  const status = !t.up ? h("span", { class: "pill bad" }, `${t.name} not answering`)
    : t.busy ? h("span", { class: "pill warn" }, "training now") : h("span", { class: "pill ok" }, `${t.name} ready`);
  const allowed = h("div", { class: "row nowrap", style: "gap:10px" },
    trainSwitch(s.enabled, "Training allowed", (on) => save({ enabled: on }, on ? "Training allowed." : "Training switched off.")),
    h("div", {}, h("b", {}, s.enabled ? "Training allowed" : "Training is off"),
      h("div", { class: "hint", style: "margin:0" }, s.enabled
        ? `Runs use card ${s.card} at full load for hours. They pause above ${s.max_temp} °C.`
        : "Turn it on once the card's cooling can take hours at full load. Nothing trains while it is off.")));

  // what to learn from
  const src = h("div", { class: "seg", role: "group", "aria-label": "Conversations from" },
    ["overseer", "upload"].map((v) => h("button", { "data-v": v, class: (TR.src || "overseer") === v ? "on" : "", onclick: () => { TR.src = v; TR.data = null; renderTrainTab(); } },
      v === "overseer" ? "From Overseer" : "From a file")));
  const count = h("span", { class: "hint", style: "margin:0", role: "status", "aria-live": "polite" });
  const file = h("input", { type: "file", id: "trFile", accept: ".jsonl,.json,.ndjson,application/x-ndjson", "aria-label": "Conversations file (.jsonl)" });
  file.addEventListener("change", async () => {
    const f = file.files[0];
    if (!f) return;
    TR.data = await f.text(); TR.filename = f.name;
    preview();
  });
  const preview = async () => {
    count.textContent = (TR.src || "overseer") === "overseer" ? "Asking Overseer…" : "Counting…";
    try {
      const r = await api("POST", "/api/train/preview", { source: TR.src || "overseer", data: TR.data, filename: TR.filename }, 620000);
      count.textContent = `${r.conversations} conversation${r.conversations === 1 ? "" : "s"} from ${r.source}${r.bad_lines ? ` (${r.bad_lines} lines skipped: not a conversation)` : ""}.`;
    } catch (e) { count.textContent = e.message; }
  };
  const name = h("input", { type: "text", id: "trName", value: TR.name || `house-${new Date().toISOString().slice(0, 10)}`, spellcheck: "false", "aria-label": "LoRA name" });
  name.addEventListener("input", () => { TR.name = name.value; });
  const base = h("input", { type: "text", value: s.base_repo, spellcheck: "false", "aria-label": "Base model (Hugging Face repo)" });
  const baseHint = h("div", { class: "hint", style: "margin:0" }, (st.suggested.find((b) => b.repo === s.base_repo) || {}).about || "Its Hugging Face weights (safetensors) are downloaded once into models/hf/.");
  base.addEventListener("change", () => save({ base_repo: base.value.trim() }));
  const card = h("input", { type: "number", min: 0, max: 15, value: s.card, style: "width:70px", "aria-label": "Card" });
  card.addEventListener("change", () => save({ card: card.value }));
  const go = btn("Train", async (e) => {
    e.target.disabled = true;
    try {
      const r = await api("POST", "/api/train/start", { name: name.value.trim(), source: TR.src || "overseer", data: TR.data, filename: TR.filename }, 620000);
      TR.job = r.job;
      toast(`Training “${r.job.name}” on card ${r.job.card} from ${r.conversations} conversations${r.freed.length ? `; unloaded ${r.freed.join(", ")}` : ""}.`, "ok");
      if (r.note) toast(r.note);
      loadTrainTab();
    } catch (err) { fail(err); e.target.disabled = false; }
  }, "primary", "play");
  go.disabled = !s.enabled || !t.up || !!t.busy;
  const node = h("select", { "aria-label": "Training node" }, st.nodes.map((n) => h("option", { value: n.name, selected: s.node === n.name }, `${n.name}${n.engine === "unsloth" ? " (Unsloth)" : ""}${!n.up ? " (not answering)" : n.busy ? " (busy)" : ""}`)));
  node.addEventListener("change", () => save({ node: node.value }).then(loadTrainTab));
  const why = !s.enabled ? "Turn on Training allowed first." : !t.up ? (t.error || "The trainer isn't answering.")
    : t.busy ? "That training node is busy with another run." : !st.key_set ? `Set ${t.key_env} in the Argos container to that trainer's TRAIN_KEY.` : "";

  fill($("#trMain"),
    h("div", { class: "grid2" },
      h("div", { class: "card" },
        h("div", { class: "card-head" }, h("h2", {}, "Train a LoRA"), h("span", { class: "spacer" }), status),
        h("div", { class: "stack" },
          allowed,
          h("div", { class: "fields" },
            h("div", { class: "field wide" }, h("span", {}, "Conversations"), h("div", { class: "row", style: "gap:8px" }, src,
              (TR.src || "overseer") === "upload" ? file : btn("Count them", preview, "sm", "search"),
              (TR.src === "upload" && TR.data) ? h("span", { class: "pill ok" }, `using ${TR.filename}`) : null), count),
            h("label", { class: "field" }, h("span", {}, "Name"), name),
            h("label", { class: "field" }, h("span", {}, "Card"), card),
            h("label", { class: "field" }, h("span", {}, "Training node"), node),
            h("label", { class: "field wide" }, h("span", {}, "Base model"), attachCombo(base, () => st.suggested.map((b) => ({ value: b.repo, label: b.label, sub: b.repo }))), baseHint)),
          h("p", { class: "hint" }, (TR.src || "overseer") === "overseer"
            ? `Overseer's training set (${s.overseer_url || "address not set"}${s.overseer_source ? `, only ${s.overseer_source}` : ""}): personal data taken out, one conversation per line. Only the answers marked to learn from are learned; prompts and tool output are context.`
            : "A .jsonl file: one conversation per line, {\"messages\": [...]} in OpenAI's format, like Overseer's sft.jsonl."),
          h("div", { class: "row", style: "gap:10px" }, go, why ? h("span", { class: "hint", style: "margin:0" }, why) : null))),
      h("div", { class: "card", id: "trJob" })),
    trainSettingsCard(s, save),
    trainHistoryCard(st.jobs));
  renderTrainJob();
}

function trainSettingsCard(s, save) {
  const f = {};
  const numIn = (k, label, step, hint) => {
    f[k] = h("input", { type: "number", step, value: s[k], "aria-label": label });
    return h("label", { class: "field" }, h("span", {}, label), f[k], hint ? h("span", { class: "hint", style: "margin:0" }, hint) : null);
  };
  const txtIn = (k, label, hint, ph = "") => {
    f[k] = h("input", { type: "text", value: s[k], placeholder: ph, spellcheck: "false", "aria-label": label });
    return h("label", { class: "field" }, h("span", {}, label), f[k], hint ? h("span", { class: "hint", style: "margin:0" }, hint) : null);
  };
  const freeIn = h("input", { type: "checkbox", checked: s.free_card, "aria-label": "Unload the models on that card first" });
  const dtype = h("select", { "aria-label": "Number format" }, ["fp16", "fp32", "bf16"].map((v) => h("option", { value: v, selected: s.dtype === v }, v)));
  f.nodes = h("textarea", { rows: 3, spellcheck: "false", placeholder: "unsloth http://argos-train-unsloth:8196 ARGOS_TRAIN_KEY", "aria-label": "More training nodes" });
  f.nodes.value = s.nodes || "";
  return h("details", { class: "card" },
    h("summary", {}, h("b", {}, "Settings"), h("span", { class: "hint", style: "margin:0 0 0 8px" }, `rank ${s.rank}, ${s.epochs} passes, context ${s.ctx}, pause above ${s.max_temp} °C`)),
    h("div", { class: "fields", style: "margin-top:10px" },
      numIn("rank", "Rank", 1, "How much the LoRA can change: 16 is plenty for a house style."),
      numIn("epochs", "Passes over the data", 0.5, "2 is a good start. More can make it parrot the data."),
      numIn("lr", "Learning rate", 0.00001),
      numIn("ctx", "Context (tokens)", 256, "Longer conversations are cut. Lower it if the card runs out of memory."),
      numIn("accum", "Conversations per step", 1),
      numIn("max_temp", "Pause above (°C)", 1, "Checked between steps; goes on 10 °C lower. 0 = never."),
      h("label", { class: "field" }, h("span", {}, "Number format"), dtype, h("span", { class: "hint", style: "margin:0" }, "fp16 on the MI50: it has no bf16 hardware.")),
      h("label", { class: "field row nowrap", style: "flex-direction:row;align-items:center;gap:8px" }, freeIn, h("span", {}, "Unload the models on that card first")),
      txtIn("trainer_url", "argos-train address", "", "http://argos-train:8196"),
      txtIn("key_env", "Trainer key (env name)", "The name of an environment variable in Argos, never the key."),
      h("label", { class: "field wide" }, h("span", {}, "More training nodes"), f.nodes, h("span", { class: "hint", style: "margin:0" }, "One per line: name, address, key env name. Add remote if it is on another PC.")),
      txtIn("overseer_url", "Overseer address", "", "http://overseer:8099"),
      txtIn("overseer_token_env", "Overseer token (env name)", "A read token: docker exec overseer /overseer token add argos read"),
      txtIn("overseer_source", "Only this source", "faith, argos, hermes… Blank = everything.", "faith")),
    h("div", { class: "row", style: "margin-top:10px" }, btn("Save settings", () => {
      const patch = { free_card: freeIn.checked, dtype: dtype.value };
      Object.entries(f).forEach(([k, el]) => { patch[k] = el.value; });
      save(patch, "Saved.");
    }, "primary sm")));
}

function lossChart(steps) {
  const pts = steps.filter((p) => typeof p.loss === "number");
  if (pts.length < 2) return h("div", { class: "empty" }, pts.length ? `loss ${pts[0].loss}` : "The loss shows here once training starts.");
  const W = 520, H = 140, P = 26;
  const xs = pts.map((p) => p.step), ys = pts.map((p) => p.loss);
  const x0 = Math.min(...xs), x1 = Math.max(...xs), y0 = Math.min(...ys), y1 = Math.max(...ys);
  const X = (v) => P + (W - 2 * P) * (x1 === x0 ? 0 : (v - x0) / (x1 - x0));
  const Y = (v) => H - P + (y1 === y0 ? 0 : -(H - 2 * P) * (v - y0) / (y1 - y0));
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("class", "train-chart");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", `Loss from ${ys[0]} to ${ys[ys.length - 1]} over ${pts.length} steps`);
  svg.innerHTML = `<line x1="${P}" y1="${H - P}" x2="${W - P}" y2="${H - P}" class="axis"/>` +
    `<text x="${P}" y="${P - 8}" class="lbl">${y1.toFixed(3)}</text><text x="${P}" y="${H - 6}" class="lbl">${y0.toFixed(3)}</text>` +
    `<text x="${W - P}" y="${H - 6}" class="lbl" text-anchor="end">step ${x1}</text>` +
    `<polyline class="line" points="${pts.map((p) => `${X(p.step).toFixed(1)},${Y(p.loss).toFixed(1)}`).join(" ")}"/>`;
  return svg;
}

const TRAIN_STATE = { queued: ["", "waiting"], downloading: ["warn", "downloading the base model"], running: ["warn", "training"],
  done: ["ok", "done"], failed: ["bad", "failed"], stopped: ["", "stopped"] };

function renderTrainJob() {
  const box = $("#trJob");
  if (!box) return;
  const j = TR.job;
  if (!j) return fill(box, h("div", { class: "card-head" }, h("h2", {}, "This run")), h("div", { class: "empty" }, "Nothing trained yet."));
  const [cls, word] = TRAIN_STATE[j.state] || ["", j.state];
  const steps = j.steps || (j.last ? [j.last] : []);
  const last = steps[steps.length - 1] || {};
  const live = ["queued", "downloading", "running"].includes(j.state);
  const info = j.info || {};
  const facts = [
    last.step ? `step ${last.step} of ${last.steps}` : "",
    last.eta && live ? `about ${Math.max(1, Math.round(last.eta / 60))} min left` : "",
    last.temp != null ? `card ${Math.round(last.temp)} °C` : "",
    info.conversations != null ? `${info.conversations} conversations` : "",
    info.val_loss != null ? `held-out loss ${info.val_loss}` : "",
    info.bytes ? size(info.bytes) : "",
  ].filter(Boolean).join(" · ");
  fill(box,
    h("div", { class: "card-head" }, h("h2", {}, j.name), h("span", { class: `pill ${cls}` }, word), h("span", { class: "spacer" }),
      live ? btn("Stop", async (e) => {
        if (!(await confirmBox(`Stop training “${j.name}”? Nothing is saved.`, "Stop"))) return;
        e.target.disabled = true;
        try { await api("POST", `/api/train/jobs/${encodeURIComponent(j.id)}/stop`); toast("Stopping after this step.", "ok"); } catch (err) { fail(err); }
      }, "sm danger", "x") : null),
    h("div", { class: "muted mono-sm" }, `${j.base_repo} · card ${j.card} · started ${ago(j.started)}`),
    h("p", { role: "status", "aria-live": "polite", style: "margin:8px 0" }, j.message || "", info.paused ? h("span", { class: "pill warn", style: "margin-left:6px" }, "paused: card hot") : null),
    lossChart(steps),
    facts ? h("div", { class: "hint" }, facts) : null,
    j.state === "done" ? h("div", { class: "row", style: "gap:8px" },
      h("span", {}, `Saved as models/loras/house/${j.name}.gguf.`),
      btn("Open LoRAs", () => $('.tabs[data-tabs=models] button[data-pane="loras"]').click(), "sm")) : null,
    (j.log || []).length ? h("details", {}, h("summary", {}, "Log"), h("pre", { class: "log", style: "max-height:220px;overflow:auto" }, j.log.join("\n"))) : null);
}

function trainHistoryCard(jobs) {
  if (!jobs.length) return null;
  return h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Runs")),
    h("div", { class: "table-wrap" }, h("table", {},
      h("thead", {}, h("tr", {}, ["LoRA", "Base model", "Card", "State", "Loss", "Started"].map((c) => h("th", {}, c)))),
      h("tbody", {}, jobs.map((j) => {
        const [cls, word] = TRAIN_STATE[j.state] || ["", j.state];
        return h("tr", { style: "cursor:pointer", onclick: async () => {
          TR.job = j; renderTrainJob();
          if (["queued", "downloading", "running"].includes(j.state)) return watchTrainJob(j.id);
          try { TR.job = (await api("GET", `/api/train/jobs/${encodeURIComponent(j.id)}`)).job; renderTrainJob(); } catch (e) { /* the record is enough */ }
        } },
          h("td", {}, j.name, h("div", { class: "muted mono-sm" }, j.source || "")), h("td", { class: "mono-sm" }, j.base_repo), h("td", {}, j.card),
          h("td", {}, h("span", { class: `pill ${cls}`, title: j.message || "" }, word)),
          h("td", { class: "num" }, (j.info && j.info.val_loss != null) ? `${j.info.val_loss} held out` : (j.last && j.last.loss != null ? j.last.loss : "—")),
          h("td", { class: "num muted" }, ago(j.started)));
      })))));
}
