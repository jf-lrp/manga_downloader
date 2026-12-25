# Manga Downloader

A lightweight Windows desktop app for downloading manga and manhwa from **MangaFire** and **Comix** in reading order, with a built-in viewer and reader.

> **Supported sites:** **MangaFire** and **Comix** (any domain ending, such as `mangafire.to` or `comix.li`; older `comix.to` links still work). Other sites are not supported.

### Requirements
- **Windows 10 or 11** (64-bit)
- **Microsoft Edge** (included with Windows) — or Google Chrome, Brave, Vivaldi, or Chromium. No extra downloads or runtimes needed.

---

## How to Download

1. Go to the [Releases](https://github.com/jf-lrp/manga_downloader/releases) page.
2. Under the latest release, download **`manga_downloader-<version>-windows-x64.exe`**.
3. Save it anywhere you like (e.g., `Desktop`, `Downloads`, or a `Tools` folder) and double-click to run — no installer needed.

> **Windows SmartScreen:** Because the app is not code-signed, Windows may show *"Windows protected your PC"* the first time you run it. Click **More info** → **Run anyway**.

- **Updating:** Download the newer `.exe` and replace the old one. All your settings, queues, bookmarks, and saved browser cookies carry over automatically in `%AppData%\manga_downloader` and `%LocalAppData%\manga_downloader`.
- **Removing:** Delete the `.exe` (and optionally delete `%AppData%\manga_downloader` and `%LocalAppData%\manga_downloader`).
- *(Optional)* Verify the download against `SHA256SUMS.txt` in PowerShell:
  ```powershell
  (Get-FileHash .\manga_downloader-<version>-windows-x64.exe -Algorithm SHA256).Hash.ToLower()
  ```

---

## How to Use

### 1. Add Manga Links
You can add links in two ways:
- **Paste a Series / Title URL** *(e.g. `https://mangafire.to/title/...` or `https://comix.li/title/...`)*:
  - A **Series Picker** opens automatically so you can choose either **Chapters** or **Volumes** (one type per selection).
  - Every version of every chapter is listed. MangaFire entries show their language, and chapters whether they are **Official** or **Unofficial**; Comix entries show the group or uploader and whether they are official.
  - Rows appear while the list is still loading, and you can start selecting right away. Very long series take a few minutes. If a list is incomplete, the picker says so.
  - Select individual items, `Shift+click` a range, or type a range like `1-10, 15`. Narrow the list by search, language, type, or group, then click **Add**.
  - Tick **One version per chapter** to pick a single version of each chapter when selecting several at once. It uses your preferred language and type, and another language for chapters that have no version in yours.
- **Paste Chapter / Volume URLs directly:**
  - Paste one URL (or multiple lines at once) into the box and press **Enter** or **Add**.
  - Drag rows to reorder; click **Pick…** on any queued series URL to open the picker later.

### 2. Choose Save Folder & Layout
- Click **Browse…** to choose your root folder (defaults to `Downloads\downloaded_images`).
- Pick how downloaded folders are organized:
  - **`\Series\Part\`** — creates `<Root>\<Series>\Chapter X\` or `<Root>\<Series>\Volume X\`. Different versions of a chapter get their own folder, such as `Chapter X [JA]` or `Chapter X [EN Official]`.
  - **`\Series\`** *(default)* — saves all selected links for that series into `<Root>\<Series>\`, whatever their language or version.
  - **`Current folder`** — saves pages directly into `<Root>\`.

### 3. Optional Settings
- **Filters:** Skip images smaller than a set file size or pixel width/height, or restrict file types (off by default).
- **Convert to WebP to save space:** Re-encodes saved pages as WebP (85% quality).
- **Show browser window:** Opens the browser visibly in case a site asks you to confirm you are human (your session is saved afterward).

### 4. Download
- Click **Download**. Pages save in reading order (`001.jpg`, `002.jpg`, …), continuing cleanly after the highest existing page number in that folder.
- Completed links clear automatically after a successful download so you don't re-download by mistake; failed links stay queued with **Retry failed**.
- Re-downloading into the same folder skips duplicate images using a hidden `.manga_downloader.json` file inside that folder.

### Built-in Viewer & Reader
The right side updates live as pages finish downloading:
- **Browse & manage:** Use the top dropdown to switch between **Root** and downloaded subfolders. Click **Select** (click or `Shift+click` tiles) to **Delete** or **Delete & renumber** pages, or click **Open folder** to open in Explorer.
- **Resume reading:** Click **Resume p. X** to jump back to your saved bookmark for that folder, or click any thumbnail to open the **Reader**.

**Reader Controls & Shortcuts**

| Shortcut / Control | Action |
| --- | --- |
| **Strip** / **Single** / **Double** | Vertical scroll, single page, or two-page spread (with **Cover** offset + auto-solo wide pages) |
| **LTR** / **RTL** & **Fit width** / **Fit height** | Reading direction and page scaling |
| `←` / `→` or click left/right edge | Previous / Next page (flipped in **RTL**) |
| `Page Up` / `Page Down` / `Space` | Previous / Next page |
| `[` / `]` | Previous / Next chapter in the same series, staying on the same version when there is one |
| `+` / `-` / `0` or `Ctrl + Wheel` | Zoom in / out / reset |
| Click page counter (`3 / 24`) | Jump directly to a page |
| `F` | Toggle fullscreen |
| `H` | Hide / show toolbar (auto-hides in fullscreen; hover top edge to reveal) |
| `Esc` | Close reader |

### App Settings & Troubleshooting
Click the **gear icon** (top left) to adjust concurrent downloads (**1–8** workers), pick a custom browser `.exe`, or open `%LocalAppData%\manga_downloader\logs\app.log`. The **sun/moon icon** switches between dark and light themes.

- **Blocked or timing out on a site:** Tick **Show browser window** and try again (works for both the Series Picker and downloads) to pass any human verification check. Comix may ask for a **security check**: complete it in the window that opens, and the app carries on.
- **"Access denied" when saving:** Check **Windows Security → Ransomware protection → Controlled folder access** if saving into `Downloads` or `Documents`, or choose a different folder.
- **Reset saved site cookies:** Close the app and delete `%LocalAppData%\manga_downloader\browser`.

---

## Developer Setup

### Prerequisites
- **Windows 10 or 11**
- **Go 1.25+**
- **Node.js 20+** (with npm)
- **Wails CLI v2.17.0**:
  ```powershell
  go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
  ```
- **Microsoft Edge** or **Google Chrome** (required by browser/site integration tests)

### Build & Run
```powershell
git clone https://github.com/jf-lrp/manga_downloader.git
cd manga_downloader
npm --prefix frontend ci
wails build
```
The compiled executable is written to `build\bin\manga_downloader.exe`.

> **Note:** Use `wails build` and run `build\bin\manga_downloader.exe` rather than `wails dev` (Wails 2.17's dev server host check rejects the dev window in this configuration). If you change exported Go methods on `App`, run `wails generate module` (also run automatically by `wails build`) before checking TypeScript types.

### Tests & Checks
```powershell
go vet ./...
go test -count=1 ./...
npm --prefix frontend run check
npm --prefix frontend run test
```

> **Live adapter tests** (optional — fetches real pages from MangaFire/Comix):
> ```powershell
> $env:MANGA_LIVE_MANGAFIRE = "https://mangafire.to/title/.../chapter/..."
> $env:MANGA_LIVE_MANGAFIRE_SERIES = "https://mangafire.to/title/..."
> $env:MANGA_LIVE_COMIX = "https://comix.li/title/.../..."
> $env:MANGA_LIVE_COMIX_SERIES = "https://comix.li/title/..."
> go test -v -count=1 ./internal/sites -run Live
> ```

### Project Layout

| Path | Purpose |
| --- | --- |
| `main.go`, `app.go`, `files.go` | Wails entrypoint, app bindings, folder operations, and `/files/` + `/thumbs/` HTTP handler |
| `internal/source` | Page discovery & fetching coordinator (plain HTTP vs. headless/visible browser) |
| `internal/browser` | Chromium launcher/controller, response image capture, disk spill, and WebP conversion |
| `internal/sites` | Per-site adapters (`mangafire.go`, `comix.go`, `generic.go`) and series chapter/volume listing |
| `internal/job` | Concurrent download pipeline, filtering, ordering, format unification |
| `internal/dedup`, `internal/naming` | Hidden per-folder SHA-256 manifest, Windows-safe titles & page numbering |
| `internal/settings`, `internal/applog`, `internal/thumbs` | Persisted settings, rotating logs, and LRU thumbnail cache |
| `frontend/` | Svelte 5 + TypeScript UI (`App.svelte`, `SeriesModal`, `Viewer`, `Reader`, `SettingsModal`, etc.) |

See [CHANGELOG.md](CHANGELOG.md) for release history.
