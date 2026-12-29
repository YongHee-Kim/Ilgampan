<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import { ApiError } from "../lib/api";
  import { buttonClass, inputClass, linkButtonClass, primaryClass } from "./IssueListShared";

  interface Props {
    /** In lower case, such as "title". */
    name: string;
    value: string;
    multiline?: boolean;
    required?: boolean;
    hint?: string;
    save: (value: string) => Promise<void>;
    /** The value when it isn't being edited. */
    children: Snippet;
  }
  let { name, value, multiline = false, required = false, hint = "", save, children }: Props = $props();

  const uid = $props.id();
  // A copy, so that a live update can't change what is being typed.
  let draft = $state<string | null>(null);
  let error = $state("");
  let saving = $state(false);
  let editButton = $state<HTMLButtonElement>();

  async function close() {
    draft = null;
    error = "";
    await tick();
    editButton?.focus();
  }

  async function submit() {
    if (draft === null || saving || (required && !draft.trim())) return;
    if (draft === value) return close();
    saving = true;
    error = "";
    try {
      await save(draft);
      await close();
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The change couldn't be saved.";
    } finally {
      saving = false;
    }
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (event.key === "Escape" && !saving && (!multiline || draft === value)) {
      // Escape never throws away a changed description.
      event.preventDefault();
      void close();
    } else if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      event.preventDefault();
      void submit();
    }
  }
</script>

{#if draft === null}
  <div class="flex min-w-0 items-start gap-2">
    <div class="min-w-0">{@render children()}</div>
    <button class={[linkButtonClass, "shrink-0 text-xs leading-5"]} aria-label={`Edit ${name}`} bind:this={editButton} onclick={() => (draft = value)}>
      Edit
    </button>
  </div>
{:else}
  <form
    class="flex w-full flex-col gap-2"
    aria-label={`Edit ${name}`}
    onsubmit={(event) => {
      event.preventDefault();
      void submit();
    }}
  >
    {#if multiline}
      <textarea
        class={[inputClass, "min-h-32"]}
        aria-label={`New ${name}`}
        readonly={saving}
        bind:value={draft}
        {onkeydown}
        {@attach (el) => el.focus()}
      ></textarea>
    {:else}
      <input
        class={inputClass}
        aria-label={`New ${name}`}
        aria-describedby={hint ? `${uid}-hint` : undefined}
        readonly={saving}
        bind:value={draft}
        {onkeydown}
        {@attach (el) => el.focus()}
      />
    {/if}
    {#if hint}<p id="{uid}-hint" class="text-xs text-muted">{hint}</p>{/if}
    {#if error}<p class="text-fail" role="alert">{error}</p>{/if}
    <div class="flex gap-2">
      <button class={primaryClass} disabled={saving || (required && !draft.trim())}>{saving ? "Saving…" : "Save"}</button>
      <button type="button" class={buttonClass} disabled={saving} onclick={close}>Cancel</button>
    </div>
  </form>
{/if}
