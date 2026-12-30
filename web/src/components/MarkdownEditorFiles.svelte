<script lang="ts">
  // Below the text: the files that the text doesn't show, and the uploads.
  import type { Draft, Upload } from "../lib/drafts.svelte";
  import type { Attachment } from "../lib/types";
  import { linkButtonClass } from "./IssueListShared";
  import { cancelUpload } from "./MarkdownEditorUploads";

  interface Props {
    draft: Draft;
    /** Those of the draft that the text doesn't show. */
    files: readonly Attachment[];
    add: (files: File[]) => void;
    retry: (entry: Upload) => void;
    /** A button that had the focus is gone. */
    onGone: () => void;
  }
  let { draft, files, add, retry, onGone }: Props = $props();

  const busy = $derived(draft.busy);
  const uploads = $derived(draft.uploads);
  const uploading = $derived(uploads.some((u) => !u.error));
  let fileInput: HTMLInputElement;

  // An upload goes on when the user opens another page of the board, but not when the tab closes.
  function onbeforeunload(event: BeforeUnloadEvent) {
    if (uploading) event.preventDefault();
  }

  // The API can't delete a draft. The server clears old ones when it starts.
  function remove(id: number) {
    draft.removeFile(id);
    onGone();
  }

  function cancel(entry: Upload) {
    cancelUpload(draft, entry);
    onGone();
  }

  function size(bytes: number): string {
    if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
    return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  }
</script>

<svelte:window {onbeforeunload} />

{#if files.length || uploads.length}
  <ul class="border-t border-line text-xs" aria-label="Files to post">
    {#each files as file (file.id)}
      <li class="flex items-center gap-2 px-3 py-1.5">
        {#if file.media_type === "image"}
          <img class="size-8 rounded-sm border border-line object-cover" src={file.url} alt="" />
        {/if}
        <a class="min-w-0 truncate text-accent hover:underline" href={file.url} target="_blank" rel="noreferrer">{file.filename}</a>
        <span class="whitespace-nowrap text-muted">{size(file.size_bytes)}</span>
        <button type="button" class={[linkButtonClass, "ml-auto"]} aria-label={`Remove ${file.filename}`} disabled={busy} onclick={() => remove(file.id)}>
          Remove
        </button>
      </li>
    {/each}
    {#each uploads as entry (entry.key)}
      <li class="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-1.5">
        <span class="min-w-0 truncate">{entry.file.name}</span>
        {#if entry.error}
          <span class="text-fail" role="alert">{entry.error}</span>
        {:else}
          <progress class="h-1.5 w-20 accent-accent" aria-label={`Uploading ${entry.file.name}`}></progress>
          <span class="text-muted">Uploading…</span>
        {/if}
        <span class="ml-auto flex gap-3">
          {#if entry.error && entry.canRetry}
            <button type="button" class={linkButtonClass} aria-label={`Retry ${entry.file.name}`} onclick={() => retry(entry)}>
              Retry
            </button>
          {/if}
          <button type="button" class={linkButtonClass} aria-label={`Remove ${entry.file.name}`} onclick={() => cancel(entry)}>
            Remove
          </button>
        </span>
      </li>
    {/each}
  </ul>
{/if}

<div class="flex flex-wrap items-center gap-x-3 border-t border-line px-3 py-1.5 text-xs text-muted">
  <input
    class="hidden"
    type="file"
    multiple
    aria-label="Choose files"
    bind:this={fileInput}
    onchange={() => {
      add(Array.from(fileInput.files ?? []));
      fileInput.value = ""; // So the same file can be chosen again.
    }}
  />
  <button type="button" class={linkButtonClass} disabled={busy} onclick={() => fileInput.click()}>Add files</button>
  <span aria-live="polite">
    {#if uploading}
      You can post when the upload is done.
    {:else if uploads.length}
      Retry or remove the failed files before you post.
    {:else}
      Or drop them here, or paste a screenshot.
    {/if}
  </span>
</div>
