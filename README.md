# Manga Downloader

A small Windows app that downloads every page of one or more manga chapters into a single folder, numbered in reading order, with a built-in viewer to read them.

> **Supported sites:** currently only **mangafire** and **comix** (any domain ending, such as `mangafire.to` or `comix.to`). Other sites are not supported yet.

## Requirements

- Windows 10 or 11
- Microsoft Edge (installed with Windows), Google Chrome, Brave, Vivaldi, or Chromium. The app uses the browser in the background to load the reader pages; nothing else needs installing.

## Install

Each release on GitHub has two downloads:

- **Installer** (`manga_downloader-<version>-windows-x64-installer.exe`): installs for your Windows user only, without an admin prompt, into `%LocalAppData%\Programs\Manga Downloader`, and adds a Start-menu entry. To update, run the newer installer; your settings are kept.
- **Portable exe** (`manga_downloader-<version>-windows-x64.exe`): runs without installing. Settings are shared with the installed version.

Neither is code-signed, so Windows SmartScreen may show "Windows protected your PC". Click **More info**, then **Run anyway**.

To uninstall, use **Settings → Apps → Installed apps → Manga Downloader → Uninstall**. This also removes the app's settings, browser profile and thumbnail cache. Close the app first; the installer and uninstaller stop if it is running.

## Using it

1. **Add pages.** Paste one or more chapter or volume links into the box and press Enter or **Add**. Pasting several lines adds one row per line, skipping duplicates. Drag rows to change their order; a badge shows which site each link is from, and rows show live progress while downloading (**Clear completed** removes finished rows). The queue is remembered between runs.
2. **Choose where to save.** The default is `Downloads\downloaded_images`. Use **Browse…** to pick another folder.
3. **Download.** Press **Download**. The bar at the bottom shows discovery and download progress, then a summary of what was found, saved, skipped and failed. **Details** lists every skipped or failed image with the reason, and **Retry failed** re-queues any pages that failed.

### What you get

- **Folders** organizes downloads into **Series \ Ch** (`Series\Chapter 1\` or `Series\Volume 1\`, default), **Series**, or **None** (directly in the chosen folder).
- Pages inside each folder are numbered in reading order: `001.jpg`, `002.jpg`, … If a folder already has numbered files, numbering **continues after the highest one**.
- Each folder uses **one file type**. By default, mismatched types are converted to the most common type; ticking **Convert to WebP to save space** converts saved pages to WebP instead.
- Duplicate images within the same folder are saved once.

### Options

- **Folders**: choose **Series \ Ch**, **Series**, or **None**.
- **Filters**: skip images below a minimum file size or width/height, or keep only some file types. Off by default.
- **Convert to WebP to save space**: re-encode pages as WebP (85% quality) to reduce disk usage.
- **Pack as CBZ archive**: create a `.cbz` archive (with `ComicInfo.xml`) next to each downloaded folder.
- **Show browser window**: shows the browser while it loads pages, in case a site asks you to confirm you are human. That check is remembered afterwards.
- **Settings** (gear icon): adjust concurrent downloads (`1–8`), pick a custom browser executable, or open the app's logs folder.
- **Theme**: the sun/moon button switches between dark and light.

### Viewer

The right side shows the images in the chosen folder (with a dropdown to switch between downloaded chapter/volume folders), filling in live during a download. Use **Open folder**, **Export CBZ…**, or **Select** (click or Shift+click tiles to **Delete** or **Delete & renumber**), or click **Resume p. X** to continue where you left off. Click any thumbnail to open the reader:

- **Strip** scrolls through all pages; **Single** shows one page at a time with an **LTR / RTL** toggle.
- ← → / Page Up / Page Down / Space turn pages in single mode (flipped in **RTL**); clicking the left third of a page goes back in **LTR** or forward in **RTL**.
- **Fit width** / **Fit height**, zoom with **+** / **−** (or `+`, `-`, `0`, or `Ctrl + Wheel`).
- Click the page counter in the header to jump to a page; press **F** for fullscreen; **Esc** closes the reader.

## Troubleshooting

- **"the reader did not appear" or "pages … did not load"**: the site may be slow, or may have changed its reader. Try again; if it keeps failing, the app needs updating for the site's new layout.
- **A site keeps blocking the download**: tick **Show browser window**, start again, and complete the site's check in the window that opens.
- **mangafire**: both paged and long-strip reading modes are supported.
- **Reset the app's browser** (cookies, site settings): close the app and delete `%LocalAppData%\manga_downloader\browser`.
- **Where the app keeps its data:** settings in `%AppData%\manga_downloader`; the browser profile and thumbnail cache in `%LocalAppData%\manga_downloader`.

## How it works

Both sites build their readers with JavaScript and sign their requests, so a plain download of the page finds no images. The app starts the installed Edge (or Chrome) headless and drives it over the DevTools protocol. For each link it opens the page in a tab and lets the site's own reader load every page: it scrolls comix's long strip, and steps through mangafire's paged or long-strip reader. Meanwhile it records the image data the browser receives. Pages are saved from those recorded bytes, in reading order, so nothing is downloaded twice.

## Building from source

Requires Go 1.25+, Node 20+ and the Wails CLI:

```
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```

Then:

```
wails build                          # builds build\bin\manga_downloader.exe
go test ./...                        # Go unit tests; the browser tests need Edge or Chrome
npm --prefix frontend run test       # frontend unit tests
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
| `app.go`, `files.go` | Methods the UI calls, folder management, and serving images to the viewer |
| `internal/source` | Reads each link with plain HTTP or the browser, and hands images to the job |
| `internal/browser` | Finds and drives Edge/Chrome/Brave/Vivaldi, captures image responses, converts formats |
| `internal/sites` | Per-site adapters (`comix.go`, `mangafire.go`) and the generic scroller |
| `internal/job` | The pipeline: ordering, concurrent downloads, filters, numbering, one file type |
| `internal/archive`, `internal/settings`, `internal/applog` | CBZ export, persisted app settings, and rotating diagnostic logs |
| `internal/extract`, `internal/naming`, `internal/fetch`, `internal/convert` | HTML image extraction, file names, HTTP client, format conversion |
| `frontend/` | Svelte UI: page list, folder, filters, settings, status bar, viewer and reader |

Adding a site means adding one adapter in `internal/sites`.
