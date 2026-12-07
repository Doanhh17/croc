# croc multi-relay: truyền file qua nhiều relay, chia tải thích nghi

Bài tập lớn môn **Lập trình mạng**: phát triển thêm cho [croc](https://github.com/schollz/croc), công cụ truyền file bằng dòng lệnh, mã nguồn mở (giấy phép MIT). Bản gốc dùng làm nền là **croc v10.4.4**. README gốc của croc được giữ ở [README.croc.md](README.croc.md).

Bản này cho phép **một lần gửi file đi qua nhiều relay cùng lúc**:

- Số relay không giới hạn (`--relays A,B,C,...`). Demo dùng 2 relay.
- **Chia tải thích nghi**: relay nhanh tự gánh nhiều dữ liệu hơn, kích thước chunk tự co giãn theo tốc độ đo được của từng đường.
- **Chịu lỗi**: một relay chết giữa chừng thì phần chưa tới được gửi lại qua relay khác, file vẫn đầy đủ.
- Không truyền `--relays` thì chạy y như croc gốc.

---

## Mục lục

1. [Kiến thức nền: croc và relay](#1-kiến-thức-nền-croc-và-relay)
2. [Đề tài đã thêm gì](#2-đề-tài-đã-thêm-gì)
3. [Cài đặt](#3-cài-đặt)
4. [Tạo relay](#4-tạo-relay)
5. [Gửi và nhận file](#5-gửi-và-nhận-file)
6. [Demo 2 relay bằng Docker](#6-demo-2-relay-bằng-docker)
7. [Chạy test](#7-chạy-test)
8. [Kết quả đo](#8-kết-quả-đo)
9. [Đọc code](#9-đọc-code)
10. [Xử lý lỗi thường gặp](#10-xử-lý-lỗi-thường-gặp)
11. [Giới hạn](#11-giới-hạn)

---

## 1. Kiến thức nền: croc và relay

Hai máy ở hai mạng khác nhau (sau router nhà, mạng công ty) thường không gọi thẳng vào nhau được. croc giải quyết bằng một **relay**: một server có địa chỉ công khai mà cả hai máy cùng chủ động gọi tới. Relay chỉ chuyển byte qua lại, không đọc được nội dung, vì dữ liệu đã được mã hóa đầu cuối.

```
 Người gửi ──► RELAY ◄── Người nhận
(croc send)  (croc relay)  (croc)
```

- Hai bên nhập cùng một **mã (code phrase)**. Từ mã đó, thuật toán **PAKE** tạo ra một khóa phiên chung mà không gửi khóa qua mạng.
- Relay mặc định mở 5 cổng TCP: **9009 là kênh điều khiển** (bắt tay PAKE, tên file), còn **9010–9013 là 4 kênh dữ liệu** chạy song song.
- File được cắt thành các **chunk**. Mỗi chunk mang theo vị trí (offset) của nó trong file và được mã hóa AES-GCM với IV ngẫu nhiên. Bên nhận ghi mỗi chunk vào đúng vị trí, nên chunk đến lệch thứ tự vẫn ghép đúng.

**Hạn chế của croc gốc mà đề tài giải quyết:**

- Mỗi lần truyền chỉ dùng **một relay**. Relay đó chậm hay chết thì cả lần truyền chậm hoặc hỏng.
- 4 kênh dữ liệu chia chunk **xoay vòng cứng** (chunk thứ k đi kênh k mod 4), cỡ cố định 32 KB, không quan tâm kênh nào nhanh hay chậm.

## 2. Đề tài đã thêm gì

```
                        ┌──► Relay A (4 kênh) ──┐
 Người gửi              │                        │          Người nhận
 ┌──────────────┐       │                        │       ┌───────────────────┐
 │ Hàng đợi     ├───────┼──► Relay B (4 kênh) ──┼──────►│ Ghi theo vị trí,  │
 │ chunk chung  │       │                        │       │ bỏ chunk trùng,   │
 │ + đo tốc độ  │◄──────┴──── ACK từng chunk ◄───┴───────┤ gửi ACK           │
 └──────────────┘                                        └───────────────────┘
```

| Cơ chế | Cách làm |
|---|---|
| Nhiều relay | `--relay` là relay chính (kênh điều khiển đi qua đây). `--relays` là danh sách relay phụ, mỗi relay thêm 4 kênh dữ liệu. |
| Hàng đợi chung (work-stealing) | Mọi kênh của mọi relay lấy chunk từ một hàng đợi. Kênh nào gửi xong thì lấy tiếp, nên kênh nhanh tự gánh nhiều hơn. |
| Xác nhận (ACK) | Người nhận ghi xong chunk thì gửi ACK đã mã hóa ngược lại trên chính kênh đó. Người gửi đo tốc độ thật từ ACK. |
| Giới hạn chunk đang gửi | Mỗi kênh chỉ được giữ tối đa 2 chunk chưa có ACK, nên kênh chậm không ôm được nhiều dữ liệu. |
| Chunk thích nghi | Cỡ chunk = tốc độ đo được × 0,5 giây, trong khoảng 32 KB – 4 MB. Gần cuối file chunk tự thu nhỏ. |
| Chịu lỗi | Kênh chết thì mọi chunk chưa có ACK của nó quay lại hàng đợi và được gửi qua kênh khác. Người nhận bỏ qua phần trùng. |
| Tương thích | ACK chỉ bật khi cả hai bên đều là bản này. Gặp croc gốc thì tự quay về cách gửi cũ. |

Chi tiết thuật toán nằm trong [src/multirelay/README.md](src/multirelay/README.md).

## 3. Cài đặt

### 3.1. Yêu cầu

| Phần mềm | Phiên bản | Dùng để |
|---|---|---|
| [Go](https://go.dev/dl/) | 1.25 trở lên | build croc |
| [Git](https://git-scm.com/downloads) | bất kỳ | tải mã nguồn |
| [Docker Desktop](https://www.docker.com/products/docker-desktop/) | bất kỳ | chạy demo 2 relay (không bắt buộc) |

Docker Desktop trên Windows cần **bật ảo hóa trong BIOS** ("Intel Virtualization Technology" hoặc "SVM Mode").

Cài nhanh trên Windows (PowerShell):

```powershell
winget install Git.Git
winget install GoLang.Go
winget install Docker.DockerDesktop
```

Đóng và mở lại terminal, rồi kiểm tra:

```powershell
git --version
go version      # phải là go1.25 trở lên
docker version  # chỉ khi dùng demo Docker
```

### 3.2. Tải mã nguồn

```powershell
git clone https://github.com/Doanhh17/croc.git
cd croc
git switch multi-relay
```

### 3.3. Build

Windows:

```powershell
go build -o croc.exe .
.\croc.exe --version
```

Linux / macOS:

```bash
go build -o croc .
./croc --version
```

Lần build đầu Go tải thư viện về nên mất một lúc. Kiểm tra cờ mới đã có:

```powershell
.\croc.exe --help
```

Trong danh sách phải có dòng `--relays value   extra relays used in parallel ...`.

Các ví dụ bên dưới viết lệnh theo kiểu Windows (`.\croc.exe`). Trên Linux/macOS thay bằng `./croc`.

## 4. Tạo relay

Relay là chính chương trình croc chạy ở chế độ `relay`. **Relay không cần sửa gì**: bản này dùng được cả relay croc gốc.

### 4.1. Một relay trên máy mình

```powershell
.\croc.exe relay
```

Relay mở cổng 9009 (điều khiển) và 9010–9013 (dữ liệu), mật khẩu relay mặc định là `pass123`. Màn hình in dòng `starting croc relay version ...`. Cứ để cửa sổ này chạy.

Các tùy chọn hay dùng:

| Lệnh | Ý nghĩa |
|---|---|
| `.\croc.exe relay --port 9109` | dùng 5 cổng liền nhau bắt đầu từ 9109 (9109 điều khiển, 9110–9113 dữ liệu) |
| `.\croc.exe relay --ports 9009,9010,9011,9012,9013` | liệt kê cổng cụ thể; cổng đầu là điều khiển |
| `.\croc.exe --pass matkhau relay` | đặt mật khẩu relay; người gửi và nhận cũng phải dùng `--pass matkhau` |

### 4.2. Hai relay trên cùng một máy (để thử nhanh)

Mở **hai** cửa sổ terminal:

```powershell
# cửa sổ 1: relay A
.\croc.exe relay

# cửa sổ 2: relay B, dùng cổng khác
.\croc.exe relay --port 9109
```

Hai relay chạy trên cùng một máy nên **dùng chung một đường mạng**. Cách này chỉ để kiểm tra chức năng, không làm truyền nhanh hơn (xem [mục 8](#8-kết-quả-đo)). Muốn thấy tốc độ tăng thì dùng demo Docker ở [mục 6](#6-demo-2-relay-bằng-docker) hoặc hai máy/VPS khác nhau.

### 4.3. Relay trên máy khác hoặc VPS

Trên máy làm relay (ví dụ VPS Ubuntu có IP công khai `203.0.113.10`):

```bash
go build -o croc .
./croc relay
```

Mở cổng tường lửa 9009–9013:

```bash
sudo ufw allow 9009:9013/tcp
```

Trên Windows làm relay (PowerShell chạy quyền Administrator):

```powershell
New-NetFirewallRule -DisplayName "croc relay" -Direction Inbound -Protocol TCP -LocalPort 9009-9013 -Action Allow
```

Hai relay trên hai máy khác nhau thì **cả hai đều dùng cổng mặc định 9009**.

### 4.4. Quy tắc cổng của relay phụ

Relay chính báo cho client biết cổng dữ liệu của nó. Relay phụ thì client **tự suy ra**: nó lấy cổng điều khiển bạn ghi trong `--relays` rồi dịch các cổng dữ liệu tương ứng.

| Bạn ghi trong `--relays` | Client nối tới |
|---|---|
| `203.0.113.20` (không ghi cổng) | 203.0.113.20:9010–9013 |
| `127.0.0.1:9109` | 127.0.0.1:9110–9113 |

Vì vậy relay phụ phải được khởi động **theo cùng kiểu** với relay chính: 1 cổng điều khiển và 4 cổng dữ liệu liền sau nó, cùng mật khẩu relay.

## 5. Gửi và nhận file

### 5.1. Như croc gốc (1 relay)

Người gửi:

```powershell
.\croc.exe --relay 127.0.0.1:9009 send --no-local tailieu.pdf
```

Màn hình in mã, ví dụ `Code is: 1234-alpha-beta-gamma`, kèm câu lệnh cho người nhận.

Người nhận (máy khác hoặc cửa sổ khác), trên Windows:

```powershell
.\croc.exe --relay 127.0.0.1:9009 1234-alpha-beta-gamma
```

Trên Linux/macOS, croc yêu cầu đưa mã qua biến môi trường:

```bash
CROC_SECRET=1234-alpha-beta-gamma ./croc --relay 127.0.0.1:9009
```

- `--no-local` bỏ qua việc tìm máy trong LAN, buộc đi qua relay. Thiếu cờ này mà hai máy cùng LAN thì croc nối thẳng và không dùng relay.
- Muốn tự đặt mã (ít nhất 6 ký tự): trên Windows dùng `send --code 1234-mamoi`; trên Linux/macOS croc không cho đưa mã qua cờ, dùng `CROC_SECRET=1234-mamoi ./croc send ...`.
- Nhận vào thư mục khác: thêm `--out D:\nhan`.

### 5.2. Qua nhiều relay

Người gửi thêm `--relays` với danh sách relay phụ, phân cách bằng dấu phẩy:

```powershell
.\croc.exe --relay 127.0.0.1:9009 --relays 127.0.0.1:9109 send --no-local video.mp4
```

Người nhận dùng **đúng cùng** `--relay` và `--relays` (người gửi đã in sẵn lệnh này):

```powershell
.\croc.exe --relay 127.0.0.1:9009 --relays 127.0.0.1:9109 1234-alpha-beta-gamma
```

Ví dụ với 3 relay trên 3 VPS:

```powershell
.\croc.exe --relay 203.0.113.10 --relays 203.0.113.20,198.51.100.7 send --no-local video.mp4
```

Gửi xong, người gửi thấy bảng thống kê từng relay:

```
relay                    lanes         sent   share    avg speed
127.0.0.1:9009               4      10.0 MB   50.0%      1.2 MB/s
127.0.0.1:9109               4      10.0 MB   50.0%      1.2 MB/s
```

- `lanes`: số kênh dữ liệu tới relay đó.
- `sent`: dung lượng relay đó đã chở.
- `share`: phần trăm file đi qua relay đó.
- `avg speed`: tốc độ thực tế relay đó đạt được.

Không muốn gõ lại mỗi lần thì đặt biến môi trường:

```powershell
$env:CROC_RELAY="127.0.0.1:9009"
$env:CROC_RELAYS="127.0.0.1:9109"
```

### 5.3. Thử relay chết giữa chừng

Khi đang gửi một file lớn qua 2 relay, tắt cửa sổ relay B (Ctrl+C). Người gửi in cảnh báo `connection to ... failed, resending N chunk(s) elsewhere`. Phần còn lại đi qua relay A và file nhận được vẫn đầy đủ.

## 6. Demo 2 relay bằng Docker

Đây là cách thuận tiện nhất để trình bày, vì Docker cho mỗi relay một "server" riêng trên một mạng riêng, và giới hạn được băng thông từng đường mạng.

### 6.1. Cách nhanh nhất (Windows)

1. Mở Docker Desktop và chờ nó chạy xong.
2. Bấm đúp `demo\chay-demo.bat`.

Script tự build image, chạy 4 kịch bản đo, rồi lưu toàn bộ kết quả vào `demo\ket-qua-may-ban.txt`. Lần đầu mất vài phút để tải image Go. Những lần sau chỉ khoảng 1 phút.

### 6.2. Chạy bằng lệnh

Ở thư mục gốc của dự án:

```powershell
docker compose -f demo/docker-compose.yml build
docker compose -f demo/docker-compose.yml run --rm bench
docker compose -f demo/docker-compose.yml down
```

### 6.3. Hệ thống demo gồm gì

```
                    mạng client
   bench ───────────────┬──────────────┬──────────────┬───────────────┐
 (croc gửi + nhận)      │              │              │               │
                     link-a         link-b      link-b-slow     link-shared
                    10 Mbit        10 Mbit        2 Mbit       10 Mbit (CHUNG)
                        │              │              │           │       │
           mạng net-a   │   mạng net-b │              │           │       │
                     relay-a ◄─────────┼──────────────┼───────────┘       │
                                    relay-b ◄─────────┴───────────────────┘
```

| Container | Vai trò |
|---|---|
| `relay-a`, `relay-b` | hai `croc relay`, mỗi cái nằm trong một mạng Docker riêng, đóng vai hai server |
| `link-a`, `link-b` | "đường Internet" riêng tới từng relay, giới hạn 10 Mbit/s (chương trình [tools/slowproxy](tools/slowproxy)) |
| `link-b-slow` | đường tới relay B nhưng chỉ 2 Mbit/s |
| `link-shared` | **một** đường 10 Mbit/s dùng chung cho cả hai relay, tức "cùng mạng" |
| `bench` | chương trình [tools/relaybench](tools/relaybench): tạo file ngẫu nhiên, chạy croc gửi và nhận, đo thời gian, so SHA-256 |

### 6.4. Đổi thông số

```powershell
$env:RATE="20Mbit"; $env:SLOW_RATE="4Mbit"; $env:SIZE_MB="50"
docker compose -f demo/docker-compose.yml run --rm bench
```

### 6.5. Tự gửi file từ Windows qua 2 relay trong Docker

```powershell
docker compose -f demo/docker-compose.yml up -d relay-a relay-b link-a link-b
.\croc.exe --relay 127.0.0.1:9009 --relays 127.0.0.1:9109 send --no-local file.bin
```

`link-a` mở cổng 9009–9013, `link-b` mở cổng 9109–9113 trên máy bạn.

### 6.6. Demo relay chết

```powershell
docker compose -f demo/docker-compose.yml up -d relay-a relay-b link-a link-b
docker compose -f demo/docker-compose.yml run --rm bench -croc croc -size 20 -wait link-a:9013,link-b:9013 -scenario "relay B chet|link-a:9009|link-b:9009"
```

Trong lúc đang chạy, mở cửa sổ khác và tắt đường tới relay B:

```powershell
docker compose -f demo/docker-compose.yml stop -t 0 link-b
```

Xem thêm [demo/README.md](demo/README.md).

## 7. Chạy test

```powershell
go test ./src/multirelay/          # bộ lập lịch: chia tải, chunk thích nghi, relay chết, resume
go test ./src/croc/                # croc gửi/nhận thật, có test gửi qua 2 relay
go test ./tools/...                # slowproxy
go test ./...                      # tất cả
```

`TestPublicIP` trong `src/utils` cần Internet để tra IP công khai, nên có thể lỗi trên máy không có mạng. Test này thuộc phần gốc của croc, không liên quan tới đề tài.

## 8. Kết quả đo

Đo bằng demo Docker trên máy Windows: file ngẫu nhiên 20 MB, mỗi đường mạng 10 Mbit/s, đường chậm 2 Mbit/s. Mọi lần nhận đều khớp SHA-256 với file gốc.

| Kịch bản | Thời gian | Tốc độ | Phần mỗi relay gánh |
|---|---|---|---|
| 1 relay (như croc gốc) | 16,5 s | 1,21 MB/s | 100% |
| 2 relay, khác mạng | 8,5 s | 2,35 MB/s | 50% / 50% |
| 2 relay, cùng một đường mạng | 16,5 s | 1,21 MB/s | 50% / 50% (mỗi relay 0,6 MB/s) |
| 2 relay, relay B chậm hơn 5 lần | 14,1 s | 1,42 MB/s | 83,1% / 16,9% (lý tưởng 83,3% / 16,7%) |
| 2 relay, relay B chết ở giây thứ 6 | 12,2 s | 1,65 MB/s | 73,3% / 26,7%, phần dở gửi lại qua A |

Nhận xét:

- **Nhiều relay chỉ nhanh hơn khi các relay không chung một chỗ nghẽn.** Hai relay khác mạng nhanh gần gấp đôi. Hai relay sau cùng một đường mạng thì không nhanh hơn, vì băng thông của đường đó chỉ bị chia đôi.
- **Chia tải thích nghi:** relay chậm hơn 5 lần chỉ nhận 16,9% dữ liệu, sát tỉ lệ lý tưởng. Tổng thời gian 14,1 s gần mức lý tưởng 13,3 s và vẫn nhanh hơn dùng 1 relay.
- **Chịu lỗi:** relay B chết giữa chừng nhưng file vẫn đầy đủ và đúng.

`slowproxy` giả lập giới hạn băng thông ở tầng ứng dụng, chưa giả lập độ trễ và mất gói.

## 9. Đọc code

Mọi chỗ sửa trong code gốc của croc đều được đánh dấu, **không dòng nào bị xóa**:

```go
// [multi-relay] CŨ (đã thay/bỏ):
// c.TotalChunksTransferred++          <- dòng gốc, giữ lại dưới dạng comment
// [multi-relay] MỚI ↓
newBytes, newBlocks := c.markReceived(positionInt64, len(data[8:]))
...
// [multi-relay] HẾT
```

Trong VS Code, bấm `Ctrl+Shift+F` và tìm `[multi-relay]` để thấy tất cả.

| File / thư mục | Nội dung |
|---|---|
| `src/multirelay/relays.go` | **MỚI**: từ danh sách relay sinh ra danh sách kênh (relay × cổng) |
| `src/multirelay/scheduler.go` | **MỚI**: hàng đợi chung, đo tốc độ, chunk thích nghi, gửi lại khi kênh chết |
| `src/multirelay/report.go` | **MỚI**: bảng thống kê từng relay |
| `src/multirelay/scheduler_test.go` | **MỚI**: test bộ lập lịch |
| `src/croc/croc.go` | **SỬA**: mở kết nối tới nhiều relay, gửi bằng bộ lập lịch, ACK, bỏ chunk trùng |
| `src/cli/cli.go` | **SỬA**: thêm cờ `--relays` |
| `src/croc/croc_test.go` | **SỬA**: thêm `TestCrocMultiRelay` (gửi thật qua 2 relay) |
| `tools/slowproxy` | **MỚI**: giả lập một đường mạng có giới hạn băng thông |
| `tools/relaybench` | **MỚI**: tự đo các kịch bản và kiểm tra SHA-256 |
| `demo/` | **MỚI**: Dockerfile, docker-compose, script chạy demo |

Thứ tự đọc gợi ý:

1. `src/models/constants.go`: các hằng số (cổng, cỡ khối 32 KB).
2. `src/tcp/tcp.go`: relay ghép hai bên vào cùng "phòng" và chuyển byte qua lại.
3. `src/croc/croc.go`: hàm `transfer`, rồi `dataEndpoints`, `startSending`, `sendData`, `receiveData`.
4. `src/multirelay/scheduler.go`: các hàm `Next`, `Done`, `Fail`, `sizeForLocked`.

## 10. Xử lý lỗi thường gặp

| Hiện tượng | Nguyên nhân và cách xử lý |
|---|---|
| `go: go.mod requires go >= 1.25.0` | Go cũ. Cài Go 1.25 trở lên. |
| `could not connect to ...:9110` | Relay phụ chưa chạy, sai cổng, hoặc tường lửa chặn. Kiểm tra relay phụ mở đủ 5 cổng theo [mục 4.4](#44-quy-tắc-cổng-của-relay-phụ). |
| `room full` | Còn một lần gửi trước đang giữ cùng mã. Đổi mã hoặc đợi lần trước kết thúc. |
| `bad password` | Relay đặt `--pass` khác. Dùng cùng `--pass` ở người gửi và người nhận. |
| Gửi rất nhanh, không thấy bảng thống kê relay | Hai máy cùng LAN nên croc nối thẳng, bỏ qua relay. Thêm `--no-local` khi gửi. |
| Docker báo `Virtualization support not detected` | Bật ảo hóa trong BIOS rồi khởi động lại máy. |
| `docker: command not found` / không kết nối được Docker | Mở Docker Desktop và đợi trạng thái "Engine running". |
| Cổng 9009 đã bị chiếm khi chạy demo | Đang có `croc relay` khác chạy. Tắt nó, hoặc chạy `docker compose -f demo/docker-compose.yml down`. |

## 11. Giới hạn

- Mọi relay dùng chung một mật khẩu relay và cùng bố cục cổng.
- Danh sách relay cố định lúc bắt đầu. Bộ lập lịch đã hỗ trợ thêm kênh giữa chừng (`AddLane`, có test) nhưng chưa có lệnh dòng lệnh cho việc này.
- Nếu một relay không kết nối được ngay từ đầu thì cả lần gửi báo lỗi.
- Chưa gửi trùng chunk cuối qua hai đường.
- Người gửi và người nhận phải cùng dùng bản này để có ACK. Gặp croc gốc thì vẫn chạy được, nhưng không đo được tốc độ chính xác.

## Ghi công và giấy phép

- croc: © Zack Scholl và các cộng tác viên, giấy phép MIT ([LICENSE](LICENSE)), https://github.com/schollz/croc.
- Phần mở rộng multi-relay: bài tập lớn môn Lập trình mạng, phát hành theo cùng giấy phép MIT.
