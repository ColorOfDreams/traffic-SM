import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from docx.enum.text import WD_ALIGN_PARAGRAPH

from docx_lib import Report

HERE = os.path.dirname(os.path.abspath(__file__))
FIG = os.path.join(HERE, "fig")
OUT = os.path.join(HERE, "report_raw.docx")

r = Report()
C = WD_ALIGN_PARAGRAPH.CENTER

# ============================================================== BÌA
r.plain("BỘ GIÁO DỤC VÀ ĐÀO TẠO", C, bold=True, size=14)
r.plain("TRƯỜNG ĐẠI HỌC SƯ PHẠM KỸ THUẬT HƯNG YÊN", C, bold=True, size=14, space_after=60)
r.plain("BÀI TẬP LỚN", C, bold=True, size=22, space_after=10)
r.plain("MÔN: DỮ LIỆU LỚN (BIG DATA)", C, bold=True, size=16, space_after=40)
r.plain("HỆ THỐNG PHÂN TÍCH TẮC NGHẼN GIAO THÔNG", C, bold=True, size=18)
r.plain("THỜI GIAN THỰC TỪ DỮ LIỆU GPS CỦA TÀI XẾ", C, bold=True, size=18, space_after=50)
r.plain("NGÀNH: KHOA HỌC MÁY TÍNH", C, bold=True, size=13)
r.plain("CHUYÊN NGÀNH: TRÍ TUỆ NHÂN TẠO VÀ KHOA HỌC DỮ LIỆU", C, bold=True, size=13, space_after=30)
r.plain("SINH VIÊN: TRẦN GIA HUY – ĐỖ VĂN CUNG", C, bold=True, size=13)
r.plain("MÃ LỚP: 12423TN", C, bold=True, size=13)
r.plain("GIẢNG VIÊN HƯỚNG DẪN: [Họ tên giảng viên]", C, bold=True, size=13, space_after=70)
r.plain("HƯNG YÊN – 2026", C, bold=True, size=13)

# ============================================================== NHẬN XÉT / CAM ĐOAN / CẢM ƠN
r.special("NHẬN XÉT")
r.plain("Nhận xét của giáo viên hướng dẫn", C, italic=True, space_after=10)
for _ in range(14):
    r.plain("." * 78, space_after=6)
r.plain("GIẢNG VIÊN HƯỚNG DẪN", C, bold=True, space_before=24)
r.plain("(Ký và ghi rõ họ tên)", C, italic=True)

r.special("LỜI CAM ĐOAN")
r.p("Chúng em xin cam đoan bài tập lớn môn Dữ liệu lớn có tên là “Hệ thống phân tích tắc nghẽn giao thông thời gian thực từ dữ liệu GPS của tài xế” là sản phẩm của bản thân chúng em.")
r.p("Những phần sử dụng tài liệu tham khảo trong bài tập lớn đã được nêu rõ trong phần tài liệu tham khảo. Các kết quả trình bày trong bài tập lớn hoàn toàn là kết quả do chúng em thực hiện. Dữ liệu GPS được dùng trong bài là dữ liệu mô phỏng do chương trình của chúng em sinh ra, không phải dữ liệu của người dùng thật.")
r.p("Nếu vi phạm lời cam đoan này, chúng em xin chịu hoàn toàn trách nhiệm trước khoa và nhà trường.")
r.plain("Hưng Yên, ngày …. tháng … năm 2026", C, italic=True, space_before=14)
r.plain("Sinh viên", C, bold=True, space_before=6)

r.special("LỜI CẢM ƠN")
r.p("Để hoàn thành bài tập lớn này, lời đầu tiên chúng em xin gửi lời cảm ơn tới bộ môn Khoa học máy tính, Khoa Công nghệ thông tin – Trường Đại học Sư phạm Kỹ thuật Hưng Yên đã tạo điều kiện thuận lợi cho chúng em thực hiện bài tập lớn môn học này.")
r.p("Đặc biệt, chúng em xin chân thành cảm ơn thầy cô giảng viên hướng dẫn đã tận tình hướng dẫn, chỉ bảo chúng em trong suốt thời gian thực hiện.")
r.p("Chúng em cũng xin cảm ơn tất cả các thầy cô trong trường đã tận tình giảng dạy, trang bị cho chúng em những kiến thức cần thiết để thực hiện bài tập lớn này.")
r.p("Mặc dù đã cố gắng, nhưng với trình độ còn hạn chế, trong quá trình thực hiện đề tài không tránh khỏi những thiếu sót. Chúng em hy vọng nhận được những ý kiến nhận xét, góp ý của các thầy cô về kết quả triển khai trong bài tập lớn.")
r.p("Chúng em xin chân thành cảm ơn!")

# ============================================================== MỤC LỤC
r.special("MỤC LỤC")
r.toc('TOC \\o "1-3" \\h \\z \\u', "Mục lục sẽ được cập nhật khi mở file trong Word (nhấn chuột phải, chọn Update Field).")

# ============================================================== TỪ VIẾT TẮT
r.h1("DANH MỤC CÁC TỪ VIẾT TẮT")
r.table(
    ["STT", "Từ viết tắt", "Cụm từ tiếng Anh", "Diễn giải"],
    [
        ["1", "GPS", "Global Positioning System", "Hệ thống định vị toàn cầu"],
        ["2", "OSM", "OpenStreetMap", "Bản đồ mã nguồn mở do cộng đồng xây dựng"],
        ["3", "API", "Application Programming Interface", "Giao diện lập trình ứng dụng"],
        ["4", "HTTP", "HyperText Transfer Protocol", "Giao thức truyền siêu văn bản"],
        ["5", "JSON", "JavaScript Object Notation", "Định dạng dữ liệu văn bản dạng khóa – giá trị"],
        ["6", "CSV", "Comma-Separated Values", "Tệp văn bản dữ liệu ngăn cách bằng dấu phẩy"],
        ["7", "HMM", "Hidden Markov Model", "Mô hình Markov ẩn"],
        ["8", "OLAP", "Online Analytical Processing", "Xử lý phân tích trực tuyến"],
        ["9", "HLD", "High-Level Design", "Thiết kế mức cao"],
        ["10", "DLQ", "Dead-Letter Queue", "Hàng đợi chứa bản ghi không xử lý được"],
        ["11", "KRaft", "Kafka Raft", "Chế độ Kafka tự quản lý metadata, không dùng ZooKeeper"],
        ["12", "UTC", "Coordinated Universal Time", "Giờ phối hợp quốc tế"],
        ["13", "p85", "85th percentile", "Phân vị thứ 85"],
        ["14", "FR / NFR", "Functional / Non-functional Requirement", "Yêu cầu chức năng / phi chức năng"],
    ],
    [1.3, 2.4, 5.6, 6.7],
)

r.h1("DANH SÁCH HÌNH VẼ")
r.toc('TOC \\h \\z \\c "Hình"', "Danh sách hình vẽ sẽ được cập nhật khi mở file trong Word.")
r.h1("DANH SÁCH BẢNG")
r.toc('TOC \\h \\z \\c "Bảng"', "Danh sách bảng sẽ được cập nhật khi mở file trong Word.")

# ============================================================== CHƯƠNG 1
r.chapter_title("TỔNG QUAN VỀ ĐỀ TÀI")
r.h2("1.1 Bài toán")
r.p("Ùn tắc giao thông là vấn đề thường xuyên của các đô thị lớn. Các ứng dụng bản đồ và gọi xe cần biết đoạn đường nào đang chạy chậm hơn bình thường để tô màu đường, cảnh báo cho người dùng và gợi ý tuyến đi thay thế. Một nguồn dữ liệu rất giá trị cho việc này là vị trí GPS mà chính các tài xế đang chạy trên đường gửi về liên tục.")
r.p("Bài toán của đề tài: **cho dòng vị trí GPS của nhiều tài xế (ô tô và xe máy), xác định gần như theo thời gian thực đoạn đường nào đang tắc nghẽn.** Để làm được điều đó cần giải quyết ba khó khăn:")
r.bullets([
    "**GPS có nhiễu.** Tọa độ báo về lệch vài mét đến chục mét nên không thể kết luận xe đang ở đường nào chỉ bằng tọa độ. Cần bước khớp bản đồ (map matching) để gán chuỗi điểm vào đoạn đường cụ thể.",
    "**Tốc độ thấp chưa chắc là tắc.** Đường hẻm vốn chạy chậm, đường lớn vốn chạy nhanh. Phải so tốc độ hiện tại với tốc độ chuẩn của chính đoạn đường đó vào đúng khung giờ đó.",
    "**Khối lượng dữ liệu lớn và liên tục.** Mỗi tài xế gửi khoảng một điểm mỗi giây; hàng nghìn tài xế tạo ra hàng nghìn sự kiện mỗi giây, không ngừng nghỉ. Hệ thống phải xử lý theo luồng, chịu được lúc quá tải và khi một thành phần gặp sự cố.",
])
r.p("Vì vậy đề tài là một bài toán Big Data điển hình: dữ liệu đến liên tục với tốc độ cao, cần pipeline nhiều giai đoạn, vừa xử lý luồng (stream) để có kết quả nhanh, vừa xử lý lô (batch) để học tốc độ chuẩn từ lịch sử.")

r.h2("1.2 Mục tiêu và phạm vi")
r.p("Mục tiêu của bài tập lớn là xây dựng và vận hành thử một hệ thống hoàn chỉnh theo kiến trúc Lambda, gồm:")
r.bullets([
    "Một **bộ công cụ mô phỏng** dòng GPS thay cho việc đọc từ tệp CSV: server mô phỏng tài xế chạy liên tục trên đường thật, điều khiển được số lượng, giờ cao điểm, sự cố và lỗi dữ liệu.",
    "Một **pipeline truyền tải và tiền xử lý** bằng Apache Kafka và dịch vụ Go: kiểm tra dữ liệu, gom chuỗi điểm, khớp bản đồ bằng GraphHopper, có dead-letter.",
    "Một **tầng phân tích** bằng Apache Spark: Structured Streaming tính mức tắc nghẽn theo cửa sổ thời gian, Spark batch tính tốc độ chuẩn theo đoạn đường và giờ trong tuần.",
    "Một **tầng lưu trữ và hiển thị**: ClickHouse, data lake Parquet, Grafana.",
    "Các **phép đo thực nghiệm** về thông lượng, độ trễ, khả năng chịu lỗi và nhận diện tắc nghẽn.",
])
r.p("Phạm vi: dữ liệu GPS là mô phỏng (tài xế giả đi trên đường thật ở TP. Hồ Chí Minh), hệ thống chạy trên một máy bằng Docker Compose với một broker Kafka. Đây là mô hình chứng minh kiến trúc, chưa phải triển khai production. Cổng nhận dữ liệu giữ nguyên định dạng nên có thể thay simulator bằng thiết bị thật mà không sửa phần còn lại.")

r.h2("1.3 Dữ liệu bài toán")
r.p("Mỗi sự kiện GPS là một bản ghi JSON. Định dạng được thiết kế theo schema của bộ dữ liệu GPS tài xế ban đầu (tệp CSV), gồm các trường sau:")
r.table(
    ["Nhóm", "Trường", "Ý nghĩa"],
    [
        ["Định danh", "driver_id, vehicle_type, status", "Mã tài xế; loại xe (car hoặc bike); trạng thái (IN TRIP, ONLINE, OFFLINE). Chỉ điểm IN TRIP được tính tắc nghẽn."],
        ["Vị trí", "lat, lng, altitude, bearing", "Vĩ độ, kinh độ, độ cao, hướng 0 đến 360 độ (-1 nếu không xác định)."],
        ["Vận tốc", "speed, speed_acc", "Tốc độ (m/s) và sai số tốc độ."],
        ["Chất lượng", "horizontal_acc, vertical_acc, bearing_acc", "Sai số theo phương ngang, phương đứng và hướng."],
        ["Thời gian", "time, t_timestamp, timestamp, time_delta", "Thời điểm báo (chuỗi ngày giờ và dạng rút gọn), thời gian UNIX, khoảng cách giữa hai lần báo."],
    ],
    [2.4, 5.0, 8.6],
    caption="Các nhóm trường của một sự kiện GPS",
)
r.p("Sau khi kiểm tra, hệ thống bổ sung trường recorded_at (thời điểm chuẩn hóa theo UTC) để dùng làm thời gian sự kiện (event time) cho toàn bộ các bước sau.")
r.p("**Từ tệp CSV sang bộ công cụ mô phỏng.** Ở phiên bản đầu, dịch vụ chỉ có cổng HTTP nhận từng điểm GPS; tệp CSV chỉ là nguồn thử, được một công cụ đọc rồi gửi từng dòng vào cổng đó. Phiên bản hiện tại thay bằng server mô phỏng chạy liên tục và gửi theo lô qua cổng ingest ghi vào Kafka. Tệp CSV vẫn dùng được như một đường tùy chọn (công cụ gps-replayer).")

r.h2("1.4 Bài toán dưới góc nhìn Big Data")
r.table(
    ["Đặc trưng", "Biểu hiện trong đề tài"],
    [
        ["Volume (khối lượng)", "Trong các đợt chạy thử, simulator đã sinh hơn 1,5 triệu sự kiện; 3.000 tài xế tạo khoảng 3.000 sự kiện mỗi giây. Khối lượng tăng tuyến tính theo số tài xế và theo thời gian."],
        ["Velocity (tốc độ)", "Dữ liệu đến liên tục; kết quả chỉ có giá trị trong vài chục giây. Độ trễ từ lúc gửi đến lúc có trên ClickHouse đo được khoảng 10 giây."],
        ["Variety (đa dạng)", "JSON GPS thô, chuỗi trace, quan sát đã khớp đường, trạng thái tắc nghẽn, đồ thị đường (GeoJSON), tệp Parquet; hai loại phương tiện đi theo hai mô hình tốc độ khác nhau."],
        ["Veracity (độ tin cậy)", "Nhiễu GPS, điểm trùng, điểm đến muộn sai thứ tự, điểm không khớp được đường. Hệ thống phải lọc mà vẫn chạy đúng."],
        ["Value (giá trị)", "Mức tắc nghẽn theo đoạn đường và thời gian, làm cơ sở để cảnh báo và ra quyết định."],
    ],
    [3.6, 12.4],
    caption="Đặc trưng Big Data của đề tài",
)

r.h2("1.5 Yêu cầu hệ thống")
r.h3("1.5.1 Yêu cầu chức năng")
r.table(
    ["Mã", "Yêu cầu"],
    [
        ["FR1", "Nhận sự kiện GPS qua HTTP (một bản ghi hoặc mảng tới 5.000 bản ghi), kiểm tra hợp lệ, từ chối bản ghi sai kèm lý do."],
        ["FR2", "Gom điểm của từng tài xế thành chuỗi (trace) và khớp vào đoạn đường bằng GraphHopper."],
        ["FR3", "Tính mức tắc nghẽn (FREE, SLOW, CONGESTED, UNKNOWN) theo từng đoạn đường, loại xe và cửa sổ thời gian."],
        ["FR4", "Học tốc độ chuẩn theo đoạn đường và giờ trong tuần từ lịch sử và dùng lại cho tính toán thời gian thực."],
        ["FR5", "Lưu lịch sử trạng thái để truy vấn và hiển thị dashboard."],
        ["FR6", "Có công cụ tạo dữ liệu mô phỏng điều khiển được: số tài xế, giờ cao điểm, sự cố, lỗi dữ liệu."],
        ["FR7", "Bản ghi không xử lý được phải được giữ lại (dead-letter) để điều tra và phát lại."],
    ],
    [1.6, 14.4],
    caption="Yêu cầu chức năng",
)
r.h3("1.5.2 Yêu cầu phi chức năng")
r.table(
    ["Mã", "Yêu cầu", "Cách đáp ứng"],
    [
        ["NFR1", "Độ trễ đầu cuối vài chục giây", "Kafka làm đệm, Spark micro-batch 5 giây, cửa sổ 10 giây."],
        ["NFR2", "Không mất dữ liệu khi một thành phần khởi động lại", "Kafka lưu log; consumer commit offset sau khi xử lý xong (at-least-once); Spark có checkpoint."],
        ["NFR3", "Chịu được dữ liệu bẩn", "Kiểm tra đầu vào, loại điểm trùng và điểm cũ, dead-letter, watermark cho dữ liệu đến muộn."],
        ["NFR4", "Kết quả không bị nhân đôi khi xử lý lại", "Khóa theo tài xế giữ thứ tự; ClickHouse dùng ReplacingMergeTree để bản mới thay bản cũ."],
        ["NFR5", "Mở rộng ngang", "Topic 8 partition, nhiều worker mỗi stage, cụm Spark thêm được worker."],
        ["NFR6", "Dựng lại bằng một lệnh", "Docker Compose, chia profile sim, analytics, batch, replay."],
    ],
    [1.6, 5.6, 8.8],
    caption="Yêu cầu phi chức năng và cách đáp ứng",
)

r.h2("1.6 Bố cục báo cáo")
r.bullets([
    "**Chương 1** giới thiệu bài toán, dữ liệu và yêu cầu.",
    "**Chương 2** trình bày cơ sở lý thuyết: Kafka, map matching, Spark Structured Streaming, kiến trúc Lambda, Parquet và ClickHouse, Docker.",
    "**Chương 3** phân tích và thiết kế kiến trúc, luồng dữ liệu, thành phần và mô hình dữ liệu.",
    "**Chương 4** mô tả cài đặt qua các đoạn mã nguồn chính.",
    "**Chương 5** trình bày thực nghiệm: dữ liệu thu được, đo tải, chịu lỗi, kiểm thử.",
    "**Chương 6** kết luận và hướng phát triển. Phần phụ lục hướng dẫn chạy và tra cứu API.",
])

# ============================================================== CHƯƠNG 2
r.chapter_title("CƠ SỞ LÝ THUYẾT")
r.h2("2.1 Apache Kafka")
r.p("Apache Kafka là nền tảng truyền sự kiện phân tán, lưu các sự kiện dưới dạng log bền vững. Các khái niệm cần nắm:")
r.bullets([
    "**Topic và partition.** Dữ liệu được ghi vào topic; mỗi topic chia thành nhiều partition. Trong một partition, các message có thứ tự cố định và mỗi message có một offset.",
    "**Khóa (key).** Message có cùng key luôn vào cùng một partition nên giữ được thứ tự cho từng key. Đề tài dùng driver_id làm key để giữ thứ tự các điểm GPS của từng tài xế.",
    "**Consumer group.** Nhiều consumer thuộc cùng một nhóm chia nhau các partition; mỗi partition tại một thời điểm chỉ do một consumer trong nhóm đọc. Thêm consumer vào nhóm là cách mở rộng ngang (tối đa bằng số partition).",
    "**Offset và commit.** Consumer ghi nhớ vị trí đã đọc bằng cách commit offset. Nếu commit sau khi xử lý xong thì khi khởi động lại sẽ đọc lại từ chỗ đã commit, đảm bảo không mất dữ liệu nhưng có thể xử lý lặp (at-least-once).",
    "**Lag.** Chênh lệch giữa offset mới nhất và offset consumer đã đọc; là chỉ số chính để biết một stage có theo kịp không.",
    "**KRaft.** Chế độ Kafka tự quản lý metadata bằng giao thức Raft, không cần ZooKeeper; đề tài dùng một node vừa là broker vừa là controller.",
])
r.p("Kafka phù hợp với bài toán vì tách rời các stage xử lý, làm vùng đệm khi một stage chậm và cho phép nhiều bên đọc cùng một dữ liệu (cả dịch vụ Go và Spark cùng đọc topic gps.matched).")

r.h2("2.2 Bản đồ số và khớp bản đồ (map matching)")
r.p("OpenStreetMap (OSM) là bản đồ mã nguồn mở do cộng đồng xây dựng, cung cấp dữ liệu đường dưới dạng tệp .osm.pbf. Từ dữ liệu OSM, các công cụ định tuyến dựng ra **đồ thị đường**: nút là giao lộ, cạnh là đoạn đường giữa hai nút, mỗi cạnh có thuộc tính như loại đường, tốc độ tối đa, chiều đi.")
r.p("**Map matching** là bài toán gán một chuỗi điểm GPS có nhiễu vào chuỗi cạnh trên đồ thị đường. GraphHopper (cũng như nhiều công cụ khác) giải bằng mô hình Markov ẩn và thuật toán Viterbi (Newson và Krumm, 2009): với mỗi điểm GPS, các cạnh ở gần là các trạng thái có thể; xác suất phát xạ giảm dần theo khoảng cách từ điểm đến cạnh; xác suất chuyển so sánh khoảng cách đường chim bay giữa hai điểm với khoảng cách đi theo đường giữa hai cạnh. Kết quả là chuỗi cạnh có xác suất cao nhất.")
r.p("Trong đề tài, bản fork GraphHopper bổ sung vào phản hồi /match, cho mỗi điểm: mã đoạn đường có hướng (traversal_key, chính là edge key), tốc độ tối đa của cạnh, khoảng cách snap và cờ eligible_for_traffic. Hai chiều của cùng một cạnh có hai khóa khác nhau, nên tắc nghẽn được tính riêng cho từng chiều. Có hai profile: car và motorcycle, mỗi profile có mô hình tốc độ riêng.")

r.h2("2.3 Apache Spark và Structured Streaming")
r.p("Apache Spark là nền tảng tính toán phân tán trong bộ nhớ. Spark SQL/DataFrame cho phép viết xử lý dữ liệu dạng bảng và Spark tự phân tán công việc lên các executor. Structured Streaming coi một luồng dữ liệu như một bảng vô hạn được thêm dòng liên tục; cùng một đoạn mã DataFrame chạy được ở cả chế độ batch và streaming, nên rất hợp với kiến trúc Lambda.")
r.bullets([
    "**Micro-batch.** Spark chia luồng thành các lô nhỏ theo chu kỳ trigger (đề tài dùng 5 giây) và xử lý từng lô.",
    "**Event time và window.** Cửa sổ thời gian tính theo thời điểm sự kiện xảy ra (recorded_at) chứ không theo lúc Spark nhận được. Đề tài dùng cửa sổ tumbling 10 giây.",
    "**Watermark.** Khai báo mức trễ tối đa chấp nhận được (30 giây). Spark chỉ chốt cửa sổ và giải phóng trạng thái khi watermark đã vượt qua cuối cửa sổ, nhờ vậy dữ liệu đến muộn trong ngưỡng vẫn được tính đúng chỗ.",
    "**Output mode update.** Chỉ phát ra các cửa sổ có thay đổi trong lô hiện tại.",
    "**foreachBatch.** Cho phép viết mỗi lô ra nhiều đích khác nhau bằng mã tùy ý (ClickHouse, Kafka).",
    "**Checkpoint.** Lưu vị trí đã đọc và trạng thái cửa sổ ra đĩa để job khởi động lại vẫn chạy tiếp đúng chỗ.",
])

r.h2("2.4 Kiến trúc Lambda")
r.p("Kiến trúc Lambda (Marz và Warren) xử lý cùng một dòng dữ liệu bằng hai đường song song: **speed layer** cho kết quả nhanh nhưng xấp xỉ, và **batch layer** đọc toàn bộ lịch sử để cho kết quả chính xác nhưng chậm; tầng phục vụ kết hợp hai kết quả. Trong đề tài:")
r.bullets([
    "Speed layer: Spark Structured Streaming tính mức tắc nghẽn của mỗi cửa sổ 10 giây.",
    "Batch layer: Spark batch đọc data lake, tính tốc độ chuẩn (phân vị 85) theo đoạn đường và giờ trong tuần.",
    "Kết hợp: job streaming đọc bản baseline mới nhất ở mỗi micro-batch; nếu chưa có thì dùng tốc độ tối đa của đường theo GraphHopper.",
])
r.p("Ưu điểm là kết quả vừa nhanh vừa tự cải thiện theo thời gian; nhược điểm là phải duy trì hai job và bảo đảm hai bên dùng cùng định nghĩa (đoạn đường, loại xe, giờ trong tuần).")

r.h2("2.5 Lưu trữ phân tích: Parquet, data lake và ClickHouse")
r.bullets([
    "**Parquet** là định dạng tệp dạng cột, nén tốt, Spark đọc rất nhanh vì chỉ đọc những cột cần dùng. **Data lake** là kho lưu dữ liệu thô dạng tệp để phân tích lại bất kỳ lúc nào; đề tài chia thư mục theo ngày và giờ.",
    "**ClickHouse** là cơ sở dữ liệu cột cho phân tích (OLAP): truy vấn tổng hợp trên hàng trăm nghìn dòng trong thời gian ngắn. Họ MergeTree sắp xếp dữ liệu theo khóa. **ReplacingMergeTree(updated_at)** giữ dòng có updated_at mới nhất cho mỗi khóa sau khi merge; vì merge chạy nền nên truy vấn dùng FINAL để lấy ngay bản mới nhất. Cách này phù hợp việc Spark phát lại cùng một cửa sổ nhiều lần.",
])

r.h2("2.6 Tile38 và Grafana")
r.p("**Tile38** là cơ sở dữ liệu không gian địa lý trong bộ nhớ, hỗ trợ lưu hình học và truy vấn theo vùng hay điểm gần nhất. Đề tài dùng Tile38 để lưu cạnh đường phục vụ bản đồ demo. **Grafana** là công cụ dựng dashboard; plugin ClickHouse cho phép viết truy vấn SQL trực tiếp trên ClickHouse. Datasource và dashboard được nạp tự động từ tệp (provisioning) nên dựng lại hệ thống không phải cấu hình thủ công.")

r.h2("2.7 Docker và Docker Compose")
r.p("Docker đóng gói từng thành phần cùng môi trường chạy vào container. Docker Compose khai báo cả hệ thống nhiều container trong một tệp docker-compose.yml: mạng nội bộ, volume lưu dữ liệu, biến môi trường, thứ tự khởi động (depends_on, healthcheck). **Profile** cho phép bật từng nhóm dịch vụ khi cần: lõi xử lý chạy mặc định; sim, analytics, batch, replay bật riêng.")

r.h2("2.8 Go và mô hình đồng thời")
r.p("Dịch vụ xử lý (Location Service) viết bằng Go. Go có goroutine nhẹ và channel nên rất hợp với tác vụ nhiều I/O song song, như gọi GraphHopper cho nhiều trace cùng lúc. Kết nối Kafka dùng thư viện franz-go. Để giữ thứ tự theo tài xế mà vẫn song song, mỗi lô bản ghi đọc từ Kafka được chia cho các worker theo hash của key; cùng key luôn rơi vào cùng worker.")

r.h2("2.9 Ngữ nghĩa giao nhận và tính idempotent")
r.p("Ba mức đảm bảo khi truyền tin: at-most-once (có thể mất), at-least-once (không mất nhưng có thể lặp) và exactly-once (đúng một lần). Đề tài chọn at-least-once ở các stage Go và Spark, rồi làm cho nơi ghi cuối là **idempotent**: ghi lặp cùng một kết quả không làm sai dữ liệu (ClickHouse ghi đè theo khóa cửa sổ). Kết quả cuối cùng vì vậy có hiệu lực như exactly-once mà không cần giao dịch phân tán.")

# ============================================================== CHƯƠNG 3
r.chapter_title("PHÂN TÍCH VÀ THIẾT KẾ HỆ THỐNG")
r.h2("3.1 Kiến trúc tổng thể")
r.p("Hệ thống được thiết kế theo ba ý tưởng chính: (1) Kafka là trục trung tâm, mọi stage chỉ đọc một topic và ghi một topic; (2) kiến trúc Lambda với đường nhanh và đường chậm dùng chung dữ liệu; (3) tách việc nặng (khớp bản đồ) khỏi việc tổng hợp theo cửa sổ (Spark). Hình 3.1 trình bày các khối chính.")
r.figure(os.path.join(FIG, "arch.png"), "Kiến trúc tổng thể của hệ thống", 15.5)
r.table(
    ["Tầng", "Thành phần", "Nhiệm vụ"],
    [
        ["Thu thập", "gps-simulator, gps-replayer, POST /v1/ingest", "Tạo hoặc nhận GPS, kiểm tra, ghi vào Kafka."],
        ["Truyền tải", "Apache Kafka", "Log sự kiện bền vững, phân vùng theo driver_id."],
        ["Chuẩn bị dữ liệu", "Trace builder, Map matcher (Go), GraphHopper", "Từ điểm rời rạc thành quan sát có traversal_key."],
        ["Phân tích", "Spark Streaming, Spark Batch", "Cửa sổ thời gian, trung vị tốc độ, mức tắc nghẽn, baseline."],
        ["Lưu trữ", "ClickHouse, Parquet data lake, Tile38", "Lịch sử truy vấn nhanh, kho dữ liệu thô cho batch, tra cứu không gian."],
        ["Trình bày", "Grafana, Kafka UI, /map", "Dashboard, quan sát topic, bản đồ demo."],
    ],
    [2.8, 6.0, 7.2],
    caption="Các tầng của hệ thống",
)

r.h2("3.2 Thiết kế luồng dữ liệu")
r.p("Một điểm GPS đi qua các bước: simulator gửi lô tới cổng ingest; cổng ingest kiểm tra và ghi vào gps.raw; trace builder gom thành trace ghi vào gps.traces; map matcher gọi GraphHopper rồi ghi gps.matched; Spark đọc gps.matched, tính mức tắc nghẽn và ghi ra ClickHouse, Kafka traffic.congestion và data lake. Mọi stage lỗi sau khi thử lại đều đẩy bản ghi sang gps.dead-letter.")
r.figure(os.path.join(FIG, "dataflow.png"), "Luồng dữ liệu qua các topic Kafka", 15.5)
r.table(
    ["Topic", "Ghi", "Đọc", "Nội dung"],
    [
        ["gps.raw", "Ingest API, gps-replayer", "Trace builder", "Một điểm GPS đã chuẩn hóa; key = driver_id."],
        ["gps.traces", "Trace builder", "Map matcher", "Chuỗi tối đa 5 điểm kèm carried_points."],
        ["gps.matched", "Map matcher", "Traffic stage (Go), Spark Streaming", "Một điểm đã khớp vào đoạn đường."],
        ["gps.dead-letter", "Mọi stage Go", "Con người, công cụ phát lại", "Lỗi, vị trí gốc và nội dung gốc của bản ghi."],
        ["traffic.congestion", "Spark Streaming", "Hệ thống bên ngoài (tùy chọn)", "Trạng thái tắc nghẽn của một cửa sổ; key = traversal_key."],
    ],
    [3.2, 3.6, 4.0, 5.2],
    caption="Các topic Kafka",
)
r.p("Cả năm topic có 8 partition, replication factor 1, do dịch vụ kafka-init tạo; tính năng tự tạo topic bị tắt để tránh topic sinh ra do gõ nhầm tên.")

r.h2("3.3 Thiết kế các thành phần")
r.h3("3.3.1 Server mô phỏng tài xế (gps-simulator)")
r.p("Mỗi tài xế là một agent có loại xe (xe máy hoặc ô tô), tốc độ mong muốn, gia tốc và phanh riêng. Agent xin tuyến từ GraphHopper, đi dọc tuyến, hết tuyến thì xin tuyến mới từ điểm vừa tới. Mỗi tick (mặc định 1 giây), World tạo cho mỗi agent một bản ghi GPS có nhiễu rồi bộ gửi gom lô tối đa 500 bản ghi và POST tới cổng ingest. Server có API điều khiển ở cổng 8090: đổi số tài xế, bật giờ cao điểm, tạo hoặc gỡ sự cố, đặt tỉ lệ lỗi dữ liệu (mất, trùng, đến muộn).")
r.h3("3.3.2 Cổng ingest")
r.p("POST /v1/ingest nhận một bản ghi hoặc một mảng (tối đa 5.000 bản ghi, 8 MB). Từng bản ghi được chuẩn hóa và kiểm tra; bản hợp lệ được ghi vào gps.raw, bản sai được liệt kê trong phản hồi cùng chỉ số và lý do. Cổng trả 202 ngay khi ghi Kafka xong mà không chờ xử lý phía sau (503 nếu ghi Kafka thất bại). Cách làm này tách tốc độ nhận khỏi tốc độ xử lý.")
r.h3("3.3.3 Trace builder")
r.p("Mỗi tài xế có một buffer. Khi đủ 5 điểm hoặc khoảng thời gian trong buffer đạt 30 giây thì đóng trace và giữ lại 2 điểm cuối làm điểm gối cho trace sau. Điểm có thời gian không lớn hơn điểm trước của cùng tài xế bị từ chối.")
r.figure(os.path.join(FIG, "trace_overlap.png"), "Các trace gối đầu nhau 2 điểm", 14.5)
r.h3("3.3.4 Map matcher")
r.p("Gửi cả trace dưới dạng GPX tới /match của GraphHopper, dùng profile theo loại xe. Kết quả được kiểm tra chặt rồi chuyển thành các quan sát; điểm gối bị loại trước khi ghi gps.matched. Mỗi trace được thử lại tối đa 3 lần; hết lượt thì ghi dead-letter. Có nhiều worker chạy song song, chia theo hash của driver_id.")
r.h3("3.3.5 Traffic stage trong Go")
r.p("Đọc gps.matched và tính tắc nghẽn ngay trong RAM với cửa sổ 10 giây; kết quả xem được ở GET /v1/traffic/states. Đây là đường nhanh nội bộ, độc lập với Spark, dùng để kiểm chứng chéo kết quả. Trạng thái này mất khi dịch vụ khởi động lại (lịch sử đã ở ClickHouse).")
r.h3("3.3.6 Spark Structured Streaming")
r.p("Đọc gps.matched, giữ các điểm hợp lệ (đã khớp, đủ điều kiện giao thông, đang trong chuyến, có traversal_key), nhóm theo cửa sổ 10 giây, graph_version, traversal_key và vehicle_type; tính trung vị tốc độ, số mẫu, số tài xế khác nhau. Ở mỗi micro-batch, làm giàu bằng tốc độ chuẩn rồi tính tỉ lệ, điểm và mức tắc nghẽn, ghi ra ClickHouse và Kafka. Một query riêng ghi mọi quan sát ra data lake Parquet.")
r.h3("3.3.7 Spark batch tính baseline")
r.p("Đọc data lake, với mỗi (đoạn đường, loại xe, giờ trong tuần) lấy phân vị 85 của tốc độ, chỉ giữ nhóm có ít nhất 20 mẫu. Kết quả ghi vào thư mục tạm rồi đổi tên thành /lake/baseline/run=<epoch> để job streaming không bao giờ đọc phải bản dở dang, đồng thời ghi vào ClickHouse.")
r.h3("3.3.8 ClickHouse và Grafana")
r.p("ClickHouse có hai bảng chính (congestion_states, baseline_speed) và một view latest_congestion. Grafana có dashboard 7 panel đọc trực tiếp từ ClickHouse: số đoạn đang tắc, độ trễ pipeline, số mẫu đã xử lý, tỉ lệ dùng baseline, số đoạn theo mức theo thời gian, top 15 đoạn tắc nhất và thông lượng.")

r.h2("3.4 Mô hình dữ liệu")
r.h3("3.4.1 Quan sát đã khớp đường (gps.matched)")
r.table(
    ["Trường", "Ý nghĩa"],
    [
        ["graph_version", "Phiên bản đồ thị đường (ví dụ vietnam-20260730-motorcycle-v1). Khóa đoạn đường chỉ có nghĩa trong cùng một phiên bản."],
        ["traversal_key", "Mã đoạn đường có hướng (edge key của GraphHopper)."],
        ["matched, traffic_eligible", "Điểm đã khớp được không; có đủ điều kiện đưa vào tính giao thông không (loại đường từ motorway đến tertiary)."],
        ["max_speed_mps", "Tốc độ tối đa của đoạn đường (đã đổi từ km/h sang m/s)."],
        ["snapped_lat, snapped_lng, snap_distance_m", "Vị trí sau khi khớp và khoảng lệch so với điểm gốc."],
        ["speed, status, vehicle_type, recorded_at, point_index", "Lấy lại từ điểm GPS gốc."],
    ],
    [5.4, 10.6],
    caption="Trường của quan sát đã khớp đường",
)
r.h3("3.4.2 Bảng ClickHouse")
r.table(
    ["Cột", "Kiểu", "Ghi chú"],
    [
        ["graph_version, traversal_key, vehicle_type, window_start", "khóa", "Cùng khóa thì giữ bản có updated_at mới nhất."],
        ["median_speed_mps", "Float64", "Trung vị tốc độ trong cửa sổ."],
        ["reference_speed_mps, reference_source", "Nullable(Float64), String", "Tốc độ chuẩn và nguồn: batch_baseline, graphhopper_max_speed hoặc none."],
        ["speed_ratio, congestion_score", "Nullable(Float64)", "Tỉ lệ (tối đa 1) và 1 trừ tỉ lệ."],
        ["sample_count, driver_count, confidence", "số", "Độ tin cậy của kết quả."],
        ["level", "String", "FREE, SLOW, CONGESTED, UNKNOWN."],
    ],
    [6.0, 4.0, 6.0],
    caption="Bảng traffic.congestion_states",
)
r.p("Engine ReplacingMergeTree(updated_at), phân vùng theo ngày, sắp xếp theo (graph_version, vehicle_type, traversal_key, window_start). Bảng baseline_speed có thêm hour_of_week và free_flow_speed_mps. Dữ liệu thô nằm ở data lake: /lake/matched/date=…/hour=… (Parquet); baseline ở /lake/baseline/run=…; checkpoint của Spark ở /lake/_checkpoints.")

r.h2("3.5 Thiết kế triển khai")
r.table(
    ["Profile", "Dịch vụ", "Mục đích"],
    [
        ["(mặc định)", "kafka, kafka-init, kafka-ui, tile38, graphhopper, location-service", "Lõi xử lý GPS."],
        ["sim", "gps-simulator", "Nguồn dữ liệu mô phỏng."],
        ["replay", "gps-replayer", "Phát lại tệp CSV vào Kafka."],
        ["analytics", "clickhouse, spark-master, spark-worker (2 bản), spark-stream, grafana", "Phân tích, lưu trữ, dashboard."],
        ["batch", "spark-baseline", "Job tính tốc độ chuẩn, chạy theo yêu cầu."],
    ],
    [2.6, 8.0, 5.4],
    caption="Các profile Docker Compose",
)
r.table(
    ["Dịch vụ", "Cổng", "Dịch vụ", "Cổng"],
    [
        ["Location Service", "8080", "Grafana", "3000"],
        ["GPS Simulator", "8090", "Spark job streaming", "4040"],
        ["Kafka (từ máy chủ)", "19092", "Spark master UI", "8082"],
        ["Kafka UI", "8081", "ClickHouse HTTP", "8123"],
        ["GraphHopper", "8989", "Tile38", "9851"],
    ],
    [4.4, 2.6, 6.0, 3.0],
    caption="Cổng truy cập các dịch vụ",
)

r.h2("3.6 Bảo đảm độ tin cậy")
r.bullets([
    "**Không mất dữ liệu:** Kafka lưu log; consumer chỉ đánh dấu offset sau khi cả lô xử lý xong; Spark có checkpoint.",
    "**Chịu dữ liệu bẩn:** kiểm tra đầu vào, loại điểm trùng và cũ, dead-letter chứa bản ghi lỗi cùng lý do, watermark cho dữ liệu đến muộn.",
    "**Chống nhân đôi kết quả:** ghi đè theo khóa cửa sổ (ReplacingMergeTree), bỏ điểm gối ở bước khớp đường.",
    "**Chịu lỗi thành phần:** GraphHopper chết thì thử lại rồi chuyển dead-letter; một Spark worker chết thì job vẫn chạy.",
])

# ============================================================== CHƯƠNG 4
r.chapter_title("CÀI ĐẶT VÀ HIỆN THỰC")
r.h2("4.1 Cấu trúc mã nguồn")
r.code("""
traffic-SM/
├── docker-compose.yml        # toàn bộ hệ thống, chia profile
├── services/
│   ├── location-service/     # Go: ingest, trace, map matching, simulator
│   │   ├── main.go, streaming.go
│   │   ├── cmd/              # gps-simulator, gps-replayer, ...
│   │   └── internal/         # gps, trace, matching, traffic, stream, sim, ...
│   ├── graphhopper/          # submodule: bản fork GraphHopper
│   └── tile38/               # image Tile38
├── spark/jobs/               # congestion_stream.py, baseline_batch.py
├── clickhouse/init.sql       # tạo bảng
├── grafana/                  # datasource + dashboard provisioning
├── tools/                    # Dockerfile simulator/replayer, sinh CSV giả
└── docs/                     # tài liệu, HLD
""")

r.h2("4.2 Kiểm tra và chuẩn hóa dữ liệu GPS")
r.code("""
status := strings.ToUpper(strings.TrimSpace(input.Status))
switch status {
case "IN TRIP", "ONLINE", "OFFLINE":
    // hợp lệ
default:
    return CanonicalEvent{}, errors.New(`status must be "IN TRIP", "ONLINE", or "OFFLINE"`)
}
vehicleType := strings.ToLower(strings.TrimSpace(input.VehicleType))
switch vehicleType {
case "car", "bike":
default:
    return CanonicalEvent{}, errors.New(`vehicle_type must be "car" or "bike"`)
}
// Kiểm tra hướng: -1 là không xác định, [0, 360) hợp lệ
if bearing != -1 && (bearing < 0 || bearing >= 360) {
    return CanonicalEvent{}, errors.New("bearing must be -1 or from 0 up to but not including 360")
}
""")
r.lead("Quy trình thực hiện:")
r.p("Hàm gps.Canonicalize nhận RequestPayload (các số dùng con trỏ để phân biệt “thiếu” với “bằng 0”). Hàm kiểm tra các trường bắt buộc, giá trị liệt kê của status và vehicle_type, mọi số phải hữu hạn, tọa độ nằm trong khoảng, hướng là -1 hoặc thuộc [0, 360), các sai số không âm; sau đó chuyển thời gian về UTC thành recorded_at.")
r.lead("Kết quả đạt được:")
r.p("Chỉ bản ghi sạch mới vào Kafka. Bản ghi sai bị từ chối ngay ở cổng với lý do cụ thể, giúp người gửi sửa nguồn dữ liệu và bảo vệ các stage phía sau khỏi dữ liệu rác.")

r.h2("4.3 Cổng ingest")
r.p("Cổng ingest (httpapi/ingest.go) giới hạn kích thước (8 MB, 5.000 bản ghi), chuẩn hóa từng bản ghi, rồi ghi các bản hợp lệ vào gps.raw với key là driver_id. Phản hồi 202 có dạng {\"accepted\": N, \"rejected\": [{\"index\": i, \"error\": \"...\"}]}. Nhờ dùng chung kiểu Publisher, bộ kiểm thử thay Kafka bằng bản giả để kiểm tra các nhánh thành công, từ chối một phần và lỗi Kafka (503).")

r.h2("4.4 Gom trace và điểm gối")
r.code("""
points = append(points, event)
b.pointsByDriver[event.DriverID] = points
if !b.shouldEmit(points) {
    return nil, nil
}
trace := b.buildTrace(event.DriverID, points)

// Giữ lại các điểm cuối làm điểm gối cho trace kế tiếp
overlapStart := len(points) - b.config.OverlapPoints
overlap := make([]gps.CanonicalEvent, b.config.OverlapPoints)
copy(overlap, points[overlapStart:])
b.pointsByDriver[event.DriverID] = overlap
b.carriedByDriver[event.DriverID] = len(overlap)
""")
r.code("""
// FreshObservations bỏ các observation của điểm overlap (đã được tính ở trace trước)
func FreshObservations(input trace.Trace, observations []MatchedObservation) []MatchedObservation {
    if input.CarriedPoints <= 0 {
        return observations
    }
    fresh := make([]MatchedObservation, 0, len(observations))
    for _, observation := range observations {
        if observation.PointIndex >= input.CarriedPoints {
            fresh = append(fresh, observation)
        }
    }
    return fresh
}
""")
r.lead("Quy trình thực hiện:")
r.p("Buffer.Add thêm điểm vào buffer của tài xế rồi hỏi shouldEmit: đóng trace khi đủ MaxPoints hoặc khi khoảng thời gian đạt MaxDuration. Sau khi đóng, buffer giữ lại OverlapPoints điểm cuối và ghi nhớ số điểm đó vào Trace.CarriedPoints. Sau khi khớp đường, FreshObservations loại các quan sát có chỉ số nhỏ hơn CarriedPoints.")
r.lead("Kết quả đạt được:")
r.p("Đây là bản sửa một lỗi tìm thấy trong quá trình chạy thử: ban đầu điểm gối được tính tốc độ hai lần, làm 708 trên 4.268 yêu cầu bị lỗi “recorded_at is older than the last observation”. Sau khi thêm CarriedPoints và FreshObservations, mỗi điểm chỉ được tính một lần; có kiểm thử đơn vị đi kèm (buffer_carried_test.go, observation_test.go).")

r.h2("4.5 Khớp đường bằng GraphHopper")
r.code("""
query := endpoint.Query()
query.Set("profile", m.profile)
query.Set("traversal_keys", "true")
query.Set("gps_accuracy", strconv.FormatFloat(m.gpsAccuracy, 'f', -1, 64))
endpoint.RawQuery = query.Encode()
...
request.Header.Set("Content-Type", "application/gpx+xml")
request.Header.Set("Accept", "application/json")
""")
r.p("Trace được mã hóa thành GPX và gửi tới /match với profile theo loại xe (car hoặc motorcycle), độ chính xác GPS 10 m. Bộ chuyển đổi adaptResponse kiểm tra số điểm trả về bằng số điểm gửi, không trùng chỉ số, điểm đã khớp phải có traversal_key và eligible_for_traffic, tốc độ tối đa phải dương; sai một điều kiện là lỗi của lần gọi và được thử lại tối đa 3 lần.")

r.h2("4.6 Tính mức tắc nghẽn trong Go")
r.code("""
func classifyLevel(speedRatio float64) CongestionLevel {
    if speedRatio >= 0.8 {
        return LevelFree
    }
    if speedRatio >= 0.5 {
        return LevelSlow
    }
    return LevelCongested
}
...
state.SpeedRatio = clampRatio(state.CurrentSpeedMPS / state.ReferenceSpeedMPS)
state.CongestionScore = 1 - state.SpeedRatio
state.Level = classifyLevel(state.SpeedRatio)
""")
r.p("Calculator lấy trung vị tốc độ của cửa sổ (medianSpeed), so với tốc độ tham chiếu của đoạn đường, giới hạn tỉ lệ trong [0, 1] rồi phân loại: từ 0,8 trở lên là FREE, từ 0,5 đến dưới 0,8 là SLOW, dưới 0,5 là CONGESTED. Nếu số mẫu hoặc số tài xế chưa đạt ngưỡng tối thiểu, hoặc chưa có tốc độ tham chiếu, kết quả là UNKNOWN thay vì đoán.")
r.figure(os.path.join(FIG, "ratio.png"), "Phân bố speed_ratio của các cửa sổ thu được và ngưỡng phân loại", 14.5)

r.h2("4.7 Spark Structured Streaming")
r.code("""
windows = (
    observations
    .where(F.col("matched") & F.col("traffic_eligible") & (F.col("status") == "IN TRIP")
           & F.col("traversal_key").isNotNull() & (F.col("speed") >= 0))
    .withWatermark("event_time", WATERMARK)
    .groupBy(F.window("event_time", WINDOW), "graph_version", "traversal_key", "vehicle_type")
    .agg(
        F.percentile_approx("speed", 0.5).alias("median_speed"),
        F.count("*").alias("sample_count"),
        F.approx_count_distinct("driver_id").alias("driver_count"),
        F.max("max_speed_mps").alias("max_speed"),
    )
)
congestion_query = (
    windows.writeStream.outputMode("update")
    .foreachBatch(process_batch)
    .option("checkpointLocation", os.path.join(LAKE, "_checkpoints", "congestion"))
    .trigger(processingTime=TRIGGER)
    .start()
)
""")
r.code("""
reference = F.coalesce(F.col("baseline_speed"), F.col("max_speed"))
ratio = F.least(F.lit(1.0), F.col("median_speed") / reference)
...
.withColumn("level",
    F.when(F.col("speed_ratio").isNull(), "UNKNOWN")
    .when(F.col("speed_ratio") >= 0.8, "FREE")
    .when(F.col("speed_ratio") >= 0.5, "SLOW")
    .otherwise("CONGESTED"))
""")
r.lead("Quy trình thực hiện:")
r.p("Job đọc gps.matched bằng nguồn Kafka, phân tích JSON theo schema cố định, rồi tách thành hai query. Query thứ nhất ghi mọi quan sát ra Parquet (chia theo ngày và giờ, trigger 30 giây). Query thứ hai lọc điểm hợp lệ, đặt watermark 30 giây, gom theo cửa sổ 10 giây và khóa đoạn đường, tính trung vị xấp xỉ, số mẫu, số tài xế. Trong foreachBatch, mỗi lô được nối trái với baseline mới nhất (nếu có), tính tốc độ tham chiếu bằng coalesce(baseline, max_speed), rồi ghi vào ClickHouse (HTTP, theo từng partition của executor) và Kafka traffic.congestion.")
r.lead("Kết quả đạt được:")
r.p("Job chạy ổn định hơn hai giờ liên tục trên cụm Spark 2 worker, độ trễ khoảng 10 giây. Do chế độ update có thể phát lại cùng một cửa sổ, việc ghi ClickHouse dựa vào ReplacingMergeTree để giữ bản mới nhất.")

r.h2("4.8 Spark batch tính baseline")
r.code("""
baseline = (
    observations
    .where(F.col("matched") & F.col("traffic_eligible") & (F.col("status") == "IN TRIP")
           & F.col("traversal_key").isNotNull() & (F.col("speed") >= 0))
    .withColumn("hour_of_week", ((F.dayofweek(local) - 2 + 7) % 7) * 24 + F.hour(local))
    .groupBy("graph_version", "traversal_key", "vehicle_type", "hour_of_week")
    .agg(F.percentile_approx("speed", PERCENTILE).alias("free_flow_speed_mps"),
         F.count("*").alias("sample_count"),
         F.approx_count_distinct("driver_id").alias("driver_count"))
    .where(F.col("sample_count") >= MIN_SAMPLES)
)
# Ghi vào thư mục tạm rồi đổi tên để job streaming không đọc bản dở dang
baseline.write.mode("overwrite").parquet(temporary)
os.rename(temporary, os.path.join(base, "run=%d" % stamp))
""")
r.p("Giờ trong tuần được tính theo giờ địa phương (UTC+7), thứ Hai 00:00 là 0 và Chủ nhật 23:00 là 167. Phân vị 85 được chọn vì phản ánh tốc độ mà phần lớn lái xe thoải mái chạy khi đường thông thoáng: không bị trung bình kéo xuống bởi lúc tắc, không bị giá trị lớn nhất kéo lên bởi xe chạy ẩu hay nhiễu.")

r.h2("4.9 Mô hình tài xế giả")
r.code("""
// slowdown trả về hệ số tốc độ (0..1] tại điểm p do các vùng chậm gây ra.
func slowdown(p LatLng, zones []Zone) float64 {
    factor := 1.0
    for _, zone := range zones {
        distance := haversine(p, LatLng{Lat: zone.Lat, Lng: zone.Lng})
        if distance >= zone.RadiusM {
            continue
        }
        blend := distance / zone.RadiusM
        factor = math.Min(factor, zone.SpeedFactor+(1-zone.SpeedFactor)*blend*blend)
    }
    return factor
}
""")
r.p("Mỗi tick, agent tính tốc độ mục tiêu bằng tốc độ mong muốn nhân hệ số slowdown; khi hệ số dưới 0,6 thì tốc độ dao động theo sóng sin để mô phỏng dừng – đi trong kẹt xe; khi sắp vào cua gắt tốc độ bị giới hạn 3,5 m/s; tốc độ thật thay đổi theo giới hạn gia tốc và phanh nên không bị nhảy bậc. Bản ghi GPS thêm nhiễu: sai số ngang 3 đến 9 m, nhiễu tốc độ 0,2 m/s, nhiễu hướng 3 độ. Tuyến đi là tuyến thật từ GraphHopper nên điểm sinh ra nằm trên đường thật và bước khớp đường có đáp án đối chiếu.")

r.h2("4.10 Cấu hình Docker Compose")
r.code("""
spark-stream:
  image: apache/spark:3.5.3-python3
  profiles: [analytics]
  command:
    - /opt/spark/bin/spark-submit
    - --master=spark://spark-master:7077
    - --packages=org.apache.spark:spark-sql-kafka-0-10_2.12:3.5.3
    - --conf=spark.driver.memory=768m
    - --conf=spark.executor.memory=1g
    - --total-executor-cores=2
    - /opt/jobs/congestion_stream.py
  depends_on:
    kafka-init: { condition: service_completed_successfully }
    clickhouse: { condition: service_healthy }
""")
r.p("Các dịch vụ dùng healthcheck và depends_on để khởi động đúng thứ tự: Kafka sẵn sàng, tạo topic xong, rồi mới tới Location Service và Spark. Container Go và GraphHopper chạy với cap_drop ALL và no-new-privileges; Location Service để hệ thống tệp chỉ đọc.")

r.h2("4.11 Dashboard Grafana")
r.code("""
SELECT toStartOfInterval(window_start, INTERVAL 10 SECOND) AS time, level,
       uniqExact(graph_version, traversal_key, vehicle_type) AS segments
FROM traffic.congestion_states FINAL
WHERE $__timeFilter(window_start)
GROUP BY time, level ORDER BY time
""")
r.p("Truy vấn trên là nguồn của đồ thị “Số đoạn đường theo mức tắc nghẽn”. Từ khóa FINAL buộc ClickHouse hợp nhất các bản ghi trùng khóa để chỉ lấy bản mới nhất. Dashboard được tải tự động từ grafana/dashboards/traffic.json, làm mới 10 giây một lần.")

# ============================================================== CHƯƠNG 5
r.chapter_title("THỰC NGHIỆM VÀ ĐÁNH GIÁ")
r.h2("5.1 Môi trường thực nghiệm")
r.table(
    ["Hạng mục", "Cấu hình"],
    [
        ["Máy chạy", "Windows 11, 12 CPU, 16 GB RAM, Docker Desktop"],
        ["Kafka", "Apache Kafka 4.3.1, 1 broker KRaft, 8 partition mỗi topic"],
        ["Location Service", "1 bản sao, 4 worker khớp đường"],
        ["GraphHopper", "Dữ liệu OSM Việt Nam, heap tối đa 5 GB, profile car và motorcycle"],
        ["Spark", "3.5.3, 1 master, 2 worker (2 core, 2 GB mỗi worker)"],
        ["ClickHouse", "24.8, 1 node"],
        ["Dữ liệu", "Simulator, khu vực 106.665,10.750 đến 106.725,10.805 (TP. Hồ Chí Minh), 70% xe máy"],
    ],
    [4.0, 12.0],
    caption="Môi trường thực nghiệm",
)

r.h2("5.2 Kịch bản thử nghiệm")
r.numbered([
    "**Bình thường:** 50 tài xế chạy nhiều giờ để thu dữ liệu và chạy job baseline.",
    "**Giờ cao điểm và sự cố:** bật rush_hour hoặc tạo sự cố bán kính 600 m, hệ số tốc độ 0,08 tại tâm; quan sát số đoạn CONGESTED trên Grafana.",
    "**Dữ liệu bẩn:** đặt tỉ lệ mất, trùng và đến muộn; kiểm tra pipeline vẫn chạy và bản ghi sai đi vào dead-letter.",
    "**Đo tải:** tăng số tài xế lên 300, 1.000 và 3.000; ghi thông lượng vào, lag của gps.traces và độ trễ tới ClickHouse.",
    "**Chịu lỗi:** dừng một spark-worker khi job streaming đang chạy.",
])

r.h2("5.3 Dữ liệu thu được")
r.p("Sau các đợt chạy, ClickHouse chứa khoảng 268 nghìn trạng thái tắc nghẽn (sau khi hợp nhất bản trùng) cho 11.278 đoạn đường khác nhau, được tính từ khoảng 734 nghìn mẫu GPS đã khớp đường; simulator đã sinh hơn 1,5 triệu sự kiện, không có lỗi gửi (send_failures = 0).")
r.table(
    ["Mức", "Số cửa sổ", "Tỉ lệ"],
    [
        ["FREE", "44.524", "16,6%"],
        ["SLOW", "73.880", "27,5%"],
        ["CONGESTED", "13.406", "5,0%"],
        ["UNKNOWN", "136.490", "50,9%"],
        ["Tổng", "268.300", "100%"],
    ],
    [5.0, 5.0, 5.0],
    caption="Phân bố mức tắc nghẽn của các cửa sổ thu được",
)
r.p("Khoảng một nửa số cửa sổ có mức UNKNOWN vì không có tốc độ tham chiếu: đoạn đường chưa có baseline và dữ liệu đường (OSM) của nhiều đoạn không ghi tốc độ tối đa; hệ thống chọn “không biết” thay vì đoán. Phần còn lại phân bố hợp lý: đa số FREE hoặc SLOW, một phần nhỏ CONGESTED tập trung ở các vùng sự cố và điểm nóng giờ cao điểm.")
r.figure(os.path.join(FIG, "levels.png"), "Tỉ lệ các đoạn đường theo mức tắc nghẽn trong toàn bộ phiên thực nghiệm (mỗi 30 giây, không tính UNKNOWN)", 15.0)
r.p("Trên đồ thị, mức SLOW chiếm đa số, CONGESTED chiếm từ vài phần trăm đến khoảng 20% và xuất hiện liên tục trong suốt phiên (simulator đang bật chế độ giờ cao điểm); tỉ lệ FREE thay đổi theo từng pha thực nghiệm (số tài xế, thời điểm có baseline).")
r.figure(os.path.join(FIG, "throughput.png"), "Số mẫu GPS hợp lệ trong mỗi cửa sổ 10 giây (thang log)", 15.0)
r.p("Đồ thị thông lượng có dạng các bậc ứng với số tài xế: khoảng 270 mẫu mỗi cửa sổ ở 50 tài xế, khoảng 1.500 mẫu ở 300 tài xế và đỉnh khoảng 16.000 mẫu khi tăng lên 3.000 tài xế. Số mẫu thấp hơn số sự kiện gửi vào vì chỉ các điểm hợp lệ (đã khớp đường, thuộc loại đường từ tertiary trở lên, đang trong chuyến) mới được đưa vào tính tắc nghẽn.")

r.h2("5.4 Hiệu quả của baseline")
r.p("Sau khi chạy job batch, ClickHouse có 6.283 dòng baseline cho 4.428 đoạn đường (tốc độ thông thoáng trung bình khoảng 41,8 km/h). Job streaming tự nhận bản baseline mới mà không cần khởi động lại: tính theo cột reference_source, 37.262 cửa sổ dùng batch_baseline, 94.548 cửa sổ dùng graphhopper_max_speed, 136.490 cửa sổ không có tham chiếu.")
r.table(
    ["Nguồn tốc độ chuẩn (reference_source)", "Số cửa sổ", "Ý nghĩa"],
    [
        ["batch_baseline", "37.262", "Phân vị 85 theo đoạn × giờ trong tuần do Spark batch tính."],
        ["graphhopper_max_speed", "94.548", "Tốc độ tối đa của đường theo GraphHopper (khi chưa có baseline)."],
        ["none", "136.490", "Không có tham chiếu, kết quả UNKNOWN."],
    ],
    [5.8, 2.6, 7.6],
    caption="Nguồn tốc độ chuẩn đã dùng",
)
r.p("Ý nghĩa: vòng Lambda hoạt động thật. Khi đã có baseline, so sánh dựa trên tốc độ thực tế của đoạn đường vào đúng giờ trong tuần, sát thực tế hơn nhiều so với tốc độ biển báo.")

r.h2("5.5 Đo tải")
r.table(
    ["Tài xế", "Sự kiện vào mỗi giây", "Lag gps.traces", "Độ trễ tới ClickHouse"],
    [
        ["300", "299", "0", "khoảng 10 giây"],
        ["1.000", "999", "vài trăm", "khoảng 11 giây"],
        ["3.000", "3.097", "56.881 và tăng", "57 giây"],
    ],
    [2.6, 4.4, 4.0, 5.0],
    caption="Kết quả đo tải trên một bản sao Location Service",
)
r.figure(os.path.join(FIG, "load.png"), "Thông lượng vào và độ trễ end-to-end theo số tài xế", 15.0)
r.p("Tới khoảng 1.000 tài xế hệ thống bám sát thời gian thực (độ trễ 10 đến 11 giây). Ở 3.000 tài xế, tốc độ vào vượt khả năng của bước khớp đường: backlog tăng dần trong Kafka, độ trễ tăng lên 57 giây, nhưng không mất dữ liệu. Khi hạ về 300 tài xế, backlog được xả hết sau khoảng 110 giây. Điểm nghẽn là bước map matching (Location Service gọi GraphHopper), không phải Kafka hay Spark.")

r.h2("5.6 Chịu lỗi")
r.table(
    ["Thử nghiệm", "Kết quả"],
    [
        ["Dừng một spark-worker khi job streaming đang chạy", "Job vẫn chạy; ClickHouse tiếp tục nhận dữ liệu, độ trễ khoảng 9 giây."],
        ["Hạ tải sau khi quá tải (3.000 xuống 300 tài xế)", "Backlog trong Kafka được xả hết sau khoảng 110 giây, không mất dữ liệu."],
        ["Điểm GPS trùng thời gian hoặc cũ hơn", "Bị từ chối ở trace builder và đi vào gps.dead-letter, không làm hỏng điểm khác."],
        ["Điểm gối của trace trước", "Không bị tính hai lần nhờ FreshObservations."],
    ],
    [6.4, 9.6],
    caption="Kết quả thử nghiệm chịu lỗi",
)

r.h2("5.7 Kiểm thử đơn vị")
r.p("Dịch vụ Go có bộ kiểm thử đơn vị cho các package gps (kiểm tra dữ liệu), httpapi (cổng ingest), trace (buffer và điểm gối), matching và matching/graphhopper (chuyển đổi phản hồi), traffic (tính tắc nghẽn, cửa sổ, trạng thái tài xế), pipeline, stream (các stage Kafka), sim (mô hình tài xế) và mapview. Lệnh go test ./... chạy trong container golang cho kết quả đạt ở tất cả các package có kiểm thử.")

r.h2("5.8 Đánh giá và hạn chế")
r.table(
    ["Tiêu chí", "Đánh giá"],
    [
        ["Độ trễ", "Khoảng 10 giây từ lúc gửi đến lúc có trong ClickHouse ở 300 và 1.000 tài xế."],
        ["Thông lượng", "Một bản sao Location Service xử lý được khoảng 1.000 đến 3.000 sự kiện mỗi giây; điểm nghẽn là khớp đường."],
        ["Độ tin cậy", "At-least-once, ghi idempotent; có dead-letter; chịu mất một Spark worker."],
        ["Mở rộng", "Có đường mở rộng rõ ràng (consumer group, thêm GraphHopper, thêm worker Spark) nhưng chưa đo trên nhiều node."],
        ["Chất lượng nhận diện", "Tắc nghẽn mô phỏng được phát hiện trên Grafana; chưa có nhãn thật để tính độ chính xác."],
    ],
    [3.6, 12.4],
    caption="Tổng hợp đánh giá",
)
r.p("**Hạn chế:** (1) dữ liệu là mô phỏng nên chưa kiểm chứng với giao thông thật; (2) chạy một máy, một broker Kafka, một node ClickHouse; (3) baseline mới học từ vài giờ dữ liệu nên chỉ phủ một số giờ trong tuần; (4) khoảng một nửa cửa sổ UNKNOWN do thiếu tốc độ tham chiếu; (5) bản đồ /map chưa tô màu từ dữ liệu Spark; (6) tệp Parquet nhỏ, chưa có bước gộp.")

# ============================================================== CHƯƠNG 6
r.chapter_title("KẾT LUẬN VÀ HƯỚNG PHÁT TRIỂN")
r.h2("6.1 Kết quả đạt được")
r.bullets([
    "Thay nguồn dữ liệu từ tệp CSV bằng **server mô phỏng tài xế** chạy liên tục trên đường thật, điều khiển được qua API, có sự cố và lỗi dữ liệu.",
    "Xây dựng **pipeline Kafka nhiều giai đoạn** (gps.raw, gps.traces, gps.matched, dead-letter) bằng Go, có khớp đường bằng GraphHopper, xử lý song song giữ thứ tự theo tài xế và bảo đảm at-least-once.",
    "Triển khai **kiến trúc Lambda**: Spark Structured Streaming tính tắc nghẽn theo cửa sổ 10 giây với watermark; Spark batch học tốc độ chuẩn theo giờ trong tuần và đưa ngược lại cho đường nhanh.",
    "Lưu trữ lịch sử bằng **ClickHouse** và **data lake Parquet**, hiển thị bằng **Grafana**; toàn bộ chạy bằng **Docker Compose** với các profile.",
    "Có **số đo thực nghiệm**: độ trễ khoảng 10 giây ở 300 đến 1.000 tài xế, xác định điểm nghẽn ở khớp đường, thử chịu lỗi.",
])
r.h2("6.2 Hướng phát triển")
r.bullets([
    "**Mở rộng khớp đường:** nhiều bản sao Location Service chung consumer group, nhiều bản GraphHopper sau bộ cân bằng tải; đo lại ở 10.000 tài xế.",
    "**Tô màu đường trên bản đồ** từ dữ liệu Spark (đọc traffic.congestion hoặc ClickHouse thay cho trạng thái trong RAM).",
    "**Baseline đầy đủ hơn:** chạy nhiều ngày để phủ đủ 168 giờ trong tuần; bổ sung tốc độ ước lượng cho đường thiếu tốc độ tối đa.",
    "**Hạ tầng sản xuất:** Kafka 3 broker, ClickHouse có replica, lưu data lake lên object storage, gộp tệp Parquet nhỏ.",
    "**Dự báo tắc nghẽn** ngắn hạn bằng mô hình học máy trên chuỗi thời gian lịch sử.",
    "**Thay thế hoặc bổ sung Flink** cho job streaming nếu cần độ trễ dưới vài giây.",
    "**Bảo mật và riêng tư:** xác thực thiết bị, giới hạn tốc độ gọi, TLS, ẩn danh hóa mã tài xế.",
])

# ============================================================== PHỤ LỤC
r.h1("PHỤ LỤC")
r.h2("Phụ lục A. Hướng dẫn cài đặt và chạy")
r.code("""
git submodule update --init                      # kéo mã GraphHopper
# đặt data/osm/source/vietnam-latest.osm.pbf (dữ liệu OSM Việt Nam)
docker compose up -d --build                     # kafka, tile38, graphhopper, location-service
docker compose --profile sim up -d gps-simulator # nguồn dữ liệu mô phỏng (50 tài xế)
docker compose --profile analytics up -d         # clickhouse, spark, grafana
# sau vài phút có dữ liệu, tính baseline:
docker compose --profile analytics --profile batch run --rm spark-baseline
""")
r.p("Giao diện: Grafana http://localhost:3000, Spark job http://localhost:4040, Kafka UI http://localhost:8081, simulator http://localhost:8090/status.")
r.h2("Phụ lục B. API điều khiển simulator")
r.table(
    ["Phương thức", "Đường dẫn", "Tác dụng"],
    [
        ["GET", "/health, /status", "Tình trạng và bộ đếm (generated, sent, send_failures, backpressure, routes_ok...)."],
        ["POST", "/drivers {\"count\": N}", "Đổi số tài xế khi đang chạy."],
        ["GET, POST", "/scenario", "Xem hoặc đặt rush_hour, bike_ratio, drop_rate, duplicate_rate, late_rate, late_max_secs."],
        ["GET, POST", "/incidents", "Xem hoặc tạo sự cố (lat, lng, radius_m, duration_s, speed_factor)."],
        ["DELETE", "/incidents/{id}", "Gỡ sự cố."],
    ],
    [2.8, 5.2, 8.0],
)
r.h2("Phụ lục C. Biến môi trường chính của Location Service")
r.table(
    ["Biến", "Mặc định", "Ý nghĩa"],
    [
        ["KAFKA_BROKERS", "kafka:29092", "Địa chỉ Kafka."],
        ["TRACE_POINTS", "5", "Số điểm tối đa của một trace."],
        ["TRACE_OVERLAP_POINTS", "2", "Số điểm gối giữa hai trace."],
        ["TRACE_MAX_DURATION", "30s", "Thời gian tối đa của một trace."],
        ["TRAFFIC_WINDOW", "10s", "Độ dài cửa sổ tính tắc nghẽn trong Go."],
        ["GRAPHHOPPER_WORKERS", "4", "Số worker khớp đường song song."],
        ["MATCH_MAX_ATTEMPTS", "3", "Số lần thử tối đa cho một trace."],
        ["GRAPHHOPPER_GPS_ACCURACY", "10", "Độ chính xác GPS (m) truyền cho GraphHopper."],
        ["GRAPH_VERSION", "vietnam-20260730-motorcycle-v1", "Phiên bản đồ thị đường."],
    ],
    [6.4, 4.6, 5.0],
)
r.h2("Phụ lục D. Truy vấn ClickHouse mẫu")
r.code("""
-- Số đoạn theo mức trong 1 phút gần nhất
SELECT level, count() FROM traffic.congestion_states FINAL
WHERE window_start > now() - INTERVAL 1 MINUTE GROUP BY level;

-- 15 đoạn tắc nhất trong 2 phút qua
SELECT traversal_key, vehicle_type, round(avg(congestion_score), 2) AS score,
       round(avg(median_speed_mps) * 3.6, 1) AS kmh, sum(sample_count) AS samples
FROM traffic.congestion_states FINAL
WHERE window_start > now() - INTERVAL 2 MINUTE AND level != 'UNKNOWN'
GROUP BY traversal_key, vehicle_type HAVING samples >= 3
ORDER BY score DESC LIMIT 15;
""")

# ============================================================== TÀI LIỆU THAM KHẢO
r.h1("TÀI LIỆU THAM KHẢO")
refs = [
    "Apache Software Foundation. Apache Kafka Documentation. https://kafka.apache.org/documentation/",
    "Apache Software Foundation. Structured Streaming Programming Guide, Apache Spark 3.5. https://spark.apache.org/docs/3.5.3/structured-streaming-programming-guide.html",
    "GraphHopper. GraphHopper Routing Engine và Map Matching. https://github.com/graphhopper/graphhopper",
    "Newson, P., Krumm, J. (2009). Hidden Markov Map Matching Through Noise and Sparseness. Proceedings of the 17th ACM SIGSPATIAL International Conference on Advances in Geographic Information Systems.",
    "Marz, N., Warren, J. (2015). Big Data: Principles and Best Practices of Scalable Real-Time Data Systems. Manning.",
    "Kleppmann, M. (2017). Designing Data-Intensive Applications. O'Reilly Media.",
    "ClickHouse. ClickHouse Documentation: MergeTree và ReplacingMergeTree. https://clickhouse.com/docs",
    "Apache Parquet. Apache Parquet Documentation. https://parquet.apache.org/docs/",
    "Tile38. Tile38 Documentation. https://tile38.com/",
    "Grafana Labs. Grafana Documentation. https://grafana.com/docs/",
    "OpenStreetMap contributors. OpenStreetMap. https://www.openstreetmap.org/",
    "Docker Inc. Docker Compose Documentation. https://docs.docker.com/compose/",
    "twmb. franz-go: Kafka client for Go. https://github.com/twmb/franz-go",
]
r.table(["STT", "Tài liệu"], [[str(i), t] for i, t in enumerate(refs, 1)], [1.4, 14.6])

r.save(OUT)
print("saved", OUT, "figures", len(r.figures), "tables", len(r.tables))
