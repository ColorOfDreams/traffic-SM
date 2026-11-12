#!/usr/bin/env python3
"""Sinh dữ liệu GPS giả lập (CSV) đúng schema của location-service.

Mỗi tài xế chạy các chặng nối tiếp nhau trên đường thật: tuyến lấy từ
GraphHopper (/route) nên dữ liệu map-match được. Vận tốc mô phỏng theo xe,
chậm lại ở góc cua và ở các vùng tắc nghẽn (hotspot) với kiểu dừng-đi.

Chỉ dùng thư viện chuẩn của Python.

    python tools/gps-fake-generator/generate.py \
        --graphhopper http://localhost:8989 \
        --output data/gps-fake/fake_gps.csv
"""
import argparse
import csv
import json
import math
import random
import sys
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timedelta, timezone

COLUMNS = [
    "driver_id", "t_timestamp", "lat", "lng", "bearing", "bearing_acc",
    "horizontal_acc", "speed", "speed_acc", "time_delta", "vertical_acc",
    "status", "vehicle_type", "time", "timestamp", "altitude", "side",
    "delta_time", "distance",
]

VN_TZ = timezone(timedelta(hours=7))
EARTH_RADIUS_M = 6371000.0

# Vùng sinh điểm đi/đến: lõi TP.HCM (đủ nhỏ để các tuyến chồng lên nhau).
DEFAULT_BBOX = (106.665, 10.750, 106.725, 10.805)  # minLon,minLat,maxLon,maxLat

# Vùng tắc nghẽn: (lat, lng, bán kính m, hệ số tốc độ).
HOTSPOTS = [
    (10.7769, 106.7009, 450.0, 0.18),  # khu trung tâm Q1
    (10.7860, 106.6830, 350.0, 0.25),
    (10.7650, 106.6920, 300.0, 0.30),
]


def haversine(lat1, lng1, lat2, lng2):
    p1, p2 = math.radians(lat1), math.radians(lat2)
    dp = p2 - p1
    dl = math.radians(lng2 - lng1)
    a = math.sin(dp / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(dl / 2) ** 2
    return 2 * EARTH_RADIUS_M * math.asin(math.sqrt(a))


def bearing_deg(lat1, lng1, lat2, lng2):
    p1, p2 = math.radians(lat1), math.radians(lat2)
    dl = math.radians(lng2 - lng1)
    y = math.sin(dl) * math.cos(p2)
    x = math.cos(p1) * math.sin(p2) - math.sin(p1) * math.cos(p2) * math.cos(dl)
    return (math.degrees(math.atan2(y, x)) + 360.0) % 360.0


def angle_diff(a, b):
    return abs((a - b + 180.0) % 360.0 - 180.0)


class Router:
    def __init__(self, base_url, timeout=15):
        self.base_url = base_url.rstrip("/")
        self.timeout = timeout

    def route(self, origin, destination, profile):
        query = urllib.parse.urlencode(
            [
                ("point", "%f,%f" % origin),
                ("point", "%f,%f" % destination),
                ("profile", profile),
                ("points_encoded", "false"),
                ("instructions", "false"),
                ("ch.disable", "true"),
            ]
        )
        try:
            with urllib.request.urlopen(
                "%s/route?%s" % (self.base_url, query), timeout=self.timeout
            ) as response:
                body = json.load(response)
        except (urllib.error.URLError, urllib.error.HTTPError, TimeoutError):
            return None
        paths = body.get("paths") or []
        if not paths:
            return None
        # GeoJSON: [lng, lat] -> (lat, lng)
        return [(lat, lng) for lng, lat in paths[0]["points"]["coordinates"]]


class Polyline:
    """Đường gấp khúc với tra cứu vị trí/hướng theo quãng đường đã đi."""

    def __init__(self, points):
        self.points = points
        self.cumulative = [0.0]
        for i in range(1, len(points)):
            self.cumulative.append(
                self.cumulative[-1] + haversine(*points[i - 1], *points[i])
            )
        self.length = self.cumulative[-1]
        self._segment = 0

    def at(self, distance):
        distance = min(max(distance, 0.0), self.length)
        while (
            self._segment < len(self.points) - 2
            and self.cumulative[self._segment + 1] < distance
        ):
            self._segment += 1
        i = self._segment
        seg_len = self.cumulative[i + 1] - self.cumulative[i]
        ratio = 0.0 if seg_len <= 0 else (distance - self.cumulative[i]) / seg_len
        lat = self.points[i][0] + ratio * (self.points[i + 1][0] - self.points[i][0])
        lng = self.points[i][1] + ratio * (self.points[i + 1][1] - self.points[i][1])
        return lat, lng, bearing_deg(*self.points[i], *self.points[i + 1])

    def turn_ahead(self, distance, lookahead=25.0):
        """Góc rẽ (độ) trong khoảng [distance, distance+lookahead]."""
        _, _, here = self.at(distance)
        ahead_distance = min(distance + lookahead, self.length)
        _, _, there = self.at(ahead_distance)
        # at() có trạng thái đoạn tăng dần; reset để lần gọi sau không lệch.
        self._segment = 0
        return angle_diff(here, there)


def hotspot_factor(lat, lng):
    factor = 1.0
    for h_lat, h_lng, radius, slow in HOTSPOTS:
        distance = haversine(lat, lng, h_lat, h_lng)
        if distance < radius:
            # Càng gần tâm càng chậm.
            blend = distance / radius
            factor = min(factor, slow + (1.0 - slow) * blend ** 2)
    return factor


class Driver:
    def __init__(self, index, rng):
        self.driver_id = str(index + 1)
        self.vehicle_type = "bike" if rng.random() < 0.7 else "car"
        # Vận tốc mong muốn (m/s): ~33-47 km/h với xe máy, ~30-50 km/h với ô tô.
        if self.vehicle_type == "bike":
            self.cruise = rng.uniform(9.0, 13.0)
            self.profile = "motorcycle"
        else:
            self.cruise = rng.uniform(8.5, 14.0)
            self.profile = "car"
        self.max_accel = 2.2 if self.vehicle_type == "bike" else 1.8
        self.max_brake = 3.5
        self.speed = 0.0
        # Mỗi tài xế lệch giây lẻ riêng để t_timestamp không trùng hàng loạt.
        self.second_jitter = rng.choice([0.0, 0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9])


def random_point(rng, bbox):
    return (rng.uniform(bbox[1], bbox[3]), rng.uniform(bbox[0], bbox[2]))


def simulate_leg(driver, polyline, start_time, rng, rows, sample_seconds):
    """Chạy hết một tuyến, thêm các dòng CSV, trả về thời điểm kết thúc."""
    distance = 0.0
    clock = start_time
    previous = None  # (lat, lng, time)
    stuck_phase = rng.uniform(0, 2 * math.pi)
    elapsed = 0.0

    while distance < polyline.length:
        lat, lng, heading = polyline.at(distance)
        factor = hotspot_factor(lat, lng)
        target = driver.cruise * factor
        if factor < 0.6:
            # Dừng-đi trong vùng tắc.
            target *= 0.5 + 0.5 * max(0.0, math.sin(elapsed / 6.0 + stuck_phase))
        turn = polyline.turn_ahead(distance)
        if turn > 40:
            target = min(target, 3.5)
        target *= rng.uniform(0.92, 1.05)

        delta = target - driver.speed
        delta = min(delta, driver.max_accel * sample_seconds)
        delta = max(delta, -driver.max_brake * sample_seconds)
        driver.speed = max(0.0, driver.speed + delta)
        distance += driver.speed * sample_seconds

        # Nhiễu GPS.
        horizontal_acc = rng.uniform(3.0, 9.0)
        sigma_deg = (horizontal_acc / 3.0) / 111000.0
        noisy_lat = lat + rng.gauss(0, sigma_deg)
        noisy_lng = lng + rng.gauss(0, sigma_deg / math.cos(math.radians(lat)))
        noisy_speed = max(0.0, driver.speed + rng.gauss(0, 0.2))
        reported_heading = -1 if noisy_speed < 0.5 else round(heading + rng.gauss(0, 3), 2) % 360

        delta_time = None if previous is None else (clock - previous[2]).total_seconds()
        step_distance = (
            None if previous is None else haversine(previous[0], previous[1], noisy_lat, noisy_lng)
        )
        previous = (noisy_lat, noisy_lng, clock)

        local = clock.astimezone(VN_TZ)
        rows.append(
            {
                "driver_id": driver.driver_id,
                # Cắt về phần mười giây để 59.96 không bị làm tròn thành "60.0".
                "t_timestamp": "%02d:%02d.%d" % (local.minute, local.second, local.microsecond // 100000),
                "lat": "%.6f" % noisy_lat,
                "lng": "%.6f" % noisy_lng,
                "bearing": reported_heading,
                "bearing_acc": "%.1f" % rng.uniform(5, 20),
                "horizontal_acc": "%.1f" % horizontal_acc,
                "speed": "%.3f" % noisy_speed,
                "speed_acc": "%.2f" % rng.uniform(0.2, 1.0),
                "time_delta": "%.1f" % sample_seconds,
                "vertical_acc": "%.1f" % rng.uniform(3, 8),
                "status": "IN TRIP",
                "vehicle_type": driver.vehicle_type,
                "time": "%d/%d/%d %d:%02d" % (local.month, local.day, local.year, local.hour, local.minute),
                "timestamp": "%.3f" % clock.timestamp(),
                "altitude": "%.1f" % (5.0 + rng.gauss(0, 1.5)),
                "side": "",
                "delta_time": "" if delta_time is None else "%.3f" % delta_time,
                "distance": "" if step_distance is None else "%.2f" % step_distance,
            }
        )

        clock += timedelta(seconds=sample_seconds)
        elapsed += sample_seconds
    return clock


def generate(args):
    rng = random.Random(args.seed)
    router = Router(args.graphhopper)
    bbox = tuple(float(v) for v in args.bbox.split(","))
    start = datetime.fromisoformat(args.start).replace(tzinfo=VN_TZ)
    end_limit = args.minutes * 60.0

    rows = []
    for index in range(args.drivers):
        driver = Driver(index, rng)
        # Tài xế vào ca lệch nhau tối đa 2 phút, tách theo giây lẻ riêng.
        clock = start + timedelta(seconds=rng.uniform(0, 120) + driver.second_jitter)
        began = clock
        position = random_point(rng, bbox)
        legs = failures = 0

        while (clock - began).total_seconds() < end_limit and failures < 10:
            destination = random_point(rng, bbox)
            points = router.route(position, destination, driver.profile)
            if not points or len(points) < 2:
                failures += 1
                continue
            polyline = Polyline(points)
            if polyline.length < 600:  # chặng quá ngắn thì bỏ
                failures += 1
                continue
            clock = simulate_leg(driver, polyline, clock, rng, rows, args.sample_seconds)
            position = points[-1]
            legs += 1
            driver.speed = 0.0
        print(
            "driver %-3s %-4s legs=%d rows=%d" % (driver.driver_id, driver.vehicle_type, legs, len(rows)),
            file=sys.stderr,
        )

    rows.sort(key=lambda r: (float(r["timestamp"]), int(r["driver_id"])))
    with open(args.output, "w", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fieldnames=COLUMNS)
        writer.writeheader()
        writer.writerows(rows)
    print("wrote %d rows to %s" % (len(rows), args.output), file=sys.stderr)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--graphhopper", default="http://localhost:8989")
    parser.add_argument("--output", default="data/gps-fake/fake_gps.csv")
    parser.add_argument("--drivers", type=int, default=30)
    parser.add_argument("--minutes", type=float, default=15, help="thời lượng chạy xe mỗi tài xế")
    parser.add_argument("--sample-seconds", type=float, default=1.0)
    parser.add_argument("--start", default="2026-10-27T08:00:00", help="giờ địa phương (UTC+7)")
    parser.add_argument("--bbox", default=",".join(str(v) for v in DEFAULT_BBOX))
    parser.add_argument("--seed", type=int, default=42)
    generate(parser.parse_args())


if __name__ == "__main__":
    main()
