import { expect, it } from "vitest";
import { issueHref, issuesHref, newIssueHref, parseRoute, projectSettingsHref } from "./router.svelte";

it("reads each route", () => {
  expect(parseRoute("")).toStrictEqual({ name: "queue" });
  expect(parseRoute("#/")).toStrictEqual({ name: "queue" });
  expect(parseRoute("#/issues")).toStrictEqual({ name: "issues", filter: {} });
  expect(parseRoute("#/issues/new")).toStrictEqual({ name: "new_issue" });
  expect(parseRoute("#/issues/42")).toStrictEqual({ name: "issue", id: 42 });
  expect(parseRoute("#/projects/3/settings")).toStrictEqual({ name: "project_settings", projectId: 3 });
  for (const hash of ["#/issues/x", "#/issues/new/1", "#/issues/newer", "#/projects/3", "#/projects/x/settings", "#/projects"]) {
    expect(parseRoute(hash), hash).toStrictEqual({ name: "not_found" });
  }
});

it("reads back the links that it makes", () => {
  expect(issueHref(42)).toBe("#/issues/42");
  expect(issueHref(42, 18)).toBe("#/issues/42?comment=18");
  expect(newIssueHref()).toBe("#/issues/new");
  expect(newIssueHref(1)).toBe("#/issues/new?project_id=1");
  expect(projectSettingsHref(1)).toBe("#/projects/1/settings");
  expect(issuesHref()).toBe("#/issues");
  expect(parseRoute(issueHref(42, 18))).toStrictEqual({ name: "issue", id: 42, commentId: 18 });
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
    expect(parseRoute(`#/issues/42?comment=${bad}`), bad).toStrictEqual({ name: "issue", id: 42 });
    expect(parseRoute(`#/issues/new?project_id=${bad}`), bad).toStrictEqual({ name: "new_issue" });
    expect(parseRoute(`#/issues?project_id=${bad}`), bad).toStrictEqual({ name: "issues", filter: {} });
  }
});
