// Draws a Markdown text from outside, such as the text of a pull request, as
// React elements.
//
// The text is read into a tree (markdownTree.ts), and only the elements this
// file names are made from it, each with the attributes this file names. No
// element, attribute or address is ever taken from the text itself: raw HTML
// is drawn as the text it is, an image is never loaded, and a link opens in
// the system browser only when it is an https address the Go side would open.
import { useMemo, type KeyboardEvent, type ReactNode } from "react";

import { useCore } from "./CoreContext";
import type { Align, Block, Inline, Item } from "./markdownTree";
import { parseMarkdown } from "./markdownTree";
import { written } from "./written";

/** The longest address the Go side opens (maxAddressLength in internal/bridge). */
const maxAddressLength = 2048;

/** Whether a text holds a control character of ASCII, as isControl in internal/bridge tells it. */
function hasControl(text: string): boolean {
  for (let at = 0; at < text.length; at++) {
    const code = text.charCodeAt(at);
    if (code < 0x20 || code === 0x7f) {
      return true;
    }
  }
  return false;
}

/** The host of an https address as it is written in it, in lower case. */
function writtenHost(address: string): string {
  const rest = address.slice("https://".length);
  const end = rest.search(/[/?#\\]/);
  return (end === -1 ? rest : rest.slice(0, end)).toLowerCase();
}

/**
 * The address a link may open, as the browser will be given it, or null when
 * it may not open one. Only an https address written in full is opened, with
 * a host written in it, without a login, a control character or a percent
 * sign that does not start an escape, as OpenExternal in internal/bridge
 * accepts (internal/bridge/testdata/addresses.json holds both sides to one
 * table). A relative or protocol-relative address and every other scheme are
 * refused.
 */
export function openable(address: string): URL | null {
  if (
    address.length > maxAddressLength ||
    !/^https:\/\//i.test(address) ||
    hasControl(address) ||
    /%(?![0-9A-Fa-f]{2})/.test(address)
  ) {
    return null;
  }
  const host = writtenHost(address);
  if (host === "" || host.includes("%")) {
    return null;
  }
  let url: URL;
  try {
    url = new URL(address);
  } catch {
    return null;
  }
  if (
    url.protocol !== "https:" ||
    url.hostname === "" ||
    url.username !== "" ||
    url.password !== "" ||
    url.href.length > maxAddressLength
  ) {
    return null;
  }
  return url;
}

/**
 * Whether a link must show the host the browser goes to: always, unless its
 * text is its address with that very host, written as the browser reads it.
 * A host in another script or in punycode always shows, so a name that looks
 * like another cannot hide what it is.
 */
function showsHost(text: string, address: string, url: URL): boolean {
  return text !== address || url.host.includes("xn--") || writtenHost(address) !== url.host;
}

/** The text of inline content, without its marks, as an image's description is read. */
function plain(content: Inline[]): string {
  return content
    .map((inline) => {
      switch (inline.kind) {
        case "text":
        case "code":
        case "html":
          return inline.text;
        case "break":
          return "\n";
        default:
          return plain(inline.content);
      }
    })
    .join("");
}

interface MarkdownProps {
  /** The Markdown, as it came from outside. */
  text: string;
  /**
   * The level a heading of the first level is drawn at, so the headings of
   * the text sit under the heading of whatever holds it. A deeper one goes
   * down as far as the sixth level.
   */
  headingLevel?: 1 | 2 | 3 | 4 | 5 | 6;
}

/**
 * A Markdown text drawn as elements: headings, paragraphs, emphasis, struck
 * text, lists and task lists, code, quotes, rules, tables and links. What is
 * not one of those is drawn as the text it is, and every character that
 * would change how the text reads is written out (written.ts).
 */
export function Markdown({ text, headingLevel = 1 }: MarkdownProps) {
  const blocks = useMemo(() => parseMarkdown(text), [text]);
  return (
    <div className="markdown">
      <Blocks blocks={blocks} tight={false} headingLevel={headingLevel} />
    </div>
  );
}

interface BlocksProps {
  blocks: Block[];
  /** Whether the paragraphs are those of a tight list, drawn without a paragraph of their own. */
  tight: boolean;
  headingLevel: number;
}

function Blocks({ blocks, tight, headingLevel }: BlocksProps) {
  return blocks.map((block, at) => <BlockView key={at} block={block} tight={tight} headingLevel={headingLevel} />);
}

const headings = ["h1", "h2", "h3", "h4", "h5", "h6"] as const;

function BlockView({ block, tight, headingLevel }: { block: Block; tight: boolean; headingLevel: number }) {
  switch (block.kind) {
    case "heading": {
      const Heading = headings[Math.min(block.level + headingLevel - 2, 5)] ?? "h6";
      return (
        <Heading className={`markdown-heading markdown-heading-${String(block.level)}`}>
          <Inlines content={block.content} />
        </Heading>
      );
    }
    case "paragraph":
      return tight ? (
        <Inlines content={block.content} />
      ) : (
        <p>
          <Inlines content={block.content} />
        </p>
      );
    case "code":
      return (
        <pre className="markdown-code">
          <code>{written(block.text)}</code>
        </pre>
      );
    case "html":
      return (
        <pre className="markdown-code markdown-html" title="HTML, shown as it is written">
          {written(block.text)}
        </pre>
      );
    case "quote":
      return (
        <blockquote>
          <Blocks blocks={block.blocks} tight={false} headingLevel={headingLevel} />
        </blockquote>
      );
    case "list": {
      const items = block.items.map((item, at) => (
        <ItemView key={at} item={item} tight={block.tight} headingLevel={headingLevel} />
      ));
      if (!block.ordered) {
        return <ul>{items}</ul>;
      }
      return block.start === 1 ? <ol>{items}</ol> : <ol start={block.start}>{items}</ol>;
    }
    case "rule":
      return <hr />;
    case "table":
      return <Table align={block.align} head={block.head} rows={block.rows} />;
  }
}

function ItemView({ item, tight, headingLevel }: { item: Item; tight: boolean; headingLevel: number }) {
  const blocks = <Blocks blocks={item.blocks} tight={tight} headingLevel={headingLevel} />;
  if (item.task === null) {
    return <li>{blocks}</li>;
  }
  const done = item.task === "done";
  return (
    <li className="markdown-task">
      <span
        className={done ? "markdown-task-box markdown-task-done" : "markdown-task-box"}
        role="img"
        aria-label={done ? "Done" : "Not done"}
      />
      <div className="markdown-task-text">{blocks}</div>
    </li>
  );
}

function alignment(align: Align | undefined): string | undefined {
  return align === null || align === undefined ? undefined : `markdown-align-${align}`;
}

function Table({ align, head, rows }: { align: Align[]; head: Inline[][]; rows: Inline[][][] }) {
  const width = head.length;
  return (
    <div className="markdown-table">
      <table>
        <thead>
          <tr>
            {head.map((cell, at) => (
              <th key={at} className={alignment(align[at])}>
                <Inlines content={cell} />
              </th>
            ))}
          </tr>
        </thead>
        {rows.length > 0 && (
          <tbody>
            {rows.map((row, at) => (
              <tr key={at}>
                {row.map((cell, column) => (
                  <td key={column} className={alignment(align[column])}>
                    <Inlines content={cell} />
                  </td>
                ))}
                {/* A short row ends in one empty cell as wide as the cells it lacks. */}
                {row.length < width && <td colSpan={width - row.length} />}
              </tr>
            ))}
          </tbody>
        )}
      </table>
    </div>
  );
}

function Inlines({ content, inLink = false }: { content: Inline[]; inLink?: boolean }) {
  return content.map((inline, at) => <InlineView key={at} inline={inline} inLink={inLink} />);
}

function InlineView({ inline, inLink }: { inline: Inline; inLink: boolean }): ReactNode {
  switch (inline.kind) {
    case "text":
      return written(inline.text);
    case "code":
      return <code className="markdown-code-span">{written(inline.text)}</code>;
    case "html":
      return (
        <code className="markdown-code-span markdown-html" title="HTML, shown as it is written">
          {written(inline.text)}
        </code>
      );
    case "break":
      return <br />;
    case "emphasis":
      return (
        <em>
          <Inlines content={inline.content} inLink={inLink} />
        </em>
      );
    case "strong":
      return (
        <strong>
          <Inlines content={inline.content} inLink={inLink} />
        </strong>
      );
    case "struck":
      return (
        <del>
          <Inlines content={inline.content} inLink={inLink} />
        </del>
      );
    case "link":
      return <LinkView address={inline.address} content={inline.content} inLink={inLink} />;
    case "image":
      return <ImageView address={inline.address} description={plain(inline.content)} inLink={inLink} />;
  }
}

/**
 * A link. One the Go side would open is drawn with the host it goes to beside
 * its text, unless its text is the address itself with that host as the
 * browser reads it (showsHost), and its whole address
 * shows when the pointer rests on it, so a text cannot pass for another
 * address. Any other link is its text, followed by its address as text.
 *
 * A link inside another is drawn as its text: the reading makes none, and a
 * click on one would also reach the link around it and open two addresses.
 */
function LinkView({ address, content, inLink }: { address: string; content: Inline[]; inLink: boolean }) {
  if (inLink) {
    return <Inlines content={content} inLink />;
  }
  const url = openable(address);
  const text = plain(content);
  if (url === null) {
    return (
      <span className="markdown-refused" title="This address is not opened from the window">
        <Inlines content={content} inLink />
        {text !== address && <span className="markdown-address"> ({written(address)})</span>}
      </span>
    );
  }
  return (
    <Opener url={url}>
      <span className="markdown-link-text">
        <Inlines content={content} inLink />
      </span>
      {showsHost(text, address, url) && (
        <>
          {" "}
          <span className="markdown-address">({url.host})</span>
        </>
      )}
    </Opener>
  );
}

/**
 * An image, which is never loaded: its description is drawn in its place,
 * and opens the image in the system browser when its address may be opened
 * and it is not already inside a link.
 */
function ImageView({ address, description, inLink }: { address: string; description: string; inLink: boolean }) {
  const label = <span className="markdown-image">{written(description === "" ? "image" : description)}</span>;
  const url = inLink ? null : openable(address);
  if (url === null) {
    return label;
  }
  return (
    <Opener url={url}>
      <span className="markdown-link-text">{label}</span>{" "}
      <span className="markdown-address">({url.host})</span>
    </Opener>
  );
}

/**
 * What opens an address in the system browser. It has no href, so the
 * webview has nothing it could follow even if the page's own guard
 * (keepTheWindowInTheApp in security.ts) were not there: a click or Enter
 * asks the Go side to open the address, which checks it again.
 */
function Opener({ url, children }: { url: URL; children: ReactNode }) {
  const core = useCore();
  const open = () => {
    core.openExternal(url.href).catch(() => {
      // The Go side has logged why the address was not opened.
    });
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === "Enter") {
      event.preventDefault();
      open();
    }
  };
  return (
    <a className="markdown-link" role="link" tabIndex={0} title={url.href} onClick={open} onKeyDown={onKeyDown}>
      {children}
    </a>
  );
}
