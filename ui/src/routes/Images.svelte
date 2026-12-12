<script lang="ts">
  import { onMount } from "svelte";
  import {
    changedVars,
    deleteEntry,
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
  import { Box, ChevronLeft, ChevronRight, Download, ImageUp, Repeat, Sparkles, Trash2, Wand2, X } from "@lucide/svelte";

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
  let input = $state<{ source?: string; dataURL?: string; thumb: string } | null>(null);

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
  }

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
    const source = opts.source ?? input?.source;
    if (wf.needs_image && !source && !input?.dataURL) {
      runError = "This one needs a picture: upload one, or open a picture below and press Use as input.";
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
    try {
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
          image: source ? undefined : input?.dataURL,
        },
        controller.signal
      );
      lastRun = r.entries;
      runWarning = r.warning ?? "";
      await refreshGallery();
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
    const file = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!file) return;
    if (file.size > 30 * 1024 * 1024) {
      runError = "That picture is over 30 MB. Use a smaller one.";
      return;
    }
    const dataURL = await readFileAsDataURL(file);
    input = { dataURL, thumb: dataURL };
  }

  function useAsInput(e: GalleryEntry) {
    const thumb = thumbURL(e);
    if (e.kind !== "image" || !thumb) return;
    input = { source: e.id, thumb };
    const photo = photoWorkflows.find((w) => w.kind === "image");
    if (!wf?.needs_image && photo) workflowStore.set(photo.id);
    viewing = null;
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
    input = { source: e.id, thumb: fileURL(e) };
    viewing = null;
    await run({ source: e.id, n: 1 });
  }

  async function rate(e: GalleryEntry, stars: number) {
    try {
      const updated = await rateEntry(e.id, { stars });
      const patch = (list: GalleryEntry[]) => list.map((x) => (x.id === e.id ? updated : x));
      gallery = patch(gallery);
      lastRun = patch(lastRun);
      viewList = patch(viewList);
      if (viewing?.id === e.id) viewing = updated;
    } catch (err) {
      runError = err instanceof Error ? err.message : String(err);
    }
  }

  async function saveNote() {
    if (!viewing || noteDraft === (viewing.note ?? "")) return;
    const updated = await rateEntry(viewing.id, { note: noteDraft });
    viewing = updated;
    gallery = gallery.map((x) => (x.id === updated.id ? updated : x));
  }

  async function remove(e: GalleryEntry) {
    if (!confirmDelete) {
      confirmDelete = true;
      return;
    }
    confirmDelete = false;
    await deleteEntry(e.id);
    const next = neighbour(1) ?? neighbour(-1);
    gallery = gallery.filter((x) => x.id !== e.id);
    lastRun = lastRun.filter((x) => x.id !== e.id);
    viewList = viewList.filter((x) => x.id !== e.id);
    galleryTotal = Math.max(0, galleryTotal - 1);
    viewing = next && next.id !== e.id ? next : null;
  }
  let confirmDelete = $state(false);

  function open(e: GalleryEntry, list: GalleryEntry[]) {
    viewList = list;
    viewing = e;
    noteDraft = e.note ?? "";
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
    <button
      type="button"
      class="block aspect-square w-full focus-visible:outline-2 focus-visible:outline-ring"
      aria-label="Open {e.kind === 'mesh' ? '3D model' : 'picture'}: {e.prompt || e.model}, seed {e.seed}"
      onclick={() => open(e, list)}
    >
      {#if thumb}
        <img src={thumb} alt="" loading="lazy" class="h-full w-full object-contain [image-rendering:auto] group-hover:opacity-90" />
      {:else}
        <span class="flex h-full w-full items-center justify-center text-muted-foreground"><Box class="size-10" /></span>
      {/if}
    </button>
    {#if e.kind === "mesh"}
      <span class="absolute left-1.5 top-1.5 rounded bg-background/85 px-1.5 py-0.5 text-[11px] font-medium">3D</span>
    {/if}
    <div class="flex items-center justify-between gap-1 border-t border-border bg-background/90 px-1.5 py-1">
      <Stars value={e.stars} onrate={(n) => rate(e, n)} size="size-3.5" />
      <span class="truncate text-[11px] text-muted-foreground" title="seed {e.seed}">{e.seed}</span>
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
        <span class="text-xs font-medium text-muted-foreground">Workflow</span>
        <Select.Root type="single" value={wf.id} onValueChange={(v) => v && workflowStore.set(v)} disabled={running}>
          <Select.Trigger class="w-full" aria-label="Workflow">{wf.id}</Select.Trigger>
          <Select.Content>
            {#if pictureWorkflows.length}
              <Select.Group>
                <Select.Label>Pictures</Select.Label>
                {#each pictureWorkflows as w (w.id)}<Select.Item value={w.id}>{w.id}</Select.Item>{/each}
              </Select.Group>
            {/if}
            {#if meshWorkflows.length}
              <Select.Separator />
              <Select.Group>
                <Select.Label>3D models</Select.Label>
                {#each meshWorkflows as w (w.id)}<Select.Item value={w.id}>{w.id}</Select.Item>{/each}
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
        {#if wf.vars.includes("negative")}
          <label class="flex flex-col gap-1">
            <span class="text-xs font-medium text-muted-foreground">Leave out (optional)</span>
            <Input value={$negativeStore} oninput={(e) => negativeStore.set((e.currentTarget as HTMLInputElement).value)} placeholder={String(wf.defaults.negative ?? "")} />
          </label>
        {/if}
      {/if}

      {#if wf.needs_image || input}
        <div class="flex flex-col gap-1">
          <span class="text-xs font-medium text-muted-foreground">Input picture{wf.needs_image ? "" : " (not used by this workflow)"}</span>
          {#if input}
            <div class="flex items-center gap-2">
              <img src={input.thumb} alt="Input" class="size-20 rounded border border-border object-contain" />
              <Button variant="ghost" size="sm" onclick={() => (input = null)} aria-label="Remove the input picture"><X class="size-4" /> Remove</Button>
            </div>
          {:else}
            <label class="flex min-h-11 cursor-pointer items-center gap-2 rounded-md border border-dashed border-border px-3 py-2 text-sm hover:bg-muted/50 focus-within:outline-2 focus-within:outline-ring">
              <ImageUp class="size-4" /> Upload a picture, or pick one in the gallery
              <input type="file" accept="image/*" class="sr-only" onchange={onUpload} />
            </label>
          {/if}
        </div>
      {/if}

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
          <Button class="min-h-11 flex-1" onclick={() => run()}><Wand2 class="size-4" /> Make {$countStore > 1 ? $countStore : ""}</Button>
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
          <Select.Trigger class="h-8 w-40" aria-label="Workflow filter">{filterModel || "Every workflow"}</Select.Trigger>
          <Select.Content>
            <Select.Item value="*">Every workflow</Select.Item>
            {#each workflows as w (w.id)}<Select.Item value={w.id}>{w.id}</Select.Item>{/each}
          </Select.Content>
        </Select.Root>
      </div>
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
        <Dialog.Title class="text-base">{v.model} <span class="font-normal text-muted-foreground">seed {v.seed}</span></Dialog.Title>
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
          <Stars value={v.stars} onrate={(n) => rate(v, n)} size="size-6" />
          <p class="text-xs text-muted-foreground">Keys: 1 to 5 rate and go on, 0 clears, arrows move.</p>
          {#if v.prompt}<p class="whitespace-pre-wrap">{v.prompt}</p>{/if}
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
          <div class="grid grid-cols-2 gap-2">
            <Button variant="outline" size="sm" onclick={() => remake(v)}><Repeat class="size-4" /> Make again</Button>
            <Button variant="outline" size="sm" onclick={() => moreLikeThis(v)}><Sparkles class="size-4" /> More like it</Button>
            <Button variant="outline" size="sm" onclick={() => { loadSettings(v); viewing = null; }}>Use settings</Button>
            <Button variant="outline" size="sm" href={fileURL(v, true)} download><Download class="size-4" /> Download</Button>
          </div>
          {#if v.kind === "image"}
            {#if meshWorkflows.some((w) => w.needs_image)}
              <div class="flex flex-col gap-1">
                <span class="text-xs text-muted-foreground">Turn into 3D</span>
                {#each meshWorkflows.filter((w) => w.needs_image) as m (m.id)}
                  <Button size="sm" onclick={() => sendTo3D(v, m.id)} disabled={running}><Box class="size-4" /> {m.id}</Button>
                {/each}
              </div>
            {/if}
            {#if photoWorkflows.some((w) => w.kind === "image")}
              <Button variant="outline" size="sm" onclick={() => useAsInput(v)}>Use as input picture</Button>
            {/if}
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
