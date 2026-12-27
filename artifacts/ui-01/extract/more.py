from pathlib import Path
import re

css = Path(r"d:\Projects\Varyaa\artifacts\ui-01\extract\legacy-styles.css").read_text(encoding="utf-8")
for name, start in [(".btn{", css.find(".btn{")), (".field{", css.find(".field{")), (".auth-story{", css.find(".auth-story{"))]:
    Path(rf"d:\Projects\Varyaa\artifacts\ui-01\extract\snip-{name.strip('.{')}.css").write_text(css[start:start+1800], encoding="utf-8")
    print(name, start)

legacy = Path(r"d:\Projects\Varyaa\private\legacy.html").read_bytes()
print("jpeg markers", legacy.count(b"image/jpeg"), "png", legacy.count(b"image/png"), "webp", legacy.count(b"image/webp"))
print("url(data", legacy.count(b"url(data:"))

# Crop gift photo from L03 mockup (left panel image)
try:
    from PIL import Image
except ImportError:
    print("no PIL")
    raise SystemExit(0)

src = Image.open(r"d:\Projects\Varyaa\private\screens\L03.png")
print("L03 size", src.size)
# Approximate gift photo region from L03 desktop mockup: left dark panel photo
# Image is ~1440x900-ish. Photo sits lower-left of left half.
w, h = src.size
# crop roughly the product photo box
box = (int(w * 0.04), int(h * 0.48), int(w * 0.46), int(h * 0.86))
crop = src.crop(box)
dest = Path(r"d:\Projects\Varyaa\web\src\assets\auth-gifts.png")
crop.save(dest)
print("saved crop", dest, crop.size)
