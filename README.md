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
- Dynamic Theme Customization: 24-bit True Color support with five premium themes built-in (Nord as default, Catppuccin Mocha, Tokyo Night, Dracula, and GitHub Dark)
- Add new SSH entries from the TUI
- Press `Enter` to connect with `ssh <alias>`
- Click a host row to connect in terminals that support SGR mouse events
- No third-party Go dependencies

## Installation

### 1. Download
Download the pre-compiled binary matching your platform from the [GitHub Releases](https://github.com/Sumit189/TermiSSH/releases) page:
*   **macOS (Intel / Apple Silicon):** `termissh-darwin-amd64` / `termissh-darwin-arm64`
*   **Linux (Intel / ARM):** `termissh-linux-amd64` / `termissh-linux-arm64`

*(macOS users: Run `xattr -d com.apple.quarantine termissh-*` after downloading to clear security flags).*

### 2. Install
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

Use a custom config path for testing:

```sh
go run . /tmp/ssh-config
```

## Keys

- `Up` / `Down`: move selection
- `/`: search
- `p`: pin/unpin selected host
- `t`: cycle color themes (persisted to `.termissh-theme` in the same directory as config)
- `n`: new entry
- `e`: edit selected host
- `d`: delete selected host, press twice to confirm
- `r`: reload config
- `Enter`: connect
- `q`: quit
- In the new-entry form, `Tab` moves fields and `Enter` saves from the last field.

Favorites are stored next to the SSH config in `.termissh-favorites`.
Themes choice is stored next to the SSH config in `.termissh-theme`.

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
