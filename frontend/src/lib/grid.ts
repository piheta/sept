/** Largest tiles of the given ratio that fit `count` times in a box. */
export function fit(count: number, width: number, height: number, gap: number, ratio: number) {
  let best = { columns: 1, width: 0, height: 0 };
  for (let columns = 1; columns <= count; columns++) {
    const rows = Math.ceil(count / columns);
    const w = Math.min(
      (width - gap * (columns - 1)) / columns,
      ((height - gap * (rows - 1)) / rows) * ratio,
    );
    if (w > best.width) best = { columns, width: w, height: w / ratio };
  }
  return {
    ...best,
    width: Math.max(0, Math.floor(best.width)),
    height: Math.max(0, Math.floor(best.height)),
  };
}
