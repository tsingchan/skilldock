// Compile the same Lucide Boxes glyph used in the sidebar for both native shells.
import { writeFileSync } from "node:fs";
import { Resvg } from "@resvg/resvg-js";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Boxes } from "lucide-react";

const root = new URL("../../", import.meta.url);
function render(size, template = false) {
  // At tray sizes the original 21/35 ratio leaves less than 9 px for all three boxes.
  const scale = template ? 0.8 : size <= 20 ? 0.84 : size <= 24 ? 0.77 : size <= 32 ? 0.66 : 0.6;
  const inset = 12 * (1 - scale);
  const background = template ? "" : '<rect width="24" height="24" rx="6.857" fill="#245744"/>';
  const glyph = renderToStaticMarkup(createElement(Boxes, {
    size: 24, color: template ? "#000" : "#f6fcf6", strokeWidth: size <= 24 ? 1.85 : 1.75,
  }));
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 24 24">
    ${background}<g transform="translate(${inset} ${inset}) scale(${scale})">${glyph}</g>
  </svg>`;
  return new Resvg(svg).render().asPng();
}

// A single ICO can hold PNG frames up to 256 px. Zero represents 256 in the directory.
const sizes = [16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256];
const header = Buffer.alloc(6 + sizes.length * 16);
header.writeUInt16LE(1, 2);
header.writeUInt16LE(sizes.length, 4);
let offset = header.length;
const frames = sizes.map((size, index) => {
  const png = render(size);
  const entry = 6 + 16 * index;
  header[entry] = header[entry + 1] = size % 256;
  header.writeUInt16LE(1, entry + 4);
  header.writeUInt16LE(32, entry + 6);
  header.writeUInt32LE(png.length, entry + 8);
  header.writeUInt32LE(offset, entry + 12);
  offset += png.length;
  return png;
});
writeFileSync(new URL("skilldock.ico", root), Buffer.concat([header, ...frames]));
writeFileSync(new URL("frontend/public/assets/skilldock.png", root), frames.at(-1));
writeFileSync(new URL("scripts/menu-template.png", root), render(48, true));
