<p align="center">
  <img src="assets/icon.png" width="104" alt="BinRAR logo">
</p>

<h1 align="center">BinRAR: free RAR, 7z, ZIP & ISO extractor for Windows that never fills your C: drive</h1>

<p align="center">
  Extract and compress huge archives <b>straight to any drive</b>. No temp files on C:, no
  <i>“There is not enough space on the disk”</i> errors when the destination has plenty of room.
</p>

<p align="center">
  <a href="https://github.com/ThisIsOmi/binrar/releases/latest/download/BinRAR-Setup.exe"><img alt="Download BinRAR for Windows" src="https://img.shields.io/badge/Download-BinRAR%20for%20Windows-2563EB?style=for-the-badge&logo=windows&logoColor=white"></a>
</p>

<p align="center">
  <a href="https://github.com/ThisIsOmi/binrar/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/ThisIsOmi/binrar?color=2563EB"></a>
  <a href="https://github.com/ThisIsOmi/binrar/releases"><img alt="Downloads" src="https://img.shields.io/github/downloads/ThisIsOmi/binrar/total?color=2563EB"></a>
  <img alt="Windows 10 and 11" src="https://img.shields.io/badge/Windows-10%20%7C%2011-0F172A">
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-0F172A"></a>
  <a href="https://github.com/ThisIsOmi/binrar/actions"><img alt="Build" src="https://img.shields.io/github/actions/workflow/status/ThisIsOmi/binrar/release.yml?branch=main"></a>
</p>

<p align="center">
  <a href="https://thisisomi.github.io/binrar/">Website</a> ·
  <a href="#download-and-install">Download</a> ·
  <a href="#features">Features</a> ·
  <a href="#faq">FAQ</a> ·
  <a href="#build-from-source">Build</a>
</p>

<p align="center">
  <img src="assets/screenshot.png" width="560" alt="BinRAR main window extracting a 15 GB multi-part RAR archive to drive E:">
</p>

---

## The problem BinRAR fixes

You have a 60 GB game or backup in a `.rar` on drive **E:**, and 500 GB free on E:. You extract it to E:, and
it fails with **“There is not enough space on the disk”**, or your **C: drive suddenly fills up to 0 bytes**.

That happens because many archive tools first unpack into the Windows temp folder
(`C:\Users\<you>\AppData\Local\Temp`) and only then move the files to the folder you chose. Extracting by
drag-and-drop in WinRAR or 7-Zip is a common trigger, and so is Windows' own built-in extraction. If C: is a small
SSD, the operation fails even though the destination drive is nearly empty.

**BinRAR streams instead.** It reads the archive a few megabytes at a time and writes each file directly to the
destination. Nothing is staged on C:, and only the destination drive's free space matters.

## Features

- **Never uses the C: temp folder.** Data flows source → destination in 4 MB chunks, so RAM use stays low too.
- **Opens every common format.**
  - **RAR**: RAR4 and RAR5, solid archives, multi-part sets (`.part1.rar`, `.r00`), password-protected.
  - **7z**, including split `.7z.001` sets and passwords.
  - **ZIP**, including ZIP64 for files over 4 GB.
  - **ISO and IMG** disc images: UDF (Windows install media, DVDs) and ISO 9660 with Joliet and Rock Ridge.
  - **TAR**: `.tar`, `.tar.gz` / `.tgz`, `.tar.xz`, `.tar.zst`, `.tar.bz2`, `.tar.lz4`.
  - Single compressed files: `.gz`, `.xz`, `.zst`, `.bz2`, `.lz4`, `.lzma`, `.br`.
- **View contents before extracting.** Browse folders inside any archive or ISO, search all files, and
  **extract only the files you select**. ZIP, RAR, 7z and ISO open instantly because only their index is read.
- **Strong compression.** Files and folders go to TAR.ZST by default: solid Zstandard with a 128 MB window,
  with files grouped by type so similar data sits together. On a mixed test set it matches 7-Zip's Ultra-level
  LZMA2 in size while running about 8× faster (see [Compression results](#compression-results)).
  ZIP, TAR.GZ and TAR are available too.
- **Right-click menu:** *Extract to folder with BinRAR*, *Extract with BinRAR…* and *Compress with BinRAR…*
  (on Windows 11, under **Show more options**).
- **Safe by default.**
  - Files are written as `name.part` and renamed only when complete; cancelling removes partial files.
  - Entries that try to write outside the destination (“zip slip”, `..\..\Windows\…`) are blocked.
- **Live progress** with speed, time remaining and the current file.
- **Small and native.** One 11 MB executable with no runtime to install and no ads. Installs without admin rights.

## Download and install

| File | What it is |
|---|---|
| [**BinRAR-Setup.exe**](https://github.com/ThisIsOmi/binrar/releases/latest/download/BinRAR-Setup.exe) | Installer (recommended). Adds the Start menu entry, right-click menu and “Open with”. |
| [**BinRAR.exe**](https://github.com/ThisIsOmi/binrar/releases/latest/download/BinRAR.exe) | Portable version: run it from anywhere, nothing installed. |

1. Download **BinRAR-Setup.exe** and run it. It installs for your Windows account only, so there's no admin prompt.
2. Windows SmartScreen may say *“Windows protected your PC”* because the app isn't code-signed yet.
   Click **More info → Run anyway**.
3. Drag an archive onto the BinRAR window, or right-click it and choose **Extract to folder with BinRAR**.

Requires Windows 10 or 11 (64-bit). Uninstall from **Settings → Apps**. Silent install: `BinRAR-Setup.exe /silent`.

## How to extract a RAR file to another drive without using C:

1. Open BinRAR and drop the `.rar` (for multi-part sets, the `.part1.rar`) onto the window.
2. Under **Extract to**, pick a folder on the drive with space, for example `E:\Games\MyGame`.
3. Click **Extract**. Only E: is written to; C: free space doesn't change.

The same works for 7z, ZIP and ISO files, and in reverse for compressing a folder onto another drive.

## Compression results

Measured on a 300 MB mix of programs, source code, documents and media (2-core machine). Lower is better.

| Tool and setting | Size vs original | Time |
|---|---|---|
| **BinRAR 1.2: TAR.ZST, Maximum** | **31.8%** | **16 s** |
| BinRAR 1.2: TAR.ZST, Fast | 41.6% | 5 s |
| xz -9, the LZMA2 method 7-Zip uses at Ultra | 31.4% | 123 s |
| xz -6, the LZMA2 method 7-Zip uses at Normal | 35.2% | 71 s |
| BinRAR 1.1: TAR.ZST (previous version) | 40.0% | 21 s |
| ZIP, Deflate level 9 (any ZIP tool) | 48.1% | 23 s |

ZIP is limited by its Deflate method, which can only look back 32 KB for repeats, so every ZIP tool lands near
that last row. Choose ZIP only when the archive must open on any computer. TAR.ZST opens natively in Windows 11
File Explorer, in 7-Zip 24.01 or newer, and in WinRAR 6.10 or newer.

## Comparison

|  | BinRAR | Typical temp-based extraction |
|---|---|---|
| Space needed on C: | **None** | Up to the full unpacked size |
| Writes the data | Once, straight to the destination | Twice: to temp on C:, then moved |
| Large archive, small C: SSD | Works | Fails with “not enough space” |
| Partial files after cancel or crash | Removed automatically | Often left behind in `%TEMP%` |

## FAQ

### Why does WinRAR or 7-Zip say “not enough space on the disk” when my destination drive has space?
Because the files are first unpacked into the temp folder on C:. With drag-and-drop extraction in particular,
the archive tool stages files in `%TEMP%` and moves them afterwards, so C: needs room for the whole unpacked
size. BinRAR never uses the temp folder, so only the destination drive needs space.

### Is BinRAR a free WinRAR alternative?
Yes. BinRAR is free and open-source (MIT license), with no trial period and no nag screens. It extracts RAR files
using an independent open-source decoder. It doesn't *create* RAR archives (that format is proprietary), but it
compresses to ZIP and modern TAR formats.

### Can BinRAR extract multi-part RAR files (.part1.rar, .part2.rar)?
Yes. Choose the first part and BinRAR follows the remaining parts automatically. Keep all parts in the same folder.

### Can it open ISO files?
Yes. BinRAR reads UDF images (Windows install ISOs, DVD images) and ISO 9660 images with Joliet and
Rock Ridge names. You can browse the contents and extract everything or only selected files.

### Can I see what's inside an archive before extracting?
Yes. Click **View contents…** to browse folders, search, sort by size or date, and extract only what you need.

### Does it support password-protected archives?
Yes, for RAR and 7z. Enter the password in the main window before extracting or viewing contents.

### Is it safe? Why does Windows show a SmartScreen warning?
The full source code is in this repository and every release is built automatically by
[GitHub Actions](https://github.com/ThisIsOmi/binrar/actions) from that source. SmartScreen warns about any new
app that isn't code-signed yet; that is not a sign of malware.

### Does it need administrator rights?
No. It installs into your user profile (`%LOCALAPPDATA%\Programs\BinRAR`) and adds right-click entries for
your account only.

## Command line

```
BinRAR.exe archive.rar                   open the archive, ready to extract
BinRAR.exe --extract-here archive.rar    extract into a folder next to the archive
BinRAR.exe --compress "D:\My Folder"     open with the folder ready to compress
```

## Build from source

Requires Go 1.24. Cross-compiles from Linux, macOS or Windows:

```
./build.sh 1.1.1      # → dist/BinRAR.exe and dist/BinRAR-Setup.exe
go test ./...
```

| Path | Contents |
|---|---|
| `internal/archive` | Streaming engine: extraction, compression, listing, ISO/UDF reader |
| `cmd/binrar` | Windows app (native Win32 UI) |
| `cmd/binrar-setup` | Per-user installer and uninstaller |
| `docs/` | Website at [thisisomi.github.io/binrar](https://thisisomi.github.io/binrar/) |

Each push to `main` is tested. When the version in `internal/version/version.go` changes, GitHub Actions
publishes a new release with both executables attached. Dependencies are fetched straight from their source
repositories (`GOPROXY=direct`): the `replace` lines in `go.mod` point a few vanity import paths at their GitHub
mirrors, and `stubs/` holds empty placeholders for modules that are never compiled.

## Contributing

Bug reports and feature requests are welcome in [Issues](https://github.com/ThisIsOmi/binrar/issues).
If an archive fails to open, please include its format, roughly how big it is, and the error message.

## License

MIT. See [LICENSE](LICENSE). BinRAR builds on open-source libraries listed in [THIRD_PARTY.md](THIRD_PARTY.md).
BinRAR is an independent project and is not affiliated with RARLAB, WinRAR or 7-Zip.
