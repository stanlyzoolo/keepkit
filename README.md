<p align="center">
  <img src="assets/keepkit-wordmark.svg" alt="keepkit" width="420">
</p>

<p align="center">
  <a href="https://github.com/stanlyzoolo/keepkit/actions/workflows/ci.yml"><img src="https://github.com/stanlyzoolo/keepkit/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/stanlyzoolo/keepkit/releases/latest"><img src="https://img.shields.io/github/v/release/stanlyzoolo/keepkit" alt="Latest release"></a>
  <a href="https://goreportcard.com/report/github.com/stanlyzoolo/keepkit"><img src="https://goreportcard.com/badge/github.com/stanlyzoolo/keepkit" alt="Go Report Card"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/stanlyzoolo/keepkit" alt="Go version">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/stanlyzoolo/keepkit" alt="License"></a>
</p>

**keepkit** is a lightweight TUI for tracking versions of your favorite tools.
It keeps your kit in one list: installed and latest versions side by side, repository
cards, notes and tags — and updates an outdated tool right from the interface.
Pure TUI, no subcommands; the only flags are `--version` and `--help`.

![KeepKit groups tools by tag, previews color themes, zooms the README and opens the update queue](demo/hero.gif)

## Contents

- [Key features](#key-features)
- [Installation](#installation)
- [Usage](#usage)
- [Updating tools](#updating-tools)
- [Updating keepkit itself](#updating-keepkit-itself)
- [GitHub API and token](#github-api-and-token)
- [Data storage](#data-storage)
- [Architecture](#architecture)
- [Stack](#stack)
- [Contributing](#contributing)
- [License](#license)

## Key features

- **Discover installed tools** — import from Homebrew, Cargo, Go and npm on
  first launch or press `d` to add more later.
- **Review a batch** — press `4` to inspect update commands, verify results
  and resume unfinished selections after restarting.
- **Choose a theme** — press `T` to preview and save one of 11 palettes.
- **Track your tools** — add by GitHub URL or short name, cycle statuses
  (`active` / `trying` / `inactive`), keep a note and one tag per tool; `m` renames a
  tool when the binary name differs from the repo name (e.g. `claude-code` → `claude`),
  which is what makes its installed version resolve
- **Versions at a glance** — every row carries the installed version in its own
  right-hand column (detected locally, with Homebrew and cargo fallbacks for tools
  that won't answer `--version`); the latest release comes from GitHub. Outdated
  tools are marked `↑`, gathered at the top of the list, and counted in the panel
  title and the status bar
- **Update from inside the TUI** — `enter` on the card detects the package manager
  (brew / go / cargo / pipx / uv / pnpm / bun / npm, or `update_cmd` from
  `meta.yaml`), asks for
  confirmation and streams the command output into panel `[3]` in real time
- **Self-update** — when a newer keepkit release exists, the status bar offers it;
  after the update one more key restarts keepkit in place, in the same terminal tab
- **Docs panel** — panel `[3]` switches between the rendered repository README,
  `--help` output and the `man` page by hotkeys; in `--help` / `man` mode `j` / `k`
  walk flags and subcommands with the current entry spotlighted. Every README is
  rendered in one house style: badges, logos, HTML wrappers, unclickable link URLs,
  the pictographic emoji a terminal font cannot draw and the title page the card
  already shows are stripped, and the headings follow keepkit's own palette — code
  samples are left exactly as written
- **Clickable card** — the repository and release links on the tool card open in the
  browser by mouse click, or by hotkeys for the repo and changelog pages
- **Select and copy** — drag with the mouse in the brief card or the docs panel to
  select text; releasing the button copies the plain text to the system clipboard,
  with a confirmation in the status bar
- **Language stack** — the card names a repository's languages with their shares and
  draws them as a proportional band in GitHub's own per-language colors
- **Tags and grouping** — one tag per tool; `space` regroups the flat list under
  section headers, led by everything with a pending update, and back
- **Run tools** — launch any tracked tool in a new terminal tab (tmux / iTerm2 /
  kitty / WezTerm / Terminal.app) or in the current window, without leaving keepkit
- **Search** — `/` filters by name and tag with match highlighting and an `N/M` counter
- **GitHub API token** — a quota gauge in the Helpbar, plus token management in
  the `a` overlay, lifts the anonymous 60 requests/hour to 5000
- **Session error log** — errors (and only errors) are journaled to a per-session
  file, so a misbehaving session can be researched after the fact; no errors — no file
- **Mouse support** — scroll, focus panels, select tools, drag to copy, follow
  card links and open overlays from the bottom row

The status bar carries the keys that mean the same thing in every panel, each
panel's own actions sit in its footer, and `?` opens the full hotkeys overlay —
every keybinding, grouped by panel. The running build appears in the top toolbar.
The theme button and color swatches sit at the top right.

## Installation

### Homebrew (macOS / Linux)

```bash
brew install stanlyzoolo/apps/keepkit
```

Or tap once and install by name:

```bash
brew tap stanlyzoolo/apps
brew install keepkit
```

Upgrade later with `brew upgrade keepkit`.

### go install

Requires Go 1.25+:

```bash
go install github.com/stanlyzoolo/keepkit@latest
```

The binary lands in `~/go/bin/keepkit` (make sure `~/go/bin` is on your `PATH`).

### Prebuilt binaries

Archives for macOS, Linux and Windows (amd64 / arm64) are attached to every
[GitHub release](https://github.com/stanlyzoolo/keepkit/releases/latest). Unpack and
put `keepkit` on your `PATH`.

### From source

```bash
git clone https://github.com/stanlyzoolo/keepkit
cd keepkit
go install .
```

Note: a build from a working copy is a *dev* build — the self-update check is off
by design.

## Usage

### First run

When `meta.yaml` is missing, KeepKit checks local Homebrew formulae, Cargo
installs, Go binaries and global npm packages. It reads package metadata
without starting the tools. Nothing is installed or upgraded during import.

- **Quick start** — use `↑↓` and `space` to choose sources. Press `enter` to
  track all direct installs or `esc` to continue without saving.
- **Review** — press `r` to choose individual tools. Use `space` to toggle a row,
  `a` to select or clear all visible rows, `s` to change sources and `d` to
  show or hide Homebrew dependencies. For duplicate commands, `←→` switches
  installations. Press `enter` to save the selection.
- **Manual entry** — press `t` and type a command, package name, `owner/repo`
  or GitHub URL. Check the match, switch copies with `tab` and press `enter`.

After import, KeepKit checks GitHub for tools with a linked repository.
Tools without a known repository still show their local version when available.
KeepKit can automatically update imported Cargo tools from crates.io. For
Git, local paths and other registries, set an explicit `update_cmd` to
preserve the original source.

Large imports can use up the [GitHub quota](#github-api-and-token).

Press `d` from the main screen to discover more tools later. Review skips
tracked commands. An existing empty tracker opens normally.
If a scan fails, press `s` in review to see which manager needs attention.
Other managers remain available. If none appear, check that your terminal
can find `brew`, `cargo`, `go` or `npm` on `PATH`.

### Main screen

The toolbar shows the running
version next to `keepkit`. An `↑` beside the version signals a newer release.
Click a button or press its key to open an overlay. Each overlay shows its own shortcuts.

- **`4` updates** opens the [update queue](#updating-tools). The count beside
  the label (e.g. `3↑`) shows how many tracked tools have a newer release.
- **`a` GitHub API** opens the rate limit and token dialog. Press `e` to enter
  a masked token, then `enter` to validate and save. Use `d` to remove a saved
  configuration token. A shell-provided `GITHUB_TOKEN` takes precedence.
- **`T` Theme** opens a dropdown below the current theme. Use the arrows, `j` / `k`
  or the mouse wheel to preview, then press `enter` or click a theme to save it.
  Press `esc` to restore the previous colors. Lowercase `t` still tracks a tool.
- **`?` Keys** lists the shortcuts for each panel.

KeepKit uses the terminal background by default. The other ten presets include
Gruvbox Dark, Nord, Catppuccin Mocha, Dracula, Tokyo Night, Kanagawa Wave,
One Dark, Rosé Pine Dawn, Solarized Light and GitHub Light. Each supplies its
own background inside the app.

### Panels

- **`[1] Tools`** — the tracker list, each row carrying its installed version:
  search, tag grouping, track / untrack / rename, and `enter` to run the selected
  tool.
- **`[2] Brief`** — the tool card: the tool's name and repo, its tagline, then a
  metrics strip (installed / latest / maintenance / stars) and a line carrying
  languages, status, tag and note. From here `enter` installs a pending release, the
  repo or changelog opens in the browser, and the card data is force-refreshed.
- **`[3] Readme / Help / Man`** — the docs panel: the rendered repository README (the
  default, `R`), the tool's `--help` output (`H`) or its `man` page (`M`) — the three
  sources are capitals, so none collides with `r` refresh or `m` rename. A README is cleaned up
  before rendering — badges, logos, HTML and pictographic emoji go, link text stays
  without its URL, the title (and a slogan under it that only repeats the card's own)
  is dropped so the panel opens on the first sentence that says something new, and
  code blocks are untouched. `z` widens this panel at the card's expense and back —
  from `[2]` or `[3]`, the same two focuses `R`/`H`/`M` fire from, since it is another
  key that changes what this panel is; on a terminal too narrow for the split to move
  it says so instead. While an update runs, this panel shows its live log
  instead, and keeps it afterwards under a line saying how the update ended.

Focus moves with `←` / `→` or the digits `1` / `2` / `3` (each panel's number is in
its title, and the focused panel is marked with `▸` as well as by color). The Helpbar keeps
`t` track, `u` untrack, `m` rename, `?` keys and `q` quit between `updates` on the left
and GitHub API on the right.
Everything panel-local sits in
that panel's own footer: `/` filter, `enter` run and `space` group in `[1]`, the
card's actions in `[2]`. Press `?` any time for the full hotkeys overlay, grouped by
panel.

When you enter a GitHub URL (`https://github.com/owner/repo`, with `.git`, without a
scheme, or in SSH form `git@github.com:owner/repo.git`), keepkit puts the short tool
name into `name` and the normalized `github.com/owner/repo` into the `github` field.
A new tool gets the `trying` status.

The `name` field is also what keepkit probes locally: the installed version comes from
running `<name> --version`, then `-V`, then the `Caskroom/<name>` / `Cellar/<name>`
directory, then `cargo install --list`. So when a repo is not named after the binary it
installs — `anthropics/claude-code` ships `claude` — every probe misses and the row
carries no version. Press `m` and rename the tool to the binary's own name: `github`
keeps pointing at the repo, so nothing about the release data changes, while the
installed version, the `↑` marker and the comparison behind it start working.

## Updating tools

Press `enter` in Brief to check why a tool has no update offer. The status bar
distinguishes a missing installation, an unknown version, a missing repository,
a failed GitHub check and an unsupported version format. Press `r` to refresh
after correcting a problem or `a` to check the GitHub quota.

Press `4` from any panel to update several tools. The list includes tools marked
`↑` and follows the order in Tools. KeepKit itself stays separate. Tools with a
custom `update_cmd` start unchecked.

![Selecting three tools, reviewing Homebrew commands and verifying the new versions](demo/update.gif)

*Both demos use [sample data and a simulated package manager](demo/session.py).*

The bottom of the dialog shows the available shortcuts for each step. Press
`?` for details and `?` or `esc` to return to the same selection and scroll position.

1. Move with `j` / `k` or the arrows. Press `space` to toggle a tool, `a` to
   select all or clear the selection, and `r` to reload the list.
2. Press `enter` to check installed versions, identify package managers and
   review the commands. Scroll with `j` / `k`. Press `esc` to go back.
3. Press `y` to run the reviewed commands one at a time. A failure leaves the
   remaining queue running. Press `s` to stop after the current tool.
   For a stuck command, press `s` and then `x` to force it to stop.
   This can leave an installation incomplete. After a forced stop or a
   10-minute timeout, KeepKit checks the installed version and stops the queue.
   Check the package manager before retrying. Detached processes and children
   of Windows command wrappers may still be running.
4. The report lists verified upgrades, failures and skipped tools. Press `r` to
   check only failed tools again, then `y` to confirm the new plan. Press `esc`
   to return to the collection. After stopping, press `c` in the report to
   review only the tools that never started.

If KeepKit closes mid-update, check whether the package manager is still
running before continuing. Wait for update checks to finish, open `4` and
press `c` to select unfinished tools that still have an update. Review with
`enter` and confirm with `y`. KeepKit saves only tool names in `queue.json`.
It builds commands from the current configuration. A new confirmed queue
replaces the previous selection.

The target comes from the release shown on the card. A package manager may
still offer an older version. KeepKit checks the installed version again after
each successful command and reports an unchanged or partial upgrade as a failure.

### Updating one tool

After the command exits successfully, the Helpbar shows `verifying` until
the version check finishes or the message clears. Press any key to dismiss
a hint. Update and refresh diagnostics stay visible for up to four seconds.
Panel 3 keeps the command result and the version found on disk.
A warning means the version stayed the same or KeepKit could not verify the
change. A downgrade or missing installation is marked with `✕`.

When the installed version lags behind the latest release (the `↑` marker), press
`enter` on the tool card. keepkit detects the package manager the binary was
installed with:

- `brew` — a `/Cellar/<formula>/…` path → `brew upgrade <formula>`;
- `go` — buildinfo (`go version -m`) with a `path` field → `go install <module>@latest`;
- `cargo` — a binary in `~/.cargo/bin` → `cargo install <crate>`;
- `pipx` — a venv in `~/.local/pipx/venvs/<pkg>/` → `pipx upgrade <pkg>`;
- `uv` — a tool under `$UV_TOOL_DIR` (default `~/.local/share/uv/tools/<pkg>/`) →
  `uv tool upgrade <pkg>`;
- `pnpm` — a global under `$PNPM_HOME` (default `~/Library/pnpm` on macOS,
  `~/.local/share/pnpm` on Linux) → `pnpm add -g <pkg>`;
- `bun` — a global under `$BUN_INSTALL` (default `~/.bun`) → `bun add -g <pkg>`;
- `npm` — a global `node_modules/<pkg>` → `npm install -g <pkg>`.

pnpm and bun are checked before npm on purpose: both keep their globals behind
`node_modules` paths, so npm would otherwise claim them and offer
`npm install -g <pkg>` — a duplicate copy under npm's prefix while the original keeps
shadowing it on `PATH`. `add -g` rather than `update -g` for both, because `update`
respects the range recorded at install time and can quietly refuse the major bump the
card is offering.

If the binary cannot be attributed to any of those — or the tool has no binary of
its own on `PATH` at all — one more check runs before giving up: a Homebrew keg or
cask named after the tool → `brew upgrade <name>`. That covers formulae whose
binaries are named differently (`rust` installs `rustc` and `cargo`, so there is no
`rust` binary to detect from) and cask apps whose executable lives inside the `.app`
bundle, where the path itself names no manager.

For tools tracked by name, detection for uv, pnpm, bun and npm relies on path
conventions. On **Windows**, this lookup cannot identify packages behind
`.cmd` shims. On macOS and Linux, KeepKit reads pnpm's shell scripts.
Imported npm packages carry their own metadata. KeepKit checks the global
link or standard npm Windows shim against the package's declared executable
and skips commands that belong to another package.

A manager's **own**
binary is out of scope: `bun upgrade`, `pnpm self-update` and friends are not offered,
those tools update themselves. A layout no check recognises normally degrades to the
same `update_cmd` hint as an unknown manager.

One case does not, and it is worth knowing: pnpm and bun globals sit behind
`node_modules` paths, so if keepkit cannot work out where their root is, the path
still looks like an ordinary npm install and the offer becomes
`npm install -g <package>`. Running it would install a second copy under npm's
prefix while the original keeps shadowing it on `PATH`. keepkit reads `$PNPM_HOME`
and `$BUN_INSTALL` (and the platform defaults) and expands symlinks in them, so this
only bites when the root is somewhere the environment does not name — a store moved
by a config file, or a session started without your shell profile. Export the
variable, or set `update_cmd` on the tool, and the right manager is picked.

Before showing a command, KeepKit checks that the updater is available.
For imported tools it also checks the active installation directory. For
example, after switching Node.js versions, check `npm root -g` against the
saved `install.root`. Restore the original environment and reopen KeepKit if
you changed `PATH` in your shell. In the queue report, `r` retries failed checks
and returns to review. Only `y` starts the reviewed commands.

The command is shown in the status bar for confirmation; its output streams into
panel `[3] update` in real time and the TUI stays responsive. One update runs at a
time; a command gets 10 minutes (a sudo password prompt inside it fails fast instead
of hanging).

When it ends, the log stays where it is — it is the record of what happened — and
closes with what the panel frame now also says, `[3] update finished` or
`[3] update failed`:

```
✓ finished · brew · 14s
✓ fd  v10.2.0 → v10.3.0
R readme · H help · M man
```

The log itself is dimmed — it is the manager talking, while these last lines are
keepkit's own verdict on what the manager did.

The second line is written a moment later, once the version has been re-detected —
which is also what makes the `↑` marker disappear. It is a separate line because a
manager exiting successfully is not the same thing as the tool having moved: when
nothing changed it reads `⚠ fd  still v10.2.0` instead, and if the update left no
working binary behind, `✕ fd  not on PATH`. A failure prints the reason under the
first line and normally stops there, since nothing re-detects after it.

If the manager cannot be detected (manual install), keepkit suggests setting the
`update_cmd` field or updating manually. `update_cmd` in `meta.yaml` always takes
precedence over auto-detection and runs via the platform shell — `sh -c`, or
`cmd /c` on Windows (pipes and `&&` are fine either way):

```yaml
- name: mytool
  github: github.com/owner/mytool
  update_cmd: mytool self-update
```

On Windows this means a `winget upgrade --id BurntSushi.ripgrep` or a
`powershell -NoProfile -File C:\tools\update-mytool.ps1` command runs as
written, with no Git Bash installed. One limit: the command reaches `cmd /c` as
a single argument through Go's generic argument quoting, which is not
`cmd.exe`-aware, so a command that **embeds double quotes** can misparse — put
anything that needs quoting into a `.ps1`/`.cmd`/`.sh` script and point
`update_cmd` at the script instead. That is also the migration path if you
already have Git Bash and your `update_cmd` relies on `sh` syntax (`$(…)`,
`$VAR`, single quotes): move it into a script and call it quote-free
(`sh /c/tools/update-mytool.sh`, which needs `sh` on `PATH` — the Git for
Windows installer only puts it there with the "Unix tools from the Command
Prompt" option).

## Updating keepkit itself

keepkit watches its own releases too. On startup it checks the latest one — a single
request, cached for 24 hours; on a build from a working copy the feature is off
entirely. When a newer version exists, the status bar shows a notice:

```
keepkit v0.5.0 available — U update  X dismiss
```

`U` updates through the same pipeline as any tool — manager detection, confirmation,
live log in panel `[3]` (visible whichever tool is selected, even with an empty
tracker). `X` folds the notice into a compact `U update keepkit` hint on the left
of the status bar. The shortcut stays active and the notice returns on the next
launch. After a successful update the bar reads `keepkit updated — U restart`:
`U` replaces the running process with the new binary — same terminal tab, same tmux
pane, same arguments. On Windows there is no in-place restart: keepkit prints
`keepkit updated — run keepkit again` and exits.

keepkit does not need to be in your own tracker for any of this — the check is built
in. If it *is* tracked, its `update_cmd` governs the self-update exactly as it
governs `enter` on that row, and the release data is shared with its card. Good to know:

- One update at a time: while any update runs, both `U` and `enter` answer
  `another update is running` instead of starting a second one.
- A Homebrew formula can lag behind the GitHub release: after updating, the installed
  version may still be older than the latest tag and the notice comes back. That is
  an honest reflection of the state, not a bug.
- If the release check fails (no network, exhausted quota), there is simply no
  notice — everything else works as before.
- If the update fails, the bar says `update failed — see [3]` and the reason stays in
  panel `[3]`.
- The update targets the `keepkit` on your `PATH`. If you launched a copy by path
  (`./keepkit`) while a different one is installed, the installed one is what gets
  updated — and the restart brings back the copy you launched, so the notice
  reappears.

## GitHub API and token

keepkit fetches releases and repository cards through the GitHub REST API. Without a
token the limit is **60 requests per hour** per IP, with a token — **5000**. Each
tool with a `github` field costs 3 requests on startup, plus one more when you open
its README in panel `[3]`; a cold start with a large list and no token can hit the
limit — cards stay empty until the window resets. The keepkit release check adds one
more request per 24 hours (none on a dev build).

The GitHub API button shows requests used and the limit as soon as the quota
is known. The meter turns red as the quota runs out. Narrow terminals keep
the numbers when the meter no longer fits. The `a` key opens the API status overlay: token source, quota usage with a warning icon
and the reset time; right in the overlay a token can be entered (validated before it
is saved), removed or the numbers refreshed.

The token source follows environment precedence: the `GITHUB_TOKEN` variable always
wins over the file. A token entered in the TUI is stored in `~/.config/keepkit/token`
with `0600` permissions; an environment token is never written to disk. When the
quota is exhausted, already-loaded cards are not erased, and a card with no data
shows the `rate limited — press a` hint.

**A token that expires does not black the app out.** GitHub answers `401` to every
request a dead credential carries, while the very same URLs work fine with no token at
all — so keepkit retries once without it and carries on unauthenticated at 60
requests per hour. The token file is left alone; it is simply unused until you replace
it. The button shows `API✕` and pressing `a` reveals the reason, for example
`token config (ghp_••••••••3f2a) — rejected (HTTP 401)`, with the mask kept so you can
tell which credential to swap. Enter a working one with `[e]` and every card refetches
at once, without a restart, at the restored 5000 per hour.

One case `[e]` cannot fix: a token from `GITHUB_TOKEN`. The variable always wins over
the file, so a replacement entered in the TUI is saved and then shadowed by the dead
one — keepkit says `saved — GITHUB_TOKEN still takes precedence` and changes nothing
else, rather than refetching the whole list on a credential it will not be sending.
Replace or unset the variable in the shell instead; the overlay says so.

### When GitHub is unavailable

Brief keeps the last known release and repository data visible. A small
`cached` label means the last check failed and the card uses saved data.
`partial` means only one of the two checks succeeded. A normal cache hit
within the 24-hour window needs no warning.

Press `r` in Brief to retry immediately or `a` to inspect the GitHub quota.
Returning to a failed card after a minute triggers another check. If the
quota is exhausted, automatic retries wait at least until the known reset
time. A successful check removes the warning.

An open README stays readable during a temporary outage. Brief keeps
release notes and their link paired with the displayed version, even if
an older request finishes late.

## Data storage

The tool list lives in `~/.config/keepkit/meta.yaml` — one entry per tool (`name`,
`status`, `added`, optionally `tags`, `note`, `github`, `update_cmd` and `install`).
Imported tools record the manager, local root directory, package and command
under `install` so another copy on `PATH` cannot change which version is tracked.
Before running an automatic update, KeepKit checks the active manager's
installation directory and the package version again. If either changed,
restore the original environment and refresh the tool before retrying.
An explicit `update_cmd` takes precedence and controls its own destination.

### Saving and recovering the tracker

KeepKit checks the file against the copy it opened before saving. If another
session or a text editor changed it, the Helpbar says `not saved`. Copy any
draft you want to keep, reopen KeepKit and apply the edit to the current
list. If the file is busy or a write fails, the editor stays open for a retry.

Before replacing a nonblank tracker, KeepKit saves the previous contents,
including comments, as `meta.yaml.previous`. This is one rolling backup.
If KeepKit cannot parse the tracker and finds a valid backup, an interactive
launch offers to restore it. Press `y` and Enter to keep the damaged file
under a unique name and restore the backup. Enter alone leaves both files
untouched. A missing file still starts discovery.

The older `meta.yaml.bak` serves a separate purpose. Each tool has one tag.
When loading a legacy list with several tags, KeepKit uses the first one
and keeps a copy of the original file before migration.

| What | Where |
|------|-------|
| Unfinished queue (tool names only) | `~/.config/keepkit/queue.json` |
| Selected theme | `~/.config/keepkit/theme` |
| Previous tracker | `~/.config/keepkit/meta.yaml.previous` |
| Original after confirmed recovery | `~/.config/keepkit/meta.yaml.damaged-*` |
| Tracker write lock | `~/.config/keepkit/meta.yaml.lock` |
| Tracker metadata | `~/.config/keepkit/meta.yaml` |
| Version, README and self-check cache (24h TTL each) | `~/.config/keepkit/cache.json` |
| GitHub token (`0600`) | `~/.config/keepkit/token` |
| Session error log | `~/.config/keepkit/logs/keepkit-<timestamp>.log` |
| Copy of the tracker before the one-tag migration | `~/.config/keepkit/meta.yaml.bak` |

The paths above are the macOS and Linux locations (`$XDG_CONFIG_HOME` if set,
otherwise `~/.config`). On Windows the base directory is `%AppData%\keepkit\`
instead. A config directory left by an earlier version under the previous name
(`keeptui`) is picked up and renamed automatically on first launch.

The error log is created lazily — only on the first error. A session with no errors
leaves no file at all, so the presence of a file is itself the signal. The 20 most
recent logs are kept.

## Architecture

How the code is organized — the package graph, data flow, TUI state machine,
subprocess sandbox — is described in [ARCHITECTURE.md](ARCHITECTURE.md).

## Stack

- [Bubble Tea](https://github.com/charmbracelet/bubbletea) — TUI framework
- [Bubbles](https://github.com/charmbracelet/bubbles) — text input, viewport, spinner
- [Lip Gloss](https://github.com/charmbracelet/lipgloss) — styling
- [Glamour](https://github.com/charmbracelet/glamour) — markdown rendering for the README panel
- [goldmark-emoji](https://github.com/yuin/goldmark-emoji) — GitHub's `:shortcode:` dictionary, used to strip them from a README
- [x/ansi](https://github.com/charmbracelet/x) — stripping escape sequences from captured tool output
- [termenv](https://github.com/muesli/termenv) — terminal color-profile detection
- [go-runewidth](https://github.com/mattn/go-runewidth) — glyph width measurement
- [clipboard](https://github.com/atotto/clipboard) — writing a mouse selection to the system clipboard
- [golang.org/x/mod/semver](https://pkg.go.dev/golang.org/x/mod/semver) — version comparison
- [gopkg.in/yaml.v3](https://pkg.go.dev/gopkg.in/yaml.v3) — reading/writing `meta.yaml`

## Contributing

Bug reports and pull requests are welcome. Before submitting, run
`go test -race ./...` and `go vet ./...` — CI checks the same.

## License

[MIT](LICENSE)
