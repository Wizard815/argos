// The Images page's API: ComfyUI workflows served by argos-comfy and the
// gallery Argos keeps of what they made (internal/server/images.go).

export type WorkflowKind = "image" | "mesh";

export interface ImageWorkflow {
  id: string;
  argos_model: string;
  kind: WorkflowKind;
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

export async function rateEntry(id: string, change: { stars?: number; note?: string }): Promise<GalleryEntry> {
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
