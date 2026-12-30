<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import { ApiError } from "../lib/api";
  import { temporaryDraft, type Draft } from "../lib/drafts.svelte";
  import type { Attachment } from "../lib/types";
  import { buttonClass, inputClass, linkButtonClass, primaryClass } from "./IssueListShared";
  import MarkdownEditor from "./MarkdownEditor.svelte";

  interface Props {
    /** In lower case, such as "title". */
    name: string;
    value: string;
    /** Markdown, with the full editor. */
    multiline?: boolean;
    /** Of the whole issue, for the preview. */
    attachments?: readonly Attachment[];
    required?: boolean;
    hint?: string;
    save: (value: string) => Promise<void>;
    /** The value when it isn't being edited. */
    children: Snippet;
  }
  let { name, value, multiline = false, attachments = [], required = false, hint = "", save, children }: Props = $props();

  const uid = $props.id();
  // A copy, so that a live update can't change what is being typed.
  let draft = $state.raw<Draft | null>(null);
  let error = $state("");
  const saving = $derived(draft?.busy ?? false);
  let editor = $state<MarkdownEditor>();
  let editButton = $state<HTMLButtonElement>();

  async function close() {
    draft = null;
    error = "";
    await tick();
    editButton?.focus();
  }

  async function submit() {
    if (!draft || saving || (required && !draft.text.trim())) return;
    if (draft.text === value) return close();
    const current = draft;
    current.busy = true;
    error = "";
    try {
      await save(current.text);
      await close();
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The change couldn't be saved.";
    } finally {
      current.busy = false;
    }
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing || event.defaultPrevented) return;
    if (event.key === "Escape" && !saving && (!multiline || draft?.text === value)) {
      // Escape never throws away a changed description.
      event.preventDefault();
      void close();
    } else if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      event.preventDefault();
      void submit();
    }
  }
</script>

{#if !draft}
  <div class="flex min-w-0 items-start gap-2">
    <div class="min-w-0">{@render children()}</div>
    <button class={[linkButtonClass, "shrink-0 text-xs leading-5"]} aria-label={`Edit ${name}`} bind:this={editButton} onclick={() => (draft = temporaryDraft(value))}>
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
      <div role="presentation" {onkeydown} {@attach () => editor?.focus()}>
        <MarkdownEditor bind:this={editor} {draft} label={`New ${name}`} {attachments} onSubmit={submit} />
      </div>
    {:else}
      <input
        class={inputClass}
        aria-label={`New ${name}`}
        aria-describedby={hint ? `${uid}-hint` : undefined}
        readonly={saving}
        bind:value={draft.text}
        {onkeydown}
        {@attach (el) => el.focus()}
      />
    {/if}
    {#if hint}<p id="{uid}-hint" class="text-xs text-muted">{hint}</p>{/if}
    {#if error}<p class="text-fail" role="alert">{error}</p>{/if}
    <div class="flex gap-2">
      <button class={primaryClass} disabled={saving || (required && !draft.text.trim())}>{saving ? "Saving…" : "Save"}</button>
      <button type="button" class={buttonClass} disabled={saving} onclick={close}>Cancel</button>
    </div>
  </form>
{/if}
