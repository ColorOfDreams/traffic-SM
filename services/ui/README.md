# Traffic Manager UI

React + Vite + MapLibre UI. Geometry được đọc từ PMTiles trong browser; traffic động được query từ Location Service rồi gắn bằng `traversal_key`.

## Routes

| Route | Mục đích |
|---|---|
| `/` | Bản đồ traffic cho người dùng |
| `/manager` | Graph, traffic chi tiết và map matching thủ công |
| `/dashboard` | Chuyển sang Grafana Traffic Pipeline tại `localhost:3000` |
| `/test` | Quan sát từng stage E2E từ CSV tới Tile38 |
| `/traffic-test` | Chạy fixture và quan sát overlay |
| `/performance` | Điều khiển simulator full pipeline và đo UI |

`/performance` không còn là synthetic-only. Nó gọi simulator-service qua Vite proxy `/simulator-api`, trong khi map vẫn lấy traffic thật từ location-service qua `/api`.

## Traffic overlay

```text
PMTiles visible features
→ lấy traversal_key trong viewport
→ chia chunk 2,000
→ POST /api/ui/traffic/query với vehicle_type=car|bike
→ setFeatureState
→ MapLibre line color
```

Road class hiển thị theo zoom:

- Zoom `<11`: motorway, trunk.
- Zoom `<13`: thêm motorway/trunk link và primary.
- Zoom `<15`: thêm primary link và secondary.
- Zoom `>=15`: thêm secondary link, tertiary và tertiary link.

Màu:

| Status | Màu |
|---|---|
| `FREE` | `#22c55e` |
| `MODERATE` | `#facc15` |
| `SLOW` | `#ef4444` |
| `CONGESTED` | `#991b1b` |

Trang sản phẩm cho phép chọn Xe máy/Ô tô và mặc định Xe máy. API chỉ trả measurement của loại được chọn, không trộn car/bike. Nếu edge chưa có state cho loại đó, API mặc định hiển thị `FREE` nhưng không đánh dấu `data_sufficient=true`.

## Fallback

UI hiển thị nguyên `traffic_status` của vehicle type đã chọn và không tự decay. Mỗi loại xe có fallback riêng: giữ trạng thái trong 6 phút, hạ bậc đầu tiên, rồi cứ 3 phút hạ thêm một bậc tới `FREE`; Tile38 là nguồn trạng thái duy nhất cho UI.

## Dữ liệu bản đồ

```text
../../data/osm/graph-tiles-vietnam-20260730-motorcycle-v1/
  hanoi-vietnam-20260730-motorcycle-v1.pmtiles
```

Vite dùng thư mục graph tiles làm `publicDir`. Server production phải hỗ trợ HTTP Range Requests để browser chỉ tải tile trong viewport.

## Chạy và build

```powershell
npm install
npm run dev
```

Vite mặc định ở `http://localhost:5173`. Sau khi thêm/đổi proxy trong `vite.config.ts`, phải restart dev server; HMR không tải lại cấu hình proxy.

```powershell
npm run build
```

Bundle hiện có cảnh báo chunk JavaScript trên 500 kB; build vẫn thành công nhưng code splitting là việc tối ưu còn lại.

## Performance UI

Các control browser gồm traffic refresh và auto-pan. Chúng được giữ riêng khỏi `SimulatorRunInput`; payload `/runs` chỉ có bảy field mà simulator-service chấp nhận. UI poll trạng thái run khoảng 2 giây, đo FPS, heap khi browser hỗ trợ và latency Traffic API.
