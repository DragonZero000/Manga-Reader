**English** | [Русский](../ru/architecture.md)

# Architecture

MangaReader is a single Go application built with [Fyne](https://fyne.io) for Windows and Android. On Windows the built-in browser is a separate portable Firefox ESR process; on Android it is GeckoView inside the APK with Kotlin screens.

- [Repository map](#repository-map)
- [Packages](#packages)
- [Package boundaries](#package-boundaries)
- [Platforms and build tags](#platforms-and-build-tags)
- [Threads and UI](#threads-and-ui)
- [Frame pacing](#frame-pacing)
- [User data](#user-data)
- [Built-in browser](#built-in-browser)
- [Version, build and CI](#version-build-and-ci)
- [OpenSpec](#openspec)

## Repository map

```text
cmd/mangareader/     entry point; app metadata for Android
internal/            application code (see "Packages")
tools/               build tools: android-build, fetch-firefox, version
android/             Android Gradle project; browser screens in Kotlin
openspec/            specifications and change history (OpenSpec)
docs/                documentation (en, ru, images)
testdata/            example.zip — a sample archive
third_party/fyne/    modified copy of Fyne 2.8.0 (frame pacing, tab label colour, see PATCHES.md)
.github/workflows/   CI and releases
FyneApp.toml         app metadata and the single source of the version
```

## Packages

| Package | Purpose |
|---|---|
| `cmd/mangareader` | Entry point: creates the Fyne app, wires dependencies (`internal/app`), starts the UI shell |
| `internal/app` | Dependency wiring without widgets: library folder, storage, scanner, search index, browser, settings keys |
| `internal/paths` | Application folder on PC (portable mode): next to the exe, the working directory under `go run` |
| `internal/storage` | Access to library files and settings: the file system on PC, Storage Access Framework (JNI) on Android; rewriting a file's content (`Writer`: temp file + rename on PC, new document → delete old → rename on SAF); download source marks (NTFS stream, `Zone.Identifier`) |
| `internal/library` | Folder scanning, zip, RAR and 7z (any extension, detected by content), `meta.json` and `ComicInfo.xml` parsing, change watching (fsnotify), page sizes |
| `internal/model` | Model: `Gallery`, `Tag`, `Key`, the user's tag overlay (`EffectiveTags`, `TagViews`), natural sorting |
| `internal/search` | Search fields, query parsing, `Query`, the `Index` interface and the in-memory index |
| `internal/stats` | Library statistics over a list of galleries with no widgets: totals, tag tops, page and size buckets, years, growth, quality, and the search query behind each row |
| `internal/problems` | The list of library errors and their seen status |
| `internal/availability` | Library availability for the built-in browser: normalized page URLs and titles, site blacklist, a thread-safe index snapshot and its settings (`browser.availability.*`) |
| `internal/thumbs` | Cover thumbnails: background decoding, downscaling, in-memory cache |
| `internal/pages` | Prioritized page loading for the reader and display geometry |
| `internal/browser` | Windows built-in browser: Firefox profile, bridge extension, launching, window attachment, registry cleanup |
| `internal/mobilebrowser` | Bridge to the Android browser (JNI): open, clear data, receive download messages |
| `internal/catalog` | Library catalog in SQLite (`library.db`, FTS5, `sqlite_fts5` tag): scan results across launches, the search index (`search.Index`), a copy of the page links of downloaded files; a recoverable cache |
| `internal/userdata` | User data about works in SQLite (`user.db`): work records with a stable `uid`, schema migrations, backup of a damaged file, reconciliation with scans and moving records by content fingerprint, the user's own and hidden tags, reading progress |
| `internal/i18n` | Interface language: translations from `locales/<lang>.json` (go-i18n), plural forms, date, number and size formats, language choice at startup, Fyne built-in texts in the app language |
| `internal/devreport` | Performance report of the dev build: on Android, saving to `.perf` in the library folder and Share (JNI, `DevReport.kt`); on other platforms, a file in the `perf` folder |
| `internal/repack` | Repacking archives into ZIP for user versions and fixation: pages are moved unchanged (names, order, content), `meta.json` and `ComicInfo.xml` are replaced or added from the current tags |
| `internal/share` | Platform sharing: files (Windows `CF_HDROP`, Android `ACTION_SEND` with a FileProvider content URI), images (Windows `CF_DIB`, on Android PNG through the share sheet), text; stubs on other platforms |
| `internal/display` | Refresh rate of the app window on Android (JNI, `DisplayRate.kt`): the 60 Hz limit and the highest rate to ask for while something moves; a stub on other platforms |
| `internal/appversion` | The version from `FyneApp.toml` and the Android build number |
| `internal/ui` | Shell: window, tabs, toast notifications, wiring screens to services |
| `internal/ui/screens` | Screens: library, search, statistics, errors, settings |
| `internal/ui/details` | Gallery page |
| `internal/ui/reader` | Reader: paged mode and strip |
| `internal/ui/frameclock` | The only wrapper over Fyne's frame pacing (`driver/pacing`): frame time for animations and budgets, refresh rate, frame observer, refresh-rate hint |
| `internal/archtest` | Tests for architectural boundaries and documentation structure |
| `tools/android-build` | APK build: `libmangareader.so` via the NDK, Fyne Java classes, licenses in `assets/`, Gradle |
| `tools/fetch-firefox` | Downloads and unpacks the pinned Firefox ESR version (SHA-256 checked) |
| `tools/version` | Prints the version and build number for the Makefile and CI |

## Package boundaries

Fyne widgets (`fyne.io/fyne/v2/widget`, `container`) are used **only** in `internal/ui/...`. Service packages (`app`, `library`, `search`, `storage`, `browser` and others) don't depend on widgets and are tested without a window. `internal/archtest` enforces this for `GOOS=windows` and `GOOS=android`.

A new package in `internal/` must be added to the list in [`internal/archtest/imports_test.go`](../../internal/archtest/imports_test.go) and to the table above — in both languages.

## Platforms and build tags

Platform code is split by build tags and file suffixes:

| Tag | Files | Example |
|---|---|---|
| `windows` / `!windows` | `*_windows.go`, `*_other.go` / `stub_other.go` | browser window and registry, NTFS streams |
| `android` / `!android` | `*_android.go`, `other.go`, `*_other.go` | SAF, JNI bridge to GeckoView, refresh rate, app metadata |
| `frameprobe` / `!frameprobe` | `frameprobe_on.go`, `probe_on.go`, `probe_off.go` | frame measurement, the Development section in Settings and the autoscroll scenarios (`make … EXTRA_TAGS=frameprobe`, `make build-android-dev`) |

Where a feature doesn't exist, a stub takes over: for example, `internal/browser` on Android reports that the browser is unsupported, and the UI doesn't show the Windows browser settings. A new platform feature always comes with a stub for the other platforms.

Linux is not supported yet.

## Threads and UI

The app is migrated to `fyne.Do` (`[Migrations] fyneDo = true` in `FyneApp.toml`): widgets are changed **only** from the main thread. Scanning, thumbnail and page decoding, search and browser events run in goroutines and hand results to the UI through `fyne.Do`. `make run` starts the app with Fyne thread checks; release builds use the `migrated_fynedo` tag, without checks.

## Frame pacing

Fyne 2.8 draws frames on a 60 Hz timer that isn't tied to the screen: on a 120 Hz phone a frame stays on screen for one or two refreshes, on a 160 Hz monitor for two or three. So the app uses a modified copy of Fyne in [`third_party/fyne`](../../third_party/fyne) (`replace` in `go.mod`). Every change is listed in [`PATCHES.md`](../../third_party/fyne/PATCHES.md) and marked `// mangareader:` in the code.

- **Android.** Frames follow `AChoreographer` frame callbacks (NDK, on the input thread's looper): one frame per vsync at any refresh rate, adaptive (LTPO) screens included. A frame is requested only while it's needed: the canvas is dirty, an animation runs, a finger is on the screen, or a `fyne.Do` call, an input, size or lifecycle event arrived; then 4 more frames after the last drawn one. When nothing changes, nothing is drawn.
- **Refresh rate on Android.** With "Limit to 60 Hz" off, while something moves (a finger on the screen, or an animation that redraws on every vsync for at least 200 ms) the window asks for the display's highest refresh rate (`ANativeWindow_setFrameRate`); 500 ms after the movement the system chooses again. `internal/display` passes that rate from `DisplayRate.kt`, or 0 with the limit on.
- **Windows.** `SwapInterval(1)`: the vsync of the monitor the window is on sets the pace. The loop timer runs at 1.1 × the monitor rate, so a tick is already waiting when `SwapBuffers` returns; after 250 ms without a frame the timer drops to 60 Hz and only polls events. If the video driver forces vsync off, the loop notices (frames come faster than vsync) and makes each frame wait for the DWM composition (`DwmFlush`).
- **Animation time.** Fyne animations and the app's own (wheel smoothing, the cover and page-texture budgets, the probe's autoscroll) take the time of the vsync the frame is prepared for, not `time.Now()`. At a steady speed every frame moves the same distance.
- **Touches per frame (Android).** The touch sensor sends points more often than frames and unevenly. Finger moves are collected until the frame, and the frame applies one position 5 ms before the frame time: interpolated between neighbouring points, or extrapolated by at most 8 ms, as Android itself does. If the system hands the points over in a batch once per frame (in a `NativeActivity` touches go through `ViewRootImpl`) and the batch arrives sometimes before our frame and sometimes after, the delay adapts: the largest delivery delay over the last 32 frames (finger pauses don't count), at most 5 ms + 2 frame periods, so the position always lies between real points. If lifting the finger starts a fling, the lag isn't caught up in one jump — the fling starts from the position on screen. So the scroll distance per frame doesn't depend on how many points arrived. Touch start and end are passed on at once.
- **Kinetic scroll (Android).** After a finger leaves a vertical scroll (library and search grids, a gallery page, settings, the reader strip), the scroll goes on with Android's own physics (`OverScroller`): the speed comes from the finger points of the last 100 ms (a quadratic least-squares fit, zero if the finger stood still for 40 ms), the distance and the slowing down follow the spline curve from AOSP, and a leave slower than 50 dp/s or faster than 8000 dp/s is dropped or capped. Steps run once per frame from the frame time, as a Fyne animation, so they are even at any refresh rate. A touch during the fling stops it and is not a tap (a card doesn't open); a fling in the same direction adds speed, as in `OverScroller`; at the edge of the list it just stops. Other draggable widgets (the paged-mode swipe, a zoomed page, sliders) get the end of the drag at once, without inertia. The code is the `internal/fling` package in the Fyne copy; Fyne's own inertia (a goroutine sleeping 16 ms) is removed. The PC keeps the mouse and wheel behaviour.
- **Long press (Android).** Fyne used to fire a long press only when the finger was lifted. In the copy it fires while the finger is still down, as in Android: 300 ms after the touch, if the finger hasn't moved past the drag threshold, the object under it gets `TappedSecondary` (a card or statistics row menu opens), and lifting the finger afterwards does nothing. Moving the finger or lifting it earlier cancels the wait; a touch that stopped a fling never becomes a long press (`armLongPress` in `internal/driver/mobile/canvas.go`).
- **`driver/pacing`** is the package added to the copy: frame time, refresh rate, pacing mode, the frame observer (for the probe), the refresh-rate hint. The app uses it only through [`internal/ui/frameclock`](../../internal/ui/frameclock/frameclock.go); `internal/archtest` checks that. To go back to upstream Fyne, remove the `replace` and replace that one file with a `time.Now()` version.

## Layers, covers and page textures

Fyne uploads an image to the GPU on the UI thread the first time the image object is drawn inside the visible area, and keeps the texture per `canvas.Image` object: `Refresh` and `Resize` to a new size free it, `Move`, `Hide` and `Show` don't, and a texture not drawn for a minute is freed. What follows from that:

- **Layers.** The gallery page and the reader are layers in a `Stack` above the tabs. A layer fully covered by the one above is hidden (`Shell.updateLayers`): the tabs while the gallery page or the reader is open, the gallery page while the reader is open. A hidden layer gets no taps, hovers or wheel and isn't drawn; the tabs keep the selected tab, grid scroll and search text.
- **Covers** (`screens/covers.go`). Each grid has a pool of `canvas.Image` objects keyed by the thumbnail (gallery, file time, cover area), three screens of cards in size. A card shows a pool object; an object seen on screen less than 30 s ago is put into a card at once, without a new upload. A new cover goes through a queue: rows in the scroll direction, left to right within a row, at a budget of covers per second counted from the actual time between frames (60/s on the phone, 120/s on the PC), so screens of any refresh rate behave the same. A grid refresh that changes nothing (scan, search, tab switch) doesn't touch the covers.
- **Cover cache on disk** (`thumbs.DirStore`). Ready thumbnails are JPEG files `<key hash>_<w>x<h>.jpg`: on Android in the app's system cache (`getCacheDir()/covers`, which the system counts as "Cache"), on the PC in `cache/thumbs`. After a scan, covers of galleries that are gone are deleted in the background.
- **Thumbnail prefetch** (`thumbs.Cache.Prefetch`). A second job stack with lower priority: a screen of cards above and below the visible ones, two screens in the scroll direction. Visible cards are always decoded first; prefetch jobs that left the window are dropped without decoding.
- **Reader page textures** (`reader/warmer.go`). Ready page images that aren't on screen yet — strip chunks in the layout window and the neighbouring pages of paged mode — are uploaded ahead of time at a budget of pixels per second (40 Mpx/s on the phone, 120 Mpx/s on the PC): on one frame the object is moved to touch the screen by one pixel row under the visible page, on the next it returns. Paged mode keeps up to four image objects, each at its own fit-to-screen size, so a flip only switches visibility. Visible images never wait for the budget.
- **Mouse wheel** (PC). A `WheelSmoother` above the grids, the gallery page and the strip takes only wheel events and scrolls to the target in a 100 ms animation; taps, hovers and scroll-bar drags pass through it.
- **Search** reruns the last query on opening the tab or after a scan only if the library changed since (`libRev` in the shell: a scan with a changed list, a delete, an edit of own or hidden tags).

## User data

The app keeps two SQLite files next to each other (next to the exe on PC, in the app's private folder on Android):

| File | Package | Nature |
|---|---|---|
| `library.db` | `internal/catalog` | Cache: rebuilt from the archives. Recreated on a schema version change (now 6: `docs.has_meta`) or damage, cleared when the library folder changes |
| `user.db` | `internal/userdata` | User data (own and hidden tags, reading progress; later groups): cannot be restored from the archives. Never recreated: the schema changes by migrations (`PRAGMA user_version`); a damaged file is renamed to `user.db.broken-<YYYYMMDD-HHMMSS>` and a new one is created; a file from a newer app version is left untouched and user data is unavailable in that run |

A work record (`works`) stores a stable `uid`, the library folder key, the path relative to it, the content fingerprint and the "orphan" time (the file is not found). User data refers to `uid`, not to the path. Records are created only when data about a work is first saved. The folder key is `app:manga` on PC (moving the portable folder keeps the data) and the SAF tree URI on Android.

The fingerprint (`Gallery.Fingerprint`) is a SHA-256 of the page list from the zip directory (path, CRC32, size), computed while parsing the archive without unpacking; `meta.json` and the archive's file name don't affect it.

**Archive containers.** `internal/library` reads archives through the `container` interface (`container.go`): the list of entries (name, size, CRC) and opening an entry by its exact name. The format is chosen by signature, not by extension: zip (`archive/zip`), RAR (`container_rar.go`, `nwaples/rardecode`) and 7z (`container_7z.go`, `bodgit/sevenzip`). RAR does not expose a CRC, so for it the fingerprint is built from names and sizes. A solid RAR can only be read sequentially: during a scan `meta.json` and `ComicInfo.xml` are found by walking the archive, and when a page is opened `SolidCache` (`solid.go`) unpacks the whole archive into a temporary folder (limit 512 MB, the least recently used archives are evicted, the folder is cleared when the app closes; on Windows it is `cache/solid` next to the exe, on Android the system cache). A password-protected archive gives `ErrPassword`.

**Rewriting archives and sharing.** `internal/storage` provides an optional `Writer` interface (`storage.WriterOf`): `Rewrite(relPath, write)` replaces the content of an existing file atomically on the file system (a temporary file next to the target, then `os.Rename`) and on Android SAF (a new document is written, the old one deleted, the new one renamed); on failure the temporary data is removed and the original stays intact. `library.Source.RewriteArchive` uses it. `internal/repack` reads the entries of any archive through the library container (`library.OpenContainer`) and writes a new ZIP: pages keep their names, order and content, `meta.json` keeps all other raw fields (only `tags` is replaced and the source link is added as `url` if no link field exists) and `ComicInfo.xml` is written by the reverse of the reader's schema — tags of types without a ComicInfo field (unknown types, `parody`) and languages beyond the first are not written into it and stay in `meta.json` only (otherwise they would reappear in the Tags group as duplicates); an existing file keeps its name and case. Fixation (`Services.Fixate` in `internal/app`) allows only ZIP/CBZ and refuses a work open in the reader (the caller performs that check on the UI thread), rewrites the archive, drops the work's own and hidden tag records (`userdata.Store.DropTags`), and rescans the library; the content fingerprint does not change, so the work record and reading progress survive. Temporary user versions are always repacked `.cbz` files in the system temporary folder. The share sheet does not report when the receiver reads the file, so share copies (the user version, the Android copy of the original, the page PNG) live until the next app launch: the startup `cleanupShareTemp` pass removes them. The Kotlin bridge returns share-sheet opening errors to Go (the `onUiAndWait` latch), and success on Android is honestly confirmed with a "Share sheet opened" toast. `ShareOriginalArchive` copies the archive to the app cache on Android (FileProvider `cache-path`); on Windows the file path goes straight to the clipboard (`CF_HDROP`), with the MIME type chosen by extension. Page sharing decodes the page from the archive at full resolution and gives it to `internal/share` (`CF_DIB` on Windows, PNG through the share sheet on Android).

Reconciliation: `library.Source` notifies an `Observer` after every successful scan (before the list and index are published) and after a delete through the app; the adapter in `internal/app` calls `userdata.Store.Reconcile` in one transaction:

1. records whose file is found lose the orphan mark (a changed fingerprint is updated);
2. a new file takes the record of a missing one if exactly one missing record and exactly one new file share the fingerprint (rename or move);
3. other missing records become orphans — unless the scan found no files at all;
4. orphans older than the retention period (`userdata.retention` setting, 30 days by default, 0 — forever) are deleted along with their data.

A failed scan changes nothing; only records of the current folder are touched. Files that failed to parse or are busy count as found.

### Tag overlay

`Gallery.Tags` holds the tags from `meta.json` and is cached in `library.db` as before. The user's changes are an overlay kept separately: `Gallery.Custom` (own tags in the order they were added) and `Gallery.Hidden` (hidden original tags), both `json:"-"`, so they never reach the scanner cache. Their source is the `user_tags(uid, kind, type, name, seq)` table in `user.db`, removed together with the work record. `EffectiveTags()` is the original tags without hidden ones plus own tags; `TagViews()` returns every tag with its origin for the edit mode. A hidden record for a tag that is no longer in `meta.json` is ignored.

`library.Source` applies the overlay through the `library.Overlay` interface (the adapter in `internal/app` reads `userdata.Store.Overlays` for the current folder key):

- `Scan`: walk → `Observer.Scanned` (reconciliation, moving by fingerprint) → `Overlay.Apply` to all, added and changed galleries → publish and update the index. A file moved by fingerprint comes as added and is indexed with its own tags in the same scan;
- `LoadCatalog`: `Apply` to the galleries from the catalog; the index already stores the overlay;
- `Refresh(k)` after an edit rereads one gallery's overlay, replaces it in the list (copy on write) and upserts it into the index; `Reindex` does the same for all galleries. Both take the scan lock, so a stale scan result can't overwrite an edit; a scan that starts meanwhile waits for them instead of being skipped.

`Services.EditTags` (always off the UI thread) checks the name (empty, over 100 characters, `"` → `ErrTagInvalid`) and duplicates against original tags, hidden ones included, and own tags (`ErrTagExists`), then calls `userdata.Ensure`, the operation and `Source.Refresh`. The gallery page talks to it through the `details.TagEditor` interface implemented in `Shell`; after a successful edit the current search is repeated.

In the search index a tag has an origin: `tags.src` is 0 for a visible original, 1 for an own tag, 2 for a hidden one. Words (`docs_fts.hay`) and suggestions use only 0 and 1. `search.Value.Scope` picks the area of a tag filter: effective tags for `tag:` and the type fields, own ones for `custom-tag:`, hidden ones for `hidden-tag:`. `MemIndex` keeps the same three sets and passes the same `search/indextest` checks.

The index in `library.db` stores the result of the overlay, so it must match `user.db`. `user.db` gets a random epoch when it is created (`meta.epoch`); `library.db` remembers the epoch its index was built with (`meta.overlay_epoch`, `none` without user data). At startup, if they differ (`user.db` restored from a backup, recreated after damage, unavailable), the library is reindexed in the background after `LoadCatalog` and the epoch is saved. Rebuilding the index from the scanner cache and changing the library folder reset the saved epoch.

Reading progress is the `progress(uid, page, page_index, total, finished, updated_at)` table in `user.db`, one row per work: the page's file name in the archive, its number and the page count when it was saved, and the "finished" mark. `app.ProgressService` keeps the positions of the current folder in memory (the Continue button and the menu read them on the UI thread) and writes to the database from a single background goroutine in order, so "finished" is never overwritten by an earlier position; positions are reloaded after reconciling with a scan and after changing the folder. `app.Resume` picks the page for Continue: by name first, then by number (the position may be inaccurate); for a finished work — the first page after the last one read, if it has appeared. The shell saves the position a second after a page change, when the reader closes and when the app goes to the background.

## Statistics and the Errors tab

`internal/stats` counts the library composition from a list of galleries with no widgets: `stats.Compute(ctx, galleries, Options)` returns numbers per block (`Result`) and a reference to each row (`RowRef`), and `stats.Query(row, filter)` builds the search query behind a row. Nothing is stored in SQL: the galleries in memory already carry the user's own and hidden tags (`EffectiveTags`), and a second implementation of the same rules in `library.db` would drift away from them. The sample is all galleries, or, with a filter, the keys that `search.Index` finds for the filter text (`internal/app.StatsService`: one background goroutine per request, a new request cancels the previous one, the screen drops an answer that is not for the latest request).

- **Rows and search.** A test checks for every row of a test library that `Index.Search(Query(row))` finds exactly the number in the row, with `MemIndex` and with `catalog`. A tag is quoted by `search.TagQuery`, the same function the gallery page uses. The upload year is counted in UTC and the growth in local time, the way search parses `uploaded:` and `added:`.
- **`missing:`.** The search field `missing:<tag type>`, `missing:tags` and `missing:meta` (and `-missing:…`) are answered from the effective tags and from `Gallery.HasMeta` — "a `meta.json` or `ComicInfo.xml` was found and parsed in the archive". The catalog stores it in `docs.has_meta`, so `schemaVersion` of `library.db` is 6: an older catalog is recreated and the library is scanned once.
- **Settings.** `stats.enabled` (whether to show the section; on by default), `stats.filter`, `stats.excluded`, `stats.blocks`, `stats.modes`, `stats.order`, `stats.largest`, `stats.summary.hidden`, `stats.bounds.pages`, `stats.bounds.size` in `storage.Settings` (JSON in one key per group; a damaged value gives the default and a log line). They are display settings, not data about works, so they are not in `user.db`.
- **Screen.** `internal/ui/screens` (`stats*.go`): rows are `statRow` widgets reused by index, a long top opens in a fixed-height `widget.List`. Counting results come back through `fyne.Do`. The screen recounts only if the library revision (`Shell.libRev`), the filter, the exclusions or the settings changed. When the section is turned off the screen is not destroyed: the tab is hidden, `StatsService.Cancel()` cancels a count in progress, and the screen state is kept for turning it back on.
- **Tabs.** `Shell` builds the tabs per platform (Windows: Statistics first; Android: after Search) and selects Library explicitly. The **Statistics** tab is present only while the section is enabled (`stats.enabled`): the settings checkbox saves the setting, hides or returns the tab to its platform place (keeping the selection), and cancels counting when turning it off. The **Errors** tab is inserted before Settings and removed when the error list becomes empty; if it is selected at that moment, Library is selected (unconditionally). Its label colour comes from `TabItem.SetImportance(widget.DangerImportance)`, a change in the Fyne copy (see `PATCHES.md`, "Tabs: label colour").

## Localization

User-visible texts live in `internal/i18n/locales/<lang>.json` (English is the fallback) and are taken with `i18n.T` / `i18n.N` in `internal/ui` only; a test fails on a string literal with Cyrillic in UI code, another one on a key missing from any language. The language is chosen once at startup (`ui.language` setting, otherwise the system language, otherwise English) before the screens are built; a change applies after a restart. Service packages don't know the language: their errors carry a kind and parameters, `err.Error()` is English technical text for the log, and the UI translates known kinds (`screens.ErrorText`, `screens.ProblemText`). Logs are in English. Fyne's own texts are switched to the app language by loading its translations under the system locale tag (`i18n.ApplyToFyne`). The Android browser gets the language in its settings and takes its strings from `res/values*/strings.xml` in that language.

A new language: `internal/i18n/locales/<lang>.json`, a copy of Fyne's `base.<lang>.json` in `internal/i18n/fyne/`, `android/app/src/main/res/values-<lang>/strings.xml`.

## Built-in browser

### Windows

```text
MangaReader ──launch──▶ firefox.exe -profile browser\profile
     ▲                        │
     │  127.0.0.1 + token     │ bridge@mangareader.app extension
     └────────────────────────┘ (download page address, commands)
```

- `tools/fetch-firefox` unpacks the Firefox ESR installer (`/ExtractDir`) into `browser\firefox`; the version and SHA-256 are pinned in code.
- On every start the app rewrites `browser\profile\user.js` (downloads folder = library folder, updates and telemetry off, dark theme) and rebuilds the `bridge@mangareader.app.xpi` extension from `internal/browser/ext`.
- The extension tells the app the address of the page a download started from, over `127.0.0.1` with a one-time token; the app writes it to the file's `:mangareader.source` NTFS stream.
- **Library availability.** `internal/availability` builds a thread-safe index from the current `library.Source` galleries (normalized `SourceURL` → key, normalized `Title`/`AltTitle` → key, display titles; orphan `user.db` records never enter it) and rebuilds it after every library list change (`Source.SetChangeHook`), keeping a monotonically increasing version and reading `browser.availability.*` settings from `storage.Settings` on every request. The bridge (`internal/browser/bridge.go`) exposes token-protected `GET /availability/state`, `GET /availability/works` and `POST /availability/open` (unknown keys are rejected; the open callback runs through `fyne.Do`, opens the work card in the shell and foregrounds the main window).
- The extension (`internal/browser/ext`) contains the shared `availability-core.js` (URL/title normalization, page marks in Shadow DOM, MutationObserver and SPA polling, current-page plate, blacklist, settings update, pause on hidden tabs), `content.js` (thin `runtime.sendMessage` transport) and `bg.js` (bridge polling/cache by version, `browserAction` badge for the active tab, click action, minimizing the window and calling `/availability/open` or `/show`). The manifest requests `<all_urls>` and declares the content script on `<all_urls>`.
- The Firefox window is found by process and gets the app window as its owner (Win32): on top of the app, minimized with it, no taskbar button.
- After the browser closes, Firefox's service values under `HKCU\Software\Mozilla\Firefox` that belong to the built-in instance are removed.

### Android

- GeckoView is added in `android/app/build.gradle.kts`; browser screens are Kotlin in `android/app/src/main/kotlin/io/github/mangareader/app/browser/` (`BrowserActivity`, `BrowserEngine`, `DownloadManager`, `DownloadService` and others).
- Go calls Kotlin and receives events via JNI (`internal/mobilebrowser`, `GoBridge.kt`): open the browser, clear data, report a download (path and page address).
- **Library availability.** The Gradle task `copyWebExtension` packs the shared `availability-core.js` and `content.js` together with the Android manifest and `bg-native.js` into APK assets (`assets/extensions/mangareader/`). `BrowserEngine.init` installs it as a built-in extension (`ensureBuiltIn`) without user prompts and sets `AvailabilityBridge` as its `WebExtension.MessageDelegate`; the background script forwards `runtime.sendMessage` messages through `runtime.sendNativeMessage` to Kotlin. `AvailabilityBridge` calls Go via new JNI functions (`GoBridge.nativeAvailabilityState/Works/Page/Open` → `internal/mobilebrowser`), runs calls off the UI thread and brings `GoNativeActivity` to the front. The native `BrowserToolbar` shows the availability icon whenever the feature is active for the page and the site is not blacklisted (filled on a URL match, outlined otherwise; hidden when disabled or blacklisted), and `BrowserActivity` shows a floating plate over GeckoView only on a URL match; both are refreshed on location/page-stop/tab changes and by a one-second poll through `AvailabilityPageJSON` (URL match only, `visible`/`show`, `show`, `current_page` and blacklist applied; title matching is not used for the current page). Content-script settings and marks update live via the same Go index and settings.
- Downloads are written to the chosen SAF folder by `DownloadService` (a foreground service with a notification), as `name.part` while downloading.
- No new third-party dependencies were added: the extension uses the already shipped Firefox and GeckoView WebExtension APIs, so `THIRD_PARTY_NOTICES.md` does not change.

## Version, build and CI

- The version lives only in `FyneApp.toml`; `internal/appversion` validates the format and computes `versionCode`. Details: [building.md](building.md#version).
- The `Makefile` wraps `go build`, `tools/android-build` and `tools/fetch-firefox`; it works from PowerShell, cmd and Git Bash (on Windows, commands run in `cmd.exe`).
- CI and releases: [`.github/workflows/`](../../.github/workflows/); release steps and keys: [building.md](building.md#releasing).
- Third-party components shipped in the packages are listed in [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md).

## OpenSpec

Requirements and decision history live in [`openspec/`](../../openspec/) ([OpenSpec](https://github.com/Fission-AI/OpenSpec)):

- `openspec/specs/<capability>/spec.md` — current requirements (what the app must do), with scenarios;
- `openspec/changes/archive/` — completed changes: proposal, design with alternatives, tasks;
- `openspec/config.yaml` — project context and rules for new changes (read by people and AI assistants alike).

How to work on a change: see [CONTRIBUTING](../../CONTRIBUTING.md).
