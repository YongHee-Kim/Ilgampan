// @vitest-environment node
import { existsSync, readFileSync } from "node:fs";
import { expect, it } from "vitest";

it("has a tab icon from the board itself, which its content policy allows", () => {
  const page = readFileSync("index.html", "utf8");
  const href = /<link rel="icon" href="([^"]*)"/.exec(page)?.[1] ?? "";
  expect(href).toBe("/favicon.svg");
  expect(existsSync(`public${href}`)).toBe(true);
  // A style element or a script in it would be refused.
  expect(readFileSync(`public${href}`, "utf8")).not.toMatch(/<style|<script/);
});
