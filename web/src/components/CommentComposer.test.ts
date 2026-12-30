import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { addComment, ApiError, uploadAttachment } from "../lib/api";
import { drafts } from "../lib/drafts.svelte";
import { playback } from "../lib/playback.svelte";
import type { Attachment, Comment, Status } from "../lib/types";
import CommentComposer from "./CommentComposer.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  addComment: vi.fn(),
  uploadAttachment: vi.fn(),
}));

const upload = vi.mocked(uploadAttachment);
const post = vi.mocked(addComment);
const onPosted = vi.fn();
const onStatusChange = vi.fn<(next: Status) => Promise<void>>();
let view: ReturnType<typeof render<typeof CommentComposer>>;

const attachment = (id: number, filename: string): Attachment => ({
  id,
  comment_id: null,
  set: "",
  version: "",
  filename,
  ext: ".png",
  mime_type: "image/png",
  size_bytes: 2048,
  media_type: "image",
  url: `/api/media/${id}`,
  created_at: "2026-12-29T21:30:00Z",
});
const png = (name: string) => new File(["x"], name, { type: "image/png" });
const box = () => screen.getByLabelText<HTMLTextAreaElement>("Comment");
const postButton = () => screen.getByRole<HTMLButtonElement>("button", { name: "Comment" });
const choose = (...files: File[]) => fireEvent.change(screen.getByLabelText("Choose files"), { target: { files } });

/** jsdom has no ClipboardEvent or DataTransfer. */
function transfer(type: string, key: string, files: File[], text = "") {
  const event = new Event(type, { bubbles: true, cancelable: true });
  Object.defineProperty(event, key, { value: { files, types: ["Files"], getData: () => text } });
  return event;
}

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  drafts.reload();
  post.mockResolvedValue({ id: 20 } as Comment);
  view = render(CommentComposer, { issueId: 4, onPosted });
});
afterEach(() => vi.restoreAllMocks());

it("uploads a draft, waits for it, and claims it when posting", async () => {
  let finish!: (a: Attachment) => void;
  upload.mockReturnValue(new Promise((resolve) => (finish = resolve)));
  await fireEvent.input(box(), { target: { value: "See this" } });
  await choose(png("shot.png"));
  expect(upload).toHaveBeenCalledWith(4, expect.any(File), { draft: true }, expect.any(AbortSignal));
  expect(postButton().disabled).toBe(true);
  await fireEvent.keyDown(box(), { key: "Enter", ctrlKey: true });
  expect(post).not.toHaveBeenCalled();

  finish(attachment(112, "shot.png"));
  await waitFor(() => expect(postButton().disabled).toBe(false));
  await fireEvent.keyDown(box(), { key: "Enter", ctrlKey: true });
  expect(post).toHaveBeenCalledWith(4, { body: "See this", attachment_ids: [112] });
  await waitFor(() => expect(onPosted).toHaveBeenCalled());
  expect(box().value).toBe("");
  expect(screen.queryByText("shot.png")).toBeNull();
});

it("keeps the text and the files when posting fails", async () => {
  upload.mockResolvedValue(attachment(112, "shot.png"));
  post.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await fireEvent.input(box(), { target: { value: "Long feedback" } });
  await choose(png("shot.png"));
  await screen.findByRole("link", { name: "shot.png" });
  await fireEvent.click(postButton());
  expect((await screen.findByRole("alert")).textContent).toBe("Can't reach the board.");
  expect(box().value).toBe("Long feedback");
  expect(screen.getByRole("link", { name: "shot.png" })).toBeTruthy();
  expect(postButton().disabled).toBe(false);
});

it("retries a failed upload, but offers no retry for a file that is too large", async () => {
  upload.mockRejectedValueOnce(new ApiError(0, "Can't reach the board."));
  upload.mockRejectedValueOnce(new ApiError(413, "The file is too large."));
  await choose(png("a.png"), png("big.png"));
  await screen.findByText("The file is too large.");
  expect(screen.queryByRole("button", { name: "Retry big.png" })).toBeNull();

  upload.mockResolvedValue(attachment(113, "a.png"));
  await fireEvent.click(screen.getByRole("button", { name: "Retry a.png" }));
  await screen.findByRole("link", { name: "a.png" });
  expect(postButton().disabled).toBe(true);
  await fireEvent.click(screen.getByRole("button", { name: "Remove big.png" }));
  expect(postButton().disabled).toBe(false);
});

it("stops an upload that is removed, and never posts it", async () => {
  upload.mockReturnValue(new Promise(() => {}));
  await choose(png("a.png"));
  await fireEvent.click(screen.getByRole("button", { name: "Remove a.png" }));
  expect(upload.mock.calls[0][3]!.aborted).toBe(true);
  expect(screen.queryByText("a.png")).toBeNull();
});

it("uploads a pasted screenshot under a useful name, and leaves pasted text alone", async () => {
  upload.mockResolvedValue(attachment(112, "shot.png"));
  const text = transfer("paste", "clipboardData", [png("image.png")], "Text from an Office program");
  await fireEvent(box(), text);
  expect(text.defaultPrevented).toBe(false);
  expect(upload).not.toHaveBeenCalled();

  const picture = transfer("paste", "clipboardData", [png("image.png")]);
  await fireEvent(box(), picture);
  expect(picture.defaultPrevented).toBe(true);
  expect(upload.mock.calls[0][1].name).toMatch(/^screenshot-\d{4}-\d\d-\d\d-\d{6}\.png$/);
});

it("uploads dropped files", async () => {
  upload.mockResolvedValue(attachment(112, "shot.png"));
  const drop = transfer("drop", "dataTransfer", [png("shot.png")]);
  await fireEvent(box(), drop);
  expect(drop.defaultPrevented).toBe(true);
  expect(upload).toHaveBeenCalledWith(4, expect.any(File), { draft: true }, expect.any(AbortSignal));
  await waitFor(() => expect(box().value).toBe("![shot.png](/api/media/112)\n"));
  expect(screen.queryByRole("link", { name: "shot.png" })).toBeNull();
  await fireEvent.click(postButton());
  expect(post).toHaveBeenCalledWith(4, { body: "![shot.png](/api/media/112)\n", attachment_ids: [112] });
});

it("lists a dropped non-image file below the text and claims it when posting", async () => {
  const wavAttachment: Attachment = {
    id: 115,
    comment_id: null,
    set: "",
    version: "",
    filename: "take.wav",
    ext: ".wav",
    mime_type: "audio/wav",
    size_bytes: 4096,
    media_type: "audio",
    url: "/api/media/115",
    created_at: "2026-12-29T21:30:00Z",
  };
  upload.mockResolvedValue(wavAttachment);
  const wav = new File(["x"], "take.wav", { type: "audio/wav" });
  const drop = transfer("drop", "dataTransfer", [wav]);
  await fireEvent(box(), drop);
  expect(drop.defaultPrevented).toBe(true);
  expect(upload).toHaveBeenCalledWith(4, expect.any(File), { draft: true }, expect.any(AbortSignal));
  await screen.findByRole("link", { name: "take.wav" });
  expect(box().value).toBe("");
  await fireEvent.click(postButton());
  expect(post).toHaveBeenCalledWith(4, { body: "", attachment_ids: [115] });
});

it("inserts a timestamp at the cursor", async () => {
  await fireEvent.input(box(), { target: { value: "Here it clicks" } });
  box().setSelectionRange(4, 4);
  const source = { attachmentIds: [9], position: () => ({ attachmentId: 9, seconds: 5.2 }), playFrom() {}, pause() {} };
  const remove = playback.register(source);
  playback.started(source);
  expect(playback.insertTimestamp()).toBe(true);
  remove();
  await waitFor(() => expect(box().value).toBe("Here [9@0:05.2] it clicks"));
  await fireEvent.click(postButton());
  expect(post).toHaveBeenCalledWith(4, { body: "Here [9@0:05.2] it clicks", attachment_ids: [] });
});

const button = (name: string) => screen.getByRole<HTMLButtonElement>("button", { name });

it("closes or reopens an issue without a comment", async () => {
  expect(screen.queryByRole("button", { name: "Close issue" })).toBeNull();
  await view.rerender({ status: "in_progress", onStatusChange });
  await fireEvent.click(button("Close issue"));
  await waitFor(() => expect(onStatusChange.mock.calls).toEqual([["closed"]]));
  await view.rerender({ status: "closed" });
  await fireEvent.click(button("Reopen"));
  await waitFor(() => expect(onStatusChange.mock.calls).toEqual([["closed"], ["open"]]));
  expect(post).not.toHaveBeenCalled();
});

it("posts the comment before it closes the issue, and waits for uploads", async () => {
  await view.rerender({ status: "open", onStatusChange });
  let finish!: (a: Attachment) => void;
  upload.mockReturnValue(new Promise((resolve) => (finish = resolve)));
  await choose(png("shot.png"));
  expect(button("Close with comment").disabled).toBe(true);
  finish(attachment(112, "shot.png"));
  await waitFor(() => expect(button("Close with comment").disabled).toBe(false));

  let posted!: (comment: Comment) => void;
  post.mockReturnValue(new Promise((resolve) => (posted = resolve)));
  await fireEvent.input(box(), { target: { value: "Done" } });
  await fireEvent.click(button("Close with comment"));
  expect(post).toHaveBeenCalledWith(4, { body: "Done", attachment_ids: [112] });
  expect(button("Closing…").disabled).toBe(true);
  expect(postButton().disabled).toBe(true);
  expect(onStatusChange).not.toHaveBeenCalled();
  posted({ id: 21 } as Comment);
  await waitFor(() => expect(onStatusChange).toHaveBeenCalledWith("closed"));
  expect(onPosted).toHaveBeenCalledTimes(1);
  expect(box().value).toBe("");
});

it("leaves the issue open, and keeps the text, when the comment can't be posted", async () => {
  await view.rerender({ status: "closed", onStatusChange });
  post.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await fireEvent.input(box(), { target: { value: "Not yet" } });
  await fireEvent.click(button("Reopen with comment"));
  expect((await screen.findByRole("alert")).textContent).toBe("Can't reach the board.");
  await waitFor(() => expect(button("Reopen with comment").disabled).toBe(false));
  expect(onStatusChange).not.toHaveBeenCalled();
  expect(box().value).toBe("Not yet");
});

it("doesn't post the comment twice when only the status failed", async () => {
  await view.rerender({ status: "open", onStatusChange });
  onStatusChange.mockRejectedValueOnce(new ApiError(0, "Can't reach the board."));
  await fireEvent.input(box(), { target: { value: "Done" } });
  await fireEvent.click(button("Close with comment"));
  expect((await screen.findByRole("alert")).textContent).toBe(
    "The comment was posted, but the status didn't change. Can't reach the board.",
  );
  await waitFor(() => expect(button("Close issue").disabled).toBe(false));
  await fireEvent.click(button("Close issue"));
  await waitFor(() => expect(onStatusChange).toHaveBeenCalledTimes(2));
  expect(post).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("alert")).toBeNull();
});

it("quotes text below what is there already", async () => {
  Element.prototype.scrollIntoView = vi.fn(); // jsdom has none.
  view.component.quote("One\n\n- two\n");
  expect(box().value).toBe("> One\n>\n> - two\n\n");
  expect(document.activeElement).toBe(box());
  await fireEvent.input(box(), { target: { value: "Before\n" } });
  view.component.quote("> older\r\nnewer");
  expect(box().value).toBe("Before\n\n> > older\n> newer\n\n");
  expect(box().selectionStart).toBe(box().value.length);
  expect(drafts.comment(4).text).toBe(box().value);
  view.component.quote("  \n");
  expect(box().value).toBe("Before\n\n> > older\n> newer\n\n");
});
