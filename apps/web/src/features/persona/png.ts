import { resolve } from "./api";
import { frame } from "./rig";
import type { Character, Persona } from "./types";

/**
 * Downloads the idle character as a square PNG (about 512 pixels, see-through background), e.g. for the Feishu bot's
 * avatar, which is set on the Feishu open platform.
 */
export async function downloadPersonaPng(library: Character[], persona: Persona, filename: string) {
  const look = resolve(library, persona);
  if (!look) return;
  const px = frame(look.character, look.palette, "idle", 0, { small: true, shadow: false });
  const points = [...px.keys()].map((k) => k.split(",").map(Number));
  const xs = points.map((p) => p[0]);
  const ys = points.map((p) => p[1]);
  const [x0, y0] = [Math.min(...xs), Math.min(...ys)];
  const [w, h] = [Math.max(...xs) - x0 + 1, Math.max(...ys) - y0 + 1];
  // A pixel of margin all round, centred.
  const side = Math.max(w, h) + 2;
  const scale = Math.floor(512 / side);
  const [offX, offY] = [Math.floor((side - w) / 2) - x0, Math.floor((side - h) / 2) - y0];

  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = side * scale;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  for (const [key, color] of px) {
    const [x, y] = key.split(",").map(Number);
    ctx.fillStyle = color;
    ctx.fillRect((x + offX) * scale, (y + offY) * scale, scale, scale);
  }
  const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, "image/png"));
  if (!blob) return;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
