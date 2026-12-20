// The elements Markdown.tsx draws, and the attributes each may carry, for the
// tests of Markdown.tsx and the window check. Nothing else may appear in what
// it draws, whatever the text.

const allowed = new Map<string, string[]>([
  ["div", ["class"]],
  ["h1", ["class"]],
  ["h2", ["class"]],
  ["h3", ["class"]],
  ["h4", ["class"]],
  ["h5", ["class"]],
  ["h6", ["class"]],
  ["p", []],
  ["em", []],
  ["strong", []],
  ["del", []],
  ["br", []],
  ["hr", []],
  ["blockquote", []],
  ["ul", []],
  ["ol", ["start"]],
  ["li", ["class"]],
  ["pre", ["class", "title"]],
  ["code", ["class", "title"]],
  ["span", ["class", "title", "role", "aria-label"]],
  ["a", ["class", "role", "tabindex", "title"]],
  ["table", []],
  ["thead", []],
  ["tbody", []],
  ["tr", []],
  ["th", ["class"]],
  ["td", ["class", "colspan"]],
]);

/** Every element and attribute in root, root included, that is not on the allow list. */
export function outsideTheAllowList(root: Element): string[] {
  const found: string[] = [];
  for (const element of [root, ...root.querySelectorAll("*")]) {
    const name = element.tagName.toLowerCase();
    const attributes = allowed.get(name);
    if (attributes === undefined) {
      found.push(`<${name}>`);
      continue;
    }
    for (const attribute of element.getAttributeNames()) {
      if (!attributes.includes(attribute)) {
        found.push(`<${name} ${attribute}>`);
      }
    }
  }
  return found;
}
