<script lang="ts">
  import { onMount } from "svelte";
  import {
    addPreset,
    BUILTIN_PRESETS,
    bulk,
    cleanupNow,
    fetchCleanup,
    refinePrompt,
    saveCleanup,
    uploadInput,
    UPLOAD_MODEL,
    workflowLabel,
    zipURL,
    type CleanupSettings,
    type PromptPreset,
    changedVars,
    deleteEntry,
    entryName,
    extraVars,
    fetchGallery,
    fetchWorkflows,
    fileURL,
    generate,
    rateEntry,
    readFileAsDataURL,
    thumbURL,
    usesSize,
    varLabel,
    type GalleryEntry,
    type ImageWorkflow,
    type WorkflowKind,
  } from "../lib/imagesApi";
  import { persistentStore } from "../stores/persistent";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Textarea } from "$lib/components/ui/textarea/index.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import Stars from "../components/images/Stars.svelte";
  import MeshViewer from "../components/images/MeshViewer.svelte";
  import ModelSelector from "../components/playground/ModelSelector.svelte";
  import { Bot, Box, Check, ChevronLeft, ChevronRight, Download, ImagePlus, ImageUp, Plus, Repeat, Sparkles, Trash2, Wand2, X } from "@lucide/svelte";

  type Vals = Record<string, string | number | boolean>;

  let workflows = $state<ImageWorkflow[]>([]);
  let problems = $state<string[]>([]);
  let loadError = $state("");
  let loaded = $state(false);

  const workflowStore = persistentStore<string>("images-workflow", "img-pixel");
  const promptStore = persistentStore<string>("images-prompt", "");
  const negativeStore = persistentStore<string>("images-negative", "");
  const sizeStore = persistentStore<string>("images-size", "1024x1024");
  const countStore = persistentStore<number>("images-count", 4);
  const varsStore = persistentStore<Record<string, Vals>>("images-vars", {});

  let seedText = $state("");
  let showMore = $state(false);
  // the input tray: the person's pictures (kept in the gallery as uploads, or
  // picked from it), remembered until a Make uses them
  type TrayItem = { source: string; thumb: string; name: string };
  const trayStore = persistentStore<TrayItem[]>("images-inputs", []);
  let uploading = $state(false);

  const presetStore = persistentStore<PromptPreset[]>("images-presets", []);
  const assistantStore = persistentStore<string>("images-assistant-model", "");
  let askText = $state("");
  let asking = $state(false);
  let assistError = $state("");

  let selecting = $state(false);
  let selected = $state<Set<string>>(new Set());
  let confirmBulkDelete = $state(false);
  let bulkStatus = $state("");

  let showCleanup = $state(false);
  let cleanup = $state<CleanupSettings>({ cleanup_stars: 0, cleanup_days: 7 });
  let wouldPrune = $state(0);
  let cleanupStatus = $state("");

  let running = $state(false);
  let runError = $state("");
  let runWarning = $state("");
  let started = $state(0);
  let now = $state(Date.now());
  let controller: AbortController | null = null;
  let lastRun = $state<GalleryEntry[]>([]);

  let gallery = $state<GalleryEntry[]>([]);
  let galleryTotal = $state(0);
  let galleryWarning = $state("");
  let filterKind = $state<WorkflowKind | "">("");
  let filterStars = $state(0);
  let filterModel = $state("");

  let viewing = $state<GalleryEntry | null>(null);
  let viewList = $state<GalleryEntry[]>([]);
  let noteDraft = $state("");
  let titleDraft = $state("");

  let wf = $derived(workflows.find((w) => w.id === $workflowStore) ?? workflows[0]);
  let vals = $derived<Vals>(wf ? { ...wf.defaults, ...($varsStore[wf.id] ?? {}) } : {});
  let pictureWorkflows = $derived(workflows.filter((w) => w.kind === "image"));
  let meshWorkflows = $derived(workflows.filter((w) => w.kind === "mesh"));
  let photoWorkflows = $derived(workflows.filter((w) => w.needs_image));
  let elapsed = $derived(running ? Math.round((now - started) / 1000) : 0);

  const sizes = [
    ["512x512", "512 square"],
    ["768x768", "768 square"],
    ["1024x1024", "1024 square"],
    ["832x1216", "832 x 1216 portrait"],
    ["1216x832", "1216 x 832 landscape"],
    ["896x1152", "896 x 1152 portrait"],
    ["1152x896", "1152 x 896 landscape"],
  ];

  onMount(() => {
    load();
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });

  async function load() {
    try {
      const r = await fetchWorkflows();
      workflows = r.workflows;
      problems = r.problems ?? [];
      if (!workflows.find((w) => w.id === $workflowStore) && workflows.length) workflowStore.set(workflows[0].id);
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    } finally {
      loaded = true;
    }
    await refreshGallery();
    try {
      const c = await fetchCleanup();
      cleanup = { cleanup_stars: c.settings.cleanup_stars, cleanup_days: c.settings.cleanup_days || 7 };
      wouldPrune = c.would_prune;
    } catch {
      // no gallery folder: the gallery warning says so
    }
  }

  const label = (id: string) => workflowLabel(workflows, id);

  async function refreshGallery(more = false) {
    try {
      const r = await fetchGallery({
        kind: filterKind,
        model: filterModel,
        min_stars: filterStars,
        limit: 60,
        before: more && gallery.length ? gallery[gallery.length - 1].id : undefined,
      });
      gallery = more ? [...gallery, ...r.entries] : r.entries;
      galleryTotal = more ? galleryTotal : r.total;
      galleryWarning = r.warning ?? "";
    } catch (err) {
      galleryWarning = err instanceof Error ? err.message : String(err);
    }
  }

  function setVar(k: string, v: string | number | boolean) {
    if (!wf) return;
    varsStore.update((all) => ({ ...all, [wf.id]: { ...(all[wf.id] ?? {}), [k]: v } }));
  }

  function resetVars() {
    if (!wf) return;
    varsStore.update((all) => {
      const next = { ...all };
      delete next[wf.id];
      return next;
    });
  }

  async function run(opts: { seed?: number; n?: number; source?: string } = {}) {
    if (!wf || running) return;
    if (wf.uses_prompt && !$promptStore.trim()) {
      runError = "Write what you want first.";
      return;
    }
    const fromTray = opts.source === undefined && wf.needs_image;
    const sources = opts.source !== undefined ? [opts.source] : wf.needs_image ? $trayStore.map((t) => t.source) : [undefined];
    if (wf.needs_image && sources.length === 0) {
      runError = "This one needs a picture: add one under Your pictures, or open a picture below and press Add to my pictures.";
      return;
    }
    const seed = opts.seed ?? (seedText.trim() === "" ? undefined : Number(seedText));
    if (seed !== undefined && !Number.isInteger(seed)) {
      runError = "The seed must be a whole number, or empty for a random one.";
      return;
    }
    running = true;
    runError = "";
    runWarning = "";
    started = Date.now();
    controller = new AbortController();
    lastRun = [];
    try {
      for (const source of sources) {
        const r = await generate(
          {
            model: wf.id,
            prompt: $promptStore.trim(),
            negative_prompt: $negativeStore.trim() || undefined,
            n: opts.n ?? $countStore,
            size: usesSize(wf) ? $sizeStore : undefined,
            seed,
            vars: changedVars(wf, vals),
            source,
          },
          controller.signal
        );
        lastRun = [...lastRun, ...r.entries];
        runWarning = r.warning ?? "";
        if (fromTray) trayStore.update((t) => t.filter((x) => x.source !== source));
        await refreshGallery();
      }
    } catch (err) {
      if (!(err instanceof DOMException && err.name === "AbortError")) {
        runError = err instanceof Error ? err.message : String(err);
      }
    } finally {
      running = false;
      controller = null;
    }
  }

  function cancel() {
    controller?.abort();
  }

  async function onUpload(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const files = [...(el.files ?? [])];
    el.value = "";
    uploading = true;
    runError = "";
    try {
      for (const file of files) {
        if (file.size > 30 * 1024 * 1024) {
          runError = `${file.name} is over 30 MB. Use a smaller picture.`;
          continue;
        }
        const entry = await uploadInput(await readFileAsDataURL(file), file.name);
        addToTray(entry);
      }
    } catch (err) {
      runError = err instanceof Error ? err.message : String(err);
    } finally {
      uploading = false;
    }
  }

  function addToTray(e: GalleryEntry) {
    const thumb = thumbURL(e);
    if (e.kind !== "image" || !thumb) return;
    trayStore.update((t) => (t.some((x) => x.source === e.id) ? t : [...t, { source: e.id, thumb, name: entryName(e) }]));
  }

  function useAsInput(e: GalleryEntry) {
    addToTray(e);
    const photo = photoWorkflows.find((w) => w.kind === "image");
    if (!wf?.needs_image && photo) workflowStore.set(photo.id);
    viewing = null;
  }

  function savePreset() {
    const text = $promptStore.trim();
    if (!text) return;
    const name = text.length > 32 ? text.slice(0, 30).trimEnd() + "..." : text;
    presetStore.update((p) => (p.some((x) => x.text === text) ? p : [...p, { name, text }]));
  }

  async function askAssistant(note: string): Promise<boolean> {
    assistError = "";
    if (!$assistantStore) {
      assistError = "Pick a chat model for the assistant first (under the prompt).";
      return false;
    }
    if (!note.trim()) {
      assistError = "Write what should change first.";
      return false;
    }
    asking = true;
    try {
      const r = await refinePrompt({ model: $assistantStore, prompt: $promptStore, negative_prompt: $negativeStore, note });
      promptStore.set(r.prompt);
      if (r.negative_prompt) negativeStore.set(r.negative_prompt);
      return true;
    } catch (err) {
      assistError = err instanceof Error ? err.message : String(err);
      return false;
    } finally {
      asking = false;
    }
  }

  async function useNote(e: GalleryEntry) {
    await saveNote();
    loadSettings(e);
    seedText = "";
    if (await askAssistant(noteDraft)) {
      viewing = null;
      await run({ source: e.source });
    }
  }

  function toggleSelect(id: string) {
    const next = new Set(selected);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    selected = next;
    confirmBulkDelete = false;
  }

  async function bulkRate(stars: number) {
    const ids = [...selected];
    const r = await bulk(ids, "rate", stars);
    bulkStatus = `Rated ${r.done} ${stars ? `${stars} stars` : "no stars"}.`;
    await refreshGallery();
  }

  async function bulkDelete() {
    if (!confirmBulkDelete) {
      confirmBulkDelete = true;
      return;
    }
    confirmBulkDelete = false;
    const ids = [...selected];
    const r = await bulk(ids, "delete");
    bulkStatus = `Deleted ${r.done}.`;
    selected = new Set();
    lastRun = lastRun.filter((x) => !ids.includes(x.id));
    await refreshGallery();
  }

  function bulkToTray() {
    for (const e of gallery) if (selected.has(e.id)) addToTray(e);
    bulkStatus = "Added to Your pictures.";
  }

  async function saveCleanupSettings() {
    try {
      const r = await saveCleanup(cleanup);
      wouldPrune = r.would_prune;
      cleanupStatus = cleanup.cleanup_stars ? `Saved. ${r.would_prune} would go now.` : "Saved. Clean-up is off.";
    } catch (err) {
      cleanupStatus = err instanceof Error ? err.message : String(err);
    }
  }

  async function runCleanup() {
    try {
      const r = await cleanupNow();
      cleanupStatus = `Cleaned up ${r.pruned}.`;
      wouldPrune = 0;
      await refreshGallery();
    } catch (err) {
      cleanupStatus = err instanceof Error ? err.message : String(err);
    }
  }

  function loadSettings(e: GalleryEntry) {
    workflowStore.set(e.model);
    promptStore.set(e.prompt);
    negativeStore.set(e.negative ?? "");
    if (e.size) sizeStore.set(e.size);
    varsStore.update((all) => ({ ...all, [e.model]: { ...(e.vars ?? {}) } }));
    seedText = String(e.seed);
  }

  async function remake(e: GalleryEntry) {
    loadSettings(e);
    viewing = null;
    await run({ seed: e.seed, n: 1, source: e.source });
  }

  async function moreLikeThis(e: GalleryEntry) {
    loadSettings(e);
    seedText = "";
    viewing = null;
    await run({ source: e.source });
  }

  async function sendTo3D(e: GalleryEntry, meshId: string) {
    workflowStore.set(meshId);
    viewing = null;
    await run({ source: e.id, n: 1 });
  }

  async function rate(e: GalleryEntry, stars: number) {
    try {
      showUpdated(await rateEntry(e.id, { stars }));
    } catch (err) {
      runError = err instanceof Error ? err.message : String(err);
    }
  }

  async function saveNote() {
    if (!viewing || noteDraft === (viewing.note ?? "")) return;
    try {
      showUpdated(await rateEntry(viewing.id, { note: noteDraft }));
    } catch (err) {
      runError = err instanceof Error ? err.message : String(err);
    }
  }

  // Puts a saved entry in every list. The viewer may be on another picture by
  // now: pressing Next takes the focus out of the field, which saves it.
  function showUpdated(updated: GalleryEntry) {
    const patch = (list: GalleryEntry[]) => list.map((x) => (x.id === updated.id ? updated : x));
    gallery = patch(gallery);
    lastRun = patch(lastRun);
    viewList = patch(viewList);
    if (viewing?.id === updated.id) viewing = updated;
  }

  async function saveTitle() {
    if (!viewing || titleDraft.trim() === (viewing.title ?? "")) return;
    try {
      const updated = await rateEntry(viewing.id, { title: titleDraft.trim() });
      if (viewing?.id === updated.id) titleDraft = updated.title ?? "";
      showUpdated(updated);
    } catch (err) {
      runError = err instanceof Error ? err.message : String(err);
    }
  }

  async function remove(e: GalleryEntry) {
    if (!confirmDelete) {
      confirmDelete = true;
      return;
    }
    confirmDelete = false;
    try {
      await deleteEntry(e.id);
    } catch (err) {
      runError = err instanceof Error ? err.message : String(err);
      return;
    }
    const next = neighbour(1) ?? neighbour(-1);
    gallery = gallery.filter((x) => x.id !== e.id);
    lastRun = lastRun.filter((x) => x.id !== e.id);
    viewList = viewList.filter((x) => x.id !== e.id);
    galleryTotal = Math.max(0, galleryTotal - 1);
    // open() also loads the next picture's own note and title
    if (next && next.id !== e.id) open(next, viewList);
    else viewing = null;
  }
  let confirmDelete = $state(false);

  function open(e: GalleryEntry, list: GalleryEntry[]) {
    viewList = list;
    viewing = e;
    noteDraft = e.note ?? "";
    titleDraft = e.title ?? "";
    confirmDelete = false;
  }

  function neighbour(step: number): GalleryEntry | null {
    if (!viewing) return null;
    const i = viewList.findIndex((x) => x.id === viewing!.id);
    return viewList[i + step] ?? null;
  }

  function go(step: number) {
    const n = neighbour(step);
    if (n) open(n, viewList);
  }

  function onViewerKey(ev: KeyboardEvent) {
    if (!viewing || (ev.target as HTMLElement)?.closest("textarea,input")) return;
    if (ev.key >= "0" && ev.key <= "5") {
      rate(viewing, Number(ev.key));
      go(1);
    } else if (ev.key === "ArrowRight") go(1);
    else if (ev.key === "ArrowLeft") go(-1);
  }

  function seconds(ms?: number): string {
    return ms ? `${(ms / 1000).toFixed(ms < 10000 ? 1 : 0)} s` : "";
  }
</script>

<svelte:window onkeydown={onViewerKey} />

{#snippet card(e: GalleryEntry, list: GalleryEntry[])}
  {@const thumb = thumbURL(e)}
  <div class="group relative overflow-hidden rounded-md border border-border bg-muted/30">
    <div class="truncate border-b border-border bg-background/90 px-2 py-1 text-xs font-medium" title={e.prompt}>{entryName(e)}</div>
    <button
      type="button"
      class="block aspect-square w-full focus-visible:outline-2 focus-visible:outline-ring {selecting && selected.has(e.id) ? 'ring-4 ring-inset ring-primary' : ''}"
      aria-label="{selecting ? (selected.has(e.id) ? 'Unselect' : 'Select') : 'Open'} {e.kind === 'mesh' ? '3D model' : 'picture'}: {entryName(e)}, seed {e.seed}"
      aria-pressed={selecting ? selected.has(e.id) : undefined}
      onclick={() => (selecting ? toggleSelect(e.id) : open(e, list))}
    >
      {#if thumb}
        <img src={thumb} alt="" loading="lazy" class="h-full w-full object-contain [image-rendering:auto] group-hover:opacity-90" />
      {:else}
        <span class="flex h-full w-full items-center justify-center text-muted-foreground"><Box class="size-10" /></span>
      {/if}
    </button>
    {#if selecting}
      <span class="absolute right-1.5 top-8 flex size-6 items-center justify-center rounded border border-border {selected.has(e.id) ? 'bg-primary text-primary-foreground' : 'bg-background/85'}" aria-hidden="true">
        {#if selected.has(e.id)}<Check class="size-4" />{/if}
      </span>
    {/if}
    {#if e.kind === "mesh"}
      <span class="absolute left-1.5 top-8 rounded bg-background/85 px-1.5 py-0.5 text-[11px] font-medium">3D</span>
    {/if}
    <div class="flex items-center justify-between gap-1 border-t border-border bg-background/90 px-1.5 py-1">
      <Stars value={e.stars} onrate={(n) => rate(e, n)} size="size-3.5" />
      <span class="truncate text-[11px] text-muted-foreground" title={e.model === UPLOAD_MODEL ? "your picture" : `seed ${e.seed}`}>{e.model === UPLOAD_MODEL ? "yours" : label(e.model)}</span>
    </div>
  </div>
{/snippet}

<div class="flex h-full flex-col gap-4 overflow-y-auto p-1 lg:flex-row lg:overflow-hidden">
  <!-- the form -->
  <section class="flex shrink-0 flex-col gap-3 lg:w-96 lg:overflow-y-auto lg:pr-2" aria-label="Make pictures and 3D models">
    {#if !loaded}
      <p class="text-sm text-muted-foreground" role="status">Loading workflows...</p>
    {:else if loadError}
      <p class="rounded-md border border-destructive/50 p-3 text-sm" role="alert">Argos couldn't list the workflows: {loadError}</p>
    {:else if workflows.length === 0}
      <div class="rounded-md border border-border p-3 text-sm">
        <p class="font-medium">No image workflows yet.</p>
        <p class="mt-1 text-muted-foreground">
          Add a model whose cmd runs <code>argos-comfy serve</code> and list the workflows as its aliases. Help:
          search "ComfyUI" or read docs/kb/guides/model-runtime/comfyui-images-and-3d.md.
        </p>
      </div>
    {/if}
    {#each problems as p, i (i)}
      <p class="rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs" role="status">{p}</p>
    {/each}

    {#if wf}
      <label class="flex flex-col gap-1">
        <span class="text-xs font-medium text-muted-foreground">Kind</span>
        <Select.Root type="single" value={wf.id} onValueChange={(v) => v && workflowStore.set(v)} disabled={running}>
          <Select.Trigger class="w-full" aria-label="Kind">{label(wf.id)}</Select.Trigger>
          <Select.Content>
            {#if pictureWorkflows.length}
              <Select.Group>
                <Select.Label>Pictures</Select.Label>
                {#each pictureWorkflows as w (w.id)}<Select.Item value={w.id}>{label(w.id)}</Select.Item>{/each}
              </Select.Group>
            {/if}
            {#if meshWorkflows.length}
              <Select.Separator />
              <Select.Group>
                <Select.Label>3D models</Select.Label>
                {#each meshWorkflows as w (w.id)}<Select.Item value={w.id}>{label(w.id)}</Select.Item>{/each}
              </Select.Group>
            {/if}
          </Select.Content>
        </Select.Root>
        {#if wf.description}<span class="text-xs text-muted-foreground">{wf.description}</span>{/if}
      </label>

      {#if wf.uses_prompt}
        <label class="flex flex-col gap-1">
          <span class="text-xs font-medium text-muted-foreground">What to make</span>
          <Textarea
            rows={3}
            value={$promptStore}
            oninput={(e) => promptStore.set((e.currentTarget as HTMLTextAreaElement).value)}
            onkeydown={(e) => {
              if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) run();
            }}
            placeholder="a dwarf cleric with a lantern"
          />
        </label>
        <div class="flex flex-col gap-1">
          <span class="text-xs font-medium text-muted-foreground">Presets (tap to add)</span>
          <div class="flex flex-wrap gap-1">
            {#each BUILTIN_PRESETS as p (p.name)}
              <Button variant="outline" size="sm" class="h-auto min-h-8 py-1 text-xs" title={p.text} onclick={() => promptStore.set(addPreset($promptStore, p.text))}>
                <Plus class="size-3" /> {p.name}
              </Button>
            {/each}
            {#each $presetStore as p, i (p.text)}
              <span class="inline-flex items-center rounded-md border border-primary/40">
                <Button variant="ghost" size="sm" class="h-auto min-h-8 py-1 text-xs" title={p.text} onclick={() => promptStore.set(addPreset($promptStore, p.text))}>
                  <Plus class="size-3" /> {p.name}
                </Button>
                <Button variant="ghost" size="sm" class="h-8 px-1.5" aria-label="Remove preset {p.name}" onclick={() => presetStore.update((all) => all.filter((_, j) => j !== i))}><X class="size-3" /></Button>
              </span>
            {/each}
            <Button variant="ghost" size="sm" class="h-auto min-h-8 py-1 text-xs" onclick={savePreset} disabled={!$promptStore.trim()}>Save this prompt as a preset</Button>
          </div>
        </div>
        <div class="flex flex-col gap-2 rounded-md border border-border p-2">
          <span class="flex items-center gap-1 text-xs font-medium text-muted-foreground"><Bot class="size-3.5" /> Ask the assistant to fix the prompt</span>
          <div class="flex"><ModelSelector bind:value={$assistantStore} placeholder="Pick a chat model for the assistant..." /></div>
          <div class="flex gap-2">
            <Input bind:value={askText} placeholder="e.g. make him older, blue cloak, no helmet" aria-label="What should change" onkeydown={(ev) => { if (ev.key === "Enter") askAssistant(askText).then((ok) => ok && (askText = "")); }} />
            <Button variant="outline" disabled={asking} onclick={() => askAssistant(askText).then((ok) => ok && (askText = ""))}>{asking ? "Asking..." : "Ask"}</Button>
          </div>
          {#if assistError}<p class="text-xs text-destructive" role="alert">{assistError}</p>{/if}
          <p class="sr-only" role="status" aria-live="polite">{asking ? "Asking the assistant" : ""}</p>
        </div>
        {#if wf.vars.includes("negative")}
          <label class="flex flex-col gap-1">
            <span class="text-xs font-medium text-muted-foreground">Leave out (optional)</span>
            <Input value={$negativeStore} oninput={(e) => negativeStore.set((e.currentTarget as HTMLInputElement).value)} placeholder={String(wf.defaults.negative ?? "")} />
          </label>
        {/if}
      {/if}

      <div class="flex flex-col gap-1">
        <span class="text-xs font-medium text-muted-foreground">
          Your pictures {$trayStore.length ? `(${$trayStore.length})` : ""}
          {#if !wf.needs_image && $trayStore.length}<span class="font-normal">: not used by {label(wf.id)}, pick "Pixel art from a photo" or "3D from a picture"</span>{/if}
        </span>
        {#if $trayStore.length}
          <div class="flex flex-wrap gap-2">
            {#each $trayStore as t (t.source)}
              <div class="relative">
                <img src={t.thumb} alt={t.name} title={t.name} class="size-20 rounded border border-border object-contain" />
                <Button variant="secondary" size="icon" class="absolute -right-2 -top-2 size-7 rounded-full" aria-label="Take {t.name} out" onclick={() => trayStore.update((all) => all.filter((x) => x.source !== t.source))}><X class="size-3.5" /></Button>
              </div>
            {/each}
          </div>
        {/if}
        <label class="flex min-h-11 cursor-pointer items-center gap-2 rounded-md border border-dashed border-border px-3 py-2 text-sm hover:bg-muted/50 focus-within:outline-2 focus-within:outline-ring">
          <ImageUp class="size-4" /> {uploading ? "Adding..." : "Add pictures (several at once is fine), or pick them in the gallery"}
          <input type="file" accept="image/png,image/jpeg,image/webp" multiple class="sr-only" onchange={onUpload} />
        </label>
        {#if wf.needs_image && $trayStore.length > 1}<span class="text-xs text-muted-foreground">Make runs each picture in turn. They stay here until they've been used.</span>{/if}
      </div>

      <div class="grid grid-cols-2 gap-2">
        {#if usesSize(wf)}
          <label class="col-span-2 flex flex-col gap-1">
            <span class="text-xs font-medium text-muted-foreground">Size</span>
            <Select.Root type="single" value={$sizeStore} onValueChange={(v) => v && sizeStore.set(v)}>
              <Select.Trigger class="w-full" aria-label="Size">{sizes.find((s) => s[0] === $sizeStore)?.[1] ?? $sizeStore}</Select.Trigger>
              <Select.Content>
                {#each sizes as [v, label] (v)}<Select.Item value={v}>{label}</Select.Item>{/each}
              </Select.Content>
            </Select.Root>
          </label>
        {/if}
        <label class="flex flex-col gap-1">
          <span class="text-xs font-medium text-muted-foreground">How many</span>
          <Input type="number" min="1" max="16" value={$countStore} oninput={(e) => countStore.set(Math.max(1, Math.min(16, Number((e.currentTarget as HTMLInputElement).value) || 1)))} />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-xs font-medium text-muted-foreground">Seed</span>
          <Input bind:value={seedText} inputmode="numeric" placeholder="random" />
        </label>
      </div>

      {#if extraVars(wf).length}
        <div class="rounded-md border border-border">
          <button type="button" class="flex min-h-11 w-full items-center justify-between px-3 text-sm font-medium" aria-expanded={showMore} onclick={() => (showMore = !showMore)}>
            More settings
            <span class="text-xs text-muted-foreground">{Object.keys(changedVars(wf, vals)).length ? `${Object.keys(changedVars(wf, vals)).length} changed` : "defaults"}</span>
          </button>
          {#if showMore}
            <div class="flex flex-col gap-2 border-t border-border p-3">
              {#each extraVars(wf) as k (k)}
                {@const choices = wf.choices?.[k]}
                {@const def = wf.defaults[k]}
                <label class="flex flex-col gap-1">
                  <span class="text-xs text-muted-foreground">{varLabel(k)}{vals[k] !== def ? " (changed)" : ""}</span>
                  {#if choices && choices.length}
                    <Select.Root type="single" value={String(vals[k])} onValueChange={(v) => v !== undefined && setVar(k, v)}>
                      <Select.Trigger class="w-full" aria-label={varLabel(k)}>{String(vals[k])}</Select.Trigger>
                      <Select.Content>
                        {#each choices as c (c)}<Select.Item value={c}>{c}</Select.Item>{/each}
                        {#if !choices.includes(String(vals[k]))}<Select.Item value={String(vals[k])}>{String(vals[k])} (not in ComfyUI)</Select.Item>{/if}
                      </Select.Content>
                    </Select.Root>
                  {:else if typeof def === "boolean"}
                    <input type="checkbox" class="size-5" checked={Boolean(vals[k])} onchange={(e) => setVar(k, (e.currentTarget as HTMLInputElement).checked)} />
                  {:else if typeof def === "number"}
                    <Input type="number" step="any" value={vals[k] as number} oninput={(e) => setVar(k, (e.currentTarget as HTMLInputElement).value)} />
                  {:else if String(def).length > 60}
                    <Textarea rows={3} value={String(vals[k])} oninput={(e) => setVar(k, (e.currentTarget as HTMLTextAreaElement).value)} />
                  {:else}
                    <Input value={String(vals[k])} oninput={(e) => setVar(k, (e.currentTarget as HTMLInputElement).value)} />
                  {/if}
                </label>
              {/each}
              <Button variant="ghost" size="sm" onclick={resetVars}>Back to the defaults</Button>
            </div>
          {/if}
        </div>
      {/if}

      <div class="flex items-center gap-2">
        {#if running}
          <Button class="min-h-11 flex-1" disabled><Sparkles class="size-4 animate-pulse" /> Making... {elapsed}s</Button>
          <Button variant="outline" class="min-h-11" onclick={cancel}>Stop</Button>
        {:else}
          <Button class="min-h-11 flex-1" onclick={() => run()}><Wand2 class="size-4" /> Make {$countStore > 1 ? $countStore : ""}{wf.needs_image && $trayStore.length > 1 ? ` for each of ${$trayStore.length} pictures` : ""}</Button>
        {/if}
      </div>
      <p class="sr-only" role="status" aria-live="polite">{running ? "Making" : lastRun.length ? `${lastRun.length} made` : ""}</p>
      {#if runError}<p class="rounded-md border border-destructive/50 p-2 text-sm" role="alert">{runError}</p>{/if}
      {#if runWarning}<p class="rounded-md border border-amber-500/50 p-2 text-xs" role="status">{runWarning}</p>{/if}
      {#if wf.kind === "mesh"}
        <p class="text-xs text-muted-foreground">A textured 3D model takes minutes on an MI50, and the first one downloads about 18 GB of models.</p>
      {/if}
    {/if}
  </section>

  <!-- results and gallery -->
  <section class="flex min-w-0 flex-1 flex-col gap-4 lg:overflow-y-auto" aria-label="Results and gallery">
    {#if lastRun.length}
      <div>
        <h2 class="mb-2 text-sm font-semibold">Just made <span class="font-normal text-muted-foreground">({seconds(lastRun[0].duration_ms)} each) Open one and press 1 to 5 to rate and go to the next.</span></h2>
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-4">
          {#each lastRun as e (e.id)}{@render card(e, lastRun)}{/each}
        </div>
      </div>
    {/if}

    <div>
      <div class="mb-2 flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-semibold">Gallery <span class="font-normal text-muted-foreground">{galleryTotal}</span></h2>
        <div class="flex gap-1" role="group" aria-label="Show">
          {#each [["", "All"], ["image", "Pictures"], ["mesh", "3D"]] as [k, label] (k)}
            <Button size="sm" variant={filterKind === k ? "secondary" : "ghost"} aria-pressed={filterKind === k} onclick={() => { filterKind = k as WorkflowKind | ""; refreshGallery(); }}>{label}</Button>
          {/each}
        </div>
        <Select.Root type="single" value={String(filterStars)} onValueChange={(v) => { filterStars = Number(v); refreshGallery(); }}>
          <Select.Trigger class="h-8 w-32" aria-label="Fewest stars">{filterStars ? `${filterStars}+ stars` : "Any stars"}</Select.Trigger>
          <Select.Content>
            {#each [0, 1, 2, 3, 4, 5] as n (n)}<Select.Item value={String(n)}>{n ? `${n}+ stars` : "Any stars"}</Select.Item>{/each}
          </Select.Content>
        </Select.Root>
        <Select.Root type="single" value={filterModel || "*"} onValueChange={(v) => { filterModel = v === "*" ? "" : v; refreshGallery(); }}>
          <Select.Trigger class="h-8 w-44" aria-label="Kind filter">{filterModel ? label(filterModel) : "Every kind"}</Select.Trigger>
          <Select.Content>
            <Select.Item value="*">Every kind</Select.Item>
            {#each workflows as w (w.id)}<Select.Item value={w.id}>{label(w.id)}</Select.Item>{/each}
            <Select.Item value={UPLOAD_MODEL}>Your pictures</Select.Item>
          </Select.Content>
        </Select.Root>
        <Button size="sm" variant={selecting ? "secondary" : "ghost"} aria-pressed={selecting} onclick={() => { selecting = !selecting; selected = new Set(); bulkStatus = ""; confirmBulkDelete = false; }}>{selecting ? "Done selecting" : "Select"}</Button>
        <Button size="sm" variant="ghost" aria-expanded={showCleanup} onclick={() => (showCleanup = !showCleanup)}>Clean-up{cleanup.cleanup_stars ? `: ${cleanup.cleanup_stars === 1 ? "1 star" : `1-${cleanup.cleanup_stars} stars`}` : ""}</Button>
      </div>
      {#if selecting}
        <div class="mb-2 flex flex-wrap items-center gap-2 rounded-md border border-border p-2 text-sm" role="toolbar" aria-label="Selected entries">
          <span class="font-medium">{selected.size} selected</span>
          <Button size="sm" variant="outline" onclick={() => (selected = new Set(gallery.map((e) => e.id)))}>Select all shown ({gallery.length})</Button>
          <Button size="sm" variant="ghost" onclick={() => (selected = new Set())} disabled={!selected.size}>Clear</Button>
          {#if selected.size}
            <span class="text-xs text-muted-foreground">Rate all:</span>
            <Stars value={0} onrate={(n) => bulkRate(n)} size="size-5" />
            <Button size="sm" variant="outline" href={zipURL([...selected])} download><Download class="size-4" /> Download zip</Button>
            <Button size="sm" variant="outline" onclick={bulkToTray}><ImagePlus class="size-4" /> Add to my pictures</Button>
            <Button size="sm" variant={confirmBulkDelete ? "destructive" : "ghost"} onclick={bulkDelete}><Trash2 class="size-4" /> {confirmBulkDelete ? `Press again to delete ${selected.size}` : "Delete"}</Button>
          {/if}
          <span class="text-xs text-muted-foreground" role="status" aria-live="polite">{bulkStatus}</span>
        </div>
      {/if}
      {#if showCleanup}
        <div class="mb-2 flex flex-col gap-2 rounded-md border border-border p-3 text-sm">
          <p class="text-xs text-muted-foreground">Deletes the files of low-rated results after a while. Their prompt, settings and stars stay, as "not this" examples for training later. Unrated results are never touched.</p>
          <div class="flex flex-wrap items-end gap-2">
            <label class="flex flex-col gap-1">
              <span class="text-xs text-muted-foreground">Clean up</span>
              <Select.Root type="single" value={String(cleanup.cleanup_stars)} onValueChange={(v) => (cleanup = { ...cleanup, cleanup_stars: Number(v) })}>
                <Select.Trigger class="h-9 w-40" aria-label="Which stars to clean up">{["Off", "1 star", "1 and 2 stars", "1 to 3 stars", "1 to 4 stars"][cleanup.cleanup_stars]}</Select.Trigger>
                <Select.Content>
                  {#each ["Off", "1 star", "1 and 2 stars", "1 to 3 stars", "1 to 4 stars"] as t, i (i)}<Select.Item value={String(i)}>{t}</Select.Item>{/each}
                </Select.Content>
              </Select.Root>
            </label>
            <label class="flex flex-col gap-1">
              <span class="text-xs text-muted-foreground">after (days)</span>
              <Input type="number" min="0" max="3650" class="h-9 w-24" value={cleanup.cleanup_days} oninput={(e) => (cleanup = { ...cleanup, cleanup_days: Math.max(0, Math.min(3650, Number((e.currentTarget as HTMLInputElement).value) || 0)) })} />
            </label>
            <Button size="sm" onclick={saveCleanupSettings}>Save</Button>
            {#if cleanup.cleanup_stars && wouldPrune}<Button size="sm" variant="outline" onclick={runCleanup}>Clean up {wouldPrune} now</Button>{/if}
          </div>
          <span class="text-xs text-muted-foreground" role="status" aria-live="polite">{cleanupStatus}</span>
        </div>
      {/if}
      {#if galleryWarning}<p class="mb-2 text-xs text-muted-foreground" role="status">{galleryWarning}</p>{/if}
      {#if gallery.length === 0}
        <p class="text-sm text-muted-foreground">Nothing here yet. What you make is kept here with its prompt and seed.</p>
      {:else}
        <div class="grid grid-cols-3 gap-2 sm:grid-cols-4 xl:grid-cols-6">
          {#each gallery as e (e.id)}{@render card(e, gallery)}{/each}
        </div>
        {#if gallery.length < galleryTotal}
          <Button variant="outline" class="mt-3 w-full" onclick={() => refreshGallery(true)}>Show more ({galleryTotal - gallery.length} left)</Button>
        {/if}
      {/if}
    </div>
  </section>
</div>

<Dialog.Root open={viewing !== null} onOpenChange={(v) => { if (!v) viewing = null; }}>
  <Dialog.Content class="flex max-h-[92vh] w-[95%] flex-col gap-0 p-0 sm:max-w-5xl">
    {#if viewing}
      {@const v = viewing}
      <Dialog.Header class="border-b border-border px-4 py-3">
        <Dialog.Title class="text-base">{entryName(v)} <span class="font-normal text-muted-foreground">{label(v.model)}{v.model === UPLOAD_MODEL ? "" : `, seed ${v.seed}`}</span></Dialog.Title>
      </Dialog.Header>
      <div class="flex min-h-0 flex-1 flex-col overflow-y-auto md:flex-row">
        <div class="relative flex min-h-72 flex-1 items-center justify-center bg-muted/30 md:min-h-[60vh]">
          {#if v.kind === "mesh"}
            {#key v.id}<MeshViewer url={fileURL(v)} label="3D model: {v.prompt || v.model}" />{/key}
          {:else}
            <img src={fileURL(v)} alt={v.prompt || v.model} class="max-h-[70vh] max-w-full object-contain {v.model.includes('pixel') ? '[image-rendering:pixelated]' : ''}" />
          {/if}
          <Button variant="ghost" size="icon" class="absolute left-1 top-1/2 size-11 -translate-y-1/2" aria-label="Previous" disabled={!neighbour(-1)} onclick={() => go(-1)}><ChevronLeft /></Button>
          <Button variant="ghost" size="icon" class="absolute right-1 top-1/2 size-11 -translate-y-1/2" aria-label="Next" disabled={!neighbour(1)} onclick={() => go(1)}><ChevronRight /></Button>
        </div>
        <div class="flex w-full flex-col gap-3 border-t border-border p-4 text-sm md:w-80 md:border-l md:border-t-0">
          <label class="flex flex-col gap-1">
            <span class="text-xs text-muted-foreground">Name</span>
            <Input bind:value={titleDraft} onblur={saveTitle} onkeydown={(ev) => { if (ev.key === "Enter") (ev.currentTarget as HTMLInputElement).blur(); }} placeholder="e.g. Red soldier" maxlength={80} />
          </label>
          <Stars value={v.stars} onrate={(n) => rate(v, n)} size="size-6" />
          <p class="text-xs text-muted-foreground">Keys: 1 to 5 rate and go on, 0 clears, arrows move.</p>
          {#if v.prompt}<p class="whitespace-pre-wrap text-muted-foreground">{v.prompt}</p>{/if}
          <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
            {#if v.size}<dt class="text-muted-foreground">Size</dt><dd>{v.size}</dd>{/if}
            {#if v.negative}<dt class="text-muted-foreground">Left out</dt><dd>{v.negative}</dd>{/if}
            {#each Object.entries(v.vars ?? {}) as [k, val] (k)}<dt class="text-muted-foreground">{varLabel(k)}</dt><dd class="break-all">{String(val)}</dd>{/each}
            {#if v.duration_ms}<dt class="text-muted-foreground">Took</dt><dd>{seconds(v.duration_ms)}</dd>{/if}
            <dt class="text-muted-foreground">Made</dt><dd>{new Date(v.created).toLocaleString()}</dd>
          </dl>
          <label class="flex flex-col gap-1">
            <span class="text-xs text-muted-foreground">Note</span>
            <Textarea rows={2} bind:value={noteDraft} onblur={saveNote} placeholder="what's good or wrong about it" />
          </label>
          {#if v.model !== UPLOAD_MODEL}
            <Button variant="outline" size="sm" disabled={asking || running || !noteDraft.trim()} onclick={() => useNote(v)} title="The assistant rewrites the prompt from your note, then makes a new one">
              <Bot class="size-4" /> {asking ? "Asking the assistant..." : "Use my note to make a new one"}
            </Button>
            {#if assistError}<p class="text-xs text-destructive" role="alert">{assistError}</p>{/if}
          {/if}
          <div class="grid grid-cols-2 gap-2">
            <Button variant="outline" size="sm" onclick={() => remake(v)}><Repeat class="size-4" /> Make again</Button>
            <Button variant="outline" size="sm" onclick={() => moreLikeThis(v)}><Sparkles class="size-4" /> More like it</Button>
            <Button variant="outline" size="sm" onclick={() => { loadSettings(v); viewing = null; }}>Use settings</Button>
            <Button variant="outline" size="sm" href={fileURL(v, true)} download><Download class="size-4" /> Download</Button>
          </div>
          {#if v.kind === "image"}
            {#if meshWorkflows.some((w) => w.needs_image)}
              <div class="flex flex-col gap-1">
                <span class="text-xs text-muted-foreground">Turn into 3D (works best with one figure on a plain background)</span>
                {#each meshWorkflows.filter((w) => w.needs_image) as m (m.id)}
                  <Button size="sm" onclick={() => sendTo3D(v, m.id)} disabled={running}><Box class="size-4" /> {label(m.id)}</Button>
                {/each}
              </div>
            {/if}
            {#if photoWorkflows.some((w) => w.kind === "image")}
              <Button variant="outline" size="sm" onclick={() => useAsInput(v)} title="Puts this picture under Your pictures with Pixel art from a photo; press Make to redraw it">Redo as pixel art</Button>
            {/if}
            <Button variant="ghost" size="sm" onclick={() => { addToTray(v); bulkStatus = ""; }} disabled={$trayStore.some((t) => t.source === v.id)}>
              <ImagePlus class="size-4" /> {$trayStore.some((t) => t.source === v.id) ? "In your pictures" : "Add to my pictures"}
            </Button>
          {/if}
          {#if v.source}
            <p class="text-xs text-muted-foreground">Made from picture {v.source}</p>
          {/if}
          <Button variant={confirmDelete ? "destructive" : "ghost"} size="sm" class="mt-auto" onclick={() => remove(v)}>
            <Trash2 class="size-4" /> {confirmDelete ? "Press again to delete" : "Delete"}
          </Button>
        </div>
      </div>
    {/if}
  </Dialog.Content>
</Dialog.Root>
