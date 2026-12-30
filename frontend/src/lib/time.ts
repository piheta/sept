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

/** A day as 2027-01-16, like Swedish dates. */
export const isoDay = (date: Date) => date.toLocaleDateString("sv");

const near = new Intl.DateTimeFormat(undefined, {
  weekday: "short",
  day: "numeric",
  month: "short",
});
const far = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });
const wholeDay = new Intl.DateTimeFormat(undefined, { dateStyle: "full" });

/** "Fri, 31 Dec", or "31 Dec 2027" for what isn't about now. */
export function shortDayOf(day: string): string {
  const date = startOf(day);
  return (Math.abs(+date - Date.now()) < 300 * DAY ? near : far).format(date);
}
export const longDayOf = (day: string) => wholeDay.format(startOf(day));

/** The day that is so many days and months later. The 31st becomes the last one of a shorter month. */
export function movedBy(day: string, days: number, months = 0): string {
  const from = startOf(day);
  const last = new Date(from.getFullYear(), from.getMonth() + months + 1, 0).getDate();
  return isoDay(
    new Date(from.getFullYear(), from.getMonth() + months, Math.min(from.getDate(), last) + days),
  );
}

/** All days of the month that a day is in. */
export function daysOf(day: string): string[] {
  const from = startOf(day);
  const last = new Date(from.getFullYear(), from.getMonth() + 1, 0).getDate();
  return Array.from({ length: last }, (_, i) =>
    isoDay(new Date(from.getFullYear(), from.getMonth(), i + 1)),
  );
}

type Weeks = { firstDay: number };
const place = new Intl.Locale(clock.resolvedOptions().locale) as Intl.Locale & {
  getWeekInfo?: () => Weeks;
  weekInfo?: Weeks;
};
/** The day that weeks begin with here, from 0 for Sunday. */
const weekStart = ((place.getWeekInfo?.() ?? place.weekInfo)?.firstDay ?? 1) % 7;

/** In which column of a calendar a day is, from 1. */
export const columnOf = (day: string) => ((startOf(day).getDay() - weekStart + 7) % 7) + 1;

const initial = new Intl.DateTimeFormat(undefined, { weekday: "narrow" });
/** The names over a calendar's columns. The first of March 2026 is a Sunday. */
export const weekdays = Array.from({ length: 7 }, (_, i) =>
  initial.format(new Date(2026, 2, 1 + weekStart + i)),
);

/** A time such as 20:30 as people here write it. */
export const clockOf = (time: string) => timeOf(+new Date(`2026-03-01T${time}`));

/** Reads a time that someone typed, such as "20:30", "2030", "20.30", "8" or "8:30 pm". */
export function timeFrom(text: string): string | undefined {
  if (!text.trim()) return "";
  const parts = /^(\d{1,2})(?:[:. ]?(\d{2}))?\s*(?:([ap])\.?m?\.?)?$/i.exec(text.trim());
  if (!parts) return;
  let hour = +parts[1];
  const half = parts[3]?.toLowerCase();
  if (half && (hour < 1 || hour > 12)) return;
  if (half) hour = (hour % 12) + (half === "p" ? 12 : 0);
  if (hour > 23 || +(parts[2] ?? 0) > 59) return;
  return `${String(hour).padStart(2, "0")}:${parts[2] ?? "00"}`;
}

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
