"""Generate archive emoji sheets and search aliases from our pinned Web K checkout."""
import json
import sys
from pathlib import Path
from PIL import Image

source = Path(sys.argv[1])
root = Path(__file__).resolve().parents[1]
assets = root / "web/public/emoji"
assets.mkdir(exist_ok=True)
images = sorted((source / "public/assets/img/emoji").glob("*.png"))
if not images:
    raise SystemExit("Expected Web K emoji PNGs")
keys = []
for start in range(0, len(images), 256):
    sheet = Image.new("RGBA", (512, 512))
    for index, path in enumerate(images[start:start + 256]):
        keys.append(path.stem)
        with Image.open(path) as image:
            tile = image.convert("RGBA").resize((32, 32), Image.Resampling.LANCZOS)
            sheet.paste(tile, (index % 16 * 32, index // 16 * 32))
    sheet.save(assets / f"{start // 256}.webp", quality=90, method=6)
(root / "web/emoji-index.json").write_text(json.dumps(keys, separators=(",", ":")) + "\n")

entries = json.loads((source / "src/scripts/in/emoji_pretty.json").read_text())
aliases = {}
for entry in entries:
    emoji = "".join(chr(int(cp, 16)) for cp in entry["unified"].split("-"))
    for name in [entry["name"], *entry["short_names"]]:
        if name:
            aliases.setdefault(name.lower().replace("_", " "), set()).add(emoji)
(root / "src/emoji-keywords.tsv").write_text("".join(
    name + "\t" + " ".join(sorted(aliases[name])) + "\n" for name in sorted(aliases)))
