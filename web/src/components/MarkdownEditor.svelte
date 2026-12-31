<script lang="ts" module>
  import type { Snippet } from "svelte";
  import type { Draft, Upload } from "../lib/drafts.svelte";
  import type { Attachment } from "../lib/types";
  import type { Edit } from "./MarkdownEditorEdits";
  import type { UploadTarget } from "./MarkdownEditorUploads";

  /** What a list of suggestions needs to know. */
  export interface EditorCursor {
    field: HTMLTextAreaElement;
    text: string;
    start: number;
    end: number;
    /** True while an input method, such as Korean, is still putting a character together. */
    composing: boolean;
  }

  export interface MarkdownEditorProps {
    /** Holds the text and the files. Don't post while it has `uploads`, and post its `snapshot`. Must not change. */
    draft: Draft;
    /** The accessible name of the text field. */
    label: string;
    placeholder?: string;
    /** Files that the text can refer to, for the preview. Those of the draft are added. */
    attachments?: readonly Attachment[];
    /** Where files go. Without it, the editor takes no files. */
    uploads?: UploadTarget;
    /** The project that `#42` in the text belongs to, for suggestions and the preview. */
    projectId?: number;
    projectSlug?: string;
    /** Exact `upload:N` -> object URL map for previewing staged images before upload. */
    localImages?: ReadonlyMap<string, string>;
    /** Ctrl+Enter. The parent checks whether it can post. */
    onSubmit?: () => void;
    /** Gets each key in the text field first. After preventDefault, the editor does nothing with it. */
    onKey?: (event: KeyboardEvent) => void;
    /** After each change of the text or the selection. Use the exported `edit` to change the text. */
    onCursor?: (cursor: EditorCursor) => void;
    /** Shown over the text field, which is the box that it is positioned in. */
    overlay?: Snippet;
    /** Between the text and the files. */
    children?: Snippet;
  }
</script>

<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { cachedFileLimit, fileLimit } from "../lib/api";
  import { swapped } from "../lib/drafts.svelte";
  import { picturesIn } from "../lib/markdown";
  import { playback } from "../lib/playback.svelte";
  import { showToast } from "../lib/toast.svelte";
  import IssueRefSuggest from "./IssueRefSuggest.svelte";
  import MarkdownEditorFiles from "./MarkdownEditorFiles.svelte";
  import MarkdownEditorTabs from "./MarkdownEditorTabs.svelte";
  import MarkdownEditorToolbar from "./MarkdownEditorToolbar.svelte";
  import { enterEdit, insertEdit, swapEdit, toolEdit, type Tool } from "./MarkdownEditorEdits";
  import { applyEdit, applyQuietly, insertAtCursor, isVisit } from "./MarkdownEditorField";
  import { redoPast, undoPast } from "./MarkdownEditorUndo";
  import { addressOf, isPicture, plain, startUpload } from "./MarkdownEditorUploads";
  import MarkdownView from "./MarkdownView.svelte";

  let {
    draft,
    label,
    placeholder = "",
    attachments = [],
    uploads,
    projectId,
    projectSlug,
    localImages,
    onSubmit,
    onKey,
    onCursor,
    overlay,
    children,
  }: MarkdownEditorProps = $props();

  const SHORTCUTS: Record<string, Tool> = { b: "bold", i: "italic", e: "code", k: "link" };
  const uid = $props.id();
  let textarea: HTMLTextAreaElement;
  let suggest: IssueRefSuggest | undefined;
  let preview = $state(false);
  let composing = false;
  let shift = false;
  let dragDepth = $state(0);
  let useField = () => {};

  const shown = $derived(picturesIn(draft.textWith(() => "")));
  const listed = $derived(draft.files.filter((f) => f.media_type !== "image" || !shown.has(addressOf(uploads, f))));
  const selected = () => ({ text: textarea.value, start: textarea.selectionStart, end: textarea.selectionEnd });

  /** Changes the text as the user would, so that undo works, and puts the cursor there. */
  export function edit(change: Edit) {
    if (!draft.busy) applyEdit(textarea, change);
  }
  export function focus() {
    textarea.focus();
  }

  // Uploads that ended while no text field showed this draft. There is no undo history to keep yet.
  untrack(() => {
    let text = draft.text;
    for (const [mark, picture] of draft.finished) text = swapped(text, mark, picture);
    if (text !== draft.text) draft.text = text;
  });

  $effect(() => {
    const field = playback.registerField((inserted) => {
      if (!draft.busy) insertAtCursor(textarea, inserted);
    });
    useField = field.use;
    return field.remove;
  });

  $effect(() => {
    if (draft.finished.size) untrack(swapPlaceholders);
  });

  $effect(() => {
    if (preview) suggest?.dismiss();
  });

  /** Replaces the placeholders of uploads that are over, unless that would disturb an input method. */
  function swapPlaceholders() {
    if (composing || draft.busy) return;
    for (const [mark, picture] of draft.finished) {
      for (let change; (change = swapEdit(selected(), mark, picture)); ) {
        if (!applyQuietly(textarea, change)) return; // For example behind a dialog. The next focus tries again.
      }
    }
  }

  function onfocus() {
    if (isVisit()) return;
    preview = false; // Only a script can focus the field during a preview, to lead the user to it.
    useField();
    swapPlaceholders();
    tellCursor();
  }

  function onblur() {
    suggest?.dismiss();
  }

  // Files

  function addFiles(files: Iterable<File>, at?: number) {
    if (draft.busy || !uploads) return;
    const marks: string[] = [];
    for (const file of files) {
      const entry = startUpload(draft, uploads, file, at !== undefined && isPicture(file));
      if (entry.placeholder) marks.push(entry.placeholder);
    }
    if (at === undefined || !marks.length) return;
    (preview ? applyQuietly : applyEdit)(textarea, insertEdit(selected(), at, marks.join("\n")));
  }

  function retry(entry: Upload) {
    draft.uploads = draft.uploads.filter((u) => u.key !== entry.key);
    addFiles([entry.file], entry.placeholder ? textarea.selectionEnd : undefined);
    if (!preview) textarea.focus();
  }

  function refuse() {
    showToast("Files can't be added here. Add them to a comment instead.");
  }

  function onpaste(event: ClipboardEvent) {
    const data = event.clipboardData;
    // Office programs add a picture of the copied text, so text comes first.
    if (!data?.files.length || data.getData("text/plain")) return;
    event.preventDefault();
    if (uploads) addFiles(Array.from(data.files, named), textarea.selectionEnd);
    else refuse();
  }

  /** Browsers call every pasted screenshot "image.png". */
  function named(file: File): File {
    if (file.name !== "image.png") return file;
    const now = new Date();
    const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
    const stamp = local.toISOString().slice(0, 19).replace("T", "-").replaceAll(":", "");
    return new File([file], `screenshot-${stamp}.png`, { type: file.type });
  }

  const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes("Files") ?? false;

  function ondragover(event: DragEvent) {
    if (!hasFiles(event)) return;
    event.preventDefault();
    event.stopPropagation(); // Keep desktop WebView2 drop listeners from overriding dropEffect.
    if (event.dataTransfer) event.dataTransfer.dropEffect = "copy";
  }

  let pendingOversizeAt: number | null = null;

  function toLocalMarkdownLink(osPath: string): string {
    const normalized = osPath.replaceAll("\\", "/");
    const name = normalized.split("/").pop() || osPath;
    const encoded = encodeURI(normalized).replaceAll("(", "%28").replaceAll(")", "%29");
    return `[${name.replaceAll("[", "\\[").replaceAll("]", "\\]")}](local:///${encoded})`;
  }

  $effect(() => {
    function onOversizePaths(event: Event) {
      if (pendingOversizeAt === null) return;
      const at = pendingOversizeAt;
      pendingOversizeAt = null;
      const paths = (event as CustomEvent<string[]>).detail;
      if (!Array.isArray(paths) || !paths.length) return;
      const links = paths.map(toLocalMarkdownLink).join("\n");
      (preview ? applyQuietly : applyEdit)(textarea, insertEdit(selected(), at, links));
      showToast(
        paths.length === 1
          ? "Oversize file linked locally (not copied to Ilgampan data folder)."
          : `${paths.length} oversize files linked locally (not copied to Ilgampan data folder).`,
      );
    }
    window.addEventListener("ilgampan:oversize-paths", onOversizePaths);
    return () => window.removeEventListener("ilgampan:oversize-paths", onOversizePaths);
  });

  function installWailsDropHook() {
    const w = window as {
      _wails?: { handlePlatformFileDrop?: (files: string[], x: number, y: number) => void };
      chrome?: { webview?: { postMessage?: (msg: string) => void } };
    };
    w._wails ??= {};
    w._wails.handlePlatformFileDrop = (files: string[]) => {
      window.dispatchEvent(new CustomEvent("ilgampan:oversize-paths", { detail: files }));
    };
    w.chrome?.webview?.postMessage?.("wails:runtime:ready");
  }

  onMount(() => {
    void fileLimit();
  });

  function ondrop(event: DragEvent) {
    dragDepth = 0;
    if (!hasFiles(event)) return;
    event.preventDefault(); // Otherwise the browser would leave the page to show the file.
    event.stopPropagation();
    if (!uploads) return refuse();
    const place = document.caretPositionFromPoint?.(event.clientX, event.clientY);
    const at = place?.offsetNode === textarea ? place.offset : textarea.selectionEnd;
    const dropped = Array.from(event.dataTransfer!.files);

    const wv = (
      window as {
        chrome?: { webview?: { postMessageWithAdditionalObjects?: (msg: string, objs: unknown[]) => void } };
      }
    ).chrome?.webview;
    const limit = cachedFileLimit();
    if (wv?.postMessageWithAdditionalObjects && limit !== undefined) {
      const normal: File[] = [];
      const oversize: File[] = [];
      for (const f of dropped) {
        if (f.size > limit) oversize.push(f);
        else normal.push(f);
      }
      if (oversize.length) {
        if (normal.length) addFiles(normal, at);
        pendingOversizeAt = at;
        installWailsDropHook();
        wv.postMessageWithAdditionalObjects("file:drop:0:0", oversize);
        return;
      }
    }
    addFiles(dropped, at);
  }

  // Keys

  function onkeydown(event: KeyboardEvent) {
    shift = event.shiftKey;
    suggest?.handleKey(event);
    if (!event.defaultPrevented) onKey?.(event);
    if (event.defaultPrevented || event.isComposing || composing || !(event.ctrlKey || event.metaKey)) return;
    if (event.shiftKey || event.altKey) return;
    // With a Korean keyboard switched on, `key` may not be a Latin letter, so go by the key's place.
    const letter = /^[a-z]$/i.test(event.key) ? event.key.toLowerCase() : event.code.replace(/^Key/, "").toLowerCase();
    if (!Object.hasOwn(SHORTCUTS, letter)) return;
    event.preventDefault();
    use(SHORTCUTS[letter]);
  }

  /** Also works in the tabs. Not in the list of files, where Enter belongs to the buttons. */
  function onSubmitKey(event: KeyboardEvent) {
    if (!onSubmit || event.defaultPrevented || event.isComposing || composing) return;
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey)) return;
    event.preventDefault();
    onSubmit();
  }

  const use = (tool: Tool) => edit(toolEdit(tool, selected()));

  // Not keydown: when Enter ends a Korean syllable, only this event tells that a line break follows.
  function onbeforeinput(event: InputEvent) {
    if (event.inputType !== "insertLineBreak" || event.isComposing || composing || shift || draft.busy) return;
    const change = enterEdit(selected());
    if (!change) return;
    event.preventDefault();
    applyEdit(textarea, change);
  }

  function oninput(event: Event) {
    const type = (event as InputEvent).inputType;
    if (type === "historyUndo") undoPast(textarea, draft.finished);
    if (type === "historyRedo") redoPast(textarea, draft.finished);
    tellCursor();
  }

  function oncompositionstart() {
    composing = true;
    suggest?.dismiss();
  }

  function oncompositionend() {
    composing = false;
    tellCursor();
    // The next syllable may start at once.
    setTimeout(() => textarea && swapPlaceholders(), 300);
  }

  function tellCursor() {
    if (!textarea || document.activeElement !== textarea || preview) return;
    const cursor: EditorCursor = { field: textarea, ...selected(), composing };
    suggest?.handleCursor(cursor);
    onCursor?.(cursor);
  }
  onMount(() => {
    document.addEventListener("selectionchange", tellCursor);
    return () => document.removeEventListener("selectionchange", tellCursor);
  });
</script>

<div
  class={["w-full rounded-md border bg-canvas", dragDepth > 0 ? "border-accent bg-accent-soft" : "border-control"]}
  role="group"
  aria-label={uploads ? `${label} and files` : `${label}, with preview`}
  ondragenter={(event) => hasFiles(event) && dragDepth++}
  ondragleave={(event) => hasFiles(event) && (dragDepth = Math.max(0, dragDepth - 1))}
  {ondragover}
  {ondrop}
>
  <div role="presentation" onkeydown={onSubmitKey}>
    <div class="flex flex-wrap items-center justify-between gap-x-3 rounded-t-md border-b border-line bg-surface px-1.5 py-1">
      <MarkdownEditorTabs id={uid} bind:preview onWrite={() => textarea.focus({ preventScroll: true })} />
      <!-- It keeps its place, so that the text doesn't move. -->
      <div class={[preview && "invisible"]}><MarkdownEditorToolbar disabled={draft.busy} {use} /></div>
    </div>

    <!-- The preview covers the text field, which keeps its size, cursor, scroll position and undo history. -->
    <div class="relative grid">
      <div class="[grid-area:1/1]" id="{uid}-write" role="tabpanel" aria-labelledby="{uid}-write-tab" aria-hidden={preview}>
        <textarea
          class="block min-h-24 w-full resize-y bg-transparent px-3 py-2"
          aria-label={label}
          {placeholder}
          readonly={draft.busy}
          bind:value={draft.text}
          data-draft={draft.key}
          bind:this={textarea}
          tabindex={preview ? -1 : 0}
          {onfocus}
          {onblur}
          {onpaste}
          {onkeydown}
          {onbeforeinput}
          {oninput}
          {oncompositionstart}
          {oncompositionend}
        ></textarea>
      </div>
      {#if preview}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex (as for any panel of a tab) -->
        <div class="z-[1] min-w-0 bg-canvas px-3 py-2 [grid-area:1/1]" id="{uid}-preview" role="tabpanel" aria-labelledby="{uid}-preview-tab" tabindex="0">
          {#if draft.text.trim()}
            <MarkdownView
              text={draft.textWith((upload) => `Uploading ${plain(upload.file.name)}…`)}
              attachments={[...attachments, ...draft.files]}
              {localImages}
              {projectId}
              {projectSlug}
            />
          {:else}
            <p class="text-muted">Nothing to preview.</p>
          {/if}
        </div>
      {/if}
      <IssueRefSuggest bind:this={suggest} {projectId} onSelect={edit} />
      {@render overlay?.()}
    </div>
  </div>

  {@render children?.()}
  {#if uploads}
    <MarkdownEditorFiles {draft} files={listed} add={(files) => addFiles(files)} {retry} onGone={() => preview || textarea.focus()} />
  {/if}
</div>
