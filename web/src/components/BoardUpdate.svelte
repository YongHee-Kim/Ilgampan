<script lang="ts">
  // The version of the board, and replacing it with a newer release. Nothing is checked or downloaded by itself.
  import { onDestroy } from "svelte";
  import { ApiError, checkForUpdate, getUpdate, installUpdate } from "../lib/api";
  import type { UpdateStatus } from "../lib/types";
  import { buttonClass, primaryClass } from "./IssueListShared";

  interface Props {
    /** Loads the page again, for the new version. Tests replace it. */
    reload?: () => void;
  }
  let { reload = () => location.reload() }: Props = $props();

  const POLL_MS = 500;
  /** The board answers again well before this, unless the new version doesn't start. */
  const RESTART_LIMIT_MS = 60_000;

  const uid = $props.id();
  let status = $state.raw<UpdateStatus | null>(null);
  let checking = $state(false);
  let checked = $state(false);
  let error = $state("");
  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;

  const busy = $derived(status?.state === "downloading" || status?.state === "restarting");
  const percent = $derived(status?.total ? Math.min(100, Math.round((status.downloaded / status.total) * 100)) : 0);

  const messageOf = (err: unknown) => (err instanceof ApiError ? err.message : "Something went wrong.");

  getUpdate().then(
    (result) => {
      status = result;
      if (busy) follow(result.version);
    },
    (err) => (error = messageOf(err)),
  );
  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
  });

  async function check() {
    checking = true;
    error = "";
    try {
      status = await checkForUpdate();
      checked = true;
    } catch (err) {
      error = messageOf(err);
    } finally {
      checking = false;
    }
  }

  async function install() {
    error = "";
    try {
      status = await installUpdate();
      follow(status.version);
    } catch (err) {
      error = messageOf(err);
    }
  }

  /** Asks until the board has another version than `from`. While it restarts, it doesn't answer. */
  function follow(from: string) {
    let silentSince = 0;
    async function ask() {
      try {
        const next = await getUpdate();
        if (gone) return;
        if (next.version !== from) return reload();
        // After a failed start the old version is back, and knows nothing of the update.
        if (silentSince && next.state === "idle") {
          status = next;
          error = "The new version didn't start, so the old one is running again.";
          return;
        }
        status = next;
        if (next.state === "error") return;
      } catch {
        if (gone) return;
        silentSince ||= Date.now();
        if (Date.now() - silentSince > RESTART_LIMIT_MS) {
          error = "The board didn't come back. Start Ilgampan.exe again.";
          return;
        }
      }
      timer = setTimeout(ask, POLL_MS);
    }
    timer = setTimeout(ask, POLL_MS);
  }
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
    {:else if busy}
      <div role="status">
        {#if status.state === "restarting"}
          <p>Restarting with {status.latest}…</p>
        {:else}
          <p class="mb-1.5">Downloading {status.latest}…</p>
          <div class="h-2 w-full overflow-hidden rounded-full bg-hover">
            <div class="h-full bg-accent transition-[width] duration-150" style="width: {percent}%"></div>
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
      {:else if checked}
        <p class="mb-3 text-muted" role="status">{status.latest ? "You have the latest version." : "There is no release yet."}</p>
      {/if}
      <div class="flex flex-wrap items-center gap-2">
        {#if status.available}
          <button type="button" class={primaryClass} onclick={install}>Update and restart</button>
        {/if}
        <button type="button" class={buttonClass} disabled={checking} onclick={check}>
          {checking ? "Checking…" : "Check for updates"}
        </button>
      </div>
      <p class="mt-2 text-xs text-muted">
        {status.available
          ? "The board is away for a few seconds. Unposted text is kept."
          : "Asks GitHub for the latest release. The board never does this by itself."}
      </p>
    {/if}
  {/if}
  {#if error || status?.state === "error"}
    <p class="mt-2 text-xs text-fail" role="alert">{error || status?.error}</p>
  {/if}
</section>
