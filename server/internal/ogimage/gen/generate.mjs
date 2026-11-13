// Renders internal/ogimage/assets/*.png: a 1200×630 link-preview card per
// OAuth provider (light background, a big icon centered, Ziz's own mark in
// the bottom-right corner — the same idea as a folk.com card in iMessage).
// Node + Playwright, not part of the Go build; the Go side only embeds the
// resulting PNGs (see ../embed.go).
//
// Regenerate after changing a source SVG or this script:
//   cd internal/ogimage/gen && npm install && npm run generate
import { chromium } from "playwright";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const srcDir = join(here, "..", "src");
const assetsDir = join(here, "..", "assets");
const onestPath = join(here, "..", "..", "sites", "templates", "fonts", "onest.woff2");

const WIDTH = 1200;
const HEIGHT = 630;
const BG = "#f5f5fb"; // frontend --bg (light card variant, folk.com style)
const INK = "#15142a"; // frontend --ink

// Ziz's own mark (frontend/components/pixel-mark.tsx), not a third-party
// icon — kept inline here rather than in src/ since there is no license to
// track for it.
const zizMarkSvg = `<svg viewBox="0 0 32 32" xmlns="http://www.w3.org/2000/svg" fill="none">
  <path d="M8 4h16v4h4v16h-4v4H8v-4H4V8h4V4Z" fill="currentColor"/>
  <path d="M8 8h16v16H8V8Z" fill="#13111a"/>
  <path d="M10 10h4v6h-4v-6Zm8 0h4v6h-4v-6Z" fill="currentColor"/>
  <path d="M12 20h8v2h-8v-2Z" fill="currentColor"/>
  <path d="M2 14h2v4H2v-4Zm26 0h2v4h-2v-4Z" fill="currentColor"/>
</svg>`;

function readSrc(name) {
  return readFileSync(join(srcDir, name), "utf8");
}

// Strips the <title> Simple Icons embeds (we don't want a tooltip on a
// screenshot) and sets the brand's single fill color on the logo path.
function brandIcon(svg, color) {
  return svg.replace(/<title>.*?<\/title>/, "").replace("<svg ", `<svg fill="${color}" `);
}

// Lucide icons already draw with stroke="currentColor"; CSS sets the color.
function strokeIcon(svg) {
  return svg;
}

const providers = {
  google: { icon: brandIcon(readSrc("google.svg"), "#4285F4"), color: INK },
  github: { icon: brandIcon(readSrc("github.svg"), "#181717"), color: INK },
  mcp: { icon: strokeIcon(readSrc("link.svg")), color: INK },
  bank: { icon: strokeIcon(readSrc("landmark.svg")), color: INK },
};

function pageHTML(iconSvg, iconColor) {
  return `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<style>
@font-face {
  font-family: "Onest";
  src: url("file://${onestPath}") format("woff2");
  font-weight: 700;
}
html, body { margin: 0; padding: 0; }
.card {
  width: ${WIDTH}px;
  height: ${HEIGHT}px;
  background: ${BG};
  position: relative;
  font-family: "Onest", sans-serif;
}
.icon {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  color: ${iconColor};
}
.icon svg { width: 240px; height: 240px; }
.mark {
  position: absolute;
  right: 56px;
  bottom: 56px;
  height: 56px;
  display: flex;
  align-items: center;
  gap: 16px;
}
.word { font-weight: 700; font-size: 28px; color: ${INK}; letter-spacing: -0.02em; }
.chip {
  width: 56px;
  height: 56px;
  border-radius: 14px;
  background: ${INK};
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
}
.chip svg { width: 32px; height: 32px; }
</style>
</head>
<body>
<div class="card">
  <div class="icon">${iconSvg}</div>
  <div class="mark">
    <span class="word">Ziz</span>
    <span class="chip">${zizMarkSvg}</span>
  </div>
</div>
</body>
</html>`;
}

async function main() {
  mkdirSync(assetsDir, { recursive: true });
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: WIDTH, height: HEIGHT } });
  for (const [name, { icon, color }] of Object.entries(providers)) {
    await page.setContent(pageHTML(icon, color));
    await page.evaluate(() => document.fonts.ready);
    const card = page.locator(".card");
    const png = await card.screenshot({ type: "png" });
    const path = join(assetsDir, `${name}.png`);
    writeFileSync(path, png);
    console.log(`${path}: ${png.length} bytes`);
  }
  await browser.close();
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
