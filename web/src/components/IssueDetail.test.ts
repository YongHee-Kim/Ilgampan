import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { createRawSnippet } from "svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { seededStore } from "../../mock/seed";
import type { MockStore } from "../../mock/store";
import { addComment, ApiError, deleteIssue, getRefs, listLabels, updateIssue, uploadAttachment } from "../lib/api";
import { drafts } from "../lib/drafts.svelte";
import { toasts } from "../lib/toast.svelte";
import type { Attachment, IssueDetail as Issue, Label } from "../lib/types";
import IssueDetail from "./IssueDetail.svelte";
import { reuse } from "./IssueDetailReuse";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  addComment: vi.fn(),
  deleteIssue: vi.fn(),
  getRefs: vi.fn(async () => []),
  listLabels: vi.fn(),
  updateIssue: vi.fn(),
  uploadAttachment: vi.fn(),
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
/** Saves in the store, as the board would. */
const savesToStore = () => update.mockImplementation(async (issueId, patch) => store.updateIssue(issueId, { ...patch }));
const button = (name: string) => screen.getByRole<HTMLButtonElement>("button", { name });
const comment = (body: string) => screen.getByText(body).closest<HTMLElement>("[data-comment-id]")!;

// jsdom can't scroll or open dialogs.
const scrollIntoView = vi.fn();
Element.prototype.scrollIntoView = scrollIntoView;
HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
  this.open = true;
};
HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
  this.open = false;
  this.dispatchEvent(new Event("close"));
};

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
  savesToStore();
  render(IssueDetail, { issue, onChanged });
  await fireEvent.click(button("Edit branch or commit"));
  await fireEvent.input(screen.getByLabelText("New branch or commit"), { target: { value: " a1b2c3 " } });
  await fireEvent.click(button("Save"));
  expect(update).toHaveBeenCalledWith(id, { repo_ref: "a1b2c3" });
  await waitFor(() => expect(onChanged.mock.calls[0][0].repo_ref).toBe("a1b2c3"));
  await waitFor(() => expect(document.activeElement).toBe(button("Edit branch or commit")));
});

it("copies the address of the issue", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
  render(IssueDetail, { issue, onChanged: vi.fn() });
  await fireEvent.click(button("Copy link to issue"));
  const href = `#/issues/${issue.project_slug}/${issue.number}`;
  expect(writeText).toHaveBeenCalledWith(`${location.origin}${location.pathname}${href}`);
  await waitFor(() => expect(toasts.items.at(-1)).toMatchObject({ text: "Link copied.", tone: "info" }));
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

it("offers review as a status only when the issue has a review, and restores the status after an error", async () => {
  update.mockRejectedValue(new ApiError(500, "It failed."));
  const view = render(IssueDetail, { issue, onChanged: vi.fn() });
  const select = screen.getByLabelText<HTMLSelectElement>("Status");
  expect(within(select).queryByText("In review")).toBeTruthy();
  await fireEvent.change(select, { target: { value: "closed" } });
  await screen.findByText("It failed.");
  expect(select.value).toBe("review");

  // An issue that has a review keeps "In review" available so the user can reopen it.
  store.updateIssue(id, { status: "open" });
  await view.rerender({ issue: fetched() });
  expect(select.value).toBe("open");
  expect(within(select).queryByText("In review")).toBeTruthy();

  // An issue without any review never offers "In review".
  const fresh = store.createIssue({ project_id: issue.project_id, title: "No review yet" });
  await view.rerender({ issue: store.getIssue(fresh.id)! });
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

it("changes the assignee, and shows why it couldn't", async () => {
  savesToStore();
  const onChanged = vi.fn();
  render(IssueDetail, { issue, onChanged });
  const select = screen.getByLabelText<HTMLSelectElement>("Assignee");
  expect([...select.options].map((o) => o.text)).toEqual(["GPT", "User", "Unassigned"]);
  expect(select.value).toBe("agent");
  await fireEvent.change(select, { target: { value: "" } });
  expect(update).toHaveBeenCalledWith(id, { assignee: "" });
  await waitFor(() => expect(onChanged.mock.calls[0]?.[0].assignee).toBe(""));

  update.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await fireEvent.change(select, { target: { value: "human" } });
  await screen.findByText("Can't reach the board.");
  expect(select.value).toBe("agent");
});

it("saves quick choices of labels one after the other, so that the last one counts", async () => {
  vi.mocked(listLabels).mockImplementation(async (project) => store.listLabels(project));
  const onChanged = vi.fn();
  const view = render(IssueDetail, { issue, onChanged });
  onChanged.mockImplementation((updated: Issue) => view.rerender({ issue: updated }));
  let finish!: () => void;
  update.mockImplementationOnce(async (issueId, patch) => {
    await new Promise<void>((resolve) => (finish = resolve));
    return store.updateIssue(issueId, { ...patch });
  });
  await fireEvent.click(button("Edit labels"));
  const box = (name: string) => screen.getByRole<HTMLInputElement>("checkbox", { name });
  await screen.findByRole("checkbox", { name: "bass" });
  expect(listLabels).toHaveBeenCalledWith(issue.project_id, expect.any(AbortSignal));
  expect(box("audio").checked).toBe(true);

  await fireEvent.click(box("bass"));
  await fireEvent.click(box("audio"));
  await fireEvent.click(box("bug"));
  expect(update.mock.calls).toEqual([[id, { labels: ["audio", "bass", "dsp"] }]]);
  expect([box("audio").checked, box("bass").checked, box("bug").checked]).toEqual([false, true, true]);
  savesToStore();
  finish();
  await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
  expect(update).toHaveBeenLastCalledWith(id, { labels: ["bass", "bug", "dsp"] });
  await waitFor(() => expect(store.getIssue(id).labels.map((l) => l.name)).toEqual(["bass", "bug", "dsp"]));

  await fireEvent.keyDown(screen.getByLabelText("Search labels"), { key: "Escape" });
  expect(screen.queryByLabelText("Search labels")).toBeNull();
  expect(document.activeElement).toBe(button("Edit labels"));
});

it("keeps a label that the picker doesn't know yet", async () => {
  vi.mocked(listLabels).mockResolvedValue(store.listLabels(issue.project_id).filter((l) => l.name !== "dsp"));
  savesToStore();
  render(IssueDetail, { issue, onChanged: vi.fn() });
  await fireEvent.click(button("Edit labels"));
  await fireEvent.click(await screen.findByRole("checkbox", { name: "bass" }));
  expect(update).toHaveBeenCalledWith(id, { labels: ["audio", "bass", "dsp"] });
});

it("offers to load the labels again, and shows why one couldn't be saved", async () => {
  let finish!: (labels: Label[]) => void;
  vi.mocked(listLabels).mockRejectedValueOnce(new ApiError(0, "Can't reach the board."));
  vi.mocked(listLabels).mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
  render(IssueDetail, { issue, onChanged: vi.fn() });
  await fireEvent.click(button("Edit labels"));
  await screen.findByText("Can't reach the board.");
  await fireEvent.click(button("Try again"));
  await screen.findByText("Loading labels…");
  finish(store.listLabels(issue.project_id));

  update.mockRejectedValue(new ApiError(400, "No such label."));
  const box = await screen.findByRole<HTMLInputElement>("checkbox", { name: "bass" });
  await fireEvent.click(box);
  await screen.findByText("No such label.");
  expect(box.checked).toBe(false);
});

it("adds files to the description", async () => {
  const picture = store.addAttachment(id, { filename: "shot.png", data: Buffer.from("x") }, true);
  vi.mocked(uploadAttachment).mockResolvedValue(picture);
  savesToStore();
  const onChanged = vi.fn();
  render(IssueDetail, { issue, onChanged });
  const card = within(screen.getByRole("region", { name: "Description" }));
  expect(card.getByText("You")).toBeTruthy();
  await fireEvent.click(button("Edit description"));
  expect(button("Edit description").disabled).toBe(true);
  const file = new File(["x"], "shot.png", { type: "image/png" });
  await fireEvent.change(card.getByLabelText("Choose files"), { target: { files: [file] } });
  expect(uploadAttachment).toHaveBeenCalledWith(id, file, { draft: true }, expect.any(AbortSignal));
  await card.findByRole("link", { name: "shot.png" });
  await fireEvent.click(card.getByRole("button", { name: "Save" }));
  expect(update).toHaveBeenCalledWith(id, { body: issue.body, attachment_ids: [picture.id] });
  await waitFor(() => expect(onChanged.mock.calls[0]?.[0].attachments).toContainEqual(expect.objectContaining({ id: picture.id, comment_id: null })));
  await waitFor(() => expect(document.activeElement).toBe(button("Edit description")));
});

it("waits for uploads before it saves the description, and stops them on Cancel", async () => {
  vi.mocked(uploadAttachment).mockReturnValue(new Promise<Attachment>(() => {}));
  render(IssueDetail, { issue, onChanged: vi.fn() });
  await fireEvent.click(button("Edit description"));
  const card = within(screen.getByRole("region", { name: "Description" }));
  await fireEvent.change(card.getByLabelText("Choose files"), { target: { files: [new File(["x"], "a.wav")] } });
  expect(card.getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(true);
  await fireEvent.keyDown(screen.getByLabelText("New description"), { key: "Enter", ctrlKey: true });
  await fireEvent.keyDown(screen.getByLabelText("New description"), { key: "Escape" });
  expect(update).not.toHaveBeenCalled();
  await fireEvent.click(card.getByRole("button", { name: "Cancel" }));
  expect(vi.mocked(uploadAttachment).mock.calls[0][3]!.aborted).toBe(true);
  expect(screen.queryByLabelText("New description")).toBeNull();
});

it("closes the issue after posting the comment, and quotes into the comment box", async () => {
  savesToStore();
  vi.mocked(addComment).mockImplementation(async (issueId, input) => store.addComment(issueId, { ...input }));
  const onChanged = vi.fn();
  render(IssueDetail, { issue, onChanged });
  const box = screen.getByLabelText<HTMLTextAreaElement>("Comment");
  await fireEvent.click(within(comment("First try at a longer decay.")).getByRole("button", { name: "Quote reply" }));
  expect(box.value).toBe("> First try at a longer decay.\n\n");
  expect(document.activeElement).toBe(box);
  await fireEvent.click(button("Close with comment"));
  await waitFor(() => expect(onChanged.mock.lastCall?.[0]?.status).toBe("closed"));
  expect(addComment).toHaveBeenCalledWith(id, { body: "> First try at a longer decay.\n\n", attachment_ids: [] });
  expect(update).toHaveBeenCalledWith(id, { status: "closed" });
});

it("shows changes between the comments, in the order in which they happened", () => {
  const at = (second: number) => (store.now = () => new Date(Date.UTC(2026, 11, 30, 12, 0, second)));
  at(0);
  id = store.createIssue({ project_id: issue.project_id, title: "Old title" }).id;
  at(1);
  store.updateIssue(id, { title: "New title", assignee: "human", labels: ["bug"] });
  at(2);
  // The comment caused this change in the same second, so it comes first.
  store.agentReply(id, "On it", "in_progress", "codex");
  at(3);
  store.updateIssue(id, { assignee: "agent", labels: [] });
  store.updateIssue(id, { assignee: "" });
  store.updateIssue(id, { assignee: "agent" });
  at(4);
  store.addComment(id, { body: "Thanks" });
  render(IssueDetail, { issue: fetched(), onChanged: vi.fn() });
  const entries = [...screen.getByRole("list", { name: "Timeline" }).children].map((entry) => {
    const changes = [...entry.querySelectorAll("ul[aria-label=Changes] > li")];
    if (!changes.length) return entry.querySelector(".markdown")!.textContent!.trim();
    return changes.map((c) => c.textContent!.replace(/\s+/g, " ").replace(/ · .*/, "").trim());
  });
  expect(entries).toEqual([
    ["You changed the title from Old title to New title", "You changed the assignee from GPT to User", "You added the label bug"],
    "On it",
    [
      "codex changed the status from Open to In progress",
      "You changed the assignee from User to GPT",
      "You removed the label bug",
      "You removed the assignee GPT",
      "You assigned this to GPT",
    ],
    "Thanks",
  ]);
});

it("goes to the comment in the address as soon as it has it, but only once", async () => {
  const old = fetched();
  const added = store.agentReply(id, "One more thing", undefined, "claude");
  const view = render(IssueDetail, { issue: old, onChanged: vi.fn(), focusCommentId: added.id });
  await Promise.resolve();
  expect(scrollIntoView).not.toHaveBeenCalled();
  await view.rerender({ issue: fetched() });
  const target = comment("One more thing");
  await waitFor(() => expect(document.activeElement).toBe(target));
  expect(target.getAttribute("aria-current")).toBe("location");
  expect(scrollIntoView.mock.contexts).toEqual([target]);

  screen.getByLabelText("Comment").focus();
  store.agentReply(id, "And another", undefined, "claude");
  await view.rerender({ issue: fetched() });
  expect(document.activeElement).toBe(screen.getByLabelText("Comment"));
  expect(scrollIntoView).toHaveBeenCalledTimes(1);

  const first = comment("First try at a longer decay.");
  await view.rerender({ focusCommentId: Number(first.dataset.commentId) });
  await waitFor(() => expect(document.activeElement).toBe(first));
  expect(target.hasAttribute("aria-current")).toBe(false);
});

it("deletes the issue only after a confirmation that says what is lost", async () => {
  const onDeleted = vi.fn();
  render(IssueDetail, { issue, onChanged: vi.fn(), onDeleted });
  await fireEvent.click(button("Delete issue"));
  const dialog = screen.getByRole("dialog");
  expect(within(dialog).getByRole("heading").textContent).toBe(`Delete #${issue.number} ${issue.title}?`);
  expect(dialog.textContent).toContain(`${issue.comment_count} comments and ${issue.attachment_count} files`);
  await fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(deleteIssue).not.toHaveBeenCalled();

  await fireEvent.click(button("Delete issue"));
  const confirm = within(screen.getByRole("dialog")).getByRole("button", { name: "Delete issue" });
  vi.mocked(deleteIssue).mockRejectedValueOnce(new ApiError(0, "Can't reach the board."));
  await fireEvent.click(confirm);
  await within(screen.getByRole("dialog")).findByText("Can't reach the board.");
  expect(onDeleted).not.toHaveBeenCalled();
  await fireEvent.click(confirm);
  await waitFor(() => expect(onDeleted).toHaveBeenCalledTimes(1));
  expect(deleteIssue).toHaveBeenLastCalledWith(id);
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("shows its number in the project, and links #1 everywhere to the same project", async () => {
  store.updateIssue(id, { body: "Description #1" });
  store.addComment(id, { body: "Note #1" });
  store.postReview(id, "Summary #1", [], [{ text: "Check #1" }], "claude");
  issue = fetched();
  expect(issue.number).not.toBe(issue.id);
  render(IssueDetail, { issue, onChanged: vi.fn() });
  expect(screen.getByRole("heading", { level: 1 }).textContent).toContain(`#${issue.number}`);

  const composer = within(screen.getByRole("form", { name: "Add a comment" }));
  await fireEvent.input(composer.getByLabelText("Comment"), { target: { value: "Preview #1" } });
  await fireEvent.click(composer.getByRole("tab", { name: "Preview" }));
  await fireEvent.click(button("Edit description"));
  const edited = within(screen.getByRole("form", { name: "Edit description" }));
  await fireEvent.click(edited.getByRole("tab", { name: "Preview" }));

  const links = screen.getAllByRole("link", { name: "#1" });
  const texts = links.map((link) => link.closest("p")!.textContent);
  expect(texts.sort()).toEqual(["Check #1", "Description #1", "Note #1", "Preview #1", "Summary #1"]);
  for (const link of links) expect(link.getAttribute("href")).toBe(`#/issues/${issue.project_slug}/1`);
  await waitFor(() => expect(getRefs).toHaveBeenCalledWith({ project_id: issue.project_id, numbers: [1] }));
});

it("links #1 in a finished checklist and its notes", () => {
  const review = store.postReview(id, "Ready", [], [{ text: "Check #1" }], "claude");
  const items = [{ id: review.checklist[0].id, mark: "fail", note: "Like #1" }];
  store.postVerdict(id, { review_id: review.id, verdict: "red", body: "No", items });
  render(IssueDetail, { issue: fetched(), onChanged: vi.fn() });
  const hrefs = screen.getAllByRole("link", { name: "#1" }).map((link) => link.getAttribute("href"));
  expect(hrefs).toEqual([1, 2].map(() => `#/issues/${issue.project_slug}/1`));
});

it("shows what the page adds to the side column", () => {
  const sidebarExtra = createRawSnippet(() => ({ render: () => "<p>Mentioned in #7</p>" }));
  render(IssueDetail, { issue, onChanged: vi.fn(), sidebarExtra });
  const details = within(screen.getByRole("complementary", { name: "Details" }));
  expect(details.getByText("Mentioned in #7")).toBeTruthy();
  expect(details.getByRole("link", { name: issue.project_slug }).getAttribute("href")).toBe(`#/issues?project_id=${issue.project_id}`);
});

it("ticks a task of the description, one at a time", async () => {
  store.updateIssue(id, { body: "- [ ] one\n- [ ] two" });
  issue = fetched();
  let finish!: (updated: Issue) => void;
  update.mockReturnValue(new Promise((resolve) => (finish = resolve)));
  const onChanged = vi.fn();
  const { component } = render(IssueDetail, { issue, onChanged });
  const first = component.toggleDescriptionTask(1, true);
  await component.toggleDescriptionTask(0, true);
  expect(update.mock.calls).toEqual([[id, { body: "- [ ] one\n- [x] two", expected_body: "- [ ] one\n- [ ] two" }]]);
  finish(issue);
  await first;
  expect(onChanged).toHaveBeenCalledWith(issue);
  await component.toggleDescriptionTask(0, true);
  expect(update).toHaveBeenCalledTimes(2);
});

it("fetches the issue again, and says so, if the description changed before a task was ticked", async () => {
  store.updateIssue(id, { body: "- [ ] one" });
  issue = fetched();
  store.updateIssue(id, { body: "- [ ] zero\n- [ ] one" });
  update.mockImplementation(async (issueId, patch) => {
    try {
      return store.updateIssue(issueId, { ...patch });
    } catch (err) {
      const { status, message } = err as ApiError;
      throw new ApiError(status, message);
    }
  });
  const onChanged = vi.fn();
  const { component } = render(IssueDetail, { issue, onChanged });
  await component.toggleDescriptionTask(0, true);
  expect((await screen.findByRole("alert")).textContent).toContain("has changed since");
  expect(onChanged.mock.calls).toEqual([[]]);
  expect(store.getIssue(id).body).toBe("- [ ] zero\n- [ ] one");

  update.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await component.toggleDescriptionTask(0, true);
  await waitFor(() => expect(screen.getByRole("alert").textContent).toBe("Can't reach the board."));
  expect(onChanged).toHaveBeenCalledTimes(1);
});

it("clicks a task checkbox directly in the description, and reloads on 409 conflict", async () => {
  store.updateIssue(id, { body: "- [ ] one\n- [x] two" });
  issue = fetched();
  const onChanged = vi.fn();
  savesToStore();
  const view = render(IssueDetail, { issue, onChanged });
  const card = within(screen.getByRole("region", { name: "Description" }));
  const boxes = card.getAllByRole<HTMLInputElement>("checkbox");
  expect(boxes.map((b) => b.checked)).toEqual([false, true]);
  await fireEvent.click(boxes[0]);
  expect(update).toHaveBeenCalledWith(id, { body: "- [x] one\n- [x] two", expected_body: "- [ ] one\n- [x] two" });
  await waitFor(() => expect(onChanged.mock.calls[0]?.[0].body).toBe("- [x] one\n- [x] two"));

  // Concurrent edit causes 409 when clicking the next checkbox.
  store.updateIssue(id, { body: "- [ ] zero\n- [ ] one\n- [x] two" });
  await view.rerender({ issue });
  update.mockImplementationOnce(async (issueId, patch) => {
    try {
      return store.updateIssue(issueId, { ...patch });
    } catch (err) {
      const { status, message } = err as ApiError;
      throw new ApiError(status, message);
    }
  });
  await fireEvent.click(card.getAllByRole<HTMLInputElement>("checkbox")[1]);
  expect((await card.findByRole("alert")).textContent).toContain("has changed since");
  expect(onChanged).toHaveBeenLastCalledWith();
});

it("shows what each edit of the description changed", async () => {
  store.updateIssue(id, { body: "one\ntwo" });
  store.updateIssue(id, { body: "one\n2" });
  store.updateIssue(id, { body: "one\n2\nthree" });
  render(IssueDetail, { issue: fetched(), onChanged: vi.fn() });
  const buttons = screen.getAllByRole("button", { name: "Show changes" });
  expect(screen.queryByRole("group", { name: "Changes of the description" })).toBeNull();

  const shown = () => screen.getByRole("group", { name: "Changes of the description" });
  await fireEvent.click(buttons.at(-2)!);
  expect([...shown().querySelectorAll("del")].map((e) => e.textContent)).toEqual(["two"]);
  expect([...shown().querySelectorAll("ins")].map((e) => e.textContent)).toEqual(["2"]);
  await fireEvent.click(button("Hide changes"));

  await fireEvent.click(buttons.at(-1)!);
  expect(shown().querySelector("del")).toBeNull();
  expect(shown().querySelector("ins")!.textContent).toBe("three");
});

it("says that an agent started work on an issue that already was in progress", () => {
  const event = { id: 9999, author: "agent", agent_name: "w1", created_at: "2099-01-01T00:00:00Z" } as const;
  const events = [{ ...event, kind: "status", old: "in_progress", new: "in_progress" } as const];
  render(IssueDetail, { issue: { ...issue, events }, onChanged: vi.fn() });
  const item = within(screen.getByRole("list", { name: "Changes" })).getByRole("listitem");
  expect(item.textContent).toContain("started work on this");
  expect(item.textContent).not.toContain("changed the status");
});
