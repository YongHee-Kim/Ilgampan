import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { tick } from "svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { seededStore } from "../../mock/seed";
import { HttpError, type MockStore } from "../../mock/store";
import { ApiError, postVerdict } from "../lib/api";
import { drafts } from "../lib/drafts.svelte";
import { playback } from "../lib/playback.svelte";
import type { Comment, IssueDetail as Issue } from "../lib/types";
import IssueDetail from "./IssueDetail.svelte";

// The whole issue page, against the rules of the mock board.
vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  postVerdict: vi.fn(),
}));
vi.mock("./Attachments.svelte", async () => ({ default: (await import("./IssueDetailProbe.test.svelte")).default }));
vi.stubGlobal("recordAttachments", () => {});

const post = vi.mocked(postVerdict);
let store: MockStore;
let id: number;
let review: Comment;
let view: ReturnType<typeof render>;

const fetched = () => structuredClone(store.getIssue(id));
const refresh = (issue: Issue = fetched()) => view.rerender({ issue });
const onChanged = vi.fn((updated?: Issue) => void refresh(updated));

function open() {
  view = render(IssueDetail, { issue: fetched(), onChanged });
}
function reload() {
  view.unmount();
  drafts.reload();
  open();
}

const panel = (n = 2) => screen.getByRole("region", { name: `Your answer to review ${n}` });
const button = (name: string, n?: number) => within(panel(n)).getByRole<HTMLButtonElement>("button", { name });
/** Chooses a verdict and posts it. */
async function answer(name: string, n?: number) {
  await fireEvent.click(button(name, n));
  await fireEvent.click(button("Post review", n));
}
const mark = (check: number, name: string, n?: number) =>
  within(within(panel(n)).getByRole("group", { name: `Check ${check}` })).getByRole("button", { name });
const field = (label: string) => screen.getByLabelText<HTMLTextAreaElement>(label);
const write = (label: string, value: string) => fireEvent.input(field(label), { target: { value } });
const COMMENT = "Comment on review 2";
const NOTE = "Note on check 2";

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  drafts.reload();
  vi.stubGlobal("fetch", async (url: string) => {
    try {
      if (url.startsWith("/api/media/")) store.media(Number(url.split("/").at(-1)));
      else return Response.json(fetched());
    } catch {
      return new Response(null, { status: 404 });
    }
    return new Response(null);
  });
  store = seededStore();
  id = store.listIssues(new URLSearchParams("status=review")).find((i) => i.title.includes("echo"))!.id;
  review = store.getIssue(id).comments.at(-1)!;
  post.mockImplementation(async (issueId, input) => {
    try {
      return structuredClone(store.postVerdict(issueId, { ...input }));
    } catch (err) {
      throw new ApiError((err as HttpError).status, (err as HttpError).message);
    }
  });
  open();
});

it.each([
  ["Approve", "green", "closed"],
  ["Approve with follow-ups", "amber", "in_progress"],
  ["Request changes", "red", "in_progress"],
])("%s sends %s with the text, marks and notes", async (name, verdict, status) => {
  const [first, second] = review.checklist;
  await fireEvent.click(mark(1, "Pass"));
  await write(NOTE, "Still two sounds");
  await write(COMMENT, "Nearly there");
  await answer(name);
  expect(post.mock.calls).toEqual([
    [
      id,
      {
        review_id: review.id,
        verdict,
        body: "Nearly there",
        items: [
          { id: first.id, mark: "pass", note: "" },
          { id: second.id, mark: "", note: "Still two sounds" },
        ],
        attachment_ids: [],
      },
    ],
  ]);
  await waitFor(() => expect(screen.queryByRole("region", { name: /Your answer/ })).toBeNull());
  expect(store.getIssue(id).status).toBe(status);
  expect(localStorage).toHaveLength(0);

  // The answer now shows in the timeline.
  const lists = screen.getAllByRole("list", { name: "Checklist" });
  expect(lists).toHaveLength(2);
  expect(lists[1].textContent).toContain("Still two sounds");
  expect(lists[1].textContent).toContain("Not checked");
});

it("counts marks, takes them back, and warns beside Approve without blocking it", async () => {
  const hint = () => document.getElementById(button("Post review").getAttribute("aria-describedby")!)!.textContent;
  await fireEvent.click(button("Approve"));
  expect(panel().textContent).toContain("0 of 3 checked");
  await fireEvent.click(mark(1, "Fail"));
  await fireEvent.click(mark(2, "Pass"));
  expect(mark(1, "Fail").ariaPressed).toBe("true");
  expect(panel().textContent).toContain("2 of 3 checked");
  expect(hint()).toContain("1 not checked, 1 failed");
  expect(button("Post review").ariaDisabled).toBe("false");

  await fireEvent.click(mark(1, "Pass"));
  expect([mark(1, "Pass").ariaPressed, mark(1, "Fail").ariaPressed]).toEqual(["true", "false"]);
  await fireEvent.click(mark(1, "Pass"));
  expect(mark(1, "Pass").ariaPressed).toBe("false");
  await fireEvent.click(button("Post review"));
  expect(post.mock.calls[0][1].items).toEqual([{ id: review.checklist[1].id, mark: "pass", note: "" }]);
});

it("asks for text instead of sending amber or red without it", async () => {
  await fireEvent.click(mark(1, "Fail"));
  await write(COMMENT, "   ");
  for (const name of ["Approve with follow-ups", "Request changes"]) await answer(name);
  expect(post).not.toHaveBeenCalled();
  expect(screen.getByRole("alert").textContent).toContain("Write a comment or a note first.");
  await waitFor(() => expect(document.activeElement).toBe(field(COMMENT)));

  await write(NOTE, "Too quiet");
  expect(screen.queryByRole("alert")).toBeNull();
  await fireEvent.click(button("Post review"));
  expect(post).toHaveBeenCalledOnce();
});

it("restores a verdict and a comment after a reload", async () => {
  await fireEvent.click(mark(3, "Fail"));
  await write(NOTE, "Half a note");
  await write(COMMENT, "Half an answer");
  await write("Comment", "Half a comment");
  reload();
  expect(mark(3, "Fail").ariaPressed).toBe("true");
  expect([NOTE, COMMENT, "Comment"].map((label) => field(label).value)).toEqual([
    "Half a note",
    "Half an answer",
    "Half a comment",
  ]);
});

it("keeps the text when a file has expired, and posts without it", async () => {
  const shot = store.addAttachment(id, { filename: "shot.png", data: Buffer.from("x") }, true);
  drafts.verdict(id, review.id).addFile(shot);
  await tick();
  await write(COMMENT, "See the picture");
  store.expireDrafts();
  await answer("Request changes");
  await within(panel()).findByText(/Not posted, because a file is missing/);
  expect(panel().textContent).toContain("No longer on the board: shot.png.");
  expect(field(COMMENT).value).toBe("See the picture");
  await fireEvent.click(button("Post review"));
  expect(post.mock.calls[1][1]).toMatchObject({ body: "See the picture", attachment_ids: [] });
  await waitFor(() => expect(store.getIssue(id).latest_verdict).toBe("red"));
  expect(store.getIssue(id).status).toBe("in_progress");
});

it("says at once that a new review has arrived, and leaves the field alone", async () => {
  await fireEvent.click(mark(1, "Pass"));
  await write(NOTE, "Two sounds");
  await write(COMMENT, "Half an ans");
  const typing = field(COMMENT);
  typing.focus();
  const next = store.postReview(id, "Newer", [], [{ text: "Louder" }]);
  await refresh();

  expect(within(panel(2)).getByRole("alert").textContent).toContain("Review 3 has arrived");
  expect(field(COMMENT)).toBe(typing);
  expect(document.activeElement).toBe(typing);
  await write(COMMENT, "Half an answer");
  expect(within(panel(2)).queryByRole("button", { name: "Approve" })).toBeNull();
  expect(mark(1, "Pass", 3).ariaPressed).toBe("false");
  expect(field("Comment on review 3").value).toBe("");

  // The text moves, and the mark doesn't.
  await fireEvent.click(button("Move to review 3", 2));
  expect(screen.queryByRole("region", { name: "Your answer to review 2" })).toBeNull();
  expect(field("Comment on review 3").value).toBe("On review 2: Half an answer\n\nReview 2, check 2: Two sounds");
  await waitFor(() => expect(document.activeElement).toBe(field("Comment on review 3")));
  await answer("Request changes", 3);
  expect(post.mock.calls[0][1]).toMatchObject({ review_id: next.id, items: [] });
});

it("after a 409, keeps the answer and moves it to a comment, with its files and marks", async () => {
  const shot = store.addAttachment(id, { filename: "shot.png", data: Buffer.from("x") }, true);
  drafts.verdict(id, review.id).addFile(shot);
  await fireEvent.click(mark(1, "Fail"));
  await write(COMMENT, "Not yet");
  await write("Comment", "Already here");
  // Answered elsewhere, and this page hasn't heard of it.
  store.postVerdict(id, { review_id: review.id, verdict: "green", body: "" });
  await answer("Request changes");
  expect((await within(panel()).findByRole("alert")).textContent).toContain("answered already");
  expect(field(COMMENT).value).toBe("Not yet");

  await fireEvent.click(button("Move to a comment"));
  expect(field("Comment").value).toBe("Already here\n\nOn review 2: Not yet\n\nReview 2, check 1 (fail)\n\nReview 2, verdict not posted: Request changes");
  expect(drafts.comment(id).files.map((f) => f.id)).toEqual([shot.id]);
  expect(screen.queryByRole("region", { name: /Your answer/ })).toBeNull();
  reload();
  expect(field("Comment").value).toContain("Not yet");
});

it("asks before it deletes an answer", async () => {
  await write(COMMENT, "Something");
  store.updateIssue(id, { status: "open" });
  await refresh();
  expect(within(panel()).getByRole("alert").textContent).toContain("no longer in review");
  await fireEvent.click(button("Delete"));
  await fireEvent.click(button("Keep"));
  expect(field(COMMENT).value).toBe("Something");
  await fireEvent.click(button("Delete"));
  await fireEvent.click(button("Delete"));
  expect(screen.queryByRole("region", { name: /Your answer/ })).toBeNull();
  expect(localStorage).toHaveLength(0);
});

it("shows no warning when news of the user's own verdict comes before the reply", async () => {
  let reply!: () => void;
  post.mockImplementation(async (issueId, input) => {
    const updated = structuredClone(store.postVerdict(issueId, { ...input }));
    await new Promise<void>((resolve) => (reply = resolve));
    return updated;
  });
  await write(COMMENT, "Good");
  await answer("Approve");
  await refresh();
  expect(within(panel()).queryByRole("alert")).toBeNull();
  await fireEvent.click(button("Posting…")); // Does nothing
  expect(post).toHaveBeenCalledOnce();
  reply();
  await waitFor(() => expect(screen.queryByRole("region", { name: /Your answer/ })).toBeNull());
});

it("keeps everything when the board can't be reached", async () => {
  await write(COMMENT, "Good");
  post.mockRejectedValue(new ApiError(0, "Can't reach the board."));
  await answer("Approve");
  await within(panel()).findByText(/Can't reach the board\. Your answer is still here\./);
  expect(field(COMMENT).value).toBe("Good");
  expect(button("Post review").ariaDisabled).toBe("false");
});

it("puts timestamps in the comment first, and then in the note used last", async () => {
  const source = { attachmentIds: [9], position: () => ({ attachmentId: 9, seconds: 5.2 }), playFrom() {}, pause() {} };
  const remove = playback.register(source);
  playback.started(source);
  playback.insertTimestamp();
  await waitFor(() => expect(field(COMMENT).value).toBe("[9@0:05.2] "));
  field(NOTE).focus();
  playback.insertTimestamp();
  remove();
  await waitFor(() => expect(field(NOTE).value).toBe("[9@0:05.2] "));
  expect(drafts.verdict(id, review.id).answer(review.checklist[1].id).note).toBe("[9@0:05.2] ");
});

it("sends nothing until a verdict is chosen, and lets the user change it or take it back", async () => {
  await write(COMMENT, "Text");
  const pressed = () =>
    ["Approve", "Approve with follow-ups", "Request changes"].map((name) => button(name).ariaPressed === "true");
  await fireEvent.click(button("Post review"));
  expect(within(panel()).getByRole("alert").textContent).toBe("Choose a verdict first.");
  expect(document.activeElement).toBe(button("Approve"));
  await fireEvent.click(button("Approve"));
  await fireEvent.click(button("Request changes"));
  expect(pressed()).toEqual([false, false, true]);
  await fireEvent.click(button("Request changes"));
  expect(pressed()).toEqual([false, false, false]);
  expect(button("Post review").ariaDisabled).toBe("true");
  expect(post).not.toHaveBeenCalled();
});

it("posts with Ctrl+Enter in the comment, but only a chosen verdict", async () => {
  await write(COMMENT, "Text");
  const press = () => fireEvent.keyDown(field(COMMENT), { key: "Enter", ctrlKey: true });
  await press();
  expect(post).not.toHaveBeenCalled();
  expect(within(panel()).getByRole("alert").textContent).toBe("Choose a verdict first.");
  await fireEvent.click(button("Approve with follow-ups"));
  await press();
  expect(post.mock.calls.map((c) => c[1].verdict)).toEqual(["amber"]);
});

it("restores a chosen verdict, but doesn't move it to a newer review", async () => {
  await fireEvent.click(button("Approve"));
  reload();
  expect(button("Approve").ariaPressed).toBe("true");
  expect(post).not.toHaveBeenCalled();
  await write(COMMENT, "Fine");
  store.postReview(id, "Newer");
  await refresh();
  await fireEvent.click(button("Move to review 3", 2));
  expect(button("Approve", 3).ariaPressed).toBe("false");
  expect(field("Comment on review 3").value).toBe("On review 2: Fine");
});
