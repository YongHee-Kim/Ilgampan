import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderMarkdown, sanitize } from "./markdown";

const TAGS = new Set(
  "h1 h2 h3 h4 h5 h6 p br hr blockquote pre code ul ol li table thead tbody tr th td strong em del a img span div".split(" "),
);
const ATTRS: Record<string, string[]> = {
  a: ["href", "title", "rel", "target"],
  img: ["src", "alt", "title"],
  ol: ["start"],
  th: ["align"],
  td: ["align"],
  li: ["class"],
  div: ["class"],
  span: ["role", "aria-label"],
};

/** Independent of the settings in markdown.ts: lists all that may be on the page. */
function expectSafe(fragment: DocumentFragment) {
  for (const element of fragment.querySelectorAll("*")) {
    expect(element.namespaceURI).toBe("http://www.w3.org/1999/xhtml");
    expect(TAGS).toContain(element.localName);
    for (const { name, value } of element.attributes) {
      expect(ATTRS[element.localName] ?? [], `${name} on ${element.localName}`).toContain(name);
      if (name === "class") expect(value).toMatch(/^md-(task|table)$/);
      if (name === "href") expect(value).toMatch(/^(https?:\/\/|mailto:|#\/issues)/i);
      if (name === "src") expect(value).toMatch(/^\/api\/media\/\d+$/);
    }
  }
}

const JS_URLS = [
  "javascript:window.__unsafe=1",
  "JaVaScRiPt:window.__unsafe=1",
  " javascript:window.__unsafe=1",
  "java\tscript:window.__unsafe=1",
  "java\nscript:window.__unsafe=1",
  "\u0001javascript:window.__unsafe=1",
  "javascript&colon;window.__unsafe=1",
  "javascript&#58;window.__unsafe=1",
  "javascript&#x3a;window.__unsafe=1",
  "&#106;avascript:window.__unsafe=1",
  "&#x6A&#x61&#x76&#x61&#x73&#x63&#x72&#x69&#x70&#x74&#x3A;window.__unsafe=1",
  "java&Tab;script:window.__unsafe=1",
  "java&NewLine;script:window.__unsafe=1",
  "javascript%3Awindow.__unsafe=1",
  "javascript://example.com/%0Awindow.__unsafe=1",
  "vbscript:msgbox(1)",
  "data:text/html,<script>window.__unsafe=1</script>",
  "data:text/html;base64,PHNjcmlwdD53aW5kb3cuX191bnNhZmU9MTwvc2NyaXB0Pg==",
  "blob:http://localhost/x",
  "file:///C:/Windows/win.ini",
  "ms-settings:privacy",
  "search-ms:query=x",
  "//example.com/x",
  "\\\\example.com\\share",
  "/api/projects/1",
  "#top",
  "?x=1",
  "http:/api/projects",
  "https:\\\\example.com",
];

const HTML = [
  "<script>window.__unsafe=1</script>",
  "<SCRIPT SRC=//example.com/x.js></SCRIPT>",
  "<script >window.__unsafe=1</script\n>",
  "<scr<script>ipt>window.__unsafe=1</scr</script>ipt>",
  "<<script>window.__unsafe=1//<</script>",
  '<img src=x onerror="window.__unsafe=1">',
  "<img src=x onerror=window.__unsafe=1//",
  "<img/src=x/onerror=window.__unsafe=1>",
  "<img src='x'\nonerror\n=\nwindow.__unsafe=1>",
  '<img src="/api/media/1" onload="window.__unsafe=1">',
  '<img src="/api/media/1" srcset="https://example.com/a.png 2x">',
  '<img """><script>window.__unsafe=1</script>">',
  '<picture><source srcset="https://example.com/a.png"><img src="/api/media/1"></picture>',
  '<video poster="https://example.com/a.png" src="https://example.com/a.mp4" autoplay></video>',
  "<audio src=x onerror=window.__unsafe=1></audio>",
  '<body onload="window.__unsafe=1" background="https://example.com/a.png">',
  '<table background="https://example.com/a.png"><tr><td style="background:url(https://example.com/a.png)">x</table>',
  '<input type="image" src="https://example.com/a.png">',
  '<input autofocus onfocus="window.__unsafe=1">',
  "<details open ontoggle=window.__unsafe=1>x</details>",
  '<iframe src="javascript:window.__unsafe=1"></iframe>',
  '<iframe srcdoc="<script>parent.__unsafe=1</script>"></iframe>',
  '<object data="javascript:window.__unsafe=1"></object><embed src="https://example.com/x">',
  '<base href="https://example.com/">',
  '<meta http-equiv="refresh" content="0;url=https://example.com">',
  '<link rel="stylesheet" href="https://example.com/x.css">',
  "<style>@import 'https://example.com/x.css'; * { display: none }</style>",
  '<p style="position:fixed;inset:0" class="fixed inset-0">x</p>',
  '<form action="https://example.com"><input name="password"><button formaction="javascript:window.__unsafe=1">OK</button></form>',
  "<svg onload=window.__unsafe=1>",
  "<svg><script>window.__unsafe=1</script></svg>",
  '<svg><a xlink:href="javascript:window.__unsafe=1"><text y="20">x</text></a></svg>',
  '<svg><animate onbegin="window.__unsafe=1" attributeName="x"></svg>',
  '<svg><a><set attributeName="href" to="javascript:window.__unsafe=1"/><text>x</text></a></svg>',
  '<svg><use href="data:image/svg+xml,<svg id=x onload=window.__unsafe=1>#x"/></svg>',
  "<svg><foreignObject><img src=x onerror=window.__unsafe=1></foreignObject></svg>",
  '<svg><style><img src="</style><img src=x onerror=window.__unsafe=1>"></svg>',
  "<svg></p><style><a id=\"</style><img src=1 onerror=window.__unsafe=1>\">",
  '<math><maction actiontype="statusline" xlink:href="javascript:window.__unsafe=1">x</maction></math>',
  '<math><mi xlink:href="data:x,<script>window.__unsafe=1</script>">x</mi></math>',
  "<math><mtext><table><mglyph><style><!--</style><img title=\"--&gt;&lt;img src=1 onerror=window.__unsafe=1&gt;\">",
  '<form><math><mtext></form><form><mglyph><style></math><img src onerror=window.__unsafe=1>',
  "<math><annotation-xml encoding=\"text/html\"><img src=x onerror=window.__unsafe=1></annotation-xml></math>",
  "<noscript><p title=\"</noscript><img src=x onerror=window.__unsafe=1>\">",
  "<template><img src=x onerror=window.__unsafe=1></template>",
  '<template shadowrootmode="open"><script>window.__unsafe=1</script></template>',
  "<select><template><style><!--</style><a rel=\"--></style></template></select><img src=x onerror=window.__unsafe=1>\">",
  "<textarea></textarea><img src=x onerror=window.__unsafe=1>",
  "<xmp><p title=\"</xmp><img src=x onerror=window.__unsafe=1>\">",
  "<!--><img src=x onerror=window.__unsafe=1>-->",
  "<!-- --!><img src=x onerror=window.__unsafe=1> -->",
  "<![CDATA[<img src=x onerror=window.__unsafe=1>]]>",
  "<?xml version='1.0'?><?x <img src=x onerror=window.__unsafe=1>?>",
  "<x-element onclick=window.__unsafe=1 is=x>x</x-element>",
  '<p id="app" name="toasts">x</p><a id="playback" name="location" href="https://example.com">x</a>',
  '<img name="getElementById" src="/api/media/1"><form id="body"><input name="attributes"><input name="childNodes"></form>',
  '<p role="alert" aria-label="Approved" data-x="1" tabindex="0" contenteditable accesskey="x">x</p>',
  '<a href="https://example.com" target="_self" ping="https://example.com/p" download rel="opener" onclick="window.__unsafe=1">x</a>',
  `${"<div>".repeat(600)}<img src=x onerror=window.__unsafe=1>`,
  ...JS_URLS.map((url) => `<a href="${url.replaceAll('"', "&quot;")}">x</a>`),
  ...JS_URLS.map((url) => `<img src="${url.replaceAll('"', "&quot;")}">`),
];

/** Puts it on the page, as MarkdownView does, and starts its events. End with nothingRan(). */
function run(fragment: DocumentFragment) {
  const box = document.createElement("div");
  document.body.append(box);
  box.append(fragment);
  for (const element of box.querySelectorAll("*")) {
    for (const type of ["error", "load", "click", "focus", "toggle"]) element.dispatchEvent(new Event(type));
  }
}
async function nothingRan() {
  await new Promise((resolve) => setTimeout(resolve));
  expect((window as unknown as Record<string, unknown>).__unsafe).toBeUndefined();
}

/** In a project, so that #42 becomes a link. */
const IN_PROJECT = { projectSlug: "demo" };
const html = (text: string) => {
  const box = document.createElement("div");
  box.append(renderMarkdown(text, IN_PROJECT));
  return box.innerHTML;
};

afterEach(() => {
  document.body.replaceChildren();
  delete (window as unknown as Record<string, unknown>).__unsafe;
});

describe("hostile text", () => {
  const places: [string, (x: string) => string][] = [
    ["alone", (x) => x],
    ["in a line", (x) => `before ${x} after`],
    ["in bold", (x) => `**${x}**`],
    ["in a heading", (x) => `# ${x}`],
    ["in a list and quote", (x) => `> - ${x}`],
    ["in a table", (x) => `| a |\n| - |\n| ${x} |`],
    ["in inline code", (x) => `\`${x}\``],
    ["in a code block", (x) => `\`\`\`html\n${x}\n\`\`\``],
    ["as a code language", (x) => `\`\`\`${x}\ncode\n\`\`\``],
    ["in a link text", (x) => `[${x}](https://example.com)`],
    ["in a link title", (x) => `[x](https://example.com '${x}')`],
    ["in an image text", (x) => `![${x}](/api/media/1)`],
    ["in a link address", (x) => `[x](<${x}>)`],
    ["after an open tag", (x) => `<pre><code><a href="x">\n\n${x}`],
  ];
  it.each(places)("is harmless %s", async (_name, place) => {
    for (const payload of HTML) {
      const fragment = renderMarkdown(place(payload), IN_PROJECT);
      expectSafe(fragment);
      run(fragment);
    }
    await nothingRan();
  });

  it.each(HTML.map((x) => [x.slice(0, 100), x]))("is harmless without the first layer: %s", async (_name, payload) => {
    const fragment = sanitize(payload);
    expectSafe(fragment);
    run(fragment);
    await nothingRan();
  });

  it.each(JS_URLS)("refuses the address %j", async (url) => {
    for (const text of [`[x](${url})`, `[x](<${url}>)`, `![x](${url})`, `<${url}>`, `[x][r]\n\n[r]: ${url}`, `[x][r]\n\n[r]: <${url}>`]) {
      const fragment = renderMarkdown(text, IN_PROJECT);
      expectSafe(fragment);
      expect(fragment.querySelector("img")).toBeNull();
      for (const link of fragment.querySelectorAll("a")) expect(link.protocol).toMatch(/^https?:$/);
      run(fragment);
    }
    await nothingRan();
  });

  it("shows HTML as it was written", () => {
    const text = `<script>alert(1)</script> <img src="x" onerror="y"> <!-- hidden --> <b>`;
    expect(renderMarkdown(text).textContent?.trim()).toBe(text);
  });

  it("shows a refused link as it was written", () => {
    expect(renderMarkdown("[bad](javascript:x)").textContent?.trim()).toBe("[bad](javascript:x)");
    expect(renderMarkdown(`![big](data:image/png;base64,${"A".repeat(5000)})`).textContent!.length).toBeLessThan(400);
  });

  it("sets no names on the page's globals", () => {
    document.body.append(sanitize('<p id="clobber1">x</p><a name="clobber2">x</a><img name="clobber3" src="/api/media/1">'));
    for (const name of ["clobber1", "clobber2", "clobber3"]) expect(name in window).toBe(false);
  });

  it("shows hidden control and direction characters, also in code", () => {
    expect(renderMarkdown("`a\u202eb` &#x202E; \u001b[31m").textContent).toBe("a\ufffdb \ufffd \ufffd[31m\n");
  });

  it("still shows text that is nested too deeply to parse", () => {
    const text = `${">".repeat(20_000)} deep`;
    const fragment = renderMarkdown(text);
    expectSafe(fragment);
    expect(fragment.textContent).toContain("deep");
  });
});

describe("images", () => {
  it("never creates an outside image, not even for a moment", () => {
    const loaded: string[] = [];
    const spy = vi.spyOn(HTMLImageElement.prototype, "src", "set").mockImplementation((v) => void loaded.push(v));
    for (const src of ["https://example.com/a.png", "//example.com/a.png", "http://127.0.0.1:9/a.png", "/api/media/1?x", "/api/media/../projects", "/api/media/1/../../x", "/api/media/0", "data:image/svg+xml,x"]) {
      for (const fragment of [renderMarkdown(`![shot](${src})`), sanitize(`<img src="${src}">`)]) {
        expect(fragment.querySelector("img"), src).toBeNull();
      }
    }
    expect(loaded).toEqual([]);
    spy.mockRestore();
  });

  it("sanitises in a document without a window, where nothing loads", () => {
    expect(sanitize('<img src="/api/media/1">').querySelector("img")!.ownerDocument.defaultView).toBeNull();
  });

  it("links to an outside image", () => {
    expect(html("![shot](https://example.com/a.png)")).toBe(
      '<p><a href="https://example.com/a.png" rel="noopener noreferrer" target="_blank">shot</a></p>\n',
    );
    expect(html("![](https://example.com/a.png)")).toContain(">https://example.com/a.png</a>");
    expect(html("[![shot](https://example.com/a.png)](https://example.com)")).toContain(">shot</a>");
  });

  it("shows the board's own images", () => {
    expect(html("![shot](/api/media/12)")).toBe('<p><img src="/api/media/12" alt="shot"></p>\n');
  });
});

describe("links", () => {
  it("opens outside links in a new tab", () => {
    for (const text of ["[x](https://example.com/?a=1&b=2)", "https://example.com/?a=1&b=2", "<https://example.com/?a=1&b=2>"]) {
      const link = renderMarkdown(text).querySelector("a")!;
      expect([link.getAttribute("href"), link.target, link.rel]).toEqual(["https://example.com/?a=1&b=2", "_blank", "noopener noreferrer"]);
    }
  });

  it("keeps mail and board links in this tab", () => {
    expect(html("[x](mailto:a@example.com)")).toContain('<a href="mailto:a@example.com" rel="noopener noreferrer">');
    expect(html("[x](#/issues/demo/3)")).toContain('<a href="#/issues/demo/3">x</a>');
    expect(html("[x](#/issues?status=open)")).toContain('<a href="#/issues?status=open">');
  });

  it.each(["#42", "see #42.", "(#42)", "**#42**", "#42, then", "after #42's fix", "- #42", "#42-#43", "#42: done"])("links the issue in %j", (text) => {
    expect(renderMarkdown(text, IN_PROJECT).querySelector("a")?.getAttribute("href")).toBe("#/issues/demo/42");
  });

  it("links to the project that is given, and leaves #42 as text without one", () => {
    expect(renderMarkdown("see #42", { projectSlug: "other-1" }).querySelector("a")?.getAttribute("href")).toBe("#/issues/other-1/42");
    for (const options of [undefined, {}, { projectSlug: undefined }, { projectSlug: "" }]) {
      const fragment = renderMarkdown("see #42 and **#7**", options);
      expect(fragment.querySelector("a")).toBeNull();
      expect(fragment.textContent).toBe("see #42 and #7\n");
    }
  });

  it.each(["C#4", "a#42", "#0", "#042", "#fff", "#4a2", "#112233", "#42.5", "#42px", "##42", "&#42;", "`#42`", "```\n#42\n```", "x/y#42"])(
    "does not link %j",
    (text) => expect(renderMarkdown(text, IN_PROJECT).querySelector("a")).toBeNull(),
  );

  it("does not put a link in a link", () => {
    expect(renderMarkdown("[see #42](https://example.com)", IN_PROJECT).querySelectorAll("a")).toHaveLength(1);
  });
});

// The server finds mentions with a parser of its own, so both are tested with the same examples.
describe("mentions of issues, as the server finds them", () => {
  const file = resolve(import.meta.dirname, "../../../internal/board/testdata/mentions.json");
  const examples = JSON.parse(readFileSync(file, "utf8")) as { about: string; text: string; mentions: number[] }[];

  it("has examples", () => expect(examples.length).toBeGreaterThan(50));

  it.each(examples)("$about: $text", ({ text, mentions }) => {
    // A link that was written out, such as [a #2](#/issues/2), isn't a mention.
    const found = [...renderMarkdown(text, IN_PROJECT).querySelectorAll("a")]
      .filter((a) => /^#\d+$/.test(a.textContent) && a.getAttribute("href") === `#/issues/demo/${a.textContent.slice(1)}`)
      .map((a) => Number(a.textContent.slice(1)));
    expect([...new Set(found)]).toEqual(mentions);
  });
});

describe("ordinary Markdown", () => {
  it.each([
    ["## Title", "<h2>Title</h2>\n"],
    ["a **b** *c* ~~d~~ `e`", "<p>a <strong>b</strong> <em>c</em> <del>d</del> <code>e</code></p>\n"],
    ["one\ntwo", "<p>one<br>two</p>\n"],
    ["one<br>two", "<p>one<br>two</p>\n"],
    ["> quote", "<blockquote>\n<p>quote</p>\n</blockquote>\n"],
    ["- a\n  - b", "<ul>\n<li>a<ul>\n<li>b</li>\n</ul>\n</li>\n</ul>\n"],
    ["3. a\n4. b", '<ol start="3">\n<li>a</li>\n<li>b</li>\n</ol>\n'],
    ["---", "<hr>\n"],
    ["a < b && c > d &amp; &copy;", "<p>a &lt; b &amp;&amp; c &gt; d &amp; ©</p>\n"],
    ["한국어 **굵게** 🙂", "<p>한국어 <strong>굵게</strong> 🙂</p>\n"],
    ["", ""],
  ])("renders %j", (text, expected) => expect(html(text)).toBe(expected));

  it("renders a table with alignment, in a box that scrolls", () => {
    const table = renderMarkdown("| Pass | Time |\n| :--- | ---: |\n| Fog | 0.4 ms |").querySelector(".md-table > table")!;
    expect([...table.querySelectorAll("th, td")].map((c) => [c.textContent, c.getAttribute("align")])).toEqual([
      ["Pass", "left"],
      ["Time", "right"],
      ["Fog", "left"],
      ["0.4 ms", "right"],
    ]);
  });

  it("shows task lists as symbols, without form fields", () => {
    const fragment = renderMarkdown("- [x] done\n- [ ] to do");
    expect([...fragment.querySelectorAll("li.md-task > span")].map((s) => s.getAttribute("aria-label"))).toEqual(["Done", "Not done"]);
    expect(fragment.querySelector("input")).toBeNull();
  });

  it("keeps code exactly", () => {
    const code = 'if (a < b && c) { x = "&lt;"; }\n\n\t<b>';
    expect(renderMarkdown(`\`\`\`js\n${code}\n\`\`\``).querySelector("pre code")!.textContent).toBe(`${code}\n`);
  });
});
