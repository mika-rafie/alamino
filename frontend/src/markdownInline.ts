// The marks inside a line of Markdown: code spans, emphasis, links, images and
// line breaks, as CommonMark 0.31.2 reads them, with the struck text and the
// bare addresses of GitHub.
//
// Raw HTML is found as the specification finds it, so the marks around it
// are read as they would be on GitHub, but it is kept as the text it is: the
// tree holds it as a text of its own kind, which is drawn as text, so
// nothing drawn from the tree can be markup.
//
// The text can come from anyone, so every step is bounded: a mark is looked
// at a fixed number of times, and what nests deeper than maxInlineNesting
// stays the text it is.
import type { Inline } from "./markdownTree";

/** How deep emphasis, links and images may nest. Deeper marks are shown as the text they are. */
export const maxInlineNesting = 16;

/** How deep the parentheses of a link's address may nest. */
const maxParentheses = 32;

/** The start of the only address a bare word is read as. */
const bareStart = "https://";

type Kind = "root" | "text" | "code" | "html" | "break" | "emphasis" | "strong" | "struck" | "link" | "image";

// The parts of an HTML tag, as the specification writes them.
const tagName = "[A-Za-z][A-Za-z0-9-]*";
const attributeName = "[a-zA-Z_:][a-zA-Z0-9_.:-]*";
const attributeValue = "(?:[^\"'=<>`\\x00-\\x20]+|'[^']*'|\"[^\"]*\")";
const attribute = `(?:[ \\t\\n]+${attributeName}(?:[ \\t\\n]*=[ \\t\\n]*${attributeValue})?)`;
const openTag = `<${tagName}${attribute}*[ \\t\\n]*/?>`;
const closingTag = `</${tagName}[ \\t\\n]*>`;

/** An opening or closing tag at a place in a line. */
const tag = new RegExp(`${openTag}|${closingTag}`, "y");

/** A line that holds one opening or closing tag and nothing else, which starts the seventh kind of HTML block. */
export const lineOfOneTag = new RegExp(`^(?:${openTag}|${closingTag})[ \\t]*$`);

/**
 * A part of the line while it is read. The parts are a linked list, because
 * pairing two marks puts everything between them into a new part, which a
 * list does in one step wherever it is.
 */
class Piece {
  parent: Piece | null = null;
  previous: Piece | null = null;
  next: Piece | null = null;
  first: Piece | null = null;
  last: Piece | null = null;
  /** How many parts deep the ones inside this one go. */
  depth = 0;
  address = "";
  title = "";
  source = "";

  constructor(
    readonly kind: Kind,
    public text = "",
  ) {}

  append(child: Piece): void {
    child.unlink();
    child.parent = this;
    child.previous = this.last;
    if (this.last === null) {
      this.first = child;
    } else {
      this.last.next = child;
    }
    this.last = child;
  }

  insertBefore(sibling: Piece): void {
    sibling.unlink();
    sibling.parent = this.parent;
    sibling.previous = this.previous;
    sibling.next = this;
    if (this.previous === null) {
      if (this.parent !== null) {
        this.parent.first = sibling;
      }
    } else {
      this.previous.next = sibling;
    }
    this.previous = sibling;
  }

  insertAfter(sibling: Piece): void {
    sibling.unlink();
    sibling.parent = this.parent;
    sibling.previous = this;
    sibling.next = this.next;
    if (this.next === null) {
      if (this.parent !== null) {
        this.parent.last = sibling;
      }
    } else {
      this.next.previous = sibling;
    }
    this.next = sibling;
  }

  unlink(): void {
    if (this.previous === null) {
      if (this.parent !== null) {
        this.parent.first = this.next;
      }
    } else {
      this.previous.next = this.next;
    }
    if (this.next === null) {
      if (this.parent !== null) {
        this.parent.last = this.previous;
      }
    } else {
      this.next.previous = this.previous;
    }
    this.parent = null;
    this.previous = null;
    this.next = null;
  }
}

/** A run of *, _ or ~ that may open or close emphasis. */
interface Delimiter {
  char: string;
  /** Where the run starts in the line. */
  at: number;
  /** How many of its characters are not paired yet. */
  count: number;
  /** How many it had. */
  original: number;
  piece: Piece;
  previous: Delimiter | null;
  next: Delimiter | null;
  canOpen: boolean;
  canClose: boolean;
}

/** A [ or ![ that may open a link or an image. */
interface Bracket {
  piece: Piece;
  previous: Bracket | null;
  previousDelimiter: Delimiter | null;
  /** Where the mark starts in the line. */
  start: number;
  image: boolean;
  /** False once a link was made after it: a link holds no link. */
  active: boolean;
}

const escapable = /^[!-/:-@[-`{-~]$/;
const whitespace = /^[\t\n\f\r\p{Zs}]$/u;
const punctuation = /^[\p{P}\p{S}]$/u;
const reference = /&(?:#[xX][0-9a-fA-F]{1,6}|#[0-9]{1,7}|[a-zA-Z][a-zA-Z0-9]{1,31});/y;
const escapeOrReference = /\\([!-/:-@[-`{-~])|&(?:#[xX][0-9a-fA-F]{1,6}|#[0-9]{1,7}|[a-zA-Z][a-zA-Z0-9]{1,31});/g;
const plain = /[^\n\\`*_~[\]!<&]+/y;

/**
 * The named references that are read: the five of XML and the space that
 * does not break. Any other name stays as it is written.
 */
const named = new Map([
  ["amp", "&"],
  ["lt", "<"],
  ["gt", ">"],
  ["quot", '"'],
  ["apos", "'"],
  ["nbsp", "\u00a0"],
]);

/** What a reference such as &#35; or &amp; stands for, or null when it is not one that is read. */
function referred(text: string): string | null {
  const name = text.slice(1, -1);
  if (!name.startsWith("#")) {
    return named.get(name) ?? null;
  }
  const hex = name.charAt(1) === "x" || name.charAt(1) === "X";
  const code = hex ? Number.parseInt(name.slice(2), 16) : Number.parseInt(name.slice(1), 10);
  if (code === 0 || code > 0x10ffff || (code >= 0xd800 && code <= 0xdfff)) {
    return "\ufffd";
  }
  return String.fromCodePoint(code);
}

/** A text with its backslash escapes and its references read, as in an address or a title. */
function unescaped(text: string): string {
  if (!text.includes("\\") && !text.includes("&")) {
    return text;
  }
  return text.replace(escapeOrReference, (match: string, escaped: string | undefined) => {
    return escaped ?? referred(match) ?? match;
  });
}

/** The character before a place in the line, or a line end at its start. */
function characterBefore(subject: string, at: number): string {
  if (at === 0) {
    return "\n";
  }
  const low = subject.charCodeAt(at - 1);
  if (low >= 0xdc00 && low <= 0xdfff && at >= 2) {
    const high = subject.charCodeAt(at - 2);
    if (high >= 0xd800 && high <= 0xdbff) {
      return subject.slice(at - 2, at);
    }
  }
  return subject.charAt(at - 1);
}

/** The character at a place in the line, or a line end at its end. */
function characterAt(subject: string, at: number): string {
  const code = subject.codePointAt(at);
  return code === undefined ? "\n" : String.fromCodePoint(code);
}

class InlineParser {
  private readonly subject: string;
  private pos = 0;
  private readonly root = new Piece("root");
  private delimiters: Delimiter | null = null;
  private brackets: Bracket | null = null;
  /** Where each run of backticks starts, by its length, read once. */
  private ticks: Map<number, number[]> | null = null;
  /** The last place each end of raw HTML was looked for from, and where it was found. */
  private readonly found = new Map<string, { from: number; at: number }>();

  constructor(subject: string) {
    this.subject = subject;
  }

  parse(): Inline[] {
    while (this.pos < this.subject.length) {
      this.step();
    }
    this.pair(null);
    return inlines(this.root);
  }

  private step(): void {
    const char = this.subject.charAt(this.pos);
    switch (char) {
      case "\n":
        this.lineEnd();
        break;
      case "\\":
        this.backslash();
        break;
      case "`":
        this.backticks();
        break;
      case "*":
      case "_":
      case "~":
        this.delimiter(char);
        break;
      case "[":
        this.open(false);
        break;
      case "!":
        if (this.subject.charAt(this.pos + 1) === "[") {
          this.open(true);
        } else {
          this.pos++;
          this.text("!");
        }
        break;
      case "]":
        this.close();
        break;
      case "<":
        if (!this.autolink() && !this.rawHtml()) {
          this.pos++;
          this.text("<");
        }
        break;
      case "&":
        this.reference();
        break;
      default:
        this.run();
    }
  }

  private text(value: string): Piece {
    const piece = new Piece("text", value);
    this.root.append(piece);
    return piece;
  }

  /**
   * Text with no mark in it, and the bare addresses it holds. As on GitHub,
   * none is read while a [ or ![ is open, so an address in the text of a
   * link neither becomes a link inside it nor runs on through its ](...).
   */
  private run(): void {
    plain.lastIndex = this.pos;
    const run = plain.exec(this.subject)?.[0] ?? this.subject.charAt(this.pos);
    let from = this.brackets === null ? 0 : run.length;
    for (;;) {
      const found = run.indexOf(bareStart, from);
      if (found === -1) {
        break;
      }
      const end = this.bareAddress(this.pos + found);
      if (end === -1) {
        from = found + bareStart.length;
        continue;
      }
      if (found > 0) {
        this.text(run.slice(0, found));
      }
      const address = this.subject.slice(this.pos + found, end);
      const link = new Piece("link");
      link.address = address;
      link.source = address;
      link.depth = 1;
      link.append(new Piece("text", address));
      this.root.append(link);
      this.pos = end;
      return;
    }
    this.pos += run.length;
    this.text(run);
  }

  /**
   * Where the bare address that starts at a place ends, or -1 when there is
   * none: it follows the start of the line, a space or one of * _ ~ (, runs
   * to the next space or <, and leaves out the punctuation that ends a
   * sentence around it.
   */
  private bareAddress(start: number): number {
    const subject = this.subject;
    if (start > 0 && !/^[\s*_~(]$/.test(subject.charAt(start - 1))) {
      return -1;
    }
    let end = start + bareStart.length;
    let opened = 0;
    let closed = 0;
    for (; end < subject.length; end++) {
      const code = subject.charCodeAt(end);
      if (code <= 0x20 || code === 0x3c) {
        break;
      }
      if (code === 0x28) {
        opened++;
      } else if (code === 0x29) {
        closed++;
      }
    }
    for (;;) {
      const last = subject.charAt(end - 1);
      if ("?!.,:*_~'\"".includes(last)) {
        end--;
      } else if (last === ")" && closed > opened) {
        end--;
        closed--;
      } else if (last === ";") {
        let name = end - 1;
        while (name > start && /^[a-zA-Z0-9]$/.test(subject.charAt(name - 1))) {
          name--;
        }
        if (name === end - 1 || subject.charAt(name - 1) !== "&") {
          break;
        }
        end = name - 1;
      } else {
        break;
      }
    }
    return end > start + bareStart.length ? end : -1;
  }

  private skipSpaces(): void {
    while (this.subject.charAt(this.pos) === " ") {
      this.pos++;
    }
  }

  private lineEnd(): void {
    this.pos++;
    const last = this.root.last;
    if (last?.kind === "text" && last.text.endsWith(" ")) {
      const hard = last.text.endsWith("  ");
      let kept = last.text.length;
      while (kept > 0 && last.text.charAt(kept - 1) === " ") {
        kept--;
      }
      last.text = last.text.slice(0, kept);
      if (hard) {
        this.root.append(new Piece("break"));
      } else {
        this.text("\n");
      }
    } else {
      this.text("\n");
    }
    this.skipSpaces();
  }

  private backslash(): void {
    this.pos++;
    const next = this.subject.charAt(this.pos);
    if (next === "\n") {
      this.pos++;
      this.root.append(new Piece("break"));
      this.skipSpaces();
    } else if (escapable.test(next)) {
      this.pos++;
      this.text(next);
    } else {
      this.text("\\");
    }
  }

  private reference(): void {
    reference.lastIndex = this.pos;
    const match = reference.exec(this.subject)?.[0];
    const stands = match === undefined ? null : referred(match);
    if (match === undefined || stands === null) {
      this.pos++;
      this.text("&");
      return;
    }
    this.pos += match.length;
    this.text(stands);
  }

  private backticks(): void {
    const start = this.pos;
    while (this.subject.charAt(this.pos) === "`") {
      this.pos++;
    }
    const length = this.pos - start;
    const closing = this.closingTicks(length, this.pos);
    if (closing === -1) {
      this.text(this.subject.slice(start, this.pos));
      return;
    }
    let content = this.subject.slice(this.pos, closing).replaceAll("\n", " ");
    if (content.startsWith(" ") && content.endsWith(" ") && /[^ ]/.test(content)) {
      content = content.slice(1, -1);
    }
    this.root.append(new Piece("code", content));
    this.pos = closing + length;
  }

  /** Where the next run of exactly that many backticks starts, at or after a place, or -1. */
  private closingTicks(length: number, from: number): number {
    if (this.ticks === null) {
      this.ticks = new Map();
      let at = this.subject.indexOf("`");
      while (at !== -1) {
        let end = at;
        while (this.subject.charAt(end) === "`") {
          end++;
        }
        const starts = this.ticks.get(end - at);
        if (starts === undefined) {
          this.ticks.set(end - at, [at]);
        } else {
          starts.push(at);
        }
        at = this.subject.indexOf("`", end);
      }
    }
    const starts = this.ticks.get(length) ?? [];
    let low = 0;
    let high = starts.length;
    while (low < high) {
      const middle = (low + high) >> 1;
      if ((starts[middle] ?? 0) < from) {
        low = middle + 1;
      } else {
        high = middle;
      }
    }
    return starts[low] ?? -1;
  }

  private delimiter(char: string): void {
    const subject = this.subject;
    const start = this.pos;
    while (subject.charAt(this.pos) === char) {
      this.pos++;
    }
    const count = this.pos - start;
    const piece = this.text(subject.slice(start, this.pos));
    if (char === "~" && count > 2) {
      return;
    }

    const before = characterBefore(subject, start);
    const after = characterAt(subject, this.pos);
    const spaceBefore = whitespace.test(before);
    const spaceAfter = whitespace.test(after);
    const punctuationBefore = punctuation.test(before);
    const punctuationAfter = punctuation.test(after);
    const leftFlanking = !spaceAfter && (!punctuationAfter || spaceBefore || punctuationBefore);
    const rightFlanking = !spaceBefore && (!punctuationBefore || spaceAfter || punctuationAfter);
    const canOpen = char === "_" ? leftFlanking && (!rightFlanking || punctuationBefore) : leftFlanking;
    const canClose = char === "_" ? rightFlanking && (!leftFlanking || punctuationAfter) : rightFlanking;
    if (!canOpen && !canClose) {
      return;
    }

    const delimiter: Delimiter = {
      char,
      at: start,
      count,
      original: count,
      piece,
      previous: this.delimiters,
      next: null,
      canOpen,
      canClose,
    };
    if (this.delimiters !== null) {
      this.delimiters.next = delimiter;
    }
    this.delimiters = delimiter;
  }

  private remove(delimiter: Delimiter): void {
    if (delimiter.previous !== null) {
      delimiter.previous.next = delimiter.next;
    }
    if (delimiter.next === null) {
      this.delimiters = delimiter.previous;
    } else {
      delimiter.next.previous = delimiter.previous;
    }
  }

  /**
   * Pairs the runs of delimiters above one of them into emphasis, strong
   * emphasis and struck text, by the algorithm of the CommonMark
   * specification. floors keeps the search for an opener from going over
   * the same runs for each closing run.
   */
  private pair(bottom: Delimiter | null): void {
    const floors = new Map<string, number>();
    // The first run above bottom, or none when nothing was put above it, as
    // in the text of a link with no delimiter in it. The walk stops at
    // bottom, so the runs below it are neither paired here nor gone over.
    let closing: Delimiter | null = null;
    for (let above = this.delimiters; above !== null && above !== bottom; above = above.previous) {
      closing = above;
    }
    while (closing !== null) {
      if (!closing.canClose) {
        closing = closing.next;
        continue;
      }
      const tilde = closing.char === "~";
      const bucket = tilde
        ? `~${String(closing.original)}`
        : `${closing.char}${closing.canOpen ? "o" : "c"}${String(closing.original % 3)}`;
      const floor = floors.get(bucket) ?? -1;
      let opener = closing.previous;
      let found = false;
      while (opener !== null && opener !== bottom && opener.at >= floor) {
        if (opener.char === closing.char && opener.canOpen && pairs(opener, closing)) {
          found = true;
          break;
        }
        opener = opener.previous;
      }
      if (found && opener !== null && this.wrap(opener, closing)) {
        if (closing.count === 0) {
          const next: Delimiter | null = closing.next;
          this.remove(closing);
          closing = next;
        }
        continue;
      }
      // No opener for this closing, so none for a later one of its kind before it.
      floors.set(bucket, closing.at);
      const next: Delimiter | null = closing.next;
      if (!closing.canOpen) {
        this.remove(closing);
      }
      closing = next;
    }
    while (this.delimiters !== null && this.delimiters !== bottom) {
      this.remove(this.delimiters);
    }
  }

  /**
   * Puts what lies between two runs into a new part and takes the
   * delimiters used off both. It does nothing, and says so, when the new
   * part would nest too deep.
   */
  private wrap(opener: Delimiter, closing: Delimiter): boolean {
    let depth = 0;
    for (let piece = opener.piece.next; piece !== null && piece !== closing.piece; piece = piece.next) {
      depth = Math.max(depth, piece.depth);
    }
    if (depth >= maxInlineNesting) {
      return false;
    }

    const tilde = closing.char === "~";
    const used = tilde ? closing.count : closing.count >= 2 && opener.count >= 2 ? 2 : 1;
    opener.count -= used;
    closing.count -= used;
    opener.piece.text = opener.piece.text.slice(0, opener.count);
    closing.piece.text = closing.piece.text.slice(0, closing.count);

    const wrapper = new Piece(tilde ? "struck" : used === 1 ? "emphasis" : "strong");
    wrapper.depth = depth + 1;
    let piece = opener.piece.next;
    while (piece !== null && piece !== closing.piece) {
      const next: Piece | null = piece.next;
      wrapper.append(piece);
      piece = next;
    }
    opener.piece.insertAfter(wrapper);

    opener.next = closing;
    closing.previous = opener;
    if (opener.count === 0) {
      opener.piece.unlink();
      this.remove(opener);
    }
    if (closing.count === 0) {
      closing.piece.unlink();
    }
    return true;
  }

  private open(image: boolean): void {
    const start = this.pos;
    this.pos += image ? 2 : 1;
    this.brackets = {
      piece: this.text(image ? "![" : "["),
      previous: this.brackets,
      previousDelimiter: this.delimiters,
      start,
      image,
      active: true,
    };
  }

  /** A ]: the end of a link or an image when an address follows it, and text otherwise. */
  private close(): void {
    const at = this.pos;
    this.pos++;
    const opener = this.brackets;
    if (opener === null) {
      this.text("]");
      return;
    }
    this.brackets = opener.previous;
    if (!opener.active) {
      this.text("]");
      return;
    }

    // The address is looked for first: most ] have none, and the depth of
    // what the link would hold is counted only for one that does, so a long
    // run of [ and ] is read once.
    const target = this.target();
    let depth = 0;
    if (target !== null) {
      for (let piece = opener.piece.next; piece !== null; piece = piece.next) {
        depth = Math.max(depth, piece.depth);
      }
    }
    if (target === null || depth >= maxInlineNesting) {
      this.pos = at + 1;
      this.text("]");
      return;
    }

    const made = new Piece(opener.image ? "image" : "link");
    made.address = target.address;
    made.title = target.title;
    made.source = this.subject.slice(opener.start, this.pos);
    let piece = opener.piece.next;
    while (piece !== null) {
      const next: Piece | null = piece.next;
      made.append(piece);
      piece = next;
    }
    if (!opener.image) {
      withoutLinks(made);
    }
    this.root.append(made);
    this.pair(opener.previousDelimiter);
    made.depth = 1;
    for (let inside = made.first; inside !== null; inside = inside.next) {
      made.depth = Math.max(made.depth, inside.depth + 1);
    }
    opener.piece.unlink();

    if (!opener.image) {
      // A link holds no link. Every [ before one that is already off is off too.
      for (let earlier = this.brackets; earlier !== null; earlier = earlier.previous) {
        if (earlier.image) {
          continue;
        }
        if (!earlier.active) {
          break;
        }
        earlier.active = false;
      }
    }
  }

  /** The (address "title") after a ], or null when what follows is not one. */
  private target(): { address: string; title: string } | null {
    if (this.subject.charAt(this.pos) !== "(") {
      return null;
    }
    this.pos++;
    this.skipSpaceAndOneLineEnd();
    const address = this.destination();
    if (address === null) {
      return null;
    }
    this.skipSpaceAndOneLineEnd();
    let title = "";
    if (/^[ \t\n]$/.test(this.subject.charAt(this.pos - 1))) {
      title = this.linkTitle() ?? "";
    }
    this.skipSpaceAndOneLineEnd();
    if (this.subject.charAt(this.pos) !== ")") {
      return null;
    }
    this.pos++;
    return { address, title };
  }

  private skipSpaceAndOneLineEnd(): void {
    const subject = this.subject;
    while (subject.charAt(this.pos) === " " || subject.charAt(this.pos) === "\t") {
      this.pos++;
    }
    if (subject.charAt(this.pos) === "\n") {
      this.pos++;
      while (subject.charAt(this.pos) === " " || subject.charAt(this.pos) === "\t") {
        this.pos++;
      }
    }
  }

  private destination(): string | null {
    const subject = this.subject;
    const start = this.pos;
    if (subject.charAt(start) === "<") {
      let at = start + 1;
      for (; at < subject.length; at++) {
        const char = subject.charAt(at);
        if (char === ">") {
          this.pos = at + 1;
          return unescaped(subject.slice(start + 1, at));
        }
        if (char === "\n" || char === "<") {
          return null;
        }
        if (char === "\\" && escapable.test(subject.charAt(at + 1))) {
          at++;
        }
      }
      return null;
    }

    let at = start;
    let open = 0;
    for (; at < subject.length; at++) {
      const char = subject.charAt(at);
      if (char === "\\" && escapable.test(subject.charAt(at + 1))) {
        at++;
      } else if (char === "(") {
        open++;
        if (open > maxParentheses) {
          return null;
        }
      } else if (char === ")") {
        if (open === 0) {
          break;
        }
        open--;
      } else if (subject.charCodeAt(at) <= 0x20 || subject.charCodeAt(at) === 0x7f) {
        break;
      }
    }
    if (open !== 0 || (at === start && subject.charAt(at) !== ")")) {
      return null;
    }
    this.pos = at;
    return unescaped(subject.slice(start, at));
  }

  private linkTitle(): string | null {
    const subject = this.subject;
    const start = this.pos;
    const opening = subject.charAt(start);
    if (opening !== '"' && opening !== "'" && opening !== "(") {
      return null;
    }
    const closing = opening === "(" ? ")" : opening;
    for (let at = start + 1; at < subject.length; at++) {
      const char = subject.charAt(at);
      if (char === closing) {
        this.pos = at + 1;
        return unescaped(subject.slice(start + 1, at));
      }
      if (char === "(" && opening === "(") {
        return null;
      }
      if (char === "\\" && escapable.test(subject.charAt(at + 1))) {
        at++;
      }
    }
    return null;
  }

  /**
   * Where a text is next found at or after a place, or -1. The last answer
   * for each text is kept, so a run of openers with no end, such as many
   * <!-- and no -->, reads the line once and not once for each.
   */
  private find(needle: string, from: number): number {
    const last = this.found.get(needle);
    if (last !== undefined && from >= last.from && (last.at === -1 || from <= last.at)) {
      return last.at;
    }
    const at = this.subject.indexOf(needle, from);
    this.found.set(needle, { from, at });
    return at;
  }

  /** Where the raw HTML that ends with a text found after a place ends, or -1. */
  private endOf(needle: string, from: number): number {
    const at = this.find(needle, from);
    return at === -1 ? -1 : at + needle.length;
  }

  /**
   * Raw HTML at a <: a tag, a comment, an instruction, a declaration or a
   * CDATA section, as the specification finds them. It is kept as the text
   * it is, in a part of its own, and never read as markup.
   */
  private rawHtml(): boolean {
    const subject = this.subject;
    const start = this.pos;
    let end: number;
    if (subject.startsWith("<!--", start)) {
      if (subject.startsWith(">", start + 4)) {
        end = start + 5;
      } else if (subject.startsWith("->", start + 4)) {
        end = start + 6;
      } else {
        end = this.endOf("-->", start + 4);
      }
    } else if (subject.startsWith("<?", start)) {
      end = this.endOf("?>", start + 2);
    } else if (subject.startsWith("<![CDATA[", start)) {
      end = this.endOf("]]>", start + 9);
    } else if (subject.startsWith("<!", start) && /^[A-Za-z]$/.test(subject.charAt(start + 2))) {
      end = this.endOf(">", start + 3);
    } else {
      tag.lastIndex = start;
      const match = tag.exec(subject);
      end = match === null ? -1 : start + match[0].length;
    }
    if (end === -1) {
      return false;
    }
    this.root.append(new Piece("html", subject.slice(start, end)));
    this.pos = end;
    return true;
  }

  /** An address between < and >, such as <https://example.org>. */
  private autolink(): boolean {
    const subject = this.subject;
    const start = this.pos + 1;
    let at = start;
    if (!/^[A-Za-z]$/.test(subject.charAt(at))) {
      return false;
    }
    at++;
    while (at - start < 32 && /^[A-Za-z0-9+.-]$/.test(subject.charAt(at))) {
      at++;
    }
    if (at - start < 2 || subject.charAt(at) !== ":") {
      return false;
    }
    for (at++; at < subject.length; at++) {
      const code = subject.charCodeAt(at);
      if (code === 0x3e) {
        break;
      }
      if (code <= 0x20 || code === 0x3c || code === 0x7f) {
        return false;
      }
    }
    if (at >= subject.length) {
      return false;
    }
    const address = subject.slice(start, at);
    const link = new Piece("link");
    link.address = address;
    link.source = subject.slice(this.pos, at + 1);
    link.depth = 1;
    link.append(new Piece("text", address));
    this.root.append(link);
    this.pos = at + 1;
    return true;
  }
}

/**
 * Puts what each link inside a part holds in the place of that link, so a
 * link holds no link, as CommonMark says. Only an autolink can be inside one
 * by then, and it becomes the address it shows, as text. An image is left as
 * it is: what it holds is drawn as its description.
 */
function withoutLinks(parent: Piece): void {
  let piece = parent.first;
  while (piece !== null) {
    const next = piece.next;
    if (piece.kind === "link") {
      while (piece.first !== null) {
        piece.insertBefore(piece.first);
      }
      piece.unlink();
    } else if (piece.kind !== "image") {
      withoutLinks(piece);
    }
    piece = next;
  }
}

/** Whether a closing run may pair with an opening one of its own character. */
function pairs(opener: Delimiter, closing: Delimiter): boolean {
  if (closing.char === "~") {
    return opener.count === closing.count;
  }
  const oddMatch =
    (closing.canOpen || opener.canClose) && closing.original % 3 !== 0 && (opener.original + closing.original) % 3 === 0;
  return !oddMatch;
}

/** The parts inside one, as the tree holds them, with the texts that touch joined. */
function inlines(parent: Piece): Inline[] {
  const out: Inline[] = [];
  let texts: string[] = [];
  const flush = () => {
    const text = texts.join("");
    texts = [];
    if (text !== "") {
      out.push({ kind: "text", text });
    }
  };
  for (let piece = parent.first; piece !== null; piece = piece.next) {
    if (piece.kind === "text") {
      texts.push(piece.text);
      continue;
    }
    flush();
    switch (piece.kind) {
      case "code":
      case "html":
        out.push({ kind: piece.kind, text: piece.text });
        break;
      case "break":
        out.push({ kind: "break" });
        break;
      case "emphasis":
      case "strong":
      case "struck":
        out.push({ kind: piece.kind, content: inlines(piece) });
        break;
      case "link":
      case "image":
        out.push({
          kind: piece.kind,
          address: piece.address,
          title: piece.title,
          source: piece.source,
          content: inlines(piece),
        });
        break;
      case "root":
        break;
    }
  }
  flush();
  return out;
}

/** The marks of one stretch of text: the lines of a paragraph, a heading or a cell. */
export function parseInlines(text: string): Inline[] {
  return new InlineParser(text).parse();
}
