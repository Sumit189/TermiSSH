<p align="center">
  <img src="logo.png" width="180" alt="TermiSSH Logo" />
</p>

# TermiSSH

A minimal Go terminal UI for managing `~/.ssh/config`, shaped like a compact terminal-native server manager.

## Previews

### Main Workspace
![TermiSSH Inventory](screenshots/inventory.png)

### Create/Edit Profile & Delete Configs from T-UI
<p align="center">
  <img src="screenshots/new_entry.png" width="49%" alt="Create SSH Entry Form" />
  <img src="screenshots/delete-popup.png" width="49%" alt="Delete Confirmation Popup" />
</p>

## Features

- Browse concrete `Host` entries from `~/.ssh/config`
- Split-pane interface with a host list and selected-host detail view
- Lazy search by alias, host/IP, user, port, identity file, destination, or raw SSH options
- Pin favorites so they stay at the top across runs
- Dynamic Theme Customization: 24-bit True Color support with six premium themes built-in (Dark Knight as default — black and grey with yellow rationed to the emblem and key caps, opening with a 3D bat spinning on its axis — plus Nord, Catppuccin Mocha, Tokyo Night, Dracula and GitHub Dark)
- Add new SSH entries from the TUI
- Press `Enter` to connect with `ssh <alias>`
- Click a host row to connect in terminals that support SGR mouse events
- No third-party Go dependencies

## Installation

### Homebrew (recommended)

```sh
brew tap Sumit189/termissh
brew install termissh
```

Homebrew 6 asks you to trust a third-party tap the first time; if it does, run
`brew trust sumit189/termissh` and install again. Upgrade with
`brew upgrade termissh`, or follow `main` with `brew install --HEAD termissh`.

<sub>Not in homebrew-core: that needs 30 forks / 30 watchers / 75 stars, plus a
<a href="https://wiki.debian.org/DFSGLicenses">DFSG-compatible</a> license —
PolyForm Noncommercial restricts commercial use, so it does not qualify.</sub>

### Manual install

#### 1. Download
Download the pre-compiled binary matching your platform from the [GitHub Releases](https://github.com/Sumit189/TermiSSH/releases) page:
*   **macOS (Intel / Apple Silicon):** `termissh-darwin-amd64` / `termissh-darwin-arm64`
*   **Linux (Intel / ARM):** `termissh-linux-amd64` / `termissh-linux-arm64`

*(macOS users: Run `xattr -d com.apple.quarantine termissh-*` after downloading to clear security flags).*

#### 2. Install
Choose **one** of the options below:

*   **Option A: Installer Script (Recommended)**
    Place the downloaded binary in the repository directory and run:
    ```sh
    ./install.sh
    ```
    *(Automatically moves binary to `~/.local/bin/termissh` and configures your shell PATH)*

*   **Option B: Manual Install**
    Copy and run the commands for your platform (assumes binary was downloaded to `~/Downloads`):

    **macOS (Apple Silicon M1/M2/M3/M4):**
    ```sh
    mv ~/Downloads/termissh-darwin-arm64 termissh
    xattr -d com.apple.quarantine termissh
    chmod +x termissh
    mkdir -p ~/.local/bin && mv termissh ~/.local/bin/
    ```

    **macOS (Intel):**
    ```sh
    mv ~/Downloads/termissh-darwin-amd64 termissh
    xattr -d com.apple.quarantine termissh
    chmod +x termissh
    mkdir -p ~/.local/bin && mv termissh ~/.local/bin/
    ```

    **Linux (Intel/AMD 64-bit):**
    ```sh
    mv ~/Downloads/termissh-linux-amd64 termissh
    chmod +x termissh
    mkdir -p ~/.local/bin && mv termissh ~/.local/bin/
    ```

    **Linux (ARM 64-bit):**
    ```sh
    mv ~/Downloads/termissh-linux-arm64 termissh
    chmod +x termissh
    mkdir -p ~/.local/bin && mv termissh ~/.local/bin/
    ```

*   **Option C: Shell Alias (No moving required)**
    Add this line to your `~/.zshrc` or `~/.bashrc`:
    ```sh
    alias termissh="/absolute/path/to/downloaded/termissh"
    ```

### Alternatively: Build from Source
```sh
go build -o termissh
```

## Run

```sh
go run .
```

Open the list already filtered:

```sh
termissh db
```

Use a custom config path for testing (an argument that is an existing file is
treated as the config, anything else as a search):

```sh
go run . /tmp/ssh-config
```

## Keys

Press `?` in the app for this list.

**Find**

- `/`: search name, user, host, key and options
- `#tag`: inside search, show only hosts carrying that tag
- `Up` / `Down`, `PgUp` / `PgDn`: move selection — `Esc` clears the search

**Connect**

- `Enter`: run `ssh` for the selected host
- `c`: check whether the host is reachable

**Manage**

- `n`: new entry
- `e`: edit selected host
- `y`: duplicate selected host
- `d`: delete selected host
- `g`: edit tags
- `p`: pin/unpin selected host
- `r`: reload config

**Other**

- `t`: cycle color themes — a bat silhouette turns slowly behind the interface in every one
- `?`: help
- `q`: quit

In the entry form, `Tab` moves between fields and `Enter` saves.

## How your config is treated

TermiSSH manages `~/.ssh/config`; it is not an SSH client. It never rewrites
the whole file — editing a host touches only the directives that changed, so
comments, blank lines, indentation, `Key=value` syntax, `Match` blocks and
repeated directives are left exactly as you wrote them. Writes are atomic
(temp file plus rename) and the previous contents are kept in
`config.termissh.bak`.

Tags are stored as a `#tags: work, db` comment inside the host block, so
grouping travels with the config file itself. Nothing else about your setup is
duplicated in a database: your config is the source of truth.

Sidecar files, all next to the SSH config:

- `.termissh-favorites`: pinned hosts
- `.termissh-theme`: chosen theme
- `.termissh-history`: last-connected times, used to order equally relevant hosts

## Contributing

Contributions are welcome for bug fixes, suggestions, and improvements!

1. Fork the repository.
2. Create a feature branch: `git checkout -b feature/my-feature`
3. Commit your changes: `git commit -am 'Add some feature'`
4. Push to the branch: `git push origin feature/my-feature`
5. Submit a Pull Request.

Please ensure your changes compile correctly and pass all unit tests:

```sh
go test ./...
```

*Note: By contributing to this project, you agree that your contributions will be licensed under the project's [PolyForm Noncommercial License 1.0.0](LICENSE).*
