// The tree a Markdown text is read into, and the reading of its blocks:
// headings, paragraphs, code, quotes, lists, rules and tables, as CommonMark
// 0.31.2 and GitHub read them. markdownInline.ts reads the marks inside a
// line.
//
// The tree is everything Markdown.tsx can draw, and it has no place for
// markup. Raw HTML is found as the specification finds it and kept as the
// text it is, in a node of its own kind that holds only that text. A link
// reference definition, a footnote and anything else this file does not know
// stay the text they are, in a paragraph.
//
// The text can come from anyone, so the reading is bounded: each line is
// looked at once per block that holds it, and quotes and lists nest at most
// maxNesting deep, past which their marks are text.
import { lineOfOneTag, parseInlines } from "./markdownInline";

export type Inline =
  | { kind: "text"; text: string }
  | { kind: "code"; text: string }
  /** Raw HTML, kept as the text it is. Whoever draws it draws that text. */
  | { kind: "html"; text: string }
  | { kind: "break" }
  | { kind: "emphasis" | "strong" | "struck"; content: Inline[] }
  | {
      kind: "link" | "image";
      /** Where it points, as written. Whoever draws it decides whether it may be opened. */
      address: string;
      title: string;
      /** The whole of it as it was typed, for when it is shown as text. */
      source: string;
      content: Inline[];
    };

export type Align = "left" | "center" | "right" | null;

export interface Item {
  /** Whether it is a task of a task list, and then whether it is ticked. */
  task: "done" | "open" | null;
  blocks: Block[];
}

export type Block =
  | { kind: "heading"; level: number; content: Inline[] }
  | { kind: "paragraph"; content: Inline[] }
  | { kind: "code"; text: string }
  /** A block of raw HTML, kept as the text it is. Whoever draws it draws that text. */
  | { kind: "html"; text: string }
  | { kind: "quote"; blocks: Block[] }
  | { kind: "list"; ordered: boolean; start: number; tight: boolean; items: Item[] }
  | { kind: "rule" }
  | {
      kind: "table";
      /** How each column is aligned, one for each column of the head. */
      align: Align[];
      head: Inline[][];
      /**
       * The cells of each row, at most one for each column. A row that has
       * fewer is not filled with empty cells here, so a short text cannot
       * become a great many of them.
       */
      rows: Inline[][][];
    };

/** How deep quotes and list items may nest. Deeper marks are shown as the text they are. */
export const maxNesting = 16;

/** The most columns a table may have. A wider one stays the text it is. */
export const maxColumns = 64;

const codeIndent = 4;

type NodeType = "document" | "quote" | "list" | "item" | "paragraph" | "heading" | "code" | "html" | "rule" | "table";

interface Marker {
  ordered: boolean;
  /** The bullet, or the character after the number. */
  sign: string;
  start: number;
  /** The columns before the marker. */
  offset: number;
  /** The columns the marker and the space after it take. */
  padding: number;
}

interface Node {
  type: NodeType;
  parent: Node | null;
  children: Node[];
  open: boolean;
  /** The quotes and items it sits in. */
  nesting: number;
  /** The line it starts on. */
  line: number;
  /** The lines of a paragraph, a heading, a code block or a table, each without what its containers took. */
  lines: string[];
  lastLineBlank: boolean;
  lastLineChecked: boolean;
  level: number;
  marker: Marker | null;
  tight: boolean;
  fence: { char: string; length: number; offset: number } | null;
  /** Which of the seven kinds of HTML block it is, which says how it ends. */
  htmlKind: number;
  align: Align[];
}

/**
 * How each kind of HTML block starts, at the start of what is left of a
 * line, by the specification. The seventh is a line of one tag
 * (lineOfOneTag), which cannot break into a paragraph.
 */
const htmlBlockStarts = [
  /^<(?:pre|script|style|textarea)(?:[ \t>]|$)/i,
  /^<!--/,
  /^<\?/,
  /^<![A-Za-z]/,
  /^<!\[CDATA\[/,
  /^<\/?(?:address|article|aside|base|basefont|blockquote|body|caption|center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|menuitem|nav|noframes|ol|optgroup|option|p|param|search|section|summary|table|tbody|td|tfoot|th|thead|title|tr|track|ul)(?:[ \t>]|\/>|$)/i,
];

/** What ends each of the first five kinds of HTML block, anywhere in a line. The other two end at a blank line. */
const htmlBlockEnds = [/<\/(?:pre|script|style|textarea)>/i, /-->/, /\?>/, />/, /\]\]>/];

function isSpaceOrTab(char: string): boolean {
  return char === " " || char === "\t";
}

function isBlank(text: string): boolean {
  return !/[^ \t]/.test(text);
}

/** A text without the spaces, tabs and line ends around it. */
function trimmed(text: string): string {
  let start = 0;
  let end = text.length;
  while (start < end && " \t\n".includes(text.charAt(start))) {
    start++;
  }
  while (end > start && " \t\n".includes(text.charAt(end - 1))) {
    end--;
  }
  return text.slice(start, end);
}

/** The text of an ATX heading without the run of # that may close it. */
function withoutClosingMarks(text: string): string {
  let end = text.length;
  while (end > 0 && isSpaceOrTab(text.charAt(end - 1))) {
    end--;
  }
  let marks = end;
  while (marks > 0 && text.charAt(marks - 1) === "#") {
    marks--;
  }
  if (marks === end || (marks > 0 && !isSpaceOrTab(text.charAt(marks - 1)))) {
    return text;
  }
  return text.slice(0, marks);
}

/** How many times a character is repeated from a place in a line. */
function runLength(line: string, from: number, char: string): number {
  let at = from;
  while (line.charAt(at) === char) {
    at++;
  }
  return at - from;
}

/** Whether what is left of a line is a thematic break: three or more of * - or _, with nothing but spaces between. */
function isRule(rest: string): boolean {
  const char = rest.charAt(0);
  if (char !== "*" && char !== "-" && char !== "_") {
    return false;
  }
  let count = 0;
  for (let at = 0; at < rest.length; at++) {
    const here = rest.charAt(at);
    if (here === char) {
      count++;
    } else if (!isSpaceOrTab(here)) {
      return false;
    }
  }
  return count >= 3;
}

/** The start of a list item in what is left of a line: its marker, without the space after it. */
function listMarker(rest: string): { ordered: boolean; sign: string; start: number; length: number } | null {
  const bullet = rest.charAt(0);
  let found: { ordered: boolean; sign: string; start: number; length: number };
  if (bullet === "*" || bullet === "+" || bullet === "-") {
    found = { ordered: false, sign: bullet, start: 1, length: 1 };
  } else {
    const digits = /^[0-9]{1,9}/.exec(rest)?.[0];
    if (digits === undefined) {
      return null;
    }
    const sign = rest.charAt(digits.length);
    if (sign !== "." && sign !== ")") {
      return null;
    }
    found = { ordered: true, sign, start: Number.parseInt(digits, 10), length: digits.length + 1 };
  }
  const after = rest.charAt(found.length);
  return after === "" || isSpaceOrTab(after) ? found : null;
}

/** The marks of an ATX heading at the start of what is left of a line: its level, and where its text starts. */
function atxHeading(rest: string): { level: number; length: number } | null {
  const level = runLength(rest, 0, "#");
  if (level < 1 || level > 6) {
    return null;
  }
  const after = rest.charAt(level);
  if (after !== "" && !isSpaceOrTab(after)) {
    return null;
  }
  let length = level;
  while (isSpaceOrTab(rest.charAt(length))) {
    length++;
  }
  return { level, length };
}

/** The opening fence of a code block at the start of what is left of a line. */
function openingFence(rest: string): { char: string; length: number } | null {
  const char = rest.charAt(0);
  if (char !== "`" && char !== "~") {
    return null;
  }
  const length = runLength(rest, 0, char);
  if (length < 3 || (char === "`" && rest.includes("`", length))) {
    return null;
  }
  return { char, length };
}

/** The cells of a row of a table. A pipe after a backslash is part of its cell. */
function cells(row: string): string[] {
  let text = row.trim();
  if (text.startsWith("|")) {
    text = text.slice(1);
  }
  const out: string[] = [];
  let cell = "";
  let closed = false;
  for (let at = 0; at < text.length; at++) {
    const char = text.charAt(at);
    closed = false;
    if (char === "\\" && text.charAt(at + 1) === "|") {
      cell += "|";
      at++;
    } else if (char === "|") {
      out.push(cell.trim());
      cell = "";
      closed = true;
    } else {
      cell += char;
    }
  }
  if (!closed) {
    out.push(cell.trim());
  }
  return out;
}

/** How each column of a table is aligned, from the row under its head, or null when the line is not such a row. */
function delimiterRow(rest: string): Align[] | null {
  if (!rest.includes("|") || !rest.includes("-")) {
    return null;
  }
  const align: Align[] = [];
  const found = cells(rest);
  if (found.length > maxColumns) {
    return null;
  }
  for (const cell of found) {
    if (!/^:?-+:?$/.test(cell)) {
      return null;
    }
    const left = cell.startsWith(":");
    const right = cell.endsWith(":");
    align.push(left && right ? "center" : left ? "left" : right ? "right" : null);
  }
  return align;
}

class BlockParser {
  private readonly document = this.node("document", null, 0);
  private tip = this.document;
  private oldTip = this.document;
  private lastMatched = this.document;
  private allClosed = true;
  private line = "";
  private lineNumber = 0;
  private offset = 0;
  private column = 0;
  private nextNonspace = 0;
  private nextNonspaceColumn = 0;
  private indent = 0;
  private indented = false;
  private blank = false;
  private partiallyConsumedTab = false;
  /** Whether the block that opened on this line took all of it, so nothing of it is left to add. */
  private lineTaken = false;

  parse(text: string): Block[] {
    const lines = text.split(/\r\n|\n|\r/);
    if (lines.at(-1) === "") {
      lines.pop();
    }
    for (const line of lines) {
      this.incorporate(line);
    }
    for (let open: Node | null = this.tip; open !== null; open = open.parent) {
      this.finalize(open);
    }
    return blocks(this.document);
  }

  private node(type: NodeType, parent: Node | null, line: number): Node {
    return {
      type,
      parent,
      children: [],
      open: true,
      nesting: parent === null ? 0 : parent.nesting + (parent.type === "quote" || parent.type === "item" ? 1 : 0),
      line,
      lines: [],
      lastLineBlank: false,
      lastLineChecked: false,
      level: 0,
      marker: null,
      tight: true,
      fence: null,
      htmlKind: 0,
      align: [],
    };
  }

  private rest(): string {
    return this.line.slice(this.nextNonspace);
  }

  private findNextNonspace(): void {
    const line = this.line;
    let at = this.offset;
    let columns = this.column;
    for (;;) {
      const char = line.charAt(at);
      if (char === " ") {
        at++;
        columns++;
      } else if (char === "\t") {
        at++;
        columns += 4 - (columns % 4);
      } else {
        this.blank = char === "";
        break;
      }
    }
    this.nextNonspace = at;
    this.nextNonspaceColumn = columns;
    this.indent = columns - this.column;
    this.indented = this.indent >= codeIndent;
  }

  private advanceNextNonspace(): void {
    this.offset = this.nextNonspace;
    this.column = this.nextNonspaceColumn;
    this.partiallyConsumedTab = false;
  }

  /** Moves on by a number of characters, or of columns, where a tab takes up to four. */
  private advanceOffset(count: number, columns: boolean): void {
    const line = this.line;
    let left = count;
    while (left > 0 && this.offset < line.length) {
      if (line.charAt(this.offset) === "\t") {
        const toTab = 4 - (this.column % 4);
        if (columns) {
          this.partiallyConsumedTab = toTab > left;
          const advance = Math.min(toTab, left);
          this.column += advance;
          this.offset += this.partiallyConsumedTab ? 0 : 1;
          left -= advance;
        } else {
          this.partiallyConsumedTab = false;
          this.column += toTab;
          this.offset += 1;
          left -= 1;
        }
      } else {
        this.partiallyConsumedTab = false;
        this.offset += 1;
        this.column += 1;
        left -= 1;
      }
    }
  }

  private advanceToEnd(): void {
    this.offset = this.line.length;
    this.partiallyConsumedTab = false;
  }

  private addLine(): void {
    let text = this.line.slice(this.offset);
    if (this.partiallyConsumedTab) {
      text = " ".repeat(4 - (this.column % 4)) + this.line.slice(this.offset + 1);
    }
    this.tip.lines.push(text);
  }

  private canContain(parent: NodeType, child: NodeType): boolean {
    switch (parent) {
      case "document":
      case "quote":
      case "item":
        return child !== "item";
      case "list":
        return child === "item";
      default:
        return false;
    }
  }

  private addChild(type: NodeType): Node {
    while (!this.canContain(this.tip.type, type)) {
      this.finalize(this.tip);
    }
    const child = this.node(type, this.tip, this.lineNumber);
    this.tip.children.push(child);
    this.tip = child;
    return child;
  }

  private closeUnmatchedBlocks(): void {
    if (this.allClosed) {
      return;
    }
    while (this.oldTip !== this.lastMatched) {
      const parent = this.oldTip.parent;
      this.finalize(this.oldTip);
      if (parent === null) {
        break;
      }
      this.oldTip = parent;
    }
    this.allClosed = true;
  }

  private finalize(block: Node): void {
    block.open = false;
    if (block.type === "list") {
      block.tight = isTight(block);
    } else if (block.type === "html" || (block.type === "code" && block.fence === null)) {
      while (block.lines.length > 0 && isBlank(block.lines.at(-1) ?? "")) {
        block.lines.pop();
      }
    }
    this.tip = block.parent ?? this.document;
  }

  /**
   * Whether an open block goes on with this line: 0 when it does, 1 when it
   * does not, and 2 when the line was the closing fence of a code block and
   * is done with.
   */
  private continues(container: Node): 0 | 1 | 2 {
    switch (container.type) {
      case "quote":
        if (this.indented || this.line.charAt(this.nextNonspace) !== ">") {
          return 1;
        }
        this.advanceNextNonspace();
        this.advanceOffset(1, false);
        if (isSpaceOrTab(this.line.charAt(this.offset))) {
          this.advanceOffset(1, true);
        }
        return 0;
      case "item": {
        const marker = container.marker;
        if (marker === null) {
          return 1;
        }
        if (this.blank) {
          if (container.children.length === 0) {
            return 1;
          }
          this.advanceNextNonspace();
        } else if (this.indent >= marker.offset + marker.padding) {
          this.advanceOffset(marker.offset + marker.padding, true);
        } else {
          return 1;
        }
        return 0;
      }
      case "code": {
        const fence = container.fence;
        if (fence === null) {
          if (this.indent >= codeIndent) {
            this.advanceOffset(codeIndent, true);
          } else if (this.blank) {
            this.advanceNextNonspace();
          } else {
            return 1;
          }
          return 0;
        }
        const rest = this.rest();
        const closing = this.indent <= 3 && rest.startsWith(fence.char) ? runLength(rest, 0, fence.char) : 0;
        if (closing >= fence.length && isBlank(rest.slice(closing))) {
          this.finalize(container);
          return 2;
        }
        for (let skip = fence.offset; skip > 0 && isSpaceOrTab(this.line.charAt(this.offset)); skip--) {
          this.advanceOffset(1, true);
        }
        return 0;
      }
      case "paragraph":
        return this.blank ? 1 : 0;
      case "html":
        return this.blank && container.htmlKind >= 6 ? 1 : 0;
      case "table":
        return this.blank || this.startsAnotherBlock() ? 1 : 0;
      case "heading":
      case "rule":
        return 1;
      case "document":
      case "list":
        return 0;
    }
  }

  /** Whether the line begins a block of another kind, which ends a table. */
  private startsAnotherBlock(): boolean {
    if (this.indented) {
      return false;
    }
    const rest = this.rest();
    return (
      rest.startsWith(">") ||
      atxHeading(rest) !== null ||
      openingFence(rest) !== null ||
      isRule(rest) ||
      listMarker(rest) !== null
    );
  }

  /**
   * Tries to open a block at the start of what is left of the line: 0 when
   * none opens, 1 when a quote or a list item did and more may open in it,
   * and 2 when a block that holds no other did.
   */
  private opens(container: Node): 0 | 1 | 2 {
    const rest = this.rest();
    const first = rest.charAt(0);
    const nesting = container.nesting + (container.type === "quote" || container.type === "item" ? 1 : 0);
    const mayNest = nesting < maxNesting;

    if (!this.indented && first === ">" && mayNest) {
      this.advanceNextNonspace();
      this.advanceOffset(1, false);
      if (isSpaceOrTab(this.line.charAt(this.offset))) {
        this.advanceOffset(1, true);
      }
      this.closeUnmatchedBlocks();
      this.addChild("quote");
      return 1;
    }

    const heading = this.indented ? null : atxHeading(rest);
    if (heading !== null) {
      this.advanceNextNonspace();
      this.advanceOffset(heading.length, false);
      this.closeUnmatchedBlocks();
      const block = this.addChild("heading");
      block.level = heading.level;
      block.lines.push(withoutClosingMarks(this.line.slice(this.offset)));
      this.advanceToEnd();
      return 2;
    }

    const fence = this.indented ? null : openingFence(rest);
    if (fence !== null) {
      this.closeUnmatchedBlocks();
      const block = this.addChild("code");
      block.fence = { ...fence, offset: this.indent };
      // What follows the fence names a language, which nothing here uses.
      this.advanceToEnd();
      this.lineTaken = true;
      return 2;
    }

    const htmlKind = this.indented || first !== "<" ? 0 : this.htmlBlockStart(container, rest);
    if (htmlKind !== 0) {
      this.closeUnmatchedBlocks();
      // The line is kept whole, with the spaces before it.
      this.addChild("html").htmlKind = htmlKind;
      return 2;
    }

    if (!this.indented && container.type === "paragraph" && /^(?:=+|-+)[ \t]*$/.test(rest)) {
      this.closeUnmatchedBlocks();
      container.type = "heading";
      container.level = first === "=" ? 1 : 2;
      this.tip = container;
      this.advanceToEnd();
      return 2;
    }

    if (!this.indented && container.type === "paragraph" && this.opensTable(container, rest)) {
      return 2;
    }

    if (!this.indented && isRule(rest)) {
      this.closeUnmatchedBlocks();
      this.addChild("rule");
      this.advanceToEnd();
      return 2;
    }

    if (!this.indented && mayNest) {
      const marker = this.listItem(container, rest);
      if (marker !== null) {
        this.closeUnmatchedBlocks();
        const list = this.tip;
        if (list.type !== "list" || list.marker === null || !sameList(list.marker, marker)) {
          this.addChild("list").marker = marker;
        }
        this.addChild("item").marker = marker;
        return 1;
      }
    }

    if (this.indented && this.tip.type !== "paragraph" && !this.blank) {
      this.advanceOffset(codeIndent, true);
      this.closeUnmatchedBlocks();
      this.addChild("code");
      return 2;
    }
    return 0;
  }

  /** Which kind of HTML block starts in what is left of the line, or 0 when none does. */
  private htmlBlockStart(container: Node, rest: string): number {
    const kind = htmlBlockStarts.findIndex((start) => start.test(rest)) + 1;
    if (kind !== 0) {
      return kind;
    }
    const lazy = !this.allClosed && !this.blank && this.tip.type === "paragraph";
    return container.type !== "paragraph" && !lazy && lineOfOneTag.test(rest) ? 7 : 0;
  }

  /** A row of dashes under the last line of a paragraph makes that line the head of a table. */
  private opensTable(paragraph: Node, rest: string): boolean {
    const align = delimiterRow(rest);
    const head = paragraph.lines.at(-1);
    if (align === null || head === undefined || cells(head).length !== align.length) {
      return false;
    }
    this.closeUnmatchedBlocks();
    paragraph.lines.pop();
    let table = paragraph;
    if (paragraph.lines.length > 0) {
      // The lines above the head stay a paragraph.
      const parent = paragraph.parent ?? this.document;
      this.finalize(paragraph);
      table = this.node("table", parent, this.lineNumber);
      parent.children.push(table);
    }
    table.type = "table";
    table.align = align;
    table.lines.push(head);
    this.tip = table;
    this.advanceToEnd();
    this.lineTaken = true;
    return true;
  }

  /** The marker of a list item at the start of what is left of the line, with the room it takes. */
  private listItem(container: Node, rest: string): Marker | null {
    const found = listMarker(rest);
    if (found === null) {
      return null;
    }
    if (container.type === "paragraph") {
      // Only a list that starts at 1 and holds something breaks into a paragraph.
      if ((found.ordered && found.start !== 1) || isBlank(rest.slice(found.length))) {
        return null;
      }
    }
    const offset = this.indent;
    this.advanceNextNonspace();
    this.advanceOffset(found.length, true);
    const spacesColumn = this.column;
    const spacesOffset = this.offset;
    do {
      this.advanceOffset(1, true);
    } while (this.column - spacesColumn < 5 && isSpaceOrTab(this.line.charAt(this.offset)));
    const blankItem = this.offset >= this.line.length;
    const spaces = this.column - spacesColumn;
    let padding = found.length + spaces;
    if (spaces >= 5 || spaces < 1 || blankItem) {
      padding = found.length + 1;
      this.column = spacesColumn;
      this.offset = spacesOffset;
      if (isSpaceOrTab(this.line.charAt(this.offset))) {
        this.advanceOffset(1, true);
      }
    }
    return { ordered: found.ordered, sign: found.sign, start: found.start, offset, padding };
  }

  /** Starts reading a line, from its first character. */
  private startLine(line: string): void {
    this.oldTip = this.tip;
    this.offset = 0;
    this.column = 0;
    this.blank = false;
    this.partiallyConsumedTab = false;
    this.lineTaken = false;
    this.lineNumber += 1;
    this.line = line;
  }

  private incorporate(line: string): void {
    let container = this.document;
    this.startLine(line);

    // Every open block that goes on with this line takes its own start of it.
    for (;;) {
      const last = container.children.at(-1);
      if (!last?.open) {
        break;
      }
      this.findNextNonspace();
      const went = this.continues(last);
      if (went === 2) {
        return;
      }
      if (went === 1) {
        break;
      }
      container = last;
    }
    this.allClosed = container === this.oldTip;
    this.lastMatched = container;

    // Then new blocks open, until one holds only lines.
    let leaf = container.type === "code" || container.type === "html" || container.type === "table";
    while (!leaf) {
      this.findNextNonspace();
      const opened = this.opens(container);
      if (opened === 0) {
        this.advanceNextNonspace();
        break;
      }
      container = this.tip;
      leaf = opened === 2;
    }

    // What is left is text. A paragraph that was not closed goes on with it,
    // even under a quote or an item whose mark this line lacks.
    if (!this.allClosed && !this.blank && this.tip.type === "paragraph") {
      this.addLine();
      return;
    }
    this.closeUnmatchedBlocks();
    if (this.blank) {
      const last = container.children.at(-1);
      if (last !== undefined) {
        last.lastLineBlank = true;
      }
    }
    // A blank line does not count for a quote, in fenced code, or as the
    // first line of an item, when lists are told tight from loose.
    const lastLineBlank =
      this.blank &&
      !(
        container.type === "quote" ||
        (container.type === "code" && container.fence !== null) ||
        (container.type === "item" && container.children.length === 0 && container.line === this.lineNumber)
      );
    for (let above: Node | null = container; above !== null; above = above.parent) {
      above.lastLineBlank = lastLineBlank;
    }

    if (
      container.type === "paragraph" ||
      container.type === "code" ||
      container.type === "html" ||
      container.type === "table"
    ) {
      if (!this.lineTaken) {
        this.addLine();
      }
      const end = htmlBlockEnds[container.htmlKind - 1];
      if (container.type === "html" && end?.test(line.slice(this.offset)) === true) {
        this.finalize(container);
      }
    } else if (this.offset < line.length && !this.blank) {
      this.addChild("paragraph");
      this.advanceNextNonspace();
      this.addLine();
    }
  }
}

function sameList(one: Marker, other: Marker): boolean {
  return one.ordered === other.ordered && one.sign === other.sign;
}

function endsWithBlankLine(block: Node): boolean {
  let at: Node | undefined = block;
  while (at !== undefined) {
    if (at.lastLineBlank) {
      return true;
    }
    if (at.lastLineChecked || (at.type !== "list" && at.type !== "item")) {
      at.lastLineChecked = true;
      break;
    }
    at.lastLineChecked = true;
    at = at.children.at(-1);
  }
  return false;
}

/** A list is tight when no blank line parts two of its items, or two blocks of one item. */
function isTight(list: Node): boolean {
  for (const [at, item] of list.children.entries()) {
    const lastItem = at === list.children.length - 1;
    if (endsWithBlankLine(item) && !lastItem) {
      return false;
    }
    for (const [inside, child] of item.children.entries()) {
      if (endsWithBlankLine(child) && !(lastItem && inside === item.children.length - 1)) {
        return false;
      }
    }
  }
  return true;
}

const taskMark = /^\[([ xX])\][ \t]+(?=\S)/;

function item(node: Node): Item {
  let task: Item["task"] = null;
  const first = node.children.at(0);
  if (first?.type === "paragraph") {
    const mark = taskMark.exec(first.lines.at(0) ?? "");
    if (mark !== null) {
      task = mark[1] === " " ? "open" : "done";
      first.lines[0] = (first.lines.at(0) ?? "").slice(mark[0].length);
    }
  }
  return { task, blocks: blocks(node) };
}

/** The blocks a node holds, as the tree has them. */
function blocks(parent: Node): Block[] {
  const out: Block[] = [];
  for (const node of parent.children) {
    switch (node.type) {
      case "paragraph": {
        const text = trimmed(node.lines.join("\n"));
        if (text !== "") {
          out.push({ kind: "paragraph", content: parseInlines(text) });
        }
        break;
      }
      case "heading":
        out.push({ kind: "heading", level: node.level, content: parseInlines(trimmed(node.lines.join("\n"))) });
        break;
      case "code":
        out.push({ kind: "code", text: node.lines.map((line) => line + "\n").join("") });
        break;
      case "html":
        out.push({ kind: "html", text: node.lines.join("\n") });
        break;
      case "rule":
        out.push({ kind: "rule" });
        break;
      case "quote":
        out.push({ kind: "quote", blocks: blocks(node) });
        break;
      case "list":
        out.push({
          kind: "list",
          ordered: node.marker?.ordered ?? false,
          start: node.marker?.start ?? 1,
          tight: node.tight,
          items: node.children.map(item),
        });
        break;
      case "table": {
        const width = node.align.length;
        const row = (line: string) => cells(line).slice(0, width).map(parseInlines);
        out.push({
          kind: "table",
          align: node.align,
          head: row(node.lines.at(0) ?? ""),
          rows: node.lines.slice(1).map(row),
        });
        break;
      }
      case "document":
      case "item":
        break;
    }
  }
  return out;
}

/**
 * A Markdown text as a tree of blocks. Every text is read: what is not
 * Markdown this knows is a paragraph of the text as it is written.
 */
export function parseMarkdown(text: string): Block[] {
  return new BlockParser().parse(text);
}
