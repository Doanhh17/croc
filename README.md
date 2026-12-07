# croc multi-relay: truyền file qua nhiều relay, chia tải thích nghi

Bài tập lớn môn **Lập trình mạng**: phát triển thêm cho [croc](https://github.com/schollz/croc), công cụ truyền file bằng dòng lệnh, mã nguồn mở (giấy phép MIT). Bản gốc dùng làm nền là **croc v10.4.4**. README gốc của croc được giữ ở [README.croc.md](README.croc.md).

Bản này cho phép **một lần gửi file đi qua nhiều relay cùng lúc**:

- Số relay không giới hạn (`--relays A,B,C,...`).
- **Chia tải thích nghi**: relay nhanh tự gánh nhiều dữ liệu hơn, kích thước chunk tự co giãn theo tốc độ đo được của từng đường.
- **Chịu lỗi**: một relay chết giữa chừng thì phần chưa tới được gửi lại qua relay khác, file vẫn đầy đủ.
- Không dùng `--relays` thì chạy y như croc gốc.

---

## Mục lục

1. [Relay là gì](#1-relay-là-gì)
2. [Hướng dẫn từng bước: 2 máy làm 2 relay](#2-hướng-dẫn-từng-bước-2-máy-làm-2-relay)
3. [Ví dụ với 3 máy và 4 máy](#3-ví-dụ-với-3-máy-và-4-máy)
4. [Hai máy ở hai mạng khác nhau (qua Internet)](#4-hai-máy-ở-hai-mạng-khác-nhau-qua-internet)
5. [Tùy chọn khi chạy relay](#5-tùy-chọn-khi-chạy-relay)
6. [Tùy chọn khi gửi và nhận](#6-tùy-chọn-khi-gửi-và-nhận)
7. [Quản lý relay](#7-quản-lý-relay)
8. [Xử lý lỗi thường gặp](#8-xử-lý-lỗi-thường-gặp)
9. [Đề tài đã thay đổi gì trong croc](#9-đề-tài-đã-thay-đổi-gì-trong-croc)

---

## 1. Relay là gì

Hai máy ở hai mạng khác nhau (sau router nhà, mạng công ty) thường không gọi thẳng vào nhau được. croc giải quyết bằng một **relay**: một máy mà cả người gửi lẫn người nhận cùng gọi tới được. Relay chỉ chuyển byte qua lại và **không đọc được nội dung**, vì file đã được mã hóa đầu cuối bằng khóa sinh ra từ mã (code phrase) mà hai bên cùng nhập.

```
 Người gửi ──► RELAY ◄── Người nhận
```

Mỗi relay dùng **5 cổng TCP liền nhau**: cổng đầu (mặc định **9009**) là kênh điều khiển, 4 cổng sau (**9010–9013**) chở dữ liệu song song.

Khi dùng nhiều relay, file được chia ra chạy song song qua tất cả các relay:

```
               ┌──► Relay A ──┐
 Người gửi ────┤              ├────► Người nhận
               └──► Relay B ──┘
```

Nhiều relay chỉ **nhanh hơn** khi các relay nằm trên **các đường Internet khác nhau** (hai nhà, hai VPS...). Hai relay cùng một mạng Wi-Fi vẫn chạy đúng, nhưng chỉ chia đôi băng thông của mạng đó nên không nhanh hơn.

## 2. Hướng dẫn từng bước: 2 máy làm 2 relay

Phần này dùng **2 máy Windows cùng một mạng Wi-Fi/LAN**. Mỗi máy chạy một relay bằng Docker. Máy A gửi file, máy B nhận, và file đi qua cả 2 relay.

```
        Máy A (192.168.1.10)                       Máy B (192.168.1.20)
 ┌─────────────────────────────┐            ┌─────────────────────────────┐
 │ Docker: relay chính :9009   │◄──────────►│ Docker: relay phụ :9009     │
 │ croc.exe  (người GỬI)       │            │ croc.exe  (người NHẬN)      │
 └─────────────────────────────┘            └─────────────────────────────┘
```

Trước khi bắt đầu, chuẩn bị bảng sau. IP thật sẽ lấy ở bước 5.

| Thông tin | Ví dụ | Của bạn |
|---|---|---|
| IP máy A (relay chính) | `192.168.1.10` | |
| IP máy B (relay phụ) | `192.168.1.20` | |
| Mật khẩu relay (giống nhau trên cả 2 máy) | `matkhau123` | |

Khi chép lệnh bên dưới, thay `192.168.1.10`, `192.168.1.20`, `matkhau123` bằng thông tin của bạn. Các lệnh gõ trong **PowerShell** (bấm Start, gõ `PowerShell`).

### Bước 1. Cài phần mềm (làm trên CẢ HAI máy)

1. **Bật ảo hóa trong BIOS** (Docker cần). Khởi động lại máy, vào BIOS (thường bấm F2, F10, Del hoặc Esc lúc khởi động), bật mục "Intel Virtualization Technology" hoặc "SVM Mode", lưu rồi thoát. Kiểm tra: mở Task Manager, tab **Performance**, mục **CPU**, dòng **Virtualization: Enabled**.
2. **Cài Git, Docker Desktop và Go:**

   ```powershell
   winget install Git.Git
   winget install Docker.DockerDesktop
   winget install GoLang.Go
   ```

   Nếu máy không có `winget`, tải bộ cài ở [git-scm.com](https://git-scm.com/downloads), [docker.com](https://www.docker.com/products/docker-desktop/) và [go.dev/dl](https://go.dev/dl/).
3. **Khởi động lại máy**, rồi mở **Docker Desktop**. Đợi góc dưới bên trái hiện **Engine running**. Lần đầu Docker có thể yêu cầu cài WSL, cứ làm theo hướng dẫn trên màn hình.
4. **Mở PowerShell mới** và kiểm tra:

   ```powershell
   git --version
   docker version
   go version
   ```

   Cả ba lệnh đều phải in ra phiên bản. `go version` phải là **go1.25** trở lên.

### Bước 2. Tải mã nguồn (làm trên CẢ HAI máy)

```powershell
cd ~\Documents
git clone https://github.com/Doanhh17/croc.git
cd croc
git switch multi-relay
```

Từ đây, mọi lệnh đều chạy **trong thư mục `Documents\croc`**. Mở PowerShell mới thì gõ lại `cd ~\Documents\croc`.

### Bước 3. Chạy relay bằng Docker (làm trên CẢ HAI máy)

1. **Build image** (lần đầu mất vài phút):

   ```powershell
   docker build -t croc-relay .
   ```

   Thành công khi dòng cuối có `naming to docker.io/library/croc-relay`.
2. **Chạy relay** (cùng mật khẩu trên cả 2 máy):

   ```powershell
   docker run -d --name croc-relay --restart unless-stopped -p 9009-9013:9009-9013 -e CROC_PASS=matkhau123 croc-relay
   ```

3. **Kiểm tra:**

   ```powershell
   docker ps
   docker logs croc-relay
   ```

   `docker ps` phải có dòng `croc-relay`, cột STATUS là `Up ...`, sau khoảng 30 giây thành `Up ... (healthy)`. `docker logs` có dòng `starting croc relay version ...`.

Đến đây mỗi máy là một relay server.

### Bước 4. Mở tường lửa (làm trên CẢ HAI máy)

Mở PowerShell **bằng quyền Administrator** (chuột phải vào PowerShell, chọn **Run as administrator**) rồi chạy:

```powershell
New-NetFirewallRule -DisplayName "croc relay" -Direction Inbound -Protocol TCP -LocalPort 9009-9013 -Action Allow
```

Lệnh này cho máy khác gọi vào 5 cổng relay. Nếu Windows hiện hộp thoại hỏi cho Docker truy cập mạng, chọn **Allow** cho cả **Private networks**.

### Bước 5. Lấy địa chỉ IP (làm trên CẢ HAI máy)

```powershell
ipconfig
```

Tìm card mạng đang dùng ("Wireless LAN adapter Wi-Fi" hoặc "Ethernet adapter Ethernet"), lấy dòng **IPv4 Address**, ví dụ `192.168.1.10`. Ghi IP của máy A và máy B vào bảng ở đầu phần này.

Hai IP thường giống nhau ở 3 số đầu (ví dụ `192.168.1.x`). Nếu khác hẳn, có thể hai máy đang ở hai mạng khác nhau: xem [mục 4](#4-hai-máy-ở-hai-mạng-khác-nhau-qua-internet).

Không nên dùng các IP bắt đầu bằng `172.` hoặc của adapter có tên `vEthernet (WSL)`: đó là mạng ảo của Docker, máy khác không gọi tới được.

### Bước 6. Kiểm tra hai máy gọi được relay của nhau

Trên **máy A**, kiểm tra relay của máy B:

```powershell
Test-NetConnection 192.168.1.20 -Port 9009
Test-NetConnection 192.168.1.20 -Port 9013
```

Trên **máy B**, kiểm tra relay của máy A:

```powershell
Test-NetConnection 192.168.1.10 -Port 9009
Test-NetConnection 192.168.1.10 -Port 9013
```

Mọi lệnh phải ra **`TcpTestSucceeded : True`**. Nếu ra `False`, xem lại bước 3 (relay có đang chạy không) và bước 4 (tường lửa). Một số mạng công cộng (Wi-Fi trường, quán cà phê) chặn các máy nói chuyện với nhau; khi đó hãy dùng điểm phát Wi-Fi từ điện thoại hoặc router riêng.

### Bước 7. Build croc để gửi và nhận (làm trên CẢ HAI máy)

```powershell
go build -o croc.exe .
.\croc.exe --version
```

Lần đầu Go tải thư viện về nên mất một lúc. Kiểm tra bản này có cờ mới: `.\croc.exe --help` phải có dòng `--relays value`.

### Bước 8. Gửi file từ máy A sang máy B qua 2 relay

Trên **máy A** (người gửi), gửi một file bất kỳ, ví dụ `D:\video.mp4`:

```powershell
.\croc.exe --relay 192.168.1.10:9009 --relays 192.168.1.20:9009 --pass matkhau123 send --no-local D:\video.mp4
```

| Phần lệnh | Ý nghĩa |
|---|---|
| `--relay 192.168.1.10:9009` | relay chính (máy A), kênh điều khiển đi qua đây |
| `--relays 192.168.1.20:9009` | relay phụ (máy B); nhiều relay thì cách nhau bằng dấu phẩy |
| `--pass matkhau123` | mật khẩu relay |
| `send --no-local` | gửi file, bắt buộc đi qua relay (không nối thẳng trong LAN) |

Màn hình máy A in ra **mã**, ví dụ:

```
Code is: 4821-tiger-ocean-piano

On the other computer run:
(For Windows)
    croc --relay 192.168.1.10:9009 --relays 192.168.1.20:9009 --pass matkhau123 4821-tiger-ocean-piano
(For Linux/macOS)
    CROC_SECRET="4821-tiger-ocean-piano" croc --relay 192.168.1.10:9009 --relays 192.168.1.20:9009 --pass matkhau123
```

Trên **máy B** (người nhận), chạy đúng lệnh đó, chỉ thay `croc` bằng `.\croc.exe`:

```powershell
.\croc.exe --relay 192.168.1.10:9009 --relays 192.168.1.20:9009 --pass matkhau123 4821-tiger-ocean-piano
```

Máy B hỏi có nhận file không, gõ `y` rồi Enter. File được lưu vào thư mục hiện tại (`Documents\croc`). Thêm `--out D:\nhan` để lưu vào thư mục khác.

### Bước 9. Kiểm tra file đã đi qua cả 2 relay

Gửi xong, máy A in bảng thống kê:

```
relay                    lanes         sent   share    avg speed
192.168.1.10:9009            4      51.3 MB   51.3%      4.1 MB/s
192.168.1.20:9009            4      48.7 MB   48.7%      3.9 MB/s
```

| Cột | Ý nghĩa |
|---|---|
| `relay` | địa chỉ relay |
| `lanes` | số kênh dữ liệu tới relay đó (4 kênh mỗi relay) |
| `sent` | dung lượng relay đó đã chở |
| `share` | phần trăm file đi qua relay đó; relay nhanh hơn có phần lớn hơn |
| `avg speed` | tốc độ thực tế relay đó đạt được |

Bảng có **2 dòng** là file đã được chia ra đi qua cả 2 relay. croc tự kiểm tra mã băm của file sau khi nhận; nếu sai, máy B sẽ báo lỗi.

Có thể tự so mã băm trên mỗi máy:

```powershell
Get-FileHash D:\video.mp4          # trên máy A
Get-FileHash .\video.mp4           # trên máy B
```

Hai dòng `Hash` phải giống hệt nhau.

### Bước 10. Thử tắt một relay giữa chừng

Chọn một file lớn (vài trăm MB) và gửi như bước 8. Trong lúc đang gửi, trên **máy B** chạy:

```powershell
docker stop croc-relay
```

Máy A in cảnh báo `connection to 192.168.1.20:9009 (lane ...) failed, resending ... chunk(s) elsewhere`. Phần còn lại tự đi qua relay của máy A, file trên máy B vẫn nhận đủ và đúng. Trong bảng thống kê, relay B có thêm chữ `(failed)`.

Chạy lại relay B:

```powershell
docker start croc-relay
```

Lưu ý: relay **chính** (máy A) mang kênh điều khiển, nên tắt relay chính thì cả lần gửi dừng. Chỉ tắt được relay phụ.

## 3. Ví dụ với 3 máy và 4 máy

Thêm relay chỉ là thêm máy chạy relay rồi nối địa chỉ của nó vào danh sách `--relays`. Không giới hạn số relay; mỗi relay thêm 4 kênh dữ liệu.

**Quy tắc chung**

- Máy **chạy relay** làm bước 1 đến bước 6 ở mục 2 (cần Docker).
- Máy **chỉ gửi hoặc nhận** (không chạy relay) chỉ cần Git và Go: làm bước 2 và bước 7, bỏ qua Docker.
- Một máy có thể vừa chạy relay vừa gửi hoặc nhận.
- Chọn **một** relay làm relay chính (`--relay`), các relay còn lại đưa vào `--relays`, cách nhau bằng dấu phẩy, không có dấu cách.
- Người gửi và người nhận phải dùng **cùng** `--relay`, cùng danh sách `--relays` theo **cùng thứ tự**, và cùng `--pass`. Cách chắc nhất là chép đúng lệnh người gửi in ra.
- Mọi relay dùng chung một mật khẩu (`CROC_PASS`).
- Người gửi và người nhận phải gọi tới được **tất cả** các relay: kiểm tra bằng `Test-NetConnection <IP> -Port 9009` tới từng relay trước khi gửi.

### 3.1. Ba máy: 3 relay

| Máy | IP | Chạy relay | Vai trò |
|---|---|---|---|
| A | `192.168.1.10` | có (relay chính) | gửi |
| B | `192.168.1.20` | có | |
| C | `192.168.1.30` | có | nhận |

```
                 ┌──► Relay A (192.168.1.10) ──┐
 Máy A (gửi) ────┼──► Relay B (192.168.1.20) ──┼────► Máy C (nhận)
                 └──► Relay C (192.168.1.30) ──┘
```

1. Trên **cả 3 máy**: làm bước 1 đến bước 7 ở mục 2, cùng `CROC_PASS=matkhau123`.
2. Trên **máy A** và **máy C**, kiểm tra gọi được cả 3 relay:

   ```powershell
   Test-NetConnection 192.168.1.10 -Port 9009
   Test-NetConnection 192.168.1.20 -Port 9009
   Test-NetConnection 192.168.1.30 -Port 9009
   ```

3. **Máy A** gửi:

   ```powershell
   .\croc.exe --relay 192.168.1.10:9009 --relays 192.168.1.20:9009,192.168.1.30:9009 --pass matkhau123 send --no-local D:\video.mp4
   ```

4. **Máy C** nhận, dùng mã máy A in ra:

   ```powershell
   .\croc.exe --relay 192.168.1.10:9009 --relays 192.168.1.20:9009,192.168.1.30:9009 --pass matkhau123 4821-tiger-ocean-piano
   ```

5. Bảng thống kê trên máy A có **3 dòng**, mỗi relay 4 kênh, tổng 12 kênh:

   ```
   relay                    lanes         sent   share    avg speed
   192.168.1.10:9009            4      34.2 MB   34.2%      3.1 MB/s
   192.168.1.20:9009            4      33.5 MB   33.5%      3.0 MB/s
   192.168.1.30:9009            4      32.3 MB   32.3%      2.9 MB/s
   ```

   (Số liệu minh họa. Relay nào nhanh hơn thì có `share` lớn hơn.)

### 3.2. Bốn máy: 4 relay

Cả 4 máy đều chạy relay. Máy A gửi, máy D nhận.

| Máy | IP | Chạy relay | Vai trò |
|---|---|---|---|
| A | `192.168.1.10` | có (relay chính) | gửi |
| B | `192.168.1.20` | có | |
| C | `192.168.1.30` | có | |
| D | `192.168.1.40` | có | nhận |

1. Trên **cả 4 máy**: làm bước 1 đến bước 7 ở mục 2, cùng mật khẩu.
2. Trên máy A và máy D: `Test-NetConnection` tới cả 4 IP, cổng 9009.
3. **Máy A** gửi:

   ```powershell
   .\croc.exe --relay 192.168.1.10:9009 --relays 192.168.1.20:9009,192.168.1.30:9009,192.168.1.40:9009 --pass matkhau123 send --no-local D:\video.mp4
   ```

4. **Máy D** nhận:

   ```powershell
   .\croc.exe --relay 192.168.1.10:9009 --relays 192.168.1.20:9009,192.168.1.30:9009,192.168.1.40:9009 --pass matkhau123 <mã>
   ```

Bảng thống kê có **4 dòng**, tổng 16 kênh dữ liệu.

### 3.3. Bốn máy: 2 máy làm relay, 2 máy gửi và nhận

Cách chia vai rõ ràng nhất khi trình bày: hai máy chỉ làm relay server, hai máy kia là người dùng.

| Máy | IP | Chạy relay | Vai trò | Cần cài |
|---|---|---|---|---|
| A | `192.168.1.10` | không | gửi | Git, Go |
| B | `192.168.1.20` | có (relay chính) | relay server | Git, Docker |
| C | `192.168.1.30` | có | relay server | Git, Docker |
| D | `192.168.1.40` | không | nhận | Git, Go |

```
                  ┌──► Relay B (192.168.1.20) ──┐
 Máy A (gửi) ─────┤                              ├─────► Máy D (nhận)
                  └──► Relay C (192.168.1.30) ──┘
```

1. **Máy B và C** (relay server): làm bước 1 đến bước 6 ở mục 2. Không cần cài Go, không cần build `croc.exe`.
2. **Máy A và D** (người dùng): cài Git và Go (bước 1, bỏ Docker và BIOS), rồi làm bước 2 và bước 7.
3. Trên máy A và D, kiểm tra gọi được hai relay:

   ```powershell
   Test-NetConnection 192.168.1.20 -Port 9009
   Test-NetConnection 192.168.1.30 -Port 9009
   ```

4. **Máy A** gửi:

   ```powershell
   .\croc.exe --relay 192.168.1.20:9009 --relays 192.168.1.30:9009 --pass matkhau123 send --no-local D:\video.mp4
   ```

5. **Máy D** nhận:

   ```powershell
   .\croc.exe --relay 192.168.1.20:9009 --relays 192.168.1.30:9009 --pass matkhau123 <mã>
   ```

6. Thử chịu lỗi: trong lúc gửi file lớn, trên **máy C** chạy `docker stop croc-relay`. File vẫn tới máy D đầy đủ qua relay B.

### 3.4. Nhiều relay hơn nữa

Mẫu lệnh tổng quát với N relay (relay 1 là relay chính):

```powershell
.\croc.exe --relay <IP1>:9009 --relays <IP2>:9009,<IP3>:9009,...,<IPN>:9009 --pass <mật khẩu> send --no-local <file>
```

Có thể dùng cả relay trên VPS hoặc ở nhà khác trong cùng danh sách, miễn người gửi và người nhận gọi tới được (xem mục 4).

## 4. Hai máy ở hai mạng khác nhau (qua Internet)

Khi hai máy relay ở hai nhà khác nhau, mỗi máy nằm sau router của nhà đó. Người gửi/nhận ở bên ngoài không gọi vào được, trừ khi mở cổng trên router. Làm trên **mỗi máy relay**:

1. Làm bước 1 đến bước 5 ở mục 2 như bình thường.
2. **Mở cổng trên router (port forwarding):** vào trang quản trị router (thường là `192.168.1.1` hoặc `192.168.0.1`, tài khoản in dưới đáy router). Tìm mục "Port Forwarding", "NAT" hoặc "Virtual Server". Tạo quy tắc:

   | Trường | Giá trị |
   |---|---|
   | Giao thức | TCP |
   | Cổng ngoài (External port) | 9009–9013 |
   | IP nội bộ (Internal IP) | IP LAN của máy relay (bước 5) |
   | Cổng trong (Internal port) | 9009–9013 |

3. **Đặt IP LAN cố định cho máy relay** (trong router, mục "DHCP Reservation" / "Address Reservation"), để IP không đổi sau khi khởi động lại.
4. **Lấy IP công khai:** trên máy relay, mở https://ifconfig.me. Ví dụ ra `113.160.10.20`.
5. **Kiểm tra từ một mạng khác** (ví dụ điện thoại phát 4G cho laptop):

   ```powershell
   Test-NetConnection 113.160.10.20 -Port 9009
   ```

   Phải ra `TcpTestSucceeded : True`.
6. Khi gửi và nhận, dùng **IP công khai** thay cho IP LAN:

   ```powershell
   .\croc.exe --relay 113.160.10.20:9009 --relays 14.230.5.6:9009 --pass matkhau123 send --no-local D:\video.mp4
   ```

Lưu ý:

- **CGNAT:** nhiều nhà mạng không cấp IP công khai riêng. Dấu hiệu: IP WAN trên trang quản trị router khác với IP ở ifconfig.me, hoặc bắt đầu bằng `100.64`–`100.127`. Khi đó mở cổng không có tác dụng. Cách xử lý: gọi nhà mạng xin IP công khai, hoặc chạy relay trên một VPS (các lệnh Docker ở mục 2 giống hệt, tường lửa VPS mở TCP 9009–9013).
- IP công khai của mạng gia đình có thể đổi sau khi khởi động lại router. Kiểm tra lại ifconfig.me trước mỗi lần dùng.
- Relay mở ra Internet thì luôn đặt `CROC_PASS` riêng, và tắt relay (`docker stop croc-relay`) khi không dùng.

## 5. Tùy chọn khi chạy relay

### 5.1. Đổi mật khẩu

Thay giá trị `CROC_PASS` trong lệnh `docker run`. Bỏ `-e CROC_PASS=...` thì relay dùng mật khẩu mặc định `pass123`. Để đổi mật khẩu cho relay đang chạy: `docker rm -f croc-relay`, rồi chạy lại lệnh `docker run` với mật khẩu mới.

### 5.2. Hai relay trên cùng một máy (để thử khi chỉ có 1 máy)

Mỗi relay cần 5 cổng riêng, nên relay thứ hai dùng 9109–9113:

```powershell
docker run -d --name croc-relay-2 --restart unless-stopped -p 9109-9113:9109-9113 -e CROC_PORT=9109 -e CROC_PASS=matkhau123 croc-relay
```

Gửi và nhận ngay trên máy đó:

```powershell
.\croc.exe --relay 127.0.0.1:9009 --relays 127.0.0.1:9109 --pass matkhau123 send --no-local D:\video.mp4
.\croc.exe --relay 127.0.0.1:9009 --relays 127.0.0.1:9109 --pass matkhau123 <mã>
```

(lệnh thứ hai chạy ở một cửa sổ PowerShell khác). Cách này chỉ để thử chức năng, không nhanh hơn 1 relay vì chung một máy.

### 5.3. Quy tắc cổng

- Mỗi relay luôn dùng **5 cổng liền nhau**: 1 cổng điều khiển và 4 cổng dữ liệu ngay sau nó.
- Cổng ánh xạ ra ngoài phải **trùng** cổng bên trong container: `-p 9109-9113:9109-9113` kèm `-e CROC_PORT=9109`, không dùng `-p 9109-9113:9009-9013`.
- Trong `--relays`, ghi cổng điều khiển của relay phụ (`192.168.1.20:9009`, `127.0.0.1:9109`). Không ghi cổng thì mặc định là 9009.
- Mọi relay trong một lần gửi dùng **chung một mật khẩu**.

## 6. Tùy chọn khi gửi và nhận

| Tùy chọn | Ý nghĩa |
|---|---|
| `--relay <IP>:9009` | relay chính |
| `--relays <IP1>:9009,<IP2>:9009` | các relay phụ; người gửi và người nhận phải ghi **giống nhau** |
| `--pass <mật khẩu>` | mật khẩu relay |
| `send --no-local <file>` | gửi file, bắt buộc đi qua relay |
| `send --code 1234-mamoi <file>` | tự đặt mã (ít nhất 6 ký tự), chỉ trên Windows |
| `--out <thư mục>` | nơi lưu file khi nhận |
| `--yes` | tự đồng ý nhận, không hỏi |

Gửi cả thư mục: `send --no-local D:\thumuc`.

Không muốn gõ lại địa chỉ mỗi lần, đặt biến môi trường trong cửa sổ PowerShell đang dùng:

```powershell
$env:CROC_RELAY="192.168.1.10:9009"
$env:CROC_RELAYS="192.168.1.20:9009"
$env:CROC_PASS="matkhau123"
.\croc.exe send --no-local D:\video.mp4
```

Trên Linux/macOS: build bằng `go build -o croc .`, dùng `./croc` thay cho `.\croc.exe`. Người nhận đưa mã qua biến môi trường: `CROC_SECRET=4821-tiger-ocean-piano ./croc --relay ... --relays ... --pass ...`. Muốn tự đặt mã khi gửi cũng dùng `CROC_SECRET` thay cho `--code`.

## 7. Quản lý relay

| Việc | Lệnh |
|---|---|
| Xem các relay đang chạy | `docker ps` |
| Xem log | `docker logs -f croc-relay` (Ctrl+C để thoát) |
| Tạm dừng | `docker stop croc-relay` |
| Chạy lại | `docker start croc-relay` |
| Xóa relay | `docker rm -f croc-relay` |
| Cập nhật sau khi có code mới | `git pull`, `docker rm -f croc-relay`, `docker build -t croc-relay .`, rồi chạy lại lệnh `docker run` ở bước 3 |

Relay cũng hiện trong Docker Desktop, mục **Containers**, có nút dừng, chạy và xem log. Nhờ `--restart unless-stopped`, relay tự chạy lại mỗi khi mở Docker Desktop, trừ khi bạn đã `docker stop` nó.

## 8. Xử lý lỗi thường gặp

| Hiện tượng | Cách xử lý |
|---|---|
| Docker báo `Virtualization support not detected` | Bật ảo hóa trong BIOS (bước 1) rồi khởi động lại. |
| `docker: error during connect` | Docker Desktop chưa chạy. Mở nó và đợi "Engine running". |
| `docker run` báo `port is already allocated` | Cổng đã bị chiếm, thường do relay đã chạy rồi. Xem `docker ps`; muốn chạy lại thì `docker rm -f croc-relay` trước. |
| `docker run` báo `Conflict. The container name "/croc-relay" is already in use` | Relay đã tồn tại. Dùng `docker start croc-relay`, hoặc `docker rm -f croc-relay` rồi chạy lại. |
| Container dừng ngay, log có `not found` | File `croc-entrypoint.sh` bị hỏng do clone cũ trên Windows. `git pull` rồi build lại. |
| `Test-NetConnection` ra `False` | Relay chưa chạy, chưa mở tường lửa (bước 4), sai IP, hoặc mạng chặn các máy nói chuyện với nhau. |
| `could not connect to ...:9009` | Như trên. Thử `Test-NetConnection <IP> -Port 9009` từ máy đang gửi/nhận. |
| `could not connect to ...:9010` | Relay mở chưa đủ 5 cổng. Xem lại `-p 9009-9013:9009-9013` và tường lửa 9009–9013. |
| `bad password` | `--pass` khác `CROC_PASS` của một trong các relay. Mọi relay phải cùng mật khẩu. |
| `room full` | Còn một lần gửi trước đang dùng cùng mã. Đợi lần trước kết thúc hoặc gửi lại để lấy mã mới. |
| Bảng thống kê chỉ có 1 dòng, hoặc không có bảng | Thiếu `--relays`, hoặc thiếu `--no-local` nên croc nối thẳng trong LAN. |
| `.\croc.exe` báo không tìm thấy | Chưa build (bước 7) hoặc đang đứng sai thư mục. `cd ~\Documents\croc`. |
| `go: go.mod requires go >= 1.25.0` | Cài Go 1.25 trở lên rồi mở PowerShell mới. |

## 9. Đề tài đã thay đổi gì trong croc

| Cơ chế | Cách làm |
|---|---|
| Nhiều relay | `--relay` là relay chính (kênh điều khiển). `--relays` là danh sách relay phụ, mỗi relay thêm 4 kênh dữ liệu. |
| Hàng đợi chung | Mọi kênh của mọi relay lấy chunk từ một hàng đợi; kênh gửi xong thì lấy tiếp, nên kênh nhanh tự gánh nhiều hơn. Croc gốc chia xoay vòng cứng. |
| Xác nhận (ACK) | Người nhận gửi lại ACK đã mã hóa cho từng chunk; người gửi đo tốc độ thật từ ACK. Mỗi kênh giữ tối đa 2 chunk chưa có ACK. |
| Chunk thích nghi | Cỡ chunk = tốc độ đo được × 0,5 giây, trong khoảng 32 KB – 4 MB; thu nhỏ dần ở cuối file. Croc gốc dùng cố định 32 KB. |
| Chịu lỗi | Kênh chết thì chunk chưa có ACK được gửi lại qua kênh khác; người nhận bỏ qua phần trùng. |
| Tương thích | ACK chỉ bật khi hai bên đều là bản này; gặp croc gốc thì tự quay về cách gửi cũ. |

Mọi chỗ sửa trong code gốc được đánh dấu `[multi-relay]` (dòng cũ giữ lại dưới dạng comment, không xóa). Trong VS Code bấm `Ctrl+Shift+F` và tìm `[multi-relay]`. Phần mới nằm ở `src/multirelay/`; chi tiết thuật toán ở [src/multirelay/README.md](src/multirelay/README.md).

Chạy test:

```powershell
go test ./src/multirelay/ ./src/croc/
```

## Ghi công và giấy phép

- croc: © Zack Scholl và các cộng tác viên, giấy phép MIT ([LICENSE](LICENSE)), https://github.com/schollz/croc.
- Phần mở rộng multi-relay: bài tập lớn môn Lập trình mạng, phát hành theo cùng giấy phép MIT.
