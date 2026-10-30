# Manga Downloader

A small Windows app that downloads every page of one or more manga chapters into a single folder, numbered in reading order, with a built-in viewer to read them.

> **Supported sites:** currently only **mangafire** and **comix** (any domain ending, such as `mangafire.to` or `comix.to`). Other sites are not supported yet.

## Requirements

- Windows 10 or 11
- Microsoft Edge (installed with Windows) or Google Chrome. The app uses the browser in the background to load the reader pages; nothing else needs installing.

## Install

Each release on GitHub has two downloads:

- **Installer** (`manga_downloader-<version>-windows-x64-installer.exe`): installs for your Windows user only, without an admin prompt, into `%LocalAppData%\Programs\Manga Downloader`, and adds a Start-menu entry. To update, run the newer installer; your settings are kept.
- **Portable exe** (`manga_downloader-<version>-windows-x64.exe`): runs without installing. Settings are shared with the installed version.

Neither is code-signed, so Windows SmartScreen may show "Windows protected your PC". Click **More info**, then **Run anyway**.

To uninstall, use **Settings → Apps → Installed apps → Manga Downloader → Uninstall**. This also removes the app's settings, browser profile and thumbnail cache. Close the app first; the installer and uninstaller stop if it is running.

## Using it

1. **Add pages.** Paste one or more chapter or volume links into the box and press Enter or **Add**. Pasting several lines adds one row per line. Drag rows to change their order; a badge shows which site each link is from.
2. **Choose where to save.** The default is `Downloads\downloaded_images`. Use **Browse…** to pick another folder.
3. **Download.** Press **Download**. The bar at the bottom shows progress, then a summary of what was found, saved, skipped and failed. **Details** lists every skipped or failed image with the reason.

### What you get

- All images go into **one folder**, numbered in reading order: the first link's pages top to bottom, then the second link's, and so on.
- Files are named by number only: `001.jpg`, `002.jpg`, … If the folder already has numbered files, numbering **continues after the highest one**.
- Each download uses **one file type**. If a run mixes types (for example WebP pages from one site and JPG from another), the odd ones out are converted to the most common type.
- Duplicate images, such as the same page on two links, are saved once.

### Options

- **Filters**: skip images below a minimum file size or width/height, or keep only some file types. Off by default.
- **Show browser window**: shows the browser while it loads pages, in case a site asks you to confirm you are human. That check is remembered afterwards.
- **Theme**: the sun/moon button switches between dark and light.

### Viewer

The right side shows the images in the chosen folder, filling in live during a download. Click a thumbnail to open the reader:

- **Strip** scrolls through all pages; **Single** shows one page at a time.
- ← → / Page Up / Page Down / Space turn pages in single mode; clicking the left third of a page goes back.
- **Fit width** / **Fit height**, zoom with **+** / **−** (or the keys `+`, `-`, `0` to reset).
- **Esc** closes the reader.

## Troubleshooting

- **"the reader did not appear" or "pages … did not load"**: the site may be slow, or may have changed its reader. Try again; if it keeps failing, the app needs updating for the site's new layout.
- **A site keeps blocking the download**: tick **Show browser window**, start again, and complete the site's check in the window that opens.
- **mangafire**: the app expects mangafire's default paged reader. If you change mangafire's reading mode to long strip inside the app's browser window, switch it back.
- **Reset the app's browser** (cookies, site settings): close the app and delete `%LocalAppData%\manga_downloader\browser`.
- **Where the app keeps its data:** settings in `%AppData%\manga_downloader`; the browser profile and thumbnail cache in `%LocalAppData%\manga_downloader`.

## How it works

Both sites build their readers with JavaScript and sign their requests, so a plain download of the page finds no images. The app starts the installed Edge (or Chrome) headless and drives it over the DevTools protocol. For each link it opens the page in a tab and lets the site's own reader load every page: it scrolls comix's long strip, and steps through mangafire's paged reader. Meanwhile it records the image data the browser receives. Pages are saved from those recorded bytes, in reading order, so nothing is downloaded twice.

## Building from source

Requires Go 1.25+, Node 20+ and the Wails CLI:

```
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```

Then:

```
wails build          # builds build\bin\manga_downloader.exe
go test ./...        # unit tests; the browser tests need Edge or Chrome
```

To also build the installer, install [NSIS](https://nsis.sourceforge.io/) (`winget install NSIS.NSIS`) so that `makensis` is on the `PATH`, then:

```
wails build -clean -trimpath -nsis   # also builds build\bin\manga_downloader-amd64-installer.exe
```

The installer is configured in `build/windows/installer/project.nsi`. Wails regenerates `wails_tools.nsh` and the `tmp` folder next to it on every installer build, so they are not tracked.

`wails dev` does not work with Wails 2.17 on this project: the dev window is rejected by Wails' host check. Use `wails build` and run the exe instead.

The site adapters have live tests that load real pages. They only run when given a link:

```powershell
$env:MANGA_LIVE_COMIX = "https://comix.to/title/..."
$env:MANGA_LIVE_MANGAFIRE = "https://mangafire.to/title/..."
go test ./internal/sites/ -run Live -v
```

### Layout

| Path | What it does |
| --- | --- |
| `app.go`, `files.go` | Methods the UI calls, and serving the folder's images to the viewer |
| `internal/source` | Reads each link with plain HTTP or the browser, and hands images to the job |
| `internal/browser` | Finds and drives Edge/Chrome, captures image responses, converts formats |
| `internal/sites` | Per-site adapters (`comix.go`, `mangafire.go`) and the generic scroller |
| `internal/job` | The pipeline: ordering, concurrent downloads, filters, numbering, one file type |
| `internal/extract`, `internal/naming`, `internal/fetch`, `internal/convert` | HTML image extraction, file names, HTTP client, format conversion |
| `frontend/` | Svelte UI: page list, folder, filters, status bar, viewer and reader |

Adding a site means adding one adapter in `internal/sites`.
