/** What went wrong, as a sentence for people. */
export function reason(err: unknown): string {
  const text = err instanceof Error ? err.message : String(err);
  // Some failures, such as a lost connection to Go, carry no message at all.
  if (!text.trim()) return "Something went wrong.";
  return text.charAt(0).toUpperCase() + text.slice(1);
}
