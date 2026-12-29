import type { IssueFilter, Status } from "./types";

export type Route =
  | { name: "queue" }
  | { name: "issues"; filter: IssueFilter }
  | { name: "issue"; id: number }
  | { name: "not_found" };

const STATUSES: readonly string[] = ["open", "in_progress", "review", "closed"];

export function parseRoute(hash: string): Route {
  const [path, query = ""] = hash.replace(/^#/, "").split("?", 2);
  if (path === "" || path === "/") return { name: "queue" };
  if (path === "/issues") return { name: "issues", filter: parseFilter(new URLSearchParams(query)) };
  const match = /^\/issues\/(\d+)$/.exec(path);
  return match ? { name: "issue", id: Number(match[1]) } : { name: "not_found" };
}

function parseFilter(query: URLSearchParams): IssueFilter {
  const filter: IssueFilter = {};
  const projectId = Number(query.get("project_id"));
  const status = query.get("status") ?? "";
  if (Number.isInteger(projectId) && projectId > 0) filter.project_id = projectId;
  if (STATUSES.includes(status)) filter.status = status as Status;
  if (query.get("label")) filter.label = query.get("label")!;
  if (query.get("q")) filter.q = query.get("q")!;
  return filter;
}

/** Links to an issue list, keeping the filter in the address so Back works. */
export function issuesHref(filter: IssueFilter = {}): string {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== "") query.set(key, String(value));
  }
  return query.size ? `#/issues?${query}` : "#/issues";
}

export const issueHref = (id: number) => `#/issues/${id}`;

let current = $state.raw<Route>(parseRoute(location.hash));
window.addEventListener("hashchange", () => (current = parseRoute(location.hash)));

export const router = {
  get route(): Route {
    return current;
  },
};
