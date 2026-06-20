#!/usr/bin/env bash
# setup-alias.sh
# Run this once, then just type: start-file-app
#
#   chmod +x setup-alias.sh
#   ./setup-alias.sh
#   source ~/.bashrc

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
START_SCRIPT="$SCRIPT_DIR/start.sh"

# Make start.sh executable
chmod +x "$START_SCRIPT"
echo "✓ chmod +x $START_SCRIPT"

# Pick the right rc file
if   [[ -f "$HOME/.bashrc"       ]]; then RC="$HOME/.bashrc"
elif [[ -f "$HOME/.bash_profile" ]]; then RC="$HOME/.bash_profile"
elif [[ -f "$HOME/.zshrc"        ]]; then RC="$HOME/.zshrc"
else
    RC="$HOME/.bashrc"
    touch "$RC"
fi

# Remove any previous version
if grep -qF "alias start-file-app=" "$RC" 2>/dev/null; then
    echo "⚠ Existing alias found — replacing."
    sed -i '/# collab-editor alias/d'    "$RC"
    sed -i '/alias start-file-app=/d'    "$RC"
fi

# Append alias
cat >> "$RC" << ALIAS

# collab-editor alias
alias start-file-app='$START_SCRIPT'
ALIAS

echo "✓ Alias written to $RC"
echo ""
echo "  ─────────────────────────────────────────"
echo "  Activate in your current shell:"
echo ""
echo "    source $RC"
echo ""
echo "  Then just run:"
echo ""
echo "    start-file-app"
echo "  ─────────────────────────────────────────"
