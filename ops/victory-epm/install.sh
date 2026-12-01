#!/usr/bin/env bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
bin_dir="$HOME/.local/bin"
unit_dir="$HOME/.config/systemd/user"
mkdir -p "$bin_dir" "$unit_dir"
(cd "$repo/cmd/factorio-victory-epm" && go build -o "$bin_dir/factorio-victory-epm.new" .)
chmod 755 "$bin_dir/factorio-victory-epm.new"
mv "$bin_dir/factorio-victory-epm.new" "$bin_dir/factorio-victory-epm"
install -m 644 "$repo/ops/victory-epm/factorio-victory-epm.service" "$unit_dir/factorio-victory-epm.service"
systemd-analyze verify "$unit_dir/factorio-victory-epm.service"
systemctl --user daemon-reload
echo "Installed. Activate with: systemctl --user enable --now factorio-victory-epm.service"
