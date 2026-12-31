<script lang="ts">
  import { tick } from "svelte";
  import { labelStyle } from "../lib/labels";
  import type { Label } from "../lib/types";
  import { inputClass } from "./IssueListShared";

  interface Props {
    /** All that can be chosen, in the order to show them. */
    labels: readonly Label[];
    /** Names of the chosen ones. */
    selected: readonly string[];
    /** Gets all names that are chosen now, in the order of `labels`. A name that isn't in `labels` is left out. */
    onChange: (names: string[]) => void;
    disabled?: boolean;
    /** Names the group for screen readers. */
    label?: string;
  }
  let { labels, selected, onChange, disabled = false, label = "Labels" }: Props = $props();

  const uid = $props.id();
  let search = $state("");
  let input: HTMLInputElement;
  let list = $state<HTMLUListElement>();

  const words = $derived(search.trim().toLowerCase());
  const shown = $derived(labels.filter((l) => `${l.name}\n${l.description}`.toLowerCase().includes(words)));

  function toggle(name: string) {
    const on = !selected.includes(name);
    onChange(labels.filter((l) => (l.name === name ? on : selected.includes(l.name))).map((l) => l.name));
  }

  async function onTick(box: HTMLInputElement, name: string) {
    toggle(name);
    // The browser has ticked the box already, but the parent may have kept the old choice.
    await tick();
    box.checked = selected.includes(name);
  }

  function onSearchKey(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (event.key === "Enter" && !(event.ctrlKey || event.metaKey)) {
      event.preventDefault(); // Or it would submit the form around the picker.
      if (words && !disabled) {
        const exact = shown.find((l) => l.name.toLowerCase() === words);
        if (exact) toggle(exact.name);
        else if (shown.length === 1) toggle(shown[0].name);
      }
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      boxes()[0]?.focus();
    }
  }

  function onListKey(event: KeyboardEvent) {
    const all = boxes();
    const at = all.indexOf(event.target as HTMLInputElement);
    if (at < 0) return;
    const next = { ArrowDown: all[at + 1], ArrowUp: all[at - 1] ?? input, Home: all[0], End: all.at(-1) };
    if (!(event.key in next)) return;
    event.preventDefault();
    next[event.key as keyof typeof next]?.focus();
  }

  /** Escape clears the search first. Only the next one reaches a popover around the picker. */
  function onEscape(event: KeyboardEvent) {
    if (event.key !== "Escape" || event.isComposing || !search) return;
    event.preventDefault();
    event.stopPropagation();
    search = "";
    input.focus();
  }

  const boxes = () => [...(list?.querySelectorAll<HTMLInputElement>("input:enabled") ?? [])];
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="flex min-w-0 flex-col gap-2" role="group" aria-label={label} onkeydown={onEscape}>
  <input
    type="search"
    class={[inputClass, "[&::-webkit-search-cancel-button]:hidden"]}
    aria-label="Search labels"
    placeholder="Search labels"
    autocomplete="off"
    {disabled}
    bind:this={input}
    bind:value={search}
    onkeydown={onSearchKey}
  />
  {#if shown.length}
    <!-- The keys only move between the boxes, which work without them. -->
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <ul class="max-h-64 overflow-y-auto rounded-md border border-line" bind:this={list} onkeydown={onListKey}>
      {#each shown as item, i (item.id)}
        <li class="border-line not-first:border-t">
          <label class={["flex items-start gap-2 px-2 py-1.5", disabled ? "opacity-50" : "cursor-pointer hover:bg-hover"]}>
            <input
              type="checkbox"
              class="mt-0.5 size-4 shrink-0 accent-accent"
              checked={selected.includes(item.name)}
              {disabled}
              aria-labelledby="{uid}-name-{i}"
              aria-describedby={item.description ? `${uid}-text-${i}` : undefined}
              onchange={(event) => onTick(event.currentTarget, item.name)}
            />
            <span
              class="mt-0.5 size-4 shrink-0 rounded-full border border-(--label-border) bg-(--label-colour)"
              style={labelStyle(item.colour)}
              data-swatch={item.colour}
              aria-hidden="true"
            ></span>
            <span class="min-w-0">
              <span id="{uid}-name-{i}" class={["block break-words", selected.includes(item.name) && "font-semibold"]}>{item.name}</span>
              {#if item.description}
                <span id="{uid}-text-{i}" class="block text-xs break-words text-muted">{item.description}</span>
              {/if}
            </span>
          </label>
        </li>
      {/each}
    </ul>
  {/if}
  <!-- Always here, so that screen readers announce it. -->
  <p class="text-muted empty:hidden" role="status">
    {#if !shown.length}{labels.length ? `No labels match “${search.trim()}”.` : "This project has no labels."}{/if}
  </p>
</div>
