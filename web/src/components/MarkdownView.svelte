<script lang="ts">
  import { untrack } from "svelte";
  import { ApiError, openLocalFile } from "../lib/api";
  import { renderMarkdown } from "../lib/markdown";
  import { playback } from "../lib/playback.svelte";
  import { getRef, loadRefs } from "../lib/refs.svelte";
  import { issueHref } from "../lib/router.svelte";
  import type { TimestampMatch } from "../lib/timestamps";
  import { showToast } from "../lib/toast.svelte";
  import type { Attachment, IssueRef } from "../lib/types";
  import { STATUS_TEXT } from "./IssueListShared";
  import IssueRefCard from "./IssueRefCard.svelte";

  interface Props {
    text: string;
    /** Of the whole issue. A timestamp of any other attachment stays plain text. */
    attachments: Attachment[];
    /** When set, task-list items render interactive checkboxes instead of read-only symbols. */
    onToggleTask?: (index: number, checked: boolean) => void;
    /** Disables interactive task-list checkboxes while an update is in flight. */
    taskDisabled?: boolean;
    /** Exact `upload:N` -> object URL map for local preview of staged images before upload. */
    localImages?: ReadonlyMap<string, string>;
    /** The project that `#42` in the text belongs to. Preview cards need both, and without a slug it stays text. */
    projectId?: number;
    projectSlug?: string;
  }
  let { text, attachments, onToggleTask, taskDisabled = false, localImages, projectId, projectSlug }: Props = $props();

  const REF_TEXT = /^#([1-9]\d{0,4})$/;
  const LOCAL_IMAGE_PATTERN = /!\[((?:\\.|[^\]\\])*)\]\(<?(upload:[1-9]\d*)>?(?:\s+"[^"]*")?\)/g;
  const HOVER_CLOSE_MS = 120;

  const uid = $props.id();
  const cardId = `${uid}-ref-card`;

  // All are plain values, so that a refetch with the same content doesn't rebuild the text and lose the selection.
  const body = $derived(text);
  const project = $derived(projectId);
  const slug = $derived(projectSlug);
  const playable = $derived(
    JSON.stringify(
      attachments
        .filter((a) => a.media_type !== "image")
        .map((a) => [a.id, { label: a.version || a.filename, name: a.set ? `${a.set}, ${a.version}` : a.filename }]),
    ),
  );
  const interactiveTasks = $derived(Boolean(onToggleTask));
  const localImagesKey = $derived(
    localImages?.size ? JSON.stringify([...localImages.entries()].filter(([k]) => /^upload:[1-9]\d*$/.test(k))) : "",
  );

  let container = $state<HTMLDivElement>();
  let refNumbers = $state.raw<number[]>([]);
  let activeCard = $state.raw<{ project: number; number: number; anchor: HTMLAnchorElement } | null>(null);
  let closeTimer: ReturnType<typeof setTimeout> | undefined;

  const activeRef = $derived(activeCard ? getRef(activeCard.project, activeCard.number) : null);

  function cancelClose() {
    if (closeTimer !== undefined) {
      clearTimeout(closeTimer);
      closeTimer = undefined;
    }
  }

  function closeCard() {
    cancelClose();
    if (activeCard) {
      activeCard.anchor.removeAttribute("aria-describedby");
      activeCard = null;
    }
  }

  function openCard(project: number, number: number, anchor: HTMLAnchorElement) {
    cancelClose();
    if (activeCard && activeCard.anchor !== anchor) {
      activeCard.anchor.removeAttribute("aria-describedby");
    }
    activeCard = { project, number, anchor };
    void loadRefs(project, [number]);
  }

  function scheduleClose(from: Element | null, relatedTarget: EventTarget | null) {
    if (isCardOrAnchor(relatedTarget, from)) return;
    cancelClose();
    closeTimer = setTimeout(() => {
      closeTimer = undefined;
      closeCard();
    }, HOVER_CLOSE_MS);
  }

  function isCardOrAnchor(target: EventTarget | null, anchor: Element | null): boolean {
    if (!(target instanceof Node)) return false;
    if (anchor?.contains(target)) return true;
    const cardEl = document.getElementById(cardId);
    return Boolean(cardEl?.contains(target));
  }

  function onWindowKeydown(event: KeyboardEvent) {
    if (event.key === "Escape" && activeCard) closeCard();
  }

  // Keep aria-describedby synchronized while the card is actually visible.
  $effect(() => {
    const current = activeCard;
    const visible = Boolean(current && activeRef);
    if (!current) return;
    if (visible) current.anchor.setAttribute("aria-describedby", cardId);
    else current.anchor.removeAttribute("aria-describedby");
    return () => {
      current.anchor.removeAttribute("aria-describedby");
    };
  });

  // Clean up any pending hover timer on unmount.
  $effect(() => () => cancelClose());

  // Update checkbox disabled state without rebuilding the Markdown DOM.
  $effect(() => {
    const disabled = taskDisabled;
    if (!container) return;
    for (const box of container.querySelectorAll<HTMLInputElement>("input.md-task-box")) {
      box.disabled = disabled;
    }
  });

  // Expand standalone `#N` list items inline once their IssueRef metadata loads.
  $effect(() => {
    if (!container || project === undefined) return;
    const loaded = new Map<number, IssueRef>();
    for (const number of refNumbers) {
      const ref = getRef(project, number);
      if (ref) loaded.set(number, ref);
    }
    for (const link of container.querySelectorAll<HTMLAnchorElement>('a[data-standalone="1"][data-ref-number]')) {
      const ref = loaded.get(Number(link.dataset.refNumber));
      if (!ref) continue;
      applyStandaloneRef(link, ref);
    }
  });

  function show(element: HTMLElement) {
    const files = new Map<number, { label: string; name: string }>(JSON.parse(playable));
    const localMap = localImagesKey ? new Map<string, string>(JSON.parse(localImagesKey)) : null;
    const withTasks = interactiveTasks;

    function timestamp({ clock, ref }: TimestampMatch): Node | null {
      const file = files.get(ref.attachmentId);
      if (!file) return null;
      const button = document.createElement("button");
      button.type = "button";
      button.className = "md-time";
      button.title = `Play ${file.name} from here`;
      const time = document.createElement("span");
      time.textContent = clock.replace("-", "–");
      const label = document.createElement("span");
      label.className = "md-label";
      label.textContent = file.label;
      button.append(time, " ", label);
      button.addEventListener("click", () => {
        if (!playback.playFrom(ref)) showToast(`Nothing on this page can play ${file.name}.`);
      });
      return button;
    }

    function task(index: number, checked: boolean): Node {
      const box = document.createElement("input");
      box.type = "checkbox";
      box.className = "md-task-box";
      box.checked = checked;
      box.disabled = untrack(() => taskDisabled);
      box.addEventListener("change", () => onToggleTask?.(index, box.checked));
      return box;
    }

    const fragment = renderMarkdown(body, { projectSlug: slug, timestamp, copy, task: withTasks ? task : undefined });
    if (localMap?.size) replaceLocalImages(fragment, localMap);

    // Style direct local-file links distinctly from board-hosted media links.
    for (const link of fragment.querySelectorAll<HTMLAnchorElement>('a[href^="local:///"]')) {
      const rawHref = link.getAttribute("href") ?? "";
      let decoded: string;
      try {
        decoded = decodeURIComponent(rawHref.slice("local:///".length)).replaceAll("/", "\\");
      } catch {
        // Malformed percent-encoding (e.g. a hand-typed "100%.mp4"): leave as plain text so it never breaks rendering.
        link.replaceWith(document.createTextNode(link.textContent || rawHref));
        continue;
      }
      const label = link.textContent?.trim() || decoded;
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "md-local-file";
      btn.title = `Local file (not copied to Ilgampan): ${decoded}`;
      const tag = document.createElement("span");
      tag.className = "md-local-tag";
      tag.textContent = "Local file";
      const name = document.createElement("span");
      name.className = "md-local-name";
      name.textContent = label;
      btn.append(tag, name);
      btn.addEventListener("click", async () => {
        try {
          await openLocalFile(decoded);
        } catch (err) {
          showToast(err instanceof ApiError ? err.message : "Could not open local file.", { tone: "error" });
        }
      });
      link.replaceWith(btn);
    }

    // Give each interactive checkbox an accessible label derived from its task item text.
    if (withTasks) {
      let i = 0;
      for (const box of fragment.querySelectorAll<HTMLInputElement>("input.md-task-box")) {
        const textLabel = taskItemText(box.closest("li"));
        box.setAttribute("aria-label", textLabel || `Task ${i + 1}`);
        i++;
      }
    }

    // Wire issue reference links (`#N`) for preview cards and standalone list-item expansion.
    const found = new Set<number>();
    const refProject = project;
    for (const link of fragment.querySelectorAll<HTMLAnchorElement>('a[href^="#/issues/"]')) {
      if (refProject === undefined || !slug) break;
      const match = REF_TEXT.exec(link.textContent ?? "");
      if (!match) continue;
      const number = Number(match[1]);
      if (link.getAttribute("href") !== issueHref(slug, number)) continue;
      found.add(number);
      link.dataset.refNumber = String(number);
      if (isStandaloneRefLink(link)) link.dataset.standalone = "1";

      link.addEventListener("mouseenter", () => openCard(refProject, number, link));
      link.addEventListener("mouseover", () => openCard(refProject, number, link));
      link.addEventListener("mouseleave", (event) => scheduleClose(link, event.relatedTarget));
      link.addEventListener("mouseout", (event) => {
        if (!link.contains(event.relatedTarget as Node | null)) scheduleClose(link, event.relatedTarget);
      });
      link.addEventListener("focus", () => openCard(refProject, number, link));
      link.addEventListener("blur", (event) => {
        if (!isCardOrAnchor(event.relatedTarget, link)) closeCard();
      });
    }

    element.replaceChildren(fragment);

    // Dismiss any card whose anchor was just replaced, without subscribing show() to activeCard.
    untrack(() => {
      if (activeCard && !activeCard.anchor.isConnected) closeCard();
    });

    const numbers = [...found];
    refNumbers = numbers;
    if (refProject !== undefined && numbers.length) void loadRefs(refProject, numbers);
  }

  /** Replaces exact `upload:N` image placeholders strictly post-sanitization, outside code elements. */
  function replaceLocalImages(fragment: DocumentFragment, images: ReadonlyMap<string, string>) {
    fragment.normalize();
    const walker = fragment.ownerDocument.createTreeWalker(fragment, NodeFilter.SHOW_TEXT);
    const nodes: Text[] = [];
    while (walker.nextNode()) nodes.push(walker.currentNode as Text);

    for (const node of nodes) {
      if (node.parentElement?.closest("code, pre")) continue;
      const parts: { index: number; length: number; img: HTMLImageElement }[] = [];
      for (const match of node.data.matchAll(LOCAL_IMAGE_PATTERN)) {
        const key = match[2];
        const src = images.get(key);
        if (!src) continue;
        const img = document.createElement("img");
        img.src = src;
        img.alt = match[1].replace(/\\([\\[\]`])/g, "$1");
        parts.push({ index: match.index, length: match[0].length, img });
      }
      for (const part of parts.sort((a, b) => b.index - a.index)) {
        node.splitText(part.index + part.length);
        node.splitText(part.index).replaceWith(part.img);
      }
    }
  }

  function isTaskMarker(node: Node): boolean {
    if (!(node instanceof Element)) return false;
    if (node.localName === "input" && node.getAttribute("type") === "checkbox") return true;
    return node.localName === "span" && node.getAttribute("role") === "img";
  }

  function isIgnoredSibling(node: Node, allowSublist: boolean): boolean {
    if (node.nodeType === Node.TEXT_NODE) return !(node.textContent ?? "").trim();
    if (isTaskMarker(node)) return true;
    return allowSublist && node instanceof Element && (node.localName === "ul" || node.localName === "ol");
  }

  function isStandaloneRefLink(link: HTMLAnchorElement): boolean {
    const parent = link.parentElement;
    if (!parent) return false;
    if (parent.localName === "li") {
      return [...parent.childNodes].every((node) => node === link || isIgnoredSibling(node, true));
    }
    if (parent.localName === "p" && parent.parentElement?.localName === "li") {
      const li = parent.parentElement;
      const pOnly = [...parent.childNodes].every((node) => node === link || isIgnoredSibling(node, false));
      if (!pOnly) return false;
      return [...li.childNodes].every((node) => node === parent || isIgnoredSibling(node, true));
    }
    return false;
  }

  function applyStandaloneRef(link: HTMLAnchorElement, ref: IssueRef) {
    link.classList.add("md-ref-inline");
    const badge = document.createElement("span");
    badge.className = `md-ref-badge md-ref-badge--${ref.status}`;
    badge.textContent = STATUS_TEXT[ref.status];
    const title = document.createElement("span");
    title.className = "md-ref-title";
    title.textContent = ref.title;
    const num = document.createElement("span");
    num.className = "md-ref-num";
    num.textContent = `#${ref.number}`;
    link.replaceChildren(badge, " ", title, " ", num);
  }

  function taskItemText(li: HTMLLIElement | null): string {
    if (!li) return "";
    const parts: string[] = [];
    for (const node of li.childNodes) {
      if (isTaskMarker(node)) continue;
      if (node instanceof Element && (node.localName === "ul" || node.localName === "ol")) continue;
      const chunk = (node.textContent ?? "").trim();
      if (chunk) parts.push(chunk);
    }
    return parts.join(" ").trim();
  }

  async function copy(code: string, button: HTMLButtonElement) {
    try {
      await navigator.clipboard.writeText(code);
      button.textContent = "Copied";
      setTimeout(() => (button.textContent = "Copy"), 2000);
    } catch {
      showToast("Could not copy. Select the text and copy it yourself.", { tone: "error" });
    }
  }
</script>

<svelte:window onkeydown={onWindowKeydown} />

<div class="markdown" bind:this={container} {@attach show}></div>

{#if activeCard && activeRef}
  <IssueRefCard
    id={cardId}
    ref={activeRef}
    anchor={activeCard.anchor}
    onEnter={cancelClose}
    onLeave={(event) => scheduleClose(activeCard?.anchor ?? null, event.relatedTarget)}
  />
{/if}

<style>
  .markdown {
    min-width: 0;
    line-height: 1.55;
    overflow-wrap: anywhere;

    :global {
      > * {
        margin-block: 0 0.75rem;
      }
      > :last-child {
        margin-bottom: 0;
      }

      h1, h2, h3, h4, h5, h6 {
        font-weight: 600;
        line-height: 1.3;
      }
      > :is(h1, h2, h3, h4, h5, h6):not(:first-child) {
        margin-top: 1.25rem;
      }
      h1 { font-size: 1.25rem; }
      h2 { font-size: 1.125rem; }
      h3 { font-size: 1rem; }

      a {
        color: var(--color-accent);
        text-decoration: underline;
        text-underline-offset: 2px;
      }

      ul, ol { padding-left: 1.75rem; }
      ul { list-style: disc; }
      ol { list-style: decimal; }
      li + li { margin-top: 0.2rem; }
      li > p { margin-bottom: 0.5rem; }
      .md-task {
        list-style: none;
        margin-left: -1.25rem;
      }
      .md-task-box {
        margin-right: 0.35rem;
        vertical-align: middle;
        accent-color: var(--color-accent);
      }

      a.md-ref-inline {
        display: inline-flex;
        flex-wrap: wrap;
        align-items: baseline;
        gap: 0.35rem;
        color: var(--color-ink);
        text-decoration: none;
      }
      a.md-ref-inline:hover .md-ref-title {
        color: var(--color-accent);
        text-decoration: underline;
      }
      .md-ref-badge {
        display: inline-block;
        border-radius: 9999px;
        padding: 0.05rem 0.45rem;
        font-size: 0.75rem;
        font-weight: 500;
        line-height: 1.3;
        white-space: nowrap;
      }
      .md-ref-badge--open {
        background: var(--color-status-open-soft);
        color: var(--color-status-open);
      }
      .md-ref-badge--in_progress {
        background: var(--color-status-in-progress-soft);
        color: var(--color-status-in-progress);
      }
      .md-ref-badge--blocked {
        background: var(--color-status-blocked-soft);
        color: var(--color-status-blocked);
      }
      .md-ref-badge--review {
        background: var(--color-status-review-soft);
        color: var(--color-status-review);
      }
      .md-ref-badge--closed {
        background: var(--color-status-closed-soft);
        color: var(--color-status-closed);
      }
      .md-ref-title {
        font-weight: 500;
      }
      .md-ref-num {
        font-family: var(--font-mono);
        font-size: 0.85em;
        color: var(--color-muted);
      }

      blockquote {
        border-left: 3px solid var(--color-line);
        padding-left: 0.75rem;
        color: var(--color-muted);
      }
      blockquote > * + * { margin-top: 0.5rem; }
      hr { border-color: var(--color-line); }

      code {
        font-family: var(--font-mono);
        font-size: 0.9em;
      }
      :not(pre) > code {
        border-radius: 4px;
        background: var(--color-hover);
        padding: 0.1em 0.35em;
      }
      pre {
        overflow-x: auto;
        border: 1px solid var(--color-line);
        border-radius: 6px;
        background: var(--color-surface);
        padding: 0.6rem 4.5rem 0.6rem 0.75rem;
        overflow-wrap: normal;
      }
      li .md-code, blockquote .md-code { margin-block: 0.5rem; }
      .md-code { position: relative; }
      .md-copy {
        position: absolute;
        top: 0.35rem;
        right: 0.35rem;
        border: 1px solid var(--color-control);
        border-radius: 5px;
        background: var(--color-canvas);
        padding: 0.1rem 0.5rem;
        font-size: 0.75rem;
      }
      .md-copy:hover { background: var(--color-hover); }

      .md-table { overflow-x: auto; }
      table { overflow-wrap: normal; }
      th, td {
        border: 1px solid var(--color-line);
        padding: 0.3rem 0.65rem;
      }
      th {
        background: var(--color-surface);
        font-weight: 600;
      }

      img {
        display: inline-block;
        max-height: 24rem;
        border-radius: 4px;
      }

      .md-time {
        display: inline-flex;
        max-width: 100%;
        align-items: baseline;
        gap: 0.35rem;
        border-radius: 5px;
        background: var(--color-accent-soft);
        padding: 0 0.4rem;
        color: var(--color-accent);
        font-variant-numeric: tabular-nums;
        vertical-align: bottom;
      }
      .md-time:hover { text-decoration: underline; }
      .md-label {
        max-width: 16rem;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
        font-size: 0.75rem;
      }

      .md-local-file {
        display: inline-flex;
        max-width: 100%;
        align-items: center;
        gap: 0.35rem;
        border: 1px dashed var(--color-status-review);
        border-radius: 5px;
        background: var(--color-status-review-soft);
        padding: 0.05rem 0.45rem;
        color: var(--color-ink);
        font-size: 0.85em;
        vertical-align: baseline;
      }
      .md-local-file:hover {
        text-decoration: underline;
      }
      .md-local-tag {
        border-radius: 3px;
        background: var(--color-status-review);
        padding: 0 0.3rem;
        color: var(--color-on-solid);
        font-size: 0.7rem;
        font-weight: 600;
        white-space: nowrap;
      }
      .md-local-name {
        font-family: var(--font-mono);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }
    }
  }
</style>
