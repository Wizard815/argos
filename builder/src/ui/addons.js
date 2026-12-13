"use strict";
/* Argos UI: Settings -> Add-ons. Apps that go along with Argos (drawtoasset, benchboard, Workshop...), shown in
   the sidebar as links with a health dot. Argos asks each one's health path from the server side (so a Docker
   name such as http://drawtoasset:8160 works); the link opens the address your browser can reach.
   Loaded after app.js and uses its helpers (h, fill, api, toast, modal, btn). */

Object.assign(ICONS, {
  puzzle: '<path d="M15.39 4.39a1 1 0 0 0 1.68-.47 2.5 2.5 0 1 1 3.01 3.01 1 1 0 0 0-.47 1.68l1.68 1.68a2.41 2.41 0 0 1 0 3.42l-1.61 1.61a1 1 0 0 1-1.68-.47 2.5 2.5 0 1 0-3.01 3.01 1 1 0 0 1 .47 1.68l-1.61 1.61a2.41 2.41 0 0 1-3.42 0l-1.68-1.68a1 1 0 0 0-1.68.47 2.5 2.5 0 1 1-3.01-3.01 1 1 0 0 0 .47-1.68l-1.68-1.68a2.41 2.41 0 0 1 0-3.42l1.61-1.61a1 1 0 0 1 1.68.47 2.5 2.5 0 1 0 3.01-3.01 1 1 0 0 1-.47-1.68l1.61-1.61a2.41 2.41 0 0 1 3.42 0z"/>',
  "external-link": '<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
});

const ADD = { list: [], suggested: [], timer: null };

function addonDot(hs) {
  const st = (hs && hs.state) || "";
  const cls = st === "up" ? "dot on" : st === "down" ? "dot bad" : "dot";
  const word = st === "up" ? "up" : st === "down" ? "down" : st === "off" ? "off" : "not checked";
  return h("span", { class: "addon-state", title: (hs && hs.why) || word }, h("span", { class: cls, "aria-hidden": "true" }), h("span", { class: "sr-only" }, word));
}

function renderAddonNav() {
  const nav = $("#navAddons");
  if (!nav) return;
  const shown = ADD.list.filter((a) => a.enabled);
  nav.hidden = !shown.length;
  fill(nav, h("div", { class: "nav-sep" }), shown.map((a) =>
    h("a", { class: "nav-item", href: a.open, target: "_blank", rel: "noopener noreferrer", title: `${a.about || a.name} (opens ${a.open})` },
      icon("puzzle"), a.name, h("span", { class: "meta" }, addonDot(a.health_state)))));
}

async function refreshAddons(fresh = false) {
  try {
    const d = await api("GET", "/api/addons" + (fresh ? "?fresh=1" : ""));
    ADD.list = d.addons || [];
    ADD.suggested = d.suggested || [];
  } catch (e) {
    return false;  // logged out, or an older Argos: no add-ons shown
  }
  renderAddonNav();
  return true;
}

async function loadAddons(fresh = false) {
  const box = $("#sAddons");
  if (!box) return;
  if (!(await refreshAddons(fresh))) { fill(box, h("p", { class: "hint" }, "Log in to see the add-ons.")); return; }
  const head = h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Add-ons"), h("span", { class: "spacer" }),
      btn("Check now", () => loadAddons(true), "sm ghost", "refresh"), btn("Add an add-on", () => editAddon(null), "sm primary", "plus")),
    h("p", { class: "hint" }, "Apps that go along with Argos. Each one gets a link in the sidebar with a dot: green when its health path answers, red when it doesn't. Argos only asks the health path; it sends them nothing else. They borrow the Assistant's models as assistant, assistant-big and assistant-embed on /v1."));
  const cards = ADD.list.map((a) => {
    const hs = a.health_state || {};
    const drop = async () => {
      if (!(await confirmBox(`Take ${a.name} out of the sidebar? The app itself keeps running.`, "Take out"))) return;
      try { await api("DELETE", `/api/addons/${encodeURIComponent(a.name)}`); loadAddons(); } catch (e) { fail(e); }
    };
    const said = hs.state === "up" ? `up, ${hs.status} in ${hs.ms} ms` : hs.state === "down" ? `down: ${hs.why || "no answer"}` : hs.state === "off" ? "turned off" : "not checked yet";
    return h("div", { class: "card" }, h("div", { class: "card-head" }, addonDot(hs), h("h2", {}, a.name),
        h("span", { class: "chip mono-sm" }, a.url + a.health), h("span", { class: "spacer" }),
        h("a", { class: "btn sm", href: a.open, target: "_blank", rel: "noopener noreferrer" }, icon("external-link"), "Open"),
        btn("Edit", () => editAddon(a), "sm ghost", "pencil"), btn("Take out", drop, "sm ghost danger")),
      h("div", { class: "muted mono-sm" }, [a.about, said, a.link ? `browser opens ${a.link}` : ""].filter(Boolean).join(" · ")));
  });
  const sugg = ADD.suggested.length ? h("div", { class: "card" }, h("div", { class: "card-head" }, h("h2", {}, "Add one of yours")),
    h("p", { class: "hint" }, "The addresses are the container names on the same Docker network as Argos. Change them if yours differ."),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, ADD.suggested.map((s) => btn(s.name, () => editAddon({ ...s, enabled: true, link: "" }, true), "sm", "plus")))) : null;
  fill(box, head, cards.length ? cards : h("p", { class: "hint" }, "No add-ons yet."), sugg);
}

function editAddon(a, isNew = false) {
  const v = a || { enabled: true, health: "/" };
  const inp = (val, ph) => h("input", { type: "text", value: val ?? "", placeholder: ph, spellcheck: "false" });
  const name = inp(v.name, "drawtoasset"), url = inp(v.url, "http://drawtoasset:8160"), link = inp(v.link, "http://<server-ip>:8160");
  const health = inp(v.health || "/", "/api/me"), about = inp(v.about, "What it is, in a few words");
  const on = h("input", { type: "checkbox", checked: v.enabled !== false });
  const field = (label, el, hint) => h("label", { class: "field wide" }, h("span", {}, label), el, hint ? h("small", { class: "hint" }, hint) : null);
  const old = a && !isNew ? a.name : "";
  modal(old ? `Add-on ${old}` : "Add an add-on", h("div", { class: "fields" },
    field("Name", name, "Shown in the sidebar."),
    field("Address Argos uses", url, "How the Argos container reaches it, for the health check. A Docker name works here."),
    field("Address your browser opens", link, "Leave blank when it's the same as above. Use this when the name above only works inside Docker."),
    field("Health path", health, "Asked with GET. Any answer but 404 or 5xx counts as up, so a login page (401) is fine."),
    field("About", about),
    h("label", { class: "check wide" }, on, "Show it")),
  [{ label: "Cancel", run: (c) => c() }, { label: "Save", cls: "primary", run: async (close) => {
    try {
      await api("POST", "/api/addons", { replace: old, name: name.value, url: url.value, link: link.value, health: health.value, about: about.value, enabled: on.checked });
      close(); toast("Saved.", "ok"); loadAddons(true);
    } catch (e) { fail(e); }
  } }]);
}

// The sidebar dots: on load, then every minute while the page is open.
(function startAddons() {
  const go = () => { refreshAddons(); clearInterval(ADD.timer); ADD.timer = setInterval(() => { if (!document.hidden) refreshAddons(); }, 60000); };
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", go); else go();
})();
