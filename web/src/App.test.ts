import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MockStore, type HttpError } from "../mock/store";
import App from "./App.svelte";
import { drafts } from "./lib/drafts.svelte";

let store: MockStore;
let sources: EventTarget[];
let requests: string[];

/** Waits until the page has seen the new address. */
async function go(hash: string) {
  if (location.hash === hash) return;
  const seen = new Promise((resolve) => window.addEventListener("hashchange", resolve, { once: true }));
  location.hash = hash;
  await seen;
}

/** From now on, the page hears of every change in the store. */
function connect() {
  store.onEvent = ({ type, ...data }) =>
    sources[0].dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
}

beforeEach(() => {
  store = new MockStore();
  const project = store.createProject({ slug: "demo", name: "Demo" }); // Its id is 1.
  store.createIssue({ project_id: project.id, title: "First" });
  sources = [];
  vi.stubGlobal(
    "EventSource",
    class extends EventTarget {
      static readonly CLOSED = 2;
      readyState = 0;
      constructor() {
        super();
        sources.push(this);
      }
      close() {}
    },
  );
  localStorage.clear();
  drafts.reload();
  Element.prototype.scrollIntoView = vi.fn();
  requests = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    requests.push(path);
    const url = new URL(path, "http://localhost");
    const method = init?.method ?? "GET";
    try {
      if (url.pathname === "/api/update") return Response.json({ version: "v1.0.0", can_update: true, latest: "", state: "idle", error: "" });
      if (url.pathname === "/api/projects") return Response.json(store.listProjects());
      const labelsMatch = /^\/api\/projects\/(\d+)\/labels$/.exec(url.pathname);
      if (labelsMatch) return Response.json(store.listLabels(Number(labelsMatch[1])));
      if (url.pathname === "/api/refs") return Response.json(store.getRefs(url.searchParams));
      const numberMatch = /^\/api\/issues\/([a-z0-9-]+)\/(\d+)$/.exec(url.pathname);
      if (numberMatch) return Response.json(store.getIssueByNumber(numberMatch[1], Number(numberMatch[2])));
      const issueMatch = /^\/api\/issues\/(\d+)$/.exec(url.pathname);
      if (issueMatch && method === "DELETE") {
        store.deleteIssue(Number(issueMatch[1]));
        return new Response(null, { status: 204 });
      }
      if (url.pathname === "/api/issues" && method === "POST") {
        return Response.json(store.createIssue(JSON.parse(init!.body as string)), { status: 201 });
      }
      return Response.json(issueMatch ? store.getIssue(Number(issueMatch[1])) : store.listIssues(url.searchParams));
    } catch (err) {
      const { status, message } = err as HttpError;
      return Response.json({ error: message }, { status });
    }
  });
});
afterEach(async () => {
  vi.unstubAllGlobals();
  await go("");
});

it("adds a new review to the queue and shows a toast, without a reload", async () => {
  render(App);
  await screen.findByText("Nothing to review.");
  store.onEvent = ({ type, ...data }) =>
    sources[0].dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
  store.postReview(1, "Ready");
  expect(await screen.findByRole("link", { name: "First" })).toBeTruthy();
  expect(await screen.findByRole("link", { name: "New review on demo #1" })).toBeTruthy();
});

it("names the page in the tab's title, with the number of reviews waiting first", async () => {
  render(App);
  await waitFor(() => expect(document.title).toBe("To review · Review board"));
  location.hash = "#/issues/demo/1";
  await waitFor(() => expect(document.title).toBe("#1 First · Review board"));
  location.hash = "#/issues?project_id=1";
  await waitFor(() => expect(document.title).toBe("Demo · Review board"));
  location.hash = "#/nowhere";
  await waitFor(() => expect(document.title).toBe("Review board"));

  location.hash = "#/issues/demo/1";
  store.onEvent = ({ type, ...data }) =>
    sources[0].dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
  store.postReview(1, "Ready");
  await waitFor(() => expect(document.title).toBe("(1) #1 First · Review board"));
});

it("says that the board has stopped, but not for a short restart", async () => {
  render(App);
  await screen.findByText("Nothing to review.");
  vi.useFakeTimers();
  const bar = () => screen.queryByText("Can't reach the board. Unposted text is kept.");
  const stream = (type: string) => sources[0].dispatchEvent(new Event(type));
  const wait = (ms: number) => vi.advanceTimersByTimeAsync(ms);
  try {
    stream("error");
    await wait(3500);
    expect(bar()).toBeNull();
    stream("open");
    await wait(10_000);
    expect(bar()).toBeNull();

    // Each failed try says "error" again, which mustn't start the wait afresh.
    stream("error");
    await wait(3000);
    stream("error");
    await wait(2500);
    expect(bar()?.parentElement?.getAttribute("role")).toBe("status");
    stream("open");
    await wait(0);
    expect(bar()).toBeNull();
  } finally {
    vi.useRealTimers();
  }
});

it("keeps a half-written comment when the issue updates", async () => {
  location.hash = "#/issues/demo/1";
  render(App);
  const box = (await screen.findByLabelText("Comment")) as HTMLTextAreaElement;
  box.value = "Half a thought";
  box.dispatchEvent(new Event("input", { bubbles: true }));
  store.onEvent = ({ type, ...data }) =>
    sources[0].dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
  store.agentReply(1, "Agent reply arrived");
  await screen.findByText("Agent reply arrived");
  expect(screen.getByLabelText<HTMLTextAreaElement>("Comment").value).toBe("Half a thought");
});

it("explains that the issue on screen was deleted, and keeps what was written", async () => {
  await go("#/issues/demo/1");
  render(App);
  const box = (await screen.findByLabelText("Comment")) as HTMLTextAreaElement;
  box.value = "Half a thought";
  box.dispatchEvent(new Event("input", { bubbles: true }));
  connect();
  store.deleteIssue(1);
  expect((await screen.findByRole("alert")).textContent).toContain("Issue #1 doesn't exist. It may have been deleted.");
  expect(screen.getByLabelText<HTMLTextAreaElement>("Comment").value).toBe("Half a thought");
});

it("takes a deleted issue off the list and out of the counts", async () => {
  await go("#/issues");
  render(App);
  await screen.findByRole("link", { name: "First" });
  await screen.findByTitle("1 not closed");
  connect();
  store.deleteIssue(1);
  await screen.findByText("No issues found.");
  await screen.findByTitle("0 not closed");
});

it("asks the board only for what it can filter by", async () => {
  await go("#/issues?project_id=1&tab=closed&sort=oldest&assignee=none");
  render(App);
  await screen.findByText("No closed issues found.");
  expect(requests).toContain("/api/issues?project_id=1");

  const projectFetches = requests.filter((path) => path === "/api/issues?project_id=1").length;
  await go("#/issues?project_id=1&status=in_progress");
  await screen.findByText("No open issues found.");
  expect(requests.filter((path) => path.includes("status="))).toEqual([]);
  expect(requests.filter((path) => path === "/api/issues?project_id=1")).toHaveLength(projectFetches);

  await go("#/issues?assignee=human&tab=open");
  await screen.findByText("No issues found.");
  expect(requests).toContain("/api/issues?assignee=human");
});

it("opens the pages for a new issue and for a project's settings", async () => {
  await go("#/issues/new?project_id=1");
  render(App);
  await screen.findByRole("form", { name: "New issue" });
  expect(document.title).toBe("New issue · Review board");
  await waitFor(() => expect(requests).toContain("/api/projects/1/labels"));
  expect(screen.getByLabelText<HTMLSelectElement>("Project").selectedOptions[0].textContent).toBe("Demo");
  screen.getByRole("button", { name: "Cancel" }).click();
  await screen.findByRole("link", { name: "First" });
  expect(location.hash).toBe("#/issues?project_id=1");

  await go("#/projects/1/settings");
  await screen.findByRole("heading", { name: "Settings of Demo" });
  expect(document.title).toBe("Settings of Demo · Review board");
  await go("#/projects/9/settings");
  await screen.findByText(/This project doesn't exist/);
  expect(requests.filter((path) => path.startsWith("/api/issues"))).toEqual(["/api/issues?project_id=1"]);
});

it("shows mentioned_in in the sidebar and focuses ?comment=N", async () => {
  store.createIssue({ project_id: 1, title: "Follow-up", body: "Related to #1" });
  const reply = store.agentReply(1, "Target comment", undefined, "claude");
  await go(`#/issues/demo/1?comment=${reply.id}`);
  render(App);
  await screen.findByRole("heading", { name: "Mentioned in" });
  await screen.findByRole("link", { name: /Follow-up/ });
  const target = (await screen.findByText("Target comment")).closest<HTMLElement>("[data-comment-id]")!;
  await waitFor(() => expect(document.activeElement).toBe(target));
  expect(Element.prototype.scrollIntoView).toHaveBeenCalled();
});

describe("with two projects that both have a #1", () => {
  beforeEach(() => {
    const other = store.createProject({ slug: "other", name: "Other" });
    store.createIssue({ project_id: other.id, title: "Second" }); // Its id is 2 and its number 1.
  });

  it("opens the one that the address names", async () => {
    await go("#/issues/other/1");
    render(App);
    await screen.findByRole("heading", { name: /Second/ });
    expect(document.title).toBe("#1 Second · Review board");
    await go("#/issues/demo/1");
    await screen.findByRole("heading", { name: /First/ });
    expect(screen.queryByRole("heading", { name: /Second/ })).toBeNull();
    expect(requests.filter((path) => path.startsWith("/api/issues"))).toEqual(["/api/issues/other/1", "/api/issues/demo/1"]);
    await go("#/issues/other/2"); // An id, not a number
    expect((await screen.findByRole("alert")).textContent).toContain("Issue #2 doesn't exist.");
  });

  it("fetches it again only for its own changes", async () => {
    await go("#/issues/other/1");
    render(App);
    await screen.findByRole("heading", { name: /Second/ });
    connect();
    const fetches = () => requests.filter((path) => path === "/api/issues/other/1").length;
    store.agentReply(1, "In demo");
    store.updateIssue(1, { title: "Changed" });
    store.agentReply(2, "In other");
    await screen.findByText("In other");
    expect(fetches()).toBe(2);
  });

  it("names the project of a new review, and links to it", async () => {
    render(App);
    await screen.findByText("Nothing to review.");
    connect();
    store.postReview(2, "Ready");
    const toast = await screen.findByRole("link", { name: "New review on other #1" });
    expect(toast.getAttribute("href")).toBe("#/issues/other/1");
  });

  it("goes to a new issue by its number", async () => {
    await go("#/issues/new?project_id=2");
    render(App);
    await fireEvent.input(await screen.findByLabelText("Title"), { target: { value: "Third" } });
    await fireEvent.click(screen.getByRole("button", { name: "Create issue" }));
    await screen.findByRole("heading", { name: /Third/ });
    expect(location.hash).toBe("#/issues/other/2");
  });
});

it("opens new tabs of the board's own window in the browser", async () => {
  const postMessage = vi.fn();
  vi.stubGlobal("chrome", { webview: { postMessage } });
  try {
    render(App);
    await screen.findByText("Nothing to review.");
    const link = document.createElement("a");
    link.href = "/api/media/1";
    document.body.append(link);
    link.addEventListener("click", (event) => event.preventDefault(), { once: true });
    await fireEvent.click(link);
    expect(postMessage).not.toHaveBeenCalledWith(expect.stringContaining("open-external"));
    link.target = "_blank";
    await fireEvent.click(link);
    expect(postMessage).toHaveBeenCalledWith(`open-external:${location.origin}/api/media/1`);
    link.remove();
  } finally {
    vi.stubGlobal("chrome", undefined);
  }
});
