// The examples of the CommonMark specification, which the package reads from
// its own copy of the specification.
declare module "commonmark-spec" {
  export interface Example {
    markdown: string;
    html: string;
    section: string;
    number: number;
  }
  export const tests: Example[];
  export const text: string;
}
