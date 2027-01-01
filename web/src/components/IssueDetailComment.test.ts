import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MockStore } from "../../mock/store";
import { ApiError, editComment, uploadAttachment } from "../lib/api";
import { drafts } from "../lib/drafts.svelte";
import { toasts } from "../lib/toast.svelte";
import type { Attachment } from "../lib/types";
import IssueDetailComment from "./IssueDetailComment.svelte";
import { fullTime } from "./IssueListShared";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  editComment: vi.fn(),
  getRefs: vi.fn(async () => []),
  uploadAttachment: vi.fn(),
}));

const edit = vi.mocked(editComment);
const upload = vi.mocked(uploadAttachment);
const onChanged = vi.fn();
const onQuote = vi.fn();
let store: MockStore;
let id: number;

const button = (name: string) => screen.getByRole<HTMLButtonElement>("button", { name });
const box = () => screen.getByLabelText<HTMLTextAreaElement>("New comment");
const file = (name: string) => new File(["x"], name);

function props(commentId: number) {
  const issue = structuredClone(store.getIssue(id));
  const comment = issue.comments.find((c) => c.id === commentId)!;
  const attachments: Attachment[] = issue.attachments.filter((a) => a.comment_id === commentId);
  return { issue, comment, reviewNumber: 0, waiting: false, attachments, onChanged, onQuote };
}

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  drafts.reload();
  store = new MockStore();
  // So that the issue's id isn't its number.
  store.createIssue({ project_id: store.createProject({ slug: "other", name: "Other" }).id, title: "Elsewhere" });
  id = store.createIssue({ project_id: store.createProject({ slug: "demo", name: "Demo" }).id, title: "First" }).id;
  edit.mockImplementation(async (commentId, input) => store.editComment(commentId, { ...input }));
});
afterEach(() => vi.unstubAllGlobals());

it("edits the user's own comment in place, with new files", async () => {
  const comment = store.addComment(id, { body: "Too loud" });
  const view = render(IssueDetailComment, props(comment.id));
  await fireEvent.click(button("Edit comment"));
  expect(box().value).toBe("Too loud");
  expect(document.activeElement).toBe(box());
  expect(button("Edit comment").disabled).toBe(true);

  const wav = store.addAttachment(id, { filename: "take.wav", data: Buffer.from("x") }, true);
  upload.mockResolvedValue(wav);
  await fireEvent.change(screen.getByLabelText("Choose files"), { target: { files: [file("take.wav")] } });
  expect(upload).toHaveBeenCalledWith(id, expect.any(File), { draft: true }, expect.any(AbortSignal));
  await screen.findByRole("link", { name: "take.wav" });
  await fireEvent.input(box(), { target: { value: "Too loud, see the file" } });
  await fireEvent.keyDown(box(), { key: "Enter", ctrlKey: true });
  expect(edit).toHaveBeenCalledWith(comment.id, { body: "Too loud, see the file", attachment_ids: [wav.id] });
  await waitFor(() => expect(onChanged.mock.calls).toEqual([[]]));
  await waitFor(() => expect(document.activeElement).toBe(button("Edit comment")));

  await view.rerender(props(comment.id));
  await screen.findByText("Too loud, see the file");
  expect(screen.getByText("edited").title).toBe(fullTime(store.getIssue(id).comments[0].edited_at));
});

it("keeps the edit when saving fails or the issue changes, and drops it on Cancel", async () => {
  const comment = store.addComment(id, { body: "Too loud" });
  const view = render(IssueDetailComment, props(comment.id));
  await fireEvent.click(button("Edit comment"));
  await fireEvent.input(box(), { target: { value: "Far too loud" } });
  edit.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await fireEvent.click(button("Save"));
  expect((await screen.findByRole("alert")).textContent).toBe("Can't reach the board.");
  store.agentReply(id, "Hello");
  await view.rerender(props(comment.id));
  expect(box().value).toBe("Far too loud");
  await fireEvent.keyDown(box(), { key: "Escape" });
  expect(box().value).toBe("Far too loud");

  await fireEvent.click(button("Cancel"));
  expect(screen.queryByLabelText("New comment")).toBeNull();
  expect(screen.getByText("Too loud")).toBeTruthy();
  expect(screen.queryByText("edited")).toBeNull();
  expect(onChanged).not.toHaveBeenCalled();
});

it("lets a comment be empty only if it has files", async () => {
  const text = store.addComment(id, { body: "Only text" });
  const view = render(IssueDetailComment, props(text.id));
  await fireEvent.click(button("Edit comment"));
  await fireEvent.input(box(), { target: { value: " " } });
  expect(button("Save").disabled).toBe(true);
  view.unmount();

  const draft = store.addAttachment(id, { filename: "take.wav", data: Buffer.from("x") }, true);
  const withFile = store.addComment(id, { body: "See the file", attachment_ids: [draft.id] });
  render(IssueDetailComment, props(withFile.id));
  await fireEvent.click(button("Edit comment"));
  await fireEvent.input(box(), { target: { value: "" } });
  await fireEvent.click(button("Save"));
  expect(edit).toHaveBeenCalledWith(withFile.id, { body: "", attachment_ids: [] });
});

it("offers no editing for an agent's comment or a verdict", async () => {
  const reply = store.agentReply(id, "On it", undefined, "codex");
  const view = render(IssueDetailComment, props(reply.id));
  expect(screen.queryByRole("button", { name: "Edit comment" })).toBeNull();
  const review = store.postReview(id, "Ready", [], [], "codex");
  const verdict = store.postVerdict(id, { review_id: review.id, verdict: "red", body: "Not yet" }).comments.at(-1)!;
  view.unmount();
  render(IssueDetailComment, props(verdict.id));
  await screen.findByText("Not yet");
  expect(screen.queryByRole("button", { name: "Edit comment" })).toBeNull();
  expect(button("Quote reply")).toBeTruthy();
});

it("says that an answer wakes the agent, only while it does", async () => {
  const review = store.postReview(id, "Ready", [], [], "claude");
  const view = render(IssueDetailComment, { ...props(review.id), waiting: true });
  expect(screen.queryByText("Your answer wakes the agent")).toBeNull();
  const wakes = props(review.id);
  wakes.comment = { ...wakes.comment, wakes_agent: true };
  await view.rerender({ ...wakes, waiting: true });
  expect(screen.getByText("Your answer wakes the agent")).toBeTruthy();
  await view.rerender({ ...wakes, waiting: false });
  expect(screen.queryByText("Your answer wakes the agent")).toBeNull();
});

it("copies the full address of the comment, and offers it as a link if that fails", async () => {
  const comment = store.addComment(id, { body: "Too loud" });
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
  render(IssueDetailComment, props(comment.id));
  await fireEvent.click(button("Copy link"));
  const href = `#/issues/demo/1?comment=${comment.id}`;
  expect(writeText).toHaveBeenCalledWith(`${location.origin}${location.pathname}${href}`);
  await waitFor(() => expect(toasts.items.at(-1)).toMatchObject({ text: "Link copied.", tone: "info" }));

  // As on a page that isn't secure.
  vi.stubGlobal("navigator", { ...navigator, clipboard: undefined });
  await fireEvent.click(button("Copy link"));
  await waitFor(() => expect(toasts.items.at(-1)).toMatchObject({ tone: "error", href }));
});

it("passes on the Markdown to quote, if there is any", async () => {
  const comment = store.addComment(id, { body: "It is **loud**" });
  const view = render(IssueDetailComment, props(comment.id));
  await fireEvent.click(button("Quote reply"));
  expect(onQuote).toHaveBeenCalledWith("It is **loud**");
  view.unmount();

  const draft = store.addAttachment(id, { filename: "take.wav", data: Buffer.from("x") }, true);
  render(IssueDetailComment, props(store.addComment(id, { body: "", attachment_ids: [draft.id] }).id));
  expect(screen.queryByRole("button", { name: "Quote reply" })).toBeNull();
});

it("ticks task-list checkboxes directly in the user's own comments", async () => {
  const comment = store.addComment(id, { body: "- [ ] check box" });
  render(IssueDetailComment, props(comment.id));
  const checkbox = screen.getByRole("checkbox", { name: "check box" }) as HTMLInputElement;
  expect(checkbox.checked).toBe(false);
  await fireEvent.click(checkbox);
  await waitFor(() => expect(edit).toHaveBeenCalledWith(comment.id, { body: "- [x] check box" }));
  expect(onChanged).toHaveBeenCalled();
});
