import { describe, expect, it } from "vitest";
import { ASSIGNEE_TEXT, badgeColours, labelStyle } from "./labels";

/** Written apart from labels.ts, from the definition in WCAG 2. */
function contrast(a: string, b: string): number {
  const luminance = (colour: string) => {
    expect(colour).toMatch(/^#[0-9a-f]{6}$/);
    const value = parseInt(colour.slice(1), 16);
    const linear = [value >> 16, (value >> 8) & 255, value & 255]
      .map((c) => c / 255)
      .map((c) => (c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)));
    return linear[0] * 0.2126 + linear[1] * 0.7152 + linear[2] * 0.0722;
  };
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

const DEFAULTS = {
  accessibility: "#f143ab",
  bug: "#d73a4a",
  documentation: "#0075ca",
  duplicate: "#cfd3d7",
  enhancement: "#a2eeef",
  "good first issue": "#7057ff",
  "help wanted": "#008672",
  invalid: "#e4e669",
  question: "#d876e3",
  wontfix: "#ffffff",
};

function expectReadable(colour: string) {
  const { light, dark } = badgeColours(colour);
  expect(contrast(light.text, light.background), `${colour} in light`).toBeGreaterThanOrEqual(4.5);
  expect(contrast(dark.text, dark.background), `${colour} in dark`).toBeGreaterThanOrEqual(4.5);
  // The badge can be told from the page.
  expect(contrast(light.border, "#ffffff"), `border of ${colour} in light`).toBeGreaterThanOrEqual(1.4);
  expect(contrast(dark.border, "#0d1117"), `border of ${colour} in dark`).toBeGreaterThanOrEqual(1.4);
}

describe("badgeColours", () => {
  it.each(Object.entries(DEFAULTS))("makes %s readable", (_name, colour) => {
    expectReadable(colour);
    expect(badgeColours(colour).light.background).toBe(colour);
  });

  it("makes any colour readable", () => {
    const steps = ["00", "11", "33", "55", "77", "88", "99", "bb", "dd", "ff"];
    for (const r of steps) for (const g of steps) for (const b of steps) expectReadable(`#${r}${g}${b}`);
  });

  it("copes with a colour that isn't one", () => {
    for (const bad of ["", "red", "#fff", "#12345g", "#d73a4a80", "#ffffff;color:red"]) {
      expect(badgeColours(bad), bad).toEqual(badgeColours("#ededed"));
    }
    expect(badgeColours("#D73A4A")).toEqual(badgeColours("#d73a4a"));
  });
});

it("gives a style that follows the page's mode", () => {
  const { light, dark } = badgeColours("#d73a4a");
  const element = document.createElement("span");
  element.setAttribute("style", labelStyle("#d73a4a"));
  const value = (name: string) => element.style.getPropertyValue(name).trim();
  expect(value("--label-colour")).toBe("#d73a4a");
  expect(value("--label-bg")).toBe(`light-dark(${light.background}, ${dark.background})`);
  expect(value("--label-border")).toBe(`light-dark(${light.border}, ${dark.border})`);
  expect(value("--label-text")).toBe(`light-dark(${light.text}, ${dark.text})`);
});

it("names assignees as the user sees them", () => {
  expect(ASSIGNEE_TEXT).toEqual({ human: "User", agent: "GPT", "": "Unassigned" });
});
