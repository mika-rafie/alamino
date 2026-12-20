// The HTML the CommonMark specification writes for a tree, for the tests that
// compare the reading of Markdown with the specification's own examples. It
// is a text a test compares and nothing draws.
import type { Block, Inline } from "../markdownTree";

function escaped(text: string): string {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
}

/** An address as the specification's examples write it, with what is not ASCII as percent escapes. */
function address(text: string): string {
  try {
    return escaped(encodeURI(text).replace(/%25([0-9a-fA-F]{2})/g, "%$1"));
  } catch {
    return escaped(text);
  }
}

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

function inlines(content: Inline[]): string {
  return content
    .map((inline) => {
      switch (inline.kind) {
        case "text":
          return escaped(inline.text);
        case "code":
          return `<code>${escaped(inline.text)}</code>`;
        case "html":
          // The specification passes raw HTML on as it is, which shows
          // whether it was found where the specification finds it.
          return inline.text;
        case "break":
          return "<br />\n";
        case "emphasis":
          return `<em>${inlines(inline.content)}</em>`;
        case "strong":
          return `<strong>${inlines(inline.content)}</strong>`;
        case "struck":
          return `<del>${inlines(inline.content)}</del>`;
        case "link": {
          const title = inline.title === "" ? "" : ` title="${escaped(inline.title)}"`;
          return `<a href="${address(inline.address)}"${title}>${inlines(inline.content)}</a>`;
        }
        case "image": {
          const title = inline.title === "" ? "" : ` title="${escaped(inline.title)}"`;
          return `<img src="${address(inline.address)}" alt="${escaped(plain(inline.content))}"${title} />`;
        }
      }
    })
    .join("");
}

class Writer {
  out = "";

  /** Starts a new line unless the text is at the start of one. */
  line(): void {
    if (this.out !== "" && !this.out.endsWith("\n")) {
      this.out += "\n";
    }
  }

  blocks(blocks: Block[], tight: boolean): void {
    for (const block of blocks) {
      switch (block.kind) {
        case "paragraph":
          if (tight) {
            this.out += inlines(block.content);
          } else {
            this.line();
            this.out += `<p>${inlines(block.content)}</p>`;
            this.line();
          }
          break;
        case "heading":
          this.line();
          this.out += `<h${String(block.level)}>${inlines(block.content)}</h${String(block.level)}>`;
          this.line();
          break;
        case "code":
          this.line();
          this.out += `<pre><code>${escaped(block.text)}</code></pre>`;
          this.line();
          break;
        case "html":
          this.line();
          this.out += block.text;
          this.line();
          break;
        case "rule":
          this.line();
          this.out += "<hr />";
          this.line();
          break;
        case "quote":
          this.line();
          this.out += "<blockquote>\n";
          this.blocks(block.blocks, false);
          this.line();
          this.out += "</blockquote>";
          this.line();
          break;
        case "list": {
          const tag = block.ordered ? "ol" : "ul";
          this.line();
          this.out += block.ordered && block.start !== 1 ? `<ol start="${String(block.start)}">\n` : `<${tag}>\n`;
          for (const item of block.items) {
            this.out += "<li>";
            this.blocks(item.blocks, block.tight);
            this.out += "</li>\n";
          }
          this.out += `</${tag}>`;
          this.line();
          break;
        }
        case "table":
          // Tables are GitHub's, and the specification has no example of one.
          break;
      }
    }
  }
}

/** A tree as the HTML of the CommonMark specification. */
export function specHtml(blocks: Block[]): string {
  const writer = new Writer();
  writer.blocks(blocks, false);
  return writer.out;
}
