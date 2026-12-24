"""Charts and tables for the report, from results/rq1.csv and results/rq2.csv.

    uv run --with matplotlib --with pandas python analysis/plots.py

Every figure puts a measurement next to the value theory predicts. Medians
over the repetitions; error bars show min..max of the repetitions.
"""
import math
import os
import sys

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import pandas as pd

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
FIG = os.path.join(ROOT, "docs", "report", "figures")
DATA = os.path.join(ROOT, "docs", "report", "data")
os.makedirs(FIG, exist_ok=True)
os.makedirs(DATA, exist_ok=True)
plt.rcParams.update({"figure.dpi": 130, "font.size": 9, "axes.grid": True, "grid.alpha": 0.3,
                     "font.family": "DejaVu Sans"})
PAGE_COLORS = {4096: "#1f77b4", 8192: "#ff7f0e", 16384: "#2ca02c"}


def capacity(page, key, value):
    """K = ⌊(P − 40)/(k + v + 10)⌋, t = ⌊(K+1)/2⌋, max keys 2t − 1 (SPEC §5.5)."""
    K = (page - 40) // (key + value + 10)
    t = (K + 1) // 2
    return K, t, 2 * t - 1


def height_bounds(n, t):
    """Levels L: ⌈log_2t(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1 (lecture: h = L − 1)."""
    return math.ceil(math.log(n + 1) / math.log(2 * t)), math.floor(math.log((n + 1) / 2) / math.log(t)) + 1


def agg(df, by, col):
    g = df.groupby(by)[col]
    return g.median(), g.min(), g.max()


def save(fig, name):
    fig.tight_layout()
    fig.savefig(os.path.join(FIG, name))
    plt.close(fig)
    print("wrote", name)


def fmt_cell(col, v, floatfmt):
    """Throughput columns read better as whole numbers with separators."""
    if isinstance(v, float) and ("/s" in col):
        return f"{v:,.0f}"
    return floatfmt.format(v) if isinstance(v, float) else str(v)


def md_table(df, path, floatfmt="{:.3f}"):
    cols = list(df.columns)
    lines = ["| " + " | ".join(map(str, cols)) + " |", "|" + "---|" * len(cols)]
    for _, r in df.iterrows():
        lines.append("| " + " | ".join(fmt_cell(c, v, floatfmt) for c, v in zip(cols, r)) + " |")
    with open(os.path.join(DATA, path), "w") as f:
        f.write("\n".join(lines) + "\n")
    print("wrote", path)


def rq1(df):
    ns = df[df.batch == "rq1/nsweep"].copy()
    ns["splits_per_insert"] = ns.splits / ns.n_records
    ns["writes_per_insert"] = ns.load_writes / ns.n_records
    ns["L_reads_bound"] = ns.height

    # Fig 1: height vs N with the theorem's bounds (random load).
    fig, ax = plt.subplots(figsize=(6, 3.6))
    for p, c in PAGE_COLORS.items():
        d = ns[(ns.page_size == p) & (ns.load_order == "random")]
        if d.empty:
            continue
        med, lo, hi = agg(d, "n_records", "height")
        ax.plot(med.index, med.values, "o-", color=c, label=f"đo được, page {p//1024} KB")
        _, t, _ = capacity(p, 16, 100)
        xs = sorted(d.n_records.unique())
        b = [height_bounds(n, t) for n in xs]
        ax.fill_between(xs, [x[0] for x in b], [x[1] for x in b], color=c, alpha=0.12,
                        label=f"cận lý thuyết (t={t})")
    ax.set_xscale("log")
    ax.set_xlabel("số bản ghi N")
    ax.set_ylabel("chiều cao L (số mức)")
    ax.set_title("Chiều cao cây so với định lý h ≤ log_t((n+1)/2)")
    ax.legend(fontsize=7)
    save(fig, "rq1_height.png")

    # Fig 2: physical reads per cold lookup vs N, with L as the upper bound.
    fig, ax = plt.subplots(figsize=(6, 3.6))
    for p, c in PAGE_COLORS.items():
        d = ns[(ns.page_size == p) & (ns.load_order == "random")]
        if d.empty:
            continue
        med, lo, hi = agg(d, "n_records", "reads_per_op")
        ax.errorbar(med.index, med.values, yerr=[med - lo, hi - med], fmt="o-", color=c, capsize=3,
                    label=f"page đọc / lookup, {p//1024} KB")
        hm, _, _ = agg(d, "n_records", "height")
        ax.plot(hm.index, hm.values, "--", color=c, alpha=0.6, label=f"L (cận trên), {p//1024} KB")
    ax.set_xscale("log")
    ax.set_xlabel("số bản ghi N")
    ax.set_ylabel("page đọc từ đĩa / lookup")
    ax.set_title("Lookup cache lạnh, buffer pool 5% dữ liệu: số page đọc ≤ L")
    ax.legend(fontsize=7, ncol=2)
    save(fig, "rq1_reads_per_lookup.png")

    # Fig 3: fill factor by insert order and page size, vs 50% / ln2 ≈ 69%.
    fig, ax = plt.subplots(figsize=(6, 3.3))
    big = ns[ns.n_records == ns.n_records.max()]
    width = 0.35
    for j, order in enumerate(["sequential", "random"]):
        d = big[big.load_order == order]
        med, lo, hi = agg(d, "page_size", "fill_factor")
        xs = [list(PAGE_COLORS).index(p) + (j - 0.5) * width for p in med.index]
        ax.bar(xs, med.values, width, yerr=[med - lo, hi - med], capsize=3,
               label="key tăng dần" if order == "sequential" else "key ngẫu nhiên")
    ax.axhline(0.5, color="k", ls=":", lw=1)
    ax.axhline(math.log(2), color="r", ls="--", lw=1)
    ax.text(2.45, 0.5, "50%", va="bottom", fontsize=7)
    ax.text(2.45, math.log(2), "ln 2 ≈ 69%", va="bottom", fontsize=7, color="r")
    ax.set_xticks(range(3), [f"{p//1024} KB" for p in PAGE_COLORS])
    ax.set_ylim(0, 1)
    ax.set_ylabel("fill factor (key / (node × (2t−1)))")
    ax.set_title(f"Fill factor node sau khi nạp N = {int(big.n_records.max()):,} bản ghi")
    ax.legend(fontsize=7, loc="lower left")
    save(fig, "rq1_fill.png")

    # Fig 4: splits per insert vs the 1/(t−1) bound.
    fig, ax = plt.subplots(figsize=(6, 3.3))
    for p, c in PAGE_COLORS.items():
        for order, mk in [("random", "o-"), ("sequential", "s--")]:
            d = ns[(ns.page_size == p) & (ns.load_order == order)]
            if d.empty:
                continue
            med, _, _ = agg(d, "n_records", "splits_per_insert")
            ax.plot(med.index, med.values, mk, color=c, label=f"{p//1024} KB, {'ngẫu nhiên' if order=='random' else 'tăng dần'}")
        _, t, _ = capacity(p, 16, 100)
        ax.axhline(1 / (t - 1), color=c, ls=":", lw=1)
    ax.set_xscale("log")
    ax.set_xlabel("số bản ghi N")
    ax.set_ylabel("số lần split / insert")
    ax.set_title("Split node trên mỗi insert (chấm: cận 1/(t−1))")
    ax.legend(fontsize=7, ncol=2)
    save(fig, "rq1_splits.png")

    # Table: the N sweep.
    rows = []
    for (p, order, n), d in ns.groupby(["page_size", "load_order", "n_records"]):
        K, t, mk = capacity(p, 16, 100)
        lo, hi = height_bounds(n, t)
        rows.append({"page": p, "thứ tự": order, "N": f"{n:,}", "t": t, "L đo": int(d.height.median()),
                     "cận L": f"{lo}..{hi}", "fill": d.fill_factor.median(),
                     "split/insert": d.splits_per_insert.median(), "1/(t−1)": 1 / (t - 1),
                     "ghi/insert": d.writes_per_insert.median(),
                     "đọc/lookup": d.reads_per_op.median(), "hit rate": d.hit_rate.median(),
                     "nạp (s)": d.load_secs.median(), "lookup/s": d.ops_per_sec.median()})
    md_table(pd.DataFrame(rows), "rq1_nsweep.md")

    # Key size / value size: fanout depends on key size relative to page size (slide 6).
    rows = []
    for name, col in [("rq1/keysize", "key_size"), ("rq1/valuesize", "value_size")]:
        for v, d in df[df.batch == name].groupby(col):
            k, vv = (v, 100) if col == "key_size" else (16, v)
            K, t, mk = capacity(4096, k, vv)
            n = int(d.n_records.iloc[0])
            lo, hi = height_bounds(n, t)
            rows.append({"thay đổi": col, "giá trị (B)": v, "K": K, "t": t, "L đo": int(d.height.median()),
                         "cận L": f"{lo}..{hi}", "fill": d.fill_factor.median(),
                         "page dữ liệu": int(d.data_pages.median()), "đọc/lookup": d.reads_per_op.median(),
                         "lookup/s": d.ops_per_sec.median()})
    if rows:
        md_table(pd.DataFrame(rows), "rq1_keyvalue.md")


VARIANT_NAMES = {
    "default": "default (lecture)",
    '{"split_timing":"on_overflow"}': "split on overflow (bottom-up)",
    '{"split_ratio":"skewed_90_10"}': "90/10 split",
    '{"overflow":"redistribute"}': "redistribute before split",
    '{"delete":"fix_underflow"}': "delete: fix underflow (bottom-up)",
    '{"delete":"lazy"}': "lazy delete",
    '{"node_search":"linear"}': "linear node search",
}


def rq2(df):
    d = df[df.batch.isin(["rq2/readwrite", "rq2/insert"])].copy()
    d["variant"] = d.options.map(lambda s: VARIANT_NAMES.get(s, s))
    order = list(VARIANT_NAMES.values())
    cells = [("W1", "uniform"), ("W2", "uniform"), ("W3", "uniform"), ("W3", "zipf"),
             ("W5", "uniform"), ("W5", "zipf"), ("W7", "uniform"), ("W7", "zipf")]
    fig, axes = plt.subplots(2, 4, figsize=(12, 6), sharey=False)
    best_rows = []
    for ax, (w, dist) in zip(axes.flat, cells):
        x = d[(d.workload == w) & (d.distribution == dist)]
        if x.empty:
            ax.set_visible(False)
            continue
        med, lo, hi = agg(x, "variant", "io_per_op")
        med = med.reindex([v for v in order if v in med.index])
        lo, hi = lo.reindex(med.index), hi.reindex(med.index)
        ax.barh(range(len(med)), med.values, xerr=[med - lo, hi - med], capsize=2, color="#4c72b0")
        ax.set_yticks(range(len(med)), med.index if ax in axes[:, 0] else [""] * len(med), fontsize=7)
        ax.invert_yaxis()
        ax.set_title(f"{w} · {dist}", fontsize=9)
        ax.set_xlabel("(page đọc + ghi) / thao tác", fontsize=7)
        # Selection rule (SPEC §6.4): lowest median I/O per op; within 5% → higher throughput.
        tp = x.groupby("variant").ops_per_sec.median()
        best_io = med.min()
        close = med[med <= best_io * 1.05].index
        winner = tp.reindex(close).idxmax()
        dflt = med.get(VARIANT_NAMES["default"], float("nan"))
        lowest = med.idxmin()
        best_rows.append({"workload": w, "phân phối": dist, "được chọn (§6.4)": winner,
                          "I/O/op": med[winner], "I/O thấp nhất": f"{lowest} ({med[lowest]:.3f})",
                          "I/O/op default": dflt,
                          "giảm so với default": f"{100*(1-med[winner]/dflt):.1f}%" if dflt else "",
                          "ops/s": tp[winner]})
        bi = list(med.index).index(winner)
        ax.get_children()[bi].set_color("#dd8452")
    fig.suptitle("RQ2: chi phí I/O mỗi thao tác theo variant (cam = được chọn theo tiêu chí §6.4)", fontsize=10)
    save(fig, "rq2_io_per_op.png")
    md_table(pd.DataFrame(best_rows), "rq2_decision.md")

    # Full RQ2 numbers.
    rows = []
    for (w, dist, v), x in d.groupby(["workload", "distribution", "variant"]):
        rows.append({"W": w, "phân phối": dist, "variant": v, "đọc/op": x.reads_per_op.median(),
                     "ghi/op": x.writes_per_op.median(), "I/O/op": x.io_per_op.median(),
                     "fetch/op": x.fetches_per_op.median(), "hit": x.hit_rate.median(),
                     "fill cuối": x.end_fill_factor.median(), "L cuối": int(x.end_height.median()),
                     "ops/s": x.ops_per_sec.median(), "p99 µs": x.p99_us.median()})
    md_table(pd.DataFrame(rows), "rq2_all.md")

    # Fill factor after the measured phase, by variant, for insert-heavy workloads.
    fig, ax = plt.subplots(figsize=(7, 3.3))
    ws = ["W1", "W2", "W7"]
    width = 0.11
    for j, v in enumerate(order):
        meds = [d[(d.workload == w) & (d.variant == v) & (d.distribution == "uniform")].end_fill_factor.median() for w in ws]
        ax.bar([i + (j - 3) * width for i in range(len(ws))], meds, width, label=v)
    ax.axhline(math.log(2), color="r", ls="--", lw=1)
    ax.set_xticks(range(len(ws)), ["W1 insert tăng dần", "W2 insert ngẫu nhiên", "W7 insert/delete 50/50"])
    ax.set_ylim(0, 1)
    ax.set_ylabel("fill factor cuối pha đo")
    ax.legend(fontsize=6, ncol=2, loc="lower right")
    ax.set_title("Fill factor node theo variant (đỏ: ln 2)")
    save(fig, "rq2_fill.png")

    # Noise floor: the same config 10 times.
    nz = df[df.batch == "rq2/noise"]
    if not nz.empty:
        rows = [{"metric": c, "median": nz[c].median(), "min": nz[c].min(), "max": nz[c].max(),
                 "spread %": 100 * (nz[c].max() - nz[c].min()) / nz[c].median()}
                for c in ["io_per_op", "reads_per_op", "writes_per_op", "ops_per_sec", "p99_us"]]
        md_table(pd.DataFrame(rows), "rq2_noise.md")


def main():
    for name, fn in [("rq1.csv", rq1), ("rq2.csv", rq2)]:
        path = os.path.join(ROOT, "results", name)
        if not os.path.exists(path):
            print("missing", path, file=sys.stderr)
            continue
        df = pd.read_csv(path)
        # Runs recorded before the new_pages column: the old sanity rule forgot
        # that NewPage is a fetch with no read. Re-check with the right
        # identity: hits + misses + pages allocated (= splits in the measured
        # phase + root splits) == fetches.
        if "new_pages" not in df.columns:
            alloc = df.end_splits + (df.end_height - df.height).clip(lower=0)
            fixed = (df.page_fetches == df.pool_hits + df.pool_misses + alloc) & \
                    (df.sanity_notes.astype("object").fillna("") == "hits+misses!=fetches")
            df.loc[fixed, "sanity_ok"] = True
            df["sanity_notes"] = df.sanity_notes.astype("object")
            df.loc[fixed, "sanity_notes"] = ""
        bad = df[df.sanity_ok != True]
        if len(bad):
            print(f"{name}: {len(bad)} runs failed sanity:", bad[["run_id", "sanity_notes"]].to_string(), file=sys.stderr)
        fn(df)


if __name__ == "__main__":
    main()
