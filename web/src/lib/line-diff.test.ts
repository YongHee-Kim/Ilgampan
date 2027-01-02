import { expect, it } from "vitest";
import { lineDiff } from "./line-diff";

/** One string per row, such as "-old", "+new", " same" or "…3". */
const diff = (before: string, after: string) =>
  lineDiff(before, after).map((r) =>
    r.kind === "skipped" ? `…${r.count}` : { same: " ", old: "-", new: "+" }[r.kind] + r.text,
  );

it.each([
  ["a\nb\nc", "a\nx\nc", [" a", "-b", "+x", " c"]],
  ["", "a\nb", ["+a", "+b"]],
  ["a\nb", "", ["-a", "-b"]],
  ["a", "a\nb", [" a", "+b"]],
  ["a\nb\na", "a", [" a", "-b", "-a"]],
  ["a\nb\nc\nd", "a\nx\nc\ny\nd", [" a", "-b", "+x", " c", "+y", " d"]],
  ["same", "same", []],
  ["a\r\nb", "a\nb", []],
])("compares %j with %j", (before, after, want) => {
  expect(diff(before, after)).toEqual(want);
});

it("leaves out unchanged lines far from a change, but never just one", () => {
  expect(diff("1\n2\n3\n4\n5\n6\n7\n8", "1\n2\n3\n4\nx\n6\n7\n8")).toEqual(["…2", " 3", " 4", "-5", "+x", " 6", " 7", " 8"]);
});

it("shows a very large change as replaced as a whole", () => {
  const text = (word: string) => Array.from({ length: 3000 }, (_, i) => `${word} ${i}`).join("\n");
  const rows = lineDiff(`first\n${text("a")}`, `first\n${text("b")}`);
  expect(rows).toHaveLength(6001);
  expect(rows[3000].kind).toBe("old");
  expect(rows[3001].kind).toBe("new");
});
