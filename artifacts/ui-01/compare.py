from pathlib import Path
from PIL import Image

root = Path(r"d:\Projects\Varyaa")
after_dir = root / "artifacts" / "ui-01" / "after"
comp_dir = root / "artifacts" / "ui-01" / "comparison"
comp_dir.mkdir(parents=True, exist_ok=True)
pairs = [
    ("L01.png", "company-login-live-1440x900.png", "L01-vs-company-login"),
    ("L02.png", "company-register-1440x900.png", "L02-vs-company-register"),
    ("L03.png", "recipient-login-1440x900.png", "L03-vs-recipient-login"),
    ("L04.png", "admin-login-1440x900.png", "L04-vs-admin-login"),
    ("P01.png", "home-1440x900.png", "P01-vs-home"),
]
screens = root / "private" / "screens"
for ref_name, after_name, out_name in pairs:
    ref = Image.open(screens / ref_name).convert("RGB")
    after = Image.open(after_dir / after_name).convert("RGB")
    h = min(900, ref.height, after.height)
    # scale both to height h, then crop/pad to same width
    def fit(im: Image.Image) -> Image.Image:
        scale = h / im.height
        w = max(1, int(im.width * scale))
        return im.resize((w, h), Image.Resampling.LANCZOS)

    left = fit(ref)
    right = fit(after)
    canvas_w = left.width + right.width + 24
    canvas = Image.new("RGB", (canvas_w, h + 36), (250, 248, 242))
    canvas.paste(left, (0, 36))
    canvas.paste(right, (left.width + 24, 36))
    dest = comp_dir / f"{out_name}.png"
    canvas.save(dest, optimize=True)
    print("wrote", dest.name, canvas.size)
