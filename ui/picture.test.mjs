// What our H.265 decoder's worker does to 4K and HDR pictures, next to what the Windows app shows on Windows (binjy-desktop, test/colors.py).
import test from "node:test"
import assert from "node:assert/strict"
import {readFileSync} from "node:fs"
import vm from "node:vm"
globalThis.self = globalThis
vm.runInThisContext(readFileSync(new URL("lib/worker/picture.js", import.meta.url), "utf8"))
const flat = (w, h, Y, U, V, bitDepth) => ({width: w, height: h, chromaWidth: w / 2, chromaHeight: h / 2, bitDepth, poc: 7, y: new Uint16Array(w * h).fill(Y), cb: new Uint16Array(w * h / 4).fill(U), cr: new Uint16Array(w * h / 4).fill(V)})
const pq = n => { const x = (n / 1e4) ** (2610 / 16384); return ((3424 / 4096 + 2413 / 128 * x) / (1 + 2392 / 128 * x)) ** (2523 / 32) }
const clip = v => Math.max(0, Math.min(255, Math.round(v)))

test("HDR looks as in the Windows app", () => {
  const seen = [[[40, 20, 12], [121, 89, 70]], [[8, 8, 8], [57, 57, 57]], [[150, 150, 150], [195, 196, 196]], [[-3, 45, 40], [0, 128, 122]], [[110, 170, 205], [164, 198, 212]], [[190, 225, 250], [198, 213, 222]]]
  for (const [width, height] of [[3840, 16], [64, 16]]) for (const [[r, g, b], want] of seen) {
    const [R, G, B] = [.6274 * r + .3293 * g + .0433 * b, .0691 * r + .9195 * g + .0114 * b, .0164 * r + .088 * g + .8956 * b].map(n => pq(Math.max(0, n))), Y = .2627 * R + .678 * G + .0593 * B
    const f = smaller(flat(width, height, Math.round(64 + 876 * Y), Math.round(512 + 896 * (B - Y) / 1.8814), Math.round(512 + 896 * (R - Y) / 1.4746), 10), true)
    const y = (f.y[9] - 16) / 219, u = (f.cb[3] - 128) / 224, v = (f.cr[3] - 128) / 224, got = [y + 1.5748 * v, y - .1873 * u - .4681 * v, y + 1.8556 * u].map(n => clip(255 * n))
    assert.ok(got.every((n, i) => Math.abs(n - want[i]) <= 9), `${width}: ${got}, not ${want}`)
    if (r === g && g === b) assert.ok(Math.max(...got) - Math.min(...got) <= 1, `gray is ${got}`)
    assert.deepEqual([f.width, f.height, f.bitDepth, f.poc], width > 2048 ? [1920, 8, 8, 7] : [64, 16, 8, 7])
  }
})
test("4K without HDR only gets smaller", () => {
  const f = smaller(flat(3840, 1606, 600, 400, 700, 10), false)
  assert.deepEqual([f.width, f.height, f.chromaWidth, f.chromaHeight, f.y[5], f.cb[5], f.cr[5], f.y.length], [1920, 802, 960, 401, 150, 100, 175, 1920 * 802])
  const small = flat(1920, 1080, 90, 90, 90, 8); assert.equal(smaller(small, false), small)
})
