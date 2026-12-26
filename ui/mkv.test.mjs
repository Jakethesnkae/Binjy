// The parts of the MKV reader that ordinary files rarely show: node --test mkv.test.mjs, after npm run build.
import test from "node:test"
import assert from "node:assert/strict"
import {readFileSync} from "node:fs"
import vm from "node:vm"
const {unlace, MKV, vint, Bytes, linesOf, unzip} = vm.runInThisContext(readFileSync(new URL("../web/mkv.js", import.meta.url), "utf8") + "; ({unlace, MKV, vint, Bytes, linesOf, unzip})")
const lens = (b, how) => [...unlace(new Uint8Array(b), how)].map(p => p.length)

test("several sounds in one block", () => {
  assert.deepEqual(lens([1, 2, 3], 0), [3])
  assert.deepEqual(lens([2, 1, 1, 2, 2, 3, 3], 2), [2, 2, 2])
  assert.deepEqual(lens([1, 255, 5, ...Array(262).fill(0)], 1), [260, 2])
  // First size 4, second one less, the rest is the third.
  assert.deepEqual(lens([2, 0x84, 0xbf - 1, ...Array(9).fill(0)], 3), [4, 3, 2])
})
test("sizes nobody filled in", () => assert.deepEqual([vint(new Uint8Array([0xff]), 0, false), vint(new Uint8Array([0x40, 2]), 0, false)], [[Infinity, 1], [2, 2]]))
test("a small file, whole and from the middle", async () => {
  const size = n => [0x10 | n >> 24, n >> 16 & 255, n >> 8 & 255, n & 255], el = (id, ...b) => { const d = b.flat(); return [...id, ...size(d.length), ...d] }
  const block = (track, time, flags, ...d) => el([0xa3], [0x80 | track, 0, time, flags, ...d])
  const info = el([0x15, 0x49, 0xa9, 0x66], el([0x44, 0x89], [0x47, 0x43, 0x50, 0]))   // 50000 ms
  const tracks = el([0x16, 0x54, 0xae, 0x6b], el([0xae], el([0xd7], [1]), el([0x83], [1])), el([0xae], el([0xd7], [2]), el([0x83], [2]), el([0x6d, 0x80], el([0x62, 0x40], el([0x50, 0x34], el([0x42, 0x54], [3]), el([0x42, 0x55], [9, 9]))))))
  const clusters = [0, 30].map(s => el([0x1f, 0x43, 0xb6, 0x75], el([0xe7], [s * 1000 >> 8, s * 1000 & 255]), block(1, 0, 0x80, 1, s), block(2, 5, 0x80, 7), block(1, 40, 0, 2)))
  const cues = at => el([0x1c, 0x53, 0xbb, 0x6b], ...at.map((a, i) => el([0xbb], el([0xb3], [i * 30000 >> 8, i * 30000 & 255]), el([0xb7], el([0xf7], [1]), el([0xf1], size(a).map((x, j) => j ? x : x & 15))))))
  const seek = at => el([0x11, 0x4d, 0x9b, 0x74], el([0x4d, 0xbb], el([0x53, 0xab], [0x1c, 0x53, 0xbb, 0x6b]), el([0x53, 0xac], size(at).map((x, j) => j ? x : x & 15))))
  const first = seek(0).length + info.length + tracks.length, at = [first, first + clusters[0].length]
  const body = [...seek(at[1] + clusters[1].length), ...info, ...tracks, ...clusters.flat(), ...cues(at)]
  const file = new Uint8Array([...el([0x1a, 0x45, 0xdf, 0xa3], [0]), 0x18, 0x53, 0x80, 0x67, ...size(body.length), ...body])
  globalThis.fetch = async (_, {headers}) => { const from = +headers.Range.match(/=(\d+)/)[1]; return new Response(file.slice(from), {status: 206}) }
  const mkv = new MKV("x"), all = async from => { const got = []; for await (const b of mkv.blocks(await mkv.from(from), [1, 2])) got.push([b.track, +b.time.toFixed(3), b.key, [...b.data]]); return got }
  assert.equal(await mkv.open(), true); assert.equal(mkv.length, 50)
  const later = [[1, 30, true, [1, 30]], [2, 30.005, true, [9, 9, 7]], [1, 30.04, false, [2]]]
  assert.deepEqual(await all(0), [[1, 0, true, [1, 0]], [2, .005, true, [9, 9, 7]], [1, .04, false, [2]], ...later])
  assert.deepEqual(await all(42), later)
})
test("a download that stops halfway is picked up again", async () => {
  const file = Uint8Array.from({length: 100}, (_, n) => n)
  let asked = 0
  globalThis.fetch = async (_, {headers}) => { const from = +headers.Range.match(/=(\d+)/)[1]; return new Response(file.slice(from, asked++ ? 100 : 40), {status: 206, headers: {"Content-Length": String(100 - from)}}) }
  assert.deepEqual([...await new Bytes("x", 10).take(90)], [...file.slice(10)]); assert.equal(asked, 2)
})
test("preparing and playing at the same moment share one download", async () => {
  const file = Uint8Array.from({length: 200}, (_, n) => n)
  let asked = 0
  globalThis.fetch = async (_, {headers}) => {
    asked++; await new Promise(ok => setTimeout(ok, 5))
    let at = +headers.Range.match(/=(\d+)/)[1]
    return new Response(new ReadableStream({async pull(c) { await new Promise(ok => setTimeout(ok, 1)); at < 200 ? c.enqueue(file.slice(at, at += 7)) : c.close() }}), {status: 206})
  }
  const bytes = new Bytes("x", 0), early = bytes.see(150), got = []
  while (got.length < 200) got.push(...await bytes.take(5))
  await early
  assert.deepEqual(got, [...file]); assert.equal(asked, 1)
})
test("subtitles inside a film", async () => {
  const b = text => new TextEncoder().encode(text), ass = linesOf({codec: "S_TEXT/ASS", about: b("[Script Info]\nPlayResX: 1280\n\n[V4+ Styles]\nStyle: Sign,Arial\n\n[Events]\nFormat: old\n")})
  assert.equal(ass.add(b("7,2,Sign,Jake,0,0,0,,Hello, {\\b1}you\nthere"), 3661.5, 2.25), true); assert.equal(ass.add(b("7,2,Sign,Jake,0,0,0,,Hello, {\\b1}you\nthere"), 3661.5, 2.25), false)
  assert.equal(ass.text(), "[Script Info]\nPlayResX: 1280\n\n[V4+ Styles]\nStyle: Sign,Arial\n\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 2,1:01:01.50,1:01:03.75,Sign,Jake,0,0,0,,Hello, {\\b1}you\\Nthere\n")
  const srt = linesOf({codec: "S_TEXT/UTF8", about: b("")})
  srt.add(b("<i>Two</i>\r\nlines <font color=red>red</font>"), 1, 1)
  assert.match(srt.text(), /Dialogue: 0,0:00:01\.00,0:00:02\.00,Default,,0,0,0,,\{\\i1\}Two\{\\i0\}\\Nlines red\n$/)
  srt.add(b("<scr<x>ipt>one</scr<x>ipt> 2 < 3"), 9, 1); assert.match(srt.text(), /,,one 2 < 3\n$/)   // no tag may be left when another is taken out of it
  assert.equal(linesOf({codec: "S_HDMV/PGS", about: b("")}), null)
  assert.deepEqual([...await unzip(new Uint8Array((await import("node:zlib")).deflateSync(Buffer.from("hey"))))], [104, 101, 121])
})
