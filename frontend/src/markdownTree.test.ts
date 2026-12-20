import { tests as specExamples } from "commonmark-spec";
import { describe, expect, it } from "vitest";

import { maxColumns, maxNesting, parseMarkdown, type Block } from "./markdownTree";
import { specHtml } from "./test/markdownHtml";

/**
 * The examples of the CommonMark specification this reading does not draw as
 * the specification does, each for a reason it gives. Every other example
 * must come out as the specification writes it, and each of these must not,
 * so the list cannot go stale.
 */
const differences = new Map<string, number[]>([
  // A link reference definition and the links that use one stay text.
  [
    "references",
    [
      23, 192, 193, 194, 195, 196, 198, 200, 202, 203, 204, 205, 206, 207, 208, 210, 214, 215, 216, 217, 218, 317, 527,
      528, 529, 530, 531, 532, 533, 534, 535, 536, 537, 538, 539, 540, 541, 542, 543, 544, 545, 549, 550, 553, 554, 555,
      556, 557, 558, 559, 560, 561, 562, 563, 564, 565, 566, 567, 568, 569, 570, 571, 573, 576, 577, 582, 583, 584, 585,
      586, 587, 588, 589, 591, 592, 593,
    ],
  ],
  // Only the named references of XML and &nbsp; are read; any other name stays as it is written.
  ["named references", [25, 32, 33, 503]],
  // An e-mail address is not a link, because the window opens https only.
  ["e-mail addresses", [604, 605]],
  // A bare https address is a link, as on GitHub, which the specification leaves to an extension.
  ["bare addresses", [608, 611]],
]);

const expectedToDiffer = new Set([...differences.values()].flat());

describe("the reading agrees with the CommonMark specification", () => {
  it.each(specExamples.map((example) => [example.number, example.section, example] as const))(
    "example %i (%s)",
    (number, _section, example) => {
      const markdown = example.markdown.replaceAll("→", "\t");
      // The language a fence names is not kept, so the class it would give is not written.
      const want = example.html.replaceAll("→", "\t").replace(/<code class="language-[^"]*">/g, "<code>");
      const got = specHtml(parseMarkdown(markdown));
      if (expectedToDiffer.has(number)) {
        expect(got, "this example is listed as one that differs, but it agrees now").not.toBe(want);
      } else {
        expect(got).toBe(want);
      }
    },
  );
});

describe("what GitHub adds to CommonMark", () => {
  it("reads a table, with its alignment, and keeps a short row short", () => {
    const blocks = parseMarkdown("| a | b | c |\n| :-- | :-: | --: |\n| 1 | 2 | 3 |\n| only |\n| x | y | z | extra |");
    expect(blocks).toEqual([
      {
        kind: "table",
        align: ["left", "center", "right"],
        head: [[{ kind: "text", text: "a" }], [{ kind: "text", text: "b" }], [{ kind: "text", text: "c" }]],
        rows: [
          [[{ kind: "text", text: "1" }], [{ kind: "text", text: "2" }], [{ kind: "text", text: "3" }]],
          [[{ kind: "text", text: "only" }]],
          [[{ kind: "text", text: "x" }], [{ kind: "text", text: "y" }], [{ kind: "text", text: "z" }]],
        ],
      },
    ]);
  });

  it("keeps the lines above a table a paragraph, and ends the table at a blank line", () => {
    const kinds = parseMarkdown("Before\n| a |\n| - |\n| 1 |\n\nAfter").map((block) => block.kind);
    expect(kinds).toEqual(["paragraph", "table", "paragraph"]);
  });

  it("does not read a table whose head and delimiter row differ, or one too wide", () => {
    expect(parseMarkdown("| a | b |\n| - |")[0]?.kind).toBe("paragraph");
    const wide = maxColumns + 1;
    expect(parseMarkdown("|a".repeat(wide) + "|\n" + "|-".repeat(wide) + "|")[0]?.kind).toBe("paragraph");
    expect(parseMarkdown("|a".repeat(maxColumns) + "|\n" + "|-".repeat(maxColumns) + "|")[0]?.kind).toBe("table");
  });

  it("reads a task list", () => {
    const [list] = parseMarkdown("- [ ] open\n- [x] done\n- [X] done too\n- [] not a task");
    expect(list?.kind === "list" && list.items.map((item) => item.task)).toEqual(["open", "done", "done", null]);
  });

  it("reads struck text", () => {
    expect(parseMarkdown("~~gone~~ ~kept~ ~~~not~~~")).toEqual([
      {
        kind: "paragraph",
        content: [
          { kind: "struck", content: [{ kind: "text", text: "gone" }] },
          { kind: "text", text: " " },
          { kind: "struck", content: [{ kind: "text", text: "kept" }] },
          { kind: "text", text: " ~~~not~~~" },
        ],
      },
    ]);
  });

  it("reads a bare https address as a link, without the punctuation that ends the sentence", () => {
    const [paragraph] = parseMarkdown("See https://example.com/a_(b)?c=d. Or http://example.com or www.example.com.");
    expect(paragraph?.kind === "paragraph" && paragraph.content).toEqual([
      { kind: "text", text: "See " },
      {
        kind: "link",
        address: "https://example.com/a_(b)?c=d",
        title: "",
        source: "https://example.com/a_(b)?c=d",
        content: [{ kind: "text", text: "https://example.com/a_(b)?c=d" }],
      },
      { kind: "text", text: ". Or http://example.com or www.example.com." },
    ]);
  });
});

describe("emphasis around a link", () => {
  it("is paired outside the link, and the link's own text is paired inside it", () => {
    const [paragraph] = parseMarkdown("*a [b](c) d* [*e*](f)");
    expect(paragraph?.kind === "paragraph" && paragraph.content.map((inline) => inline.kind)).toEqual([
      "emphasis",
      "text",
      "link",
    ]);
  });
});

describe("a bare address", () => {
  it("is not read inside the text of a link, so the link it is in stays whole", () => {
    expect(parseMarkdown("[see https://a.com/](https://d.com/)")).toEqual([
      {
        kind: "paragraph",
        content: [
          {
            kind: "link",
            address: "https://d.com/",
            title: "",
            source: "[see https://a.com/](https://d.com/)",
            content: [{ kind: "text", text: "see https://a.com/" }],
          },
        ],
      },
    ]);
  });

  it("is not read after a [ that is still open, and is read again after it closes, as on GitHub", () => {
    const kinds = (text: string) => {
      const [paragraph] = parseMarkdown(text);
      return paragraph?.kind === "paragraph" ? paragraph.content.map((inline) => inline.kind) : [];
    };
    expect(kinds("[note https://a.com/")).toEqual(["text"]);
    expect(kinds("[a](b) https://c.com/")).toEqual(["link", "text", "link"]);
    expect(kinds("[not a link] https://c.com/")).toEqual(["text", "link"]);
  });
});

describe("a link", () => {
  it("holds no autolink in its text, which stays the address as text", () => {
    expect(parseMarkdown("[a <https://b.com/> *<https://c.com/>*](https://d.com/)")).toEqual([
      {
        kind: "paragraph",
        content: [
          {
            kind: "link",
            address: "https://d.com/",
            title: "",
            source: "[a <https://b.com/> *<https://c.com/>*](https://d.com/)",
            content: [
              { kind: "text", text: "a https://b.com/ " },
              { kind: "emphasis", content: [{ kind: "text", text: "https://c.com/" }] },
            ],
          },
        ],
      },
    ]);
  });
});

describe("raw HTML is kept as the text it is", () => {
  it("keeps a block of it as one text", () => {
    expect(parseMarkdown("<div onclick=\"x()\">\n*not emphasis*\n</div>\n\n*emphasis*")).toEqual([
      { kind: "html", text: '<div onclick="x()">\n*not emphasis*\n</div>' },
      { kind: "paragraph", content: [{ kind: "emphasis", content: [{ kind: "text", text: "emphasis" }] }] },
    ]);
  });

  it("keeps a tag inside a line as a text of its own", () => {
    expect(parseMarkdown('a <img src="x" onerror="y()"> b')).toEqual([
      {
        kind: "paragraph",
        content: [
          { kind: "text", text: "a " },
          { kind: "html", text: '<img src="x" onerror="y()">' },
          { kind: "text", text: " b" },
        ],
      },
    ]);
  });
});

/** The deepest a tree of blocks nests, counting quotes and list items. */
function depth(blocks: Block[]): number {
  let deepest = 0;
  for (const block of blocks) {
    if (block.kind === "quote") {
      deepest = Math.max(deepest, 1 + depth(block.blocks));
    } else if (block.kind === "list") {
      for (const item of block.items) {
        deepest = Math.max(deepest, 1 + depth(item.blocks));
      }
    }
  }
  return deepest;
}

describe("a hostile text", () => {
  it("nests no deeper than the limit, and keeps the deeper marks as text", () => {
    const quotes = parseMarkdown("> ".repeat(1000) + "deep");
    expect(depth(quotes)).toBe(maxNesting);
    const lists = parseMarkdown("- ".repeat(1000) + "deep");
    expect(depth(lists)).toBeLessThanOrEqual(maxNesting);
  });

  const megabyte = 1 << 20;
  const texts: [string, string][] = [
    ["nested quotes", "> ".repeat(megabyte / 2)],
    ["nested lists", "- ".repeat(megabyte / 2)],
    ["indented lists", Array.from({ length: 1000 }, (_, at) => " ".repeat(at * 2) + "- a").join("\n")],
    ["quotes and lists", "> - ".repeat(megabyte / 4)],
    ["brackets", "[".repeat(megabyte / 2) + "a" + "]".repeat(megabyte / 2)],
    ["closing brackets", "]".repeat(megabyte)],
    ["links that never end", "[a](".repeat(megabyte / 4)],
    ["images that never end", "![".repeat(megabyte / 2)],
    ["links in links", "[[".repeat(megabyte / 4) + "a" + "](b)".repeat(megabyte / 8)],
    ["emphasis in links", "[*".repeat(megabyte / 4)],
    ["parentheses in an address", "[a](" + "(".repeat(megabyte / 2)],
    ["links with no delimiter after many openers", "*a ".repeat(megabyte / 8) + "[](b)".repeat(megabyte / 8)],
    ["openers of emphasis", "*a ".repeat(megabyte / 3)],
    ["closers of emphasis", "a* ".repeat(megabyte / 3)],
    ["a long run of delimiters", "*".repeat(megabyte / 2) + "a" + "*".repeat(megabyte / 2)],
    ["mixed delimiters", "*a_".repeat(megabyte / 3)],
    ["alternating delimiters", "*_".repeat(megabyte / 2)],
    ["tildes", "~~a ".repeat(megabyte / 4)],
    ["runs of backticks", Array.from({ length: 1400 }, (_, at) => "`".repeat(at + 1)).join(" ")],
    ["escaped brackets", "[\\".repeat(megabyte / 2)],
    ["comments that never end", "x " + "<!--".repeat(megabyte / 4)],
    ["instructions that never end", "x " + "<?".repeat(megabyte / 2)],
    ["declarations that never end", "x " + "<!A".repeat(megabyte / 3)],
    ["CDATA that never ends", "x " + "<![CDATA[".repeat(megabyte / 9)],
    ["tags that never end", "<a ".repeat(megabyte / 3)],
    ["a tag with many attributes", "x <a" + " b".repeat(megabyte / 2)],
    ["quoted values that never end", '<a b="'.repeat(megabyte / 6)],
    ["autolinks that never end", "<a:".repeat(megabyte / 3)],
    ["bare addresses", "https://".repeat(megabyte / 8)],
    ["references", "&#x".repeat(megabyte / 3)],
    ["a wide table", "|a".repeat(maxColumns) + "\n" + "|-".repeat(maxColumns) + "\n" + "a\n".repeat(megabyte / 4)],
    ["a table too wide", "|a".repeat(5000) + "\n" + "|-".repeat(5000) + "\n" + "a\n".repeat(megabyte / 4)],
    ["headings", "a\n=\n".repeat(megabyte / 4)],
    ["fences", "```\n".repeat(megabyte / 4)],
    ["HTML blocks", "<div>\n".repeat(megabyte / 6)],
    ["spaces", " ".repeat(megabyte) + "a"],
    ["tabs", "\t".repeat(megabyte) + "a"],
    ["lines", "a\n".repeat(megabyte / 2)],
    ["NUL", "\u0000".repeat(megabyte)],
  ];

  it.each(texts)("of %s is read in a moment", (_name, text) => {
    const start = performance.now();
    parseMarkdown(text);
    // About 0.3 s on a laptop. The bound is loose for a busy machine, and
    // still far below what a reading that goes over the text again for each
    // mark would take.
    expect(performance.now() - start).toBeLessThan(4000);
  });
});
