const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
const day = new Intl.DateTimeFormat(undefined, { weekday: "long", day: "numeric", month: "long" });
const dayYear = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "long",
  year: "numeric",
});
const short = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" });
const weekday = new Intl.DateTimeFormat(undefined, { weekday: "long" });
const monthOnly = new Intl.DateTimeFormat(undefined, { month: "short" });
const monthYear = new Intl.DateTimeFormat(undefined, { month: "long", year: "numeric" });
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

export const monthOf = (ms: number) => monthYear.format(ms);
export const shortMonthOf = (date: Date) => monthOnly.format(date);

/** Whether a plan says a time, and not only a day. */
export const timed = (start: string) => start.includes("T");

/** When a plan starts here. A day is the same one everywhere, and a time the same moment. */
export const startOf = (start: string) => new Date(timed(start) ? start : `${start}T00:00`);

/** When something is, for beside its date: "Tomorrow at 20:00" or "Friday to Sunday". */
export function whenIs({ start, end }: { start: string; end: string }, now: number): string {
  const first = startOf(start);
  /** How many days it is from one to the other. Not all of them have 24 hours. */
  const days = (from: Date, to: Date) =>
    Math.round((new Date(to).setHours(0, 0, 0, 0) - new Date(from).setHours(0, 0, 0, 0)) / DAY);
  const until = days(new Date(now), first);
  const day = until === 0 ? "Today" : until === 1 ? "Tomorrow" : weekday.format(first);
  const time = timed(start) ? ` at ${timeOf(+first)}` : "";
  if (!end) return day + time;
  const last = startOf(end);
  return `${day}${time} to ${(days(first, last) < 7 ? weekday : short).format(last)}`;
}

/** How old something is that is never old, in minutes. */
export function agoOf(ms: number, now: number): string {
  const minutes = Math.floor((now - ms) / 60_000);
  return minutes < 1 ? "Just now" : `${minutes} min ago`;
}

/** "14:02" today, "3 Dec 14:02" otherwise. */
export function stamp(ms: number): string {
  return sameDay(ms, Date.now()) ? timeOf(ms) : `${short.format(ms)} ${timeOf(ms)}`;
}

/** "Today 14:02" or "3 December 2025 14:02", for what has no line with the day above it. */
export const longStamp = (ms: number) => `${dayLabel(ms)} ${timeOf(ms)}`;
