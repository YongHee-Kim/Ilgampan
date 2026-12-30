// What the toolbar and the Enter key do to Markdown text. Nothing here touches the page.
import { placeholderRange } from "../lib/drafts.svelte";

export interface Selected {
  text: string;
  start: number;
  end: number;
}

/** Replaces `from` to `to`, and then selects `start` to `end` of the new text. */
export interface Edit {
  from: number;
  to: number;
  insert: string;
  start: number;
  end: number;
}

export type Tool = "heading" | "bold" | "italic" | "quote" | "code" | "link" | "bullets" | "numbers" | "tasks";

/** The edit for a button of the toolbar. The same button takes it back. */
export function toolEdit(tool: Tool, selected: Selected): Edit {
  if (tool === "bold") return emphasis(selected, ["**", "__"]);
  if (tool === "italic") return emphasis(selected, ["_", "*"]);
  if (tool === "code") return code(selected);
  if (tool === "link") return link(selected);
  return lines(selected, tool);
}

const LETTER = /[\p{L}\p{M}\p{N}]/u;
const lineStart = (text: string, at: number) => text.lastIndexOf("\n", at - 1) + 1;
const lineEnd = (text: string, at: number) => (text.indexOf("\n", at) + 1 || text.length + 1) - 1;

/** The selection without spaces around it, or the word at the cursor. Markdown takes no spaces inside its marks. */
function target({ text, start, end }: Selected, word: RegExp): [from: number, to: number] {
  let [from, to] = [start, end];
  if (from === to) {
    while (from > 0 && word.test(text[from - 1])) from--;
    while (to < text.length && word.test(text[to])) to++;
    return [from, to];
  }
  while (from < to && /\s/.test(text[from])) from++;
  while (to > from && /\s/.test(text[to - 1])) to--;
  return [from, to];
}

/** How often the character before `from`, and the one after `to`, is `char`. The smaller number of both. */
function around(text: string, from: number, to: number, char: string): number {
  let count = 0;
  while (text[from - count - 1] === char && text[to + count] === char) count++;
  return count;
}

function rewrap({ start, end }: Selected, from: number, to: number, before: string, inner: string, after: string): Edit {
  const place = (at: number) => from + before.length + Math.min(inner.length, Math.max(0, at - from));
  const cursor = start === end;
  return {
    from,
    to,
    insert: before + inner + after,
    start: cursor ? place(start) : from + before.length,
    end: cursor ? place(start) : from + before.length + inner.length,
  };
}

/** Takes away `size` characters on both sides of `from` to `to`. */
function unwrap({ start, end }: Selected, from: number, to: number, size: number, inner: string): Edit {
  const cursor = start === end;
  return {
    from: from - size,
    to: to + size,
    insert: inner,
    start: cursor ? start - size : from - size,
    end: cursor ? start - size : from - size + inner.length,
  };
}

// Bold and italic

/** `***` is both, `**` only bold, and `*` only italic. */
const holds = (count: number, mark: string) => (mark.length === 2 ? count >= 2 : count === 1 || count >= 3);

function bare(text: string, marks: string[]): string | null {
  for (const mark of marks) {
    const size = mark.length;
    if (text.length <= 2 * size || !text.startsWith(mark) || !text.endsWith(mark)) continue;
    const run = /^([*_])\1*/.exec(text)![0].length;
    const inner = text.slice(size, -size);
    if (holds(run, mark) && !inner.slice(1, -1).includes(mark)) return inner;
  }
  return null;
}

function emphasis(selected: Selected, marks: string[]): Edit {
  const { text } = selected;
  const [from, to] = target(selected, /[\p{L}\p{M}\p{N}'’-]/u);
  const inner = text.slice(from, to);
  if (inner.includes("\n")) return emphasisLines(inner, from, to, marks);

  for (const mark of marks) {
    if (holds(around(text, from, to, mark[0]), mark)) return unwrap(selected, from, to, mark.length, inner);
  }
  const without = bare(inner, marks);
  if (without !== null) return rewrap(selected, from, to, "", without, "");
  // An underscore inside a word does nothing, and a Korean particle follows its word without a space.
  const inWord = LETTER.test(text[from - 1] ?? "") || LETTER.test(text[to] ?? "");
  const mark = marks[0] === "_" && inWord ? "*" : marks[0];
  return rewrap(selected, from, to, mark, mark === "**" ? inner.replaceAll(mark, "") : inner, mark);
}

/** Marks can't reach over a line of a list or an empty line, so each line gets its own. */
function emphasisLines(inner: string, from: number, to: number, marks: string[]): Edit {
  const parts = inner.split("\n").map((line) => {
    const prefix = /^#{1,6}[ \t]+/.exec(line)?.[0] ?? LINE.exec(line)![0];
    const words = line.slice(prefix.length).trimEnd();
    return { line, prefix, words, without: bare(words, marks) };
  });
  const off = parts.every((p) => !p.words || p.without !== null);
  const insert = parts
    .map(({ line, prefix, words, without }) => {
      if (!words || (!off && without !== null)) return line;
      return prefix + (off ? without : marks[0] + words + marks[0]);
    })
    .join("\n");
  return { from, to, insert, start: from, end: from + insert.length };
}

// Code

function code(selected: Selected): Edit {
  const { text } = selected;
  const [from, to] = target(selected, /[^\s`]/);
  const inner = text.slice(from, to);
  if (inner.includes("\n")) return codeBlock(text, from, to);

  const outside = around(text, from, to, "`");
  if (outside) return unwrap(selected, from, to, outside, inner);
  const own = /^(`+)([^`]+)\1$/.exec(inner);
  if (own) return rewrap(selected, from, to, "", own[2], "");
  if (inner.includes("`")) return rewrap(selected, from, to, "`` ", inner, " ``");
  return rewrap(selected, from, to, "`", inner, "`");
}

const FENCE = /^[ \t>]*(`{3,}|~{3,})/;

function codeBlock(text: string, start: number, end: number): Edit {
  const [from, to] = [lineStart(text, start), lineEnd(text, end)];
  const inner = text.slice(from, to);
  const list = inner.split("\n");
  if (list.length > 2 && FENCE.test(list[0]) && FENCE.test(list.at(-1)!)) {
    const insert = list.slice(1, -1).join("\n");
    return { from, to, insert, start: from, end: from + insert.length };
  }
  const above = from > 0 ? lineStart(text, from - 1) : from;
  const below = to < text.length ? lineEnd(text, to + 1) : to;
  if (above < from && below > to && FENCE.test(text.slice(above, from)) && FENCE.test(text.slice(to + 1, below))) {
    return { from: above, to: below, insert: inner, start: above, end: above + inner.length };
  }
  // Longer than any fence inside it.
  const longest = Math.max(2, ...Array.from(inner.matchAll(/`+/g), (m) => m[0].length));
  const fence = "`".repeat(longest + 1);
  const first = from + fence.length + 1;
  return { from, to, insert: `${fence}\n${inner}\n${fence}`, start: first, end: first + inner.length };
}

// Links

function link(selected: Selected): Edit {
  const { text, start, end } = selected;
  const top = lineStart(text, start);
  for (const match of text.slice(top, lineEnd(text, end)).matchAll(/(?<!!)\[([^[\]]*)\]\(([^()\s]*)\)/g)) {
    const from = top + match.index;
    const to = from + match[0].length;
    if (start < from || end > to) continue;
    const kept = match[1] || match[2];
    return { from, to, insert: kept, start: from, end: from + kept.length };
  }
  const [from, to] = target(selected, /[\p{L}\p{M}\p{N}'’-]/u);
  const inner = text.slice(from, to);
  if (/^(?:https?:\/\/|mailto:)\S+$/i.test(inner)) {
    return { from, to, insert: `[](${inner})`, start: from + 1, end: from + 1 };
  }
  // The next thing to type is the text if there is none yet, and otherwise the address.
  const address = from + inner.length + 3;
  const [first, last] = inner ? [address, address + 3] : [from + 1, from + 1];
  return { from, to, insert: `[${inner}](url)`, start: first, end: last };
}

// Whole lines: headings, quotes and lists

/** Quote marks and spaces, and then perhaps the mark of a list and the box of a task. */
const LINE = /^((?:[ \t]*>)*[ \t]*)(?:([-*+]|\d{1,9}[.)])([ \t]+)(\[[ xX]\](?:[ \t]+|$))?)?/;

type LineTool = "heading" | "quote" | "bullets" | "numbers" | "tasks";

/** The part of the line that the tool replaces, and whether that is the tool's own mark. */
function markOf(line: string, tool: LineTool): { at: number; size: number; own: boolean } {
  if (tool === "heading" || tool === "quote") {
    const size = (tool === "heading" ? /^#{1,6}(?:[ \t]+|$)/ : /^[ \t]*> ?/).exec(line)?.[0].length ?? 0;
    return { at: 0, size, own: size > 0 };
  }
  const [whole, lead, marker, , box] = LINE.exec(line)!;
  const kind = !marker ? "" : box ? "tasks" : /\d/.test(marker) ? "numbers" : "bullets";
  return { at: lead.length, size: whole.length - lead.length, own: kind === tool };
}

function lines({ text, start, end }: Selected, tool: LineTool): Edit {
  const from = lineStart(text, start);
  // A selection that ends at the start of a line doesn't include that line.
  const last = end > start && text[end - 1] === "\n" ? end - 1 : end;
  const to = lineEnd(text, last);
  const old = text.slice(from, to).split("\n");
  const used = (line: string) => old.length === 1 || line.trim() !== "";
  const off = old.filter(used).every((line) => markOf(line, tool).own);

  let number = 0;
  let [oldAt, newAt] = [from, from];
  let [first, final] = [start, last];
  const changed = old.map((line) => {
    const { at, size, own } = markOf(line, tool);
    const old = line.slice(at, at + size);
    let mark = old;
    // A quote also needs its empty lines. Lists and headings leave them alone.
    if (used(line) || (tool === "quote" && !off)) {
      if (off) mark = "";
      else if (tool === "quote") mark = `> ${old}`;
      else if (tool === "heading") mark = own ? old : "### ";
      else mark = tool === "numbers" ? `${++number}. ` : tool === "tasks" ? "- [ ] " : "- ";
    }
    const next = line.slice(0, at) + mark + line.slice(at + size);
    const place = (position: number) => {
      const column = position - oldAt;
      return newAt + (column >= at + size ? column + mark.length - size : at + mark.length);
    };
    if (start >= oldAt && start <= oldAt + line.length) first = place(start);
    if (last >= oldAt && last <= oldAt + line.length) final = place(last);
    oldAt += line.length + 1;
    newAt += next.length + 1;
    return next;
  });
  return { from, to, insert: changed.join("\n"), start: first, end: final };
}

// The Enter key

/** Continues a list or a quote on the next line, or ends it on an empty item. Null for a plain line break. */
export function enterEdit({ text, start, end }: Selected): Edit | null {
  if (start !== end) return null;
  const from = lineStart(text, start);
  const to = lineEnd(text, start);
  const line = text.slice(from, to);
  const [prefix, lead, marker, gap, box] = LINE.exec(line)!;
  const quoted = lead.includes(">");
  if ((!marker && !quoted) || start - from < prefix.length || inCode(text.slice(0, from))) return null;

  if (line.length === prefix.length) {
    // Without an empty line, Markdown would still count what follows as part of the last item.
    const after = from > 0 && text.slice(lineStart(text, from - 1), from).trim() !== "";
    const stay = marker && quoted ? lead : "";
    const insert = after ? `${stay.trimEnd()}\n${stay}` : stay;
    return { from, to, insert, start: from + insert.length, end: from + insert.length };
  }
  const next = marker && /\d/.test(marker) ? String(parseInt(marker, 10) + 1) + marker.at(-1) : (marker ?? "");
  const insert = `\n${lead}${next}${gap ?? ""}${box ? "[ ] " : ""}`;
  return { from: start, to: start, insert, start: start + insert.length, end: start + insert.length };
}

function inCode(before: string): boolean {
  let open = "";
  for (const line of before.split("\n")) {
    const fence = FENCE.exec(line)?.[1];
    if (!fence) continue;
    if (!open) open = fence;
    else if (fence[0] === open[0] && fence.length >= open.length) open = "";
  }
  return open !== "";
}

// Pictures

/** Puts text at a position. On an empty line it gets the line for itself, and the cursor goes to the next one. */
export function insertEdit({ text }: Selected, at: number, inserted: string): Edit {
  const empty = lineStart(text, at) === at && lineEnd(text, at) === at;
  const insert = empty ? `${inserted}\n` : inserted;
  return { from: at, to: at, insert, start: at + insert.length, end: at + insert.length };
}

/** Puts `next` in the place of a placeholder, and leaves the selection on the same words. Null if it isn't there. */
export function swapEdit({ text, start, end }: Selected, placeholder: string, next: string): Edit | null {
  const range = placeholderRange(text, placeholder, next);
  if (!range) return null;
  const [from, to] = range;
  const place = (at: number) => (at <= from ? at : at >= to ? at + next.length - (to - from) : from + next.length);
  return { from, to, insert: next, start: place(start), end: place(end) };
}
