# Architecture

`keepkit` is a terminal TUI tracker for CLI tools built with [Bubble Tea](https://github.com/charmbracelet/bubbletea).
It is a pure TUI: `main.go` is a thin launcher that reads the tracker (`loader.LoadMeta()`),
sets up the error journal (`logx`) and starts the Bubble Tea model
(`model.New(meta).WithAppVersion(ver)` — the running binary's version, which drives the
self-check).
The only CLI surface is `--version`/`-V` and `--help`/`-h` (handled in `main.go`
before the TUI starts, so `keepkit` can be probed by version detectors — including
itself); any other argument errors out instead of booting the TUI.
`main.go` keeps the model `p.Run()` returns for one purpose: `RestartRequested()` is how
`[U] restart` after a self-update reaches `restartSelf()` (`restart.go` — the shared
`restartHint` const, the only piece both platforms use; `restart_unix.go` — `syscall.Exec`
plus the pure `resolveSelfPath` core, none of which the Windows build calls;
`restart_windows.go` — the print-and-exit degradation).
Both ends of that wiring sit in named functions outside `runTUI` — `newRootModel(meta, ver)`
and `restartIfRequested(final, restart)` — because `runTUI` needs a terminal and cannot be
tested, and those two lines are the whole path from the model logic to the user.

Three areas carry more rationale than fits here — updating a tool, self-update, and panel
`[3]`'s README pipeline. Their full text lives under `docs/design/`:
[`updating.md`](docs/design/updating.md), [`self-update.md`](docs/design/self-update.md)
and [`readme-pipeline.md`](docs/design/readme-pipeline.md).

## Package map

```mermaid
graph TD
    main[main.go] --> model
    main --> loader
    main --> logx
    main --> version
    main --> configdir
    model[internal/model] --> loader[internal/loader]
    model --> version[internal/version]
    model --> updater[internal/updater]
    model --> launcher[internal/launcher]
    model --> ui[internal/ui]
    model --> proc[internal/proc]
    model --> logx
    version --> loader
    version --> logx[internal/logx]
    version --> proc
    version --> configdir
    updater --> loader
    updater --> proc
    ui --> loader
    loader --> discovery[internal/discovery]
    model --> discovery
    discovery --> proc
    loader --> logx
    loader --> configdir
    logx --> configdir[internal/configdir]
```

| Package | Responsibility |
|---|---|
| `internal/configdir` | Resolve the base user-config dir: `~/.config/keepkit` on macOS/Linux (`$XDG_CONFIG_HOME` else `~/.config`), `%AppData%\keepkit` on Windows. Pure `baseFor(goos, …)` core + `Base()` wrapper; stdlib-only bottom leaf shared by `loader`/`version`/`logx`/`main` |
| `internal/discovery` | Read local inventories from Homebrew, Cargo, Go and npm and resolve the selected installation on subsequent runs |
| `internal/launcher` | Decide how to run a tracked tool in a new terminal tab: pure `planFor(env, command, toolName)` → `Plan{Argv, Fallback, Terminal}`, detection chain tmux → iTerm2 → Terminal.app → kitty → WezTerm → fallback; env-only, no subprocesses |
| `internal/loader` | Tracker persistence (`meta.yaml`), status lifecycle (`active → trying → inactive`, legacy values migrated on read), the one-tag-per-tool invariant (a legacy multi-tag list is truncated to its first entry on read), GitHub ref parsing (`NormalizeRepo`, `ParseToolRef`) |
| `internal/logx` | Session error journal: errors only, one lazily created file per session, imports only the stdlib-only `configdir` leaf. Package-level state — any package can log without threading a logger through |
| `internal/model` | The entire Bubble Tea model: TUI state, key handling, rendering |
| `internal/proc` | `DetachTTY` — run probes without a controlling terminal; `KillGroup` — process-group SIGKILL (plain `Kill` on Windows) |
| `internal/ui` | `Theme` — the app's ten semantic color roles — and `Styles`, the whole style set built from one theme by `NewStyles`; the two non-role palettes (`LanguageColor`, and `HeadingColors`/`ChromaColors` for panel `[3]`); `PlaceOverlay`, `StripANSI` |
| `internal/updater` | Detect the package manager that owns an installed binary and produce an update `Plan{Manager, Argv, Display}` |
| `internal/version` | Detect the installed version locally — `InstalledVersion(t) (ver, present)`; GitHub API with a 24-hour cache; semver comparison (`IsNewer`) and the card's version spelling (`DisplayVersion`); keepkit's own release check (`SelfRepo`, `SelfLatest`) |

`configdir`, `launcher`, `logx`, `proc`, `ui`, `updater` and `version` sit at the bottom of the import graph:
they know nothing about the TUI (`ui`, `updater` and `version` reach only into
`loader`/`proc`/`logx`). `configdir` is the lowest leaf (stdlib only), shared by
`loader`/`version`/`logx`/`main` for one config-dir resolution. GitHub ref parsing
is owned by `loader` (otherwise a `version ↔ loader` cycle would appear).

The `model` package is split across files within a single package:

| File | Contents |
|---|---|
| `model.go` | The `Model` struct, message types, `New`/`Init`/`Update`, selection and filtering helpers (`selectMeta`, `setFocus`, `searchMatches`, `filteredMeta`, `indexOfMeta`, `setHelpContent`) |
| `mode.go` | The `inputMode` enum and a handler per input mode |
| `commands.go` | Fetch commands, update streaming, local version probes and re-fetch predicates |
| `onboarding.go`, `onboarding_render.go` | First-run setup, repeat discovery, source selection, manual matches and atomic import |
| `toolbar.go` | Build label, theme selection and live previews |
| `buttons.go` | Styled controls, keyboard shortcuts, mouse targets and activation on release |
| `batch.go`, `batch_render.go` | Batch selection, preflight checks, command review, sequential execution, verification and the report overlay |
| `render.go` | `View`, panel/card/status-bar/gauge/overlay renderers, mouse handling. The two list/card builders return their line index alongside the text: `buildCard` → clickable lines, `buildToolRows` → the tool-index ↔ screen-line maps. Carries the single-entry `changelogRenderCache` — the card is rebuilt on every spinner frame, so the release-notes conversion must not repeat |
| `readme.go` | `renderReadme` — panel `[3]`'s pipeline: sanitize → preprocess → glamour, with a single-entry render cache; `chromaFormatterFor` maps the color profile onto chroma's formatter so a code fence's plate is not quantized away from the card's |
| `readme_clean.go` | `cleanReadmeMarkdown(text, about)` — the pure README preprocessor. Fenced blocks and inline spans are segmented out first (code is never rewritten), then badges, hrefs, HTML and emoji are removed from what is left, and finally the leading H1 (plus a slogan under it that repeats `about`) is dropped as a title page the card already shows |
| `readme_style.go` | `keepkitStyle(theme, dark, width)` — panel `[3]`'s glamour theme: the standard config cloned, its *chrome* re-accented from the `ui.Theme` it is handed and its *typography* (heading ladder, fence accents) taken from `ui`'s fixed README palette; `width` sizes the full-width divider |
| `textutil.go` | Pure text helpers (`wrapText`, `stripANSI`, `colorizeHelp`, `parseHelpEntries`, `markdownToLines` — the card's release-notes markdown → pre-wrapped tagged lines, `highlightSelection`/`selectedText`/`cutCells` — the mouse selection's paint and copy, …) |
| `browser.go` | Opening URLs per `GOOS` |

## Data flow

1. `loader.OpenTracker()` reads `~/.config/keepkit/meta.yaml` — the single source of
   tracked tools.
2. When `meta.yaml` is absent, `WithFirstRun` starts in `modeDiscover`.
   `Init` runs local discovery first and defers regular startup until import
   or skip. An empty file counts as an existing tracker.
3. Regular startup fetches local and remote data asynchronously. Pressing
   `d` opens discovery again, with tracked commands excluded. A scan is
   cancellable. Results carry their owning setup session so a late reply
   cannot change a newly opened review.
4. Import stages the entire selection, calls `Tracker.Save` once and replaces
   the model only on success. Each discovered tool keeps a `discovery.Ref`.
   Re-reading the manager record pins version checks and automatic update
   planning to the selected package. A custom `update_cmd` keeps precedence.

The event loop schedules up to four local probes and four repository checks
at once. It starts with the selected tool and moves newly selected tools to
the front of the waiting lists. Imports and token recovery share these limits.
Release notes and README navigation have two slots each. The initial README,
rate check, self-check, manual refreshes and update verification run separately.
Waiting jobs have no goroutine and start their timeout only when dispatched.
Superseded jobs release their slots on completion without changing the model.

Each tool has five data sources, split so local detection never waits on the network:

- **installed** — `fetchInstalledCmd`: manager metadata for imported tools, otherwise a local subprocess (`--version`/`-V`, with brew-directory
  and `cargo install --list` fallbacks that need no subprocess of the tool itself), always
  fired. It reports a version *and* whether the tool is present at all, so the card can tell
  "installed, version unknown" from "not installed";
- **remote** — `fetchRemoteCmd`: a single network pass via `version.GetRepoData`
  (release + repo card + languages), only when `github` is set;
- **changelog** — `fetchChangelogCmd`;
- **help** — `fetchHelpCmd`: `--help`/`-h`/`help` or `man <name>` depending on the panel mode.
  The `--help` probe spawns a subprocess, so it only runs when panel `[3]` actually
  shows help — `Init()` and `autoFetchCmdsForSelected` both skip it in README mode;
- **readme** — `fetchReadmeCmd`: `version.GetReadme`, only when `github` is set. Unlike
  the other four it is **lazy**: `Init()` seeds only the selected tool and
  `autoFetchCmdsForSelected` fires it on a selection move only while
  `helpMode == helpModeReadme`, so the request is spent per *visited* tool rather than
  per tracked tool. The whole `readmeMsg` (content or error) lands in `m.readmeData`, so
  a 404 or a rate limit is a session-cached negative; `[r]` in `[2]` clears the entry,
  and a token added in the `[a]` overlay drops the rate-limited ones so they can retry.
  The entry appears only when the response lands, so an in-flight request is tracked
  separately in `m.readmeLoading` — without it a `j`/`k` bounce back onto the same tool
  would spend a second request inside that window.

Message handlers merge without clobbering (installed never resets latest and vice
versa). On selection change `autoFetchCmdsForSelected()` fills in what's missing —
the pure predicates `needsInstalled`/`needsRemote`/`needsReadme` skip what is already
cached. `needsRemote` also settles on a **conclusive** answer: the `remoteMsg` handler
marks a tool in `m.remoteAnswered` when the version layer reports the pass as
conclusive (`RepoData.Conclusive` — the entry is fresh), because an empty `latest` is
itself the answer for a repo with neither releases nor tags and the missing-`Latest`
clause would otherwise re-dispatch on every cursor visit. The flag has to come from
that layer, and `Err` cannot stand in for it even now that every failure class arrives
named: a repo with no releases settles the tool with a nil `Err`, while a rate-limited
pass that served a stale card carries one while settling nothing. `m.repoStatus` is no
better — that same pass writes a status there too. A validated token clears the whole
marker set and refetches every tool with a repo, since nothing settled under the old
credential is settled under the new one — unless `GITHUB_TOKEN` is set, in which case
the handler stops right after saving. `SetToken` writes the config file that env
precedence shadows, so the accepted credential is not the one requests will carry, and
recovering on that basis would spend a three-request pass per tool at the anonymous
60/h ceiling.

The handler's data path is gated on `hasData || err == nil` — on *data*, not on the
error class. A pass that failed but still carried values up from the cache renders
them; gating on `ErrRateLimited` alone meant a 401 or a 5xx blanked a card the pass
had in hand.

Two commands in the `Init()` batch belong to no tool: `fetchRateCmd` (seeds the quota
gauge — warm-cache starts make no other request) and, on release builds only,
`selfCheckCmd` (keepkit's own latest release; see *Self-update and restart*). Both sit
at the front of the batch — the README seed has to stay its last element.

### Probe sandbox

A tracked tool may respond to `--help` by booting its own TUI — that must not shred
the `keepkit` screen. The protection has two layers:

1. every probe goes through `proc.DetachTTY` — its own session, no controlling
   terminal: the child's attempt to open `/dev/tty` gets `ENXIO` instead of toggling
   our terminal;
2. output is sanitized before it can reach a viewport: `ui.StripANSI` (the full
   escape-sequence grammar via `x/ansi.Strip`) + `cleanTerminalOutput` (drops stray
   control characters). A capture carrying the alt-screen signature (`ESC[?1049`,
   `isTUITakeover`) is discarded entirely.

A library that probes the terminal counts as the same hazard: `glamour.WithAutoStyle()`
is never used, because its termenv OSC background query reads stdin and races Bubble
Tea's input reader. Dark/light is resolved once at construction via lipgloss's cached
`HasDarkBackground()` (`m.darkBG`) and picks one of `keepkitStyle`'s two variants, which
glamour receives as a fixed `WithStyles`. The README body itself is bounded
(`readmeMaxBytes`) and sanitized before rendering.

Between the sanitizer and glamour sits `cleanReadmeMarkdown`, the house-style
preprocessor: a README is written for a browser, so badges, logos, `<picture>` wrappers,
hrefs nobody can click in a TTY and emoji a terminal font renders as tofu are removed
before rendering. It rests on one rule — **code is never rewritten** — because a fenced
block and an inline span are exactly how a README *shows* the markup being deleted, so
fences are segmented out (an unterminated one protects to EOF, since the
`readmeMaxBytes` cut can land mid-fence) and inline spans are masked for the duration.
Autolinks and bare URLs survive: there the URL *is* the content. Every rule that could
swallow ordinary prose is gated — a `[label]` form is unwrapped only for labels a
definition declared (ungated, `arr[i][j]` became `arri`), and a definition line is
deleted only when it cannot be part of a paragraph. Because the pass runs inside
`Update()` on up to `readmeMaxBytes`, no step in it may be superlinear;
`TestCleanReadmeMarkdownPathologicalInputIsFast` is the guard. `keepkitStyle` then
clones the standard config rather than building one, so a glamour upgrade that adds a
field cannot leave the panel with a hole in it — and because the package globals it
clones hold pointers that `styles.DefaultStyles` aliases, every override assigns a fresh
pointer instead of writing through a shared one.

## TUI state machine

Three panels with cycling focus: `[1] tools` (the list), `[2] brief` (the card),
`[3] readme` (the README/`--help`/`man`/update-log view, switched by `R`/`H`/`M` —
capitals as a set, so none of them collides with `r` refresh or the lowercase tracker
verbs, and all three fire from `[2]` as well as `[3]`; `m.helpMode` is global, not per
tool, and defaults to the README). `z` shares that gate as the fourth key that changes
what `[3]` is, but it changes the panel's *width* rather than its source, so it moves
no focus and fetches nothing (see the layout invariant below). Focus moves with `→`/`←`, the digits
`1`/`2`/`3`, or a mouse click; everything goes through `setFocus(f)`, which repaints
the tools list — the only viewport whose content depends on focus.

All modal state is a single field `m.mode inputMode` (15 values including `modeNormal`, `modeSearch`,
`modeEditNote`, `modeEditTags`, `modeTrack`, `modeConfirmUntrack`, `modeRename`,
`modeRunInput`, `modeConfirmUpdate`, `modeAPIStatus`, `modeTokenInput`, `modeHotkeys`, `modeBatch`, `modeDiscover`, `modeTheme`). Exactly one mode is active at
a time; `Update()` dispatches via `switch m.mode`, so keys that open other modes
structurally cannot fire inside another mode's input.

Key invariants:

- **A single list projection.** Row order (the "has update" group on top, then
  `meta.yaml` order; during search — the name/tag filter; with `space` pressed —
  grouped into sections instead, led by everything with a pending update, then each
  tag, untagged last) lives only in `searchMatches()`. The renderer, the selection
  index and the mouse row mapping all look through it — desync is impossible.
  `meta.yaml` on disk is never reordered. Sections are keyed case-insensitively,
  matching the search predicate; the updates section cuts across the tags because a
  tag says what a tool *is* while an update says what it *needs*.
- **The selection is a tool index, never a screen row.** The tag view inserts
  non-selectable divider header rows (`<tag> ─────…`), so the two units diverge — but only inside the
  maps `buildToolRows()` returns beside the content (`toolLine`, `lineTool`; the
  identity when grouping is off) and their consumers: `syncToolsViewport`, the mouse
  row mapping, and the page/half-page keys, whose step is a count of viewport rows.
  Navigation and every index-writing site keep working in tool indices. The maps are written by `setToolsContent()`, which is therefore the only
  place allowed to repaint the list content.
- **The cursor follows the tool, not the row.** An async version merge — or the
  `space` view toggle — can regroup the list; those paths capture the selected tool's
  name before the change and remap the index afterwards (`indexOfMeta`).
- **Search is a transaction.** `/` remembers `searchPrevName`; `enter` commits the
  selection (focus moves to the card), `esc` rolls the cursor back to the previous tool.
- **The card is a strip, not a column of labels.** `metricsStrip` lays installed /
  latest / maintenance / stars out as captioned columns on the `Surface` background,
  each cell centered in its column, re-flowing onto fewer columns as the panel narrows
  and standing down entirely below one column's worth of room. Every row it emits is
  exactly the panel's inner width, because a short row would break the fill into a
  ragged edge — and every segment of a filled row carries the background itself, since
  a lipgloss style applied *around* already-styled text cannot repaint what is inside
  it. The same rule governs the language band under it.
- **The language stack is a picture; the fields below it are not.** A distribution
  gets `languages · ● go 99% · ● shell 1%` and a full-width band under it holding the
  same shares in GitHub's own colors (`ui.LanguageColor`, one of the two palettes a
  theme switch must not repaint), closed by a blank row so the band reads as an edge rather
  than an underline. `status`, `tags` and `note` share one wrapped line under
  it, broken between whole cells — a cell carries ANSI, so a cut inside one would emit
  a broken escape into a viewport that re-emits its content verbatim.
- **Colors and previews.** `ui.Presets` defines the themes. `ui.NewStyles` maps
  the selected semantic colors to the styles exposed through `m.sty()`. The toolbar
  shares the Helpbar's rounded frame. Its height determines both the available
  panel height and the screen coordinates used for mouse input.
  Previewing a preset repaints the cached viewports and spinner. Escape restores the
  previous theme. Only confirmation writes the name to the `theme` file next to
  `meta.yaml`. `Preset.Paint` restores the canvas color after ANSI resets and
  resets each row independently for the terminal's incremental renderer.
  Language colors stay fixed. The default README uses KeepKit's heading and code
  palettes. Other presets select named Chroma styles to avoid Glamour's
  process-wide cache of the first custom style.
- **Buttons open overlays.** Mouse and keyboard dispatch through
  `Update`. The press and release must target the same button. `updates` and
  GitHub API sit in the Helpbar. The theme button opens a dropdown directly
  below it in the upper right. Dialogs and Brief show keyboard hints.
  In direct agterm sessions `ui.ButtonFrame` draws rounded edges and the API
  meter using Kitty graphics. The three-cell hotkey area stays filled. Hover
  extends the fill across the label. Other terminals use bracketed keys.
- **Card links are indexed, not parsed.** `buildCard()` returns the card text plus a
  `line → URL` map recorded while writing (line heights vary with wrapping), so a click
  on the title line (which carries the bare `owner/repo` beside the name, linked as the
  full ref) or on the changelog heading opens the browser — on `Release` without motion,
  never on `Press`, because the press anchors a drag and a drag begun on a link must
  copy. The changelog line is
  registered only when its `release notes ↗` affordance actually fit — a heading that
  looks like plain text must not open a browser. `handleMouse` rebuilds the map per
  click, which is why it can never describe stale content.
- **A mouse drag in `[2]`/`[3]` selects text and copies it on release.** `Press` anchors,
  `Motion` extends, `Release` writes the plain text to the clipboard through `copyCmd`
  (off the `Update` thread — the write shells out to `pbcopy`/`xclip`/PowerShell and can
  block). The drag belongs to the panel it was anchored in, so a release over `[1]` or
  outside the viewport still finalizes instead of stranding the highlight on screen, and
  any keystroke abandons it — a release is not always delivered. Coordinates are content
  coordinates, so the selection survives scrolling; the highlight is `ansi.Cut` plus
  reverse video applied per whole line, the strip-then-repaint rule that keeps a cut from
  landing inside an escape sequence.
- **The Helpbar is global.** It centers `t` track, `u` untrack, `m` rename,
  `?` keys and `q` quit between `updates` and GitHub API. The `updates` button
  shares its pending count with the Tools title. A folded self-update
  action gets priority over trailing hints. Each panel keeps its own shortcuts.
  The header pairs the name with the running version (`appVersionCell`), adds
  `↑` for a pending release and shows the palette beside the active theme.
  The GitHub API button shows a proportional usage meter and used/limit.
  When space is tight it drops the meter first, then the numbers.
  `version.TokenRejected()` adds a danger-colored `✕` to the API label
  even in the compact form (`renderRateMarker`).
  All three panels reserve the same `panelFooterRows` and keep the same `panelGutter` —
  one blank column between the frame and everything the panel draws, which in `[2]` and
  `[3]` is *all* content: `cardWidth()` and `helpWrapWidth()` are the single definitions
  of the two budgets, and `indentLines` applies the indent last, to whole finished
  lines, so it can never split an escape sequence or shift a card link's row.
  `calcListHeight()` is the single definition both `applyLayout` and the
  renderers use, so a drift there cannot push the status bar off screen.
- **One width core, one relayout.** `panelWidthsFor(zoom bool)` produces the panel
  widths — 20/46/34 normally, 20/30/50 under the `z` toggle — and `calcPanelWidths()`
  is the wrapper reading the session-only `m.helpZoom` view flag. Parameterizing the
  core (rather than copying a `Model` with the flag flipped) is what lets `toggleZoom`
  compare the two states: below ~82 columns the 15/30/30 minimum clamps make them
  identical, and the toggle then reports `too narrow to zoom` instead of flipping a
  flag nothing follows. That refusal gates **activation only**, like
  `toggleGroupByTag`'s — a session zoomed wide and then resized narrow must still be
  able to turn zoom off, or the flag is stranded on and the layout returns zoomed the
  moment the terminal grows. `applyLayout()` is the single relayout definition — the
  `WindowSizeMsg` handler is two assignments plus that call, so the resize path and the
  toggle cannot drift. Its one sharp edge: `prevWrapW` is captured from the *stored*
  `m.helpW`, so the capture must sit above the width recompute or the re-wrap guard is
  always false and `[3]` keeps stale wrapping.
- **A click's X picks the panel, `panelRow` decides whether it is on one at all.**
  The toolbar, the borders and the status bars share the panels' columns; with a
  scrolled viewport an unbounded row would map that chrome onto a list row or a card
  link. Both panels translate through the same helper.
- **`setHelpContent()` is the single recompute point for the help panel.** Entry
  navigation (`j`/`k`, `parseHelpEntries`, the `applySpotlight` spotlight) is
  recomputed only where the visible text actually changed; style-only repaints never
  reset the cursor. In README mode there are no entries — the glamour output is
  already styled, so `j`/`k` scroll.
- **`m.helpCache` is a `map[string][2]string` whose values are indexed by `m.helpMode`.** README content lives in
  a separate map (`m.readmeData`), so every index site is guarded by a README branch
  first — mode `2` would otherwise run off the end of the array.
- **One predicate decides who owns panel `[3]`.** An update log can claim the panel
  either per tool (the buffered tool is the selected one) or regardless of the
  selection (a self-update — keepkit is typically not tracked and the tracker may be
  empty). Both cases are the single argument-less `showsUpdateLog()`, used by the inset
  title, the render branch, the per-chunk repaint, `recordUpdateOutcome`'s repaint, the
  post-update verify repaint in the `installedMsg` handler, the `setHelpContent` entry
  gate and the help fetch, so they cannot disagree. That last one reads `metaSelected`,
  so it must be evaluated *after* the same handler's cursor remap: the version merge
  preceding it re-partitions the very list the index is resolved against, and the stale
  order both skips the repaint for the tool that just updated and paints its log over
  whichever tool now sits at its old row.
  Releasing a *completed* self-update's claim is `dismissSelfLog()`. What the title says is a second
  single definition, `updateLogTitle()`: `[3] update` while one runs, `[3] update
  finished` / `[3] update failed` once the session left an outcome behind, feeding the
  footer's source cell from the same string.

## Updating a tool (`enter` in `[2]`)

`updater.Detect` identifies the manager from the installed binary — the chain is
brew → go → cargo → pipx → uv → pnpm → bun → npm. Order matters twice: brew before
go, so a brew-installed Go binary is not misrouted to `go install`, and pnpm/bun
before npm, because both layouts contain `node_modules` segments the npm step would
otherwise claim (a bun global really did resolve to `npm install -g <pkg>`, which
installs a duplicate under npm's prefix). `update_cmd` from `meta.yaml` always wins
and runs via the platform shell — `sh -c`, or `cmd /c` on Windows, so a
`winget`/PowerShell command needs no Git Bash (`customPlan(goos, cmd)`, the pure
goos-parameterized core; `model.shellCommand` is its deliberate sibling on the run
path). Detection spawns subprocesses, so it runs as a `tea.Cmd`, never inside
`Update()`.

Five steps are path-convention based (cargo, pipx, uv, pnpm, bun) and take their
roots from `managerDirsFrom(getenv, home, goos)` (pure core, `resolveManagerDirs()`
wrapper — the `launcher.planFor` idiom): `$UV_TOOL_DIR`, `$PNPM_HOME` and
`$BUN_INSTALL` with per-platform defaults, plus home-derived `~/.cargo/bin` and
`~/.local/pipx/venvs` (no `$CARGO_HOME`/`$PIPX_HOME` — unchanged behaviour, and a
separate question from path resolution). Carrying all five is what lets
`detectFromPath` stop calling `homeDir()`, so its "no I/O, no environment" contract
holds literally. An empty field switches that step off, which is what makes the zero
value backwards compatible. That check lives inside `underDir`/`segmentUnder`, which
answer "no match" for an empty dir, rather than in a `!= ""` guard repeated at every
step: `filepath.Rel("", "bin/exa")` succeeds, so a relative path would otherwise read
as living under every disabled root.

The wrapper then expands symlinks in every root (`resolveDir`, keeping the raw path
when it does not resolve). This is load-bearing: `Detect` matches these roots against
a symlink-*resolved* binary path, so a root reached through a symlink — a relocated
`~/.bun`, a home on a secondary volume, `/home` under autofs — never matches. uv and
pnpm's shim/store layouts then merely lose the update offer, but bun and legacy pnpm
globals keep a plain `node_modules/<pkg>` segment, so npm claims them and offers the
duplicate install this chain exists to prevent.

pnpm needs a second signal: its
global bins are cmd-shim shell scripts, not symlinks, so `Detect` does a bounded
best-effort read of the binary (only under `$PNPM_HOME`) and passes the
`# cmd-shim-target=` path into the core exactly as `go version -m` output rides in.
A file over the 8 KiB cap is rejected whole rather than parsed truncated — a cut
inside the marker line shortens the path, and a shortened package name is a
confidently wrong update command rather than the honest degradation everything
else in the chain falls back to.

When the tool has no binary of its own on PATH, one fallback runs before
`ErrUnknownManager`: a `Cellar/<name>`/`Caskroom/<name>` directory means brew owns
the name, so the plan is `brew upgrade <name>`. That is the `rust` case — the
formula ships `rustc` and `cargo`, so `LookPath("rust")` can only miss.

Output streaming uses the "channel + re-subscribe" idiom, with no `*tea.Program`: a
goroutine reads the merged stdout+stderr to EOF (`streamLines`, splitting on `\n`
**and** `\r` — brew/npm progress bars collapse into one updating line), then
`cmd.Wait()`, then a final `updateLine{done, err}` item and `close(ch)` — the order
is mandatory, `Wait` before the pipe is drained is forbidden by `os/exec`.
`waitForChunkCmd` does one receive from the channel and re-creates itself. The log
lives in `[3] Update` (a ~500-line buffer); the 10-minute deadline ends with
`proc.KillGroup` on the process group — on **unix**. On Windows `KillGroup` can only
kill the direct child. Cancellation also closes the read end of the output pipe
so a surviving descendant cannot block the queue. The final message carries
the context error to distinguish timeout and cancellation from an ordinary exit.


## Self-update and restart (`U` / `X`)

keepkit watches its own releases and installs one through the same pipeline as
`enter` in `[2]`. **The main case is a keepkit that is not tracked**, which is what
shapes the design: no step in this path may depend on `meta.yaml`, on a selection
or on a card.

`WithAppVersion(v)` injects the running binary's version (a builder, not a `New`
parameter — the zero value leaves the feature off, so the hundred-odd existing `New(`
call sites in tests were untouched). `selfCheckEnabled()` — non-empty, not `"dev"`, and not a
working-copy version (a Go pseudo-version tail or any `+dirty` build metadata, both of
which `go build .` stamps since Go 1.24) — is the one gate: a dev build makes no request
and shows no UI. `selfCheckCmd` calls
`version.SelfLatest()` (one release-only request per 24-hour window, with its own
`ReleaseCheckedAt` timestamp so it can never mark a repo card as fresh-but-blank) and
the handler compares the tag against `appVersion` — deliberately not against the
locally detected installed version, whose fallbacks can report a version that is not
the one this process is running.

The banner is a five-state machine (`selfState`: none → offered → dismissed, and
updated → later) with **no "updating" member**: whether a self-update is in flight is
derived from the pipeline itself (`selfUpdating()`), so the two cannot drift. Every
site that asks "is this keepkit's own update?" asks one predicate,
`isSelfUpdate(name)` = the target name *and* the version gate — the name says which
kind of update it is, the gate says whether that kind exists on this build, and a
name-only test would switch the entire feature on for a dev build through `enter` on a
tracked `keepkit` row. `U` acts
(detect, or restart once updated), `X` folds the banner into a compact cell next to the
quota gauge — a fold, not a cancel, since `U` stays reachable there for the rest of the
session, and the cell outranks both the gauge and the trailing hints so it survives the
80-column baseline. Nothing is written to disk. One update runs at a time in both
directions: `U` and `enter` both refuse — with a status message, not silently — while any
update is running. `U` checks the banner state *before* that refusal, though: with no
banner up the key is unbound, and since `selfNone` is the only state a dev build ever
reaches, answering there would give a build with the feature off one audible piece of
it.

Detection, the confirm dialog and the streaming log are the tool-update machinery
(`enter` in `[2]`), and the way the self case fits into it is a **name**, not a
parallel path: the detection result carries the target, the handler stores it as
`updateTarget`, and everything downstream — the confirm dialog, its status bar, the
log's claim on panel `[3]`, the completion handler — keys off that name instead of
`selectedMeta()`, which an untracked keepkit (or an empty tracker) cannot answer. So an
update of keepkit is a self-update whichever key started it, `enter` on a tracked
keepkit row included — on a build where the feature is live; with it gated off that
same keypress stays a plain tool update end to end (no panel-owning log, no banner, no
restart to offer). Two gates still differ: a landed detection must match the selection
only on the tool path (`acceptsUpdateDetect`; both paths refuse while an update runs or
an input mode owns the keyboard, since the answer can arrive seconds later and a dialog
opening under an editor would steal its keystrokes), and the completion handler settles
the self case ahead of the `toolByName` lookup whose early return would otherwise drop
the message for an untracked keepkit — leaving the update silently finished and `[U]
restart` unreachable. Failure writes no banner state at all: the banner reappears by
itself once the in-flight flag clears, so `U` is the retry, a fold stays folded, and an
earlier restart offer survives — while forcing "offered" there could only walk one of
those back, or announce an update with no version behind it.

Restart itself is a flag, not an exec: `U` sets `restartRequested` and returns
`tea.Quit`, and `main` re-execs only after `p.Run()` returned — Bubble Tea has restored
the terminal by then, whereas exec'ing from inside `Update` would hand the new process
an alt screen it never opened. `syscall.Exec` with the same argv and environment keeps
the pid, the terminal tab and the tmux pane. Which binary to exec is decided by the
pure `resolveSelfPath`, mirroring how a shell resolves the typed command: an argv0
carrying a path separator is used as-is when it exists, a bare argv0 goes through
`LookPath` **first** (accepting the hit only when it names the same program as
`os.Executable()`, since argv0 comes from the parent and a wrapper could point it at
anything), and `os.Executable()` is only the fallback. That order matters on
Linux, where `os.Executable()` reads `/proc/self/exe` symlink-resolved and can still
name the live *old* binary after a keg-style upgrade — exec'ing it would loop restart
into the same banner. On Windows there is no image-replacing exec, so `restartSelf`
degrades to printing `keepkit updated — run keepkit again` and exiting; the same hint
covers a unix resolution or exec failure (on stdout, exit code 0 — the update did
succeed).

## Running a tool (`enter`)

`enter` in `[1] Tools` opens a one-line prompt (prefilled with the last command
dispatched for the tool this session, else the tool name) and launches the
command. `launcher.Detect` picks the path from the environment alone — no
subprocesses, so unlike every probe it is safe inside `Update()`. A tab plan
runs its argv as a `tea.Cmd` through `proc.DetachTTY` with a 10-second ceiling
(`proc.KillGroup` on the process group when it fires — mostly for osascript
blocked on the macOS Automation dialog); a `Fallback` plan — terminals with no
scripting API, and native Windows — runs the command in the current window via
`tea.ExecProcess` (`sh -c` / `cmd /c`): keepkit suspends and resumes when the
tool exits.

An adapter failure **auto-falls back** to `tea.ExecProcess`, so the tool still
launches — but only from `modeNormal`: the result can arrive seconds after
enter, and seizing the terminal under an open editor or overlay would send the
user's keystrokes to the spawned shell. Under any other mode the fallback is
deferred, not dropped: it fires — with a visible status message — on the
keystroke that closes the mode, going straight to the exec fallback (the
failing adapter plan is never re-run). One adapter launch runs at a time (`m.launchingFor`, the
launch twin of `updatingFor`). Working directories differ by path: a tab opens
in the new shell's default cwd, the fallback inherits keepkit's. A non-zero
exit of the tool itself is a status message only — never logged.

## GitHub API

Without a token — 60 requests/hour per IP, with a token — 5000. A tool with `github`
costs 3 requests at startup (a 4th for a repo whose `/releases/latest` answers 404 —
the tags fallback below), plus one lazy request for the README of the tool opened
in panel `[3]` (`GET /repos/{owner}/{repo}/readme` with
`Accept: application/vnd.github.raw+json` — `doGH` only defaults `Accept` when the
caller left it empty). On a release build the self-check adds one release-only request
per 24-hour window; a tracked keepkit shares that cache entry, so a fresh full pass
makes the check free. Token: `GITHUB_TOKEN` from the environment always wins over the
`~/.config/keepkit/token` file (`0600`); a token entered in the TUI is validated with a
`/rate_limit` request before being written to disk.

- Overlapping release requests from the card, changelog and self-check
  share one HTTP call per repository and credential. The shared result
  expires as soon as the call finishes.
- **`doGHWithToken`** — the single auth point: headers, the 5-second client, reading the
  rate-limit headers of every response. **On a 401 to a request that carried a token
  it marks the credential rejected and retries the same request once without it.** An
  expired token is strictly worse than no token — the same URLs answer 200
  unauthenticated — so a blackout degrades into a working 60 req/h session instead.
  `FetchRateWithToken` deliberately bypasses `doGH`: validation is the one caller that
  must observe a 401 rather than survive it, or a dead token would be persisted.
- **The rejection is a value, not a bool** (`rejectedToken`), so it needs no lifecycle:
  a new token differs from it, a cleared one is empty, and a bad `GITHUB_TOKEN` that
  cannot be unset is suppressed by the same comparison. Only `resolveToken` for API requests
  applies it; `Token`/`TokenSource` read the raw core, so the `[a]`
  overlay keeps the source and the mask that identify which credential to replace. The
  token file is never deleted.
- **The rate-limit snapshot** is updated through `mergeRateObservation`: an
  "optimistic" observation from `/rate_limit` cannot roll back the per-request
  header readings within the same window.
- **The failure taxonomy is closed.** `ErrRateLimited` for 403/429 with
  `X-RateLimit-Remaining: 0` from the response's own headers, `ErrTokenInvalid` for a
  401, a generic `HTTP %d` for everything else — "transient" is the absence of a name,
  since 5xx, timeout and DNS all mean "try later" and the UI cannot tell them apart.
  `RepoData.Err` carries the more actionable of the two core fetches' errors
  (`pickFetchErr`: rate limit outranks transient, `errNoReleases` never participates);
  it used to carry `ErrRateLimited` or nil, which is how a dead token stayed invisible.
  The card shows "rate limited — press [a]" and already-loaded data is not erased.
- **The cache** (`cache.json`, 24h TTL): every read-modify-write goes through
  `updateCacheEntry(repo, mutate)` — under a mutex, check the file, merge, write
  back. Readers share one decoded snapshot while the file identity, size and
  modification time match. Each caller gets its own language map. Writers
  work with a private copy of the full cache. `SaveCache` writes a private temporary file alongside `cache.json`, closes
  it and renames it into place. Readers can use the previous complete snapshot
  during a write. The mutex serializes merges within a single process. `mutate`
  always mutates a copy of the existing entry instead of building a `CacheEntry{…}`
  literal — a literal silently drops the fields that writer does not know about. The
  card requires a fresh `CheckedAt`, a populated `RepoStatus` and no pending
  `RetryCard`. A failed forced check of a fresh card marks it for retry unless
  a concurrent check has already refreshed it. Only a conclusive card check
  clears that marker. README uses `ReadmeCheckedAt`, while the self-check and
  successful release-note fetches use `ReleaseCheckedAt`. A 404 on
  `/releases/latest` is
  remembered in a flag (`ReleaseMissing`, maintained by all three release writers —
  including the changelog fetch, which is the only one still asking once the card is
  fresh — through the one shared `applyReleaseOutcome`, so no writer can keep half of
  the contract) and never by clearing the release tuple the card shows, so the self-check's
  banner goes quiet while a tracked keepkit keeps its `latest:` line, its date and its
  changelog.
- **A repo with tags but no release still gets a `latest`.** On `errNoReleases` — and
  only after the total-failure return, so a rate-limited pass spends nothing —
  `fetchLatestTag` reads the first page of `/tags` and takes the semver maximum (that
  list is ordered by creation, so `v1.9.0` precedes `v1.10.0`). The tag fills `Latest`
  alone, beside `applyReleaseOutcome` and never through it: `ReleaseMissing` stays true
  (a tag is not a release, so the self-check keeps quiet), the write is skipped when the
  entry still carries a release tuple (a tag over preserved notes would render a hybrid
  card), and a failed tags request has no vote in the `conclusive` decision, degrading
  to the previous blank-`Latest` outcome instead of re-spending the card requests every
  launch.
  Force refresh (`r`) skips only the freshness check, keeping the merge and the
  guard against poisoning the cache with an empty response.

## Storage

The base dir comes from `configdir.Base()`: `~/.config/keepkit` on macOS and Linux (`$XDG_CONFIG_HOME` else `~/.config`), `%AppData%\keepkit` on Windows. Paths below use the macOS/Linux form.

| Data | Path |
|---|---|
| Tracker metadata | `~/.config/keepkit/meta.yaml` |
| Version, README and self-check cache (24h TTL each, separate timestamps) | `~/.config/keepkit/cache.json` |
| GitHub token (`0600`) | `~/.config/keepkit/token` |
| Session error log | `~/.config/keepkit/logs/keepkit-<timestamp>.log` |
| Pre-migration tracker copy (written once, when a load dropped tags) | `~/.config/keepkit/meta.yaml.bak` |

`Tracker.Save` takes a nonblocking OS lock on `meta.yaml.lock` and compares
the current file to the exact bytes seen by this session, including comments.
The separate lock file survives atomic replacement. Closing the handle releases
the lock. External editors do not participate in locking. A private synced
temporary file publishes the previous valid contents to `meta.yaml.previous`
before another rename replaces `meta.yaml`. The TUI commits staged edits only
after success. Interactive recovery validates the backup, requests confirmation,
checks both files again under the lock and stores the damaged original in
`meta.yaml.damaged-*` before publishing the replacement.

## Error journal (`logx`)

Errors only; the file is created lazily on the first write — a session with no errors
leaves no file, so the presence of a file is itself the signal. The filename carries a
colon-free zero-padded timestamp: lexicographic order equals chronological order,
which is what `Cleanup()` relies on (the 20 most recent are kept). `logx.Recover` is
hooked deeper than Bubble Tea's own recover (inside `Update`, `View` and every
command via `safeCmd`; `execToolCmd` is the one unwrapped cmd — `tea.ExecProcess`
only constructs the exec message, nothing there can panic): it records the panic
with a stack trace and **re-panics** so
Bubble Tea restores the terminal correctly. The logger's own failures are swallowed
silently.

## Testing

Tests never touch the real config, and the guarantee is per *test binary*: every
package whose tests can reach a writable path installs the redirect in its `TestMain`,
not in individual tests. Three exported seams share one shape —
`Set…ForTesting(dir) (restore func())`, where `restore` reverts to the previous
override, so a per-test override nests inside the package-wide one:
`logx.SetDirForTesting` (session logs), `loader.SetConfigDirForTesting` (`meta.yaml`)
and `version.SetConfigDirForTesting` (`cache.json`, `token`). They are exported
because the package that can reach a file is usually not the one that owns it: a
`model` test driving the tags or track handlers ends up in `loader.SaveMeta`, which
rewrites the tracker wholesale. A `TestConfigDirIsolated` test in each of those
packages fails if the isolation is ever dropped.

Per-test setup still uses the internal seams: `testConfigDir`, `testCacheDir`,
`testTokenDir`, `testAPIBase`, `testBrewPrefix` (one copy in `version`, a second in
`updater` — each private to its package), `updater`'s `testHomeDir`, and
`model`'s `testReadmeStyle` (routes the renderer through a named standard style
instead of `keepkitStyle`; an unknown name forces the glamour construction failure,
which is how the plain-text fallback is covered) and `model`'s `writeClipboard` (the
clipboard write itself, so the copy path is driven without a real clipboard).
`testAPIBase` is private to `version`, so a `model`
test cannot redirect a fetch at an httptest server — a network command is executed
there only when the cache can answer it (`seedSelfReleaseCache` for the self-check);
otherwise `Init` batches are asserted by length, never run.

Config paths are not the only leakable process-global state. `version.rejectedToken`
is the other: a test that leaves a rejection standing strips `Authorization` from every
later test in the same binary, which is deterministic contamination rather than a
flake. `resetTokenState` clears it on both ends and every test that provokes a 401 goes
through it. The races are real (mutexes in `version`, `logx`), so tests always run with
`-race`:

```bash
go test -race ./...
```
