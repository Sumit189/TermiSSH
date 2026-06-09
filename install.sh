#!/bin/bash
set -e

echo "============================================="
echo "        TermiSSH Installer                   "
echo "============================================="

# 1. Detect OS & Architecture
OS=$(uname -s)
ARCH=$(uname -m)

BINARY=""
if [ "$OS" = "Darwin" ]; then
    if [ "$ARCH" = "arm64" ]; then
        BINARY="termissh-darwin-arm64"
    elif [ "$ARCH" = "x86_64" ]; then
        BINARY="termissh-darwin-amd64"
    fi
elif [ "$OS" = "Linux" ]; then
    if [ "$ARCH" = "x86_64" ] || [ "$ARCH" = "amd64" ]; then
        BINARY="termissh-linux-amd64"
    elif [ "$ARCH" = "arm64" ] || [ "$ARCH" = "aarch64" ]; then
        BINARY="termissh-linux-arm64"
    fi
fi

# 2. Select installation binary
if [ -n "$BINARY" ] && [ -f "release/$BINARY" ]; then
    echo "Found pre-compiled binary in release/ for $OS ($ARCH): $BINARY"
    cp "release/$BINARY" termissh
elif [ -n "$BINARY" ] && [ -f "$BINARY" ]; then
    echo "Found pre-compiled binary for $OS ($ARCH): $BINARY"
    cp "$BINARY" termissh
else
    echo "No matching pre-compiled binary found, or compiling from source..."
    if command -v go >/dev/null 2>&1; then
        echo "Compiling from source..."
        go build -o termissh
    else
        echo "Error: 'go' toolchain not found. Cannot compile from source."
        exit 1
    fi
fi

# 3. Create target directory
TARGET_DIR="$HOME/.local/bin"
mkdir -p "$TARGET_DIR"

# 4. Copy and make executable
mv termissh "$TARGET_DIR/termissh"
chmod +x "$TARGET_DIR/termissh"
echo "Installed termissh to $TARGET_DIR/termissh"

# 5. Ask user for shell configuration file
echo ""
echo "Choose shell config file to update to append $TARGET_DIR to your PATH:"
echo "1) ~/.zshrc (Default on macOS)"
echo "2) ~/.bash_profile"
echo "3) ~/.bashrc (Default on Linux)"
echo "4) Skip / configure PATH manually"
read -p "Enter choice [1-4]: " Choice

CONFIG_FILE=""
case $Choice in
    1) CONFIG_FILE="$HOME/.zshrc" ;;
    2) CONFIG_FILE="$HOME/.bash_profile" ;;
    3) CONFIG_FILE="$HOME/.bashrc" ;;
    *) echo "Skipped shell configuration. Make sure $TARGET_DIR is in your PATH." ;;
esac

# 6. Update shell config file
if [ -n "$CONFIG_FILE" ]; then
    # Check if PATH export already exists in the file
    if grep -q "$TARGET_DIR" "$CONFIG_FILE" 2>/dev/null; then
        echo "Path $TARGET_DIR is already configured in $CONFIG_FILE."
    else
        echo 'export PATH="$HOME/.local/bin:$PATH"' >> "$CONFIG_FILE"
        echo "Successfully added $TARGET_DIR to your PATH in $CONFIG_FILE."
    fi
    echo ""
    echo "Installation complete!"
    echo "To start using TermiSSH, open a new terminal window or run:"
    echo "    source $CONFIG_FILE"
    echo "Then run:"
    echo "    termissh"
else
    echo ""
    echo "Installation complete!"
    echo "Run termissh directly from: $TARGET_DIR/termissh"
fi
