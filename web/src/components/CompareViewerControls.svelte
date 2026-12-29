<script lang="ts">
  // The controls for any player: one seek bar and time, and a button for each version.
  import { createSubscriber } from "svelte/reactivity";
  import type { Player } from "../lib/playback-player";
  import { formatClock } from "../lib/timestamps";
  import type { Attachment } from "../lib/types";
  import CompareViewerTimestamp from "./CompareViewerTimestamp.svelte";
  import MediaPreviewDownload from "./MediaPreviewDownload.svelte";

  interface Props {
    /** Must not change during the life of this component. */
    player: Player;
    /** Of the set or file, for screen readers. */
    name: string;
    /** In the order of the versions. */
    files: Attachment[];
    /** Shows the name too, on the same line if there is room. */
    heading?: boolean;
  }
  let { player, name, files, heading = false }: Props = $props();

  const LOADING_DELAY_MS = 150;
  const LENGTH_TOLERANCE = 0.05;

  const changed = createSubscriber((update) => player.subscribe(update));
  const playing = $derived((changed(), player.playing));
  const loading = $derived((changed(), player.loading));
  const duration = $derived((changed(), player.duration));
  const current = $derived((changed(), player.current));
  const versions = $derived((changed(), player.versions));
  const error = $derived((changed(), player.error));

  let time = $state(0);
  $effect(() => {
    changed();
    time = player.time;
    if (!player.playing) return;
    let frame = requestAnimationFrame(function update() {
      time = player.time;
      frame = requestAnimationFrame(update);
    });
    return () => cancelAnimationFrame(frame);
  });

  // Most loading is too short to mention.
  let slow = $state(false);
  $effect(() => {
    if (!loading) return;
    const timer = setTimeout(() => (slow = true), LOADING_DELAY_MS);
    return () => {
      clearTimeout(timer);
      slow = false;
    };
  });

  /** The position under the thumb while the user drags it during playback. The sound jumps once, on release. */
  let dragged = $state<number | null>(null);
  const shown = $derived(dragged ?? time);

  function onSeekInput(value: number) {
    if (playing) dragged = value;
    else player.seek(value);
  }
  function onSeekEnd(value: number) {
    dragged = null;
    if (playing) player.seek(value);
  }
  function onSeekKey(event: KeyboardEvent) {
    const direction = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1 }[event.key];
    if (!direction || event.ctrlKey || event.altKey || event.metaKey) return;
    event.preventDefault();
    player.seek(player.time + direction * (event.shiftKey ? 0.1 : 1));
  }

  /** After a mouse click, Space should pause, and not press this button again. */
  function letGo(event: MouseEvent) {
    if (event.detail) (event.currentTarget as HTMLElement).blur();
  }

  const clock = (seconds: number) => {
    const tenths = Math.round(seconds * 10);
    return `${Math.floor(tenths / 600)}:${((tenths % 600) / 10).toFixed(1).padStart(4, "0")}`;
  };

  const known = $derived(versions.filter((v) => v.duration > 0));
  const uneven = $derived(known.some((v) => Math.abs(v.duration - known[0].duration) > LENGTH_TOLERANCE));
  const own = $derived(versions[current]);
  const over = $derived(uneven && own.duration > 0 && own.duration < duration && shown > own.duration);
</script>

<div class="@container">
  <div class={["flex flex-wrap items-center gap-x-3", heading ? "gap-y-1" : "gap-y-2"]}>
    {#if heading}
      <!-- The same width in every set, so that the buttons line up. -->
      <h3 class="w-full font-medium break-words @xl:w-28">{name}</h3>
    {/if}
    <button
      type="button"
      class="grid size-8 shrink-0 place-items-center rounded-full bg-accent text-on-solid"
      aria-label="{playing ? 'Pause' : 'Play'} {name}"
      onclick={(e) => {
        letGo(e);
        player.toggle();
      }}
    >
      <svg class="size-4" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
        <path d={playing ? "M4 2.5h3v11H4zM9 2.5h3v11H9z" : "M4.5 2 13.5 8l-9 6z"} />
      </svg>
    </button>

    <span class="order-1 h-0 basis-full @xl:hidden"></span>
    {#if versions.length > 1}
      <div class="order-1 flex min-w-0 flex-wrap gap-1 @xl:order-none" role="group" aria-label="Versions of {name}">
        {#each versions as v, i (v.attachmentId)}
          <button
            type="button"
            class={[
              "flex max-w-48 items-baseline gap-1.5 rounded-md border px-2.5 py-1 disabled:opacity-50",
              i === current ? "border-accent bg-accent text-on-solid" : "border-control not-disabled:hover:bg-hover",
            ]}
            aria-pressed={i === current}
            title={i < 9 ? `${v.label} (key ${i + 1})` : v.label}
            disabled={v.state === "unplayable"}
            onclick={(e) => {
              letGo(e);
              player.choose(i);
            }}
          >
            {#if i < 9}<span class="text-xs" aria-hidden="true">{i + 1}</span>{/if}
            <span class="truncate">{v.label}</span>
          </button>
        {/each}
      </div>
    {/if}

    <input
      type="range"
      class="h-6 min-w-24 flex-1 accent-accent disabled:opacity-50"
      aria-label="Position in {name}"
      aria-valuetext="{formatClock(Math.floor(shown))} of {formatClock(Math.floor(duration))}"
      min="0"
      max={duration || 1}
      step="0.01"
      value={shown}
      disabled={!duration}
      oninput={(e) => onSeekInput(e.currentTarget.valueAsNumber)}
      onchange={(e) => onSeekEnd(e.currentTarget.valueAsNumber)}
      onkeydown={onSeekKey}
    />
    <span class="min-w-24 shrink-0 text-right text-xs text-muted tabular-nums">
      {#if slow}Loading…{:else}{clock(shown)}{#if duration}{" / "}{clock(duration)}{/if}{/if}
    </span>

    <CompareViewerTimestamp source={() => player} class="order-1 ml-auto @xl:order-none @xl:ml-0" />
  </div>

  {#if over}
    <p class="mt-1.5 text-xs text-muted">“{own.label}” ended at {formatClock(own.duration)}.</p>
  {:else if uneven}
    <p class="mt-1.5 text-xs text-muted">
      Lengths differ: {known.map((v) => `${v.label} ${formatClock(v.duration)}`).join(", ")}.
    </p>
  {/if}
  <div role="status">
    {#if error}<p class="mt-1.5 text-fail">{error}</p>{/if}
    {#each versions as v, i (v.attachmentId)}
      {#if v.state === "missing"}
        <p class="mt-1.5 text-fail">“{v.label}” couldn't be downloaded. Choose it to try again.</p>
      {:else if v.state === "unplayable"}
        <p class="mt-1.5">
          <span class="text-fail">This browser can't play “{v.label}”.</span>
          <MediaPreviewDownload attachment={files[i]} />
        </p>
      {/if}
    {/each}
  </div>
</div>
