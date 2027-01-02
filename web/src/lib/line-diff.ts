/** Lines that are in both texts, only in the one before, or only in the one after. `skipped` stands for `count` unchanged lines. */
export type DiffRow = { kind: "same" | "old" | "new"; text: string } | { kind: "skipped"; count: number };

/** Unchanged lines shown around a change. */
const CONTEXT = 2;
/** Above this many pairs of lines, the changed part is shown as replaced as a whole, so the page stays quick. */
const MAX_PAIRS = 4_000_000;

/** Compares two texts line by line. Without a difference, the result is empty. */
export function lineDiff(before: string, after: string): DiffRow[] {
  const a = lines(before);
  const b = lines(after);
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let endA = a.length;
  let endB = b.length;
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--;
    endB--;
  }
  if (endA === start && endB === start) return [];
  const same = (text: string): DiffRow => ({ kind: "same", text });
  return shortened([
    ...a.slice(0, start).map(same),
    ...middle(a.slice(start, endA), b.slice(start, endB)),
    ...a.slice(endA).map(same),
  ]);
}

/** An empty text has no lines. */
const lines = (text: string) => (text ? text.split(/\r\n|\r|\n/) : []);

function middle(a: string[], b: string[]): DiffRow[] {
  const rows: DiffRow[] = [];
  let i = 0;
  let j = 0;
  if (a.length * b.length <= MAX_PAIRS) {
    // common[i * width + j] is how many lines a from i and b from j have in common, in order.
    const width = b.length + 1;
    const common = new Uint32Array((a.length + 1) * width);
    for (let y = a.length - 1; y >= 0; y--) {
      for (let x = b.length - 1; x >= 0; x--) {
        common[y * width + x] =
          a[y] === b[x]
            ? common[(y + 1) * width + x + 1] + 1
            : Math.max(common[(y + 1) * width + x], common[y * width + x + 1]);
      }
    }
    while (i < a.length && j < b.length) {
      if (a[i] === b[j]) {
        rows.push({ kind: "same", text: a[i++] });
        j++;
      } else if (common[(i + 1) * width + j] >= common[i * width + j + 1]) {
        rows.push({ kind: "old", text: a[i++] });
      } else {
        rows.push({ kind: "new", text: b[j++] });
      }
    }
  }
  for (const text of a.slice(i)) rows.push({ kind: "old", text });
  for (const text of b.slice(j)) rows.push({ kind: "new", text });
  return rows;
}

/** Leaves out unchanged lines that are far from a change, unless it is only one. */
function shortened(rows: DiffRow[]): DiffRow[] {
  const near = new Set<number>();
  rows.forEach((row, i) => {
    if (row.kind !== "same") for (let k = i - CONTEXT; k <= i + CONTEXT; k++) near.add(k);
  });
  const result: DiffRow[] = [];
  for (let i = 0; i < rows.length; ) {
    let end = i;
    while (end < rows.length && !near.has(end)) end++;
    if (end - i > 1) result.push({ kind: "skipped", count: end - i });
    else if (end > i) result.push(rows[i]);
    if (end < rows.length) result.push(rows[end]);
    i = end + 1;
  }
  return result;
}
