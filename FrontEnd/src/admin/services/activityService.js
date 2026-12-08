import api from '../../shared/services/api.js';

const ACTION_LABELS = {
  // Booking & Holds
  'booking.created': { type: 'booking', label: 'Tạo đặt phòng mới' },
  'booking.group_created': { type: 'booking', label: 'Tạo đặt phòng nhóm' },
  'booking.confirmed': { type: 'booking', label: 'Xác nhận đặt phòng' },
  'booking.cancelled': { type: 'booking', label: 'Hủy đặt phòng' },
  'booking.expired': { type: 'booking', label: 'Đặt phòng hết hạn giữ chỗ' },
  'booking.hold_expired': { type: 'booking', label: 'Hết hạn giữ phòng tạm' },

  // StayOps & Invoices
  'stayops.checked_in': { type: 'checkin', label: 'Nhận phòng (Check-in)' },
  'stayops.checked_out': { type: 'checkout', label: 'Trả phòng (Check-out) & phát hành hóa đơn' },
  'stayops.service_added': { type: 'room', label: 'Ghi nhận dịch vụ lưu trú' },
  'stayops.service_consumption_added': { type: 'room', label: 'Ghi nhận dịch vụ lưu trú' },
  'stayops.invoice_payment_recorded': { type: 'payment', label: 'Ghi nhận thanh toán hóa đơn tại quầy' },

  // Wallet, Payment Intents & SePay
  'wallet.manual_deposit': { type: 'payment', label: 'Nạp tiền vào ví khách hàng' },
  'wallet.withdrawal_demo': { type: 'payment', label: 'Khách hàng rút tiền ví (Demo)' },
  'wallet.topup_intent_created': { type: 'payment', label: 'Tạo lệnh nạp ví qua SePay' },
  'wallet.topup_intent_cancelled': { type: 'payment', label: 'Hủy lệnh nạp ví SePay' },
  'payment_intent.created': { type: 'payment', label: 'Tạo yêu cầu thanh toán' },
  'payment_intent.cancelled': { type: 'payment', label: 'Hủy yêu cầu thanh toán' },
  'payment_intent.paid_wallet_only': { type: 'payment', label: 'Thanh toán đặt phòng bằng ví' },
  'payment.intent_paid': { type: 'payment', label: 'Thanh toán đặt phòng hoàn tất' },
  'payment.refund_created': { type: 'payment', label: 'Hoàn tiền về ví khách hàng' },
  'payment.refund_credited': { type: 'payment', label: 'Hoàn tiền về ví khách hàng' },
  'payment.bank_receipt_reconciled': { type: 'payment', label: 'Đối soát giao dịch ngân hàng SePay' },
  'bank_receipt.reconciled': { type: 'payment', label: 'Đối soát giao dịch ngân hàng SePay' },
  'sepay.receipt_matched': { type: 'payment', label: 'Khớp giao dịch chuyển khoản SePay' },
  'sepay.topup_credited': { type: 'payment', label: 'Cộng ví tự động từ SePay' },
  'sepay.late_transfer_credited': { type: 'payment', label: 'Cộng ví từ chuyển khoản SePay trễ' },
  'sepay.receipt_unmatched': { type: 'payment', label: 'Giao dịch SePay chưa khớp lệnh' },
  'sepay.receipt_rejected': { type: 'payment', label: 'Từ chối giao dịch SePay không hợp lệ' },

  // Property (Rooms, Room Types, Services, Settings)
  'room.status_changed': { type: 'room', label: 'Cập nhật trạng thái phòng' },
  'property.room_state_changed': { type: 'room', label: 'Cập nhật trạng thái phòng' },
  'property.room_created': { type: 'room', label: 'Thêm phòng mới' },
  'property.room_updated': { type: 'room', label: 'Cập nhật thông tin phòng' },
  'property.room_archived': { type: 'room', label: 'Lưu trữ phòng' },
  'property.room_type_created': { type: 'room', label: 'Tạo hạng phòng mới' },
  'property.room_type_updated': { type: 'room', label: 'Cập nhật hạng phòng' },
  'property.service_created': { type: 'room', label: 'Thêm dịch vụ mới' },
  'property.service_updated': { type: 'room', label: 'Cập nhật dịch vụ' },
  'property.service_deactivated': { type: 'room', label: 'Ngừng cung cấp dịch vụ' },
  'property.hotel_settings_updated': { type: 'room', label: 'Cập nhật cấu hình khách sạn' },

  // Identity & Auth
  'identity.customer_registered': { type: 'booking', label: 'Khách hàng đăng ký tài khoản mới' },
  'identity.account_activated': { type: 'room', label: 'Kích hoạt tài khoản nhân viên' },
  'identity.bootstrap_root_admin': { type: 'room', label: 'Khởi tạo quản trị viên hệ thống' },
  'identity.password_changed': { type: 'room', label: 'Đổi mật khẩu tài khoản' },
  'identity.password_reset_requested': { type: 'room', label: 'Yêu cầu đặt lại mật khẩu' },
  'identity.password_reset_confirmed': { type: 'room', label: 'Đặt lại mật khẩu thành công' },
  'identity.session_revoked': { type: 'room', label: 'Thu hồi phiên đăng nhập' },
  'identity.refresh_token_reuse_detected': { type: 'room', label: 'Cảnh báo tái sử dụng refresh token' },

  // People (Customers & Employees)
  'people.customer_created': { type: 'booking', label: 'Tạo hồ sơ khách hàng mới' },
  'people.customer_updated': { type: 'booking', label: 'Cập nhật thông tin khách hàng' },
  'people.customer_archived': { type: 'booking', label: 'Lưu trữ hồ sơ khách hàng' },
  'people.employee_created': { type: 'room', label: 'Tạo tài khoản nhân viên mới' },
  'employee.created': { type: 'room', label: 'Tạo tài khoản nhân viên mới' },
  'people.employee_updated': { type: 'room', label: 'Cập nhật thông tin nhân viên' },
  'people.employee_deactivated': { type: 'room', label: 'Khóa tài khoản nhân viên' },
  'people.employee_activation_resent': { type: 'room', label: 'Gửi lại email kích hoạt nhân viên' },

  // Pricing, Promotions, RBAC, Media, Reporting
  'pricing.vat_rate_created': { type: 'payment', label: 'Tạo mức thuế VAT mới' },
  'pricing.vat_rate_updated': { type: 'payment', label: 'Cập nhật mức thuế VAT' },
  'pricing.vat_rate_deactivated': { type: 'payment', label: 'Ngừng áp dụng mức thuế VAT' },
  'promotion.created': { type: 'booking', label: 'Tạo mã khuyến mãi mới' },
  'promotion.updated': { type: 'booking', label: 'Cập nhật mã khuyến mãi' },
  'promotion.disabled': { type: 'booking', label: 'Tắt mã khuyến mãi' },
  'rbac.role_created': { type: 'room', label: 'Tạo vai trò phân quyền mới' },
  'rbac.role_updated': { type: 'room', label: 'Cập nhật vai trò phân quyền' },
  'rbac.role_archived': { type: 'room', label: 'Lưu trữ vai trò phân quyền' },
  'rbac.role_permissions_updated': { type: 'room', label: 'Cập nhật quyền của vai trò' },
  'rbac.permission_created': { type: 'room', label: 'Tạo quyền hạn mới' },
  'rbac.permission_updated': { type: 'room', label: 'Cập nhật quyền hạn' },
  'rbac.user_roles_updated': { type: 'room', label: 'Cập nhật vai trò người dùng' },
  'media.upload_requested': { type: 'room', label: 'Yêu cầu tải lên hình ảnh' },
  'media.upload_completed': { type: 'room', label: 'Tải lên hình ảnh hoàn tất' },
  'media.linked': { type: 'room', label: 'Gắn hình ảnh vào danh mục' },
  'media.link_updated': { type: 'room', label: 'Cập nhật thứ tự/liên kết hình ảnh' },
  'media.delete_requested': { type: 'room', label: 'Xóa hình ảnh' },
  'reporting.export_generated': { type: 'room', label: 'Xuất báo cáo doanh thu/vận hành' },
};

function mapAuditEvent(ev) {
  const action = ev.action || '';
  const meta = ACTION_LABELS[action];
  let type = meta?.type || 'room';
  if (!meta) {
    if (action.includes('check_in')) type = 'checkin';
    else if (action.includes('check_out')) type = 'checkout';
    else if (action.includes('booking')) type = 'booking';
    else if (action.includes('payment') || action.includes('wallet') || action.includes('refund') || action.includes('invoice')) type = 'payment';
  }
  const ref = ev.resourceId ? ` (${String(ev.resourceId).slice(0, 8)}…)` : '';
  return {
    id: ev.id,
    type,
    action,
    resourceType: ev.resourceType,
    resourceId: ev.resourceId,
    message: meta ? `${meta.label}${ref}` : `${action}${ref}`,
    time: ev.occurredAt || ev.createdAt || new Date().toISOString(),
  };
}

const activityService = {
  async listAuditEvents({ action, resourceType, from, to, cursor, limit = 20 } = {}) {
    const params = { limit };
    if (action) params.action = action;
    if (resourceType) params.resourceType = resourceType;
    if (from) params.from = from;
    if (to) params.to = to;
    if (cursor) params.cursor = cursor;

    const { data } = await api.get('/audit-events', { params });
    return {
      data: (data?.data || []).map(mapAuditEvent),
      page: data?.page || { limit, nextCursor: null },
    };
  },

  async getRecent(limit = 8) {
    try {
      const res = await activityService.listAuditEvents({ limit });
      return res.data;
    } catch {
      return [];
    }
  },
};

export default activityService;
