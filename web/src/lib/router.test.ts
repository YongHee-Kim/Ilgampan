import { expect, it } from "vitest";
import { issuesHref, parseRoute } from "./router.svelte";

it("reads each route", () => {
  expect(parseRoute("")).toEqual({ name: "queue" });
  expect(parseRoute("#/")).toEqual({ name: "queue" });
  expect(parseRoute("#/issues")).toEqual({ name: "issues", filter: {} });
  expect(parseRoute("#/issues/42")).toEqual({ name: "issue", id: 42 });
  expect(parseRoute("#/issues/x")).toEqual({ name: "not_found" });
});

it("keeps filters in the address and ignores bad ones", () => {
  const filter = { project_id: 2, status: "open", label: "a b", q: "x&y?" } as const;
  expect(parseRoute(issuesHref(filter))).toEqual({ name: "issues", filter });
  expect(parseRoute("#/issues?project_id=x&status=nope")).toEqual({ name: "issues", filter: {} });
});
