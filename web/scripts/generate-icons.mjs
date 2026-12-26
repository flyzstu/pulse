// Generates PWA/app icons without external dependencies.
// Renders the Pulse mark (rounded tile + white pulse waveform) into PNG buffers
// using a distance-field rasterizer and Node's built-in zlib for PNG encoding.
import { deflateSync } from "node:zlib";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const outDir = resolve(root, "public", "icons");

// --- PNG encoding -----------------------------------------------------------

const CRC_TABLE = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
  const out = Buffer.alloc(8 + data.length + 4);
  out.writeUInt32BE(data.length, 0);
  out.write(type, 4, "ascii");
  data.copy(out, 8);
  out.writeUInt32BE(crc32(out.subarray(4, 8 + data.length)), 8 + data.length);
  return out;
}

function encodePng(width, height, rgba) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // color type RGBA
  const raw = Buffer.alloc((width * 4 + 1) * height);
  for (let y = 0; y < height; y++) {
    raw[y * (width * 4 + 1)] = 0; // filter: none
    rgba.copy(raw, y * (width * 4 + 1) + 1, y * width * 4, (y + 1) * width * 4);
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw, { level: 9 })),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

// --- Rasterizer --------------------------------------------------------------

const PULSE = [
  [0.18, 0.5],
  [0.34, 0.5],
  [0.42, 0.3],
  [0.52, 0.72],
  [0.6, 0.5],
  [0.84, 0.5],
];

function distToSeg(px, py, ax, ay, bx, by) {
  const dx = bx - ax;
  const dy = by - ay;
  const lenSq = dx * dx + dy * dy;
  const t = lenSq === 0 ? 0 : Math.max(0, Math.min(1, ((px - ax) * dx + (py - ay) * dy) / lenSq));
  const cx = ax + t * dx;
  const cy = ay + t * dy;
  return Math.hypot(px - cx, py - cy);
}

function distToPulse(x, y) {
  let d = Infinity;
  for (let i = 0; i < PULSE.length - 1; i++) {
    d = Math.min(d, distToSeg(x, y, PULSE[i][0], PULSE[i][1], PULSE[i + 1][0], PULSE[i + 1][1]));
  }
  return d;
}

function roundedRectDist(x, y, w, h, r) {
  // Signed distance: negative inside, positive outside.
  const qx = Math.max(Math.abs(x - w / 2) - (w / 2 - r), 0);
  const qy = Math.max(Math.abs(y - h / 2) - (h / 2 - r), 0);
  return Math.hypot(qx, qy) - r;
}

function lerp(a, b, t) {
  return a + (b - a) * t;
}

function render(size, { maskable = false } = {}) {
  const SS = 3; // supersampling
  const buf = Buffer.alloc(size * size * 4);
  const tile = maskable ? size : size; // glyph safe zone
  const inset = maskable ? size * 0.12 : size * 0; // maskable keeps glyph in 80% safe zone
  const gs = tile - inset * 2;
  const radius = maskable ? 0 : size * 0.225;
  const stroke = 0.085; // in normalized glyph units
  const top = [62, 128, 238]; // #3e80ee
  const bottom = [46, 105, 222]; // #2e69de
  for (let py = 0; py < size; py++) {
    for (let px = 0; px < size; px++) {
      let bgCov = 0;
      let glyphCov = 0;
      for (let sy = 0; sy < SS; sy++) {
        for (let sx = 0; sx < SS; sx++) {
          const x = px + (sx + 0.5) / SS;
          const y = py + (sy + 0.5) / SS;
          const tileCov = radius === 0 ? x >= 0 && y >= 0 : roundedRectDist(x, y, size, size, radius) <= 0.5;
          if (tileCov) {
            bgCov += 1 / (SS * SS);
            const gx = (x - inset) / gs;
            const gy = (y - inset) / gs;
            if (gx >= 0 && gx <= 1 && gy >= 0 && gy <= 1 && distToPulse(gx, gy) <= stroke / 2) {
              glyphCov += 1 / (SS * SS);
            }
          }
        }
      }
      const i = (py * size + px) * 4;
      const t = py / size;
      const r = Math.round(lerp(top[0], bottom[0], t));
      const g = Math.round(lerp(top[1], bottom[1], t));
      const b = Math.round(lerp(top[2], bottom[2], t));
      const alpha = bgCov;
      const mix = glyphCov; // white glyph over tile
      buf[i] = Math.round(lerp(r, 255, mix));
      buf[i + 1] = Math.round(lerp(g, 255, mix));
      buf[i + 2] = Math.round(lerp(b, 255, mix));
      buf[i + 3] = Math.round(alpha * 255);
    }
  }
  return encodePng(size, size, buf);
}

mkdirSync(outDir, { recursive: true });
writeFileSync(resolve(outDir, "icon-192.png"), render(192));
writeFileSync(resolve(outDir, "icon-512.png"), render(512));
writeFileSync(resolve(outDir, "icon-maskable-512.png"), render(512, { maskable: true }));
writeFileSync(resolve(root, "public", "apple-touch-icon.png"), render(180, { maskable: true }));
console.log("icons written to public/icons");
