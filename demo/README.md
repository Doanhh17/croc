# Demo: 2 relay trên 2 "server" bằng Docker

Mục tiêu: chứng minh croc bản multi-relay gửi một file qua 2 relay cùng lúc, và cho thấy **2 relay cùng mạng khác hẳn 2 relay khác mạng**.

## Dựng gì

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

- `relay-a`, `relay-b`: hai `croc relay`, mỗi cái một container, một mạng Docker riêng (2 server).
- `link-*`: chương trình `tools/slowproxy`, đóng vai "đường Internet" có giới hạn băng thông. Mọi kết nối đi qua cùng một link chia nhau băng thông của link đó, giống một đường mạng thật.
  - **Khác mạng:** relay-a đi qua `link-a`, relay-b đi qua `link-b`. Mỗi relay có đường riêng.
  - **Cùng mạng:** cả hai relay đi qua `link-shared`, tức chung một chỗ nghẽn.
- `bench`: chương trình `tools/relaybench`. Nó tạo file ngẫu nhiên, chạy `croc send` và `croc` (nhận) thành hai tiến trình riêng, đo thời gian, kiểm tra SHA-256 file nhận được và in bảng mỗi relay gánh bao nhiêu.

## Cần có

- Docker Desktop.
- **Ảo hóa phần cứng (VT-x / AMD-V) phải đang bật trong BIOS.** Docker Desktop trên Windows cần nó. Nếu Docker báo lỗi kiểu "Virtualization support not detected", bạn vào BIOS bật "Intel Virtualization Technology" hoặc "SVM Mode", rồi khởi động lại.

## Chạy

Mở terminal ở thư mục gốc `croc-v10.4.4`:

```
docker compose -f demo/docker-compose.yml build
docker compose -f demo/docker-compose.yml run --rm bench
docker compose -f demo/docker-compose.yml down
```

Lần build đầu tải image Go và thư viện nên mất vài phút.

Đổi thông số (PowerShell):

```
$env:RATE="20Mbit"; $env:SLOW_RATE="4Mbit"; $env:SIZE_MB="50"
docker compose -f demo/docker-compose.yml run --rm bench
```

### Thử relay chết giữa chừng

Cửa sổ 1:
```
docker compose -f demo/docker-compose.yml up -d relay-a relay-b link-a link-b
docker compose -f demo/docker-compose.yml run --rm bench -croc croc -size 20 -wait link-a:9013,link-b:9013 -scenario "relay B chet|link-a:9009|link-b:9009"
```
Cửa sổ 2, sau vài giây:
```
docker compose -f demo/docker-compose.yml stop -t 0 link-b
```

### Tự gửi file từ Windows qua 2 relay trong Docker

Khi các container đang chạy (`up -d` như trên), `link-a` mở cổng 9009–9013 và `link-b` mở cổng 9109–9113 trên máy bạn:

```
.\croc.exe --relay 127.0.0.1:9009 --relays 127.0.0.1:9109 send --no-local file.bin
```

## Kết quả đã đo (Docker, file 20 MB, link 10 Mbit/s, link chậm 2 Mbit/s)

```
=== 1 relay (goc): --relay link-a:9009
    16.4 s, 1.22 MB/s, file identical: true

=== 2 relay khac mang: --relay link-a:9009 --relays link-b:9009
    8.4 s, 2.37 MB/s, file identical: true
    relay                    lanes         sent   share    avg speed
    link-a:9009                  4      10.0 MB   50.0%      1.2 MB/s
    link-b:9009                  4      10.0 MB   50.0%      1.2 MB/s

=== 2 relay cung mang: --relay link-shared:9009 --relays link-shared:9109
    16.5 s, 1.21 MB/s, file identical: true
    relay                    lanes         sent   share    avg speed
    link-shared:9009             4      10.0 MB   50.0%      0.6 MB/s
    link-shared:9109             4      10.0 MB   50.0%      0.6 MB/s

=== 2 relay, B cham hon: --relay link-a:9009 --relays link-b-slow:9009
    14.2 s, 1.41 MB/s, file identical: true
    relay                    lanes         sent   share    avg speed
    link-a:9009                  4      16.6 MB   83.1%      1.2 MB/s
    link-b-slow:9009             4       3.4 MB   16.9%      0.2 MB/s

=== relay B chet giua chung: --relay link-a:9009 --relays link-b:9009
    12.2 s, 1.65 MB/s, file identical: true
    relay                    lanes         sent   share    avg speed
    link-a:9009                  4      14.7 MB   73.3%      1.2 MB/s
    link-b:9009                  4       5.3 MB   26.7%      1.2 MB/s  (failed)
```

## Đọc kết quả

- **Khác mạng nhanh gấp đôi, cùng mạng thì không.** Hai relay chỉ giúp khi chúng không chung một chỗ nghẽn. Nếu cả hai nằm sau cùng một đường (cùng mạng LAN, cùng đường uplink), tổng băng thông vẫn là của đường đó, chỉ chia đôi ra (0,6 + 0,6 MB/s).
- **Chia tải thích nghi:** khi relay B chậm gấp 5 lần, B chỉ gánh 16,9% (lý tưởng 16,7%). Tổng 14,2 s, gần mức lý tưởng 20 MB / 1,5 MB/s = 13,3 s, và vẫn nhanh hơn dùng 1 relay.
- **Chịu lỗi:** relay B chết ở giây thứ 6, phần chưa được xác nhận được gửi lại qua A, file nhận được vẫn trùng khớp SHA-256.

`slowproxy` giả lập băng thông ở tầng ứng dụng, không giả lập độ trễ hay mất gói. Đó là mô hình đơn giản hóa của một đường mạng thật.
