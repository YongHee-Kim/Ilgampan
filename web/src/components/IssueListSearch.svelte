<script lang="ts">
  import { onDestroy, untrack } from "svelte";
  import { issuesHref } from "../lib/router.svelte";
  import type { IssueListQuery } from "../lib/types";
  import { inputClass } from "./IssueListShared";
  import { isPageKey } from "./KeyboardHelpKeys";

  interface Props {
    /** The search is `q`. The rest is kept. */
    filter: IssueListQuery;
    /** Focuses the box when mounted, e.g. after pressing `/` on another page. */
    autoFocus?: boolean;
    onFocused?: () => void;
  }
  let { filter, autoFocus = false, onFocused }: Props = $props();

  const DELAY_MS = 250;
  const q = $derived(filter.q ?? "");
  let text = $state(untrack(() => q));
  let sent = untrack(() => q); // What this box last put in the address, or found there
  let input: HTMLInputElement;
  let timer: ReturnType<typeof setTimeout> | undefined;

  // Follows links and the Back button, but not its own searches: the user may have typed more since.
  $effect(() => {
    if (q === sent) return;
    clearTimeout(timer);
    text = sent = q;
  });
  $effect(() => {
    if (!autoFocus || !input) return;
    input.focus();
    input.select();
    onFocused?.();
  });
  onDestroy(() => clearTimeout(timer));

  function search() {
    clearTimeout(timer);
    const next = text.trim();
    if (next === q) return;
    sent = next;
    // Replaces the address, so Back doesn't step through every pause in the typing.
    location.replace(issuesHref({ ...filter, q: next }));
  }

  function onkeydown(event: KeyboardEvent) {
    if (!isPageKey(event, "/")) return;
    event.preventDefault(); // Or the "/" would be typed into the box
    input.focus();
    input.select();
  }
</script>

<svelte:window {onkeydown} />

<form
  class="relative mb-3"
  role="search"
  onsubmit={(event) => {
    event.preventDefault();
    search();
  }}
>
  <input
    type="search"
    class={[inputClass, "pr-16 [&::-webkit-search-cancel-button]:hidden"]}
    aria-label="Search issues"
    aria-keyshortcuts="/"
    placeholder="Search titles and descriptions"
    bind:this={input}
    bind:value={text}
    oninput={() => {
      clearTimeout(timer);
      timer = setTimeout(search, DELAY_MS);
    }}
  />
  {#if text}
    <button
      type="button"
      class="absolute inset-y-1 right-1 rounded-sm px-2 text-xs text-muted hover:bg-hover hover:text-ink"
      aria-label="Clear search"
      onclick={() => {
        text = "";
        search();
        input.focus();
      }}>Clear</button
    >
  {/if}
</form>
