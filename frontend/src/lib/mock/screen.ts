/** Which picture a screen has, by its share's id. Our own have the first. */
export const kindOf = (id: string) => ["s-tomasz-screen0", "s-bex-screen0"].indexOf(id) + 1;

/** Draws something that reads as a shared screen, 1280 by 720: an editor, a level, a table. */
export function drawScreen(g: CanvasRenderingContext2D, kind: number, frame: number) {
  const w = 1280;
  const h = 720;
  if (kind === 0) {
    g.fillStyle = "#16181d";
    g.fillRect(0, 0, w, h);
    g.fillStyle = "#1d2027";
    g.fillRect(0, 0, 220, h);
    g.font = "20px ui-monospace, monospace";
    for (let i = 0; i < 26; i++) {
      const indent = [0, 1, 1, 2, 2, 1, 0][i % 7] * 32;
      const length = 120 + ((i * 97) % 420);
      g.fillStyle = ["#7aa2f7", "#9ece6a", "#c0caf5", "#e0af68", "#bb9af7"][i % 5];
      g.globalAlpha = 0.75;
      g.fillRect(260 + indent, 30 + i * 26, length * (i === 12 ? (frame % 60) / 60 : 1), 10);
      g.globalAlpha = 0.35;
      if (i < 18) g.fillRect(24 + (i % 3) * 14, 36 + i * 30, 70 + ((i * 41) % 80), 9);
    }
    g.globalAlpha = 1;
  } else if (kind === 1) {
    const sky = g.createLinearGradient(0, 0, 0, h);
    sky.addColorStop(0, "#243b55");
    sky.addColorStop(1, "#c79081");
    g.fillStyle = sky;
    g.fillRect(0, 0, w, h);
    for (let layer = 0; layer < 3; layer++) {
      g.fillStyle = ["#39506b", "#2a3a50", "#162030"][layer];
      g.beginPath();
      g.moveTo(0, h);
      for (let x = 0; x <= w; x += 20) {
        const t = (x + frame * (layer + 1) * 1.5) / (190 - layer * 40);
        g.lineTo(x, 380 + layer * 90 + Math.sin(t) * 46 + Math.sin(t * 2.3) * 18);
      }
      g.lineTo(w, h);
      g.fill();
    }
    g.fillStyle = "#f8fafc";
    g.fillRect(620, 470 + Math.sin(frame / 8) * 30, 34, 46);
  } else {
    g.fillStyle = "#f7f7f5";
    g.fillRect(0, 0, w, h);
    g.fillStyle = "#2f3437";
    g.font = "600 34px sans-serif";
    g.fillText("Test results", 70, 90);
    for (let i = 0; i < 11; i++) {
      g.fillStyle = i % 2 ? "#ffffff" : "#eeeeea";
      g.fillRect(70, 130 + i * 48, w - 140, 48);
      g.fillStyle = i === Math.floor(frame / 20) % 11 ? "#d9a441" : "#3f9c6a";
      g.fillRect(90, 146 + i * 48, 16, 16);
      g.fillStyle = "#8a8f93";
      g.fillRect(130, 149 + i * 48, 180 + ((i * 83) % 300), 10);
      g.fillRect(w - 200, 149 + i * 48, 70, 10);
    }
  }
}
