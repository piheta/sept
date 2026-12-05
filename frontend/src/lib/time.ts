const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const day = new Intl.DateTimeFormat(undefined, { weekday: "long", day: "numeric", month: "long" });
const dayYear = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "long",
  year: "numeric",
});
const short = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" });
const full = new Intl.DateTimeFormat(undefined, { dateStyle: "full", timeStyle: "short" });

export const timeOf = (ms: number) => clock.format(ms);
/** Without AM or PM, for the narrow column beside a message. */
export const shortTimeOf = (ms: number) =>
  clock
    .formatToParts(ms)
    .filter((p) => p.type !== "dayPeriod")
    .map((p) => p.value)
    .join("")
    .trim();
export const fullDate = (ms: number) => full.format(ms);

export function sameDay(a: number, b: number): boolean {
  return new Date(a).toDateString() === new Date(b).toDateString();
}

const DAY = 86_400_000;

export function dayLabel(ms: number): string {
  const now = Date.now();
  if (sameDay(ms, now)) return "Today";
  if (sameDay(ms, now - DAY)) return "Yesterday";
  return new Date(ms).getFullYear() === new Date(now).getFullYear()
    ? day.format(ms)
    : dayYear.format(ms);
}

/** "14:02" today, "3 Dec 14:02" otherwise. */
export function stamp(ms: number): string {
  return sameDay(ms, Date.now()) ? timeOf(ms) : `${short.format(ms)} ${timeOf(ms)}`;
}
