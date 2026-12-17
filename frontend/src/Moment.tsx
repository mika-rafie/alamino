import { ago, at } from "./time";

/** A moment the Go side sent, as a length of time from now, with the date and time on hover. */
export function Moment({ moment }: { moment: string }) {
  return (
    <time dateTime={moment} title={at(moment)}>
      {ago(moment)}
    </time>
  );
}

/** A count and what it counts, such as "1 task" or "3 tasks". */
export function counted(count: number, one: string, many = `${one}s`): string {
  return `${String(count)} ${count === 1 ? one : many}`;
}
