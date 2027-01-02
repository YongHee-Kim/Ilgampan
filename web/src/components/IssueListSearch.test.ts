import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MockStore } from "../../mock/store";
import App from "../App.svelte";

let searches: (string | null)[];

beforeEach(async () => {
  const store = new MockStore();
  const project = store.createProject({ slug: "demo", name: "Demo" });
  store.createIssue({ project_id: project.id, title: "Softer hammers" });
  store.createIssue({ project_id: project.id, title: "Deeper bass" });
  searches = [];
  vi.stubGlobal(
    "EventSource",
    class extends EventTarget {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (path: string) => {
    const url = new URL(path, "http://localhost");
    if (url.pathname === "/api/update") return Response.json({ version: "dev", can_update: false, state: "idle", error: "" });
    if (url.pathname === "/api/projects") return Response.json(store.listProjects());
    if (url.pathname.endsWith("/labels")) return Response.json(store.listLabels(project.id));
    searches.push(url.searchParams.get("q"));
    return Response.json(store.listIssues(url.searchParams));
  });
  await go("#/issues?project_id=1&status=open");
  render(App);
  await screen.findByRole("link", { name: "Deeper bass" });
});
afterEach(async () => {
  vi.unstubAllGlobals();
  await go("");
});

/** Waits until the page has seen the new address, so that it can't reach the next test. */
async function go(hash: string) {
  if (location.hash === hash) return;
  const seen = new Promise((resolve) => window.addEventListener("hashchange", resolve, { once: true }));
  location.hash = hash;
  await seen;
}
const box = () => screen.getByRole<HTMLInputElement>("searchbox", { name: "Search issues" });
const type = (value: string) => fireEvent.input(box(), { target: { value } });

it("searches once after a pause, keeps the other filters and keeps the focus", async () => {
  const before = box();
  before.focus();
  await type("ham");
  await type("hammers");
  expect(location.hash).toBe("#/issues?project_id=1&status=open");
  await waitFor(() => expect(screen.queryByRole("link", { name: "Deeper bass" })).toBeNull());
  expect(screen.getByRole("link", { name: "Softer hammers" })).toBeTruthy();
  expect(location.hash).toBe("#/issues?project_id=1&status=open&q=hammers");
  expect(searches).toEqual([null, "hammers"]);
  expect(document.activeElement).toBe(before);
});

it("names a search without results, and clears it", async () => {
  await type("organ");
  await screen.findByText("No issues match “organ”.");
  await fireEvent.click(screen.getByRole("button", { name: "Clear search" }));
  await screen.findByRole("link", { name: "Deeper bass" });
  expect(location.hash).toBe("#/issues?project_id=1&status=open");
  expect(box().value).toBe("");
  expect(document.activeElement).toBe(box());
  expect(screen.queryByRole("button", { name: "Clear search" })).toBeNull();
});

it("follows the address", async () => {
  await go("#/issues?q=bass");
  await waitFor(() => expect(box().value).toBe("bass"));
  await go("#/issues");
  await waitFor(() => expect(box().value).toBe(""));
});

it("forgets an unfinished search when the user leaves the list", async () => {
  await type("bass");
  await go("#/");
  await screen.findByText("Nothing to review.");
  await new Promise((resolve) => setTimeout(resolve, 350));
  expect(location.hash).toBe("#/");
});

it("focuses the box with /, but not from another text field", async () => {
  await fireEvent.click(screen.getByRole("button", { name: "New project" }));
  const name = screen.getByLabelText("Name");
  name.focus();
  expect(await fireEvent.keyDown(name, { key: "/" })).toBe(true); // Not prevented, so it is typed
  expect(document.activeElement).toBe(name);

  name.blur();
  expect(await fireEvent.keyDown(document.body, { key: "/" })).toBe(false);
  expect(document.activeElement).toBe(box());
});
