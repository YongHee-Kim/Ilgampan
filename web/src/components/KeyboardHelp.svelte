<script lang="ts">
  import { buttonClass } from "./IssueListShared";

  interface Props {
    onClose: () => void;
  }
  let { onClose }: Props = $props();

  const uid = $props.id();
  // Keep this in step with lib/playback-keys.ts, CompareViewerControls and KeyboardHelpKeys.ts.
  const groups: { title: string; keys: [keys: string[], text: string][] }[] = [
    {
      title: "General",
      keys: [
        [["/"], "Search, in All issues or a project"],
        [["?"], "Show this help"],
      ],
    },
    {
      title: "Sound and video, after you play one",
      keys: [
        [["Space"], "Play or pause"],
        [["1", "9"], "Choose a version"],
        [["T"], "Add the current time to your comment"],
        [["←", "→"], "On the position bar: move 1 second, or 0.1 with Shift"],
      ],
    },
    { title: "While writing", keys: [[["Ctrl+Enter"], "Post a comment or your chosen verdict, or save an issue or an edit"]] },
  ];
</script>

<dialog
  class="m-auto w-md max-w-[calc(100vw-2rem)] rounded-md border border-line bg-canvas p-4 text-ink shadow-lg backdrop:bg-black/50"
  aria-labelledby="{uid}-title"
  onclose={onClose}
  {@attach (el) => el.showModal()}
>
  <h2 id="{uid}-title" class="text-base font-semibold">Keyboard shortcuts</h2>
  {#each groups as group (group.title)}
    <h3 class="mt-4 mb-1 text-xs font-semibold text-muted">{group.title}</h3>
    <dl class="grid grid-cols-[6rem_minmax(0,1fr)] gap-x-3 gap-y-1.5">
      {#each group.keys as [keys, text] (text)}
        <dt>
          {#each keys as key, i (key)}
            {#if i}<span class="px-1 text-muted">{key === "9" ? "to" : "or"}</span>{/if}<kbd
              class="rounded-sm border border-line bg-surface px-1.5 py-0.5 font-mono text-xs">{key}</kbd
            >
          {/each}
        </dt>
        <dd>{text}</dd>
      {/each}
    </dl>
  {/each}
  <form method="dialog" class="mt-4 flex justify-end">
    <button class={buttonClass}>Close</button>
  </form>
</dialog>
