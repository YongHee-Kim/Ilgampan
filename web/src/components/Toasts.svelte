<script lang="ts">
  import { dismissToast, toasts } from "../lib/toast.svelte";
</script>

<!-- At the top on narrow screens, where the bottom has the bar for posting a review. -->
<div class="fixed top-4 right-4 z-50 flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2 md:top-auto md:bottom-4" role="status">
  {#each toasts.items as toast (toast.id)}
    <div
      class={[
        "flex items-start gap-3 rounded-md border bg-canvas px-3 py-2 shadow-lg",
        toast.tone === "error" ? "border-fail text-fail" : "border-line",
      ]}
    >
      {#if toast.href}
        <a class="flex-1 text-accent hover:underline" href={toast.href} onclick={() => dismissToast(toast.id)}>
          {toast.text}
        </a>
      {:else}
        <span class="flex-1">{toast.text}</span>
      {/if}
      <button class="text-muted hover:text-ink" aria-label="Dismiss" onclick={() => dismissToast(toast.id)}>×</button>
    </div>
  {/each}
</div>
