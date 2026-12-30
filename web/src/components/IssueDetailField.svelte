<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import { ApiError, uploadAttachment } from "../lib/api";
  import { temporaryDraft, type Draft } from "../lib/drafts.svelte";
  import type { Attachment } from "../lib/types";
  import { buttonClass, inputClass, linkButtonClass, primaryClass } from "./IssueListShared";
  import MarkdownEditor from "./MarkdownEditor.svelte";
  import { cancelUpload, type UploadTarget } from "./MarkdownEditorUploads";

  interface Props {
    /** In lower case, such as "title". */
    name: string;
    value: string;
    /** Markdown, with the full editor. */
    multiline?: boolean;
    /** Of the whole issue, for the preview. */
    attachments?: readonly Attachment[];
    /** The issue that new files go to. Without it, the editor takes no files. */
    issueId?: number;
    /** The project that `#42` in the text belongs to. */
    projectId?: number;
    projectSlug?: string;
    /** It may not be empty, unless files are added. */
    required?: boolean;
    /** False if the parent has a button of its own, which calls `edit`. */
    button?: boolean;
    /** True while it is being edited. Only for reading. */
    editing?: boolean;
    /** With an `issueId`, `files` has the ids of the drafts to claim. */
    save: (value: string, files?: number[]) => Promise<void>;
    /** The value when it isn't being edited. */
    children: Snippet;
  }
  let {
    name,
    value,
    multiline = false,
    attachments = [],
    issueId,
    projectId,
    projectSlug,
    required = false,
    button = true,
    editing = $bindable(false),
    save,
    children,
  }: Props = $props();

  // A copy, so that a live update can't change what is being typed.
  let draft = $state.raw<Draft | null>(null);
  let error = $state("");
  const saving = $derived(draft?.busy ?? false);
  const missing = $derived(required && !draft?.text.trim() && !draft?.files.length);
  const canSave = $derived(!saving && !missing && !draft?.uploads.length);
  let editor = $state<MarkdownEditor>();
  let editButton = $state<HTMLButtonElement>();
  let opener: HTMLElement | undefined;

  const uploads = $derived<UploadTarget | undefined>(
    issueId === undefined
      ? undefined
      : { send: (file, signal) => uploadAttachment(issueId, file, { draft: true }, signal) },
  );

  /** Starts editing. `from` gets the focus back at the end. */
  export function edit(from?: HTMLElement) {
    if (draft) return;
    opener = from;
    draft = temporaryDraft(value);
    editing = true;
  }

  async function close() {
    for (const upload of draft?.uploads ?? []) cancelUpload(draft!, upload);
    draft = null;
    editing = false;
    error = "";
    await tick();
    (opener ?? editButton)?.focus();
  }

  async function submit() {
    if (!draft || !canSave) return;
    const current = draft;
    const { text, files } = current.snapshot;
    // A save whose reply was lost may have claimed some of them already.
    const added = files.map((f) => f.id).filter((id) => !attachments.some((a) => a.id === id));
    if (text === value && !added.length) return close();
    current.busy = true;
    error = "";
    try {
      await (uploads ? save(text, added) : save(text));
      await close();
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The change couldn't be saved.";
      if (err instanceof ApiError && err.status === 400 && (await current.checkFiles())) {
        error = `Not saved, because the board no longer has ${current.lost.join(", ")}. Check the text and save it again.`;
      }
    } finally {
      current.busy = false;
    }
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing || event.defaultPrevented) return;
    const unchanged = draft?.text === value && !draft.files.length && !draft.uploads.length;
    if (event.key === "Escape" && !saving && (!multiline || unchanged)) {
      // Escape never throws away a changed description.
      event.preventDefault();
      void close();
    } else if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      event.preventDefault();
      void submit();
    }
  }
</script>

{#if draft}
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
        <MarkdownEditor
          bind:this={editor}
          {draft}
          label={`New ${name}`}
          {attachments}
          {uploads}
          {projectId}
          {projectSlug}
          onSubmit={submit}
        />
      </div>
    {:else}
      <input
        class={inputClass}
        aria-label={`New ${name}`}
        readonly={saving}
        bind:value={draft.text}
        {onkeydown}
        {@attach (el) => el.focus()}
      />
    {/if}
    {#if error}<p class="text-fail" role="alert">{error}</p>{/if}
    <div class="flex gap-2">
      <button class={primaryClass} disabled={!canSave}>{saving ? "Saving…" : "Save"}</button>
      <button type="button" class={buttonClass} disabled={saving} onclick={close}>Cancel</button>
    </div>
  </form>
{:else if button}
  <div class="flex min-w-0 items-start gap-2">
    <div class="min-w-0">{@render children()}</div>
    <button
      type="button"
      class={[linkButtonClass, "shrink-0 text-xs leading-5"]}
      aria-label={`Edit ${name}`}
      bind:this={editButton}
      onclick={() => edit()}>Edit</button
    >
  </div>
{:else}
  {@render children()}
{/if}
