import { describe, expect, it } from "vitest";
import { canDecode, compareGroups, formatSize, groupAttachments } from "./playback-groups";
import type { Attachment, MediaType } from "./types";

const file = (id: number, media_type: MediaType, set = "", version = ""): Attachment => ({
  id,
  comment_id: 1,
  set,
  version,
  filename: `${id}.x`,
  ext: ".x",
  mime_type: "",
  size_bytes: 1,
  media_type,
  url: `/api/media/${id}`,
  created_at: "",
});
const ids = (groups: { attachments: Attachment[] }[]) => groups.map((g) => g.attachments.map((a) => a.id));

describe("groupAttachments", () => {
  it("keeps the order given, also when sets are mixed up", () => {
    const groups = groupAttachments([
      file(1, "audio", "b", "x"),
      file(2, "image"),
      file(3, "audio", "a", "x"),
      file(4, "audio", "b", "y"),
      file(5, "other"),
    ]);
    expect(groups.map((g) => g.set)).toEqual(["b", "", "a", ""]);
    expect(ids(groups)).toEqual([[1, 4], [2], [3], [5]]);
    expect(new Set(groups.map((g) => g.key)).size).toBe(4);
  });

  it("treats names literally", () => {
    const groups = groupAttachments([file(7, "audio", "7", "x"), file(8, "audio", "__proto__", "x"), file(9, "audio")]);
    expect(groups.map((g) => g.set)).toEqual(["7", "__proto__", ""]);
  });
});

describe("compareGroups", () => {
  it("compares each type by itself, and leaves the rest single", () => {
    const groups = compareGroups([
      file(1, "audio"),
      file(2, "image"),
      file(3, "audio"),
      file(4, "other"),
      file(5, "video"),
      file(6, "other"),
    ]);
    expect(groups.map((g) => g.kind)).toEqual(["audio", "single", "single", "single", "single"]);
    expect(ids(groups)).toEqual([[1, 3], [2], [4], [6], [5]]);
  });

  it("shows a set with one version as a single file", () => {
    expect(compareGroups([file(1, "audio", "a", "x")])).toMatchObject([{ kind: "single" }]);
  });
});

it("streams only what is too long to decode", () => {
  const wav = { ext: ".wav", size_bytes: 100_000_000 };
  expect(canDecode([wav, wav, wav])).toBe(true);
  expect(canDecode([wav, wav, wav, wav, wav])).toBe(false);
  const mp3 = { ext: ".mp3", size_bytes: 40_000_000 }; // About 40 minutes
  expect(canDecode([mp3])).toBe(false);
  expect(canDecode([{ ...mp3, size_bytes: 1_000_000 }])).toBe(true);
});

it.each([
  [0, "0 B"],
  [999, "999 B"],
  [220_544, "221 kB"],
  [999_600, "1.0 MB"],
  [9_600_044, "9.6 MB"],
])("writes %s bytes as %s", (bytes, text) => expect(formatSize(bytes)).toBe(text));
