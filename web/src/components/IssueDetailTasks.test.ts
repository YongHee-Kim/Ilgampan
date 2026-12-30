import { expect, it } from "vitest";
import { renderMarkdown } from "../lib/markdown";
import { toggleTask } from "./IssueDetailTasks";

it("ticks and clears only the box that was asked for", () => {
  const text = "Before\n\n- [ ] one\n- [x] two\n* [X] three\n\nAfter [ ] this";
  expect(toggleTask(text, 0, true)).toBe(text.replace("[ ] one", "[x] one"));
  expect(toggleTask(text, 1, false)).toBe(text.replace("[x] two", "[ ] two"));
  expect(toggleTask(text, 2, false)).toBe(text.replace("[X] three", "[ ] three"));
});

it("leaves the text alone if the box is already as asked", () => {
  expect(toggleTask("- [X] one", 0, true)).toBe("- [X] one");
  expect(toggleTask("- [ ] one", 0, false)).toBe("- [ ] one");
});

it("returns null if there is no such box", () => {
  for (const index of [-1, 1, 0.5, NaN]) expect(toggleTask("- [ ] one", index, true)).toBeNull();
  for (const text of ["", "[ ] no list", "- [ ]", "- [ ]no space", "- [x]: https://example.com", "- \\[ ] escaped"]) {
    expect(toggleTask(text, 0, true)).toBeNull();
  }
});

it.each([
  ["a fence", "```\n- [ ] code\n```\n\n- [ ] task"],
  ["a fence of tildes with backticks inside", "~~~md\n```\n- [ ] code\n```\n- [ ] code\n~~~\n- [ ] task"],
  ["a longer fence", "````\n```\n- [ ] code\n````\n- [ ] task"],
  ["indented code", "Text\n\n    - [ ] code\n\n- [ ] task"],
  ["a fence in a list", "- text\n  ```\n  - [ ] code\n  ```\n- [ ] task"],
  ["indented code in a list", "- text\n\n      - [ ] code\n\n- [ ] task"],
  ["a code span over two lines", "`code\n- [ ]` text\n\n- [ ] task"],
])("skips %s", (_, text) => {
  const at = text.lastIndexOf("[ ]");
  expect(toggleTask(text, 0, true)).toBe(`${text.slice(0, at)}[x]${text.slice(at + 3)}`);
});

it("treats a fence that never closes as code", () => {
  expect(toggleTask("```\n- [ ] code", 0, true)).toBeNull();
});

it.each([
  ["nested lists", "- [ ] a\n  - [ ] b\n    - [ ] c\n- [ ] d"],
  ["ordered lists", "1. [ ] a\n2. [ ] b\n\n3) [ ] c"],
  ["quotes", "> - [ ] a\n> > 1. [ ] b\n\n- [ ] c"],
  ["loose items", "- [ ] a\n\n  More.\n\n- [ ] b"],
  ["tabs", "-\t[ ] a\n\t- [ ] b\n- [ ]\tc"],
  ["a list in a list item", "- - [ ] a\n- [ ] [ ] b"],
  ["Windows line ends", "- [ ] a\r\n- [ ] b\r\n"],
  ["HTML, which the page shows as text", "<div>\n- [ ] a\n</div>\n\n- [ ] b"],
  ["Korean text", "- [ ] 소리를 확인\n- [ ] 그림을 확인"],
])("counts boxes as the page does, in %s", (_, text) => {
  const shown = (markdown: string) => renderMarkdown(markdown).querySelectorAll("li.md-task").length;
  const count = shown(text);
  expect(count).toBeGreaterThan(1);
  expect(toggleTask(text, count, true)).toBeNull();
  let all = text;
  for (let i = 0; i < count; i++) {
    const next = toggleTask(all, i, true)!;
    expect(next).toHaveLength(all.length);
    expect(toggleTask(next, i, false)).toBe(all);
    all = next;
  }
  expect(all.match(/\[x\]/g)).toHaveLength(count);
});

it("is quick on a long text", () => {
  const code = "```\n- [ ] code\n```\n";
  const text = `${"- [ ] a task with some words\n".repeat(500)}\n${code}\n- [ ] last`;
  const started = performance.now();
  expect(toggleTask(text, 500, true)?.endsWith("- [x] last")).toBe(true);
  expect(performance.now() - started).toBeLessThan(2000);
});
