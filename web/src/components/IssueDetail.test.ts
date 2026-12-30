import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { seededStore } from "../../mock/seed";
import type { MockStore } from "../../mock/store";
import { ApiError, updateIssue } from "../lib/api";
import { drafts } from "../lib/drafts.svelte";
import type { IssueDetail as Issue } from "../lib/types";
import IssueDetail from "./IssueDetail.svelte";
import { reuse } from "./IssueDetailReuse";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  updateIssue: vi.fn(),
}));

const seen = vi.hoisted(() => ({ lists: [] as unknown[] }));
vi.mock("./Attachments.svelte", async () => {
  const { default: Probe } = await import("./IssueDetailProbe.test.svelte");
  return { default: Probe };
});
vi.stubGlobal("recordAttachments", (list: unknown) => seen.lists.push(list));

const update = vi.mocked(updateIssue);
let store: MockStore;
let id: number;
let issue: Issue;

/** A fresh copy, as fetch would give. */
const fetched = () => structuredClone(store.getIssue(id));

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  drafts.reload();
  seen.lists.length = 0;
  store = seededStore();
  id = store.listIssues(new URLSearchParams("status=review")).find((i) => i.title.includes("echo"))!.id;
  issue = fetched();
});

it("saves only the edited field, and puts the focus back", async () => {
  const onChanged = vi.fn();
  update.mockImplementation(async (issueId, patch) => store.updateIssue(issueId, { ...patch }));
  render(IssueDetail, { issue, onChanged });
  await fireEvent.click(screen.getByRole("button", { name: "Edit labels" }));
  await fireEvent.input(screen.getByLabelText("New labels"), { target: { value: "Audio, , bass" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(update).toHaveBeenCalledWith(id, { labels: ["Audio", "bass"] });
  await waitFor(() => expect(onChanged.mock.calls[0][0].labels).toMatchObject([{ name: "audio" }, { name: "bass" }]));
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("button", { name: "Edit labels" })));
});

it("cancels an edit without a request, and keeps the text when saving fails", async () => {
  render(IssueDetail, { issue, onChanged: vi.fn() });
  await fireEvent.click(screen.getByRole("button", { name: "Edit title" }));
  await fireEvent.input(screen.getByLabelText("New title"), { target: { value: "Changed" } });
  await fireEvent.keyDown(screen.getByLabelText("New title"), { key: "Escape" });
  expect(update).not.toHaveBeenCalled();
  expect(screen.getByRole("heading", { level: 1 }).textContent).toContain(issue.title);

  update.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await fireEvent.click(screen.getByRole("button", { name: "Edit title" }));
  await fireEvent.input(screen.getByLabelText("New title"), { target: { value: "Changed" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Can't reach the board.");
  expect(screen.getByLabelText<HTMLInputElement>("New title").value).toBe("Changed");
});

it("keeps an open edit, a comment and unchanged files through a live update", async () => {
  const view = render(IssueDetail, { issue, onChanged: vi.fn() });
  await fireEvent.click(screen.getByRole("button", { name: "Edit description" }));
  await fireEvent.input(screen.getByLabelText("New description"), { target: { value: "Half an edit" } });
  await fireEvent.input(screen.getByLabelText("Comment"), { target: { value: "Half a thought" } });
  const filesSeen = seen.lists.length;
  expect(filesSeen).toBe(5); // One for each review, and one for each check of the review that waits
  const probes = screen.getAllByTestId("attachments");

  store.agentReply(id, "One more thing", undefined, "claude");
  const next = fetched();
  await view.rerender({ issue: next });
  await screen.findByText("One more thing");
  expect(screen.getByLabelText<HTMLTextAreaElement>("New description").value).toBe("Half an edit");
  expect(screen.getByLabelText<HTMLTextAreaElement>("Comment").value).toBe("Half a thought");
  expect(screen.getAllByTestId("attachments")).toEqual(probes);
  expect(seen.lists).toHaveLength(filesSeen);

  // A new file reaches only the list that it belongs to.
  store.addAttachment(id, { filename: "extra.png", data: Buffer.from("x") });
  await view.rerender({ issue: fetched() });
  expect(seen.lists).toHaveLength(filesSeen + 1);
});

it("offers review as a status only during a review, and restores the status after an error", async () => {
  update.mockRejectedValue(new ApiError(500, "It failed."));
  const view = render(IssueDetail, { issue, onChanged: vi.fn() });
  const select = screen.getByLabelText<HTMLSelectElement>("Status");
  expect(within(select).queryByText("In review")).toBeTruthy();
  await fireEvent.change(select, { target: { value: "closed" } });
  await screen.findByText("It failed.");
  expect(select.value).toBe("review");

  store.updateIssue(id, { status: "open" });
  await view.rerender({ issue: fetched() });
  expect(select.value).toBe("open");
  expect(within(select).queryByText("In review")).toBeNull();
});

it("reuses every part that didn't change", () => {
  const before = { list: [{ id: 1, tags: ["a"] }, { id: 2, tags: ["b"] }], n: 1 };
  expect(reuse(before, structuredClone(before))).toBe(before);
  const after = reuse(before, { list: [{ id: 2, tags: ["b"] }, { id: 1, tags: ["a", "c"] }], n: 1 });
  expect(after).toEqual({ list: [{ id: 2, tags: ["b"] }, { id: 1, tags: ["a", "c"] }], n: 1 });
  expect(after.list[0]).toBe(before.list[1]);
  expect(after.list[1]).not.toBe(before.list[0]);
});
