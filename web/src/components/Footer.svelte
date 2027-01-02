<script lang="ts">
  // The version, its release notes and updates, at the end of every page.
  import { boardUpdate } from "../lib/board-update.svelte";
  import { linkButtonClass } from "./IssueListShared";

  interface Props {
    /** Tests give their own. */
    update?: typeof boardUpdate;
  }
  let { update = boardUpdate }: Props = $props();

  const status = $derived(update.status);
  $effect(() => void update.load());
</script>

<footer class="mt-8 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-line pt-3 text-xs text-muted">
  {#if status}
    <span>Ilgampan {status.can_update ? status.version : "(built on this PC)"}</span>
    <a class="text-accent hover:underline" href={update.notesUrl} target="_blank" rel="noreferrer">Release notes</a>
    {#if status.can_update}
      {#if update.busy}
        <span role="status">
          {status.state === "restarting" ? `Restarting with ${status.latest}…` : `Downloading ${status.latest}… ${update.percent}%`}
        </span>
      {:else if status.available}
        <button type="button" class={linkButtonClass} onclick={() => update.install()}>Update to {status.latest} and restart</button>
      {:else}
        <button type="button" class={linkButtonClass} disabled={update.checking} onclick={() => update.check()}>
          {update.checking ? "Checking…" : "Check for updates"}
        </button>
        {#if update.checked}
          <span role="status">{status.latest ? "You have the latest version." : "There is no release yet."}</span>
        {/if}
      {/if}
      {#if update.error}<span class="text-fail" role="alert">{update.error}</span>{/if}
    {/if}
  {/if}
</footer>
