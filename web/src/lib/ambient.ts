/**
 * Extracts two swatches from cover art and publishes them as CSS variables.
 *
 * Done on a 12x12 canvas: cheap, no dependency, and the result feeds only a
 * glow, so precision is irrelevant. Values are clamped so text stays legible.
 */

const SAMPLE = 12

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  r /= 255
  g /= 255
  b /= 255
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const l = (max + min) / 2
  let h = 0
  let s = 0
  if (max !== min) {
    const d = max - min
    s = l > 0.5 ? d / (2 - max - min) : d / (max + min)
    switch (max) {
      case r:
        h = (g - b) / d + (g < b ? 6 : 0)
        break
      case g:
        h = (b - r) / d + 2
        break
      default:
        h = (r - g) / d + 4
    }
    h /= 6
  }
  return [h * 360, s, l]
}

function hsl(h: number, s: number, l: number): string {
  return `hsl(${h.toFixed(0)} ${(s * 100).toFixed(0)}% ${(l * 100).toFixed(0)}%)`
}

export async function applyAmbient(url: string | null): Promise<void> {
  const root = document.documentElement
  if (!url) {
    root.style.removeProperty('--ambient-primary')
    root.style.removeProperty('--ambient-muted')
    return
  }

  const img = new Image()
  img.src = url
  try {
    await img.decode()
  } catch {
    return
  }

  const canvas = document.createElement('canvas')
  canvas.width = SAMPLE
  canvas.height = SAMPLE
  const ctx = canvas.getContext('2d', { willReadFrequently: true })
  if (!ctx) return
  ctx.drawImage(img, 0, 0, SAMPLE, SAMPLE)

  let data: Uint8ClampedArray
  try {
    data = ctx.getImageData(0, 0, SAMPLE, SAMPLE).data
  } catch {
    return // tainted canvas (should not happen: same-origin)
  }

  let rs = 0
  let gs = 0
  let bs = 0
  let weight = 0
  for (let i = 0; i < data.length; i += 4) {
    const a = data[i + 3] / 255
    if (a < 0.1) continue
    // Weight mid-tone pixels: pure black/white borders say nothing about mood.
    const lum = (data[i] + data[i + 1] + data[i + 2]) / 3 / 255
    const w = a * (1 - Math.abs(lum - 0.5))
    rs += data[i] * w
    gs += data[i + 1] * w
    bs += data[i + 2] * w
    weight += w
  }
  if (weight <= 0) return

  const [h, s, l] = rgbToHsl(rs / weight, gs / weight, bs / weight)
  // Vibrant but dark enough to sit behind content.
  root.style.setProperty('--ambient-primary', hsl(h, Math.min(0.65, s * 1.1 + 0.1), Math.min(0.32, l * 0.7 + 0.08)))
  // Muted companion hue, offset for a two-colour glow.
  root.style.setProperty('--ambient-muted', hsl((h + 28) % 360, Math.min(0.35, s * 0.6), Math.min(0.22, l * 0.5 + 0.05)))
}
