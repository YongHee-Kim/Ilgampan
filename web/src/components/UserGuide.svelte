<script lang="ts">
  // docs/user-guide.md, built into the page, so that it always fits this version of the board.
  import guide from "../../../docs/user-guide.md?raw";
  import { linkButtonClass } from "./IssueListShared";
  import MarkdownView from "./MarkdownView.svelte";

  const DOCS = "https://github.com/YongHee-Kim/Ilgampan/blob/main/docs/";

  const text = guide
    .replaceAll("\r\n", "\n")
    .replace(/^# .*\n+/, "") // The page has its own title.
    .replaceAll(/\]\((?=[\w-]+\.md)/g, `](${DOCS}`); // Links to the other documents.
  const sections = [...text.matchAll(/^## (.+)$/gm)].map((m) => m[1]);

  let page: HTMLElement;

  // The address already names the page, so a section can't have a link of its own.
  function show(index: number) {
    const heading = page.querySelectorAll<HTMLElement>("h2")[index];
    heading.tabIndex = -1;
    heading.focus({ preventScroll: true });
    heading.scrollIntoView({ block: "start" });
  }
</script>

<h1 class="mb-3 text-lg font-semibold">User guide</h1>
<nav class="mb-4 rounded-md border border-line bg-surface p-3" aria-label="Sections">
  <ul class="flex flex-wrap gap-x-4 gap-y-1">
    {#each sections as section, i (section)}
      <li><button type="button" class={linkButtonClass} onclick={() => show(i)}>{section}</button></li>
    {/each}
  </ul>
</nav>
<article class="max-w-3xl [&_h2]:scroll-mt-10" bind:this={page}>
  <MarkdownView {text} attachments={[]} />
</article>
