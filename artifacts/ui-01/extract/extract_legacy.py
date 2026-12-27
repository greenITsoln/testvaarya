import re
from pathlib import Path

p = Path(r"d:\Projects\Varyaa\private\legacy.html")
text = p.read_text(encoding="utf-8", errors="replace")
stripped = re.sub(r"data:[^\"']{40,}", "data:[omitted]", text)
styles = re.findall(r"<style[^>]*>(.*?)</style>", stripped, flags=re.I | re.S)
out = Path(r"d:\Projects\Varyaa\artifacts\ui-01\extract\legacy-styles.css")
joined = "\n\n".join(styles)
out.write_text(joined[:150000], encoding="utf-8")
print("legacy size", p.stat().st_size, "style blocks", len(styles), "css chars", min(len(joined), 150000))
markup = re.sub(r"<img[^>]*>", "<img>", stripped)
markup = re.sub(r"<script[\s\S]*?</script>", "", markup, flags=re.I)
classes = sorted(set(re.findall(r'class="([^"]+)"', markup)))
Path(r"d:\Projects\Varyaa\artifacts\ui-01\extract\legacy-classes.txt").write_text("\n".join(classes), encoding="utf-8")
print("class attrs", len(classes))
# keep a compact markup sample around login/register
for label, needle in [
    ("welcome", "Welcome to thoughtful"),
    ("register", "Let’s get to know"),
    ("recipient", "Recipient"),
    ("admin", "Admin"),
]:
    i = markup.find(needle)
    print(label, i)
    if i >= 0:
        Path(rf"d:\Projects\Varyaa\artifacts\ui-01\extract\snippet-{label}.html").write_text(
            markup[max(0, i - 800) : i + 2500], encoding="utf-8"
        )
