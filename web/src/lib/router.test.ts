import { expect, it } from "vitest";
import { issueHref, issuesHref, newIssueHref, parseRoute, projectSettingsHref } from "./router.svelte";

it("reads each route", () => {
  expect(parseRoute("")).toStrictEqual({ name: "queue" });
  expect(parseRoute("#/")).toStrictEqual({ name: "queue" });
  expect(parseRoute("#/issues")).toStrictEqual({ name: "issues", filter: {} });
  expect(parseRoute("#/issues/new")).toStrictEqual({ name: "new_issue" });
  expect(parseRoute("#/issues/piano/42")).toStrictEqual({ name: "issue", projectSlug: "piano", number: 42 });
  // These are valid slugs too.
  expect(parseRoute("#/issues/new/1")).toStrictEqual({ name: "issue", projectSlug: "new", number: 1 });
  expect(parseRoute("#/issues/7/1")).toStrictEqual({ name: "issue", projectSlug: "7", number: 1 });
  expect(parseRoute(`#/issues/${"a".repeat(40)}/1`)).toMatchObject({ name: "issue" });
  expect(parseRoute("#/projects/3/settings")).toStrictEqual({ name: "project_settings", projectId: 3 });
  const bad = [
    ...["#/issues/x", "#/issues/42", "#/issues/newer", "#/projects/3", "#/projects/x/settings", "#/projects"],
    ...["#/issues/piano/", "#/issues/piano/0", "#/issues/piano/01", "#/issues/piano/x", "#/issues/piano/-1", "#/issues/piano/1/2"],
    ...["#/issues//1", "#/issues/Piano/1", "#/issues/a_b/1", "#/issues/a%20b/1", `#/issues/${"a".repeat(41)}/1`],
    "#/issues/piano/99999999999999999999",
  ];
  for (const hash of bad) {
    expect(parseRoute(hash), hash).toStrictEqual({ name: "not_found" });
  }
});

it("reads back the links that it makes", () => {
  expect(issueHref("piano", 42)).toBe("#/issues/piano/42");
  expect(issueHref("piano", 42, 18)).toBe("#/issues/piano/42?comment=18");
  expect(newIssueHref()).toBe("#/issues/new");
  expect(newIssueHref(1)).toBe("#/issues/new?project_id=1");
  expect(projectSettingsHref(1)).toBe("#/projects/1/settings");
  expect(issuesHref()).toBe("#/issues");
  expect(parseRoute(issueHref("a-1", 42))).toStrictEqual({ name: "issue", projectSlug: "a-1", number: 42 });
  expect(parseRoute(issueHref("a-1", 42, 18))).toStrictEqual({ name: "issue", projectSlug: "a-1", number: 42, commentId: 18 });
  expect(parseRoute(newIssueHref(1))).toStrictEqual({ name: "new_issue", projectId: 1 });
  expect(parseRoute(projectSettingsHref(1))).toStrictEqual({ name: "project_settings", projectId: 1 });
});

it("keeps filters in the address and ignores bad ones", () => {
  const filter = {
    project_id: 2,
    tab: "closed",
    status: "open",
    assignee: "none",
    label: "a b",
    sort: "comments",
    q: "x&y?",
  } as const;
  expect(parseRoute(issuesHref(filter))).toStrictEqual({ name: "issues", filter });
  expect(parseRoute("#/issues?project_id=x&tab=all&status=nope&assignee=me&sort=size&label=&q=")).toStrictEqual({
    name: "issues",
    filter: {},
  });
  for (const bad of ["0", "-1", "1.5", "x", "", "1e3", "99999999999999999999"]) {
    expect(parseRoute(`#/issues/piano/42?comment=${bad}`), bad).toStrictEqual({ name: "issue", projectSlug: "piano", number: 42 });
    expect(parseRoute(`#/issues/new?project_id=${bad}`), bad).toStrictEqual({ name: "new_issue" });
    expect(parseRoute(`#/issues?project_id=${bad}`), bad).toStrictEqual({ name: "issues", filter: {} });
  }
});
