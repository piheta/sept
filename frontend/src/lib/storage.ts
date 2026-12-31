const prefix = "sept:";

/** UI preferences only. Anything worth keeping belongs in the backend. */
export function load<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(prefix + key);
    return raw === null ? fallback : (JSON.parse(raw) as T);
  } catch {
    return fallback;
  }
}

/** Calls back when another window of ours saves something else. */
export function onsaved<T>(key: string, use: (value: T) => void) {
  addEventListener("storage", (e) => {
    if (e.key === prefix + key && e.newValue !== null) use(JSON.parse(e.newValue) as T);
  });
}

/** What is saved under keys that begin with this. */
export const saved = (start: string) =>
  Object.keys(localStorage)
    .filter((key) => key.startsWith(prefix + start))
    .map((key) => key.slice(prefix.length));

export const forget = (key: string) => localStorage.removeItem(prefix + key);

export function save(key: string, value: unknown) {
  try {
    localStorage.setItem(prefix + key, JSON.stringify(value));
  } catch {
    // Losing a preference is not worth interrupting anyone for.
  }
}
