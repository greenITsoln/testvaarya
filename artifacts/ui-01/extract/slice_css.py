from pathlib import Path

css = Path(r"d:\Projects\Varyaa\artifacts\ui-01\extract\legacy-styles.css").read_text(encoding="utf-8")
# take from :root{--navy
idx = css.find(":root{--navy")
chunk = css[idx : idx + 25000]
Path(r"d:\Projects\Varyaa\artifacts\ui-01\extract\legacy-ui-core.css").write_text(chunk, encoding="utf-8")
print("core start", idx, "len", len(chunk))
for token in [".btn", ".field", ".auth", ".split", "input{", ".panel", "--primary", ".auth-story"]:
    print(token, css.find(token))
