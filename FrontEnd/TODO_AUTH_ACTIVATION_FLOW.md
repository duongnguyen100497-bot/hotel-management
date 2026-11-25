# Ghi chú tích hợp Frontend — Luồng Kích hoạt Tài khoản Nhân viên & Đặt lại Mật khẩu (Password Reset)

## 1. Vấn đề hiện tại trên Frontend
Hiện tại trong `FrontEnd/src/admin/routes/AdminRoutes.jsx` và `FrontEnd/src/customer/` mới chỉ có trang đăng nhập (`Login`) kèm modal yêu cầu quên mật khẩu (`ForgotPasswordModal`), nhưng **chưa có 2 trang đích (route) để người dùng/nhân viên nhập mật khẩu mới khi bấm vào đường link trong email**:

1. **Trang kích hoạt tài khoản nhân viên lần đầu:** `/admin/activate?token=<raw_token>`
2. **Trang đặt lại mật khẩu khi quên:** `/admin/reset-password?token=<raw_token>` (hoặc `/reset-password?token=<raw_token>` dùng chung cho cả khách hàng và nhân viên)

---

## 2. Hợp đồng giao tiếp với Backend (Phase 1 — `T1.3` & `T1.5`)

### 2.1. Link trong Email gửi từ Backend (qua SMTP / Mailpit `http://localhost:8025`)
Backend sử dụng biến cấu hình `FRONTEND_BASE_URL` (mặc định `http://localhost:5173`) để tạo link gửi trong email:
- **Email kích hoạt nhân viên (`identity.employee_activation_requested`):**
  - URL: `${FRONTEND_BASE_URL}/admin/activate?token=<base64url_32byte_token>`
  - Thời hạn hiệu lực: **24 giờ**, chỉ sử dụng **1 lần duy nhất**.
- **Email đặt lại mật khẩu (`identity.password_reset_requested`):**
  - URL: `${FRONTEND_BASE_URL}/admin/reset-password?token=<base64url_32byte_token>`
  - Thời hạn hiệu lực: **30 phút**, chỉ sử dụng **1 lần duy nhất**.

*(Lưu ý bảo mật ở Backend: trong DB bảng `activation_tokens` và `password_reset_tokens` chỉ lưu SHA-256 hash; trong bảng `outbox_events` payload chứa token được mã hóa AES-256-GCM trước khi worker gửi SMTP).*

### 2.2. Trang Kích hoạt Tài khoản Nhân viên (`/admin/activate`)
- **UI cần có:**
  - Đọc query param `token` từ URL (`useSearchParams()`). Nếu thiếu `token` → hiển thị thông báo link không hợp lệ.
  - Form gồm 2 trường:
    - `Mật khẩu mới` (`password`)
    - `Xác nhận mật khẩu mới` (`confirmPassword`)
  - Quy tắc validate phía client: tối thiểu **8 ký tự**, bao gồm **ít nhất 1 chữ cái và 1 chữ số**.
- **Gọi API khi submit:**
  - Endpoint: `POST /api/v1/auth/activate` (public)
  - Request Body:
    ```json
    {
      "token": "<token_từ_query_string>",
      "password": "<mật_khẩu_mới>"
    }
    ```
  - Response thành công (`200 OK`):
    - Trả về `{ "accessToken": "...", "expiresIn": 900, "user": { ... } }` và tự động set cookie `HttpOnly` cho refresh token.
    - Frontend có thể lưu session và điều hướng thẳng vào `/admin/dashboard` (hoặc chuyển về `/admin/login` báo kích hoạt thành công).
  - Response lỗi (`401` / `422`):
    - Hiển thị: *"Link kích hoạt không hợp lệ hoặc đã hết hạn. Vui lòng liên hệ Quản trị viên để được gửi lại email kích hoạt (`POST /api/v1/admin/employees/{id}/resend-activation`)."*

### 2.3. Trang Đặt lại Mật khẩu (`/admin/reset-password`)
- **UI cần có:**
  - Đọc query param `token` từ URL.
  - Form gồm 2 trường `Mật khẩu mới` và `Xác nhận mật khẩu mới` (cùng quy tắc tối thiểu 8 ký tự gồm chữ và số).
- **Gọi API khi submit:**
  - Endpoint: `POST /api/v1/auth/password-reset-confirm` (public)
  - Request Body:
    ```json
    {
      "token": "<token_từ_query_string>",
      "password": "<mật_khẩu_mới>"
    }
    ```
  - Response thành công (`200 OK` / `204 No Content`):
    - Toàn bộ phiên đăng nhập cũ của tài khoản đã bị thu hồi. Điều hướng người dùng về trang đăng nhập kèm thông báo *"Đặt lại mật khẩu thành công. Vui lòng đăng nhập bằng mật khẩu mới."*
  - Response lỗi (`401` / `422`):
    - Hiển thị: *"Link đặt lại mật khẩu không hợp lệ hoặc đã hết hạn. Vui lòng yêu cầu gửi lại email quên mật khẩu."*

---

## 3. Checklist khi implement trên nhánh `frontend`
- [ ] Thêm constant route `ACTIVATE: '/admin/activate'` và `RESET_PASSWORD: '/admin/reset-password'` vào `FrontEnd/src/admin/constants/routes.js`.
- [ ] Tạo component `FrontEnd/src/admin/pages/ActivateAccount/index.jsx` và `FrontEnd/src/admin/pages/ResetPassword/index.jsx`.
- [ ] Khai báo 2 public `<Route>` ngoài `<RequireAuth />` trong `FrontEnd/src/admin/routes/AdminRoutes.jsx`.
- [ ] Nối `ForgotPasswordModal` trong `FrontEnd/src/admin/pages/Login/index.jsx` gọi `POST /api/v1/auth/password-reset-requests` với `{ "email": "..." }`.
- [ ] Trong trang Quản lý nhân viên (`FrontEnd/src/admin/pages/Employees/`), bỏ trường nhập mật khẩu khi tạo nhân viên mới và thêm nút **"Gửi lại email kích hoạt"** (`POST /api/v1/admin/employees/{id}/resend-activation`) cho nhân viên có trạng thái `pending_activation`.
