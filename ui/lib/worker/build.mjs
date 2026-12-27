// hevc.js's worker with ours in front: it has no way to say what should happen to a picture before it's encoded.
import {copyFileSync, mkdirSync, readFileSync, writeFileSync} from "node:fs"
const from = "node_modules/@hevcjs/core/dist/", to = "../web/lib/mediabunny-1.66.8/h265-1.9.3-2/", spot = "return { y, cb, cr, width, height, chromaWidth: cw, chromaHeight: ch, bitDepth: bd, poc, cvsId };"
const worker = readFileSync(from + "transcode-worker.js", "utf8")
if (worker.split(spot).length !== 2) throw Error("hevc.js's worker has changed")
mkdirSync(to, {recursive: true})
writeFileSync(to + "worker.js", readFileSync("lib/worker/picture.js", "utf8") + worker.replace(spot, spot.replace("return ", "return self.smaller(").replace(/;$/, ");")))
for (const name of ["hevc-decode.js", "hevc-decode.wasm"]) copyFileSync(from + "wasm/" + name, to + name)
