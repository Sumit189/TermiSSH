# TermiSSH

A minimal Go terminal UI for managing `~/.ssh/config`, shaped like a compact terminal-native server manager.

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

### 1. Download the Binary

Download the pre-compiled binary matching your operating system and CPU architecture from the **GitHub Releases** page of your repository:
- macOS (Intel): `termissh-darwin-amd64`
- macOS (Apple Silicon): `termissh-darwin-arm64`
- Linux (Intel): `termissh-linux-amd64`
- Linux (ARM): `termissh-linux-arm64`

*Note: Keep the downloaded file in your current directory so the installer can find it.*

### 2. Run the Installer

Run the interactive installation script from the repository:

```sh
./install.sh
```

The script will automatically:
1. Detect your operating system and CPU architecture.
2. Find the downloaded pre-compiled binary (or compile from source if no binary is found and Go is installed).
3. Copy it to `~/.local/bin/termissh` and make it executable.
4. Prompt you to automatically append `~/.local/bin` to your shell PATH (`~/.zshrc`, `~/.bash_profile`, or `~/.bashrc`).

### From Source

Ensure you have Go 1.22+ installed, then build the binary:

```sh
# Build and name the binary locally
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
