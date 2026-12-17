**English** · [Português](README.pt-BR.md) · [Español](README.es.md)

# pmget v2 — Package Manager Getter

`pmget` is a fast, native, mouse-navigable TUI & CLI for browsing, installing, removing, and upgrading packages across **15 package managers** on Linux (including Termux), macOS, BSD, and Windows:

- **Linux system, Termux & AUR**: `pkg` (Termux), `nala`, `apt`, `dnf`, `pacman`, `paru`, `yay`, `zypper`, `apk`
- **Universal**: `flatpak`, `snap`, `brew` (formulae + macOS casks)
- **Windows**: `winget`, `choco`, `scoop` (plus `--wsl` forwarding into WSL)

Built in Go with Bubble Tea & Lipgloss — a single native binary with **zero external TUI dependencies** (no `fzf`, Bash 4+, or Git Bash required).

> Originally inspired by [Hydra0xetc/Search](https://github.com/Hydra0xetc/Search).

## Quick Install

### Linux / Termux / macOS / BSD
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash
```

Having trouble or migrating from an older setup? Use **`--fix`** to diagnose and auto-repair (installs missing prerequisites, removes shadowed binaries, fixes Termux `$PREFIX/bin` / `$PREFIX/tmp` & PATH, and falls back to a native Go build if needed):
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --fix
```

Other installer flags:
```bash
# Install system-wide to /usr/local/bin (uses sudo)
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --usr

# Custom directory, specific version, or force native source build
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --dir ~/bin --version 2.0.0
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --from-source
```

### Windows (PowerShell)
```powershell
irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1 | iex
# Auto-repair mode:
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1))) -Fix
```

### Build from Source (Go 1.24+)
```bash
git clone https://github.com/gabrielmsilva00/pmget.git
cd pmget
make install   # builds and installs to ~/.local/bin/pmget
```

### Self-Upgrade
Once installed, update directly to the latest GitHub Release (with SHA-256 verification):
```bash
pmget --self-upgrade
```

## Highlights in v2

- **Single Native Go Binary (16 Targets)**: Instant startup, zero `fzf`/Bash/Git Bash dependencies, prebuilt static binaries for Linux (`amd64`/`arm64`/`arm`/`386`/`riscv64`), Android/Termux (`android/arm64`, required by Android seccomp), macOS (`amd64`/`arm64`), Windows (`amd64`/`arm64`/`386`), FreeBSD, OpenBSD, and NetBSD — plus automatic native source fallback in `install.sh`.
- **Search-First, Full Mouse & Mobile-Ready TUI**: Always ready to type and filter live without accidental single-key triggers — dedicated search bar, responsive header/tabs/footer for narrow Termux/mobile screens, hover highlights, clickable pills (`All`/`Installed`/`Upgrades`/`Pending`, `↑All`, `Sudo`, `Update`, `Info`, `Apply`, `?`), badge click & double-click staging, right-click copy, wheel scrolling, and clickable modals.
- **Multi-PM Switcher**: Detects every supported package manager installed on your machine and lets you switch live inside the TUI (`Ctrl+P` or click `[▾ pm]`) while preserving pending selections per manager.
- **Responsive Split Preview**: Side-by-side metadata pane on wide terminals (`>= 112` cols), top/bottom split on narrower screens, async debounced loading with per-session caching.
- **Integrated Jobs Panel & Log Viewer**: Execute installs, removals, upgrades, metadata updates, and autoremove without leaving `pmget`. Track live spinner & output tail, click any job for its scrollable full log, right-click to stop/dismiss, and auto-refresh inventory on completion.
- **Zero-Password Privilege Elevation**: `pmget` **never reads or holds your sudo password in memory**. On Linux, elevation resolves automatically in order: active OS `sudo` ticket (`sudo -n`) → `SUDO_ASKPASS` (`sudo -A -v`) → native desktop Polkit dialog (`pkexec`, batching multi-step jobs into a single prompt without leaving the TUI) → native `sudo -v` on `/dev/tty`. Toggle `auto`/`pkexec`/`sudo` anytime via `A` in the confirmation modal.
- **Persistent User Preferences**: Remembers your chosen package manager, sudo toggle, info pane state, active filter tab, and auth mode across sessions.
- **5 New Backends**: `flatpak`, `snap` (with live remote store search via `Ctrl+S`), `scoop`, `paru`, and `yay` (with live AUR remote search via `Ctrl+S`).
- **Backup/Restore & Maintenance**: `--export`, `--import <file>`, `--autoremove`, and `--list-pms`.

## Usage

### Interactive TUI
```bash
pmget                  # Launch with saved or auto-detected package manager
pmget --pm flatpak     # Launch directly with Flatpak (one-off override)
pmget --show u         # Start on the Upgrades tab
pmget --refresh        # Bypass catalog & upgrade caches
pmget --wsl --pm apt   # From Windows, run inside the default WSL distro
```

#### Keyboard & Mouse Controls (Search-First Mode)
| Input | Action |
| --- | --- |
| Type anywhere | Live ranked fuzzy search (`Backspace` / `Ctrl+W` / `Ctrl+K` edit/clear) |
| `Ctrl+S` | Remote store search (`snap`, `paru`, `yay`) |
| `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`, Wheel | Navigate list (`Ctrl+T` / `Ctrl+B` top/bottom) |
| `Alt+1` / `2` / `3` / `4` / Click tab | Switch filter tabs: All / Installed / Upgrades / Pending |
| `Space` / `←` / `→` / Click badge / Double-Click | Stage or cycle action (`[+]` Install / `[↑]` Upgrade / `[-]` Remove) |
| `Enter` / Click `[Apply]` | Confirm modal (`Enter` Jobs Panel, `F` Foreground TTY, `A` Auth mode) |
| `Ctrl+U` / `Alt+U` / Click `[↑All]` | Select all available upgrades |
| `Alt+M` / Click `[↻ Update]` | Update package manager metadata cache |
| `Ctrl+R` / `Alt+R` | Refresh package lists (bypass cache) |
| `Alt+A` | Run autoremove / cleanup (when supported) |
| `Ctrl+X` | Clear all staged selections |
| `Tab` / Click `[Sudo]` | Toggle privilege elevation (Linux system managers) |
| `Ctrl+P` / Click `[▾ pm]` | Switch detected package manager |
| `Ctrl+V` / Click `[Info]` | Toggle split info preview (`Alt+[`/`]` or Wheel to scroll) |
| `Ctrl+Y` / Right-Click | Copy package name to clipboard |
| `Alt+Y` / `Alt+Click` | Copy CLI install/upgrade/remove command |
| `Ctrl+E` | Copy installed package list to clipboard |
| Click Job / `Ctrl+L` | Open scrollable full job output log |
| Right-Click Job | Stop running job / dismiss finished job |
| `F1` / `Alt+?` / Click `[?]` | Show full help overlay |
| `Esc` / `Ctrl+C` | Clear search query; press `Esc` again on empty query to quit |

> Tip: Footer hint icons (`󱁐/󰍽²`) render crisply with any [Nerd Font](https://www.nerdfonts.com/) (e.g., JetBrainsMono Nerd Font).

### CLI Mode
```bash
pmget --list-pms
pmget -c -s -i vim ripgrep
pmget -c -s -r nano
pmget --pm winget -c --upgrade Git.Git
pmget --pm brew -c -i formula:wget
pmget -c -s --autoremove
pmget --info curl
pmget --export > packages.txt
pmget -c -s --import packages.txt
pmget --self-upgrade
```

## Caching & Preferences

- **Cache**: Catalogs are cached atomically under `${PMGET_CACHE_DIR:-${XDG_CACHE_HOME:-~/.cache}/pmget}/<pm>` for **1 hour**; upgrade checks are cached for **60 seconds** keyed by a SHA-256 hash of your installed inventory so any install, removal, or upgrade invalidates stale upgrade state immediately. Failed queries never overwrite valid cached data.
- **Preferences**: Saved automatically to `${PMGET_CONFIG_DIR:-${XDG_CONFIG_HOME:-~/.config}/pmget}/config.json` (package manager, sudo toggle, info pane visibility, filter tab, and privilege auth mode). Explicit CLI flags (`--pm`, `--show`, `-s`) and `PMGET_PM` override saved preferences for that run without overwriting your saved default package manager.

## Development

```bash
go vet ./...
go test -race ./...
make cross    # Cross-compile all 16 static targets (Linux, Android/Termux, macOS, Windows, BSD)
make install  # Build and install to ~/.local/bin/pmget
```

## License

Apache-2.0
