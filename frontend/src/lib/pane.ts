import { getContext, setContext } from "svelte";
import { app, type Pane } from "./app.svelte";

const key = Symbol("pane");

/** Tells the components inside which pane they're in. */
export const providePane = (pane: Pane) => setContext(key, pane);

/** The pane a component is in, if it's in one. */
export const inPane = () => getContext<Pane | undefined>(key);

/** The pane a component is in, or outside of panes the active one. */
export const usePane = (): Pane => inPane() ?? app.pane;
