import csv, os
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.patches import FancyBboxPatch, FancyArrowPatch
import numpy as np
from datetime import datetime

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "fig")
os.makedirs(OUT, exist_ok=True)
plt.rcParams.update({"font.family": "DejaVu Sans", "font.size": 10, "axes.spines.top": False,
                     "axes.spines.right": False})
C = {"ink": "#1f2933", "mute": "#6b7785", "line": "#9aa5b1",
     "ingest": "#dbeafe", "kafka": "#fde8c8", "go": "#d7f0e0", "spark": "#fbd9d9",
     "store": "#e6e0f5", "ui": "#f1f5f9",
     "FREE": "#2f9e5b", "SLOW": "#e8a33d", "CONGESTED": "#d64545", "UNKNOWN": "#aab4be"}


def box(ax, x, y, w, h, text, fc, fs=9.5, bold=False):
    ax.add_patch(FancyBboxPatch((x, y), w, h, boxstyle="round,pad=0.02,rounding_size=0.08",
                                fc=fc, ec=C["line"], lw=1))
    ax.text(x + w / 2, y + h / 2, text, ha="center", va="center", fontsize=fs, color=C["ink"],
            fontweight="bold" if bold else "normal", linespacing=1.3)


def arrow(ax, p, q, text=None, rad=0.0, dy=0.12, color=None, ls="-"):
    ax.add_patch(FancyArrowPatch(p, q, arrowstyle="-|>", mutation_scale=12, lw=1.2,
                                 color=color or C["mute"], connectionstyle="arc3,rad=%s" % rad,
                                 linestyle=ls))
    if text:
        ax.text((p[0] + q[0]) / 2, (p[1] + q[1]) / 2 + dy, text, ha="center", fontsize=8, color=C["mute"])


def canvas(w, h):
    fig, ax = plt.subplots(figsize=(w, h))
    ax.set_xlim(0, w)
    ax.set_ylim(0, h)
    ax.axis("off")
    return fig, ax


def save(fig, name, **kw):
    fig.savefig(os.path.join(OUT, name), dpi=170, bbox_inches="tight", facecolor="white", **kw)
    plt.close(fig)


# 1. Architecture ------------------------------------------------------------
def line(ax, pts, color=None, ls="-"):
    xs, ys = zip(*pts)
    ax.plot(xs, ys, color=color or C["mute"], lw=1.2, ls=ls, solid_capstyle="butt")


fig, ax = canvas(12.4, 8.4)
# hàng 0: phụ thuộc
box(ax, 2.2, 7.1, 1.9, 0.9, "Tile38\n(cạnh đường, /map)", C["store"], fs=8.5)
box(ax, 6.2, 7.1, 1.9, 0.9, "GraphHopper\n(/match, OSM VN)", C["go"], fs=8.5)
# hàng 1: chuỗi Go + Kafka
box(ax, 0.2, 5.5, 1.6, 1.1, "GPS\nSimulator", C["ingest"], bold=True)
box(ax, 2.2, 5.5, 1.9, 1.1, "Ingest API\nPOST /v1/ingest", C["go"], bold=True)
box(ax, 4.4, 5.5, 1.2, 1.1, "gps.raw", C["kafka"], fs=9)
box(ax, 5.9, 5.5, 1.6, 1.1, "Trace\nbuilder", C["go"], bold=True)
box(ax, 7.8, 5.5, 1.2, 1.1, "gps.traces", C["kafka"], fs=9)
box(ax, 9.3, 5.5, 1.5, 1.1, "Map\nmatcher", C["go"], bold=True)
box(ax, 11.0, 5.5, 1.2, 1.1, "gps.matched", C["kafka"], fs=8.5)
for x0, x1 in ((1.8, 2.2), (4.1, 4.4), (5.6, 5.9), (7.5, 7.8), (9.0, 9.3), (10.8, 11.0)):
    arrow(ax, (x0, 6.05), (x1, 6.05))
line(ax, [(3.15, 7.1), (3.15, 6.6)], ls="--")
line(ax, [(7.15, 7.1), (7.15, 6.6)], ls="--")
box(ax, 0.2, 3.9, 1.6, 1.0, "GPS Replayer\n(CSV, tùy chọn)", C["ui"], fs=8.5)
arrow(ax, (1.0, 4.9), (4.4, 5.5), rad=0.0, ls="--")
ax.text(9.9, 6.9, "Location Service (Go)", ha="center", fontsize=8.5, color=C["mute"])
ax.add_patch(FancyBboxPatch((1.95, 5.3), 8.95, 1.5, boxstyle="round,pad=0.02,rounding_size=0.1",
                            fc="none", ec=C["line"], lw=1, ls=":"))
# hàng 2: Spark streaming
box(ax, 5.4, 3.6, 4.4, 1.1, "Spark Structured Streaming\nwindow 10 s, watermark 30 s", C["spark"], bold=True)
line(ax, [(11.6, 5.5), (11.6, 4.15), (9.8, 4.15)])
ax.add_patch(FancyArrowPatch((10.2, 4.15), (9.8, 4.15), arrowstyle="-|>", mutation_scale=12, lw=1.2, color=C["mute"]))
# hàng 3: đầu ra
box(ax, 3.6, 1.9, 2.4, 1.1, "ClickHouse\ncongestion_states", C["store"], bold=True)
box(ax, 6.6, 1.9, 2.4, 1.1, "Data lake Parquet\n/lake/matched", C["store"], bold=True)
box(ax, 9.6, 1.9, 2.4, 1.1, "Kafka\ntraffic.congestion", C["kafka"], bold=True)
box(ax, 0.2, 1.9, 2.4, 1.1, "Grafana\ndashboard", C["ui"], bold=True)
arrow(ax, (5.8, 3.6), (4.8, 3.0))
arrow(ax, (7.2, 3.6), (7.2, 3.0))
arrow(ax, (9.4, 3.6), (10.4, 3.0))
arrow(ax, (3.6, 2.45), (2.6, 2.45))
arrow(ax, (8.4, 3.0), (8.4, 3.6), ls="--")
ax.text(8.55, 3.28, "baseline", fontsize=7.5, color=C["mute"])
# hàng 4: batch
box(ax, 6.6, 0.1, 2.4, 1.1, "Spark Batch\np85 theo đoạn × giờ/tuần", C["spark"], bold=True, fs=8.5)
arrow(ax, (7.2, 1.9), (7.2, 1.2))
arrow(ax, (8.4, 1.2), (8.4, 1.9))
arrow(ax, (6.6, 0.65), (4.8, 1.9), rad=-0.2)
ax.text(7.3, 1.5, "đọc", fontsize=7.5, color=C["mute"])
ax.text(8.5, 1.5, "ghi", fontsize=7.5, color=C["mute"])
ax.text(0.2, 0.9, "Màu: xanh dương/xanh lá = Go,\ncam = Kafka, đỏ = Spark, tím = lưu trữ", fontsize=8, color=C["mute"], va="center")
save(fig, "arch.png")

# 2. Data flow through Kafka ------------------------------------------------
fig, ax = canvas(12, 4.6)
stages = [
    (0.2, "gps.raw", "GPS thô,\nkey = driver_id"),
    (3.2, "gps.traces", "chuỗi 5 điểm\n(gối 2 điểm)"),
    (6.2, "gps.matched", "mỗi điểm đã khớp\nvào một đoạn đường"),
    (9.2, "traffic.congestion", "trạng thái tắc nghẽn\nmỗi cửa sổ"),
]
for x, name, sub in stages:
    box(ax, x, 2.9, 2.5, 1.2, "%s\n%s" % (name, sub), C["kafka"])
for a, b in zip(stages, stages[1:]):
    arrow(ax, (a[0] + 2.5, 3.5), (b[0], 3.5))
for t, x, col in (("Trace builder", 2.85, C["go"]), ("Map matcher\n(GraphHopper)", 5.85, C["go"]),
                  ("Spark\nStreaming", 8.85, C["spark"])):
    ax.text(x, 4.45, t, ha="center", fontsize=8.5, color=C["ink"],
            bbox=dict(boxstyle="round,pad=0.3", fc=col, ec=C["line"]))
box(ax, 4.7, 0.5, 2.8, 1.0, "gps.dead-letter\n(lỗi + bản gốc để phát lại)", C["spark"])
for x in (1.45, 4.45, 7.45):
    arrow(ax, (x, 2.9), (6.1, 1.5), ls="--", color=C["line"])
ax.text(6.1, 0.1, "Bản ghi lỗi sau khi thử lại được đẩy sang dead-letter, không chặn luồng chính.",
        ha="center", fontsize=8.5, color=C["mute"])
ax.text(0.2, 1.0, "Khóa message = driver_id nên\ncùng tài xế luôn về cùng partition\n(8 partition mỗi topic).",
        fontsize=8.5, color=C["mute"], va="center")
save(fig, "dataflow.png")

# 3. Trace overlap -------------------------------------------------------------
fig, ax = plt.subplots(figsize=(11, 3.4))
ax.set_xlim(0, 13)
ax.set_ylim(0.1, 3.4)
ax.axis("off")
for i in range(1, 12):
    ax.add_patch(plt.Circle((i, 3.0), 0.28, fc="white", ec=C["ink"], lw=1.2))
    ax.text(i, 3.0, "p%d" % i, ha="center", va="center", fontsize=8.5)
CARRY = "#f6c9c9"


def span(a, b, y, col, text, carry=0):
    ax.add_patch(FancyBboxPatch((a - 0.4, y), b - a + 0.8, 0.55, boxstyle="round,pad=0.02,rounding_size=0.1",
                                fc=col, ec=C["line"]))
    if carry:
        ax.add_patch(FancyBboxPatch((a - 0.4, y), carry - 1 + 0.8, 0.55, boxstyle="round,pad=0.02,rounding_size=0.1",
                                    fc=CARRY, ec=C["line"]))
    ax.text(b + 0.7, y + 0.27, text, ha="left", va="center", fontsize=8.5)


span(1, 5, 1.9, C["go"], "Trace 1: p1..p5, CarriedPoints = 0")
span(4, 8, 1.1, C["ingest"], "Trace 2: p4..p8, CarriedPoints = 2", carry=2)
span(7, 11, 0.3, C["go"], "Trace 3: p7..p11, CarriedPoints = 2", carry=2)
ax.text(0.6, 0.55, "Vùng hồng: điểm gối, chỉ dùng\nđể khớp đường, không tính lại.", fontsize=8.5,
        color=C["CONGESTED"], va="center")
save(fig, "trace_overlap.png")

# 4. Levels over time (real data) --------------------------------------------
rows = list(csv.DictReader(open(os.path.join(HERE, "levels.csv"), encoding="utf-8")))
times = sorted({r["t"] for r in rows})
tix = {t: i for i, t in enumerate(times)}
series = {k: np.zeros(len(times)) for k in ("FREE", "SLOW", "CONGESTED")}
for r in rows:
    if r["level"] in series:
        series[r["level"]][tix[r["t"]]] = int(r["c"])
x = [datetime.strptime(t, "%Y-%m-%d %H:%M:%S") for t in times]
total = series["FREE"] + series["SLOW"] + series["CONGESTED"]
total[total == 0] = 1
share = [100 * series[k] / total for k in ("FREE", "SLOW", "CONGESTED")]
fig, ax = plt.subplots(figsize=(10, 3.6))
ax.stackplot(x, share, labels=["FREE", "SLOW", "CONGESTED"],
             colors=[C["FREE"], C["SLOW"], C["CONGESTED"]], alpha=0.9, linewidth=0)
ax.set_ylim(0, 100)
ax.set_ylabel("Tỉ lệ đoạn đường (%)")
ax.set_xlabel("Thời gian (UTC)")
ax.legend(loc="upper center", bbox_to_anchor=(0.5, 1.14), ncol=3, frameon=False)
ax.grid(axis="y", color="#e5e9ee")
fig.autofmt_xdate()
fig.tight_layout()
fig.savefig(os.path.join(OUT, "levels.png"), dpi=170, facecolor="white")
plt.close(fig)

# 5. Throughput (real) ----------------------------------------------------------
rows = list(csv.DictReader(open(os.path.join(HERE, "throughput.csv"), encoding="utf-8")))
x = [datetime.strptime(r["t"][:19], "%Y-%m-%d %H:%M:%S") for r in rows]
y = [int(r["s"]) for r in rows]
fig, ax = plt.subplots(figsize=(10, 3.2))
ax.plot(x, y, color="#3b6ea5", lw=1.0)
ax.fill_between(x, y, color="#3b6ea5", alpha=0.15)
ax.set_yscale("log")
ax.set_ylabel("Mẫu GPS mỗi cửa sổ 10 s (log)")
ax.set_xlabel("Thời gian (UTC)")
ax.grid(axis="y", color="#e5e9ee")
fig.autofmt_xdate()
fig.tight_layout()
fig.savefig(os.path.join(OUT, "throughput.png"), dpi=170, facecolor="white")
plt.close(fig)

# 6. Load test ------------------------------------------------------------------
fig, axes = plt.subplots(1, 2, figsize=(10, 3.6))
drv = ["300", "1.000", "3.000"]
ev = [299, 999, 3097]
lag = [10, 11, 57]
axes[0].bar(drv, ev, color="#3b6ea5", width=0.55)
for i, v in enumerate(ev):
    axes[0].text(i, v + 50, ("%d" % v).replace(",", "."), ha="center", fontsize=9)
axes[0].set_ylabel("Sự kiện vào mỗi giây")
axes[0].set_xlabel("Số tài xế mô phỏng")
axes[0].set_title("Thông lượng vào", fontsize=10, loc="left")
axes[1].bar(drv, lag, color=[C["FREE"], C["FREE"], C["CONGESTED"]], width=0.55)
for i, v in enumerate(lag):
    axes[1].text(i, v + 1, "%d s" % v, ha="center", fontsize=9)
axes[1].set_ylabel("Độ trễ tới ClickHouse (giây)")
axes[1].set_xlabel("Số tài xế mô phỏng")
axes[1].set_title("Độ trễ end-to-end", fontsize=10, loc="left")
for a in axes:
    a.grid(axis="y", color="#e5e9ee")
    a.set_axisbelow(True)
fig.tight_layout()
fig.savefig(os.path.join(OUT, "load.png"), dpi=170, facecolor="white")
plt.close(fig)

# 7. Speed ratio histogram (real) ----------------------------------------------
vals = np.array([float(r["r"]) for r in csv.DictReader(open(os.path.join(HERE, "ratios.csv"), encoding="utf-8"))])
fig, ax = plt.subplots(figsize=(10, 3.4))
bins = np.linspace(0, 1, 41)
n, b, patches = ax.hist(vals, bins=bins, color="#999", edgecolor="white")
for p, left in zip(patches, b[:-1]):
    p.set_facecolor(C["FREE"] if left >= 0.8 else C["SLOW"] if left >= 0.5 else C["CONGESTED"])
ax.axvline(0.5, color=C["ink"], ls="--", lw=1)
ax.axvline(0.8, color=C["ink"], ls="--", lw=1)
top = ax.get_ylim()[1]
ax.text(0.25, top * 0.85, "CONGESTED\n< 0,5", ha="center", color=C["CONGESTED"], fontsize=9)
ax.text(0.65, top * 0.85, "SLOW\n0,5 đến 0,8", ha="center", color=C["SLOW"], fontsize=9)
ax.text(0.9, top * 0.85, "FREE\n≥ 0,8", ha="center", color=C["FREE"], fontsize=9)
ax.set_xlabel("speed_ratio = tốc độ trung vị / tốc độ tham chiếu")
ax.set_ylabel("Số cửa sổ")
fig.tight_layout()
fig.savefig(os.path.join(OUT, "ratio.png"), dpi=170, facecolor="white")
plt.close(fig)
print("ok", len(vals))
