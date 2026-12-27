import re
from pathlib import Path

text = Path(r"d:\Projects\Varyaa\private\legacy.html").read_text(encoding="utf-8", errors="replace")
# find data urls
found = list(re.finditer(r"src=\"(data:image/([a-zA-Z0-9+.-]+);base64,([A-Za-z0-9+/=]+))\"", text))
print("img data urls", len(found))
out_dir = Path(r"d:\Projects\Varyaa\artifacts\ui-01\extract\images")
out_dir.mkdir(parents=True, exist_ok=True)
# save up to 6 unique reasonably sized images, skip tiny
import base64
saved = 0
seen = set()
for i, m in enumerate(found):
    mime, b64 = m.group(2), m.group(3)
    if b64 in seen:
        continue
    seen.add(b64)
    raw = base64.b64decode(b64)
    if len(raw) < 8000 or len(raw) > 900000:
        print("skip", i, mime, len(raw))
        continue
    ext = "png" if "png" in mime else "jpg" if "jpeg" in mime or "jpg" in mime else "webp" if "webp" in mime else "bin"
    dest = out_dir / f"legacy-{saved:02d}.{ext}"
    dest.write_bytes(raw)
    print("saved", dest.name, len(raw), mime)
    saved += 1
    if saved >= 6:
        break
print("saved count", saved)
