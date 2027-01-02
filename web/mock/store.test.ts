// @vitest-environment node
import { readFileSync } from "node:fs";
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

const names = (labels: { name: string }[]) => labels.map((l) => l.name);
const ids = (rows: { id: number }[]) => rows.map((r) => r.id);
/** Sets the clock to so many minutes after a fixed time. */
const at = (minutes: number) => {
  store.now = () => new Date(Date.UTC(2026, 11, 30, 12, minutes));
  return new Date(Date.UTC(2026, 11, 30, 12, minutes)).toISOString().replace(".000", "");
};

it("answers with exactly the fields of the contract", () => {
  store.addComment(issueId, { body: "x" });
  store.updateIssue(issueId, { title: "New", labels: ["bug"] });
  store.createIssue({ project_id: 1, title: "Other", body: `#${issueId}` });
  const fields = (value: object) => Object.keys(value).sort();
  const summary = [
    ...["id", "number", "project_id", "project_slug", "author", "agent_name", "title", "status", "labels", "assignee", "repo_ref"],
    ...["created_at", "updated_at", "comment_count", "attachment_count", "latest_verdict", "waiting_on"],
  ];
  const issue = store.getIssue(issueId);
  expect(fields(store.listIssues(new URLSearchParams())[0])).toEqual([...summary].sort());
  expect(fields(issue)).toEqual([...summary, "body", "comments", "attachments", "events", "mentioned_in"].sort());
  expect(fields(issue)).toHaveLength(22);
  expect(fields(issue.labels[0])).toEqual(["colour", "description", "name"]);
  expect(fields(issue.events[0])).toEqual(["agent_name", "author", "created_at", "id", "kind", "new", "old"]);
  expect(fields(issue.mentioned_in[0])).toEqual(
    ["agent_name", "author", "created_at", "excerpt", "id", "labels", "number", "project_id", "project_slug", "status", "title"],
  );
  expect(issue.comments[0].edited_at).toBe("");
  expect(fields(store.listProjects()[0])).toEqual(["counts", "created_at", "id", "name", "repo_tag", "slug"]);
  expect(fields(store.listLabels(1)[0])).toEqual(["colour", "description", "id", "issue_count", "name", "project_id"]);
});

describe("projects", () => {
  it("change their name and tag, but not their slug", () => {
    expect(store.updateProject(1, { name: "  New   name " })).toMatchObject({ slug: "demo", name: "New name", repo_tag: "" });
    expect(store.updateProject(1, { repo_tag: "repo" })).toMatchObject({ name: "New name", repo_tag: "repo" });
    expect(events).toEqual([1, 2].map(() => ({ type: "project.changed", project_id: 1 })));
    store.updateProject(1, { repo_tag: "repo" });
    expect(events).toHaveLength(2); // Nothing changed.
    for (const bad of [{}, { name: " " }, { slug: "other" }, { name: null }]) {
      expect(() => store.updateProject(1, bad)).toThrow(status(400));
    }
    expect(() => store.updateProject(9, { name: "x" })).toThrow(status(404));
  });

  it("start with GitHub's ten labels, as in the migration", () => {
    const sql = readFileSync(new URL("../../internal/db/migrations/0002_labels_assignee_history.sql", import.meta.url), "utf8");
    const rows = [...sql.matchAll(/^\s+\('([a-z ]+)',\s+'(#[0-9a-f]{6})', '((?:[^']|'')+)'\)/gm)];
    const expected = rows.map(([, name, colour, description]) => ({ name, colour, description: description.replaceAll("''", "'") }));
    expect(expected).toHaveLength(10);
    expect(store.listLabels(1).map(({ name, colour, description }) => ({ name, colour, description }))).toEqual(expected);
  });

  it("take their labels with them", () => {
    const [label] = store.listLabels(1);
    store.deleteProject(1);
    expect(() => store.updateLabel(label.id, { name: "x" })).toThrow(status(404));
    expect(() => store.getIssue(issueId)).toThrow(status(404));
  });
});

describe("labels", () => {
  const label = (name: string) => store.listLabels(1).find((l) => l.name === name)!;

  it("are tidied, and unique in a project", () => {
    const made = store.createLabel(1, { name: "  Long \n Echo ", colour: " #D73A4A ", description: " Too  long " });
    expect(made).toMatchObject({ name: "long echo", colour: "#d73a4a", description: "Too long", project_id: 1, issue_count: 0 });
    expect(events).toEqual([{ type: "project.changed", project_id: 1 }]);
    expect(() => store.createLabel(1, { name: "LONG echo", colour: "#000000" })).toThrow(
      expect.objectContaining({ status: 409, message: 'The project already has a label "long echo".' }),
    );
    for (const bad of [{ name: "" }, { colour: "red" }, { colour: "#fff" }, { color: "#ffffff" }, { name: "a".repeat(51) }]) {
      expect(() => store.createLabel(1, { name: "x", colour: "#000000", ...bad })).toThrow(status(400));
    }
    expect(() => store.createLabel(9, { name: "x", colour: "#000000" })).toThrow(status(404));
    expect(() => store.listLabels(9)).toThrow(status(404));
    const other = store.createProject({ slug: "other", name: "Other" });
    store.createLabel(other.id, { name: "long echo", colour: "#000000" });
  });

  it("change on every issue that has them, without a trace in its history", () => {
    store.updateIssue(issueId, { labels: ["question", "bug"] });
    const before = store.getIssue(issueId).events.length;
    const { id } = label("bug");
    events.length = 0;
    expect(store.updateLabel(id, { name: "Wrong", colour: "#ABCDEF", description: "" })).toMatchObject({ issue_count: 1 });
    expect(events).toEqual([{ type: "project.changed", project_id: 1 }]);
    const issue = store.getIssue(issueId);
    expect(names(issue.labels)).toEqual(["question", "wrong"]);
    expect(issue.labels[1]).toEqual({ name: "wrong", colour: "#abcdef", description: "" });
    expect(issue.events).toHaveLength(before);
    store.updateLabel(id, { name: "WRONG" }); // Its own name isn't a conflict.
    expect(events).toHaveLength(1);
    expect(() => store.updateLabel(id, { name: "question" })).toThrow(status(409));
    expect(() => store.updateLabel(id, {})).toThrow(status(400));
    expect(() => store.updateLabel(9999, { name: "x" })).toThrow(status(404));
  });

  it("leave their issues when deleted, and the history says so", () => {
    store.updateIssue(issueId, { labels: ["question", "bug"] });
    const { id } = label("bug");
    events.length = 0;
    store.deleteLabel(id);
    expect(events).toEqual([{ type: "project.changed", project_id: 1 }]);
    const issue = store.getIssue(issueId);
    expect(names(issue.labels)).toEqual(["question"]);
    expect(issue.events.at(-1)).toMatchObject({ kind: "label_removed", old: "bug", new: "", author: "human" });
    expect(() => store.deleteLabel(id)).toThrow(status(404));
  });

  it("must exist in the issue's project, or the error lists those that do", () => {
    const other = store.createProject({ slug: "other", name: "Other" });
    store.createLabel(other.id, { name: "elsewhere", colour: "#000000" });
    store.updateLabel(label("bug").id, { name: "bug, big" });
    const refused = expect.objectContaining({
      status: 400,
      message: expect.stringMatching(/^This project has no label "elsewhere"\. Use: accessibility, "bug, big", documentation, .*, wontfix\.$/),
    });
    expect(() => store.createIssue({ project_id: 1, title: "x", labels: ["elsewhere"] })).toThrow(refused);
    expect(() => store.updateIssue(issueId, { title: "Lost", labels: ["elsewhere"] })).toThrow(refused);
    expect(store.getIssue(issueId).title).toBe("Test");
    expect(store.listIssues(new URLSearchParams())).toHaveLength(1);
    const made = store.createIssue({ project_id: 1, title: "x", labels: [" Question ", "question", ""] });
    expect(names(made.labels)).toEqual(["question"]);
  });
});

describe("assignees", () => {
  const waiting = (id = issueId) => store.getIssue(id).waiting_on;

  it("are an agent for the user's new issues, and nobody for an agent's", () => {
    const create = (assignee?: string, author: "human" | "agent" = "human") =>
      store.createIssue({ project_id: 1, title: "x", assignee }, author).assignee;
    expect([create(), create(""), create("human"), create(undefined, "agent")]).toEqual(["agent", "", "human", ""]);
    expect(() => create("claude")).toThrow(status(400));
    const by = (assignee: string) => store.listIssues(new URLSearchParams({ assignee })).map((i) => i.assignee);
    expect(by("human")).toEqual(["human"]);
    expect(by("")).toHaveLength(5); // Any
    expect(() => by("none")).toThrow(status(400));
  });

  it("keep the user's own issues out of the inbox, except for verdicts", () => {
    store.updateIssue(issueId, { assignee: "human" });
    expect(waiting()).toBe("");
    store.addComment(issueId, { body: "Note to myself" });
    expect(waiting()).toBe("");
    const review = store.postReview(issueId, "Ready");
    store.addComment(issueId, { body: "Hm" });
    expect(waiting()).toBe("human");
    store.postVerdict(issueId, { review_id: review.id, verdict: "green", body: "" });
    expect(waiting()).toBe("agent");
    store.agentReply(issueId, "Thanks");
    expect(waiting()).toBe("");
  });

  it("hand an agent's issue over until an agent answers or someone else is assigned", () => {
    const ends: ((id: number) => unknown)[] = [
      (id) => store.agentReply(id, "On it"),
      (id) => store.postReview(id, "Ready"),
      (id) => store.updateIssue(id, { assignee: "" }),
      (id) => store.updateIssue(id, { assignee: "human" }),
      (id) => store.updateIssue(id, { status: "closed" }),
    ];
    for (const end of ends) {
      const { id } = store.createIssue({ project_id: 1, title: "x" }, "agent", "claude");
      expect(waiting(id)).toBe("");
      store.updateIssue(id, { assignee: "agent" });
      expect(waiting(id)).toBe("agent");
      store.updateIssue(id, { assignee: "agent", title: "y", status: "in_progress" });
      expect(waiting(id)).toBe("agent");
      end(id);
      expect(waiting(id)).not.toBe("agent");
    }
  });

  it("don't hand anything over if an agent sets them", () => {
    const { id } = store.createIssue({ project_id: 1, title: "x", assignee: "human" }, "agent", "claude");
    store.agentReply(id, "Mine", undefined, "claude", { assignee: "agent", labels: ["bug"] });
    expect(store.getIssue(id)).toMatchObject({ assignee: "agent", waiting_on: "", labels: [{ name: "bug" }] });
    expect(store.getIssue(id).events).toMatchObject([
      { kind: "assignee", old: "human", new: "agent", author: "agent", agent_name: "claude" },
      { kind: "label_added", old: "", new: "bug", author: "agent", agent_name: "claude" },
    ]);
  });
});

describe("history", () => {
  it("has each change, also those by reviews and verdicts", () => {
    const time = at(5);
    store.updateIssue(issueId, { title: " New  title ", assignee: "human", labels: ["bug", "question"], body: "x" });
    store.updateIssue(issueId, { labels: ["question", "invalid"], status: "in_progress" });
    const review = store.postReview(issueId, "Ready", [], [], "claude");
    store.postReview(issueId, "Again", [], [], "claude"); // Still in review, so nothing to add.
    expect(() => store.postVerdict(issueId, { review_id: review.id, verdict: "green" })).toThrow(status(409));
    store.postVerdict(issueId, { review_id: review.id + 1, verdict: "green" });
    const list = store.getIssue(issueId).events;
    expect(list.map((e) => [e.kind, e.old, e.new, e.agent_name || e.author])).toEqual([
      ["title", "Test", "New title", "human"],
      ["assignee", "agent", "human", "human"],
      ["body", "", "", "human"],
      ["label_added", "", "bug", "human"],
      ["label_added", "", "question", "human"],
      ["status", "open", "in_progress", "human"],
      ["label_removed", "bug", "", "human"],
      ["label_added", "", "invalid", "human"],
      ["status", "in_progress", "review", "claude"],
      ["status", "review", "closed", "human"],
    ]);
    expect(list[0].created_at).toBe(time);
    expect(ids(list)).toEqual([...ids(list)].sort((a, b) => a - b));
  });

  it("stays as it is if nothing really changed", () => {
    at(0);
    store.updateIssue(issueId, { labels: ["bug", "question"], body: "Text" });
    const before = store.getIssue(issueId);
    events.length = 0;
    at(9);
    const same = { title: " Test ", status: "open", labels: ["Question", "bug"], assignee: "agent", repo_ref: " ", body: "Text\n" };
    expect(store.updateIssue(issueId, same)).toEqual(before);
    expect(events).toEqual([]);
  });
});

describe("changes to an issue", () => {
  it("are refused if the description isn't the expected one", () => {
    store.updateIssue(issueId, { body: "- [ ] One" });
    events.length = 0;
    const stale = { title: "Lost", body: "- [x] One", expected_body: "- [ ] Old" };
    expect(() => store.updateIssue(issueId, stale)).toThrow(status(409));
    expect(() => store.updateIssue(issueId, { body: "x", expected_body: "" })).toThrow(status(409));
    expect(() => store.updateIssue(issueId, { expected_body: "- [ ] One" })).toThrow(status(400)); // Nothing to change
    expect(store.getIssue(issueId)).toMatchObject({ title: "Test", body: "- [ ] One" });
    expect(events).toEqual([]);
    expect(store.updateIssue(issueId, { body: "- [x] One", expected_body: "- [ ] One" }).body).toBe("- [x] One");
  });

  it("claim drafts for the description, all or none", () => {
    const other = store.createIssue({ project_id: 1, title: "Other" }).id;
    const [draft, foreign] = [issueId, other].map((id) => store.addAttachment(id, png, true));
    expect(() => store.updateIssue(issueId, { body: "Lost", attachment_ids: [draft.id, foreign.id] })).toThrow(status(400));
    expect(store.getIssue(issueId)).toMatchObject({ body: "", attachments: [] });
    events.length = 0;
    const issue = store.updateIssue(issueId, { attachment_ids: [draft.id, draft.id] });
    expect(issue.attachments).toMatchObject([{ id: draft.id, comment_id: null }]);
    expect(events).toEqual([{ type: "issue.changed", project_id: 1, project_slug: "demo", issue_id: issueId, issue_number: 1 }]);
    expect(() => store.updateIssue(issueId, { attachment_ids: [draft.id] })).toThrow(status(400));

    const version = { ...png, set: "a", version: "1" };
    const [one, two] = [store.addAttachment(issueId, version, true), store.addAttachment(issueId, version, true)];
    store.updateIssue(issueId, { attachment_ids: [one.id] });
    expect(() => store.updateIssue(issueId, { attachment_ids: [two.id] })).toThrow(status(400));
  });

  it("refuse what the board doesn't know", () => {
    for (const bad of [{ asignee: "human" }, { title: null }, { title: 1 }, { labels: "bug" }, { status: "review" }, {}]) {
      expect(() => store.updateIssue(issueId, bad)).toThrow(status(400));
    }
  });
});

describe("a new issue with files", () => {
  const file = (filename: string) => ({ filename, data: Buffer.from(filename) });
  const create = (body: string, ...files: string[]) =>
    store.createIssue({ project_id: 1, title: "x", body }, "human", "", files.map(file));

  it("gets the files' addresses in its text, in one event", () => {
    const issue = create("![b](upload:2) [a](<upload:1>) `upload:1`", "C:\\fakepath\\Shot.PNG", "b.txt");
    const [a, b] = issue.attachments;
    expect(issue.body).toBe(`![b](${b.url}) [a](<${a.url}>) \`upload:1\``);
    expect([a, b]).toMatchObject([
      { filename: "Shot.PNG", ext: ".png", comment_id: null },
      { filename: "b.txt", comment_id: null },
    ]);
    expect(store.media(b.id).data.toString()).toBe("b.txt");
    expect(events).toEqual([{ type: "issue.changed", project_id: 1, project_slug: "demo", issue_id: issue.id, issue_number: 2 }]);
  });

  it("leaves nothing if a number has no file", () => {
    for (const name of ["upload:0", "upload:3"]) {
      expect(() => create(`![](upload:1) ![](${name})`, "a.png", "b.png")).toThrow(
        expect.objectContaining({ status: 400, message: `The description uses ${name}, but there are 2 files.` }),
      );
    }
    expect(events).toEqual([]);
    expect(store.listIssues(new URLSearchParams())).toHaveLength(1);
  });

  it("keeps the text as it is without files", () => {
    expect(store.createIssue({ project_id: 1, title: "x", body: "![](upload:1)" }).body).toBe("![](upload:1)");
  });
});

it("deletes an issue with all that is in it", () => {
  const file = store.addAttachment(issueId, png);
  const comment = store.addComment(issueId, { body: "x" });
  const other = store.createIssue({ project_id: 1, title: "Other", body: `#${issueId}` }).id;
  store.addComment(issueId, { body: `See #${other}` });
  expect(ids(store.getIssue(other).mentioned_in)).toEqual([issueId]);
  events.length = 0;
  store.deleteIssue(issueId);
  expect(events).toEqual([{ type: "issue.deleted", project_id: 1, project_slug: "demo", issue_id: issueId, issue_number: 1 }]);
  expect(() => store.getIssue(issueId)).toThrow(status(404));
  expect(() => store.deleteIssue(issueId)).toThrow(status(404));
  expect(() => store.media(file.id)).toThrow(status(404));
  expect(() => store.editComment(comment.id, { body: "y" })).toThrow(status(404));
  expect(store.getIssue(other).mentioned_in).toEqual([]);
  expect(store.createIssue({ project_id: 1, title: "Next" }).number).toBe(3); // Numbers aren't used again.
});

describe("edited comments", () => {
  it("get a new text and more files, and keep their place", () => {
    at(0);
    const { id, created_at } = store.addComment(issueId, { body: "First" });
    store.agentReply(issueId, "Answer");
    const draft = store.addAttachment(issueId, png, true);
    events.length = 0;
    const edited_at = at(5);
    expect(store.editComment(id, { body: "First \n" }).edited_at).toBe(""); // The same text
    expect(events).toEqual([]);
    expect(store.editComment(id, { body: "  Better\n" })).toMatchObject({ id, body: "  Better", created_at, edited_at });
    expect(events).toEqual([{ type: "issue.changed", project_id: 1, project_slug: "demo", issue_id: issueId, issue_number: 1 }]);
    expect(store.getIssue(issueId)).toMatchObject({ updated_at: edited_at, waiting_on: "", comment_count: 2 });

    expect(() => store.editComment(id, { body: " " })).toThrow(status(400));
    expect(store.editComment(id, { body: "", attachment_ids: [draft.id] }).body).toBe("");
    expect(store.getIssue(issueId).attachments).toMatchObject([{ id: draft.id, comment_id: id }]);
    expect(() => store.editComment(id, { body: "x", attachment_ids: [draft.id] })).toThrow(status(400));
  });

  it("are never an agent's, nor a verdict", () => {
    const reply = store.agentReply(issueId, "Mine");
    const review = store.postReview(issueId, "Ready");
    const verdict = store.postVerdict(issueId, { review_id: review.id, verdict: "red", body: "No" }).comments.at(-1)!;
    for (const { id } of [reply, review, verdict]) expect(() => store.editComment(id, { body: "x" })).toThrow(status(400));
    const { id } = store.addComment(issueId, { body: "Note" });
    expect(() => store.editComment(id, { attachment_ids: [] })).toThrow(expect.objectContaining({ message: expect.stringContaining('"body" is missing') }));
    expect(() => store.editComment(9999, { body: "x" })).toThrow(status(404));
  });
});

describe("references", () => {
  const refs = (query: string) => store.getRefs(new URLSearchParams(query));

  it("are found by number, in the order given", () => {
    const { id } = store.createIssue({ project_id: 1, title: "Echo", body: "**Too** long\n\n![](/api/media/1)", labels: ["bug"] });
    expect(ids(refs("project_id=1&numbers=2,99,1,2"))).toEqual([id, issueId]);
    expect(refs("project_id=1&numbers=2")[0]).toMatchObject({
      ...{ id, number: 2, project_id: 1, project_slug: "demo" },
      ...{ title: "Echo", excerpt: "Too long", labels: [{ name: "bug" }] },
    });
    const numbers = ["", "1,", "0", "01", "x", "1.0", `${"1,".repeat(100)}1`].map((list) => `project_id=1&numbers=${list}`);
    const others = [
      ...["", "project_id=1", "numbers=1", "numbers=1&q=x", "project_id=1&numbers=1&q=x", "project_id=0&numbers=1"],
      ...["ids=1", "project_id=1&ids=1", "q=a&limit=5", "project_id=1&numbers=1&numbers=2"],
    ];
    for (const bad of [...numbers, ...others]) expect(() => refs(bad), bad).toThrow(status(400));
    expect(() => refs("project_id=9&numbers=1")).toThrow(status(404));
  });

  // The same as TestFindRefs in internal/board/refs_test.go.
  it("are found by text: numbers first, then titles from the newest, only in the project if one is given", () => {
    store = new MockStore();
    for (const slug of ["audio", "core"]) store.createProject({ slug, name: slug });
    const titles: Record<number, string> = { 3: "Echo 2", 4: "Echo 2", 5: "100% done" };
    // Odd ids are #1 to #11 in audio, and even ones in core.
    for (let i = 1; i <= 22; i++) store.createIssue({ project_id: i % 2 ? 1 : 2, title: titles[i] ?? "Knock" });
    expect(ids(refs("q=2"))).toEqual([3, 4]);
    expect(ids(refs("q=1"))).toEqual([1, 2, 19, 20, 21, 22, 5]);
    expect(ids(refs("q=1&project_id=2"))).toEqual([2, 20, 22]);
    expect(ids(refs("q=1&project_id=1"))).toEqual([1, 19, 21, 5]);
    expect(ids(refs("q=22"))).toEqual([]); // An id, but not a number
    expect(ids(refs("q=+ECHO++2+"))).toEqual([4, 3]);
    expect(ids(refs("q=%25"))).toEqual([5]);
    expect(ids(refs("q=knock"))).toEqual([22, 21, 20, 19, 18, 17, 16, 15]);
    expect(ids(refs("q=&project_id=1"))).toEqual([21, 19, 17, 15, 13, 11, 9, 7]);
    expect(refs("q=99")).toEqual([]);
  });

  it("to an issue are listed on it, by the rules of the page", () => {
    const add = (body: string) => store.createIssue({ project_id: 1, title: "x", body }).id;
    const inComment = add("");
    const inBody = add(`After #${issueId}, see also #${issueId}.`);
    add(`Not \`#${issueId}\`, #${issueId}2, #${issueId}.5 or [this #${issueId}](https://a.b)\n\n    #${issueId}`);
    store.addComment(issueId, { body: `This is #${issueId}` });
    const { id } = store.addComment(inComment, { body: `Same as #${issueId}` });
    expect(ids(store.getIssue(issueId).mentioned_in)).toEqual([inComment, inBody]);
    store.editComment(id, { body: "Nothing" });
    expect(ids(store.getIssue(issueId).mentioned_in)).toEqual([inBody]);
  });
});

describe("numbers", () => {
  const create = (project_id: number, more: object = {}) => store.createIssue({ project_id, title: "x", ...more });

  it("count from 1 in each project, and are never used again", () => {
    const other = store.createProject({ slug: "other", name: "Other" }).id;
    expect(store.getIssue(issueId)).toMatchObject({ number: 1, project_slug: "demo" });
    const first = create(other);
    expect(first).toMatchObject({ id: issueId + 1, number: 1, project_slug: "other" });
    expect([create(1).number, create(other).number, create(1).number]).toEqual([2, 2, 3]);

    store.deleteIssue(store.getIssueByNumber("demo", 3).id);
    expect(create(1).number).toBe(4);
    for (const { id } of store.listIssues(new URLSearchParams("project_id=1"))) store.deleteIssue(id);
    expect(create(1).number).toBe(5);
    expect(() => create(1, { labels: ["none"] })).toThrow(status(400));
    expect(() => create(1, { title: " " })).toThrow(status(400));
    expect(create(1).number).toBe(6); // A refused issue takes none.
    expect(create(other).number).toBe(3);
  });

  it("find an issue only in its own project", () => {
    const other = store.createProject({ slug: "other", name: "Other" }).id;
    const { id } = create(other);
    expect(store.getIssueByNumber("demo", 1)).toEqual(store.getIssue(issueId));
    expect(store.getIssueByNumber("other", 1)).toEqual(store.getIssue(id));
    const missing = (message: string) => expect.objectContaining({ status: 404, message });
    expect(() => store.getIssueByNumber("other", id)).toThrow(missing(`There is no issue #${id} in project "other".`));
    expect(() => store.getIssueByNumber("nope", 1)).toThrow(missing("There is no such project. Use one of: demo, other."));
  });

  it("mean an issue of the same project in a text", () => {
    const other = store.createProject({ slug: "other", name: "Other" }).id;
    const target = create(other).id;
    const mention = create(other, { body: "See #1" });
    const here = create(1, { body: "See #1" });
    expect(store.getIssue(target).mentioned_in).toMatchObject([{ id: mention.id, number: 2, project_id: other, project_slug: "other" }]);
    expect(ids(store.getIssue(issueId).mentioned_in)).toEqual([here.id]);
    const found = (query: string) => ids(store.getRefs(new URLSearchParams(query)));
    expect([found(`project_id=1&numbers=1,2`), found(`project_id=${other}&numbers=1,2`)]).toEqual([
      [issueId, here.id],
      [target, mention.id],
    ]);
  });

  it("are in each event of an issue, with the project's slug", () => {
    const other = store.createProject({ slug: "other", name: "Other" }).id;
    events.length = 0;
    const { id } = create(other);
    store.addComment(id, { body: "x" });
    store.addAttachment(id, png);
    store.deleteIssue(id);
    const issue = { project_id: other, project_slug: "other", issue_id: id, issue_number: 1 };
    expect(events).toEqual([
      { type: "issue.changed", ...issue },
      { type: "comment.created", ...issue, kind: "note" },
      { type: "attachment.created", ...issue },
      { type: "issue.deleted", ...issue },
    ]);
  });
});

it("seeds labels, assignees, history and references", () => {
  const seeded = seededStore();
  const issues = seeded.listIssues(new URLSearchParams()).map((i) => seeded.getIssue(i.id));
  const all = <T>(pick: (issue: (typeof issues)[number]) => T[]) => new Set(issues.flatMap(pick));
  expect(all((i) => [i.assignee])).toEqual(new Set(["", "human", "agent"]));
  expect(all((i) => i.events.map((e) => e.kind))).toEqual(new Set(["status", "title", "assignee", "label_added", "label_removed"]));
  expect(issues.some((i) => i.mentioned_in.length > 1)).toBe(true);
  expect(issues.filter((i) => i.number === 1).map((i) => i.project_slug).sort()).toEqual(["piano-synth", "shader-lab"]);
  expect(issues.some((i) => i.comments.some((c) => c.edited_at))).toBe(true);
  expect(all((i) => i.labels.map((l) => l.colour)).size).toBeGreaterThan(8);
});
