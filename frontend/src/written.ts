// How a character that would change the way a text reads is written out.

const named = new Map<number, string>([
  [0x07, "\\a"],
  [0x08, "\\b"],
  [0x0b, "\\v"],
  [0x0c, "\\f"],
  [0x0d, "\\r"],
]);

/**
 * Whether a character acts on the text around it instead of being read: a
 * control character, or one that changes the direction the text after it is
 * read in. A tab and a line feed are left to whoever lays the text out.
 */
function acts(code: number): boolean {
  if (code < 0x20) {
    return code !== 0x09 && code !== 0x0a;
  }
  if (code < 0x7f) {
    return false;
  }
  return (
    code <= 0x9f ||
    code === 0x061c ||
    code === 0x200e ||
    code === 0x200f ||
    (code >= 0x202a && code <= 0x202e) ||
    code === 0x2028 ||
    code === 0x2029 ||
    (code >= 0x2066 && code <= 0x2069)
  );
}

function writtenOut(code: number): string {
  const name = named.get(code);
  if (name !== undefined) {
    return name;
  }
  return code < 0x80 ? "\\x" + code.toString(16).padStart(2, "0") : "\\u" + code.toString(16).padStart(4, "0");
}

/**
 * A text from outside, with every character that acts on the text around it
 * written the way the command-line program prints it, such as \x1b and
 * \u202e, so the text is shown as it was typed and does nothing: a direction
 * override cannot make one address read as another, and nothing is hidden.
 *
 * Letters of every script, signs and emoji are left alone.
 */
export function written(text: string): string {
  let out = "";
  let kept = 0;
  for (let at = 0; at < text.length; at++) {
    const code = text.charCodeAt(at);
    if (acts(code)) {
      out += text.slice(kept, at) + writtenOut(code);
      kept = at + 1;
    }
  }
  return kept === 0 ? text : out + text.slice(kept);
}
