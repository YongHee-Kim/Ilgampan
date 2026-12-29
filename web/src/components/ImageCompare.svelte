<script lang="ts">
  // Compares two versions of a picture. Both are fitted into the same box.
  import type { Attachment } from "../lib/types";
  import MediaPreviewDownload from "./MediaPreviewDownload.svelte";
  import MediaPreviewFullSize from "./MediaPreviewFullSize.svelte";

  interface Props {
    name: string;
    versions: Attachment[];
  }
  let { name, versions }: Props = $props();

  const MODES = [
    ["side", "Side by side"],
    ["wipe", "Slider"],
    ["onion", "Onion skin"],
  ] as const;

  let mode = $state<(typeof MODES)[number][0]>("side");
  let chosen = $state([0, 1]);
  /** Percent from the left that shows the first version. */
  let wipe = $state(50);
  /** Percent of the second version. */
  let opacity = $state(50);
  let large = $state(false);

  let sizes = $state<Record<number, { width: number; height: number }>>({});
  let broken = $state<Record<number, boolean>>({});

  const pair = $derived(chosen.map((i) => versions[i]));
  const pairSizes = $derived(pair.map((v) => sizes[v.id]).filter((s) => s !== undefined));
  /** The larger one gives the shape of the box. */
  const box = $derived(
    pairSizes.reduce((a, b) => (b.width * b.height > a.width * a.height ? b : a), pairSizes[0] ?? { width: 800, height: 500 }),
  );
  const note = $derived.by(() => {
    if (pairSizes.length < 2) return "";
    const [a, b] = pairSizes;
    if (a.width === b.width && a.height === b.height) return "";
    const text = `Sizes differ: ${pair.map((v, i) => `${v.version} ${pairSizes[i].width} × ${pairSizes[i].height}`).join(", ")}.`;
    const sameShape = Math.abs((a.width * b.height) / (b.width * a.height) - 1) < 0.005;
    return sameShape ? text : `${text} Their shapes differ too, so they don't line up exactly.`;
  });

  function choose(side: number, index: number) {
    // Choosing the version on the other side swaps the two.
    if (chosen[1 - side] === index) chosen = [chosen[1], chosen[0]];
    else chosen[side] = index;
  }

  function drag(event: PointerEvent & { currentTarget: HTMLElement }) {
    if (mode !== "wipe" || !(event.buttons & 1)) return;
    if (event.type === "pointerdown") event.currentTarget.setPointerCapture(event.pointerId);
    const { left, width } = event.currentTarget.getBoundingClientRect();
    wipe = Math.round(Math.min(100, Math.max(0, ((event.clientX - left) / width) * 100)));
  }

  function boxStyle(full: boolean) {
    const ratio = box.width / box.height;
    const width = full ? `${box.width}px` : `min(100%, ${box.width}px, ${(65 * ratio).toFixed(2)}vh)`;
    return `aspect-ratio: ${box.width} / ${box.height}; width: ${width};`;
  }
</script>

{#snippet picture(v: Attachment, style = "")}
  {#if broken[v.id]}
    <p class="absolute inset-0 p-2" {style}>
      <span class="text-fail">This browser can't show “{v.version}”.</span>
      <MediaPreviewDownload attachment={v} />
    </p>
  {:else}
    <img
      class="absolute inset-0 size-full object-contain select-none"
      {style}
      src={v.url}
      alt="{name}, {v.version}"
      loading="lazy"
      draggable="false"
      onload={(e) => {
        const { naturalWidth: width, naturalHeight: height } = e.currentTarget as HTMLImageElement;
        sizes[v.id] = { width, height };
      }}
      onerror={() => (broken[v.id] = true)}
    />
  {/if}
{/snippet}

{#snippet picker(side: number)}
  {#if versions.length > 2}
    <select
      class="max-w-full min-w-0 rounded-md border border-control bg-canvas px-1.5 py-1"
      aria-label={side ? "Second version" : "First version"}
      value={chosen[side]}
      onchange={(e) => choose(side, Number(e.currentTarget.value))}
    >
      {#each versions as v, i (v.id)}<option value={i}>{v.version}</option>{/each}
    </select>
  {:else}
    <span class="min-w-0 break-words">{pair[side].version}</span>
  {/if}
{/snippet}

{#snippet comparison(full: boolean)}
  {#if mode === "side"}
    <div class={["grid grid-cols-2 gap-2", full && "w-max"]}>
      {#each pair as v, side (side)}
        <div class="min-w-0">
          <p class="mb-1">{@render picker(side)}</p>
          <div class="relative bg-surface" style={boxStyle(full)}>{@render picture(v)}</div>
        </div>
      {/each}
    </div>
  {:else}
    <div class={["mb-2 flex items-center gap-3", full && "sticky left-0"]} style={full ? "max-width: 90vw" : ""}>
      <div class="min-w-0">{@render picker(0)}</div>
      {#if mode === "wipe"}
        <input
          type="range"
          class="h-6 min-w-20 flex-1 accent-accent"
          aria-label="Slider in {name}"
          aria-valuetext="{wipe}% {pair[0].version}, {100 - wipe}% {pair[1].version}"
          min="0"
          max="100"
          bind:value={wipe}
        />
      {:else}
        <input
          type="range"
          class="h-6 min-w-20 flex-1 accent-accent"
          aria-label="Opacity of {pair[1].version}"
          aria-valuetext="{opacity}%"
          min="0"
          max="100"
          bind:value={opacity}
        />
      {/if}
      <div class="min-w-0">{@render picker(1)}</div>
    </div>
    <div
      class={["relative bg-surface", mode === "wipe" && "cursor-ew-resize touch-pan-y"]}
      style={boxStyle(full)}
      role="presentation"
      onpointerdown={drag}
      onpointermove={drag}
    >
      {#if mode === "wipe"}
        <!-- Each picture has its own part, so a transparent one never shows the other behind it. -->
        {@render picture(pair[0], `clip-path: inset(0 ${100 - wipe}% 0 0)`)}
        {@render picture(pair[1], `clip-path: inset(0 0 0 ${wipe}%)`)}
        <div class="pointer-events-none absolute inset-y-0 -ml-px w-0.5 bg-accent" style="left: {wipe}%"></div>
      {:else}
        {@render picture(pair[0])}
        {@render picture(pair[1], `opacity: ${opacity / 100}`)}
      {/if}
    </div>
  {/if}
{/snippet}

<div class="min-w-0">
  <div class="mb-2 flex flex-wrap items-center gap-1" role="group" aria-label="How to compare {name}">
    {#each MODES as [value, text] (value)}
      <button
        type="button"
        class={[
          "rounded-md border px-2.5 py-1",
          mode === value ? "border-accent bg-accent text-on-solid" : "border-control hover:bg-hover",
        ]}
        aria-pressed={mode === value}
        onclick={() => (mode = value)}>{text}</button
      >
    {/each}
    <button
      type="button"
      class="ml-auto rounded-md border border-control px-2.5 py-1 hover:bg-hover"
      onclick={() => (large = true)}>Full size</button
    >
  </div>
  {@render comparison(false)}
  {#if note}<p class="mt-1.5 text-xs text-muted">{note}</p>{/if}
  {#if large}
    <MediaPreviewFullSize label={name} onclose={() => (large = false)}>
      <div class="p-3">{@render comparison(true)}</div>
    </MediaPreviewFullSize>
  {/if}
</div>
