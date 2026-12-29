import { afterEach, describe, expect, it, vi } from "vitest";
import { playback, type PlaybackSource } from "./playback.svelte";
import { formatClock, formatTimestamp } from "./timestamps";
import { dismissToast, toasts } from "./toast.svelte";

const source = (ids: number[], seconds = 0) =>
  ({
    attachmentIds: ids,
    position: () => ({ attachmentId: ids[0], seconds }),
    playFrom: vi.fn(),
    pause: vi.fn(),
  }) satisfies PlaybackSource;

describe("playback", () => {
  it("pauses the others and inserts the position into the field used last", () => {
    const a = source([1, 2], 12.4);
    const b = source([3]);
    const removeA = playback.register(a);
    const removeB = playback.register(b);
    const first = vi.fn();
    const second = vi.fn();
    const f1 = playback.registerField(first);
    const f2 = playback.registerField(second);

    expect(playback.insertTimestamp()).toBe(false); // Nothing has played yet
    playback.started(a);
    expect(b.pause).toHaveBeenCalled();
    expect(a.pause).not.toHaveBeenCalled();
    f1.use();
    expect(playback.insertTimestamp()).toBe(true);
    expect(first).toHaveBeenCalledWith("[1@0:12.4]");
    expect(second).not.toHaveBeenCalled();

    expect(playback.playFrom({ attachmentId: 3, start: 1, end: null })).toBe(true);
    expect(playback.playFrom({ attachmentId: 99, start: 1, end: null })).toBe(false);
    f1.remove();
    f2.remove();
    removeA();
    removeB();
    expect(playback.active).toBeNull();
  });
});

describe("the active player", () => {
  const player = (ids: number[], playing = false) => ({
    ...source(ids, 1),
    playing,
    toggle: vi.fn(),
    choose: vi.fn(),
    element: null as HTMLElement | null,
  });
  const removers: (() => void)[] = [];
  const add = <T extends PlaybackSource>(s: T) => {
    removers.push(playback.register(s));
    return s;
  };
  const press = (key: string, init: KeyboardEventInit = {}) => {
    const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
    document.body.dispatchEvent(event);
    return event.defaultPrevented;
  };
  afterEach(() => {
    for (const remove of removers.splice(0)) remove();
    for (const t of toasts.items) dismissToast(t.id);
  });

  it("gets the keys", () => {
    const [a, b] = [add(player([1])), add(player([2]))];
    expect(press(" ")).toBe(false); // Nothing has played, so Space scrolls the page
    playback.started(b);
    expect(press(" ")).toBe(true);
    press("3");
    expect(b.toggle).toHaveBeenCalledTimes(1);
    expect(b.choose).toHaveBeenCalledWith(2);
    expect(a.toggle).not.toHaveBeenCalled();

    // Holding the key down still doesn't scroll, but it counts only once.
    expect(press(" ", { repeat: true })).toBe(true);
    expect(b.toggle).toHaveBeenCalledTimes(1);

    removers.splice(0).forEach((remove) => remove());
    expect(press(" ")).toBe(false);
  });

  it("inserts a timestamp with T, or says that there is nowhere to put it", () => {
    playback.started(add(player([7])));
    press("t");
    expect(toasts.items.map((t) => t.text)).toEqual(["There is no comment box to add the timestamp to."]);
    const insert = vi.fn();
    const field = playback.registerField(insert);
    press("t");
    expect(insert).toHaveBeenCalledWith("[7@0:01]");
    expect(toasts.items).toHaveLength(1);
    field.remove();
  });

  it("changes when a paused one is moved, but not while another plays", () => {
    const [a, b] = [add(player([1], true)), add(player([2]))];
    playback.used(b);
    expect(playback.active).toBe(b);
    playback.started(a);
    playback.used(b);
    expect(playback.active).toBe(a);
  });

  it("stays in use when the same set is shown twice, and opens what hides it", () => {
    const [a, b] = [add(player([1])), add(player([1]))];
    const details = document.createElement("details");
    b.element = details.appendChild(document.createElement("div"));
    b.element.scrollIntoView = vi.fn();
    playback.started(b);
    playback.playFrom({ attachmentId: 1, start: 0, end: null });
    expect(b.playFrom).toHaveBeenCalled();
    expect(a.playFrom).not.toHaveBeenCalled();
    expect(details.open).toBe(true);
    expect(b.element.scrollIntoView).toHaveBeenCalled();
  });
});

describe("timestamps", () => {
  it.each([
    [0, "0:00"],
    [5.2, "0:05.2"],
    [59.999, "1:00"],
    [72.05, "1:12.05"],
    [3725, "62:05"],
    [-1, "0:00"],
  ])("writes %s seconds as %s", (seconds, text) => expect(formatClock(seconds)).toBe(text));

  it("names the attachment", () => expect(formatTimestamp(108, 5.2)).toBe("[108@0:05.2]"));
});
