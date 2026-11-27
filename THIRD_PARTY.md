# Third-party components

BinRAR is built on these open-source libraries. RAR support uses an independent
decoder (rardecode); no RARLAB UnRAR source code is included.

| Library | Used for | License |
|---|---|---|
| [nwaples/rardecode](https://github.com/nwaples/rardecode) | RAR 1.5–5 extraction | BSD-2-Clause |
| [bodgit/sevenzip](https://github.com/bodgit/sevenzip) | 7z extraction | BSD-3-Clause |
| [klauspost/compress](https://github.com/klauspost/compress) | Deflate, gzip, zstd | BSD-3-Clause / Apache-2.0 |
| [ulikunitz/xz](https://github.com/ulikunitz/xz) | xz, lzma | BSD-3-Clause |
| [pierrec/lz4](https://github.com/pierrec/lz4) | lz4 | BSD-3-Clause |
| [andybalholm/brotli](https://github.com/andybalholm/brotli) | Brotli | MIT |
| [lxn/walk](https://github.com/lxn/walk), [lxn/win](https://github.com/lxn/win) | Native Windows UI | BSD-3-Clause |
| [golang/sys](https://github.com/golang/sys) | Windows registry (installer) | BSD-3-Clause |

The ISO 9660 / Joliet / Rock Ridge / UDF reader is BinRAR's own code (`internal/archive/iso.go`).
