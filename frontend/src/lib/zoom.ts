export interface Size {
  width: number;
  height: number;
}

/** From the middle of the view, in pixels. */
export interface Point {
  x: number;
  y: number;
}

/** How a picture is shown: how much larger than when it fits, and how far it is moved. */
export interface View extends Point {
  scale: number;
}

export const whole: View = { scale: 1, x: 0, y: 0 };
const middle: Point = { x: 0, y: 0 };

const between = (least: number, value: number, most: number) =>
  Math.min(most, Math.max(least, value));

/** The arithmetic of enlarging a picture in the room there is for it. */
export class Zoom {
  /** The picture when it fits: scaled down if it has to be, never up. */
  readonly #fitted: Size;
  readonly #room: Size;
  readonly #most: number;
  /** How large a double click makes it. */
  readonly #close: number;

  constructor(picture: Size, room: Size) {
    const scale = Math.min(1, room.width / picture.width, room.height / picture.height);
    this.#fitted = { width: picture.width * scale, height: picture.height * scale };
    this.#room = room;
    this.#most = Math.max(8, 2 / scale);
    this.#close = between(2, 1 / scale, 4);
  }

  size({ scale }: View): Size {
    return { width: this.#fitted.width * scale, height: this.#fitted.height * scale };
  }

  /** The part of the window that the picture takes. It grows along until there's no more room. */
  frame(view: View): Size {
    const { width, height } = this.size(view);
    return {
      width: Math.min(width, this.#room.width),
      height: Math.min(height, this.#room.height),
    };
  }

  /** The nearest view that has a sensible size, and leaves no gap next to the picture. */
  keep(view: View): View {
    const scale = between(1, view.scale, this.#most);
    const size = this.size({ ...view, scale });
    const frame = this.frame({ ...view, scale });
    const across = (size.width - frame.width) / 2;
    const down = (size.height - frame.height) / 2;
    return { scale, x: between(-across, view.x, across), y: between(-down, view.y, down) };
  }

  /** Changes the size, while what is at a point stays there. */
  to(view: View, scale: number, at = middle): View {
    const to = between(1, scale, this.#most);
    const by = to / view.scale;
    return this.keep({
      scale: to,
      x: at.x - (at.x - view.x) * by,
      y: at.y - (at.y - view.y) * by,
    });
  }

  move(view: View, x: number, y: number): View {
    return this.keep({ ...view, x: view.x + x, y: view.y + y });
  }

  /** Between all of it and a closer look. */
  toggle(view: View, at: Point): View {
    return view.scale > 1 ? whole : this.to(view, this.#close, at);
  }
}

/** How much a turn of the wheel enlarges. A pinch comes as one with Ctrl, in smaller steps. */
export const wheeled = ({ deltaY, ctrlKey }: { deltaY: number; ctrlKey: boolean }) =>
  Math.exp(between(-0.25, -deltaY * (ctrlKey ? 0.01 : 0.002), 0.25));
