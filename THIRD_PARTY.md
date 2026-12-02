# Third-party components

Soncore is licensed under **AGPL-3.0** (see [LICENSE](LICENSE)). It links and
embeds third-party code and data; this file records what and under which terms.

For a **binary distribution**, run `make notices` and ship the generated
`dist/THIRD_PARTY_NOTICES.txt` alongside the binary. The MIT and BSD licences
below require their copyright and permission notices to accompany the binary;
MPL-2.0 requires the source of any modified MPL files (Symphonia is used
unmodified).

## Statically linked into the server binary

| Component | Licence | Notes |
|---|---|---|
| [ONNX Runtime](https://github.com/microsoft/onnxruntime) | MIT | embeddings build only; statically linked by `ort` |
| [SQLite](https://sqlite.org/) | Public domain | via `mattn/go-sqlite3` |
| [sqlite-vec](https://github.com/asg017/sqlite-vec) | MIT OR Apache-2.0 | vector index |
| [go-chi/chi](https://github.com/go-chi/chi) | MIT | router |
| [mattn/go-sqlite3](https://github.com/mattn/go-sqlite3) | MIT | cgo driver |
| [dhowden/tag](https://github.com/dhowden/tag) | BSD-3-Clause | embedded picture/metadata |
| [google/uuid](https://github.com/google/uuid) | BSD-3-Clause | deterministic ids |
| [golang.org/x/crypto](https://pkg.go.dev/golang.org/x/crypto), [x/sys](https://pkg.go.dev/golang.org/x/sys) | BSD-3-Clause | Argon2id, syscalls |
| [Symphonia](https://github.com/pdeljanov/Symphonia) | MPL-2.0 | decoding (used unmodified) |
| [rustfft](https://github.com/ejmahler/RustFFT) | MIT OR Apache-2.0 | STFT |
| [ebur128](https://crates.io/crates/ebur128) | MIT | loudness |
| [ort](https://crates.io/crates/ort) | MIT OR Apache-2.0 | ONNX Runtime bindings |
| [tokenizers](https://github.com/huggingface/tokenizers) | Apache-2.0 | CLAP text tokenisation |

`cbindgen` (MPL-2.0) is used at build time only and is not linked.

## Frontend (compiled into the embedded bundle)

| Component | Licence |
|---|---|
| [Svelte](https://svelte.dev) | MIT |
| [Vite](https://vitejs.dev) | MIT |
| [Tailwind CSS](https://tailwindcss.com) | MIT |

Svelte's runtime is part of the shipped JavaScript; Vite and Tailwind are
build-time tools.

## Data

| Component | Licence | Distribution |
|---|---|---|
| [CLAP](https://github.com/LAION-AI/CLAP) weights, ONNX conversion by [Xenova](https://huggingface.co/Xenova/clap-htsat-unfused) | Apache-2.0 | **not bundled**; `make models` downloads a pinned revision |

The models are third-party data, not part of the AGPL source. Downloading them
from the original publisher avoids redistributing the weights; if they are ever
shipped as a convenience (release asset or container image), the Apache-2.0
attribution above must travel with them.

## ONNX Runtime notice

```
MIT License

Copyright (c) Microsoft Corporation

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
