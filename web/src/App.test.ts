import { render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MockStore } from "../mock/store";
import App from "./App.svelte";

let store: MockStore;
let sources: EventTarget[];

beforeEach(() => {
  store = new MockStore();
  const project = store.createProject({ slug: "demo", name: "Demo" });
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
  vi.stubGlobal("fetch", async (path: string) => {
    const url = new URL(path, "http://localhost");
    const id = /issues\/(\d+)/.exec(url.pathname)?.[1];
    if (url.pathname === "/api/projects") return Response.json(store.listProjects());
    return Response.json(id ? store.getIssue(Number(id)) : store.listIssues(url.searchParams));
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  location.hash = "";
});

it("adds a new review to the queue and shows a toast, without a reload", async () => {
  render(App);
  await screen.findByText("Nothing to review.");
  store.onEvent = ({ type, ...data }) =>
    sources[0].dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
  store.postReview(1, "Ready");
  expect(await screen.findByRole("link", { name: "First" })).toBeTruthy();
  expect(await screen.findByRole("link", { name: "New review on #1" })).toBeTruthy();
});

it("names the page in the tab's title, with the number of reviews waiting first", async () => {
  render(App);
  await waitFor(() => expect(document.title).toBe("To review · Review board"));
  location.hash = "#/issues/1";
  await waitFor(() => expect(document.title).toBe("#1 First · Review board"));
  location.hash = "#/issues?project_id=1";
  await waitFor(() => expect(document.title).toBe("Demo · Review board"));
  location.hash = "#/nowhere";
  await waitFor(() => expect(document.title).toBe("Review board"));

  location.hash = "#/issues/1";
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
  location.hash = "#/issues/1";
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
