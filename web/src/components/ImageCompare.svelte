<script lang="ts">
  // Compares two versions of a picture. Both are fitted into the same box.
  import type { Attachment } from "../lib/types";
  import MediaPreviewFullSize from "./MediaPreviewFullSize.svelte";
  import MediaPreviewProblem from "./MediaPreviewProblem.svelte";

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
  /** Hides the hint on the picture, which has done its job after the first drag. */
  let faded = $state(false);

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

  type BoxEvent = PointerEvent & { currentTarget: HTMLElement };
  const percent = (value: number) => Math.min(100, Math.max(0, value));
  /** The pointer that drags the picture, and where it was last. */
  let held: { id: number; x: number } | null = null;

  function onpointerdown(event: BoxEvent) {
    // A link in the picture's place must still work.
    if (held || event.button !== 0 || (event.target as Element).closest("a, button")) return;
    held = { id: event.pointerId, x: event.clientX };
    event.currentTarget.setPointerCapture(event.pointerId);
    // A finger may be starting to scroll the page, so it moves the line only once it goes sideways, or on a tap.
    if (mode === "wipe" && event.pointerType !== "touch") wipeTo(event);
  }

  function onpointermove(event: BoxEvent) {
    if (held?.id !== event.pointerId || event.clientX === held.x) return;
    if (mode === "wipe") {
      wipeTo(event);
    } else {
      // Relative, because no place in the picture stands for an opacity: a click must not make it jump.
      // Half of the visible width is the whole range, so from 50% both ends are in reach.
      const width = Math.min(event.currentTarget.clientWidth, window.innerWidth);
      opacity = percent(opacity + ((event.clientX - held.x) / (width / 2)) * 100);
      faded = true;
    }
    held.x = event.clientX;
  }

  function onpointerup(event: BoxEvent) {
    if (held?.id === event.pointerId && mode === "wipe") wipeTo(event);
  }

  /** Absolute, so that the line is always under the pointer. */
  function wipeTo(event: BoxEvent) {
    const { left, width } = event.currentTarget.getBoundingClientRect();
    wipe = percent(((event.clientX - left) / width) * 100);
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
      <MediaPreviewProblem attachment={v} name={v.version} onback={() => (broken[v.id] = false)} />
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

{#snippet range(value: number, label: string, text: string, set: (value: number) => void)}
  <input
    type="range"
    class="h-8 min-w-20 flex-1"
    style="--part: {value / 100}"
    aria-label={label}
    aria-valuetext={text}
    min="0"
    max="100"
    value={Math.round(value)}
    oninput={(e) => set(e.currentTarget.valueAsNumber)}
  />
{/snippet}

{#snippet arrows()}
  <svg class="size-5 shrink-0" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M2.5 10h15M6 6l-4 4 4 4M14 6l4 4-4 4" />
  </svg>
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
    <!-- At full size it stays in view while the picture scrolls. A finger can scroll sideways from here. -->
    <div class={full ? "sticky top-0 z-10 -mx-3 bg-canvas px-3 py-2" : "mb-2"}>
      <div class={["flex items-center gap-3", full && "sticky left-3"]} style={full ? "max-width: calc(96vw - 3rem)" : ""}>
        <div class="min-w-0">{@render picker(0)}</div>
        {#if mode === "wipe"}
          {const part = $derived(Math.round(wipe))}
          {@render range(wipe, `Slider in ${name}`, `${part}% ${pair[0].version}, ${100 - part}% ${pair[1].version}`, (v) => (wipe = v))}
        {:else}
          {@render range(opacity, `Opacity of ${pair[1].version}`, `${Math.round(opacity)}%`, (v) => (opacity = v))}
        {/if}
        <div class="min-w-0">{@render picker(1)}</div>
      </div>
    </div>
    <div
      class="relative cursor-ew-resize touch-pan-y overflow-clip bg-surface select-none"
      style={boxStyle(full)}
      role="presentation"
      {onpointerdown}
      {onpointermove}
      {onpointerup}
      onlostpointercapture={() => (held = null)}
    >
      {#if mode === "wipe"}
        <!-- Each picture has its own part, so a transparent one never shows the other behind it. -->
        {@render picture(pair[0], `clip-path: inset(0 ${100 - wipe}% 0 0)`)}
        {@render picture(pair[1], `clip-path: inset(0 0 0 ${wipe}%)`)}
        <div class="line pointer-events-none absolute inset-y-0 -ml-px w-0.5 bg-accent" style="left: {wipe}%">
          <!-- Sticky at full size, where the middle of the picture may be out of view. -->
          <div
            class={[
              "-ml-[1.1875rem] grid size-10 place-items-center rounded-full border-2 border-accent bg-canvas text-accent",
              full ? "sticky top-[calc(50%-1.25rem)]" : "absolute top-[calc(50%-1.25rem)]",
            ]}
          >
            {@render arrows()}
          </div>
        </div>
      {:else}
        {@render picture(pair[0])}
        {@render picture(pair[1], `opacity: ${opacity / 100}`)}
        {#if !faded}
          <div class="pointer-events-none absolute inset-0" aria-hidden="true">
            <p
              class={[
                "mx-auto flex w-max items-center gap-2 rounded-full border-2 border-accent bg-canvas px-3 py-1.5 font-medium",
                full ? "sticky inset-x-3 top-[calc(50%-1.25rem)]" : "relative top-[calc(50%-1.25rem)]",
              ]}
            >
              <span class="text-accent">{@render arrows()}</span>
              Drag to fade
            </p>
          </div>
        {/if}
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
      <div class={["w-max min-w-full px-3 pb-3", mode === "side" && "pt-3"]}>{@render comparison(true)}</div>
    </MediaPreviewFullSize>
  {/if}
</div>

<style>
  input[type="range"] {
    --thumb: 1.5rem;
    appearance: none;
    cursor: pointer;
    background: none;
  }
  /* Both engines need their own rule: an unknown selector would drop a shared one. */
  input::-webkit-slider-runnable-track {
    height: 0.75rem;
    border: 1px solid var(--color-control);
    border-radius: 1rem;
    background: linear-gradient(var(--color-accent) 0 0) 0 0 / calc(var(--thumb) / 2 + (100% - var(--thumb)) * var(--part)) 100%
      no-repeat var(--color-hover);
  }
  input::-moz-range-track {
    height: 0.625rem;
    border: 1px solid var(--color-control);
    border-radius: 1rem;
    background: linear-gradient(var(--color-accent) 0 0) 0 0 / calc(var(--thumb) / 2 + (100% - var(--thumb)) * var(--part)) 100%
      no-repeat var(--color-hover);
  }
  input::-webkit-slider-thumb {
    appearance: none;
    width: var(--thumb);
    height: var(--thumb);
    margin-top: calc((0.75rem - 2px - var(--thumb)) / 2);
    border: 3px solid var(--color-canvas);
    border-radius: 50%;
    background: var(--color-accent);
    box-shadow: 0 0 0 1px var(--color-accent);
  }
  input::-moz-range-thumb {
    box-sizing: border-box;
    width: var(--thumb);
    height: var(--thumb);
    border: 3px solid var(--color-canvas);
    border-radius: 50%;
    background: var(--color-accent);
    box-shadow: 0 0 0 1px var(--color-accent);
  }

  /* Keeps the line visible on a picture of its own colour. */
  .line {
    box-shadow: 0 0 0 1px var(--color-canvas);
  }
</style>
