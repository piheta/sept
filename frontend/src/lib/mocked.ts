/** `?mock` runs the UI on invented data in a plain browser. Development only. */
export const mocked = import.meta.env.DEV && new URLSearchParams(location.search).has("mock");
