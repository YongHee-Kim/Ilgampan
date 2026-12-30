// A picture enters the text in two steps: a placeholder, and later the picture. Undo and redo should take both at once,
// and not stop at "Uploading…" when nothing is uploading any more.
import { swapped, type Draft } from "../lib/drafts.svelte";

type Finished = Draft["finished"];

let running = false;
const step = (command: "undo" | "redo") => document.execCommand?.(command) ?? false;
const stale = (text: string, finished: Finished) => [...finished.keys()].some((mark) => text.includes(mark));

/** Call after an undo. */
export function undoPast(field: HTMLTextAreaElement, finished: Finished) {
  goOn(field, finished, "undo", "redo", (before) => {
    // Undo again only if that takes nothing but pictures, and no words typed after them.
    let rest = before;
    for (const [mark, picture] of finished) {
      if (!picture || !field.value.includes(picture)) rest = swapped(swapped(rest, mark, ""), picture, "");
    }
    return field.value === rest;
  });
}

/** Call after a redo. */
export function redoPast(field: HTMLTextAreaElement, finished: Finished) {
  goOn(field, finished, "redo", "undo", () => true);
}

function goOn(
  field: HTMLTextAreaElement,
  finished: Finished,
  command: "undo" | "redo",
  back: "undo" | "redo",
  allowed: (before: string) => boolean,
) {
  if (running || !stale(field.value, finished)) return;
  // The browser refuses a command while it still handles the first one.
  setTimeout(() => {
    if (document.activeElement !== field) return;
    const before = field.value;
    running = true;
    let steps = 0;
    while (stale(field.value, finished) && steps <= finished.size && step(command)) steps++;
    if (stale(field.value, finished) || !allowed(before)) while (steps-- > 0) step(back);
    running = false;
  });
}
