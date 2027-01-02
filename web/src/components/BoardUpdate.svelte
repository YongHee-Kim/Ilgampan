<script lang="ts">
  import { boardUpdate } from "../lib/board-update.svelte";
  import { buttonClass, primaryClass } from "./IssueListShared";

  interface Props {
    /** Tests give their own. */
    update?: typeof boardUpdate;
  }
  let { update = boardUpdate }: Props = $props();

  const uid = $props.id();
  const status = $derived(update.status);
  $effect(() => void update.load());
</script>

<section class="rounded-md border border-line bg-surface p-4" aria-labelledby="{uid}-heading">
  <h2 id="{uid}-heading" class="mb-3 font-semibold">Version &amp; Updates</h2>
  {#if status}
    <p class="mb-3 text-xs">
      <span class="text-muted">This version:</span>
      {status.can_update ? status.version : "built on this PC"}
    </p>

    {#if !status.can_update}
      <p class="text-xs text-muted">This copy isn't replaced by updates. To update it, get the new code and build it again.</p>
    {:else if update.busy}
      <div role="status">
        {#if status.state === "restarting"}
          <p>Restarting with {status.latest}…</p>
        {:else}
          <p class="mb-1.5">Downloading {status.latest}…</p>
          <div class="h-2 w-full overflow-hidden rounded-full bg-hover">
            <div class="h-full bg-accent transition-[width] duration-150" style="width: {update.percent}%"></div>
          </div>
        {/if}
      </div>
    {:else}
      {#if status.available}
        <p class="mb-3" role="status">
          {status.latest} is available.
          {#if status.notes_url}
            <a class="text-accent hover:underline" href={status.notes_url} target="_blank" rel="noreferrer">What's new</a>
          {/if}
        </p>
      {:else if update.checked}
        <p class="mb-3 text-muted" role="status">{status.latest ? "You have the latest version." : "There is no release yet."}</p>
      {/if}
      <div class="flex flex-wrap items-center gap-2">
        {#if status.available}
          <button type="button" class={primaryClass} onclick={() => update.install()}>Update and restart</button>
        {/if}
        <button type="button" class={buttonClass} disabled={update.checking} onclick={() => update.check()}>
          {update.checking ? "Checking…" : "Check for updates"}
        </button>
      </div>
      <p class="mt-2 text-xs text-muted">
        {status.available
          ? "The board is away for a few seconds. Unposted text is kept."
          : "Asks GitHub for the latest release. The board never does this by itself."}
      </p>
    {/if}
  {/if}
  {#if update.error}
    <p class="mt-2 text-xs text-fail" role="alert">{update.error}</p>
  {/if}
</section>
