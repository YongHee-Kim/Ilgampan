<script lang="ts">
  import { ApiError, deleteIssue } from "../lib/api";
  import type { IssueDetail } from "../lib/types";
  import { buttonClass, dangerClass, plural } from "./IssueListShared";

  interface Props {
    issue: IssueDetail;
    onDeleted: () => void;
    onCancel: () => void;
  }
  let { issue, onDeleted, onCancel }: Props = $props();

  const uid = $props.id();
  let dialog: HTMLDialogElement;
  let error = $state("");
  let deleting = $state(false);

  const counts = $derived(
    [
      issue.comment_count > 0 && plural(issue.comment_count, "comment"),
      issue.attachment_count > 0 && plural(issue.attachment_count, "file"),
    ].filter((x): x is string => Boolean(x)),
  );

  async function confirm() {
    if (deleting) return;
    deleting = true;
    error = "";
    try {
      await deleteIssue(issue.id);
      onDeleted();
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The issue couldn't be deleted.";
      deleting = false;
    }
  }
</script>

<!-- Closing it, rather than just removing it, puts the focus back on the button that opened it. -->
<dialog
  class="m-auto w-96 max-w-[calc(100vw-2rem)] rounded-md border border-line bg-canvas p-4 text-ink shadow-lg backdrop:bg-black/50"
  aria-labelledby="{uid}-title"
  aria-describedby="{uid}-text"
  bind:this={dialog}
  oncancel={(event) => deleting && event.preventDefault()}
  onclose={onCancel}
  {@attach (el) => el.showModal()}
>
  <h2 id="{uid}-title" class="mb-3 text-base font-semibold break-words">
    Delete <span class="rounded bg-surface px-1 py-0.5 font-mono text-muted">#{issue.number}</span> <span class="rounded bg-accent-soft px-1.5 py-0.5 text-ink">{issue.title}</span>?
  </h2>
  <div id="{uid}-text" class="mb-4 space-y-2">
    <p>
      {#if counts.length}
        This also deletes its{" "}
        {#each counts as part, i (part)}
          {#if i > 0}{" and "}{/if}<strong class="font-semibold text-ink">{part}</strong>
        {/each}.
      {:else}
        The issue has no comments or files.
      {/if}
    </p>
    <p class="rounded-md border border-fail/40 bg-fail-soft px-3 py-2 text-xs font-medium text-fail">
      Warning: You can't undo this.
    </p>
  </div>
  {#if error}<p class="mb-3 text-fail" role="alert">{error}</p>{/if}
  <div class="flex justify-end gap-2">
    <button type="button" class={buttonClass} disabled={deleting} onclick={() => dialog.close()}>Cancel</button>
    <button type="button" class={dangerClass} disabled={deleting} onclick={confirm}>{deleting ? "Deleting…" : "Delete issue"}</button>
  </div>
</dialog>
