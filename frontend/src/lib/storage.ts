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

export function save(key: string, value: unknown) {
  try {
    localStorage.setItem(prefix + key, JSON.stringify(value));
  } catch {
    // Losing a preference is not worth interrupting anyone for.
  }
}
