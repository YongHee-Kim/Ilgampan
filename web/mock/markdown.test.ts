// @vitest-environment node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { excerpt, mentions, replaceUploads } from "./markdown.ts";

const examples = JSON.parse(
  readFileSync(new URL("../../internal/board/testdata/mentions.json", import.meta.url), "utf8"),
) as { about: string; text: string; mentions: number[] }[];

describe("mentions", () => {
  it.each(examples)("$about: $text", ({ text, mentions: expected }) => expect(mentions(text)).toEqual(expected));
});

// The examples from TestExcerpt and TestUploads in internal/board/markdown_test.go.
describe("excerpt", () => {
  it.each([
    ["", ""],
    [" \n\n", ""],
    ["# Title\n\nSome **bold**, _soft_ and ~~old~~ `code`.", "Title Some bold, soft and old code."],
    ["- [x] One\n- Two\n  1. Three\n\n> Quote\n> more", "One Two Three Quote more"],
    ["| a | b |\n|---|---|\n| c | d |", "a b c d"],
    ["```go\nx  :=  1\n```\ntext", "x := 1 text"],
    ["![shot](/api/media/1) See [the *log*](https://a.b) and https://c.d.", "See the log and https://c.d."],
    ["![shot](/api/media/1)", ""],
    ["One  \ntwo\\\nthree<br>four", "One two three four"],
    ["a\n\n---\n\nb &amp; c &lt;d&gt; \\*e\\*", "a b & c <d> *e*"],
    ["<b>x</b> #42", "<b>x</b> #42"],
    ["a\u202eb\u202ac\u2066d\u2069e\x1bf\x07g\u007fh", "abcdefgh"],
    ["a&#x202e;b&#27;c", "abc"],
    ["é".repeat(160), "é".repeat(160)],
    ["é".repeat(161), `${"é".repeat(159)}…`],
    [`${"a".repeat(158)} bcd`, `${"a".repeat(158)}…`],
  ])("of %j", (text, expected) => expect(excerpt(text)).toBe(expected));
});

describe("replaceUploads", () => {
  const urls = ["/api/media/7", "/api/media/8"];
  const replace = (text: string) =>
    replaceUploads(text, urls, (name) => {
      throw new Error(name);
    });

  it.each([
    ["No files", "No files"],
    ["![a](upload:1)\n[b](upload:2)", "![a](/api/media/7)\n[b](/api/media/8)"],
    ["![a]( <upload:1> 'upload:2' )", "![a]( </api/media/7> 'upload:2' )"],
    ["[![a](upload:1)](upload:2)", "[![a](/api/media/7)](/api/media/8)"],
    ["![a][x]\n\n[x]: upload:1\n[y]: <upload:2>", "![a][x]\n\n[x]: /api/media/7\n[y]: </api/media/8>"],
    ["- a\r\n\r\n  > | ![a](upload:1) |\r\n  > |---|\r\n", "- a\r\n\r\n  > | ![a](/api/media/7) |\r\n  > |---|\r\n"],
    ["# ![a](upload:1)\n\n- [ ] **[b](upload:2)**", "# ![a](/api/media/7)\n\n- [ ] **[b](/api/media/8)**"],
  ])("fills in %j", (text, expected) => expect(replace(text)).toBe(expected));

  it.each([
    "upload:9 (upload:9) [upload:9] <upload:9>",
    "`![a](upload:9)` \\![a]\\(upload:9)",
    "```\n![a](upload:9)\n```\n\n    ![a](upload:9)",
    "[a](upload:x) [b](upload:) [c](upload:1/x) [d](xupload:1) [e](Upload:1)",
  ])("leaves %j", (text) => expect(replace(text)).toBe(text));

  it("reports a number without a file", () => {
    for (const name of ["upload:0", "upload:3"]) expect(() => replace(`![a](upload:1) ![b](${name})`)).toThrow(name);
  });
});
