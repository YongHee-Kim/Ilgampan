// How labels and assignees look. A label can have any colour, so what is shown is worked out from it.
import type { Assignee } from "./types";

export const ASSIGNEE_TEXT: Record<Assignee, string> = {
  human: "User",
  agent: "GPT",
  "": "Unassigned",
};

export interface BadgeColours {
  background: string;
  border: string;
  text: string;
}

type Rgb = readonly [number, number, number];

const WHITE: Rgb = [255, 255, 255];
const BLACK: Rgb = [0, 0, 0];
// --color-canvas and --color-ink in app.css.
const LIGHT_CANVAS = WHITE;
const LIGHT_INK: Rgb = [0x1f, 0x23, 0x28];
const DARK_CANVAS: Rgb = [0x0d, 0x11, 0x17];
/** GitHub's grey for a label without a colour of its own. */
const FALLBACK: Rgb = [0xed, 0xed, 0xed];

/** What WCAG AA asks for between text and its background. */
const TEXT_CONTRAST = 4.5;
/** Enough to see where the badge ends, as the page's own lines have. */
const EDGE_CONTRAST = 1.4;

/** The colours of a badge on a light and on a dark page. The text is readable for every `#rrggbb`. */
export function badgeColours(colour: string): { light: BadgeColours; dark: BadgeColours } {
  const base = parse(colour) ?? FALLBACK;
  // On a light page, the badge has the label's own colour. Black is always readable where white isn't.
  const text = [WHITE, LIGHT_INK].find((c) => contrast(c, base) >= TEXT_CONTRAST) ?? BLACK;
  // On a dark page, a full badge would glare, so the text has the colour instead.
  const tint = mix(DARK_CANVAS, base, 0.18);
  return {
    light: {
      background: hex(base),
      border: hex(towards(base, BLACK, LIGHT_CANVAS, EDGE_CONTRAST)),
      text: hex(text),
    },
    dark: {
      background: hex(tint),
      border: hex(towards(mix(DARK_CANVAS, base, 0.45), WHITE, DARK_CANVAS, EDGE_CONTRAST)),
      text: hex(towards(base, WHITE, tint, TEXT_CONTRAST)),
    },
  };
}

const styles = new Map<string, string>();

/**
 * For the `style` of an element: sets `--label-bg`, `--label-border` and `--label-text`, which follow the page's
 * light or dark mode, and `--label-colour`, the label's own colour. {@link labelBadgeClass} uses them.
 */
export function labelStyle(colour: string): string {
  let style = styles.get(colour);
  if (style === undefined) {
    const { light, dark } = badgeColours(colour);
    style = [
      `--label-colour: ${light.background}`,
      `--label-bg: light-dark(${light.background}, ${dark.background})`,
      `--label-border: light-dark(${light.border}, ${dark.border})`,
      `--label-text: light-dark(${light.text}, ${dark.text})`,
    ].join("; ");
    styles.set(colour, style);
  }
  return style;
}

/** Colours a badge that has a {@link labelStyle}. */
export const labelBadgeClass = "border border-(--label-border) bg-(--label-bg) text-(--label-text)";

/** Mixes `from` with `end` in small steps, until it stands out enough from `against`. */
function towards(from: Rgb, end: Rgb, against: Rgb, enough: number): Rgb {
  for (let part = 0; part < 1; part += 0.02) {
    const mixed = mix(from, end, part);
    if (contrast(mixed, against) >= enough) return mixed;
  }
  return end;
}

/** `part` is how much of `b` is in the result. Rounded, so that what is checked is what is shown. */
const mix = (a: Rgb, b: Rgb, part: number): Rgb => {
  const channel = (i: 0 | 1 | 2) => Math.round(a[i] + (b[i] - a[i]) * part);
  return [channel(0), channel(1), channel(2)];
};

/** The contrast ratio of WCAG 2, from 1 to 21. */
function contrast(a: Rgb, b: Rgb): number {
  const [low, high] = [luminance(a), luminance(b)].sort((x, y) => x - y);
  return (high + 0.05) / (low + 0.05);
}

function luminance(colour: Rgb): number {
  const [r, g, b] = colour.map((value) => {
    const part = value / 255;
    return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function parse(colour: string): Rgb | null {
  const match = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(colour);
  return match && [parseInt(match[1], 16), parseInt(match[2], 16), parseInt(match[3], 16)];
}

const hex = (colour: Rgb) => `#${colour.map((value) => value.toString(16).padStart(2, "0")).join("")}`;
