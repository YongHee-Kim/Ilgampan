// @vitest-environment node
import { beforeEach, describe, expect, it } from "vitest";
import type { BoardEvent, Comment } from "../src/lib/types.ts";
import { seededStore } from "./seed.ts";
import { MockStore } from "./store.ts";

let store: MockStore;
let issueId: number;
let events: BoardEvent[];
const png = { filename: "Shot.PNG", data: Buffer.from("x") };
const status = (code: number) => expect.objectContaining({ status: code });

beforeEach(() => {
  store = new MockStore();
  const project = store.createProject({ slug: "demo", name: "Demo" });
  issueId = store.createIssue({ project_id: project.id, title: "Test" }).id;
  events = [];
  store.onEvent = (e) => events.push(e);
});

describe("verdicts", () => {
  let review: Comment;
  const post = (input: object) => store.postVerdict(issueId, { review_id: review.id, body: "", ...input });
  beforeEach(() => {
    review = store.postReview(issueId, "Ready", [], [{ text: "One" }, { text: "Two" }]);
  });

  it.each([
    ["green", "closed"],
    ["amber", "in_progress"],
    ["red", "in_progress"],
  ])("%s sets the status to %s and waits on the agent", (verdict, expected) => {
    const issue = post({ verdict, body: "Text" });
    expect(issue).toMatchObject({ status: expected, latest_verdict: verdict, waiting_on: "agent" });
    expect(issue.comments.at(-1)).toMatchObject({ kind: "feedback", author: "human", review_id: review.id });
  });

  it("needs text for amber and red, in the body or in a note", () => {
    const [one, two] = review.checklist;
    for (const verdict of ["amber", "red"]) {
      expect(() => post({ verdict, body: "  ", items: [{ id: one.id, mark: "fail", note: "" }] })).toThrow(status(400));
    }
    expect(store.getIssue(issueId).status).toBe("review");
    const issue = post({ verdict: "red", items: [{ id: two.id, mark: "fail", note: "Too quiet" }] });
    expect(issue.comments[0].checklist).toMatchObject([
      { mark: "", note: "" },
      { mark: "fail", note: "Too quiet" },
    ]);
  });

  it("refuses an outdated review, or an issue that isn't in review", () => {
    const newer = store.postReview(issueId, "Again");
    expect(() => post({ verdict: "green" })).toThrow(status(409));
    review = newer;
    post({ verdict: "green" });
    expect(() => post({ verdict: "green" })).toThrow(status(409));
  });

  it("changes nothing when any part is invalid", () => {
    const draft = store.addAttachment(issueId, png, true);
    const items = [{ id: review.checklist[0].id, mark: "pass", note: "" }];
    expect(() => post({ verdict: "green", items, attachment_ids: [draft.id, 999] })).toThrow(status(400));
    expect(() => post({ verdict: "green", items: [...items, { id: 999 }] })).toThrow(status(400));
    expect(() => post({ verdict: "" })).toThrow(status(400));
    const issue = store.getIssue(issueId);
    expect(issue).toMatchObject({ status: "review", comment_count: 1, attachment_count: 0 });
    expect(issue.comments[0].checklist[0].mark).toBe("");
  });
});

describe("reviews", () => {
  const wav = (set: string, version: string) => ({ filename: "a.wav", data: Buffer.from("x"), set, version });

  it("refuse a checklist with an unknown set, and the same version twice", () => {
    expect(() => store.postReview(issueId, "Ready", [wav("a", "1")], [{ text: "One", sets: ["b"] }])).toThrow(status(400));
    expect(() => store.postReview(issueId, "Ready", [wav("a", "1"), wav("a", "1")])).toThrow(status(400));
    expect(store.getIssue(issueId)).toMatchObject({ status: "open", comment_count: 0, attachment_count: 0 });
    store.postReview(issueId, "Ready", [wav("a", "1"), wav("a", "2"), wav("b", "1")], [{ text: "One", sets: ["a", "b"] }]);
    expect(store.getIssue(issueId).status).toBe("review");
  });
});

describe("drafts", () => {
  it("can expire", () => {
    const kept = store.addAttachment(issueId, png);
    const draft = store.addAttachment(issueId, png, true);
    store.expireDrafts();
    expect(() => store.media(draft.id)).toThrow(status(404));
    expect(store.media(kept.id).attachment.id).toBe(kept.id);
    expect(() => store.addComment(issueId, { body: "Hi", attachment_ids: [draft.id] })).toThrow(status(400));
  });

  it("stay hidden until a comment claims them", () => {
    const draft = store.addAttachment(issueId, png, true);
    expect(draft).toMatchObject({ comment_id: null, ext: ".png", media_type: "image" });
    expect(draft).not.toHaveProperty("data");
    expect(events).toEqual([]);
    expect(store.getIssue(issueId)).toMatchObject({ attachment_count: 0, attachments: [] });

    const comment = store.addComment(issueId, { body: "", attachment_ids: [draft.id] });
    expect(store.getIssue(issueId).attachments).toMatchObject([{ id: draft.id, comment_id: comment.id }]);
    expect(() => store.addComment(issueId, { body: "", attachment_ids: [draft.id] })).toThrow(status(400));
  });

  it("can't be claimed from another issue", () => {
    const other = store.createIssue({ project_id: 1, title: "Other" }).id;
    const draft = store.addAttachment(other, png, true);
    expect(() => store.addComment(issueId, { body: "Hi", attachment_ids: [draft.id] })).toThrow(status(400));
  });

  it("need a set and a version together", () => {
    expect(() => store.addAttachment(issueId, { ...png, set: "a" }, true)).toThrow(status(400));
  });

  it("a comment needs text or a file", () => {
    expect(() => store.addComment(issueId, { body: " " })).toThrow(status(400));
  });
});

it("works out who each issue is waiting on", () => {
  const waiting = () => store.getIssue(issueId).waiting_on;
  expect(waiting()).toBe("agent"); // Created by the user, no comments
  store.agentReply(issueId, "On it");
  expect(waiting()).toBe("");
  const review = store.postReview(issueId, "Ready");
  expect(waiting()).toBe("human");
  store.addComment(issueId, { body: "One question" });
  expect(waiting()).toBe("agent");
  store.postVerdict(issueId, { review_id: review.id, verdict: "green", body: "" });
  expect(waiting()).toBe("agent"); // Closed, approval not read
  store.agentReply(issueId, "Thanks");
  expect(waiting()).toBe("");
});

it("seeds every status and the cases other tasks need", () => {
  const seeded = seededStore();
  const issues = seeded.listIssues(new URLSearchParams()).map((i) => seeded.getIssue(i.id));
  expect(new Set(issues.map((i) => i.status)).size).toBe(4);
  const echo = issues.find((i) => i.title.includes("natural echo"))!;
  const latest = echo.comments.at(-1)!;
  expect(latest.checklist).toHaveLength(3);
  const own = echo.attachments.filter((a) => a.comment_id === latest.id);
  expect(new Set(own.map((a) => a.set))).toEqual(new Set(["strikes C4", "stage view", ""]));
  // The timestamps point at files on the same issue.
  const red = echo.comments.find((c) => c.verdict === "red")!;
  const ids = [...red.body.matchAll(/\[(\d+)@/g)].map((m) => Number(m[1]));
  expect(ids).toHaveLength(3);
  for (const id of ids) expect(echo.attachments.some((a) => a.id === id)).toBe(true);
});
