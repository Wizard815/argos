// The Images page's API: ComfyUI workflows served by argos-comfy and the
// gallery Argos keeps of what they made (internal/server/images.go).

export type WorkflowKind = "image" | "mesh";

export interface ImageWorkflow {
  id: string;
  argos_model: string;
  kind: WorkflowKind;
  /** the plain name ("Pixel art"); falls back to the id on the server */
  label?: string;
  description?: string;
  defaults: Record<string, string | number | boolean>;
  vars: string[];
  choices?: Record<string, string[]>;
  needs_image: boolean;
  uses_prompt: boolean;
}

export interface GalleryEntry {
  id: string;
  created: string;
  kind: WorkflowKind;
  model: string;
  title?: string;
  prompt: string;
  negative?: string;
  seed: number;
  size?: string;
  vars?: Record<string, string | number | boolean>;
  source?: string;
  batch: string;
  file: string;
  mime: string;
  preview?: string;
  stars: number;
  note?: string;
  pruned?: boolean;
  duration_ms?: number;
}

export interface GenerateRequest {
  model: string;
  prompt: string;
  negative_prompt?: string;
  n?: number;
  size?: string;
  seed?: number;
  vars?: Record<string, string | number | boolean>;
  source?: string;
  image?: string;
}

export interface GalleryFilter {
  kind?: WorkflowKind | "";
  model?: string;
  min_stars?: number;
  limit?: number;
  before?: string;
}

async function asJSON<T>(response: Response): Promise<T> {
  const text = await response.text();
  let body: unknown = null;
  try {
    body = text ? JSON.parse(text) : null;
  } catch {
    // not JSON: fall through to the plain text
  }
  if (!response.ok) {
    const msg = (body as { error?: string } | null)?.error;
    throw new Error(msg || text || `Argos answered ${response.status}`);
  }
  return body as T;
}

export async function fetchWorkflows(): Promise<{ workflows: ImageWorkflow[]; problems: string[] | null; gallery_dir: string }> {
  return asJSON(await fetch("/api/images/workflows"));
}

export async function generate(req: GenerateRequest, signal?: AbortSignal): Promise<{ batch: string; entries: GalleryEntry[]; warning?: string; took_ms: number }> {
  return asJSON(
    await fetch("/api/images/generate", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(req),
      signal,
    })
  );
}

export async function fetchGallery(f: GalleryFilter): Promise<{ entries: GalleryEntry[]; total: number; warning?: string }> {
  const q = new URLSearchParams();
  if (f.kind) q.set("kind", f.kind);
  if (f.model) q.set("model", f.model);
  if (f.min_stars) q.set("min_stars", String(f.min_stars));
  if (f.limit) q.set("limit", String(f.limit));
  if (f.before) q.set("before", f.before);
  return asJSON(await fetch(`/api/images?${q}`));
}

export async function rateEntry(id: string, change: { stars?: number; note?: string; title?: string }): Promise<GalleryEntry> {
  return asJSON(
    await fetch(`/api/images/${encodeURIComponent(id)}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(change),
    })
  );
}

export async function deleteEntry(id: string): Promise<void> {
  await asJSON(await fetch(`/api/images/${encodeURIComponent(id)}`, { method: "DELETE" }));
}

export function fileURL(e: GalleryEntry, download = false): string {
  return `/api/images/${encodeURIComponent(e.id)}/file${download ? "?download=1" : ""}`;
}

/** The picture to show for an entry: itself, or the picture a mesh was made from. */
export function thumbURL(e: GalleryEntry): string | null {
  if (e.kind === "image") return fileURL(e);
  if (e.preview) return `/api/images/${encodeURIComponent(e.id)}/preview`;
  return null;
}

/** The name on a card: its title, else the workflow. */
export function entryName(e: GalleryEntry): string {
  return e.title || (e.kind === "mesh" ? "3D model" : "Picture");
}

/** "checkpoint" -> "Checkpoint", "mesh_steps" -> "Mesh steps". */
export function varLabel(name: string): string {
  const s = name.replaceAll("_", " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** Settings the form shows under "More settings": everything with a default
 *  except what has its own field. */
export function extraVars(w: ImageWorkflow): string[] {
  const own = new Set(["prompt", "negative", "seed", "width", "height", "image"]);
  return Object.keys(w.defaults)
    .filter((k) => !own.has(k))
    .sort();
}

/** Only the values that differ from the workflow's defaults, so a saved
 *  entry shows what was changed and a new default reaches old settings. */
export function changedVars(
  w: ImageWorkflow,
  values: Record<string, string | number | boolean>
): Record<string, string | number | boolean> {
  const out: Record<string, string | number | boolean> = {};
  for (const k of extraVars(w)) {
    const v = values[k];
    if (v === undefined || v === "" || v === w.defaults[k]) continue;
    // a number field gives back text: keep the default's type
    if (typeof w.defaults[k] === "number") {
      const n = Number(v);
      if (Number.isFinite(n) && n !== w.defaults[k]) out[k] = n;
    } else {
      out[k] = v;
    }
  }
  return out;
}

/** Whether the workflow draws a picture first (so size matters). */
export function usesSize(w: ImageWorkflow): boolean {
  return w.vars.includes("width") || w.vars.includes("height");
}

export function readFileAsDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result));
    r.onerror = () => reject(r.error ?? new Error("could not read the file"));
    r.readAsDataURL(file);
  });
}

/** The plain name of a workflow id, for menus and cards. */
export function workflowLabel(workflows: ImageWorkflow[], id: string): string {
  if (id === UPLOAD_MODEL) return "Your picture";
  return workflows.find((w) => w.id === id)?.label || id;
}

/** Gallery entries of the person's own pictures (inputs) use this model. */
export const UPLOAD_MODEL = "upload";

export async function uploadInput(image: string, title?: string): Promise<GalleryEntry> {
  return asJSON(
    await fetch("/api/images/upload", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ image, title }),
    })
  );
}

export async function bulk(ids: string[], action: "rate" | "delete", stars = 0): Promise<{ done: number; failed: string[] | null }> {
  return asJSON(
    await fetch("/api/images/bulk", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ids, action, stars }),
    })
  );
}

export function zipURL(ids: string[]): string {
  return `/api/images/zip?ids=${ids.map(encodeURIComponent).join(",")}`;
}

export interface CleanupSettings {
  cleanup_stars: number;
  cleanup_days: number;
}

export async function fetchCleanup(): Promise<{ settings: CleanupSettings; would_prune: number }> {
  return asJSON(await fetch("/api/images/settings"));
}

export async function saveCleanup(st: CleanupSettings): Promise<{ settings: CleanupSettings; would_prune: number }> {
  return asJSON(
    await fetch("/api/images/settings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(st),
    })
  );
}

export async function cleanupNow(): Promise<{ pruned: number }> {
  return asJSON(
    await fetch("/api/images/cleanup", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    })
  );
}

/** Ask a chat model on Argos to fold a note into the prompt. */
export async function refinePrompt(req: {
  model: string;
  prompt: string;
  negative_prompt?: string;
  note: string;
}): Promise<{ prompt: string; negative_prompt: string }> {
  return asJSON(
    await fetch("/api/images/refine", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(req),
    })
  );
}

export interface PromptPreset {
  name: string;
  text: string;
}

/** Built-in prompt add-ons; the person can save their own next to them. */
export const BUILTIN_PRESETS: PromptPreset[] = [
  { name: "One figure, white background", text: "one character, full body, standing, centered, plain white background" },
  { name: "Tabletop mini", text: "tabletop miniature figure, heroic pose, full body, painted, on a round base" },
  { name: "Pixel sprite", text: "pixel art sprite, 16-bit, game asset, simple shading" },
  { name: "Character sheet", text: "character turnaround sheet, front view and side view, full body, plain background" },
  { name: "Portrait", text: "head and shoulders portrait, detailed face, soft light" },
  { name: "Item / prop", text: "single object, game item icon, centered, plain background" },
];

/** Adds a preset's text to a prompt once, joined with a comma. */
export function addPreset(prompt: string, text: string): string {
  const p = prompt.trim().replace(/,\s*$/, "");
  if (p.toLowerCase().includes(text.toLowerCase())) return p;
  return p ? `${p}, ${text}` : text;
}
