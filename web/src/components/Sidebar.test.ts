import { fireEvent, render, screen } from "@testing-library/svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError, createProject } from "../lib/api";
import type { Route } from "../lib/router.svelte";
import type { Project } from "../lib/types";
import Sidebar from "./Sidebar.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  createProject: vi.fn(),
}));

const project: Project = {
  id: 1,
  slug: "piano",
  name: "Piano",
  repo_tag: "piano-repo",
  created_at: "2026-12-29T21:30:00Z",
  counts: { open: 1, in_progress: 2, review: 3, closed: 4 },
};
const input = (label: RegExp | string) => screen.getByLabelText<HTMLInputElement>(label);

beforeEach(() => vi.resetAllMocks());

it("suggests a slug until it is edited, and shows a conflict beside it", async () => {
  vi.mocked(createProject).mockRejectedValue(new ApiError(409, 'The slug "cafe-synth" is already used.'));
  render(Sidebar, { projects: [project], route: { name: "queue" }, onChanged: vi.fn() });
  await fireEvent.click(screen.getByRole("button", { name: "New project" }));
  await fireEvent.input(input("Name"), { target: { value: " Café  Synth! " } });
  expect(input(/^Slug/).value).toBe("cafe-synth");

  await fireEvent.click(screen.getByRole("button", { name: "Create" }));
  const alert = await screen.findByRole("alert");
  expect(input(/^Slug/).getAttribute("aria-describedby")).toBe(alert.id);
  expect(input("Name").value).toBe(" Café  Synth! ");

  await fireEvent.input(input(/^Slug/), { target: { value: "mine" } });
  expect(screen.queryByRole("alert")).toBeNull();
  await fireEvent.input(input("Name"), { target: { value: "Other" } });
  expect(input(/^Slug/).value).toBe("mine");
});

it("links to the settings of the project on screen only, and marks the page that is open", async () => {
  const projects = [project, { ...project, id: 2, slug: "shaders", name: "Shaders", repo_tag: "" }];
  const at = (route: Route) => ({ projects, route, onChanged: vi.fn() });
  const settings = () => screen.queryByRole("link", { name: "Settings" });
  const current = () => screen.getAllByRole("link").filter((link) => link.getAttribute("aria-current") === "page");

  const view = render(Sidebar, at({ name: "issues", filter: {} }));
  expect(settings()).toBeNull();
  await view.rerender(at({ name: "issues", filter: { project_id: 2 } }));
  expect(settings()?.getAttribute("href")).toBe("#/projects/2/settings");
  expect(current().map((link) => link.getAttribute("href"))).toEqual(["#/issues?project_id=2"]);
  await view.rerender(at({ name: "project_settings", projectId: 2 }));
  expect(current()).toEqual([settings()]);
});

it("leaves deleting, the repository and the status to other pages", () => {
  render(Sidebar, { projects: [project], route: { name: "issues", filter: { project_id: 1 } }, onChanged: vi.fn() });
  expect(screen.queryByRole("button", { name: /Delete/ })).toBeNull();
  expect(screen.queryByText("piano-repo")).toBeNull();
  expect(screen.queryByText("Any status")).toBeNull();
});
