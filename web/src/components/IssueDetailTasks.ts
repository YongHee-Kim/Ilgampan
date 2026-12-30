// Ticks an item of a task list in Markdown, without changing anything else in the text.
import { Marked } from "marked";

// Finds the same boxes as the page shows, so these options must match those in lib/markdown.ts.
const marked = new Marked({ gfm: true, breaks: true, tokenizer: { html: () => undefined } });

/** What may be a box: one after the mark of a list item. Some of these are only text, for example in code. */
const BOX = /(?<=(?:^|[\s>])(?:[-*+]|\d{1,9}[.)])\s+)\[[ xX]\]/gm;

/** Whether each box is ticked, in the order in which the page shows them. */
function boxesIn(markdown: string): boolean[] {
  const boxes: boolean[] = [];
  marked.walkTokens(marked.lexer(markdown), (token) => {
    if (token.type === "checkbox") boxes.push(token.checked);
  });
  return boxes;
}

/**
 * Returns the text with its `index`-th box, counted from 0, ticked or not. Null if there is no such box. Boxes in
 * code don't count.
 */
export function toggleTask(markdown: string, index: number, checked: boolean): string | null {
  try {
    const boxes = boxesIn(markdown);
    if (!Number.isInteger(index) || index < 0 || index >= boxes.length) return null;
    if (boxes[index] === checked) return markdown;
    const wanted = String(boxes.with(index, checked));
    // Markdown has too many rules to say from one line what is a box. So try each, and see whether the right one
    // changes. Every real box is among them, so the first `index` can't be it.
    for (const { index: at } of [...markdown.matchAll(BOX)].slice(index)) {
      const next = `${markdown.slice(0, at + 1)}${checked ? "x" : " "}${markdown.slice(at + 2)}`;
      if (next !== markdown && String(boxesIn(next)) === wanted) return next;
    }
  } catch {
    // Too deeply nested, so the page shows no boxes either.
  }
  return null;
}
