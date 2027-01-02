import type { AssigneeFilter, IssueListQuery, IssueSort, IssueTab, Status } from "./types";

export type Route =
  | { name: "queue" }
  | { name: "issues"; filter: IssueListQuery }
  | { name: "new_issue"; projectId?: number }
  | { name: "issue"; projectSlug: string; number: number; commentId?: number }
  | { name: "project_settings"; projectId: number }
  | { name: "settings" }
  | { name: "guide" }
  | { name: "not_found" };

const TABS: readonly IssueTab[] = ["open", "closed"];
const STATUSES: readonly Status[] = ["open", "in_progress", "blocked", "review", "closed"];
const ASSIGNEES: readonly AssigneeFilter[] = ["human", "agent", "none"];
const SORTS: readonly IssueSort[] = ["updated", "newest", "oldest", "comments"];

export function parseRoute(hash: string): Route {
  const [path, search = ""] = hash.replace(/^#/, "").split("?", 2);
  const query = new URLSearchParams(search);
  if (path === "" || path === "/") return { name: "queue" };
  if (path === "/issues") return { name: "issues", filter: parseFilter(query) };
  if (path === "/issues/new") {
    const projectId = idIn(query, "project_id");
    return projectId ? { name: "new_issue", projectId } : { name: "new_issue" };
  }
  const issue = /^\/issues\/([a-z0-9-]{1,40})\/([1-9]\d*)$/.exec(path);
  if (issue && Number.isSafeInteger(Number(issue[2]))) {
    const [projectSlug, number] = [issue[1], Number(issue[2])];
    const commentId = idIn(query, "comment");
    return commentId ? { name: "issue", projectSlug, number, commentId } : { name: "issue", projectSlug, number };
  }
  if (path === "/settings") return { name: "settings" };
  if (path === "/guide") return { name: "guide" };
  const settings = /^\/projects\/(\d+)\/settings$/.exec(path);
  return settings ? { name: "project_settings", projectId: Number(settings[1]) } : { name: "not_found" };
}

/** Leaves out whatever isn't valid. */
function parseFilter(query: URLSearchParams): IssueListQuery {
  const all: IssueListQuery = {
    project_id: idIn(query, "project_id"),
    tab: oneOf(TABS, query.get("tab")),
    status: oneOf(STATUSES, query.get("status")),
    assignee: oneOf(ASSIGNEES, query.get("assignee")),
    label: query.get("label") || undefined,
    sort: oneOf(SORTS, query.get("sort")),
    q: query.get("q") || undefined,
  };
  return Object.fromEntries(Object.entries(all).filter(([, value]) => value !== undefined)) as IssueListQuery;
}

const oneOf = <T extends string>(allowed: readonly T[], value: string | null) => allowed.find((v) => v === value);

function idIn(query: URLSearchParams, name: string): number | undefined {
  const id = Number(/^[1-9]\d*$/.exec(query.get(name) ?? "")?.[0]);
  return Number.isSafeInteger(id) ? id : undefined;
}

/** Links to an issue list, keeping the filter in the address so Back works. */
export function issuesHref(filter: IssueListQuery = {}): string {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== "") query.set(key, String(value));
  }
  return query.size ? `#/issues?${query}` : "#/issues";
}

/** `number` is the one in the project. With a comment, links to that place on the issue's page. */
export const issueHref = (projectSlug: string, number: number, commentId?: number) =>
  `#/issues/${projectSlug}/${number}${commentId === undefined ? "" : `?comment=${commentId}`}`;

/** With a project, it is already chosen in the form. */
export const newIssueHref = (projectId?: number) =>
  projectId === undefined ? "#/issues/new" : `#/issues/new?project_id=${projectId}`;

export const projectSettingsHref = (id: number) => `#/projects/${id}/settings`;

export const globalSettingsHref = () => "#/settings";

export const guideHref = () => "#/guide";

let current = $state.raw<Route>(parseRoute(location.hash));
window.addEventListener("hashchange", () => (current = parseRoute(location.hash)));

export const router = {
  get route(): Route {
    return current;
  },
};
