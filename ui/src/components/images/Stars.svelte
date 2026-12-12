<script lang="ts">
  import { Star } from "@lucide/svelte";

  let { value = 0, onrate, size = "size-4" }: { value?: number; onrate?: (n: number) => void; size?: string } = $props();
</script>

<div class="flex items-center" role="group" aria-label="Stars: {value} of 5">
  {#each [1, 2, 3, 4, 5] as n (n)}
    <button
      type="button"
      class="p-0.5 rounded focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-default"
      aria-label={value === n ? `Clear stars` : `${n} star${n > 1 ? "s" : ""}`}
      aria-pressed={value >= n}
      disabled={!onrate}
      onclick={(e) => {
        e.stopPropagation();
        onrate?.(value === n ? 0 : n);
      }}
    >
      <Star class="{size} {value >= n ? 'fill-amber-400 text-amber-400' : 'text-muted-foreground/50'}" />
    </button>
  {/each}
</div>
