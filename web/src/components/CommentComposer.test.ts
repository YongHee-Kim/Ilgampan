import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { addComment, ApiError, uploadAttachment } from "../lib/api";
import { drafts } from "../lib/drafts.svelte";
import { playback } from "../lib/playback.svelte";
import type { Attachment, Comment } from "../lib/types";
import CommentComposer from "./CommentComposer.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  addComment: vi.fn(),
  uploadAttachment: vi.fn(),
}));

const upload = vi.mocked(uploadAttachment);
const post = vi.mocked(addComment);
const onPosted = vi.fn();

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
  render(CommentComposer, { issueId: 4, onPosted });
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
