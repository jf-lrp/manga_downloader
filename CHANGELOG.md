# Changelog

All notable changes to **Manga Downloader** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.1.0] - 2026-12-25

### Added
- **Every version in the series picker:** All languages and all official and unofficial versions are listed and labelled, with filters for language, type, and group. MangaFire volumes are no longer limited to English.
- **One version per chapter:** Optionally picks a single version of each chapter in your preferred language and type, falling back to another language when a chapter has no version in yours.
- **Live loading:** Chapters appear in the picker while the list loads, with progress and a **Stop loading** button.
- **Version folders:** With `\Series\Part\`, each version of a chapter gets its own folder, such as `Chapter 1202 [JA]`, and the reader's previous/next chapter stays on the same version.

### Changed
- `\Series\` is now the default folder option, so all of a manga's pages go into one folder. A folder option you already used is kept.
- Comix is paged more slowly, because it stops answering when it is read too quickly.
- Comix examples use the site's new address, `comix.li`. Links to `comix.to` still work.

### Fixed
- Long series were cut off after 100 list pages without any notice. Lists are now read to the end, and the picker says when one is incomplete.
- A Comix listing that failed part way lost everything it had found.
- Versions of a chapter were mixed together in one folder with `\Series\Part\`.
- Comix folder names ended in a stray `·`.
- When Comix asks for a security check, the app now says so and what to do, instead of timing out.

## [1.0.0] - 2026-12-02

### Changed
- **Portable `.exe`-only releases:** Releases now ship as a single standalone `.exe` (no installer required). Settings, bookmarks, and saved browser state still persist automatically in `%AppData%\manga_downloader` and `%LocalAppData%\manga_downloader` across updates.

### Added
- **Series chapter & volume picker:** Paste a MangaFire or Comix series/title URL to browse and select either chapters or volumes (with range selection like `1-10, 15`, search, and Comix scanlation group filtering).
- **Folder organization modes:** Choose `\Series\Part\` (`\Series\Chapter X\` or `\Series\Volume X\`), `\Series\`, or `Current folder`.
- **Optional WebP conversion:** Tick **Convert to WebP to save space** to re-encode saved pages as WebP (85% quality).
- **Duplicate-free resume:** Tracks saved image hashes in a hidden per-folder `.manga_downloader.json` manifest so re-running or resuming skips duplicates cleanly (portable-exe friendly).
- **Upgraded Viewer:** Switch between `Root` and downloaded subfolders, multi-select tiles with click / `Shift+click` to **Delete** or **Delete & renumber**, open folders in Explorer, and jump back in via **Resume p. X** bookmarks.
- **Upgraded Reader:** Added **Double**-page spread mode (with **Cover** offset toggle and automatic solo display for wide spreads), **LTR / RTL** reading direction, `[` / `]` same-series chapter switching with an end-of-chapter prompt, `Ctrl + Wheel` zoom, click-to-jump page counter, Fullscreen (`F`), and auto-hide toolbar (`H`).
- **Settings & diagnostics:** Configure download workers (`1–8`), set a custom Chromium browser executable path, and open the rotating log folder (`%LocalAppData%\manga_downloader\logs\app.log`).
- **More browser fallbacks:** Added Brave, Vivaldi, and Chromium detection after Microsoft Edge and Google Chrome.
- **Queue improvements:** Live per-row progress, automatic clearing of completed URLs after a successful download, and **Retry failed** for failed links.
- **Low-memory capture spill & cache pruning:** Spills large browser captures to temporary disk storage (`%LocalAppData%\manga_downloader\tmp`) and prunes the thumbnail cache with a 250 MB LRU limit.

### Fixed
- **Windows browser startup (`chrome failed to start`):** Prevented Edge/Chrome from self-relaunching and dropping debugging pipe handles under Windows compatibility shims (`__COMPAT_LAYER`) or elevated privileges.
- **MangaFire reader compatibility:** Updated the MangaFire adapter to support both virtualized long-strip and current paged Swiper readers (`.reader-swiper` / `.swiper-slide` / `.reader-swiper__end`), with **Show browser window** honored in both downloads and the series picker.
- **Network retries & stability:** Added exponential-backoff HTTP retries on `429`/5xx and transient errors, clean browser shutdown on app exit, live viewer folder sync, and cancellation support during format unification.
- **Hardening & bug fixes:** Tightened `BrowserPath` validation, Windows reserved device-name sanitization (`SafeDirName` and image names), symlink checks, atomic Windows manifest overwrites, folder-qualified viewer/reader URLs, and chapter-switching bookmark state.

## [0.3.2] - 2026-10-31

### Fixed
- Updated the NSIS uninstaller so uninstalling removes only the files it installed instead of deleting user files kept in the install folder.

## [0.3.1] - 2026-10-31

### Fixed
- Added retry and temporary-profile fallback when the shared browser profile is still held by another Edge process.

## [0.3.0] - 2026-10-31

### Added
- Per-user Windows installer (`manga_downloader-<version>-windows-x64-installer.exe`) with Start-menu entry, clean uninstall, and upgrade safety checks alongside the portable executable.

## [0.2.0] - 2026-10-30

### Added
- Multi-core format unification, sequential per-link memory cleanup, cached viewer thumbnails, per-link status reporting, 4-digit padding for 1000+ pages, and persistent settings across exe renames.

### Fixed
- Added pixel-dimension caps, disabled accidental drag-and-drop navigation in the WebView, and scoped browser cookies per job.

## [0.1.0] - 2026-10-30

### Added
- Initial Windows release supporting MangaFire and Comix downloads with ordered numbering and a built-in viewer/reader.
