import { mocked } from "./mocked";
import type { Backend, CallEngine } from "./types";

// Spelled out here so that production builds drop the mock modules entirely.
const [backendModule, callModule] =
  import.meta.env.DEV && mocked
    ? await Promise.all([import("./mock/backend"), import("./mock/call.svelte")])
    : await Promise.all([import("./backend"), import("./call.svelte")]);

export const backend: Backend = backendModule.backend;
export const call: CallEngine = callModule.call;
