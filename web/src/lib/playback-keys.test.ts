import { afterEach, describe, expect, it } from "vitest";
import { keyAction } from "./playback-keys";

afterEach(() => void (document.body.innerHTML = ""));

/** The action for a key pressed in the element with the id "x", or on the page itself. */
function press(key: string, html = "", init: KeyboardEventInit = {}) {
  document.body.innerHTML = html;
  let action: ReturnType<typeof keyAction> = null;
  const listen = (e: KeyboardEvent) => (action = keyAction(e));
  document.addEventListener("keydown", listen);
  const target = document.getElementById("x") ?? document.body;
  target.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init }));
  document.removeEventListener("keydown", listen);
  return action;
}

const toggle = { type: "toggle" };
const timestamp = { type: "timestamp" };

describe("keyAction", () => {
  it("knows the keys", () => {
    expect(press(" ")).toEqual(toggle);
    expect(press("1")).toEqual({ type: "choose", index: 0 });
    expect(press("9")).toEqual({ type: "choose", index: 8 });
    expect(press("t")).toEqual(timestamp);
    expect(press("T")).toEqual(timestamp); // Caps Lock
    for (const key of ["0", "a", "Enter", "ArrowLeft"]) expect(press(key)).toBeNull();
  });

  it("finds T with a Korean keyboard switched on", () => {
    expect(press("ㅅ", "", { code: "KeyT" })).toEqual(timestamp);
    expect(press("Process", "", { code: "KeyT" })).toEqual(timestamp);
    expect(press("y", "", { code: "KeyT" })).toBeNull(); // Dvorak
  });

  it.each([
    `<textarea id="x"></textarea>`,
    `<input id="x">`,
    `<input id="x" type="search">`,
    `<select id="x"></select>`,
    `<div contenteditable="true"><b id="x"></b></div>`,
    `<div id="x" role="textbox"></div>`,
  ])("leaves typing alone in %s", (html) => {
    for (const key of [" ", "1", "t"]) expect(press(key, html)).toBeNull();
  });

  it.each([
    `<button id="x"></button>`,
    `<button><svg id="x"></svg></button>`,
    `<details><summary id="x"></summary></details>`,
    `<input id="x" type="checkbox">`,
    `<audio id="x" controls></audio>`,
  ])("leaves Space to %s", (html) => {
    expect(press(" ", html)).toBeNull();
    expect(press("2", html)).toEqual({ type: "choose", index: 1 });
    expect(press("t", html)).toEqual(timestamp);
  });

  it("works on the seek bar and on links", () => {
    expect(press(" ", `<input id="x" type="range">`)).toEqual(toggle);
    expect(press(" ", `<a id="x" href="#a">a</a>`)).toEqual(toggle);
  });

  it("ignores keys with a modifier", () => {
    for (const mod of ["ctrlKey", "altKey", "metaKey", "shiftKey"]) {
      for (const key of [" ", "1", "t"]) expect(press(key, "", { [mod]: true })).toBeNull();
    }
  });

  it("ignores keys while a dialog is open", () => {
    expect(press("1", `<dialog open><p id="x"></p></dialog>`)).toBeNull();
    expect(press("1", `<dialog open></dialog>`)).toBeNull();
    expect(press("1", `<dialog></dialog>`)).not.toBeNull();
  });
});
