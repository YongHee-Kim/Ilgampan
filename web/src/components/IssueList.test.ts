import { fireEvent, render, screen, within } from "@testing-library/svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { seededStore } from "../../mock/seed";
import { ApiError, listLabels } from "../lib/api";
import type { IssueListQuery, IssueSummary } from "../lib/types";
import IssueList from "./IssueList.svelte";
import IssueListLabel from "./IssueListLabel.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  listLabels: vi.fn(),
}));

const store = seededStore();
const props = () => ({
  heading: "Piano synth",
  issues: store.listIssues(new URLSearchParams("project_id=1")),
  emptyText: "",
  filter: { project_id: 1, status: "open" as const },
  showFilter: true,
  projects: store.listProjects(),
});
beforeEach(() => void vi.mocked(listLabels).mockImplementation(async (id) => store.listLabels(id)));

const [sample] = store.listIssues(new URLSearchParams("project_id=1"));
const issue = (id: number, more: Partial<IssueSummary> = {}): IssueSummary => ({
  ...sample,
  id,
  number: id + 20,
  title: `Issue ${id}`,
  status: "open",
  labels: [],
  assignee: "",
  comment_count: 0,
  updated_at: `2026-12-0${id}T10:00:00Z`,
  ...more,
});
const list = (issues: IssueSummary[], filter: IssueListQuery, more = {}) => ({ ...props(), issues, filter, ...more });
const titles = () => screen.queryAllByRole("link", { name: /^Issue \d$/ }).map((link) => link.textContent);
const href = (name: string | RegExp) => screen.getByRole("link", { name }).getAttribute("href");
/** The texts and addresses that a menu offers. */
async function openMenu(name: string) {
  await fireEvent.click(screen.getByRole("button", { name }));
  return within(screen.getByRole("list", { name })).getAllByRole<HTMLAnchorElement>("link");
}
const text = (link: HTMLElement) => link.querySelector("span:last-child")!.textContent;

it("adds a clicked label to the filter", () => {
  render(IssueList, props());
  const link = screen.getByRole("link", { name: "bass" });
  expect(link.getAttribute("href")).toBe("#/issues?project_id=1&status=open&label=bass");
  expect(link.title).toBe("Show issues labelled bass");
});

it("shows a label in its colour with its description, also without a link", async () => {
  const label = { name: "bug", colour: "#d73a4a", description: "Something isn't working" };
  const view = render(IssueListLabel, { label, filter: { sort: "newest", assignee: "none" } });
  const link = screen.getByRole("link", { name: "bug" });
  expect(link.getAttribute("href")).toBe("#/issues?sort=newest&assignee=none&label=bug");
  expect(link.title).toBe("Something isn't working");
  expect(link.style.getPropertyValue("--label-colour").trim()).toBe("#d73a4a");

  await view.rerender({ label, link: false });
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.getByText("bug").title).toBe("Something isn't working");
  await view.rerender({ label: { ...label, description: "" }, link: false });
  expect(screen.getByText("bug").title).toBe("Label: bug");
});

it("hides the last verdict while a newer review is waiting", async () => {
  const [issue] = store.listIssues(new URLSearchParams("project_id=1"));
  const show = (status: "review" | "in_progress") => ({
    ...props(),
    filter: { project_id: 1 },
    issues: [{ ...issue, status, latest_verdict: "red" as const }],
  });
  const view = render(IssueList, show("review"));
  expect(screen.getByText("In review")).toBeTruthy();
  expect(screen.queryByText("Changes requested")).toBeNull();
  await view.rerender(show("in_progress"));
  expect(screen.getByText("Changes requested")).toBeTruthy();
});

it("shows open issues first, and counts both tabs whatever the status", async () => {
  const issues = [
    issue(5, { status: "closed", assignee: "agent" }),
    issue(4, { status: "review", assignee: "agent" }),
    issue(3, { assignee: "human" }),
    issue(2, { status: "in_progress" }),
    issue(1, { status: "closed" }),
  ];
  const view = render(IssueList, list(issues, { project_id: 1 }));
  expect(titles()).toEqual(["Issue 4", "Issue 3", "Issue 2"]);
  expect(screen.getByRole("link", { name: "Open (3)" }).getAttribute("aria-current")).toBe("true");
  expect(href("Closed (2)")).toBe("#/issues?project_id=1&tab=closed");

  await view.rerender(list(issues, { status: "review", sort: "oldest" }));
  expect(titles()).toEqual(["Issue 4"]);
  expect(href("Open (3)")).toBe("#/issues?sort=oldest");
  expect(href("Closed (2)")).toBe("#/issues?sort=oldest&tab=closed");
  expect(href("Remove filter: In review")).toBe("#/issues?sort=oldest");

  await view.rerender(list(issues, { tab: "closed" }));
  expect(titles()).toEqual(["Issue 5", "Issue 1"]);
  expect(screen.queryByRole("button", { name: "Status" })).toBeNull();
  await view.rerender(list(issues, { status: "closed" })); // An old link
  expect(titles()).toEqual(["Issue 5", "Issue 1"]);

  await view.rerender(list(issues, { assignee: "none" }));
  expect(titles()).toEqual(["Issue 2"]);
  expect(href("Closed (1)")).toBe("#/issues?assignee=none&tab=closed");
  expect(href("Remove filter: Assignee: Unassigned")).toBe("#/issues");
  await view.rerender(list(issues, { assignee: "human", tab: "closed" }));
  expect(screen.getByText("No closed issues found.")).toBeTruthy();
});

it("sorts the issues", async () => {
  const issues = [
    issue(2, { updated_at: "2026-12-09T10:00:00Z", comment_count: 1 }),
    issue(1, { updated_at: "2026-12-08T10:00:00Z", comment_count: 4 }),
    issue(3, { updated_at: "2026-12-07T10:00:00Z", comment_count: 1 }),
  ];
  const view = render(IssueList, list(issues, {}));
  expect(titles()).toEqual(["Issue 2", "Issue 1", "Issue 3"]);
  await view.rerender(list(issues, { sort: "newest" }));
  expect(titles()).toEqual(["Issue 3", "Issue 2", "Issue 1"]);
  await view.rerender(list(issues, { sort: "oldest" }));
  expect(titles()).toEqual(["Issue 1", "Issue 2", "Issue 3"]);
  await view.rerender(list(issues, { sort: "comments" }));
  expect(titles()).toEqual(["Issue 1", "Issue 2", "Issue 3"]);
});

it("shows the queue as it is, without tabs or menus", () => {
  render(IssueList, list([issue(1, { status: "review" }), issue(2, { status: "review" })], { status: "review" }, { showFilter: false }));
  expect(titles()).toEqual(["Issue 1", "Issue 2"]);
  expect(screen.queryByRole("link", { name: /^Open \(/ })).toBeNull();
  expect(screen.queryByRole("button", { name: "Sort" })).toBeNull();
});

it("has menus of links that keep the rest of the filter", async () => {
  render(IssueList, list([], { project_id: 1, q: "a", status: "review" }));
  const status = await openMenu("Status");
  expect(status.map(text)).toEqual(["Any open", "Open", "In progress", "Blocked", "In review"]);
  expect(status.map((link) => link.getAttribute("aria-current"))).toEqual([null, null, null, null, "true"]);
  expect(status[0].getAttribute("href")).toBe("#/issues?project_id=1&q=a");

  const assignee = await openMenu("Assignee");
  expect(screen.queryByRole("list", { name: "Status" })).toBeNull();
  expect(assignee.map(text)).toEqual(["Any", "User", "GPT", "Unassigned"]);
  expect(assignee[3].getAttribute("href")).toBe("#/issues?project_id=1&q=a&status=review&assignee=none");

  const sort = await openMenu("Sort");
  expect(sort.map(text)).toEqual(["Recently updated", "Newest", "Oldest", "Most commented"]);
  expect(sort[0].getAttribute("aria-current")).toBe("true");
  expect(sort[3].getAttribute("href")).toBe("#/issues?project_id=1&q=a&status=review&sort=comments");

  await fireEvent.keyDown(sort[0], { key: "Escape" });
  expect(screen.queryByRole("list", { name: "Sort" })).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Sort" }));
  await openMenu("Sort");
  await fireEvent.click(document.body);
  expect(screen.queryByRole("list", { name: "Sort" })).toBeNull();
});

it("offers all labels of a project, or those on the issues", async () => {
  const bass = { name: "bass", colour: "#112233", description: "" };
  const issues = [issue(1, { labels: [bass] }), issue(2, { labels: [{ ...bass, name: "audio" }, bass] })];
  const view = render(IssueList, list(issues, { project_id: 2 }));
  await vi.waitFor(() => expect(listLabels).toHaveBeenCalledWith(2, expect.anything()));
  const names = store.listLabels(2).map((l) => l.name);
  await openMenu("Label");
  await vi.waitFor(() =>
    expect(within(screen.getByRole("list", { name: "Label" })).getAllByRole("link").map(text)).toEqual(["Any", ...names]),
  );
  await fireEvent.click(document.body);

  await view.rerender(list(issues, {}));
  const links = await openMenu("Label");
  expect(links.map(text)).toEqual(["Any", "audio", "bass"]);
  expect(links[2].getAttribute("href")).toBe("#/issues?label=bass");
  await fireEvent.click(document.body);

  vi.mocked(listLabels).mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await view.rerender(list(issues, { project_id: 1 }));
  expect((await openMenu("Label")).map(text)).toEqual(["Any", "audio", "bass"]);
});

it("says who opened an issue, who has it, and its project where that isn't clear", async () => {
  const issues = [
    issue(1, { author: "human", assignee: "agent", waiting_on: "agent" }),
    issue(2, { author: "agent", agent_name: "claude" }),
  ];
  const view = render(IssueList, list(issues, {}));
  const row = (id: number) => screen.getByRole("link", { name: `Issue ${id}` }).closest("li")!.textContent!.replace(/\s+/g, " ");
  expect(row(1)).toMatch(/#21 .*opened .* by You.*piano-synth.*Assigned to GPT.*Updated .*Waiting for an agent/);
  expect(href("Issue 1")).toBe("#/issues/piano-synth/21");
  expect(row(2)).toMatch(/opened .* by claude/);
  expect(row(2)).not.toContain("Assigned");
  await view.rerender(list(issues, { project_id: 1 }));
  expect(row(1)).not.toContain("piano-synth");
});

it("links to a new issue, the settings and the repository of a project", async () => {
  const [project] = store.listProjects();
  const at = (repo_tag: string) => list([], { project_id: project.id }, { projects: [{ ...project, repo_tag }] });
  const view = render(IssueList, at("https://example.com/piano"));
  expect(href("New issue")).toBe(`#/issues/new?project_id=${project.id}`);
  expect(href("Settings")).toBe(`#/projects/${project.id}/settings`);
  const repository = screen.getByRole<HTMLAnchorElement>("link", { name: "https://example.com/piano" });
  expect([repository.target, repository.rel]).toEqual(["_blank", "noopener noreferrer"]);

  for (const tag of ["piano-synth", "javascript:alert(1)//https://example.com"]) {
    await view.rerender(at(tag));
    expect(screen.getByText(tag).closest("a")).toBeNull();
  }
  await view.rerender(list([], {}));
  expect(href("New issue")).toBe("#/issues/new");
  expect(screen.queryByRole("link", { name: "Settings" })).toBeNull();
});
