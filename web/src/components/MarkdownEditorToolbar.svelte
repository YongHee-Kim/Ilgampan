<script lang="ts">
  import type { Tool } from "./MarkdownEditorEdits";

  interface Props {
    disabled: boolean;
    use: (tool: Tool) => void;
  }
  let { disabled, use }: Props = $props();

  const TOOLS: { tool: Tool; name: string; key?: string; icon: string }[] = [
    { tool: "heading", name: "Heading", icon: "M4 3v10M12 3v10M4 8h8" },
    { tool: "bold", name: "Bold", key: "B", icon: "M5 3h3.75a2.4 2.4 0 0 1 0 4.8H5zM5 7.8h4.4a2.6 2.6 0 0 1 0 5.2H5z" },
    { tool: "italic", name: "Italic", key: "I", icon: "M7 3h5M4 13h5M9.5 3l-3 10" },
    { tool: "quote", name: "Quote", icon: "M3 3v10M6.5 4.5h7M6.5 8h7M6.5 11.5h4" },
    { tool: "code", name: "Code", key: "E", icon: "M5.5 4.5 2 8l3.5 3.5M10.5 4.5 14 8l-3.5 3.5" },
    {
      tool: "link",
      name: "Link",
      key: "K",
      icon: "M6.8 9.2a2.7 2.7 0 0 0 3.8 0l2.2-2.2A2.7 2.7 0 0 0 9 3.2L7.9 4.3M9.2 6.8a2.7 2.7 0 0 0-3.8 0L3.2 9A2.7 2.7 0 0 0 7 12.8L8.1 11.7",
    },
    { tool: "bullets", name: "Bulleted list", icon: "M6.5 4h7.5M6.5 8h7.5M6.5 12h7.5M2.5 4h.6M2.5 8h.6M2.5 12h.6" },
    { tool: "numbers", name: "Numbered list", icon: "M7 4h7M7 8h7M7 12h7M2 3l1.3-.8v4M2 10.2c.3-1 2.2-.9 2 .3L2 13.3h2.2" },
    { tool: "tasks", name: "Task list", icon: "M8.5 4.5H14M8.5 11.5H14M2 4.5l1.5 1.5L6 3M2.5 9.5h3.3v3.3H2.5z" },
  ];

  let buttons = $state<HTMLButtonElement[]>([]);
  /** The one that Tab reaches. The arrow keys lead to the others. */
  let current = $state(0);

  function onkeydown(event: KeyboardEvent) {
    if (event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return;
    const last = TOOLS.length - 1;
    const next = { ArrowRight: current + 1, ArrowLeft: current - 1, Home: 0, End: last }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    current = next < 0 ? last : next > last ? 0 : next;
    buttons[current].focus();
  }
</script>

<div class="flex" role="toolbar" aria-label="Formatting" tabindex="-1" {onkeydown}>
  {#each TOOLS as { tool, name, key, icon }, i (tool)}
    <!-- Without mousedown's default, the text field keeps the focus and its selection. -->
    <button
      type="button"
      class="grid size-7 place-items-center rounded-md text-muted hover:bg-hover hover:text-ink disabled:opacity-50"
      title={key ? `${name} (Ctrl+${key})` : name}
      aria-label={name}
      aria-keyshortcuts={key && `Control+${key}`}
      tabindex={i === current ? 0 : -1}
      {disabled}
      bind:this={buttons[i]}
      onfocus={() => (current = i)}
      onmousedown={(event) => event.preventDefault()}
      onclick={() => use(tool)}
    >
      <svg class="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d={icon} />
      </svg>
    </button>
  {/each}
</div>
