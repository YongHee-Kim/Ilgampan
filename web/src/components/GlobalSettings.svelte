<script lang="ts">
  import { onDestroy } from "svelte";
  import {
    ApiError,
    getBackupStatus,
    getDataMigration,
    getSettings,
    openSettingsPath,
    pickDataFolder,
    startBackupNow,
    startDataMigration,
    updateBackupSettings,
  } from "../lib/api";
  import { showToast } from "../lib/toast.svelte";
  import type { BackupStatus, GlobalSettings, MediaType, MigrationStatus } from "../lib/types";
  import BoardUpdate from "./BoardUpdate.svelte";
  import { buttonClass, inputClass, primaryClass } from "./IssueListShared";

  const uid = $props.id();
  let settings = $state.raw<GlobalSettings | null>(null);
  let loadError = $state("");
  let picking = $state(false);
  let actionError = $state("");
  let migration = $state.raw<MigrationStatus | null>(null);
  let showDialog = $state(false);
  let pollTimer: ReturnType<typeof setInterval> | undefined;

  let backup = $state.raw<BackupStatus | null>(null);
  let backupError = $state("");
  let backupNotice = $state("");
  let savingBackup = $state(false);
  let autoBackup = $state(false);
  let backupRetention = $state(5);
  let backupPollTimer: ReturnType<typeof setInterval> | undefined;

  function loadSettings() {
    const abort = new AbortController();
    loadError = "";
    getSettings(abort.signal).then(
      (result) => {
        if (abort.signal.aborted) return;
        settings = result;
        autoBackup = result.auto_backup;
        backupRetention = result.backup_retention || 5;
      },
      (err) => {
        if (!abort.signal.aborted) loadError = err instanceof ApiError ? err.message : "Could not load settings.";
      },
    );
    return () => abort.abort();
  }

  $effect(() => loadSettings());

  function stopPolling() {
    if (pollTimer !== undefined) {
      clearInterval(pollTimer);
      pollTimer = undefined;
    }
    if (backupPollTimer !== undefined) {
      clearInterval(backupPollTimer);
      backupPollTimer = undefined;
    }
  }
  onDestroy(stopPolling);

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    const units = ["KB", "MB", "GB", "TB"];
    let value = bytes / 1024;
    let i = 0;
    while (value >= 1024 && i < units.length - 1) {
      value /= 1024;
      i++;
    }
    return `${value >= 100 ? value.toFixed(0) : value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[i]}`;
  }

  const TYPE_LABELS: Record<MediaType, string> = {
    image: "Images",
    audio: "Audio",
    video: "Video",
    other: "Other files",
  };
  const TYPES: readonly MediaType[] = ["image", "audio", "video", "other"];

  const progressPct = $derived.by(() => {
    if (!migration) return 0;
    if (migration.state === "done") return 100;
    if (migration.total_bytes > 0) return Math.min(100, Math.round((migration.copied_bytes / migration.total_bytes) * 100));
    if (migration.total_files > 0) return Math.min(100, Math.round((migration.copied_files / migration.total_files) * 100));
    return 0;
  });

  async function beginMigration(input: { data_dir?: string; reset?: boolean }) {
    actionError = "";
    try {
      migration = await startDataMigration(input);
      showDialog = true;
      stopPolling();
      pollTimer = setInterval(async () => {
        try {
          const next = await getDataMigration();
          migration = next;
          if (next.state === "done" || next.state === "error" || next.state === "idle") {
            stopPolling();
            if (next.state === "done") loadSettings();
          }
        } catch {
          // Keep polling on transient network hiccups.
        }
      }, 150);
    } catch (err) {
      actionError = err instanceof ApiError ? err.message : "Could not start data migration.";
    }
  }

  async function chooseFolder() {
    if (picking || migration?.state === "running") return;
    picking = true;
    actionError = "";
    try {
      const result = await pickDataFolder();
      if (result.cancelled || !result.path) return;
      await beginMigration({ data_dir: result.path });
    } catch (err) {
      actionError = err instanceof ApiError ? err.message : "Could not open folder picker.";
    } finally {
      picking = false;
    }
  }

  async function resetToDefault() {
    if (picking || migration?.state === "running") return;
    await beginMigration({ reset: true });
  }

  async function openPath(target: "data" | "db" | "media" | "source" | "dest" | "backup" | "last_backup") {
    try {
      await openSettingsPath(target);
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : "Could not open File Explorer.", { tone: "error" });
    }
  }

  const backupPct = $derived.by(() => {
    if (!backup) return 0;
    if (backup.state === "done") return 100;
    if (backup.total_bytes > 0) return Math.min(100, Math.round((backup.copied_bytes / backup.total_bytes) * 100));
    if (backup.total_files > 0) return Math.min(100, Math.round((backup.copied_files / backup.total_files) * 100));
    return 0;
  });

  async function chooseBackupFolder() {
    if (picking || backup?.state === "running") return;
    picking = true;
    backupError = "";
    backupNotice = "";
    try {
      const result = await pickDataFolder();
      if (result.cancelled || !result.path) return;
      settings = await updateBackupSettings({ backup_dir: result.path });
      backupNotice = "Backup folder saved.";
    } catch (err) {
      backupError = err instanceof ApiError ? err.message : "Could not set backup folder.";
    } finally {
      picking = false;
    }
  }

  async function saveBackupPrefs() {
    if (savingBackup) return;
    savingBackup = true;
    backupError = "";
    backupNotice = "";
    try {
      settings = await updateBackupSettings({
        auto_backup: autoBackup,
        backup_retention: Number(backupRetention) || 5,
      });
      backupNotice = "Backup preferences saved.";
    } catch (err) {
      backupError = err instanceof ApiError ? err.message : "Could not save backup preferences.";
    } finally {
      savingBackup = false;
    }
  }

  async function runBackupNow() {
    if (backup?.state === "running") return;
    backupError = "";
    backupNotice = "";
    let target = settings?.backup_dir ?? "";
    if (!target) {
      picking = true;
      try {
        const picked = await pickDataFolder();
        if (picked.cancelled || !picked.path) return;
        settings = await updateBackupSettings({ backup_dir: picked.path });
        target = picked.path;
      } catch (err) {
        backupError = err instanceof ApiError ? err.message : "Could not choose backup folder.";
        return;
      } finally {
        picking = false;
      }
    }
    try {
      backup = await startBackupNow(target);
      if (backupPollTimer !== undefined) clearInterval(backupPollTimer);
      backupPollTimer = setInterval(async () => {
        try {
          const next = await getBackupStatus();
          backup = next;
          if (next.state === "done" || next.state === "error" || next.state === "idle") {
            if (backupPollTimer !== undefined) clearInterval(backupPollTimer);
            backupPollTimer = undefined;
            if (next.state === "done") {
              backupNotice = "Backup complete.";
              loadSettings();
            } else if (next.state === "error") {
              backupError = next.error || "Backup failed.";
            }
          }
        } catch {
          // Retry on next tick.
        }
      }, 150);
    } catch (err) {
      backupError = err instanceof ApiError ? err.message : "Could not start backup.";
    }
  }
</script>

<div class="space-y-6">
  <h1 class="text-lg font-semibold">Board settings</h1>

  <BoardUpdate />

  {#if loadError}
    <p class="rounded-md border border-fail bg-fail-soft px-3 py-2 text-fail" role="alert">{loadError}</p>
  {:else if !settings}
    <p class="text-muted">Loading…</p>
  {:else}
    <section class="rounded-md border border-line bg-surface p-4" aria-labelledby="{uid}-data-heading">
      <h2 id="{uid}-data-heading" class="mb-3 font-semibold">Data &amp; Database Location</h2>

      <dl class="mb-4 space-y-2 text-xs">
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <dt class="w-28 shrink-0 text-muted">Data folder</dt>
          <dd class="min-w-0 flex-1">
            <button
              type="button"
              class="text-left font-mono break-all text-accent hover:underline"
              title="Open data folder in File Explorer"
              onclick={() => openPath("data")}>{settings.data_dir}</button
            >
          </dd>
        </div>
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <dt class="w-28 shrink-0 text-muted">Database file</dt>
          <dd class="min-w-0 flex-1">
            <button
              type="button"
              class="text-left font-mono break-all text-accent hover:underline"
              title="Reveal board.db in File Explorer"
              onclick={() => openPath("db")}>{settings.db_path}</button
            >
          </dd>
        </div>
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <dt class="w-28 shrink-0 text-muted">Media folder</dt>
          <dd class="min-w-0 flex-1">
            <button
              type="button"
              class="text-left font-mono break-all text-accent hover:underline"
              title="Open media folder in File Explorer"
              onclick={() => openPath("media")}>{settings.media_dir}</button
            >
          </dd>
        </div>
      </dl>

      {#if settings.overridden_by_flag}
        <p class="mb-3 rounded-md border border-status-review bg-status-review-soft px-3 py-2 text-xs text-status-review">
          This session was started with the <code class="font-mono">--data</code> command-line flag, which overrides the saved setting below.
        </p>
      {/if}

      {#if settings.restart_required}
        <p class="mb-3 rounded-md border border-status-review bg-status-review-soft px-3 py-2 text-xs text-status-review" role="status">
          New data folder saved (<span class="font-mono">{settings.configured_data_dir || settings.default_data_dir}</span>). Restart
          <code class="font-mono">Ilgampan.exe</code> to start using it.
        </p>
      {/if}

      {#if actionError}<p class="mb-3 text-fail" role="alert">{actionError}</p>{/if}

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class={primaryClass}
          disabled={picking || migration?.state === "running"}
          onclick={chooseFolder}
        >
          {picking ? "Opening folder picker…" : "Choose data folder…"}
        </button>
        {#if settings.configured_data_dir}
          <button
            type="button"
            class={buttonClass}
            disabled={picking || migration?.state === "running"}
            onclick={resetToDefault}
          >
            Reset to default folder
          </button>
        {/if}
      </div>
      <p class="mt-2 text-xs text-muted">
        Choosing a new folder copies your database and media files to it automatically without deleting the original folder.
      </p>
    </section>

    <section class="rounded-md border border-line bg-surface p-4" aria-labelledby="{uid}-backup-heading">
      <h2 id="{uid}-backup-heading" class="mb-3 font-semibold">Backups</h2>
      <p class="mb-3 text-xs text-muted">
        Takes a live-safe snapshot of <code class="font-mono">board.db</code> and copies <code class="font-mono">media/</code> without stopping
        <code class="font-mono">Ilgampan.exe</code>.
      </p>

      <dl class="mb-4 space-y-2 text-xs">
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <dt class="w-28 shrink-0 text-muted">Backup folder</dt>
          <dd class="min-w-0 flex-1">
            {#if settings.backup_dir}
              <button
                type="button"
                class="text-left font-mono break-all text-accent hover:underline"
                onclick={() => openPath("backup")}>{settings.backup_dir}</button
              >
            {:else}
              <span class="text-muted">Not set</span>
            {/if}
          </dd>
        </div>
        {#if settings.last_backup_path}
          <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <dt class="w-28 shrink-0 text-muted">Last backup</dt>
            <dd class="min-w-0 flex-1">
              <button
                type="button"
                class="text-left font-mono break-all text-accent hover:underline"
                onclick={() => openPath("last_backup")}>{settings.last_backup_path}</button
              >
              {#if settings.last_backup_at}
                <span class="ml-1 text-muted">({new Date(settings.last_backup_at).toLocaleString()})</span>
              {/if}
            </dd>
          </div>
        {/if}
      </dl>

      <div class="mb-4 flex flex-wrap items-center gap-2">
        <button
          type="button"
          class={primaryClass}
          disabled={picking || backup?.state === "running"}
          onclick={runBackupNow}
        >
          {backup?.state === "running" ? "Backing up…" : "Back up now"}
        </button>
        <button
          type="button"
          class={buttonClass}
          disabled={picking || backup?.state === "running"}
          onclick={chooseBackupFolder}
        >
          Choose backup folder…
        </button>
      </div>

      {#if backup?.state === "running"}
        <div class="mb-4 rounded-md border border-line bg-canvas p-3">
          <div class="mb-1.5 h-2 w-full overflow-hidden rounded-full bg-surface">
            <div class="h-full bg-accent transition-[width] duration-150" style="width: {backupPct}%"></div>
          </div>
          <div class="flex items-center justify-between text-xs text-muted tabular-nums">
            <span>{backup.copied_files} / {backup.total_files} files ({formatBytes(backup.copied_bytes)} / {formatBytes(backup.total_bytes)})</span>
            <span>{backupPct}%</span>
          </div>
          {#if backup.current_file}
            <p class="mt-1 truncate font-mono text-xs text-muted">{backup.current_file}</p>
          {/if}
        </div>
      {/if}

      <form
        class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line pt-3 text-xs"
        onsubmit={(event) => {
          event.preventDefault();
          void saveBackupPrefs();
        }}
      >
        <label class="flex cursor-pointer items-center gap-2">
          <input type="checkbox" class="size-4 accent-accent" bind:checked={autoBackup} />
          <span>Automatic daily backup on startup</span>
        </label>
        <label class="flex items-center gap-1.5">
          <span class="text-muted">Keep last</span>
          <input
            type="number"
            min="1"
            max="100"
            class={[inputClass, "w-16 py-0.5 text-center"]}
            bind:value={backupRetention}
          />
          <span class="text-muted">backups</span>
        </label>
        <button type="submit" class={buttonClass} disabled={savingBackup}>
          {savingBackup ? "Saving…" : "Save schedule"}
        </button>
      </form>

      {#if backupError}<p class="mt-2 text-xs text-fail" role="alert">{backupError}</p>{/if}
      {#if backupNotice}<p class="mt-2 text-xs text-pass" role="status">{backupNotice}</p>{/if}
    </section>

    <section class="rounded-md border border-line bg-surface p-4" aria-labelledby="{uid}-stats-heading">
      <h2 id="{uid}-stats-heading" class="mb-3 font-semibold">Storage &amp; File Statistics</h2>

      <div class="mb-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="rounded-md border border-line bg-canvas p-3">
          <div class="text-xs text-muted">Total disk usage</div>
          <div class="mt-0.5 text-base font-semibold tabular-nums">{formatBytes(settings.stats.total_bytes)}</div>
        </div>
        <div class="rounded-md border border-line bg-canvas p-3">
          <div class="text-xs text-muted">Database</div>
          <div class="mt-0.5 text-base font-semibold tabular-nums">{formatBytes(settings.stats.db_bytes)}</div>
        </div>
        <div class="rounded-md border border-line bg-canvas p-3">
          <div class="text-xs text-muted">Media &amp; attachments</div>
          <div class="mt-0.5 text-base font-semibold tabular-nums">{formatBytes(settings.stats.media_bytes)}</div>
          <div class="text-xs text-muted tabular-nums">{settings.stats.total_files} files</div>
        </div>
        <div class="rounded-md border border-line bg-canvas p-3">
          <div class="text-xs text-muted">Board items</div>
          <div class="mt-0.5 text-base font-semibold tabular-nums">{settings.stats.issue_count} issues</div>
          <div class="text-xs text-muted tabular-nums">{settings.stats.project_count} projects</div>
        </div>
      </div>

      <table class="w-full border-collapse text-left text-xs">
        <thead>
          <tr class="border-b border-line text-muted">
            <th class="py-1.5 pr-4 font-medium">File type</th>
            <th class="py-1.5 pr-4 text-right font-medium">Files</th>
            <th class="py-1.5 text-right font-medium">Size</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each TYPES as type (type)}
            {const stat = $derived(settings.stats.by_type[type] ?? { count: 0, bytes: 0 })}
            <tr>
              <td class="py-1.5 pr-4">{TYPE_LABELS[type]}</td>
              <td class="py-1.5 pr-4 text-right tabular-nums">{stat.count}</td>
              <td class="py-1.5 text-right tabular-nums">{formatBytes(stat.bytes)}</td>
            </tr>
          {/each}
          {#if settings.stats.orphans_bytes > 0}
            <tr>
              <td class="py-1.5 pr-4 text-muted">Orphans folder</td>
              <td class="py-1.5 pr-4 text-right text-muted">—</td>
              <td class="py-1.5 text-right text-muted tabular-nums">{formatBytes(settings.stats.orphans_bytes)}</td>
            </tr>
          {/if}
          {#if settings.stats.webview_bytes > 0}
            <tr>
              <td class="py-1.5 pr-4 text-muted">Standalone WebView2 cache</td>
              <td class="py-1.5 pr-4 text-right text-muted">—</td>
              <td class="py-1.5 text-right text-muted tabular-nums">{formatBytes(settings.stats.webview_bytes)}</td>
            </tr>
          {/if}
        </tbody>
      </table>
    </section>
  {/if}
</div>

{#if showDialog && migration}
  <dialog
    class="m-auto w-[30rem] max-w-[calc(100vw-2rem)] rounded-md border border-line bg-canvas p-5 text-ink shadow-xl backdrop:bg-black/60"
    aria-labelledby="{uid}-mig-title"
    oncancel={(event) => {
      if (migration?.state === "running") event.preventDefault();
    }}
    onclose={() => {
      if (migration?.state !== "running") showDialog = false;
    }}
    {@attach (el) => el.showModal()}
  >
    {#if migration.state === "running"}
      <h2 id="{uid}-mig-title" class="mb-2 text-base font-semibold">Copying board data…</h2>
      <p class="mb-3 text-xs text-muted">Please wait until the copy completes. Do not close the board.</p>
      <div class="mb-2 h-2.5 w-full overflow-hidden rounded-full bg-surface">
        <div class="h-full bg-accent transition-[width] duration-150" style="width: {progressPct}%"></div>
      </div>
      <div class="flex items-center justify-between text-xs text-muted tabular-nums">
        <span>{migration.copied_files} / {migration.total_files} files ({formatBytes(migration.copied_bytes)} / {formatBytes(migration.total_bytes)})</span>
        <span>{progressPct}%</span>
      </div>
      {#if migration.current_file}
        <p class="mt-2 truncate font-mono text-xs text-muted" title={migration.current_file}>{migration.current_file}</p>
      {/if}
    {:else if migration.state === "done"}
      <h2 id="{uid}-mig-title" class="mb-2 text-base font-semibold text-pass">Data copy complete</h2>
      <p class="mb-3 text-sm">
        Copied <strong>{migration.copied_files} files</strong> ({formatBytes(migration.copied_bytes)}) to the new data folder.
        <strong>Your original folder was not deleted</strong> and remains intact as a backup.
      </p>
      <dl class="mb-4 space-y-2 rounded-md border border-line bg-surface p-3 text-xs">
        <div>
          <dt class="text-muted">Original folder (kept intact)</dt>
          <dd class="mt-0.5">
            <button
              type="button"
              class="text-left font-mono break-all text-accent hover:underline"
              onclick={() => openPath("source")}>{migration.source_dir}</button
            >
          </dd>
        </div>
        <div>
          <dt class="text-muted">New data folder</dt>
          <dd class="mt-0.5">
            <button
              type="button"
              class="text-left font-mono break-all text-accent hover:underline"
              onclick={() => openPath("dest")}>{migration.dest_dir}</button
            >
          </dd>
        </div>
      </dl>
      <p class="mb-4 text-xs text-muted">Restart <code class="font-mono">Ilgampan.exe</code> to start using the new data folder.</p>
      <div class="flex justify-end">
        <button type="button" class={primaryClass} onclick={() => (showDialog = false)}>Done</button>
      </div>
    {:else if migration.state === "error"}
      <h2 id="{uid}-mig-title" class="mb-2 text-base font-semibold text-fail">Data copy failed</h2>
      <p class="mb-4 rounded-md border border-fail/40 bg-fail-soft px-3 py-2 text-xs text-fail" role="alert">
        {migration.error || "An error occurred while copying data."}
      </p>
      <p class="mb-4 text-xs text-muted">Your original folder was not modified or deleted.</p>
      <div class="flex justify-end">
        <button type="button" class={buttonClass} onclick={() => (showDialog = false)}>Close</button>
      </div>
    {/if}
  </dialog>
{/if}
