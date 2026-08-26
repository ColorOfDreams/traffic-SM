# Cách GraphHopper thực hiện Map Matching

Tài liệu này mô tả luồng dữ liệu từ lúc API nhận GPX đến lúc GraphHopper trả kết quả map matching.  
Thuật toán được xây dựng theo mô hình HMM trong bài báo của Newson và Krumm:
*Hidden Markov Map Matching Through Noise and Sparseness*.

## 1. Các file chính

- `graphhopper/web-bundle/src/main/java/com/graphhopper/resources/MapMatchingResource.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/MapMatching.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/HmmProbabilities.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/Observation.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/State.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/ObservationWithCandidateStates.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/Transition.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/SequenceState.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/EdgeMatch.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/MatchResult.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/Distributions.java`
- `graphhopper/map-matching/src/main/java/com/graphhopper/matching/MatchDebugInfo.java`

## 2. Các khái niệm cần phân biệt

| Khái niệm | Ý nghĩa |
|---|---|
| `Observation` | Một điểm GPS quan sát được |
| `List<Observation>` | Một trace, tức chuỗi điểm GPS của một hành trình |
| `Snap` | Một điểm chiếu có thể có của GPS lên một edge |
| Candidate/`State` | Một giả thuyết map matching, về cơ bản là `Snap + hướng di chuyển` |
| `Transition` | Một cặp chuyển có hướng từ candidate trước sang candidate sau |
| `Path` | Tuyến đường GraphHopper tìm được giữa hai candidate |
| `SequenceState` | Một candidate đã được Viterbi chọn, kèm observation và path đi từ candidate trước |
| `EdgeMatch` | Một edge trong tuyến kết quả, kèm các state được gắn với edge đó |
| `MatchResult` | Object chứa toàn bộ kết quả map matching |

Lưu ý:

- Một `Observation` không phải một candidate.
- Một `Observation` cũng không phải cả trace; `List<Observation>` mới là trace.
- Một `Transition` không tự tính đường hay xác suất. Nó chỉ khai báo cặp `fromCandidate → toCandidate`.
- `MatchResult` không chạy thuật toán. Nó chỉ chứa kết quả do `MapMatching.match()` tạo ra.

## 3. Luồng tổng thể

```text
Client gửi GPX
      ↓
MapMatchingResource
      ↓ đọc GPX và tạo List<Observation>
MapMatching.match(observations)
      ↓
Lọc GPS quá gần nhau
      ↓
Tìm nhiều Candidate Snap cho mỗi GPS
      ↓
Tạo QueryGraph có virtual node tại các Snap
      ↓
Tạo candidate State = Snap + hướng
      ↓
Tính emission và transition
      ↓
Viterbi chọn chuỗi State tốt nhất
      ↓
Ghép các Path và EdgeMatch
      ↓
Tạo MatchResult
      ↓
MapMatchingResource chuyển kết quả sang dạng response
      ↓
Trả JSON, extended JSON hoặc GPX
```

# 4. `MapMatchingResource.java` – lớp API

## Vai trò

`MapMatchingResource` là lớp đứng ở biên HTTP. Nó không trực tiếp cài đặt HMM hay
Viterbi.

Nhiệm vụ chính:

1. Nhận request map matching và các tham số kèm theo.
2. Đọc nội dung GPX.
3. Lấy các điểm GPS trong GPX và tạo `List<Observation>`.
4. Chuẩn bị profile, hints và cấu hình routing cần thiết.
5. Tạo hoặc cấu hình đối tượng `MapMatching`.
6. Gọi:

   ```java
   MatchResult result = mapMatching.match(observations);
   ```

7. Chuyển `MatchResult` thành định dạng client yêu cầu.
8. Trả response HTTP hoặc báo lỗi nếu GPX/request không hợp lệ.

## Input

Input thực tế đến từ HTTP request, thường gồm:

- File hoặc nội dung GPX chứa trace GPS.
- Profile/phương tiện cần sử dụng, ví dụ profile dành cho ô tô.
- Các tham số map matching như sai số GPS.
- Kiểu kết quả mong muốn, ví dụ JSON, extended JSON hoặc GPX.
- Tùy chọn yêu cầu thêm traversal key hoặc thông tin chi tiết.

## Chuyển GPX thành Observation

Ý tưởng của bước chuyển đổi:

```text
GPX track point
├── latitude
├── longitude
├── time (GPX có thể có)
└── các dữ liệu khác
          ↓
new Observation(new GHPoint(latitude, longitude))
```

Trong thuật toán map matching mặc định đang xét, `Observation` chủ yếu giữ tọa
độ. Heading và speed không phải field của `Observation`.

## Output

`MapMatchingResource` nhận `MatchResult`, sau đó biểu diễn nó thành response:

- Hình học tuyến đường đã match.
- Khoảng cách và thời gian tuyến.
- Danh sách edge/traversal key nếu được yêu cầu.
- Các thông tin mở rộng tùy loại response.
- Hoặc GPX của tuyến sau map matching.

Tóm lại:

```text
MapMatchingResource
= nhận request + chuyển đổi dữ liệu + gọi thuật toán + định dạng response
```

# 5. `MapMatching.java` – luồng thuật toán chính

Hàm trung tâm:

```java
public MatchResult match(List<Observation> observations)
```

## Input

```java
List<Observation> observations
```

Đây là một trace GPS:

```text
[GPS₁, GPS₂, GPS₃, ..., GPSₙ]
```

Mỗi phần tử là một `Observation`.

## Bước 1 – Lọc observation

```java
List<Observation> filteredObservations =
        filterObservations(observations);
```

Mục đích:

- Loại bớt những GPS quá gần nhau.
- Giảm số lần tìm candidate.
- Giảm số lần routing giữa candidate.
- Hạn chế nhiễu khi xe đứng yên hoặc GPS dao động nhẹ.

Khoảng cách bị loại không nhất thiết bị mất hoàn toàn. Class `Observation` có
`accumulatedLinearDistanceToPrevious` để lưu khoảng cách đường thẳng tích lũy
đến observation được giữ trước đó.

## Bước 2 – Tìm Candidate Snap

```java
List<List<Snap>> snapsPerObservation =
        filteredObservations.stream()
                .map(o -> findCandidateSnaps(
                        o.getPoint().lat,
                        o.getPoint().lon
                ))
                .collect(Collectors.toList());
```

Với mỗi GPS, GraphHopper tìm nhiều vị trí có thể có trên mạng đường:

```text
GPS₁ → [Snap A, Snap B, Snap C]
GPS₂ → [Snap D, Snap E]
GPS₃ → [Snap F, Snap G, Snap H]
```

Một `Snap` chứa thông tin như:

- Điểm chiếu của GPS lên edge.
- Edge liên quan.
- Khoảng cách từ GPS tới điểm chiếu.
- Vị trí của điểm chiếu trên edge.

Đây mới chỉ là tập ứng viên. GraphHopper chưa quyết định GPS thực sự thuộc Snap
nào.

## Bước 3 – Tạo `QueryGraph`

```java
queryGraph = QueryGraph.create(graph, allSnaps);
```

Điểm Snap thường nằm giữa một edge:

```text
Node A ───────── X ───────── Node B
                  ↑ Snap
```

Router cần một node tại vị trí đó, nên `QueryGraph` tạm chia edge:

```text
Node A ─── Virtual node X ─── Node B
```

`QueryGraph`:

- Dựa trên graph đường gốc.
- Tạo virtual node và virtual edge tại các Snap.
- Cập nhật thông tin node mới vào các object `Snap`.
- Chỉ tồn tại cho lần truy vấn hiện tại, không sửa vĩnh viễn graph gốc.

Sau đó GraphHopper bọc lại `Weighting` và cấu hình router chạy trên
`QueryGraph`:

```java
Weighting queryGraphWeighting =
        queryGraph.wrapWeighting(router.getWeighting());

router.setQueryGraph(queryGraph, queryGraphWeighting);
```

## Bước 4 – Tạo các candidate `State`

```java
List<ObservationWithCandidateStates> timeSteps =
        createTimeSteps(filteredObservations, snapsPerObservation);
```

Một Snap trên đường hai chiều có thể tạo hai giả thuyết:

```text
Candidate 1 = Snap X + hướng A → B
Candidate 2 = Snap X + hướng B → A
```

Sau bước này dữ liệu có dạng:

```text
Time step GPS₁
├── State 1A
├── State 1B
└── State 1C

Time step GPS₂
├── State 2A
└── State 2B
```

## Bước 5 – Tính chuỗi Viterbi

```java
List<SequenceState<State, Observation, Path>> seq =
        computeViterbiSequence(timeSteps);
```

Đây là phần cốt lõi của HMM map matching.

### 5.1. Emission

Với từng candidate, GraphHopper lấy khoảng cách:

```text
GPS ↔ Candidate Snap
```

Sau đó gọi logic trong `HmmProbabilities` để tính emission log probability.
Candidate càng gần GPS thường có điểm emission càng tốt.

### 5.2. Transition

Với hai time step liên tiếp, GraphHopper xét các cặp:

```text
Candidate trước → Candidate sau
```

Với mỗi cặp, router tìm `Path` trên `QueryGraph`:

```text
fromCandidate
      ↓ routing trên mạng đường
toCandidate
```

GraphHopper so sánh:

- `routeLength`: chiều dài Path đi theo mạng đường.
- `linearDistance`: khoảng cách đường thẳng tích lũy giữa hai GPS.

Độ lệch:

```java
Math.abs(linearDistance - routeLength)
```

Độ lệch nhỏ thì transition hợp lý hơn. Ví dụ GPS cách nhau 100 m nhưng tuyến
giữa hai candidate dài 3 km là một transition kém hợp lý.

### 5.3. Viterbi

Viterbi kết hợp:

```text
Emission của candidate hiện tại
          +
Transition từ candidate trước
          +
Điểm tốt nhất đã tích lũy trước đó
```

Nó chỉ giữ đường tốt nhất dẫn tới mỗi candidate, rồi truy ngược ở cuối để lấy
chuỗi candidate có tổng điểm tốt nhất:

```text
State của GPS₁ → State của GPS₂ → ... → State của GPSₙ
```

Kết quả là `List<SequenceState<...>>`.

## Bước 6 – Xử lý state phụ do U-turn

Với U-turn, chuỗi có thể chứa nhiều state cho cùng một observation. Phần
`seqPerTimeStep` giữ state cuối cùng cho mỗi observation để tạo thống kê đúng
theo từng GPS.

Phần này không thay thế chuỗi `seq` đầy đủ dùng để dựng đường.

## Bước 7 – Ghép các Path

Mỗi `SequenceState` sau state đầu tiên có thể chứa `transitionDescriptor`, ở đây
là `Path` đi từ candidate trước tới candidate hiện tại.

```java
List<EdgeIteratorState> path = seq.stream()
        .filter(s -> s.transitionDescriptor != null)
        .flatMap(s -> s.transitionDescriptor.calcEdges().stream())
        .collect(Collectors.toList());
```

Ví dụ:

```text
Path GPS₁ → GPS₂: Edge 10 → Edge 11
Path GPS₂ → GPS₃: Edge 12 → Edge 13

Merged edges:
Edge 10 → Edge 11 → Edge 12 → Edge 13
```

## Bước 8 – Tạo `MatchResult`

### 8.1. Tạo danh sách `EdgeMatch`

```java
MatchResult result =
        new MatchResult(prepareEdgeMatches(seq));
```

Luồng thực tế:

```text
seq
 ↓ prepareEdgeMatches()
List<EdgeMatch>
 ↓ truyền vào constructor
MatchResult
```

### 8.2. Tạo merged path

```java
result.setMergedPath(
        new MapMatchedPath(
                queryGraph,
                queryGraphWeighting,
                path
        )
);
```

`mergedPath` là toàn bộ tuyến đường được ghép từ các transition path.

### 8.3. Gán các số liệu

```java
result.setMatchMillis(...);
```

Tổng thời gian di chuyển ước tính của tuyến đã match. Đây không phải thời gian
CPU chạy thuật toán.

```java
result.setMatchLength(...);
```

Tổng chiều dài đi theo mạng đường sau map matching.

```java
result.setGPXEntriesLength(gpxLength(observations));
```

Chiều dài của trace GPS gốc trước map matching.

```java
result.setGraph(queryGraph);
result.setWeighting(queryGraphWeighting);
```

Lưu graph và cách tính trọng số đã dùng để tạo kết quả.

### 8.4. Kết quả cuối

```text
MatchResult
├── edgeMatches
│   Danh sách edge của tuyến và các state liên quan
├── mergedPath
│   Toàn bộ tuyến đường sau map matching
├── matchLength
│   Chiều dài tuyến trên mạng đường
├── matchMillis
│   Thời gian di chuyển ước tính
├── gpxEntriesLength
│   Chiều dài trace GPS gốc
├── graph
│   QueryGraph đã sử dụng
└── weighting
    Cách tính chi phí edge
```

Sau đó:

```java
return result;
```

`MapMatchingResource` nhận object này và chuyển nó thành response cho client.

# 6. Vai trò chính xác của từng class

## `Observation.java` – khai báo object điểm GPS

Đây là class dữ liệu, không phải thuật toán và không phải candidate.

Nó lưu:

```java
private GHPoint point;
private double accumulatedLinearDistanceToPrevious;
```

- `point`: tọa độ của một GPS.
- `accumulatedLinearDistanceToPrevious`: khoảng cách đường thẳng tích lũy tới
  observation được giữ trước đó.

Class còn có constructor, getter, setter, `equals()`, `hashCode()` và
`toString()`.

## `State.java` – khai báo object candidate

`State` biểu diễn một candidate map matching được tạo từ một `Snap`, kèm thông
tin hướng/cạnh có hướng cần thiết để router xét chuyển tiếp.

Hiểu đơn giản:

```text
State ≈ vị trí Snap + hướng di chuyển có thể có
```

Nó không phải GPS gốc và không tự chạy Viterbi.

## `ObservationWithCandidateStates.java` – khai báo một time step

Class này gom:

```text
Một Observation
        +
Danh sách State ứng viên của Observation đó
```

Ví dụ:

```text
GPS₁ + [State 1A, State 1B, State 1C]
```

Nó là dữ liệu đầu vào của một bước thời gian trong Viterbi, không phải chuyển
tiếp giữa hai candidate.

## `Transition.java` – khai báo cặp candidate

Class generic này chứa:

```java
fromCandidate;
toCandidate;
```

Ví dụ:

```text
State 1A → State 2B
```

Nó có `equals()` và `hashCode()` để có thể dùng cặp transition làm key trong
`Map`, chẳng hạn map từ transition tới xác suất hoặc path.

Nó không tự chứa đầy đủ kết quả Viterbi và không tự tìm đường.

## `SequenceState.java` – khai báo một phần tử trong chuỗi kết quả Viterbi

Class này chứa:

- Candidate state được chọn.
- Observation tương ứng.
- Transition descriptor từ state trước đến state hiện tại.

Trong GraphHopper, transition descriptor được dùng ở đây là `Path`.

```text
SequenceState hiện tại
├── state: candidate đã chọn
├── observation: GPS tương ứng
└── transitionDescriptor: Path từ candidate trước
```

Toàn bộ `List<SequenceState>` tạo thành chuỗi map matching tốt nhất.

## `EdgeMatch.java` – khai báo kết quả theo từng edge

Class này chứa:

```java
private final EdgeIteratorState edgeState;
private final List<State> states;
```

- `edgeState`: một edge được đi theo một chiều cụ thể.
- `states`: các state được gắn với edge đó.

Một edge trung gian có thể xuất hiện trong tuyến dù danh sách state của nó rỗng,
vì xe được suy đoán đã đi qua edge đó giữa hai GPS.

```text
EdgeMatch
├── edgeState: Edge 100, chiều A → B
└── states: [State của GPS₁, State của GPS₂]
```

Class này chỉ chứa dữ liệu và kiểm tra đầu vào không được `null`.

## `MatchResult.java` – khai báo object kết quả tổng thể

Đây là class chứa kết quả, không chạy thuật toán.

Nó chứa:

```java
private List<EdgeMatch> edgeMatches;
private Path mergedPath;
private Weighting weighting;
private Graph graph;
private double matchLength;
private long matchMillis;
private double gpxEntriesLength;
private long gpxEntriesMillis;
```

Quan hệ:

```text
MatchResult
└── List<EdgeMatch>
    ├── EdgeMatch 1
    ├── EdgeMatch 2
    └── EdgeMatch 3
```

Trong hàm `match()` đang xét, `gpxEntriesMillis` có field và setter nhưng chưa
thấy được gán tại đó.

## `HmmProbabilities.java` – tính điểm xác suất HMM

Class này chứa hai tham số:

- `sigma`: độ lệch chuẩn dùng để mô hình hóa sai số GPS.
- `beta`: tham số phân phối mũ dùng để mô hình hóa transition.

### Emission

```java
emissionLogProbability(distance)
```

- Input: khoảng cách từ GPS tới candidate Snap.
- Output: log mật độ xác suất emission.

Candidate gần GPS thường có điểm tốt hơn.

### Transition

```java
transitionLogProbability(routeLength, linearDistance)
```

- `routeLength`: chiều dài đường đi giữa hai candidate.
- `linearDistance`: khoảng cách đường thẳng giữa hai GPS liên tiếp.

Metric:

```java
Math.abs(linearDistance - routeLength)
```

Sau đó class dùng phân phối mũ để chuyển metric thành log mật độ xác suất.

## `Distributions.java` – các công thức phân phối

Đây là class tiện ích toán học, cung cấp công thức như:

- Log mật độ của phân phối chuẩn cho emission.
- Log mật độ của phân phối mũ cho transition.

Việc dùng log giúp:

- Tránh các xác suất rất nhỏ bị làm tròn về 0.
- Biến phép nhân nhiều xác suất thành phép cộng.

Class này không biết GPS, edge hay candidate là gì; nó chỉ tính toán số học.

## `MatchDebugInfo.java` – khai báo dữ liệu debug

Class này chứa thông tin phục vụ kiểm tra quá trình map matching, chẳng hạn:

- Observation gốc và sau lọc.
- Candidate được tạo.
- State/transition đã chọn.
- Thông tin giúp quan sát vì sao thuật toán chọn kết quả đó.

Nó không tham gia quyết định candidate nào thắng, trừ việc các lớp khác ghi dữ
liệu debug vào nó.

# 7. Phân biệt các object theo từng giai đoạn

```text
GPX point
   ↓
Observation
   ↓ tìm các vị trí gần đường
List<Snap>
   ↓ thêm hướng
List<State>
   ↓ ghép theo từng GPS
ObservationWithCandidateStates
   ↓ tính transition + chạy Viterbi
List<SequenceState>
   ↓ nhóm theo edge
List<EdgeMatch>
   ↓ đóng gói toàn bộ
MatchResult
   ↓ định dạng ở API
JSON / extended JSON / GPX
```

# 8. Kết luận

Có thể chia source code thành ba nhóm:

## Nhóm API

```text
MapMatchingResource
```

Nhận request, đọc GPX, gọi thuật toán và định dạng response.

## Nhóm thuật toán

```text
MapMatching
HmmProbabilities
Distributions
```

Tìm candidate, tạo graph tạm, routing giữa candidate, tính xác suất và chạy
Viterbi.

## Nhóm object dữ liệu

```text
Observation
State
ObservationWithCandidateStates
Transition
SequenceState
EdgeMatch
MatchResult
MatchDebugInfo
```

Các class này chủ yếu khai báo cấu trúc dữ liệu được truyền qua từng giai đoạn.

Tóm gọn toàn bộ cơ chế:

```text
GraphHopper không chọn đoạn đường gần từng GPS một cách độc lập.

Nó tạo nhiều candidate cho mỗi GPS, tính:
1. Candidate gần GPS đến đâu.
2. Đường đi giữa các candidate có hợp lý không.

Sau đó Viterbi chọn chuỗi candidate tốt nhất cho toàn bộ trace và GraphHopper
ghép các transition path thành MatchResult cuối cùng.
```
