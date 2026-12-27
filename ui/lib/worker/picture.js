// Goes in front of hevc.js's worker, which hands every picture through smaller() before making H.264 of it.
// 4K becomes 1080p, so there's a quarter to encode, and HDR (PQ, BT.2020) becomes what an ordinary screen shows. The curve is the one of
// the Windows app: BT.2390 from 1000 to 203 nits by the brightest color, and what the screen can't show is cut off. Within 6 of 255 of it.
{
  const PQ = self.location?.search === "?pq", LUMA = 129, SIDE = 129, ACROSS = LUMA * 3, DOWN = SIDE * ACROSS
  const TILT = [1, 5, 3, 7], TURN = [5, 3, 7, 1]   // four neighbors round their color differently, so together they hit what's between two known ones
  let table = null
  const learn = () => {
    const m1 = 2610 / 16384, m2 = 2523 / 32, c1 = 3424 / 4096, c2 = 2413 / 128, c3 = 2392 / 128, fine = 4096
    const pq = n => ((c1 + c2 * (n / 1e4) ** m1) / (1 + c3 * (n / 1e4) ** m1)) ** m2
    const nits = Float32Array.from({length: fine + 1}, (_, i) => { const x = (i / fine) ** (1 / m2); return 1e4 * (Math.max(x - c1, 0) / (c2 - c3 * x)) ** (1 / m1) })
    const top = pq(1000), white = pq(203) / top, knee = 2 * white - 1
    const gain = nits.map((n, i) => {
      const x = Math.min(i / fine / top, 1), t = (x - knee) / (1 - knee)
      const y = x < knee ? x : (2 * t ** 3 - 3 * t ** 2 + 1) * knee + (t ** 3 - 2 * t ** 2 + t) * (1 - knee) + (3 * t ** 2 - 2 * t ** 3) * white
      return n ? nits[Math.round(y * top * fine)] / n / 203 : 1 / 203
    })
    const gamma = Float32Array.from({length: fine + 1}, (_, i) => (i / fine) ** (2 / 2.2)), shown = v => gamma[Math.round(Math.sqrt(Math.min(1, Math.max(0, v))) * fine)]
    const code = v => Math.round(Math.min(1, Math.max(0, v)) * fine)
    table = new Uint16Array(LUMA * SIDE * SIDE * 3)
    for (let u = 0, at = 0; u < SIDE; u++) for (let v = 0; v < SIDE; v++) for (let y = 0; y < LUMA; y++) {
      const Y = (y * 8 - 64) / 876, U = (u * 8 - 512) / 896, V = (v * 8 - 512) / 896
      const r = code(Y + 1.4746 * V), g = code(Y - .16455 * U - .57135 * V), b = code(Y + 1.8814 * U), by = gain[Math.max(r, g, b)], R = nits[r] * by, G = nits[g] * by, B = nits[b] * by
      const red = shown(1.6605 * R - .5876 * G - .0728 * B), green = shown(-.1246 * R + 1.1329 * G - .0083 * B), blue = shown(-.0182 * R - .1006 * G + 1.1187 * B)
      const light = .2126 * red + .7152 * green + .0722 * blue
      table[at++] = 64 * (16 + 219 * light); table[at++] = 64 * (128 + 224 * (blue - light) / 1.8556); table[at++] = 64 * (128 + 224 * (red - light) / 1.5748)
    }
  }
  self.smaller = (f, hdr = PQ) => {
    const half = f.width > 2048
    if (!half && !hdr) return f
    if (hdr && !table) learn()
    const w = half ? f.width >> 2 << 1 : f.width, h = half ? f.height >> 2 << 1 : f.height, cw = w >> 1, ch = h >> 1, from = f.width, side = f.chromaWidth, deep = f.bitDepth - 8, up = 2 - deep
    const y = new Uint8Array(w * h), cb = new Uint8Array(cw * ch), cr = new Uint8Array(cw * ch)
    const Y = f.y, U = f.cb, V = f.cr
    if (hdr) for (let row = 0; row < ch; row++) for (let col = 0; col < cw; col++) {
      let us = 0, vs = 0
      for (let n = 0; n < 4; n++) {
        const px = col * 2 + (n & 1), py = row * 2 + (n >> 1), c = half ? py * side + px : row * side + col, p = half ? py * 2 * from + px * 2 : py * from + px
        const l = (half ? Y[p] + Y[p + 1] + Y[p + from] + Y[p + from + 1] : Y[p] * 4) << up, i = l >> 5, part = l & 31   // l is 12 bits here
        const at = ((U[c] << up) + TILT[n] >> 3) * DOWN + ((V[c] << up) + TURN[n] >> 3) * ACROSS + i * 3
        y[py * w + px] = (table[at] * (32 - part) + table[at + 3] * part + 1024) >> 11
        us += table[at + 1] * (32 - part) + table[at + 4] * part; vs += table[at + 2] * (32 - part) + table[at + 5] * part
      }
      cb[row * cw + col] = (us + 4096) >> 13; cr[row * cw + col] = (vs + 4096) >> 13
    } else {
      const quarter = (to, plane, width, tw, th) => { const round = 2 << deep; for (let r = 0; r < th; r++) for (let c = 0; c < tw; c++) { const p = r * 2 * width + c * 2; to[r * tw + c] = Math.min(255, (plane[p] + plane[p + 1] + plane[p + width] + plane[p + width + 1] + round) >> deep + 2) } }
      quarter(y, Y, from, w, h); quarter(cb, U, side, cw, ch); quarter(cr, V, side, cw, ch)
    }
    return {...f, y, cb, cr, width: w, height: h, chromaWidth: cw, chromaHeight: ch, bitDepth: 8}
  }
}
