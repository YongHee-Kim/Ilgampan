import { beforeEach, describe, expect, it, vi } from "vitest";
import { DraftStore } from "./drafts.svelte";
import type { Attachment } from "./types";

const DAY = 24 * 60 * 60 * 1000;
const file = (id: number) => ({ id, filename: `${id}.png`, url: `/api/media/${id}` }) as Attachment;
/** A second tab, or the same one after a reload. */
const tab = (now?: () => number) => new DraftStore(localStorage, now);

beforeEach(() => localStorage.clear());

it("restores text, file details and answers, for each issue and review apart", () => {
  const draft = tab().verdict(9, 17);
  draft.text = "Too quiet";
  draft.addFile(file(112));
  draft.setAnswer(5, { mark: "fail" });
  draft.setAnswer(5, { note: "Two sounds" });

  const again = tab();
  const restored = again.verdict(9, 17);
  expect(restored).toMatchObject({ text: "Too quiet", files: [file(112)], started: true, empty: false });
  expect(restored.answer(5)).toEqual({ mark: "fail", note: "Two sounds" });
  expect(again.verdict(9, 18).empty).toBe(true);
  expect(again.verdict(8, 17).empty).toBe(true);
  expect(again.comment(9).empty).toBe(true);
});

it("still reads drafts that were saved before verdicts were part of them", () => {
  const old = { saved: Date.now(), text: "Old", files: [file(1)], answers: { 5: { mark: "pass", note: "" } } };
  localStorage.setItem("ilgampan.draft.v1.verdict.9.17", JSON.stringify(old));
  const draft = tab().verdict(9, 17);
  expect(draft).toMatchObject({ text: "Old", files: [file(1)], verdict: "", started: true });
  expect(draft.answer(5).mark).toBe("pass");
  draft.verdict = "red";
  expect(tab().verdict(9, 17)).toMatchObject({ text: "Old", verdict: "red" });
});

it("removes a draft that is posted or empty", () => {
  const draft = tab().comment(9);
  draft.text = "Hello";
  draft.posted(draft.snapshot);
  expect(draft).toMatchObject({ text: "", started: false });
  expect(localStorage).toHaveLength(0);

  draft.setAnswer(5, { mark: "pass" });
  draft.setAnswer(5, { mark: "" });
  expect(localStorage).toHaveLength(0);
});

it("forgets drafts after 30 days, and unreadable ones, but touches nothing else", () => {
  tab(() => Date.now() - 31 * DAY).comment(1).text = "Old";
  tab(() => Date.now() - 29 * DAY).comment(2).text = "Recent";
  localStorage.setItem("ilgampan.draft.v1.comment.3", "{broken");
  localStorage.setItem("other", "Not ours");
  const store = tab();
  expect([1, 2, 3].map((id) => store.comment(id).text)).toEqual(["", "Recent", ""]);
  expect(localStorage).toHaveLength(2);
});

describe("two tabs", () => {
  it("follow each other", () => {
    const [a, b] = [tab(), tab()];
    const [one, two] = [a.comment(9), b.comment(9)];
    one.text = "From one";
    b.follow(one.key);
    expect(two.text).toBe("From one");
    two.text += ", then two";
    a.follow(one.key);
    expect(one.text).toBe("From one, then two");
    one.posted(one.snapshot);
    b.follow(one.key);
    expect(two.empty).toBe(true);
  });

  it("keep both texts, marks and files when neither heard of the other", () => {
    const [one, two] = [tab().verdict(9, 17), tab().verdict(9, 17)];
    one.text = "From one";
    one.addFile(file(1));
    one.setAnswer(5, { mark: "pass", note: "Fine" });
    // `two` still shows an empty draft, because no event has reached it.
    two.text = "From two";
    two.addFile(file(2));
    two.setAnswer(6, { mark: "fail" });
    two.verdict = "amber";
    one.follow();
    for (const draft of [one, two]) {
      expect(draft.text.split("\n\n").sort()).toEqual(["From one", "From two"]);
      expect(draft.verdict).toBe("amber");
      expect(draft.files.map((f) => f.id)).toEqual([1, 2]);
      expect([5, 6].map((id) => draft.answer(id))).toEqual([
        { mark: "pass", note: "Fine" },
        { mark: "fail", note: "" },
      ]);
    }
  });

  it("don't bring back a posted comment, or lose what was added to it", () => {
    const [one, two] = [tab().comment(9), tab().comment(9)];
    one.text = "Posted";
    two.follow();
    const content = one.snapshot;
    two.text = "Posted, and more";
    one.posted(content);
    expect(one.text).toBe("Posted, and more");
    expect(one.started).toBe(true);
  });
});

it("works without storage, and says that nothing is kept", () => {
  const full = { length: 0, key: () => null, getItem: () => null, removeItem() {}, setItem: () => { throw new Error("Full"); } };
  for (const storage of [null, full as unknown as Storage]) {
    const store = new DraftStore(storage);
    const draft = store.comment(9);
    expect(draft.kept).toBe(true); // Nothing to lose yet
    draft.text = "Only here";
    draft.addFile(file(1));
    expect(draft).toMatchObject({ text: "Only here", kept: false });
    expect(store.comment(9)).toBe(draft); // Another page of the board, and back
  }
});

describe("missing files", () => {
  const reply = vi.fn();
  beforeEach(() => vi.stubGlobal("fetch", reply.mockReset()));

  it("drops and names files that are gone, and keeps the text", async () => {
    const draft = tab().comment(9);
    draft.text = "See this";
    draft.addFile(file(1));
    draft.addFile(file(2));
    reply.mockImplementation(async (url: string) => new Response(null, { status: url.endsWith("/1") ? 404 : 200 }));
    expect(await draft.checkFiles()).toBe(true);
    expect(draft).toMatchObject({ text: "See this", files: [file(2)], lost: ["1.png"] });
    expect(tab().comment(9).files).toEqual([file(2)]);
  });

  it("keeps the files when the board can't be reached", async () => {
    const draft = tab().comment(9);
    draft.addFile(file(1));
    reply.mockRejectedValue(new TypeError("Failed"));
    expect(await draft.checkFiles(true)).toBe(false);
    expect(draft.files).toEqual([file(1)]);
  });

  it("also drops files that were posted already, after a refusal", async () => {
    const draft = tab().comment(9);
    draft.addFile(file(1));
    reply.mockImplementation(async (url: string) =>
      url === "/api/issues/9" ? Response.json({ attachments: [file(1)] }) : new Response(null),
    );
    expect(await draft.checkFiles()).toBe(false);
    expect(await draft.checkFiles(true)).toBe(true);
    expect(draft.files).toEqual([]);
  });
});
