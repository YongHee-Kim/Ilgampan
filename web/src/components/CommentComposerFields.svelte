<script lang="ts">
  // The editor for a comment or an answer that is kept in this browser until it is posted.
  import { onMount } from "svelte";
  import { uploadAttachment } from "../lib/api";
  import type { Draft } from "../lib/drafts.svelte";
  import type { Attachment } from "../lib/types";
  import { linkButtonClass } from "./IssueListShared";
  import MarkdownEditor from "./MarkdownEditor.svelte";
  import type { UploadTarget } from "./MarkdownEditorUploads";

  interface Props {
    /** Holds the text and the files, and keeps them. Don't post while it has `uploads`. Must not change. */
    draft: Draft;
    /** The accessible name of the text field. */
    label: string;
    placeholder?: string;
    /** The project that `#42` in the text belongs to. */
    projectId?: number;
    projectSlug?: string;
    /** Of the whole issue, for the preview. */
    attachments?: readonly Attachment[];
    /** Ctrl+Enter. The parent checks whether it can post. */
    onSubmit?: () => void;
  }
  let { draft, label, placeholder = "", projectId, projectSlug, attachments = [], onSubmit }: Props = $props();

  let editor: MarkdownEditor;
  const uploads: UploadTarget = {
    send: (file, signal) => uploadAttachment(draft.issueId, file, { draft: true }, signal),
  };

  // A draft from an earlier visit may have files that the server has deleted since.
  onMount(() => void draft.checkFiles());
</script>

<MarkdownEditor
  bind:this={editor}
  {draft}
  {label}
  {placeholder}
  {attachments}
  {uploads}
  {projectId}
  {projectSlug}
  {onSubmit}
>
  {#if draft.lost.length}
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-3 py-1.5 text-xs">
      <p class="min-w-0 flex-1 break-words" role="alert">
        <span class="font-medium text-fail">No longer on the board: {draft.lost.join(", ")}.</span>
        Unposted files are deleted after 24 hours. Your text is still here. Add the files again if you need them.
      </p>
      <button type="button" class={linkButtonClass} onclick={() => ((draft.lost = []), editor.focus())}>Dismiss</button>
    </div>
  {/if}
  {#if !draft.kept}
    <p class="border-t border-line px-3 py-1.5 text-xs text-fail" role="status">
      This browser can't store drafts. Post before you close or reload this page.
    </p>
  {/if}
</MarkdownEditor>
