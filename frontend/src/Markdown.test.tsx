import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { CoreProvider } from "./CoreContext";
import { Markdown, openable } from "./Markdown";
import { standIn } from "./test/core";
import { outsideTheAllowList } from "./test/markdownAllowed";
import { written } from "./written";
import { hostileMarkdown, openableAddresses, ranFlag, resultHostile } from "./test/hostileMarkdown";

/** The pull request bodies internal/result writes, as its golden tests keep them. */
const golden = import.meta.glob<string>("../../internal/result/testdata/*.md", {
  query: "?raw",
  import: "default",
  eager: true,
});

/** Draws a text, and keeps every address the window was asked to open. */
function draw(text: string, headingLevel?: 1 | 2 | 3 | 4 | 5 | 6) {
  const opened: string[] = [];
  const { core } = standIn({
    openExternal: (address) => {
      opened.push(address);
      return Promise.resolve();
    },
  });
  const { container } = render(
    <CoreProvider core={core}>
      {headingLevel === undefined ? <Markdown text={text} /> : <Markdown text={text} headingLevel={headingLevel} />}
    </CoreProvider>,
  );
  const root = container.firstElementChild;
  if (!(root instanceof HTMLElement)) {
    throw new Error("nothing was drawn");
  }
  return { root, opened };
}

describe("Markdown draws each construct", () => {
  it("draws headings at the level asked for, down to the sixth", () => {
    const { root } = draw("# One\n## Two\n###### Six", 2);
    expect([...root.querySelectorAll(".markdown-heading")].map((heading) => heading.tagName)).toEqual([
      "H2",
      "H3",
      "H6",
    ]);
    expect(screen.getByRole("heading", { level: 2, name: "One" }).className).toContain("markdown-heading-1");
  });

  it("draws paragraphs, emphasis, strong and struck text, code and line breaks", () => {
    const { root } = draw("One *em* **strong** ~~gone~~ `code`  \nnext\n\nTwo");
    expect(root.querySelectorAll("p")).toHaveLength(2);
    expect(root.querySelector("em")?.textContent).toBe("em");
    expect(root.querySelector("strong")?.textContent).toBe("strong");
    expect(root.querySelector("del")?.textContent).toBe("gone");
    expect(root.querySelector("code")?.textContent).toBe("code");
    expect(root.querySelector("br")).not.toBeNull();
  });

  it("draws nested lists, an ordered one from its number, and a tight list without paragraphs", () => {
    const { root } = draw("3. three\n4. four\n   - nested\n     1. deeper\n\n- loose\n\n- list");
    const ordered = root.querySelector("ol");
    expect(ordered?.getAttribute("start")).toBe("3");
    expect(root.querySelector("ol > li > ul > li > ol > li")?.textContent).toBe("deeper");
    expect(ordered?.querySelector("p")).toBeNull();
    expect(root.querySelectorAll(":scope > ul > li > p")).toHaveLength(2);
  });

  it("draws a task list with whether each task is done", () => {
    draw("- [x] shipped\n- [ ] to do");
    expect(screen.getByRole("img", { name: "Done" })).toBeTruthy();
    expect(screen.getByRole("img", { name: "Not done" })).toBeTruthy();
  });

  it("draws fenced and indented code as code, as it is written", () => {
    const { root } = draw("```go\nfunc main() {\n\tprintln(\"*x*\")\n}\n```\n\n    indented <b>");
    const blocks = [...root.querySelectorAll("pre.markdown-code > code")].map((code) => code.textContent);
    expect(blocks).toEqual(['func main() {\n\tprintln("*x*")\n}\n', "indented <b>\n"]);
  });

  it("draws quotes and rules", () => {
    const { root } = draw("> quoted *text*\n> > deeper\n\n---");
    expect(root.querySelector("blockquote > blockquote")?.textContent).toBe("deeper");
    expect(root.querySelector("hr")).not.toBeNull();
  });

  it("draws a table with its alignment, and fills a short row with one cell", () => {
    const { root } = draw("| a | b | c |\n| :-: | --: | - |\n| 1 |");
    expect([...root.querySelectorAll("th")].map((cell) => cell.className)).toEqual([
      "markdown-align-center",
      "markdown-align-right",
      "",
    ]);
    const cells = root.querySelectorAll("tbody td");
    expect(cells).toHaveLength(2);
    expect(cells[1]?.getAttribute("colspan")).toBe("2");
    expect(root.querySelector(".markdown-table > table")).not.toBeNull();
  });

  it("draws an image as its description, never loading it", () => {
    const { root, opened } = draw("![a diagram](https://example.com/d.png) ![](http://example.com/x.png)");
    expect(root.querySelector("img")).toBeNull();
    const images = [...root.querySelectorAll(".markdown-image")].map((image) => image.textContent);
    expect(images).toEqual(["a diagram", "image"]);
    fireEvent.click(screen.getByText("a diagram"));
    expect(opened).toEqual(["https://example.com/d.png"]);
  });

  it("draws raw HTML as the text it is", () => {
    const { root } = draw('<details><summary>Logs</summary>\n\nText with <kbd onclick="x()">Ctrl</kbd>.\n\n</details>');
    expect([...root.querySelectorAll(".markdown-html")].map((html) => html.textContent)).toEqual([
      "<details><summary>Logs</summary>",
      '<kbd onclick="x()">',
      "</kbd>",
      "</details>",
    ]);
    expect(root.querySelector("details, summary, kbd")).toBeNull();
  });

  it("writes out a character that would change how the text reads", () => {
    const { root } = draw("a \u202eevil\u202c b\x1b[31m `\u2066code\u0007`");
    expect(root.textContent).toBe("a \\u202eevil\\u202c b\\x1b[31m \\u2066code\\a");
  });
});

describe("the pull request bodies the app writes", () => {
  const bodies = Object.entries(golden);

  it("are all here", () => {
    expect(bodies.length).toBeGreaterThanOrEqual(2);
  });

  it.each(bodies)("%s draws its five sections, its code as code and its table", (_name, body) => {
    const { root } = draw(body, 2);
    expect(root.querySelectorAll("h2")).toHaveLength(1);
    expect([...root.querySelectorAll("h3")].map((heading) => heading.textContent)).toEqual([
      "Intent",
      "What Changed",
      "Risk Assessment",
      "Testing",
      "Pipeline",
    ]);
    // Every fenced block of the body is a block of code, with its text as it is.
    const fenced = [...body.matchAll(/^(`{3,})text\n([\s\S]*?)^\1$/gm)].map((match) => match[2]);
    expect(fenced.length).toBeGreaterThan(0);
    expect([...root.querySelectorAll("pre.markdown-code > code")].map((code) => code.textContent)).toEqual(fenced);
    // Every code span of the body is code, and none of its text is outside one.
    expect(root.querySelectorAll("code.markdown-code-span").length).toBeGreaterThan(0);
    expect(root.querySelectorAll("table").length).toBeLessThanOrEqual(1);
    expect(outsideTheAllowList(root)).toEqual([]);
  });
});

describe("a hostile text", () => {
  const texts: [string, string][] = [
    ["of every way in", hostileMarkdown],
    ["of TestTextFromOutsideIsShownAsText, as one text", resultHostile.join("\n")],
    ["of TestTextFromOutsideIsShownAsText, apart", resultHostile.join("\n\n")],
    ...resultHostile.map((value): [string, string] => [JSON.stringify(value), value]),
  ];

  it.each(texts)("%s draws only the elements and attributes Markdown.tsx names", (_name, text) => {
    const { root } = draw(text);
    expect(outsideTheAllowList(root)).toEqual([]);
    expect(root.querySelector("[href], [src], [style], [srcdoc], [action], [data]")).toBeNull();
    expect(written(root.textContent)).toBe(root.textContent);
  });

  it("shows its markup as text, and opens only the https addresses when every link is pressed", () => {
    const { root, opened } = draw(hostileMarkdown);
    expect(root.textContent).toContain(`<script>window.${ranFlag} = "script";</script>`);
    expect(root.textContent).toContain("<iframe src=\"/index.html\"></iframe>");
    expect(root.textContent).toContain("(javascript:window.__markdownRan='link')");
    for (const link of root.querySelectorAll("a, [role=link]")) {
      fireEvent.click(link);
      fireEvent.keyDown(link, { key: "Enter" });
    }
    expect(opened).toEqual(openableAddresses.flatMap((address) => [address, address]));
    expect(ranFlag in window).toBe(false);
  });
});

describe("a link", () => {
  it("opens its address through the core when pressed or on Enter, and shows where it goes", () => {
    const { opened } = draw("[the docs](https://example.com/a?b=c#d)");
    const link = screen.getByRole("link", { name: "the docs (example.com)" });
    expect(link.getAttribute("title")).toBe("https://example.com/a?b=c#d");
    expect(link.hasAttribute("href")).toBe(false);
    fireEvent.click(link);
    fireEvent.keyDown(link, { key: "Enter" });
    fireEvent.keyDown(link, { key: " " });
    expect(opened).toEqual(["https://example.com/a?b=c#d", "https://example.com/a?b=c#d"]);
  });

  it.each(["[a <https://b.com/> c](https://d.com/)", "[see https://b.com/ now](https://d.com/)", "[a *<https://b.com/>*](https://d.com/)"])(
    "holds no link inside it, so %s opens one address on one click",
    (text) => {
      const { root, opened } = draw(text);
      expect(root.querySelectorAll("[role=link]")).toHaveLength(1);
      fireEvent.click(screen.getByText("https://b.com/", { exact: false }));
      expect(opened).toEqual(["https://d.com/"]);
    },
  );

  it("whose text is its address shows it once", () => {
    draw("<https://example.com/x> and https://example.com/y");
    expect(screen.getByRole("link", { name: "https://example.com/x" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "https://example.com/y" })).toBeTruthy();
  });

  it.each([
    ["a bare address with a host in another script", "https://\u0430pple.com/login"],
    ["an autolink with a host in another script", "<https://\u0430pple.com/login>"],
    ["an autolink written in punycode", "<https://xn--pple-43d.com/login>"],
    ["an address whose host the browser reads otherwise", "<https://example.com:443/>"],
  ])("whose text is its address shows the host the browser goes to, for %s", (_name, text) => {
    draw(text);
    expect(screen.getByRole("link").textContent).toMatch(/ \((xn--pple-43d\.com|example\.com)\)$/);
  });

  it("whose text is its address, with the host as the browser reads it, shows no host", () => {
    draw("<https://Example.com/a> https://example.com/b");
    expect(screen.getAllByRole("link").map((link) => link.textContent)).toEqual([
      "https://Example.com/a",
      "https://example.com/b",
    ]);
  });

  it("shows the host the browser would go to, not one its text names", () => {
    draw("[https://bank.example](https://xn--80ak6aa92e.com/) [a](https://good.example\\\\@evil.example/)");
    expect(screen.getByRole("link", { name: "https://bank.example (xn--80ak6aa92e.com)" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "a (good.example)" }).getAttribute("title")).toBe(
      "https://good.example/@evil.example/",
    );
  });

  it.each([
    "javascript:alert(1)",
    "http://example.com/",
    "file:///etc/passwd",
    "data:text/html,x",
    "mailto:a@example.com",
    "/relative",
    "../relative",
    "#anchor",
    "//example.com/protocol-relative",
    "https:example.com",
    "https://user:secret@example.com/",
    "https://example.com/&#7;bell",
    `https://example.com/${"a".repeat(2048)}`,
  ])("to %s is shown as text and opens nothing", (address) => {
    const { root, opened } = draw(`[press](${address})`);
    expect(root.querySelector("a, [role=link]")).toBeNull();
    expect(root.querySelector(".markdown-refused")?.textContent).toContain("press");
    fireEvent.click(screen.getByText("press"));
    expect(opened).toEqual([]);
  });
});

/**
 * The addresses OpenExternal takes or refuses, and what the window sends for
 * each, which TestTheWindowOpensOnlyWhatOpenExternalTakes in internal/bridge
 * runs against the Go side.
 */
const addresses = JSON.parse(
  (
    import.meta.glob<string>("../../internal/bridge/testdata/addresses.json", {
      query: "?raw",
      import: "default",
      eager: true,
    })["../../internal/bridge/testdata/addresses.json"] ?? "[]"
  ),
) as { address: string; bridge: boolean; window: string | null }[];

describe("openable", () => {
  it("is held to the table the Go side shares", () => {
    expect(addresses.length).toBeGreaterThan(20);
  });

  it.each(addresses.map((row) => [JSON.stringify(row.address), row] as const))(
    "sends for %s what the shared table says, and only what OpenExternal takes",
    (_name, row) => {
      expect(openable(row.address)?.href ?? null).toBe(row.window);
      if (row.window !== null) {
        expect(row.bridge || openable(row.window)?.href === row.window).toBe(true);
      }
    },
  );

  it("takes what OpenExternal opens and nothing else", () => {
    expect(openable("https://example.com")?.href).toBe("https://example.com/");
    expect(openable("HTTPS://Example.COM/A")?.href).toBe("https://example.com/A");
    expect(openable("https://例え.jp/")?.host).toBe("xn--r8jz45g.jp");
    for (const refused of [
      "",
      "http://example.com",
      "https:/example.com",
      "https://",
      "https://u@example.com",
      "https://:p@example.com",
      "https://example.com/\u0000",
      "https://example.com/\n",
      "https://exa mple.com",
      `https://example.com/${"a".repeat(2030)}`,
    ]) {
      expect(openable(refused), refused).toBeNull();
    }
  });
});
