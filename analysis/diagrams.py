"""Draw the report's explanatory figures into docs/report/figures/.

The lecture trees are not typed in by hand: the script replays the slide
30-33 / 45-49 commands through the real engine (`go run ./cmd/repl`) and
draws what the engine printed, so the figures cannot drift from the code.

    uv run --no-project --with matplotlib python analysis/diagrams.py
"""
import os
import re
import subprocess

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.patches import FancyArrowPatch, FancyBboxPatch, Rectangle

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, "docs", "report", "figures")
NAVY, TEAL, TEAL2, ORG, ORG2, GREY, PURPLE = "#14213d", "#1f6f68", "#d9ebe8", "#c2571a", "#f8e4d6", "#8a8478", "#5b4b8a"
plt.rcParams.update({"font.family": "DejaVu Sans", "font.size": 10})


def save(fig, name):
    os.makedirs(OUT, exist_ok=True)
    fig.savefig(os.path.join(OUT, name), dpi=170, bbox_inches="tight", facecolor="white")
    plt.close(fig)
    print("wrote", name)


# ---------------------------------------------------------------- trees

STEPS = [  # (command, caption) — the same steps as btree/lecture_test.go
    ("lecture", "Slide 30: cây ban đầu (t = 3)"),
    ("put B", "insert B: leaf còn chỗ, không split"),
    ("put Q", "insert Q: leaf R S T U V đầy → split trước khi đi xuống, T lên"),
    ("put L", "insert L: root đầy → split root, chiều cao 2 → 3"),
    ("put F", "insert F: leaf A B C D E đầy → split, C lên"),
    ("del F", "delete F: case 1 (key ở leaf)"),
    ("del M", "delete M: case 2a (predecessor L thay M)"),
    ("del G", "delete G: case 2c (merge D E + G + J K)"),
    ("del D", "delete D: case 3b (merge với root, chiều cao 3 → 2)"),
    ("del B", "delete B: case 3a (borrow: C xuống, E lên)"),
]


def lecture_states():
    """Run the steps in the REPL; return [(levels, io_line)] per step."""
    script = "".join(f"{c}\ntree\n" for c, _ in STEPS) + "quit\n"
    out = subprocess.run(["go", "run", "./cmd/repl", "-max-keys", "5"], cwd=ROOT, input=script,
                         capture_output=True, text=True, check=True).stdout
    # Output alternates: command's I/O line, then the tree, then tree's I/O.
    states, cur, ios = [], [], []
    for line in out.splitlines():
        line = line.lstrip("> ").rstrip()
        m = re.match(r"L(\d+)\s+(.*)", line)
        if m:
            nodes = re.findall(r"p(\d+)\[([^\]]*)\]", m.group(2))
            cur.append([(int(p), ks.split()) for p, ks in nodes])
        elif line.strip().startswith("[page fetches"):
            if cur:
                states.append(cur)
                cur = []
            else:
                ios.append(line.strip())
    # `lecture` prints its own tree before its I/O line, so it yields an
    # extra state and no command I/O line: align by prepending a blank.
    ios = [""] + ios[: len(STEPS) - 1]
    return states[-len(STEPS):], ios


def draw_tree(ax, levels, prev=None, title="", io=""):
    """Draw one tree; nodes whose keys changed since prev get an orange border."""
    old = {pid: ks for row in (prev or []) for pid, ks in row}
    KW, PAD, GAP, LH = 1.0, 0.35, 0.6, 2.2
    widths = [[max(1, len(ks)) * KW + 2 * PAD for _, ks in row] for row in levels]
    roww = [sum(w) + GAP * (len(w) - 1) for w in widths]
    W = max(roww)
    pos = {}
    for d, row in enumerate(levels):
        x = (W - roww[d]) / 2
        for (pid, ks), w in zip(row, widths[d]):
            pos[pid] = (x, -d * LH, w, ks)
            x += w + GAP
    for d, row in enumerate(levels[:-1]):  # edges: children are the next row, in order
        c = 0
        for pid, ks in row:
            x, y, w, _ = pos[pid]
            for i in range(len(ks) + 1):
                cid = levels[d + 1][c][0]
                c += 1
                cx, cy, cw, _ = pos[cid]
                ax.plot([x + PAD + i * KW, cx + cw / 2], [y - 0.4, cy + 0.4], color="#b9b3a6", lw=0.9, zorder=1)
    for pid, (x, y, w, ks) in pos.items():
        changed = prev is not None and old.get(pid) != ks
        ax.add_patch(FancyBboxPatch((x, y - 0.4), w, 0.8, boxstyle="round,pad=0.02,rounding_size=0.12",
                                    fc=ORG2 if changed else "white", ec=ORG if changed else GREY,
                                    lw=1.8 if changed else 0.9, zorder=2))
        for i, k in enumerate(ks):
            ax.text(x + PAD + (i + 0.5) * KW, y, k, ha="center", va="center", fontsize=10.5, fontweight="bold", zorder=3)
        ax.text(x + w / 2, y - 0.72, f"p{pid}", ha="center", va="center", fontsize=7.5, color=GREY)
    ax.set_xlim(-0.5, W + 0.5)
    ax.set_ylim(-(len(levels) - 1) * LH - 1.0, 0.7)
    ax.set_aspect("equal")
    ax.axis("off")
    ax.set_title(title + (f"   ·   {io}" if io else ""), fontsize=9.5, loc="left")


def lecture_figures():
    states, ios = lecture_states()
    short = [re.sub(r"\[page fetches (\d+) \(pool hits \d+, misses \d+\) · disk reads (\d+), writes (\d+)\]",
                    r"I/O: \1 fetch · \2 disk read · \3 disk write", s) for s in ios]
    for name, idx in (("fig_lecture_insert.png", range(0, 5)), ("fig_lecture_delete.png", range(4, 10))):
        idx = list(idx)
        ratios = [len(states[i]) * 2.2 + 1.7 for i in idx]  # panel height ∝ number of levels
        fig, axes = plt.subplots(len(idx), 1, figsize=(9.5, 0.36 * sum(ratios)), gridspec_kw={"height_ratios": ratios})
        for ax, i in zip(axes, idx):
            prev = states[i - 1] if i > 0 and i != idx[0] else None
            title = STEPS[i][1] if i != idx[0] or i == 0 else "Cây sau 4 lần insert (slide 45)"
            draw_tree(ax, states[i], prev, title, short[i] if prev is not None or i == 0 else "")
        fig.tight_layout(h_pad=0.4)
        save(fig, name)


# ---------------------------------------------------------------- layers

def layers_figure():
    fig, ax = plt.subplots(figsize=(9.5, 5.0))
    rows = [
        ("cmd/bench · cmd/runall · cmd/repl · cmd/web", "đo đạc, chạy ma trận thí nghiệm, demo", NAVY, "white"),
        ("btree", "thuật toán B-tree + 6 variant + invariant checker", TEAL, "white"),
        ("storage/bufferpool", "cache page trong RAM, Clock eviction, write-back dirty page, checksum", "#3c7f78", "white"),
        ("storage/pager", "file gồm các page cố định, free list, đếm I/O (pread / pwrite)", TEAL2, NAVY),
        ("storage/page", "định dạng byte: header, slotted page, meta page, CRC32C", "#eef5f3", NAVY),
    ]
    calls = ["interface index.Index: Get / Put / Delete / Scan / Flush / Stats / Check",
             "Fetch / NewPage / Unpin / MarkDirty / FreePage",
             "ReadPage / WritePage / Alloc / Free / Sync",
             "đọc / ghi các trường trong buffer của page"]
    H, G = 0.62, 0.38
    for i, (name, desc, fc, tc) in enumerate(rows):
        y = -i * (H + G)
        ax.add_patch(FancyBboxPatch((0, y), 10, H, boxstyle="round,pad=0.02,rounding_size=0.1", fc=fc, ec=NAVY, lw=0.8))
        ax.text(0.25, y + H / 2, name, va="center", fontsize=11, fontweight="bold", color=tc, family="DejaVu Sans Mono")
        ax.text(9.75, y + H / 2, desc, va="center", ha="right", fontsize=9, color=tc)
        if i < len(calls):
            ax.add_patch(FancyArrowPatch((1.2, y - 0.02), (1.2, y - G + 0.02), arrowstyle="-|>", mutation_scale=12, color=GREY))
            ax.text(1.45, y - G / 2, calls[i], va="center", fontsize=8.5, color="#444", style="italic")
    ax.set_xlim(-0.1, 10.1)
    ax.set_ylim(-(len(rows) - 1) * (H + G) - 0.1, H + 0.1)
    ax.axis("off")
    save(fig, "fig_layers.png")


# ---------------------------------------------------------------- slotted page

def slotted_figure():
    # Numbers of a real leaf from a 100k-record tree (page 4 KB, key 16 B,
    # value 100 B). Drawn schematically: at true scale the 40 B header and
    # 46 B slot array would be slivers.
    P, n, cell = 4096, 23, 124
    fs, fe = 40 + 2 * n, P - n * cell
    fig, ax = plt.subplots(figsize=(10, 3.5))
    xs = [0, 1.1, 2.3, 4.6, 10]  # header | slots | free | cells
    segs = [(NAVY, "header\n40 B", "white"), (PURPLE, f"slot array\n{n} × 2 B", "white"),
            ("white", f"vùng trống\n{fe - fs:,} B", NAVY), (TEAL, f"{n} cell × {cell} B = {n * cell:,} B", "white")]
    for (fc, label, tc), a, b in zip(segs, xs, xs[1:]):
        ax.add_patch(Rectangle((a, 0), b - a, 1, fc=fc, ec=NAVY, lw=0.8))
        ax.text((a + b) / 2, 0.5, label, ha="center", va="center", fontsize=9, color=tc)
    for x, lab in zip(xs, ["byte 0", "40", f"free_start = {fs}", f"free_end = {fe}", f"{P}"]):
        ax.plot([x] * 2, [-0.05, -0.15], color=NAVY, lw=0.8)
        ax.text(x, -0.2, lab, ha="center", va="top", fontsize=8, color=NAVY)
    ax.annotate("", xy=(xs[2] + 0.8, 1.15), xytext=(xs[2], 1.15), arrowprops=dict(arrowstyle="-|>", color=PURPLE))
    ax.text(xs[1], 1.3, "slot sắp theo key → binary search; mọc sang phải", fontsize=8.5, color=PURPLE)
    ax.annotate("", xy=(xs[3] - 0.8, 1.15), xytext=(xs[3], 1.15), arrowprops=dict(arrowstyle="-|>", color=TEAL))
    ax.text(10, 1.3, "cell theo thứ tự chèn; mọc sang trái", fontsize=8.5, color=TEAL, ha="right")
    cx = 5.6  # zoom on one cell (also schematic)
    for name, w, fc in (("child 8 B", 1.1, "#9a958b"), ("key 16 B", 1.2, ORG), ("value 100 B", 2.1, TEAL)):
        ax.add_patch(Rectangle((cx, -1.4), w, 0.5, fc=fc, ec=NAVY, lw=0.6))
        ax.text(cx + w / 2, -1.15, name, ha="center", va="center", fontsize=8, color="white")
        cx += w
    ax.text(5.6, -0.75, "một cell = con trái (page id) | key | value = 124 B", fontsize=8.5, color=NAVY)
    ax.plot([6.0, 5.6], [0, -0.85], color=GREY, lw=0.6, ls="--")
    ax.text(0, -1.15, "header: type · flags (bit 0 = leaf) · cell_count · free_start ·\nfree_end · page_id · aux1 = con phải nhất · aux2 ·\nCRC32C · frag_bytes · cell_size",
            fontsize=8.2, color=NAVY, va="center")
    ax.text(10, -1.65, "(không theo tỉ lệ)", fontsize=7.5, color=GREY, ha="right")
    ax.set_xlim(-0.1, 10.1)
    ax.set_ylim(-1.75, 1.5)
    ax.axis("off")
    save(fig, "fig_slotted.png")


# ---------------------------------------------------------------- split child

def split_figure():
    fig, axes = plt.subplots(1, 2, figsize=(10, 2.6))
    before = [[(2, "G M P X".split())], [(3, "A C D E".split()), (4, "J K".split()), (5, "N O".split()),
                                          (6, "R S T U V".split()), (7, "Y Z".split())]]
    after = [[(2, "G M P T X".split())], [(3, "A C D E".split()), (4, "J K".split()), (5, "N O".split()),
                                           (6, "Q R S".split()), (1, "U V".split()), (7, "Y Z".split())]]
    draw_tree(axes[0], before, None, "Trước: x = p2, con y = p6 đầy (2t − 1 = 5 key)")
    draw_tree(axes[1], after, before, "Sau SPLIT-CHILD(x, 3) rồi chèn Q: T lên x, z = p1 nhận U V")
    for ax in axes:
        ax.set_ylim(-3.2, 0.9)
    fig.tight_layout()
    save(fig, "fig_split_child.png")


# ---------------------------------------------------------------- file + free list

def file_figure():
    fig, ax = plt.subplots(figsize=(10, 2.3))
    kinds = ["meta", "node", "node", "free", "node", "node", "free", "node", "node", "free", "node", "node"]
    color = {"meta": NAVY, "node": TEAL, "free": "white"}
    for i, k in enumerate(kinds):
        ax.add_patch(Rectangle((i * 0.8, 0), 0.72, 0.7, fc=color[k], ec=NAVY, lw=0.8))
        ax.text(i * 0.8 + 0.36, 0.35, k, ha="center", va="center", fontsize=8, color="white" if k != "free" else NAVY)
        ax.text(i * 0.8 + 0.36, -0.15, f"page {i}", ha="center", fontsize=7.5, color=GREY)
        ax.text(i * 0.8 + 0.36, -0.36, f"@{i}×P", ha="center", fontsize=7, color=GREY)
    for a, b in ((9, 6), (6, 3)):  # LIFO chain: head = 9 → 6 → 3 → 0
        ax.add_patch(FancyArrowPatch((a * 0.8 + 0.36, 0.72), (b * 0.8 + 0.36, 0.72), connectionstyle="arc3,rad=0.5",
                                     arrowstyle="-|>", mutation_scale=10, color=ORG, lw=1.2))
    ax.add_patch(FancyArrowPatch((0.36, 0.72), (9 * 0.8 + 0.36, 0.72), connectionstyle="arc3,rad=-0.3",
                                 arrowstyle="-|>", mutation_scale=10, color=NAVY, lw=1, ls="--"))
    ax.text(3.6, 2.25, "meta.freelist_head = 9", fontsize=8.5, color=NAVY, ha="center")
    ax.text(9.9, 1.05, "aux1 của mỗi free page =\nfree page kế tiếp (LIFO stack)", fontsize=8.5, color=ORG, va="center")
    ax.text(9.9, 0.35, "Alloc lấy page 9 trước,\nhết free list mới nới file", fontsize=8.5, va="center")
    ax.set_xlim(-0.1, 12.2)
    ax.set_ylim(-0.5, 2.45)
    ax.axis("off")
    save(fig, "fig_file.png")


# ---------------------------------------------------------------- benchmark

def bench_arch_figure():
    """Whole benchmark: config in at the top, layers, counters out."""
    fig, ax = plt.subplots(figsize=(10, 6.9))

    def box(x, y, w, h, title, desc, fc, tc, mono=True, size=10):
        ax.add_patch(FancyBboxPatch((x, y), w, h, boxstyle="round,pad=0.02,rounding_size=0.08", fc=fc, ec=NAVY, lw=0.8))
        ax.text(x + w / 2, y + h * 0.66, title, ha="center", va="center", fontsize=size, fontweight="bold", color=tc,
                family="DejaVu Sans Mono" if mono else "DejaVu Sans")
        ax.text(x + w / 2, y + h * 0.27, desc, ha="center", va="center", fontsize=8.3, color=tc)

    def arrow(a, b, color=GREY, **kw):
        ax.add_patch(FancyArrowPatch(a, b, arrowstyle="-|>", mutation_scale=12, color=color, lw=1.2, **kw))

    X, W, H = 0, 6.6, 0.72
    rows = [  # y, title, description, fill, text colour
        (7.35, "INPUT: cấu hình JSON", "lưu trữ + dữ liệu · TreeOptions · workload · điều khiển phép đo", ORG2, NAVY),
        (6.25, "cmd/runall → cmd/bench", "sinh tổ hợp cấu hình, mỗi lần đo một process", NAVY, "white"),
        (5.15, "bench/runner + bench/workload", "quy trình đo: nạp → mở lại → đo → kiểm tra; sinh thao tác", NAVY, "white"),
        (3.85, "btree", "cấu trúc được đo, rẽ nhánh theo TreeOptions", TEAL, "white"),
        (2.75, "storage/bufferpool", "giữ page trong RAM (Clock)", "#3c7f78", "white"),
        (1.65, "storage/pager + storage/page", "đọc / ghi page, định dạng byte của page", TEAL2, NAVY),
        (0.55, "File trên đĩa", "dãy page 4, 8 hoặc 16 KB", "white", NAVY),
    ]
    for y, t, d, fc, tc in rows:
        box(X, y, W, H, t, d, fc, tc, mono=not t.startswith(("INPUT", "File")))
    calls = ["", "một cấu hình", "interface index.Index: Get / Put / Delete / Scan / Flush", "Fetch / Unpin / NewPage",
             "ReadPage / WritePage / Alloc", "pread / pwrite"]
    for (y, *_), (y2, *_), c in zip(rows, rows[1:], calls):
        arrow((0.8, y - 0.03), (0.8, y2 + H + 0.03))
        ax.text(1.05, (y + y2 + H) / 2, c, va="center", fontsize=8.3, style="italic", color="#444")

    # Counters travel up the right-hand side into the runner.
    R = 7.35
    for y, lab in ((3.85, "L, fill factor,\nsplit, merge"), (2.75, "fetch, hit, miss"), (1.65, "read, write")):
        ax.plot([X + W + 0.05, R], [y + H / 2] * 2, color=ORG, lw=1.2)
        ax.text(R + 0.12, y + H / 2, lab, va="center", fontsize=8.8, color=ORG)
    ax.plot([R, R], [1.65 + H / 2, 5.15 + H / 2 - 0.14], color=ORG, lw=1.2)
    arrow((R, 5.15 + H / 2 - 0.14), (X + W + 0.05, 5.15 + H / 2 - 0.14), color=ORG)
    ax.text(R + 0.12, 4.86, "bộ đếm đi ngược lên", fontsize=8.8, color=ORG, fontweight="bold", va="center")

    # Output column.
    box(8.0, 5.45, 2.4, H, "CSV", "một dòng mỗi lần đo", ORG2, NAVY, mono=False)
    arrow((X + W + 0.05, 5.15 + H / 2 + 0.18), (7.95, 5.15 + H / 2 + 0.18), color=NAVY)
    box(8.0, 6.45, 2.4, H, "analysis/plots.py", "trung vị, cận lý thuyết", PURPLE, "white", size=9)
    arrow((9.2, 5.45 + H + 0.03), (9.2, 6.42), color=NAVY)
    box(8.0, 7.45, 2.4, 0.9, "OUTPUT", "RQ1: số đo và lý thuyết\nRQ2: bảng quyết định", ORG2, NAVY, mono=False)
    arrow((9.2, 6.45 + H + 0.03), (9.2, 7.42), color=NAVY)
    ax.set_xlim(-0.1, 10.5)
    ax.set_ylim(0.45, 8.45)
    ax.axis("off")
    save(fig, "fig_bench_arch.png")


def bench_run_figure():
    fig, ax = plt.subplots(figsize=(10, 2.5))
    steps = [("1. Nạp", "insert N bản ghi\nFlush", NAVY, "white"),
             ("2. Mở lại", "đóng, mở file:\nbuffer pool rỗng", TEAL2, NAVY),
             ("3. Đo", "chạy M thao tác\nFlush mỗi 1000 ghi", TEAL, "white"),
             ("4. Kiểm tra", "đối chiếu bộ đếm\nCheck() toàn cây", TEAL2, NAVY),
             ("5. Xuất", "một dòng CSV\nxóa file dữ liệu", ORG2, NAVY)]
    w, g = 1.76, 0.32
    for i, (t, d, fc, tc) in enumerate(steps):
        x = i * (w + g)
        ax.add_patch(FancyBboxPatch((x, 0), w, 1.15, boxstyle="round,pad=0.02,rounding_size=0.08", fc=fc, ec=NAVY, lw=0.8))
        ax.text(x + w / 2, 0.88, t, ha="center", va="center", fontsize=10.5, fontweight="bold", color=tc)
        ax.text(x + w / 2, 0.38, d, ha="center", va="center", fontsize=8.6, color=tc)
        if i:
            ax.add_patch(FancyArrowPatch((x - g + 0.03, 0.57), (x - 0.03, 0.57), arrowstyle="-|>", mutation_scale=11, color=GREY))
    for i, lab in ((0, "hình dạng cây → RQ1"), (2, "page I/O mỗi thao tác → RQ1, RQ2")):
        x = i * (w + g)
        ax.plot([x, x, x + w, x + w], [-0.12, -0.25, -0.25, -0.12], color=ORG, lw=1.3)
        ax.text(x + w / 2, -0.42, lab, ha="center", va="center", fontsize=8.8, color=ORG)
    ax.set_xlim(-0.1, 5 * w + 4 * g + 0.1)
    ax.set_ylim(-0.6, 1.25)
    ax.axis("off")
    save(fig, "fig_bench_run.png")


def variants_figure():
    """One insert (key 20, t = 5) into a full leaf under four policies.
    The trees were checked against the engine (max_keys = 9)."""
    before = [[(2, ["10"])], [(3, "1 3 5 7".split()), (4, [str(k) for k in range(11, 20)])]]

    def tree(root, *leaves):
        return [[(2, root.split())], [(p, ks.split()) for p, ks in zip((3, 4, 1), leaves)]]
    left = "1 3 5 7"
    panels = [
        (before, "Trước: leaf phải đầy (9 key), sắp insert 20"),
        (tree("10 15", left, "11 12 13 14", "16 17 18 19 20"), "Mặc định: split đôi trước, rồi insert"),
        (tree("10 16", left, "11 12 13 14 15", "17 18 19 20"), "Split on overflow: insert trước, tràn mới split"),
        (tree("10 18", left, "11 12 13 14 15 16 17", "19 20"), "90/10 split: node trái giữ 7 key"),
        (tree("11", left + " 10", "12 13 14 15 16 17 18 19 20"), "Redistribute: 10 xuống trái, 11 lên cha, không split"),
    ]
    fig = plt.figure(figsize=(10, 5.6))
    gs = fig.add_gridspec(3, 4)
    spots = [gs[0, 1:3], gs[1, :2], gs[1, 2:], gs[2, :2], gs[2, 2:]]
    for spot, (levels, title) in zip(spots, panels):
        draw_tree(fig.add_subplot(spot), levels, None if levels is before else before, title)
    fig.tight_layout(h_pad=0.6)
    save(fig, "fig_variants.png")


def slot_ops_figure():
    """Insert / delete / compact in one slotted page. Offsets are what
    storage/page produces for a 4 KB page with 124-byte cells."""
    # title, [(slot offset, key)] in slot order, holes, changed slots, changed cells, note
    steps = [
        ("1. Đã insert 20, 10, 30", [(3848, 10), (3972, 20), (3724, 30)], [], [], [],
         "free_start = 46 · free_end = 3724 · frag = 0"),
        ("2. Insert 15", [(3848, 10), (3600, 15), (3972, 20), (3724, 30)], [], [1, 2, 3], [3600],
         "free_start = 48 · free_end = 3600 · frag = 0"),
        ("3. Delete 20", [(3848, 10), (3600, 15), (3724, 30)], [3972], [2], [3972],
         "free_start = 46 · free_end = 3600 · frag = 124"),
        ("4. Compact", [(3972, 10), (3848, 15), (3724, 30)], [], [0, 1, 2], [3972, 3848],
         "free_start = 46 · free_end = 3724 · frag = 0"),
    ]
    fig, ax = plt.subplots(figsize=(10, 4.6))
    H, STEP, HW, SW, CW = 0.62, 1.32, 1.0, 0.62, 1.15
    right = 10.0
    for n, (title, slots, holes, dslots, dcells, note) in enumerate(steps):
        y = -n * STEP
        ax.text(0, y + H + 0.12, title, fontsize=9.5, fontweight="bold", color=NAVY)
        ax.text(right, y + H + 0.12, note, fontsize=8.3, color="#444", ha="right")
        ax.add_patch(Rectangle((0, y), right, H, fc="white", ec=NAVY, lw=0.8))
        ax.add_patch(Rectangle((0, y), HW, H, fc=NAVY, ec=NAVY, lw=0.8))
        ax.text(HW / 2, y + H / 2, "header", ha="center", va="center", fontsize=8.5, color="white")
        for i, (off, _) in enumerate(slots):
            hot = i in dslots
            ax.add_patch(Rectangle((HW + i * SW, y), SW, H, fc=ORG2 if hot else "#e4dff0", ec=ORG if hot else PURPLE, lw=1.4 if hot else 0.8))
            ax.text(HW + (i + 0.5) * SW, y + H / 2, str(off), ha="center", va="center", fontsize=8.3, color=NAVY)
        for off, k in slots + [(h, None) for h in holes]:
            x = right - (4096 - off) / 124 * CW
            hot = off in dcells
            ax.add_patch(Rectangle((x, y), CW, H, fc="#eeeeee" if k is None else ORG2 if hot else TEAL2, ec=ORG if hot else TEAL,
                                   lw=1.4 if hot else 0.8, ls="--" if k is None else "-"))
            ax.text(x + CW / 2, y + H * 0.62, "lỗ hổng" if k is None else f"key {k}", ha="center", va="center", fontsize=8.5,
                    fontweight="normal" if k is None else "bold", color=NAVY)
            ax.text(x + CW / 2, y + H * 0.24, f"@{off}", ha="center", va="center", fontsize=7.3, color="#555")
    ax.set_xlim(-0.05, right + 0.05)
    ax.set_ylim(-(len(steps) - 1) * STEP - 0.05, H + 0.4)
    ax.axis("off")
    save(fig, "fig_slot_ops.png")


if __name__ == "__main__":
    lecture_figures()
    layers_figure()
    slotted_figure()
    split_figure()
    file_figure()
    bench_arch_figure()
    bench_run_figure()
    variants_figure()
    slot_ops_figure()
