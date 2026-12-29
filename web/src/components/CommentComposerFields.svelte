<script lang="ts" module>
  import type { Draft, Upload } from "../lib/drafts.svelte";

  export interface ComposerFieldsProps {
    /** Holds the text and the files, and keeps them. Don't post while it has `uploads`. Must not change. */
    draft: Draft;
    /** The accessible name of the text field. */
    label: string;
    placeholder?: string;
    /** Ctrl+Enter. The parent checks whether it can post. */
    onSubmit?: () => void;
  }

  let nextKey = 1;

  /** Puts text at the cursor, with spaces around it, and returns the new value. */
  export function insertAtCursor(field: HTMLTextAreaElement, inserted: string): string {
    const at = field.selectionEnd;
    const before = /\S$/.test(field.value.slice(0, at)) ? " " : "";
    const after = /^\s/.test(field.value.slice(at)) ? "" : " ";
    field.setRangeText(before + inserted + after, at, at, "end");
    return field.value;
  }
</script>

<script lang="ts">
  import { onMount } from "svelte";
  import { ApiError, uploadAttachment } from "../lib/api";
  import { playback } from "../lib/playback.svelte";
  import { linkButtonClass } from "./IssueListShared";

  let { draft, label, placeholder = "", onSubmit }: ComposerFieldsProps = $props();

  const busy = $derived(draft.busy);
  const uploads = $derived(draft.uploads);
  let dragDepth = $state(0);
  let textarea: HTMLTextAreaElement;
  let fileInput: HTMLInputElement;
  let useField = () => {};

  const uploading = $derived(uploads.some((u) => !u.error));

  $effect(() => {
    const field = playback.registerField((inserted) => {
      if (!draft.busy) draft.text = insertAtCursor(textarea, inserted);
    });
    useField = field.use;
    return field.remove;
  });

  // A draft from an earlier visit may have files that the server has deleted since.
  onMount(() => void draft.checkFiles());

  // An upload goes on when the user opens another page of the board, but not when the tab closes.
  function onbeforeunload(event: BeforeUnloadEvent) {
    if (uploading) event.preventDefault();
  }

  function addFiles(files: Iterable<File>) {
    if (busy) return;
    for (const file of files) {
      const entry = { key: nextKey++, file, error: "", canRetry: true, abort: new AbortController() };
      draft.uploads = [...draft.uploads, entry];
      void send(entry);
    }
  }

  async function send(entry: Upload) {
    try {
      const attachment = await uploadAttachment(draft.issueId, entry.file, { draft: true }, entry.abort.signal);
      if (entry.abort.signal.aborted) return;
      draft.addFile(attachment);
      draft.uploads = draft.uploads.filter((u) => u.key !== entry.key);
    } catch (err) {
      if (entry.abort.signal.aborted) return;
      const known = err instanceof ApiError;
      replace(entry.key, {
        error: known ? err.message : "The upload failed.",
        canRetry: !(known && err.status === 413), // The same file would be too large again.
      });
    }
  }

  function replace(key: number, change: Partial<Upload>): Upload | undefined {
    draft.uploads = draft.uploads.map((u) => (u.key === key ? { ...u, ...change } : u));
    return draft.uploads.find((u) => u.key === key);
  }

  function retry(key: number) {
    const entry = replace(key, { error: "", abort: new AbortController() });
    if (entry) void send(entry);
    textarea.focus();
  }

  function cancel(entry: Upload) {
    entry.abort.abort();
    draft.uploads = draft.uploads.filter((u) => u.key !== entry.key);
    textarea.focus();
  }

  // The API can't delete a draft. The server clears old ones when it starts.
  function remove(id: number) {
    draft.removeFile(id);
    textarea.focus();
  }

  function onpaste(event: ClipboardEvent) {
    const data = event.clipboardData;
    // Office programs add a picture of the copied text, so text comes first.
    if (!data?.files.length || data.getData("text/plain")) return;
    event.preventDefault();
    addFiles(Array.from(data.files, named));
  }

  /** Browsers call every pasted screenshot "image.png". */
  function named(file: File): File {
    if (file.name !== "image.png") return file;
    const now = new Date();
    const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
    const stamp = local.toISOString().slice(0, 19).replace("T", "-").replaceAll(":", "");
    return new File([file], `screenshot-${stamp}.png`, { type: file.type });
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey) || event.isComposing) return;
    event.preventDefault();
    onSubmit?.();
  }

  const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes("Files") ?? false;

  function ondragover(event: DragEvent) {
    if (hasFiles(event)) event.preventDefault();
  }

  function ondrop(event: DragEvent) {
    dragDepth = 0;
    if (!hasFiles(event)) return;
    event.preventDefault();
    addFiles(event.dataTransfer!.files);
  }

  function size(bytes: number): string {
    if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
    return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  }
</script>

<svelte:window {onbeforeunload} />

<div
  class={["w-full rounded-md border bg-canvas", dragDepth > 0 ? "border-accent bg-accent-soft" : "border-control"]}
  role="group"
  aria-label={`${label} and files`}
  ondragenter={(event) => hasFiles(event) && dragDepth++}
  ondragleave={(event) => hasFiles(event) && (dragDepth = Math.max(0, dragDepth - 1))}
  {ondragover}
  {ondrop}
>
  <textarea
    class="block min-h-24 w-full resize-y rounded-t-md bg-transparent px-3 py-2"
    aria-label={label}
    {placeholder}
    readonly={busy}
    bind:value={draft.text}
    data-draft={draft.key}
    bind:this={textarea}
    onfocus={() => useField()}
    {onpaste}
    {onkeydown}
  ></textarea>

  {#if draft.files.length || uploads.length}
    <ul class="border-t border-line text-xs" aria-label="Files to post">
      {#each draft.files as file (file.id)}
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
              <button type="button" class={linkButtonClass} aria-label={`Retry ${entry.file.name}`} onclick={() => retry(entry.key)}>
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

  {#if draft.lost.length}
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-3 py-1.5 text-xs">
      <p class="min-w-0 flex-1 break-words" role="alert">
        <span class="font-medium text-fail">No longer on the board: {draft.lost.join(", ")}.</span>
        Unposted files are deleted after 24 hours. Your text is still here. Add the files again if you need them.
      </p>
      <button type="button" class={linkButtonClass} onclick={() => ((draft.lost = []), textarea.focus())}>Dismiss</button>
    </div>
  {/if}
  {#if !draft.kept}
    <p class="border-t border-line px-3 py-1.5 text-xs text-fail" role="status">
      This browser can't store drafts. Post before you close or reload this page.
    </p>
  {/if}

  <div class="flex flex-wrap items-center gap-x-3 border-t border-line px-3 py-1.5 text-xs text-muted">
    <input
      class="hidden"
      type="file"
      multiple
      aria-label="Choose files"
      bind:this={fileInput}
      onchange={() => {
        addFiles(Array.from(fileInput.files ?? []));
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
        Or drop them here, or paste a screenshot. Markdown works.
      {/if}
    </span>
  </div>
</div>
