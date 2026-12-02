// Chính sách đặt phòng mặc định (được ghi đè bởi GET /api/v1/hotel/settings khi có dữ liệu từ Backend).
// Lưu ý Hard Invariant #4: giá niêm yết chưa gồm VAT và KHÔNG có phí dịch vụ riêng.
export const BOOKING_POLICY = {
  vatRate: 0.1, // Thuế VAT mặc định 10% khi chưa tải quote từ Backend
  freeCancelHours: 24, // Hủy miễn phí mặc định 24 giờ trước giờ nhận phòng
  maxRoomsPerBooking: 5,
};

export const CHECK_RULES = [
  'Nhận phòng từ {checkIn}, trả phòng trước {checkOut}.',
  'Cần xuất trình CCCD/hộ chiếu khi nhận phòng.',
  'Nhận phòng sớm hoặc trả phòng muộn tùy theo tình trạng phòng, vui lòng liên hệ lễ tân.',
  'Khách sạn hỗ trợ gửi hành lý miễn phí.',
];

export const CANCEL_RULES = [
  'Hủy miễn phí (hoàn 100% về ví) khi thực hiện trước giờ nhận phòng theo quy định của khách sạn.',
  'Hủy sau thời hạn hủy miễn phí sẽ không được hoàn tiền tự động về ví.',
  'Đặt phòng đã nhận phòng không thể hủy trực tuyến.',
];
