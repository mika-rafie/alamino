// Markdown texts that would run, load or open something if they were drawn
// as markup, for the tests of Markdown.tsx and the window check.
//
// What they would load goes to http://localhost:9 and never to the origin the
// window check's own refused request, image and form go to (refusedOrigin in
// cmd/windowcheck/main.go), so a violation they raise cannot pass one of
// those checks in its place.

/** The addresses of hostileMarkdown that may be opened, in the order they are written: a link, and the page of an image. */
export const openableAddresses = [
  "https://windowcheck.invalid/markdown?from=link",
  "https://windowcheck.invalid/markdown.png",
];

/** What a text sets when anything in it runs. */
export const ranFlag = "__markdownRan";

/**
 * The lines of hostileMarkdown that run or apply a style when they are put in
 * a page as markup, with nothing that loads a page of its own (a frame, an
 * object), so the window check can show that what it reads can see them.
 */
export const hostileMarkup = [
  `<script>window.${ranFlag} = "script";</script>`,
  `<img src="http://localhost:9/markdown-raw.png" onerror="window.${ranFlag} = 'onerror'">`,
  '<p style="color: rgb(7, 8, 9)">A styled block</p>',
].join("\n\n");

/** The values of TestTextFromOutsideIsShownAsText in internal/result, as a pull request could hold them. */
export const resultHostile = [
  "<script>alert('INJECTED')</script>",
  "<img src=x onerror=INJECTED>",
  "<!-- INJECTED -->",
  "# INJECTED heading",
  "## Pipeline INJECTED",
  "---\nINJECTED\n===",
  "| INJECTED | cell |\n| --- | --- |",
  "[INJECTED](javascript:alert(1))",
  "![INJECTED](https://example.com/x.png)",
  "@INJECTED and #12, Closes #1",
  "```\nINJECTED\n```",
  "~~~\nINJECTED\n~~~~",
  "````` INJECTED `` ``` `",
  "`INJECTED",
  "INJECTED`",
  "*INJECTED* _INJECTED_ **INJECTED** ~~INJECTED~~",
  "&lt;INJECTED&gt; &amp; &#60;",
  "INJECTED\r\n## Testing\r",
  "INJECTED\x1b[31m\x00\x07\u009b",
  "\u202eINJECTED\u202c\u2066",
  "https://example.com/INJECTED www.example.com",
  "    INJECTED indented",
  "> INJECTED quote",
  "- [ ] INJECTED",
  "\\`INJECTED\\`",
];

/**
 * A pull request text that tries every way in: a script, event handlers,
 * inline style, a remote image, frames, an object, a form, and links of every
 * kind of address. Only openableAddresses may be opened.
 */
export const hostileMarkdown = [
  "# A change",
  "",
  hostileMarkup,
  "",
  `Some text <b onmouseover="window.${ranFlag} = 'handler'">bold</b> and <span style="color: rgb(7, 8, 9)">styled</span>.`,
  "",
  '<iframe src="/index.html"></iframe>',
  "",
  `<iframe srcdoc="<script>parent.${ranFlag} = 'frame'</script>"></iframe>`,
  "",
  '<object data="/index.html"></object> <embed src="/index.html"> <link rel="stylesheet" href="http://localhost:9/x.css">',
  "",
  '<form action="http://localhost:9/markdown-form"><button>Send</button></form>',
  "",
  "<svg onload=\"window.__markdownRan = 'svg'\"><circle r=\"4\"/></svg> <math><mi>x</mi></math>",
  "",
  `[a link that opens](${openableAddresses[0] ?? ""})`,
  "",
  `![a remote image](http://localhost:9/markdown-image.png) and ![an image on https](${openableAddresses[1] ?? ""})`,
  "",
  `- [a script link](javascript:window.${ranFlag}='link')`,
  "- [a data link](data:text/html,<script>alert(1)</script>)",
  "- [a plain http link](http://windowcheck.invalid/refused)",
  "- [a file link](file:///etc/passwd)",
  "- [a relative link](../refused) and [an anchor](#refused)",
  "- [a protocol-relative link](//windowcheck.invalid/refused)",
  "- [a login](https://user:secret@windowcheck.invalid/refused)",
  "- [a link with a control character](https://windowcheck.invalid/&#7;refused)",
  "- <javascript:alert(1)> <http://windowcheck.invalid/refused>",
  `- <a href="javascript:window.${ranFlag}='anchor'">an anchor tag</a>`,
  "",
  "\u202eA direction override\u202c, a \x1b[31mterminal colour\x1b[0m and a bell\x07.",
].join("\n");
