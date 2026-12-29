import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ApiError, createProject, deleteProject } from "../lib/api";
import type { Project } from "../lib/types";
import Sidebar from "./Sidebar.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  createProject: vi.fn(),
  deleteProject: vi.fn(),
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
afterEach(() => void (location.hash = ""));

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

it("deletes a project only after a confirmation that says what is lost", async () => {
  // jsdom can't open dialogs.
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.open = true;
  };
  vi.mocked(deleteProject).mockResolvedValue(undefined);
  const onChanged = vi.fn();
  render(Sidebar, { projects: [project], route: { name: "issues", filter: { project_id: 1 } }, onChanged });
  await fireEvent.click(screen.getByRole("button", { name: /^Delete project/ }));
  expect(screen.getByRole("dialog").textContent).toContain("10 issues");
  expect(deleteProject).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByRole("button", { name: "Delete project" }));
  await waitFor(() => expect(onChanged).toHaveBeenCalled());
  expect(deleteProject).toHaveBeenCalledWith(1);
  expect(location.hash).toBe("#/issues");
  expect(screen.queryByRole("dialog")).toBeNull();
});
