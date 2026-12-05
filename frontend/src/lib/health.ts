import type { CallStats } from "./types";

export type Level = "good" | "fair" | "poor";

const worst = (...levels: Level[]): Level =>
  levels.includes("poor") ? "poor" : levels.includes("fair") ? "fair" : "good";

/** Says in words how a call's connection is doing. */
export function judge({ rtt, loss, held }: CallStats) {
  // From about a quarter of a second, people start talking over each other.
  const delay: Level = rtt < 120 ? "good" : rtt < 250 ? "fair" : "poor";
  // Opus hides small gaps well.
  const lost: Level = loss < 2 ? "good" : loss < 8 ? "fair" : "poor";
  const level = worst(delay, lost, held ? "fair" : "good");
  const title = { good: "Good connection", fair: "Okay connection", poor: "Poor connection" }[
    level
  ];
  const advice =
    lost !== "good"
      ? "Some sound and video is getting lost, so it may cut out."
      : held === "upload"
        ? "Your upload is too slow for the screen you share, so others see it less sharp."
        : held === "computer"
          ? "This computer is too busy to share your screen in full quality."
          : delay !== "good"
            ? "There is a long delay, so people may talk over each other."
            : "";
  return { level, title, advice, delay, lost };
}

export const rate = (kbit: number) =>
  kbit >= 1000 ? `${(kbit / 1000).toFixed(1)} Mbit/s` : `${Math.round(kbit)} kbit/s`;
