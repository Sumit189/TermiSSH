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

### Step 1: Download the Binary

Download the pre-compiled binary matching your operating system and CPU architecture from the **GitHub Releases** page:
- macOS (Intel): `termissh-darwin-amd64`
- macOS (Apple Silicon): `termissh-darwin-arm64`
- Linux (Intel): `termissh-linux-amd64`
- Linux (ARM): `termissh-linux-arm64`

### Step 2: Install (Script or Manual)

#### Option A: Using the Installer Script

Keep the downloaded binary in the same directory as the `install.sh` script and run:

```sh
./install.sh
```

The script will automatically detect your platform, copy the binary to `~/.local/bin/termissh`, make it executable, and prompt you to automatically update your shell PATH (`~/.zshrc`, `~/.bash_profile`, or `~/.bashrc`).

#### Option B: Manual Installation

If you prefer to set it up manually, run the following commands in your terminal:

```sh
# 1. Rename the downloaded binary to "termissh"
mv termissh-<os>-<arch> termissh

# 2. Make the binary executable
chmod +x termissh

# 3. Move it to your PATH
# Option B1: System-wide (requires sudo)
sudo mv termissh /usr/local/bin/

# Option B2: User-local (no sudo)
mkdir -p ~/.local/bin
mv termissh ~/.local/bin/
# Ensure ~/.local/bin is in your PATH (e.g. export PATH="$HOME/.local/bin:$PATH" in ~/.zshrc)
```

### Alternatively: Build from Source

If you have Go 1.22+ installed and prefer to build the binary manually from source, run:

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
