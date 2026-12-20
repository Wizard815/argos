/* Argos themes. Loaded in <head> so the saved theme is on before first paint.
   A theme is five colours (the same shape as Odysseus, so custom themes still load):
     bg     the page behind everything
     panel  cards, sidebar and menus (a step lighter than bg on dark themes, a step whiter on light ones)
     border card edges
     fg     body text: keep it near white or near black, never the theme colour
     red    the accent (buttons, the active page, links, focus); the name is kept for old saved themes
   Everything else (muted text, inputs, the button text colour, status colours) is worked out here. */
(function () {
  const THEMES = {
    // dark
    dark:      { label: "Argos",     bg: "#15171c", panel: "#1d2027", border: "#2d323c", fg: "#d8dbe2", red: "#ff7a66" },
    midnight:  { label: "Midnight",  bg: "#0d1117", panel: "#161b22", border: "#2a313b", fg: "#d6dde5", red: "#58a6ff" },
    gpt:       { label: "Graphite",  bg: "#161618", panel: "#1f1f22", border: "#323236", fg: "#e4e4e7", red: "#d4d4d8" },
    claude:    { label: "Clay",      bg: "#1e1d1b", panel: "#292825", border: "#3d3b37", fg: "#ebe8e1", red: "#e08a63" },
    forest:    { label: "Forest",    bg: "#111814", panel: "#18221b", border: "#2a3a2f", fg: "#d5e3d8", red: "#6fd08f" },
    ocean:     { label: "Ocean",     bg: "#0b1520", panel: "#112030", border: "#1f3850", fg: "#d3e2ef", red: "#4cc2ff" },
    ume:       { label: "Plum",      bg: "#19121e", panel: "#231a2a", border: "#3b2b46", fg: "#ebdff0", red: "#e78fd2" },
    copper:    { label: "Copper",    bg: "#16110d", panel: "#201913", border: "#3a2c20", fg: "#eee1d2", red: "#e8935a" },
    organs:    { label: "Ember",     bg: "#130b0d", panel: "#1d1114", border: "#3a1d22", fg: "#efe2da", red: "#f2555a" },
    cyberpunk: { label: "Neon",      bg: "#0b0a12", panel: "#14121e", border: "#2e2650", fg: "#e2e0f4", red: "#2ee6ff" },
    retrowave: { label: "Retrowave", bg: "#16122a", panel: "#201a3a", border: "#3d3166", fg: "#efe3f6", red: "#ff5c8f" },
    terminal:  { label: "Terminal",  bg: "#050805", panel: "#0b120c", border: "#1c3a1f", fg: "#bff3c2", red: "#39ff6a" },
    // light
    light:     { label: "Linen",     bg: "#f3f0ea", panel: "#fcfbf8", border: "#dcd5c9", fg: "#2d2924", red: "#b04e26" },
    paper:     { label: "Paper",     bg: "#f4f5f7", panel: "#ffffff", border: "#dadde3", fg: "#1f2328", red: "#2563d9" },
    lavender:  { label: "Lavender",  bg: "#f1eef8", panel: "#fbfaff", border: "#dad2ea", fg: "#2b2540", red: "#6d45c7" },
    cute:      { label: "Blossom",   bg: "#fcf0f4", panel: "#fffafc", border: "#efcfdc", fg: "#46202f", red: "#cc2f68" },
  };
  const FONTS = {
    mono: "'Fira Code', ui-monospace, 'Cascadia Code', 'JetBrains Mono', Menlo, Consolas, monospace",
    sans: "system-ui, -apple-system, 'Segoe UI', sans-serif",
    serif: "Georgia, 'Times New Roman', serif",
  };
  const KEYS = ["bg", "fg", "panel", "border", "red"];
  const LS = { theme: "argos.theme", custom: "argos.themes", font: "argos.font" };
  const MAX_CUSTOM = 8;

  const read = (k, d) => { try { const v = localStorage.getItem(k); return v == null ? d : JSON.parse(v); } catch (e) { return d; } };
  const write = (k, v) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch (e) { /* private mode */ } };

  function luminance(hex) {
    const m = /^#?([0-9a-f]{6})$/i.exec(hex || "");
    if (!m) return 0;
    const c = [0, 2, 4].map((i) => parseInt(m[1].slice(i, i + 2), 16) / 255)
      .map((v) => (v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4)));
    return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
  }
  const contrast = (a, b) => { const x = luminance(a), y = luminance(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };

  function all() { return Object.assign({}, THEMES, read(LS.custom, {})); }
  function current() { const n = read(LS.theme, "dark"); return all()[n] ? n : "dark"; }
  const isLight = (set) => luminance(set.bg) > 0.4;
  const label = (n) => (THEMES[n] && THEMES[n].label) || n;

  function apply(name, colors) {
    const set = colors || all()[name] || THEMES.dark;
    const root = document.documentElement, st = root.style;
    const light = isLight(set);
    const mix = (a, p, b) => "color-mix(in srgb, " + a + " " + p + "%, " + b + ")";
    // white or near-black text on the accent, whichever reads better
    const onAccent = contrast(set.red, "#ffffff") >= contrast(set.red, "#111111") ? "#ffffff" : "#111111";
    root.classList.toggle("light", light);
    const vars = {
      "--bg": set.bg, "--fg": set.fg, "--panel": set.panel, "--border": set.border, "--red": set.red,
      "--accent": set.red, "--on-accent": onAccent,
      "--muted": mix(set.fg, 60, set.bg),
      "--subheader": mix(set.fg, 74, set.bg),
      "--strong": mix(set.fg, 55, light ? "#000" : "#fff"),
      "--side": light ? mix(set.bg, 55, set.panel) : mix(set.bg, 70, "#000"),
      "--input-bg": light ? mix(set.panel, 50, "#fff") : mix(set.bg, 80, "#000"),
      "--hl-bg": light ? mix(set.bg, 50, set.panel) : mix(set.bg, 80, "#000"),
      "--hl-comment": mix(set.fg, 60, set.bg),
      "--line": mix(set.fg, light ? 12 : 9, "transparent"),
      "--hover": mix(set.fg, light ? 6 : 5, "transparent"),
      "--accent-soft": mix(set.red, light ? 12 : 16, "transparent"),
    };
    for (const k in vars) st.setProperty(k, vars[k]);
    return name;
  }

  function applyFont(name) {
    document.documentElement.style.setProperty("--font", FONTS[name] || FONTS.mono);
  }

  function choose(name) { write(LS.theme, name); return apply(name); }

  function save(name, colors) {
    const custom = read(LS.custom, {});
    if (!custom[name] && Object.keys(custom).length >= MAX_CUSTOM) return "limit";
    if (THEMES[name]) return "builtin";
    custom[name] = KEYS.reduce((o, k) => { o[k] = colors[k]; return o; }, {});
    write(LS.custom, custom);
    choose(name);
    return "ok";
  }

  function remove(name) {
    const custom = read(LS.custom, {});
    delete custom[name];
    write(LS.custom, custom);
    if (current() === name) choose("dark");
  }

  function setFont(name) { write(LS.font, name); applyFont(name); }

  window.ArgosTheme = { THEMES, FONTS, KEYS, MAX_CUSTOM, all, current, choose, save, remove, apply, setFont, label, isLight, contrast,
    font: () => read(LS.font, "mono"), isCustom: (n) => !THEMES[n] };
  apply(current());
  applyFont(read(LS.font, "mono"));
})();
