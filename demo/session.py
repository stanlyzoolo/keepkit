"""Record an isolated session from the repository root with Python 3 and VHS.

    go build -ldflags "-X main.version=v0.5.0" -o keepkit .
    vhs demo/hero.tape
    vhs demo/update.tape

The child only sees a disposable tracker and a simulated Homebrew command.
"""

from datetime import datetime, timezone
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

# Example data for the recordings. Versions and release notes are illustrative.
tools = [
    ("rg", "BurntSushi/ripgrep", "14.1.1", "15.0.0", "Search"),
    ("bat", "sharkdp/bat", "0.24.0", "0.25.0", "Files"),
    ("fzf", "junegunn/fzf", "0.60.0", "0.61.0", "Search"),
    ("fd", "sharkdp/fd", "10.2.0", "10.2.0", "Search"),
    ("delta", "dandavison/delta", "0.18.2", "0.18.2", "Git"),
    ("gh", "cli/cli", "2.68.1", "2.68.1", "Git"),
    ("lazygit", "jesseduffield/lazygit", "0.48.0", "0.48.0", "Git"),
    ("eza", "eza-community/eza", "0.21.1", "0.21.1", "Files"),
    ("jq", "jqlang/jq", "1.7.1", "1.7.1", "Data"),
    ("yq", "mikefarah/yq", "4.45.1", "4.45.1", "Data"),
    ("zoxide", "ajeetdsouza/zoxide", "0.9.7", "0.9.7", "Files"),
    ("starship", "starship/starship", "1.22.1", "1.22.1", "Shell"),
]

guide = """## Search a project

Find a pattern in the current directory and its subdirectories.

```sh
rg 'TODO' src/
```

## Narrow the results

Search Go files, ignore case and print line numbers.

```sh
rg -in -t go 'timeout'
```

## Useful options

- `-l` Print matching filenames
- `-C 3` Show three lines of context
- `-F` Match a literal string
- `--hidden` Include hidden files

## Find files

```sh
rg --files -g '*.go'
```
"""


def run(root):
    config = root / "keepkit"
    config.mkdir()
    cellar = root / "Cellar"
    meta, cache = [], {}
    now = datetime.now(timezone.utc).isoformat()
    for name, repo, current, latest, tag in tools:
        pkg = "ripgrep" if name == "rg" else name
        keg = cellar / pkg / current
        (keg / "bin").mkdir(parents=True)
        (keg / "INSTALL_RECEIPT.json").write_text('{"installed_on_request":true}')
        exe = keg / "bin" / name
        exe.write_text("#!/bin/sh\nexit 0\n")
        exe.chmod(0o755)
        (cellar / pkg / "latest").write_text(latest)
        meta.append(dict(name=name, github="github.com/" + repo, status="active",
                         added="2026-08-23", tags=[tag],
                         install=dict(manager="brew", root=str(cellar), package=pkg, command=name)))
        cache[repo] = dict(latest="v" + latest, checked_at=now, readme_checked_at=now,
                           repo_status="active", published_at="2026-12-18T12:00:00Z",
                           readme="## Quick start\n\nRun `" + name + " --help` for options.")
    cache[tools[0][1]].update(
        about="Search files recursively with regular expressions and respect ignore rules.",
        stars=58000, languages={"Rust": 9600, "Shell": 300, "Python": 100}, readme=guide,
        body="## Highlights\n- Faster searches across large directories\n- Better handling of ignore files\n\n## Fixes\n- Clearer errors for invalid patterns",
    )
    (config / "meta.yaml").write_text(json.dumps(meta))
    (config / "cache.json").write_text(json.dumps(cache))
    brew = root / "brew"
    brew.write_text("""#!/bin/sh
set -eu
cd "$HOME/Cellar"
case "$1" in
  --cellar) pwd ;;
  upgrade)
    cd "$2"
    /bin/sleep 1
    /bin/mv [0-9]* "$(/bin/cat latest)"
    ;;
  *) exit 1 ;;
esac
""")
    brew.chmod(0o755)
    env = dict(HOME=str(root), XDG_CONFIG_HOME=str(root), PATH=str(root),
               TERM="xterm-256color", COLORTERM="truecolor", LANG="en_US.UTF-8",
               HTTPS_PROXY="http://127.0.0.1:1")
    subprocess.run(["./keepkit"], env=env, check=True)


if __name__ == "__main__":
    with TemporaryDirectory() as tmp:
        run(Path(tmp))
