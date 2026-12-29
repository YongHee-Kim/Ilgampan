<script lang="ts">
  let { mark }: { mark: "pass" | "fail" } = $props();
</script>

<svg class="inline size-3.5 align-[-0.15em]" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" aria-hidden="true">
  <path d={mark === "pass" ? "m2.5 8.5 3.5 4 7.5-9" : "m3.5 3.5 9 9m0-9-9 9"} />
</svg>
