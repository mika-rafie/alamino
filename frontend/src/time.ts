// How the window writes a moment the Go side sent.
//
// The words of the window are English, so a moment is written in English too,
// in the time zone of the computer.

const language = "en";

const relative = new Intl.RelativeTimeFormat(language, { numeric: "auto" });
const full = new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" });

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 24 * 3600],
  ["month", 30 * 24 * 3600],
  ["week", 7 * 24 * 3600],
  ["day", 24 * 3600],
  ["hour", 3600],
  ["minute", 60],
];

/** A moment as a length of time from now, such as "3 hours ago". */
export function ago(moment: string, now: Date = new Date()): string {
  const seconds = (Date.parse(moment) - now.getTime()) / 1000;
  if (Number.isNaN(seconds)) {
    return moment;
  }
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) {
      return relative.format(Math.round(seconds / size), unit);
    }
  }
  return "just now";
}

/** A moment as a date and a time, such as "Dec 17, 2026, 9:41 AM". */
export function at(moment: string): string {
  const parsed = Date.parse(moment);
  return Number.isNaN(parsed) ? moment : full.format(parsed);
}
