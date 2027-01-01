import { highlight } from "./highlight";
import type { Block, Inline } from "./markdown";

const marksIn = (nodes: Inline[]): number =>
  nodes.reduce((sum, node) => {
    if (node.type === "text") return sum;
    return sum + 1 + ("children" in node ? marksIn(node.children) : 0);
  }, 0);

/** How many lines and marks there are to show. Each takes the page a moment, and some memory. */
export function partsOf(blocks: Block[]): number {
  return blocks.reduce((sum, block) => {
    if (block.type === "plain") return sum + 1;
    // The box around each takes as much as ten.
    if (block.type === "invite") return sum + 10;
    if (block.type === "code") return sum + 10 + highlight(block.text, block.language).length;
    if (block.type === "heading") return sum + 1 + marksIn(block.children);
    const lines = block.type === "list" ? block.items : block.lines;
    return lines.reduce((sum, line) => sum + 1 + marksIn(line), sum);
  }, 0);
}
