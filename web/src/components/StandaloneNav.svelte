<script lang="ts">
  // Compact browser-style navigation bar shown only inside the standalone WebView2 window.
  const navBtn =
    "inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-muted hover:bg-hover hover:text-ink";
</script>

<nav
  class="sticky top-0 z-40 flex h-9 shrink-0 items-center gap-1 border-b border-line bg-surface px-2"
  aria-label="Window navigation"
>
  <button type="button" class={navBtn} title="Back (Alt+Left)" aria-label="Back" onclick={() => history.back()}>
    <svg class="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
      <path d="M10 3.5 5.5 8 10 12.5" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
    <span>Back</span>
  </button>
  <button type="button" class={navBtn} title="Forward (Alt+Right)" aria-label="Forward" onclick={() => history.forward()}>
    <svg class="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
      <path d="M6 3.5 10.5 8 6 12.5" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
    <span>Forward</span>
  </button>
  <a class={navBtn} href="#/" title="Home (To review)" aria-label="Home">
    <svg class="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
      <path d="M2.5 7.5 8 3l5.5 4.5M4 6.5V13h3V9.5h2V13h3V6.5" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
    <span>Home</span>
  </a>
</nav>
