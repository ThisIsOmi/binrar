<p align="center"><img src="assets/icon.png" width="96" alt="BinRAR icon"></p>

<h1 align="center">BinRAR</h1>

<p align="center">Extract and compress archives straight to any drive, with no temp files on C:.</p>

<p align="center">
  <a href="https://github.com/ThisIsOmi/binrar/releases/latest"><b>Download for Windows</b></a>
</p>

---

## Why

Most archive tools unpack into `%TEMP%` on the system drive first and then move the files to where you asked.
A 60 GB game fails to extract to an empty 1 TB drive just because C: is nearly full.

BinRAR streams everything: it reads the source a few megabytes at a time and writes straight to the destination.
Only the destination drive's free space matters.

## Features

- **Extract:** RAR (RAR3 and RAR5, solid, multi-part `.part1.rar`, password-protected), 7z (including split `.7z.001`),
  ZIP, ISO disc images (UDF, ISO 9660, Joliet, Rock Ridge), TAR, `.tar.gz` / `.tar.xz` / `.tar.zst` / `.tar.bz2` /
  `.tar.lz4`, and single `.gz` `.xz` `.zst` `.bz2` `.lz4` `.lzma` `.br` files.
- **Compress:** files or folders to ZIP, TAR.ZST, TAR.XZ, TAR.GZ or TAR. Photos, videos and existing archives are stored
  without recompressing them, which is faster and gives the same size.
- **View contents:** browse folders inside any archive or ISO, search all files, and extract only what you select.
  ZIP, RAR, 7Z and ISO open instantly because only their headers are read.
- **Safe by default:** files are written as `name.part` and renamed when complete. Cancelling removes partial files.
  Archive entries that try to write outside the destination (`../../Windows/...`) are skipped.
- **Explorer integration:** right-click any archive for *Extract to folder with BinRAR* or *Extract with BinRAR…*, and
  any file or folder for *Compress with BinRAR…*. On Windows 11 these are under **Show more options**.
- **Lightweight:** one native executable, no runtime to install.

## Install

1. Download **BinRAR-Setup.exe** from the [latest release](https://github.com/ThisIsOmi/binrar/releases/latest).
2. Run it. BinRAR installs for your account only, so no administrator prompt appears.
   Windows SmartScreen may warn because the app isn't code-signed yet: click **More info → Run anyway**.

Prefer no installer? Download **BinRAR.exe** and run it from anywhere.

Silent install: `BinRAR-Setup.exe /silent`. Uninstall from **Settings → Apps**, or run
`uninstall.exe /uninstall` in the install folder.

## Command line

```
BinRAR.exe archive.rar                  open the archive, ready to extract
BinRAR.exe --extract-here archive.rar   extract into a folder next to the archive
BinRAR.exe --compress folder            open with the folder ready to compress
```

## Build

Requires Go 1.24. Cross-compiles from Linux, macOS or Windows:

```
./build.sh 1.0.0      # → dist/BinRAR.exe and dist/BinRAR-Setup.exe
go test ./...
```

Pushing a tag like `v1.0.1` builds both executables on GitHub Actions and attaches them to a release.

Dependencies are fetched directly from their source repositories (`GOPROXY=direct`). The `replace` lines in `go.mod`
point a few vanity import paths at their GitHub mirrors, and `stubs/` holds empty placeholders for modules that
appear in the dependency graph but are never compiled.

## License

MIT. See [LICENSE](LICENSE) and [THIRD_PARTY.md](THIRD_PARTY.md).
BinRAR is an independent project and is not affiliated with RARLAB or WinRAR.
