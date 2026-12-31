import { isMac, isWindows } from "./platform";
import type { Place } from "./types";

const { searchParams } = new URL(location.href);
const [server, channel] = [searchParams.get("server"), searchParams.get("channel")];

/**
 * The chat that this window is for, if it isn't the main one. Then it only does what is about that
 * chat: the call, updates, the number on the icon and so on are up to the main window.
 */
export const own: Place | null = server && channel ? { server, channel } : null;

/**
 * Whether this window has no title bar, as that of a chat on a Mac and on Windows. The header of
 * the chat is its handle then: that moves the window, and has the button that closes it. Linux
 * draws a title bar of its own.
 */
export const handle = !!own && (isMac || isWindows);
