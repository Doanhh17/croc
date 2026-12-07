# multirelay: gửi một file qua nhiều relay, chia tải thích nghi

Gói này thêm hai khả năng cho croc v10.4.4. Nó tách khỏi phần còn lại của croc để dễ đọc và dễ test.

Mọi chỗ sửa trong code gốc (`src/croc/croc.go`, `src/cli/cli.go`, `src/croc/croc_test.go`) được đánh dấu:

- `// [multi-relay] CŨ (đã thay/bỏ):` theo sau là dòng gốc, giữ lại dưới dạng comment.
- `// [multi-relay] MỚI ↓` ... `// [multi-relay] HẾT` bao quanh đoạn thêm mới.
- `// [multi-relay] MỚI` ở cuối dòng cho các thay đổi chỉ một dòng.

Tìm `[multi-relay]` trong VS Code (Ctrl+Shift+F) là thấy hết.

## Phần 1. Nhiều relay (không giới hạn số lượng)

`relays.go` biến danh sách relay thành danh sách "làn" (lane). Mỗi lane là một kết nối dữ liệu tới một cổng của một relay.

```
croc --relay A:9009 --relays B:9009,C:9009,D:9009 send file
```

- `--relay` là relay chính. Kênh điều khiển (PAKE, tên file) đi qua relay này, giống croc gốc.
- `--relays` là danh sách relay phụ, **bao nhiêu cũng được**. Mỗi relay phụ thêm 4 lane dữ liệu.
- Người gửi và người nhận phải truyền cùng danh sách `--relays`, giống cách croc gốc đã yêu cầu cùng `--relay`. Người gửi in sẵn lệnh cho người nhận.
- Không có `--relays` thì croc chạy như bản gốc.
- Chỉ áp dụng khi đi qua relay. Khi hai máy nối thẳng trong LAN, `--relays` được bỏ qua.

Hàm chính: `BuildEndpoints(primary, extras, ports)`. Test `any number of relays` kiểm tra 5 relay, 20 lane.

## Phần 2. Chia tải thích nghi

`scheduler.go` là một hàng đợi chung. Mỗi lane xin việc, gửi xong lại xin tiếp, nên lane nhanh tự gánh nhiều hơn lane chậm mà không cần biết trước tốc độ.

| Cơ chế | Cách làm |
|---|---|
| Xác nhận (ACK) | Người nhận ghi xong một chunk thì gửi ACK đã mã hóa ngược lại trên chính kết nối đó. Người gửi chỉ coi chunk là "đã tới" khi nhận ACK |
| Giới hạn chunk đang gửi | Mỗi lane chỉ được có 2 chunk chưa có ACK. Lane chậm không thể ôm nhiều dữ liệu trong bộ đệm |
| Đo băng thông | Mẫu tốc độ = số byte lane đã giao từ lúc gửi chunk / thời gian (delivery rate, giống TCP BBR), làm mượt bằng EWMA hệ số 0,3 |
| Chunk thích nghi | Cỡ chunk = tốc độ x 0,5 s, kẹp trong [32 KB, 4 MB], tăng tối đa 2 lần mỗi chunk. Link nhanh chunk to, link chậm chunk nhỏ |
| Cuối file | Chunk co lại còn một phần công bằng của phần còn lại |
| Relay chết giữa chừng | Mọi chunk chưa có ACK của lane đó được trả về hàng đợi và gửi lại qua lane khác. Người nhận bỏ qua phần trùng (đếm theo khối 32 KB). Chỉ báo lỗi nếu tất cả lane đều chết |
| Thêm relay lúc đang gửi | `Scheduler.AddLane` cho một lane mới vào hàng đợi bất cứ lúc nào (có test, chưa có lệnh dòng lệnh) |
| Resume | Mọi chunk bắt đầu ở ranh giới khối 32 KB, nên bitmap resume của croc vẫn đúng |
| Tương thích | ACK chỉ bật khi cả hai bên đều là bản này (thỏa thuận qua trường `MultiRelayAcks` trong tin nhắn thông tin file). Gặp croc gốc thì tự quay về gửi không ACK |

Mã hóa không đổi: mỗi chunk vẫn gắn 8 byte vị trí rồi mã hóa bằng khóa phiên. Người nhận ghi theo vị trí, nên nhận từ lane nào, theo thứ tự nào cũng đúng.

## Chạy test

```
go test -race ./src/multirelay/
go test ./src/croc/ -run MultiRelay
```

Kết quả đo thật bằng Docker nằm trong `demo/README.md`.

## Giới hạn hiện tại

- Mọi relay dùng chung mật khẩu relay. Relay phụ phải mở cổng theo cùng bố cục với relay chính (cổng điều khiển + 4 cổng dữ liệu liền nhau).
- Danh sách relay cố định lúc bắt đầu. Nếu một relay không kết nối được ngay từ đầu, cả chuyến báo lỗi rõ ràng.
- Chưa gửi trùng chunk cuối qua hai đường.
