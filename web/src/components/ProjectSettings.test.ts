import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { MockStore, type HttpError } from "../../mock/store";
import * as api from "../lib/api";
import ProjectSettings from "./ProjectSettings.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  updateProject: vi.fn(),
  deleteProject: vi.fn(),
  listLabels: vi.fn(),
  createLabel: vi.fn(),
  updateLabel: vi.fn(),
  deleteLabel: vi.fn(),
}));

// jsdom can't open dialogs.
HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
  this.open = true;
};

let store: MockStore;
const onChanged = vi.fn();
const onDeleted = vi.fn();

/** Answers as the board does, with its errors. */
async function answer<T>(run: () => T): Promise<T> {
  try {
    return run();
  } catch (err) {
    const { status, message } = err as HttpError;
    throw new api.ApiError(status, message);
  }
}

beforeEach(() => {
  vi.resetAllMocks();
  store = new MockStore();
  store.createProject({ slug: "piano", name: "Piano", repo_tag: "piano-repo" });
  store.createIssue({ project_id: 1, title: "First", labels: ["bug"] });
  store.createIssue({ project_id: 1, title: "Second", labels: ["bug", "question"] });
  store.updateIssue(2, { status: "closed" });
  vi.mocked(api.updateProject).mockImplementation((id, patch) => answer(() => store.updateProject(id, { ...patch })));
  vi.mocked(api.deleteProject).mockImplementation((id) => answer(() => store.deleteProject(id)));
  vi.mocked(api.listLabels).mockImplementation((id) => answer(() => store.listLabels(id)));
  vi.mocked(api.createLabel).mockImplementation((id, input) => answer(() => store.createLabel(id, { ...input })));
  vi.mocked(api.updateLabel).mockImplementation((id, patch) => answer(() => store.updateLabel(id, { ...patch })));
  vi.mocked(api.deleteLabel).mockImplementation((id) => answer(() => store.deleteLabel(id)));
});

const props = () => ({ project: store.listProjects()[0], onChanged, onDeleted });
const button = (name: string) => screen.getByRole<HTMLButtonElement>("button", { name });
const form = (name: string) => within(screen.getByRole("form", { name }));
const type = (el: HTMLElement, value: string) => fireEvent.input(el, { target: { value } });
const row = async (name: string) => (await screen.findByRole("button", { name: `Edit ${name}` })).closest("li")!;
const badge = (el: ParentNode) => el.querySelector<HTMLElement>("[style*='--label-colour']")!;
const colour = (el: HTMLElement) => el.style.getPropertyValue("--label-colour").trim();

it("saves the name and repository, and keeps the slug", async () => {
  const view = render(ProjectSettings, props());
  expect(screen.getByRole("heading", { name: "Settings of Piano" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Back to its issues" }).getAttribute("href")).toBe("#/issues?project_id=1");
  const general = form("General");
  const name = general.getByLabelText<HTMLInputElement>("Name");
  expect(general.getByLabelText<HTMLInputElement>("Slug").readOnly).toBe(true);

  await type(name, "Grand piano ");
  store.createIssue({ project_id: 1, title: "From an agent" });
  await view.rerender(props()); // A live update
  expect(name.value).toBe("Grand piano ");

  vi.mocked(api.updateProject).mockRejectedValueOnce(new api.ApiError(0, "Can't reach the board."));
  await fireEvent.click(button("Save"));
  expect((await general.findByRole("alert")).textContent).toBe("Can't reach the board.");
  expect(name.value).toBe("Grand piano ");
  expect(onChanged).not.toHaveBeenCalled();

  await type(general.getByLabelText("Repository (optional)"), "https://example.com/piano");
  expect(general.queryByRole("alert")).toBeNull();
  await fireEvent.click(button("Save"));
  await general.findByText("Saved.");
  expect(api.updateProject).toHaveBeenLastCalledWith(1, { name: "Grand piano", repo_tag: "https://example.com/piano" });
  expect(onChanged).toHaveBeenCalledOnce();
  await view.rerender(props());
  expect(name.value).toBe("Grand piano");
  expect(screen.getByRole("heading", { name: "Settings of Grand piano" })).toBeTruthy();
});

it("lists the labels with their colour, description and number of issues", async () => {
  render(ProjectSettings, props());
  const bug = await row("bug");
  expect(bug.textContent).toContain("Something isn't working");
  expect(bug.textContent).toContain("2 issues");
  expect(colour(badge(bug))).toBe("#d73a4a");
  expect((await row("question")).textContent).toContain("1 issue");
  expect((await row("invalid")).textContent).toContain("0 issues");
});

it("adds a label, with a preview and the board's reason if it can't", async () => {
  render(ProjectSettings, props());
  await row("bug");
  const add = form("New label");
  const name = add.getByLabelText<HTMLInputElement>("Name");
  const text = add.getByLabelText<HTMLInputElement>("Colour");
  const picker = add.getByLabelText<HTMLInputElement>("Pick a colour");
  const preview = () => badge(screen.getByRole("form", { name: "New label" }));
  expect(button("Add label").disabled).toBe(true);

  await type(name, "Bug");
  await type(picker, "#112233");
  expect(text.value).toBe("#112233");
  expect([preview().textContent, colour(preview())]).toEqual(["bug", "#112233"]);
  await type(text, "#AABBCC");
  expect(picker.value).toBe("#aabbcc");
  await fireEvent.click(button("Add label"));
  expect((await add.findByRole("alert")).textContent).toBe('The project already has a label "bug".');
  expect(name.value).toBe("Bug");

  await type(name, "Tuning");
  expect(add.queryByRole("alert")).toBeNull();
  await type(text, "red");
  await fireEvent.click(button("Add label"));
  expect((await add.findByRole("alert")).textContent).toContain("six hexadecimal digits");
  expect(api.createLabel).toHaveBeenCalledOnce();

  await type(text, "#00ff00");
  await type(add.getByLabelText("Description (optional)"), "Out of tune");
  await fireEvent.click(button("Add label"));
  expect((await row("tuning")).textContent).toContain("Out of tune");
  expect(api.createLabel).toHaveBeenLastCalledWith(1, { name: "Tuning", colour: "#00ff00", description: "Out of tune" });
  expect(onChanged).toHaveBeenCalledOnce();
  expect(name.value).toBe("");
});

it("edits a label in its row, through a live update", async () => {
  const view = render(ProjectSettings, props());
  await fireEvent.click(within(await row("bug")).getByRole("button", { name: "Edit bug" }));
  const edit = form("Edit label");
  const name = edit.getByLabelText<HTMLInputElement>("Name");
  expect(document.activeElement).toBe(name);
  await type(name, "question");
  await type(edit.getByLabelText("Colour"), "#123456");
  expect(colour(badge(screen.getByRole("form", { name: "Edit label" })))).toBe("#123456");
  await view.rerender(props());
  await waitFor(() => expect(api.listLabels).toHaveBeenCalledTimes(2));
  expect(name.value).toBe("question");

  await fireEvent.click(button("Save label"));
  await edit.findByRole("alert");
  await type(name, "defect");
  await fireEvent.click(button("Save label"));
  const defect = await row("defect");
  expect(colour(badge(defect))).toBe("#123456");
  expect(defect.textContent).toContain("2 issues");
  expect(onChanged).toHaveBeenCalledOnce();
  await waitFor(() => expect(document.activeElement).toBe(button("Edit defect")));

  await fireEvent.click(button("Edit defect"));
  await type(form("Edit label").getByLabelText("Name"), "other");
  await fireEvent.click(button("Cancel"));
  expect(button("Edit defect")).toBeTruthy();
  expect(api.updateLabel).toHaveBeenCalledTimes(2);
});

it("deletes a label only after a confirmation that says how many issues have it", async () => {
  render(ProjectSettings, props());
  const bug = await row("bug");
  await fireEvent.click(button("Delete bug"));
  expect(within(bug).getByRole("group").textContent).toMatch(/Delete “bug”\?\s+It is removed from 2 issues\./);
  await fireEvent.click(button("Cancel"));
  expect(within(bug).queryByRole("group")).toBeNull();

  await fireEvent.click(button("Delete bug"));
  expect(api.deleteLabel).not.toHaveBeenCalled();
  await fireEvent.click(button("Delete label"));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Edit bug" })).toBeNull());
  expect(store.getIssue(1).labels).toEqual([]);
  expect(onChanged).toHaveBeenCalledOnce();
});

it("deletes the project only after a confirmation that says what is lost", async () => {
  render(ProjectSettings, props());
  await fireEvent.click(button("Delete project…"));
  const dialog = within(screen.getByRole("dialog", { name: "Delete Piano?" }));
  expect(screen.getByRole("dialog").textContent).toContain("2 issues");
  expect(api.deleteProject).not.toHaveBeenCalled();
  await fireEvent.click(dialog.getByRole("button", { name: "Delete project" }));
  await waitFor(() => expect(onDeleted).toHaveBeenCalledOnce());
  expect(api.deleteProject).toHaveBeenCalledWith(1);
  expect(screen.queryByRole("dialog")).toBeNull();
});
