// Turns untrusted Markdown into safe DOM nodes, in three layers:
// 1. marked never sees HTML as HTML, so tags in the text are shown as text.
// 2. DOMPurify keeps only the tags and attributes listed here.
// 3. Links and images are checked again in the result. Buttons are added last, as nodes.
// The result is never turned back into a string, because parsing it twice could change its meaning.
import DOMPurify from "dompurify";
import { Marked } from "marked";
import { issueHref } from "./router.svelte";
import { findTimestamps, type TimestampMatch } from "./timestamps";

export interface MarkdownOptions {
  /** The project that #42 belongs to. Without it, #42 stays text, because each project has its own #42. */
  projectSlug?: string;
  /** Returns the button for a timestamp, or null to leave it as text. */
  timestamp?: (match: TimestampMatch) => Node | null;
  /** Called with the text of a code block. No Copy buttons without it. */
  copy?: (code: string, button: HTMLButtonElement) => void;
  /** Returns a replacement node for a task-list checkbox, or null for the read-only symbol. */
  task?: (index: number, checked: boolean) => Node | null;
}

const ALLOWED_TAGS = [
  ...["h1", "h2", "h3", "h4", "h5", "h6", "p", "br", "hr", "blockquote", "pre", "code"],
  ...["ul", "ol", "li", "table", "thead", "tbody", "tr", "th", "td"],
  ...["strong", "em", "del", "a", "img"],
  "input", // Only from task lists. Replaced by a symbol below.
];
const ALLOWED_ATTR = ["href", "src", "alt", "title", "start", "align", "type", "checked"];

const WEB_LINK = /^https?:\/\/[^/\\]/i;
const MAIL_LINK = /^mailto:/i;
const BOARD_LINK = /^#\/issues(?:[/?]|$)/;
const LOCAL_LINK = /^local:\/\/\/[a-zA-Z]:\//;
const OWN_MEDIA = /^\/api\/media\/[1-9]\d*$/;
const isLink = (href: string) =>
  WEB_LINK.test(href) || MAIL_LINK.test(href) || BOARD_LINK.test(href) || LOCAL_LINK.test(href);

/** #42 as a word of its own. Not C#4, #fff, #42.5 or a colour such as #112233. */
const ISSUE_REF = /(?<=^|[\s([{,;:"'/–—-])#([1-9]\d{0,4})(?![\w#]|[.,-]\d|-\w)/g;

/** Control and text-direction characters. They can make a command look different from what gets copied. */
const HIDDEN_CHARS = /[\0-\x08\x0b\x0c\x0e-\x1f\x7f\u202a-\u202e\u2066-\u2069]/g;

const marked = new Marked({
  gfm: true,
  breaks: true,
  tokenizer: {
    // undefined = no HTML here, so it becomes text. false = use the normal rule.
    html: () => undefined,
    tag: (src) => (/^<br\s*\/?>/i.test(src) ? false : undefined),
  },
  renderer: {
    // A refused link or image is shown as it was written, so nothing is hidden from the reader.
    link: ({ href, raw }) => (isLink(href) ? false : source(raw)),
    image: ({ href, raw }) => (OWN_MEDIA.test(href) || WEB_LINK.test(href) ? false : source(raw)),
  },
});

function source(raw: string): string {
  const short = raw.length > 300 ? `${raw.slice(0, 300)}…` : raw;
  return short.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

/** Nodes for the page. Append them as they are; don't read their HTML and parse it again. */
export function renderMarkdown(text: string, options: MarkdownOptions = {}): DocumentFragment {
  let fragment: DocumentFragment;
  try {
    fragment = sanitize(marked.parse(text, { async: false }), options.task);
  } catch {
    // Extremely deep nesting can exhaust the stack. The text must still be readable.
    fragment = document.createDocumentFragment();
    const pre = document.createElement("pre");
    pre.textContent = text;
    fragment.append(pre);
  }
  replaceText(fragment, options);
  for (const table of fragment.querySelectorAll("table")) wrap(table, "md-table");
  if (options.copy) for (const pre of fragment.querySelectorAll("pre")) addCopyButton(pre, options.copy);
  return fragment;
}

/** The addresses of all pictures in the text, as written. Those in code don't count, because they aren't shown. */
export function picturesIn(text: string): Set<string> {
  const found = new Set<string>();
  if (!text.includes("![")) return found;
  try {
    marked.walkTokens(marked.lexer(text), (token) => {
      if (token.type === "image") found.add(token.href);
    });
  } catch {
    // Too deeply nested, so renderMarkdown shows no pictures either.
    found.clear();
  }
  return found;
}

/** Layers 2 and 3. Safe for any HTML, even if layer 1 let some through. Exported for tests. */
export function sanitize(html: string, task?: MarkdownOptions["task"]): DocumentFragment {
  // The nodes belong to a document without a window, so no image loads before the checks below.
  const fragment = DOMPurify.sanitize(html, {
    ALLOWED_TAGS,
    ALLOWED_ATTR,
    ADD_URI_SAFE_ATTR: ["start", "align", "type", "checked"],
    ALLOWED_URI_REGEXP: /^(?:https?:\/\/|mailto:|#\/issues|\/api\/media\/)/i,
    ALLOW_DATA_ATTR: false,
    ALLOW_ARIA_ATTR: false,
    ALLOWED_URI_REGEXP: /^(?:(?:https?|mailto|local):|\/|#)/i,
    ALLOWED_NAMESPACES: ["http://www.w3.org/1999/xhtml"],
    RETURN_DOM_FRAGMENT: true,
  });
  if (!fragment) return document.createDocumentFragment();
  for (const image of fragment.querySelectorAll("img")) checkImage(image);
  for (const link of fragment.querySelectorAll("a")) checkLink(link);
  let taskIndex = 0;
  for (const box of fragment.querySelectorAll("input")) {
    const isTask = box.getAttribute("type") === "checkbox";
    replaceCheckbox(box, isTask ? taskIndex++ : -1, isTask ? task : undefined);
  }
  return fragment;
}

function checkLink(link: HTMLAnchorElement) {
  const href = link.getAttribute("href") ?? "";
  if (!isLink(href)) return link.replaceWith(...link.childNodes);
  if (BOARD_LINK.test(href) || LOCAL_LINK.test(href)) return;
  link.rel = "noopener noreferrer";
  if (WEB_LINK.test(href)) link.target = "_blank";
}

/** Only the board's own images load. Any other becomes a link, so that reading never contacts another server. */
function checkImage(image: HTMLImageElement) {
  const src = image.getAttribute("src") ?? "";
  if (OWN_MEDIA.test(src)) return;
  const label = image.alt || src;
  if (!WEB_LINK.test(src) || image.closest("a")) return image.replaceWith(label);
  const link = image.ownerDocument.createElement("a");
  link.setAttribute("href", src);
  link.textContent = label;
  image.replaceWith(link);
}

function replaceCheckbox(box: HTMLInputElement, index: number, task?: MarkdownOptions["task"]) {
  const done = box.hasAttribute("checked");
  box.closest("li")?.classList.add("md-task");
  const custom = index >= 0 ? task?.(index, done) : null;
  if (custom) {
    box.replaceWith(custom);
    return;
  }
  const symbol = box.ownerDocument.createElement("span");
  symbol.setAttribute("role", "img");
  symbol.setAttribute("aria-label", done ? "Done" : "Not done");
  symbol.textContent = done ? "☑" : "☐";
  box.replaceWith(symbol);
}

function replaceText(fragment: DocumentFragment, options: MarkdownOptions) {
  fragment.normalize();
  const walker = fragment.ownerDocument.createTreeWalker(fragment, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  while (walker.nextNode()) nodes.push(walker.currentNode as Text);
  for (const node of nodes) {
    if (node.data.search(HIDDEN_CHARS) >= 0) node.data = node.data.replace(HIDDEN_CHARS, "\ufffd");
    if (node.parentElement?.closest("a, code, pre")) continue;
    const parts: { index: number; length: number; node: Node }[] = [];
    for (const match of findTimestamps(node.data)) {
      const button = options.timestamp?.(match);
      if (button) parts.push({ index: match.index, length: match.text.length, node: button });
    }
    for (const match of options.projectSlug ? node.data.matchAll(ISSUE_REF) : []) {
      const link = document.createElement("a");
      link.href = issueHref(options.projectSlug!, Number(match[1]));
      link.textContent = match[0];
      parts.push({ index: match.index, length: match[0].length, node: link });
    }
    // From the end, so that earlier positions stay valid. The two patterns can't overlap.
    for (const part of parts.sort((a, b) => b.index - a.index)) {
      node.splitText(part.index + part.length);
      node.splitText(part.index).replaceWith(part.node);
    }
  }
}

function wrap(element: Element, className: string): HTMLElement {
  const box = document.createElement("div");
  box.className = className;
  element.replaceWith(box);
  box.append(element);
  return box;
}

function addCopyButton(pre: HTMLPreElement, copy: NonNullable<MarkdownOptions["copy"]>) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "md-copy";
  button.textContent = "Copy";
  // Without the last line break, which would run a command as soon as it is pasted.
  button.addEventListener("click", () => copy((pre.textContent ?? "").replace(/\n+$/, ""), button));
  wrap(pre, "md-code").append(button);
}
