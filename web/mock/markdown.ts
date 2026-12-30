// What the board reads from Markdown, as in internal/board/markdown.go. The mock runs without a DOM, so it can't
// use src/lib/markdown.ts; the settings, patterns and rules below repeat those there. Both are tested with
// internal/board/testdata/mentions.json.
import { Marked } from "marked";

const LINK = /^(?:https?:\/\/[^/\\]|mailto:|#\/issues(?:[/?]|$))/i;
const PICTURE = /^(?:\/api\/media\/[1-9]\d*$|https?:\/\/[^/\\])/i;
const ISSUE_REF = /(?<=^|[\s([{,;:"'/–—-])#([1-9]\d{0,4})(?![\w#]|[.,-]\d|-\w)/g;
const MAX_EXCERPT = 160;

const marked = new Marked({
  gfm: true,
  breaks: true,
  tokenizer: {
    html: () => undefined,
    tag: (src) => (/^<br\s*\/?>/i.test(src) ? false : undefined),
  },
  renderer: {
    link: ({ href, raw }) => (LINK.test(href) ? false : escape(raw)),
    image: ({ href, raw }) => (PICTURE.test(href) ? false : escape(raw)),
  },
});

const escape = (text: string) => text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

/** Only the names that matter to the rules here, or that people really type. */
const ENTITIES: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'", nbsp: "\u00a0", num: "#" };

function decode(html: string): string {
  return html.replace(/&(?:#(\d{1,7})|#x([\da-f]{1,6})|(\w+));/gi, (whole, decimal, hexadecimal, name) => {
    if (name) return ENTITIES[name] ?? whole;
    const code = decimal ? Number(decimal) : parseInt(hexadecimal, 16);
    return code > 0 && code <= 0x10ffff ? String.fromCodePoint(code) : "\ufffd";
  });
}

type Piece = { kind: "text" | "link" | "code" | "break"; text: string };

/** The runs of text between the tags, as in the page's text nodes. Pictures are left out. */
function pieces(text: string): Piece[] {
  let html: string;
  try {
    html = marked.parse(text, { async: false });
  } catch {
    return [{ kind: "code", text }]; // Nested too deeply, so the page shows it as it is.
  }
  const list: Piece[] = [];
  const open: string[] = [];
  // Every tag comes from marked, which escapes the text, so this pattern can't be misled.
  for (const [, close, tag, content] of html.matchAll(/<(\/?)([a-z]\w*)(?:\s[^<>]*)?>|([^<]+)/g)) {
    if (content) {
      const kind = open.some((t) => t === "code" || t === "pre") ? "code" : open.includes("a") ? "link" : "text";
      list.push({ kind, text: decode(content) });
    } else if (!/^(?:a|code|del|em|img|input|strong)$/.test(tag)) {
      list.push({ kind: "break", text: "" });
    }
    if (close) open.splice(open.lastIndexOf(tag), 1);
    else if (tag && !/^(?:br|hr|img|input)$/.test(tag)) open.push(tag);
  }
  return list;
}

/** The numbers that the page shows as links to issues, in order and without duplicates. */
export function mentions(text: string): number[] {
  const found = new Set<number>();
  for (const piece of pieces(text)) {
    if (piece.kind !== "text") continue;
    for (const match of piece.text.matchAll(ISSUE_REF)) found.add(Number(match[1]));
  }
  return [...found];
}

/** The start of a text without its Markdown, on one line. */
export function excerpt(text: string): string {
  const line = pieces(text.slice(0, 20 * MAX_EXCERPT))
    .map((p) => (p.kind === "break" ? " " : p.text))
    .join("")
    // Direction characters could make the rest of the card look different.
    .replace(/[\0-\x08\x0e-\x1f\x7f-\x84\x86-\x9f\u202a-\u202e\u2066-\u2069]/g, "")
    .replace(/\s+/g, " ")
    .trim();
  const characters = [...line];
  if (characters.length <= MAX_EXCERPT) return line;
  return `${characters.slice(0, MAX_EXCERPT - 1).join("").trim()}…`;
}

/**
 * Replaces `upload:1` with the first of the urls, and so on, wherever it is the address of a link or picture.
 * Calls `unknown` for a number without a file, which should throw.
 */
export function replaceUploads(text: string, urls: readonly string[], unknown: (name: string) => never): string {
  const NAME = /upload:\d{1,9}(?!\d)/g;
  // marked doesn't say where an address is. So each candidate gets a name of its own, and those that come back as
  // an address are real ones.
  let count = 0;
  const marker = (index: number) => `upload:n${index}n`;
  const tokens = marked.lexer(text.replace(NAME, () => marker(count++)));
  if (!count) return text;
  const addresses = new Set(Object.values(tokens.links).map((link) => link.href));
  marked.walkTokens(tokens, (token) => {
    // <upload:1> on its own is a link whose text is the address, so it isn't replaced.
    if ((token.type === "link" || token.type === "image") && token.raw !== `<${token.href}>`) addresses.add(token.href);
  });
  let index = 0;
  return text.replace(NAME, (name) => {
    if (!addresses.has(marker(index++))) return name;
    return urls[Number(name.slice("upload:".length)) - 1] ?? unknown(name);
  });
}
