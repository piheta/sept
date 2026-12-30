import { afterAll, beforeAll, expect, test } from "bun:test";
import {
  agoOf,
  columnOf,
  daysOf,
  longStamp,
  movedBy,
  startOf,
  timeFrom,
  timeOf,
  weekdays,
  whenIs,
} from "../src/lib/time";

// It has the zone of this computer, like that of time.ts.
const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });

// West of Greenwich, where a day that's read as UTC is the one before.
const zone = process.env.TZ;
beforeAll(() => void (process.env.TZ = "America/New_York"));
afterAll(() => void (process.env.TZ = zone));

const named = (day: string, look: Intl.DateTimeFormatOptions) =>
  new Date(`${day}T12:00`).toLocaleDateString(undefined, look);
const weekday = (day: string) => named(day, { weekday: "long" });

test("a plan says when it is, beside its date", () => {
  const now = +new Date(2027, 2, 12, 23, 30); // a Friday
  const when = (start: string, end = "") => whenIs({ start, end }, now);
  expect(when("2027-03-12")).toBe("Today");
  expect(when("2027-03-13")).toBe("Tomorrow"); // in half an hour
  expect(when("2027-03-14")).toBe(weekday("2027-03-14"));
  const evening = new Date(2027, 2, 13, 20);
  expect(timeOf(+evening)).toBe(clock.format(evening)); // like "8:00 PM", without a zero before it
  expect(when(evening.toISOString())).toBe(`Tomorrow at ${timeOf(+evening)}`);
  expect(when(evening.toISOString(), "2027-03-14")).toBe(
    `Tomorrow at ${timeOf(+evening)} to ${weekday("2027-03-14")}`,
  );
  expect(when("2027-03-19", "2027-03-21")).toBe(
    `${weekday("2027-03-19")} to ${weekday("2027-03-21")}`,
  );
  // From one Friday to the next needs more than their names.
  expect(when("2027-03-19", "2027-03-26")).toBe(
    `${weekday("2027-03-19")} to ${named("2027-03-26", { day: "numeric", month: "short" })}`,
  );
});

test("a date names its day, and the year if it's another one", () => {
  const now = new Date();
  expect(longStamp(+now)).toBe(`Today ${timeOf(+now)}`);
  const before = new Date(now.getFullYear() - 1, 5, 9, 14, 30);
  expect(longStamp(+before)).toContain(String(before.getFullYear()));
  expect(longStamp(+before)).toEndWith(` ${timeOf(+before)}`);
});

test("days count right when the clocks change", () => {
  const saturday = +new Date(2027, 2, 13, 12); // the night after has an hour less
  expect(whenIs({ start: "2027-03-15", end: "" }, saturday)).toBe(weekday("2027-03-15"));
  expect(whenIs({ start: "2027-03-14", end: "" }, saturday)).toBe("Tomorrow");
});

test("a day is the same one everywhere, and a time the same moment", () => {
  expect(startOf("2027-01-16").getDate()).toBe(16);
  expect(startOf("2027-01-16T19:00:00.000Z").getHours()).toBe(14);
});

test("the picture of a screen says how old it is", () => {
  const ago = (seconds: number) => agoOf(1e12 - seconds * 1000, 1e12);
  expect(ago(59)).toBe("Just now");
  expect(ago(60)).toBe("1 min ago");
  expect(ago(299)).toBe("4 min ago");
  expect(ago(-30)).toBe("Just now"); // their clock is ahead of ours
});

test("a time can be typed in many ways", () => {
  const read: Record<string, string | undefined> = {
    "20:30": "20:30",
    "2030": "20:30",
    "20.30": "20:30",
    "20 30": "20:30",
    " 8 ": "08:00",
    "830": "08:30",
    "8:30 PM": "20:30",
    "8\u202fpm": "20:00",
    "8 p.m.": "20:00",
    "12am": "00:00",
    "12 pm": "12:00",
    "": "",
    "24": undefined,
    "13 pm": undefined,
    "0 am": undefined,
    "8:60": undefined,
    "20:": undefined,
    soon: undefined,
  };
  for (const [text, time] of Object.entries(read))
    expect([text, timeFrom(text)]).toEqual([text, time]);
});

test("a calendar has all days, each below its name", () => {
  const march = daysOf("2027-03-14"); // the clocks change in there
  expect([march.length, march[0], march[30]]).toEqual([31, "2027-03-01", "2027-03-31"]);
  expect(daysOf("2028-02-29")).toHaveLength(29);
  expect(weekdays).toHaveLength(7);
  for (const day of march)
    expect(weekdays[columnOf(day) - 1]).toBe(named(day, { weekday: "narrow" }));
  expect(columnOf("2027-03-08")).toBe(columnOf("2027-03-01"));
});

test("the arrow keys go to another day, also over the end of a month or year", () => {
  expect(movedBy("2026-12-31", 1)).toBe("2027-01-01");
  expect(movedBy("2027-03-14", -7)).toBe("2027-03-07");
  expect(movedBy("2027-03-13", 1)).toBe("2027-03-14");
  expect(movedBy("2027-01-31", 0, 1)).toBe("2027-02-28");
  expect(movedBy("2027-01-31", 0, -1)).toBe("2026-12-31");
});
