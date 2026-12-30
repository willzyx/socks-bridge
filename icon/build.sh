#!/usr/bin/env bash
# Builds icon.ico and the gray icon-off.ico from icon.svg and icon-small.svg. Run it after changing the artwork; needs google-chrome and python3 with Pillow.
set -euo pipefail
cd "$(dirname "$(realpath "$0")")"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT

for name in icon icon-small; do
  echo "<body style='margin:0'><img src='file://$PWD/$name.svg' style='display:block;width:1024px'>" >"$tmp/$name.html"
  google-chrome --headless=new --disable-gpu --no-first-run --user-data-dir="$tmp/profile" --hide-scrollbars \
    --allow-file-access-from-files --default-background-color=00000000 --window-size=1024,1024 \
    --screenshot="$tmp/$name.png" "file://$tmp/$name.html" 2>/dev/null
done

python3 - "$tmp" <<'PY'
import io, struct, sys
from PIL import Image

# Fine details blur together at small sizes, so those use a separate drawing.
sizes = {16: "icon-small", 20: "icon-small", 24: "icon-small", 32: "icon", 40: "icon", 48: "icon", 64: "icon", 256: "icon"}
for file, gray in ("icon.ico", False), ("icon-off.ico", True):
    images = []
    for size, name in sizes.items():
        image = Image.open(f"{sys.argv[1]}/{name}.png").convert("RGBA").resize((size, size), Image.LANCZOS)
        if gray:
            image = image.convert("LA").convert("RGBA")
        if size == 256:
            out = io.BytesIO()
            image.save(out, "PNG")
            data = out.getvalue()
        else:  # installer windows cannot read PNG inside an icon
            data = struct.pack("<3I2H6I", 40, size, size * 2, 1, 32, 0, 0, 0, 0, 0, 0)
            data += image.tobytes("raw", "BGRA", 0, -1) + bytes((size + 31) // 32 * 4 * size)
        images.append((size, data))
    offset = 6 + 16 * len(images)
    with open(file, "wb") as f:
        f.write(struct.pack("<3H", 0, 1, len(images)))
        for size, data in images:
            f.write(struct.pack("<4B2H2I", size % 256, size % 256, 0, 0, 1, 32, len(data), offset))
            offset += len(data)
        for _, data in images:
            f.write(data)
PY
