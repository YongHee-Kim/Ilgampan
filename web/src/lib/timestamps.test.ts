import { expect, it } from "vitest";
import { findTimestamps, formatTimestamp } from "./timestamps";

const refs = (text: string) => findTimestamps(text).map((m) => m.ref);

it.each([
  ["[108@0:05.2]", 108, 5.2, null],
  ["[109@0:12.4-0:15]", 109, 12.4, 15],
  ["[1@0:00]", 1, 0, null],
  ["[1@0:59.999]", 1, 59.999, null],
  ["[1@75:00.001]", 1, 4500.001, null],
  ["[1@1:05.2-2:00]", 1, 65.2, 120],
  ["[1@0:01-0:01.001]", 1, 1, 1.001],
])("reads %s", (text, attachmentId, start, end) => {
  expect(refs(text)).toEqual([{ attachmentId, start, end }]);
});

it.each([
  "[108@0:60]",
  "[108@0:5]",
  "[108@0:05.]",
  "[108@0:05.1234]",
  "[108@:05]",
  "[108@05]",
  "[@0:05]",
  "[-1@0:05]",
  "[a@0:05]",
  "[108 @0:05]",
  "[108@0:05 ]",
  "[108@1:00:05]",
  "[108@0:05-]",
  "[108@0:05-0:60]",
  "[108@0:05–0:06]",
  "108@0:05",
  "[108@0:05",
  "[108@0:15-0:12]",
  "[108@0:15-0:15]",
  "[108@1:00-0:59.999]",
  `[${"9".repeat(30)}@0:05]`,
  `[1@${"9".repeat(400)}:05]`,
])("does not read %s", (text) => {
  expect(refs(text)).toEqual([]);
});

it("finds several in a line, with their positions", () => {
  const text = "x[1@0:01][2@0:02-0:03], [3@0:04]";
  const found = findTimestamps(text);
  expect(found.map((m) => m.clock)).toEqual(["0:01", "0:02-0:03", "0:04"]);
  for (const m of found) expect(text.slice(m.index, m.index + m.text.length)).toBe(m.text);
});

it("reads what formatTimestamp writes", () => {
  expect(refs(formatTimestamp(7, 125.25))).toEqual([{ attachmentId: 7, start: 125.25, end: null }]);
});
