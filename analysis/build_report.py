"""Builds docs/report/bao-cao.html: one self-contained printable file
(figures embedded as base64), from docs/report/bao-cao.md.

    uv run --with markdown python analysis/build_report.py

Open the HTML in a browser and print to PDF (A4). Tables written by
analysis/plots.py are inserted where the Markdown says {{include data/x.md}}.
"""
import base64
import os
import re

import markdown

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
REP = os.path.join(ROOT, "docs", "report")


def build(name, out):
    src = open(os.path.join(REP, name), encoding="utf-8").read()
    src = re.sub(r"\{\{include (.+?)\}\}",
                 lambda m: open(os.path.join(REP, m.group(1)), encoding="utf-8").read(), src)
    html = markdown.markdown(src, extensions=["tables", "fenced_code", "toc", "sane_lists"])

    def embed(m):
        path = os.path.join(REP, m.group(1))
        data = base64.b64encode(open(path, "rb").read()).decode()
        return f'src="data:image/png;base64,{data}"'

    html = re.sub(r'src="(figures/[^"]+)"', embed, html)
    page = f"""<!DOCTYPE html><html lang="vi"><head><meta charset="utf-8">
<title>Báo cáo dbbench</title><style>
@page {{ size: A4; margin: 16mm 15mm; }}
body {{ font-family: "Times New Roman", "DejaVu Serif", serif; font-size: 11.5pt; line-height: 1.42;
       max-width: 180mm; margin: auto; color: #111; }}
h1 {{ font-size: 18pt; text-align: center; margin-bottom: 2mm; }}
h2 {{ font-size: 14pt; border-bottom: 1px solid #999; margin-top: 7mm; break-after: avoid; }}
h3 {{ font-size: 12pt; margin-top: 5mm; break-after: avoid; }}
table {{ border-collapse: collapse; font-size: 8.5pt; margin: 2mm 0; break-inside: avoid; }}
th, td {{ border: 1px solid #aaa; padding: 1px 4px; text-align: left; }}
th {{ background: #eee; }}
code {{ font-family: "DejaVu Sans Mono", monospace; font-size: 9pt; }}
pre {{ background: #f6f6f6; padding: 2mm; font-size: 8.3pt; line-height: 1.25; overflow-x: auto;
       break-inside: avoid; border: 1px solid #ddd; }}
img {{ max-width: 100%; display: block; margin: 2mm auto; break-inside: avoid; }}
blockquote {{ border-left: 3px solid #888; margin-left: 0; padding-left: 4mm; color: #333; }}
.center {{ text-align: center; }}
.caption {{ font-size: 9pt; color: #555; text-align: center; margin: 0 0 4mm; }}
img {{ max-height: 235mm; width: auto; }}
</style></head><body>{html}</body></html>"""
    with open(os.path.join(REP, out), "w", encoding="utf-8") as f:
        f.write(page)
    print("wrote", out)


if __name__ == "__main__":
    build("bao-cao.md", "bao-cao.html")
    if os.path.exists(os.path.join(REP, "question-bank.md")):
        build("question-bank.md", "question-bank.html")
