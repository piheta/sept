/** Largest tiles of the given ratio that fit `count` times in a box. */
function fit(count: number, width: number, height: number, gap: number, ratio: number) {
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

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

const GAP = 8;
/** The strip's height, and how wide its tiles are. People share what screens leave. */
const STRIP = 72;
const SCREEN = 128;
const PERSON = { min: 64, max: 112 };

/**
 * Where the tiles of a call go: `big` ones as a grid, and a strip of small ones
 * below, first screens and then people. The strip can be wider than the view.
 */
export function arrange(
  big: number,
  screens: number,
  people: number,
  view: { width: number; height: number },
  ratio: number,
) {
  const small = screens + people;
  const room = view.height - (small ? STRIP + GAP : 0);
  const { columns, width, height } = fit(big, view.width, room, GAP, ratio);
  const rows = Math.ceil(big / columns);
  const top = (room - rows * height - (rows - 1) * GAP) / 2;
  const boxes: Box[] = [];
  for (let i = 0; i < big; i++) {
    const row = Math.floor(i / columns);
    const inRow = Math.min(columns, big - row * columns); // the last row is centered
    const left = (view.width - inRow * width - (inRow - 1) * GAP) / 2;
    boxes.push({
      x: Math.round(left + (i % columns) * (width + GAP)),
      y: Math.round(top + row * (height + GAP)),
      width,
      height,
    });
  }

  const left = view.width - screens * SCREEN - (small - 1) * GAP;
  const person = Math.floor(Math.max(PERSON.min, Math.min(PERSON.max, left / (people || 1))));
  const strip = screens * SCREEN + people * person + (small - 1) * GAP;
  let x = Math.max(0, Math.round((view.width - strip) / 2));
  for (let i = 0; i < small; i++) {
    const width = i < screens ? SCREEN : person;
    boxes.push({ x, y: view.height - STRIP, width, height: STRIP });
    x += width + GAP;
  }
  return { boxes, width: small ? Math.max(view.width, strip) : view.width };
}
