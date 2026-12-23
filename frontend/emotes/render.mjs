// Makes the moving emotes from the drawings in this folder: node emotes/render.mjs [name …]
// They ship as WebP, because the Mac's web view keeps moving an SVG that nobody sees.
// Needs img2webp, which comes with the webp tools.
import { chromium } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const HEIGHT = 128;

const here = import.meta.dirname;
const names = process.argv.slice(2);
if (!names.length)
  names.push(...readdirSync(here).flatMap((f) => (f.endsWith(".svg") ? f.slice(0, -4) : [])));

const temp = mkdtempSync(join(tmpdir(), "emotes-"));
const browser = await chromium.launch();
const page = await browser.newPage({
  viewport: { width: 600, height: 128 },
  deviceScaleFactor: HEIGHT / 128,
});

for (const name of names) {
  await page.setContent(
    `<style>body{margin:0}svg{display:block}</style>${readFileSync(join(here, `${name}.svg`), "utf8")}`,
  );
  // Everything in a drawing jumps from step to step, in one cycle that all its parts share.
  const { width, steps, cycle } = await page.evaluate(() => {
    const moving = document.getAnimations();
    const cycle = moving[0].effect.getTiming().duration;
    const steps = new Set([0]);
    for (const m of moving) {
      if (m.effect.getTiming().duration !== cycle) throw new Error("more than one cycle");
      for (const k of m.effect.getKeyframes()) steps.add(Math.round(k.computedOffset * cycle));
    }
    steps.delete(cycle);
    return {
      width: document.querySelector("svg").width.baseVal.value,
      steps: [...steps].sort((a, b) => a - b),
      cycle,
    };
  });

  const frames = [];
  for (const [i, start] of steps.entries()) {
    const time = (steps[i + 1] ?? cycle) - start;
    await page.evaluate(
      (at) => {
        for (const m of document.getAnimations()) {
          m.pause();
          m.currentTime = at;
        }
      },
      start + time / 2,
    );
    const file = join(temp, `${name}-${i}.png`);
    writeFileSync(
      file,
      await page.screenshot({ clip: { x: 0, y: 0, width, height: 128 }, omitBackground: true }),
    );
    frames.push("-d", String(time), file);
  }
  const out = join(here, "../src/assets/emotes", `${name}.webp`);
  const settings = ["-lossy", "-sharp_yuv", "-q", "90", "-m", "6"];
  execFileSync("img2webp", ["-loop", "0", "-min_size", ...settings, ...frames, "-o", out], {
    stdio: "pipe",
  });
  console.log(`${name}: ${steps.length} frames, ${cycle} ms`);
}

await browser.close();
rmSync(temp, { recursive: true });
