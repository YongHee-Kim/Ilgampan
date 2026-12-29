import { render, screen } from "@testing-library/svelte";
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
