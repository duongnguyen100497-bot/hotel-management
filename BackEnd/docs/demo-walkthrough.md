# Hướng Dẫn Demo & Kiểm Thử E2E Hệ Thống Quản Lý Khách Sạn (BackEnd)

Tài liệu này hướng dẫn từng bước khởi chạy hạ tầng local, nạp dữ liệu mẫu idempotent và trình diễn trọn vẹn **7 luồng nghiệp vụ chính** trên API thật (PostgreSQL 16, Redis 7, MinIO, Mailpit — không có mock).

---

## 0. Chuẩn bị môi trường & Seed dữ liệu Demo

```bash
cd BackEnd
cp -n .env.example .env

# 1. Khởi chạy 4 container hạ tầng (PostgreSQL, Redis, MinIO, Mailpit)
make up

# 2. Chạy toàn bộ migration (000001 -> 000012)
make migrate-up

# 3. Bootstrap Root Admin (mặc định admin@hotel.local / AdminPass123!)
make bootstrap

# 4. Nạp dữ liệu demo (idempotent — chạy nhiều lần không tạo trùng)
make seed-demo

# 5. Chạy API server (lắng nghe tại http://localhost:8080)
make run
```

**Tài khoản mẫu sau khi chạy `make bootstrap` + `make seed-demo`:**
- **Root Admin:** `admin@hotel.local` / `AdminPass123!`
- **Quản lý (`hotel-manager`):** `manager@hotel.local` / `DemoUser123!`
- **Lễ tân (`front-desk`):** `receptionist@hotel.local` / `DemoUser123!`
- **Kế toán (`accounting`):** `accountant@hotel.local` / `DemoUser123!`
- **Khách hàng 1 (ví 5.000.000đ):** `customer1@example.com` / `DemoUser123!`
- **Khách hàng 2 (ví 3.000.000đ):** `customer2@example.com` / `DemoUser123!`
- **Mailpit UI (xem email kích hoạt / đặt phòng / hóa đơn):** `http://localhost:8025`
- **MinIO Console (xem ảnh phòng):** `http://localhost:9001`

Kiểm tra nhanh health & readiness:
```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/readyz
```

---

## Luồng 1 — Root Admin, Dynamic RBAC & Kích hoạt nhân viên qua Email (Mailpit)

```bash
# Đăng nhập Root Admin
ADMIN_TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"admin@hotel.local","password":"AdminPass123!"}' | jq -r '.accessToken')

# Xem danh sách quyền & role hệ thống
curl -s http://localhost:8080/api/v1/roles -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# Tạo nhân viên mới (không nhận mật khẩu -> gửi email kích hoạt qua Outbox -> Mailpit)
FRONT_DESK_ROLE_ID=$(curl -s http://localhost:8080/api/v1/roles \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq -r '.data[] | select(.code=="front-desk") | .id')

curl -s -X POST http://localhost:8080/api/v1/admin/employees \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d "{
    \"employeeCode\": \"EMP-DEMO-99\",
    \"fullName\": \"Lê Nhân Viên Mới\",
    \"phone\": \"0909123456\",
    \"email\": \"newstaff@hotel.local\",
    \"positionTitle\": \"Lễ tân ca tối\",
    \"roleIds\": [\"$FRONT_DESK_ROLE_ID\"]
  }" | jq
```
- Mở `http://localhost:8025` (Mailpit) để xem email kích hoạt chứa link & token.
- Kích hoạt tài khoản bằng `POST /api/v1/auth/activate` với `token` và mật khẩu mới.

---

## Luồng 2 — Cấu hình Hold TTL động, VAT & Upload ảnh phòng lên MinIO

```bash
# Xem cài đặt khách sạn hiện tại (lấy version)
curl -s http://localhost:8080/api/v1/hotel/settings \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# Cập nhật Hold TTL (lẻ 15p, nhóm 30p, hủy miễn phí 48h) kèm optimistic lock version
curl -s -X PUT http://localhost:8080/api/v1/hotel/settings \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Grand Saigon Hotel",
    "address": "1 Dong Khoi, District 1, HCMC",
    "phone": "+84-28-3823-0000",
    "email": "contact@hotel.local",
    "timezone": "Asia/Ho_Chi_Minh",
    "currency": "VND",
    "checkInTime": "14:00",
    "checkOutTime": "12:00",
    "individualHoldTtlMinutes": 15,
    "groupHoldTtlMinutes": 30,
    "freeCancelHours": 48,
    "version": 1
  }' | jq

# Xem mức VAT đang hoạt động
curl -s http://localhost:8080/api/v1/vat-rates \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# Yêu cầu presigned PUT URL upload ảnh phòng lên MinIO
curl -s -X POST http://localhost:8080/api/v1/media/uploads \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"contentType":"image/png","sizeBytes":1024}' | jq
```
- Upload file ảnh thật lên `uploadUrl` bằng `curl -X PUT --upload-file photo.png "<uploadUrl>"`, sau đó gọi `POST /api/v1/media/{id}/complete` (kiểm tra magic bytes + bitmap) và gắn vào loại phòng qua `POST /api/v1/room-types/{id}/media`.

---

## Luồng 3 — Giữ phòng nhóm qua Redis Lua & Tạo Group Booking

```bash
# Đăng nhập khách hàng 1
CUST_TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"customer1@example.com","password":"DemoUser123!"}' | jq -r '.accessToken')

# Tìm loại phòng trống công khai & lấy roomTypeId loại STD
STD_TYPE_ID=$(curl -s "http://localhost:8080/api/v1/catalog/room-types?checkIn=2026-12-20&checkOut=2026-12-22" \
  | jq -r '.data[] | select(.code=="STD") | .id')

# Tạo Group Hold cho 2 phòng STD (dùng chung TTL nhóm 30 phút trong Redis Lua)
HOLD_RESP=$(curl -s -X POST http://localhost:8080/api/v1/holds \
  -H "Authorization: Bearer $CUST_TOKEN" \
  -H "Content-Type: application/json" \
  -d "{
    \"checkIn\": \"2026-12-20\",
    \"checkOut\": \"2026-12-22\",
    \"adults\": 2,
    \"children\": 0,
    \"items\": [
      {\"roomTypeId\": \"$STD_TYPE_ID\", \"roomCount\": 2}
    ]
  }")
echo "$HOLD_RESP" | jq

# Chuyển Group Hold -> Group Booking (bắt buộc Idempotency-Key + representativeGuest)
GROUP_HOLD_ID=$(echo "$HOLD_RESP" | jq -r '.data.groupHoldId')
HOLD_TOKEN=$(echo "$HOLD_RESP" | jq -r '.data.holdToken')

GROUP_BOOKING=$(curl -s -X POST http://localhost:8080/api/v1/booking-groups \
  -H "Authorization: Bearer $CUST_TOKEN" \
  -H "Idempotency-Key: demo-group-booking-001" \
  -H "Content-Type: application/json" \
  -d "{
    \"groupHoldId\": \"$GROUP_HOLD_ID\",
    \"holdToken\": \"$HOLD_TOKEN\",
    \"adults\": 2,
    \"children\": 0,
    \"representativeGuest\": {
      \"fullName\": \"Phạm Minh Anh\",
      \"phone\": \"0902000001\",
      \"email\": \"customer1@example.com\"
    }
  }")
echo "$GROUP_BOOKING" | jq
GROUP_ID=$(echo "$GROUP_BOOKING" | jq -r '.data.id')
```

---

## Luồng 4 — Thanh toán tách (Ví + SePay Webhook), Dedupe, Chuyển trễ & Rút ví minh họa

```bash
# Tạo Payment Intent tách thanh toán cho cả Group (dùng 1.000.000đ từ ví + phần còn lại qua SePay)
PI_RESP=$(curl -s -X POST http://localhost:8080/api/v1/payment-intents \
  -H "Authorization: Bearer $CUST_TOKEN" \
  -H "Idempotency-Key: demo-pi-group-001" \
  -H "Content-Type: application/json" \
  -d "{
    \"bookingGroupId\": \"$GROUP_ID\",
    \"walletAmount\": \"1000000.00\"
  }")
echo "$PI_RESP" | jq

BANK_REF=$(echo "$PI_RESP" | jq -r '.intent.bankReference')
BANK_AMT=$(echo "$PI_RESP" | jq -r '.intent.bankAmount')

# Giả lập webhook SePay hợp lệ (khớp chính xác số tiền & mã HMS...)
./scripts/simulate-sepay.sh --scenario valid --reference "$BANK_REF" --amount "$BANK_AMT"

# Test chống trùng lặp webhook (cùng provider_tx_id -> không cộng/confirm 2 lần)
./scripts/simulate-sepay.sh --scenario duplicate --reference "$BANK_REF" --amount "$BANK_AMT"

# Test chuyển khoản lệch tiền -> vào danh sách unmatched để Kế toán đối soát
./scripts/simulate-sepay.sh --scenario mismatch --reference "$BANK_REF" --amount "100000"

# Test rút tiền ví minh họa (trừ số dư + ghi withdrawal_demo, không chuyển ngân hàng thật)
curl -s -X POST http://localhost:8080/api/v1/wallet/withdrawals \
  -H "Authorization: Bearer $CUST_TOKEN" \
  -H "Idempotency-Key: demo-withdraw-001" \
  -H "Content-Type: application/json" \
  -d '{"amount":"200000.00","note":"Rút tiền minh họa đồ án"}' | jq
```

---

## Luồng 5 — Hủy lẻ 1 phòng con (tự hoàn 100% về ví) & Hủy hàng loạt All-or-Nothing

```bash
CHILD_1_ID=$(echo "$GROUP_BOOKING" | jq -r '.data.bookings[0].id')
CHILD_2_ID=$(echo "$GROUP_BOOKING" | jq -r '.data.bookings[1].id')

# Hủy lẻ phòng con 1 -> phòng con 2 vẫn giữ nguyên confirmed; tiền phòng 1 tự hoàn 100% về ví
curl -s -X POST "http://localhost:8080/api/v1/bookings/$CHILD_1_ID/cancel" \
  -H "Authorization: Bearer $CUST_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"reason":"Giảm số lượng người đi cùng"}' | jq

# Kiểm tra số dư ví đã được hoàn tiền (refund_credited)
curl -s http://localhost:8080/api/v1/wallet -H "Authorization: Bearer $CUST_TOKEN" | jq
```

---

## Luồng 6 — Vận hành lưu trú: Check-in → Dịch vụ → Check-out nguyên tử → Thu quầy → Sẵn sàng phòng

```bash
# Đăng nhập Lễ tân
FD_TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"receptionist@hotel.local","password":"DemoUser123!"}' | jq -r '.accessToken')

# 1. Check-in phòng con 2 (phòng chuyển available -> occupied)
CHECKIN_RESP=$(curl -s -X POST "http://localhost:8080/api/v1/bookings/$CHILD_2_ID/check-in" \
  -H "Authorization: Bearer $FD_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"note":"Khách nhận phòng đúng giờ"}')
STAY_ID=$(echo "$CHECKIN_RESP" | jq -r '.data.stay.id')
ROOM_2_ID=$(echo "$CHECKIN_RESP" | jq -r '.data.room.id')

# 2. Ghi nhận dịch vụ phát sinh (chụp bất biến đơn giá + VAT hiện hành)
SVC_ID=$(curl -s http://localhost:8080/api/v1/services \
  -H "Authorization: Bearer $FD_TOKEN" | jq -r '.data[0].id')

curl -s -X POST "http://localhost:8080/api/v1/stays/$STAY_ID/services" \
  -H "Authorization: Bearer $FD_TOKEN" \
  -H "Content-Type: application/json" \
  -d "{\"serviceId\":\"$SVC_ID\",\"quantity\":\"2\"}" | jq

# 3. Check-out nguyên tử (sinh hóa đơn bất biến + phòng chuyển cleaning)
CHECKOUT_RESP=$(curl -s -X POST "http://localhost:8080/api/v1/bookings/$CHILD_2_ID/check-out" \
  -H "Authorization: Bearer $FD_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{}')
echo "$CHECKOUT_RESP" | jq
INV_ID=$(echo "$CHECKOUT_RESP" | jq -r '.data.invoice.id')
REM_DUE=$(echo "$CHECKOUT_RESP" | jq -r '.data.invoice.remainingDueAmount')

# 4. Thu phần thiếu tại quầy bằng tiền mặt
curl -s -X POST "http://localhost:8080/api/v1/invoices/$INV_ID/payments" \
  -H "Authorization: Bearer $FD_TOKEN" \
  -H "Idempotency-Key: demo-counter-pay-001" \
  -H "Content-Type: application/json" \
  -d "{\"method\":\"cash\",\"amount\":\"$REM_DUE\",\"note\":\"Thu tiền dịch vụ tại quầy\"}" | jq

# 5. Buồng phòng báo sẵn sàng đón khách mới (cleaning -> available)
curl -s -X POST "http://localhost:8080/api/v1/rooms/$ROOM_2_ID/ready" \
  -H "Authorization: Bearer $FD_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"reason":"Đã dọn sạch sẽ"}' | jq
```

---

## Luồng 7 — Báo cáo Thực tế (Công suất 19:00, Doanh thu ròng + CSV, Khách quay lại) & Audit Log

```bash
TODAY=$(date +%Y-%m-%d)
MONTH_START=$(date +%Y-%m-01)

# 1. Báo cáo công suất phòng 19:00 (loại trừ phòng maintenance khỏi mẫu số)
curl -s "http://localhost:8080/api/v1/reports/occupancy?period=daily&from=$MONTH_START&to=$TODAY" \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# 2. Báo cáo doanh thu thực thu ròng (payment_allocations + invoice_payments - refunds)
curl -s "http://localhost:8080/api/v1/reports/revenue?from=$MONTH_START&to=$TODAY&groupBy=day" \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# 3. Xuất file CSV (có UTF-8 BOM mở đẹp trên Excel)
curl -s -X POST http://localhost:8080/api/v1/reports/exports \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d "{\"reportType\":\"revenue\",\"from\":\"$MONTH_START\",\"to\":\"$TODAY\",\"groupBy\":\"day\"}" \
  -o revenue-report.csv && head -n 5 revenue-report.csv

# 4. Báo cáo khách hàng quay lại (1 group = 1 lần đặt, chỉ tính sự kiện đã thanh toán)
curl -s "http://localhost:8080/api/v1/reports/returning-customers?period=monthly&anchorDate=$TODAY" \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# 5. Tra cứu nhật ký kiểm toán (Audit Log đã redact PII/secret)
curl -s "http://localhost:8080/api/v1/audit-events?limit=10" \
  -H "Authorization: Bearer $ADMIN_TOKEN" | jq
```

---

## Chạy Kiểm Thử Tự Động Toàn Hệ Thống

```bash
cd BackEnd
go test -race -count=1 ./...
```
Bao gồm `internal/arch_test.go` (kiểm tra ranh giới modular monolith), toàn bộ unit/integration test các module (Phase 0–6), và `internal/e2e_test.go` chạy trọn vòng đời E2E trên PostgreSQL + Redis thật.
