/**
 * Attachment that gives an element focus when it appears. Dialogs and popovers
 * open after their content is attached, and then look for the attribute.
 */
export function autofocus(node: HTMLElement) {
  node.toggleAttribute("autofocus", true);
  node.focus({ preventScroll: true });
}
