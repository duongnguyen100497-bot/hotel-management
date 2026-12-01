import api, { USE_MOCK } from '../../shared/services/api.js';
import { createMockService } from '../../shared/services/createMockService.js';
import { seedActivities } from '../../shared/services/mockData.js';

const mockBase = createMockService({
  prefix: 'AC',
  pad: 3,
  initial: seedActivities,
  sortBy: (a, b) => b.time.localeCompare(a.time),
});

const ACTION_LABELS = {
  'booking.created': { type: 'booking', label: 'Tạo đặt phòng mới' },
  'booking.confirmed': { type: 'booking', label: 'Xác nhận đặt phòng' },
  'booking.cancelled': { type: 'booking', label: 'Hủy đặt phòng' },
  'booking.expired': { type: 'booking', label: 'Đặt phòng hết hạn giữ chỗ' },
  'stayops.checked_in': { type: 'checkin', label: 'Nhận phòng (Check-in)' },
  'stayops.checked_out': { type: 'checkout', label: 'Trả phòng (Check-out) & phát hành hóa đơn' },
  'stayops.service_added': { type: 'room', label: 'Ghi nhận dịch vụ lưu trú' },
  'stayops.invoice_payment_recorded': { type: 'payment', label: 'Ghi nhận thanh toán hóa đơn tại quầy' },
  'wallet.manual_deposit': { type: 'payment', label: 'Nạp tiền vào ví khách hàng' },
  'wallet.withdrawal_demo': { type: 'payment', label: 'Khách hàng rút tiền ví (Demo)' },
  'payment.intent_paid': { type: 'payment', label: 'Thanh toán đặt phòng hoàn tất' },
  'payment.refund_created': { type: 'payment', label: 'Hoàn tiền về ví khách hàng' },
  'payment.bank_receipt_reconciled': { type: 'payment', label: 'Đối soát giao dịch ngân hàng SePay' },
  'room.status_changed': { type: 'room', label: 'Cập nhật trạng thái phòng' },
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
    if (USE_MOCK) {
      const all = await mockBase.getAll();
      return { data: all.slice(0, limit), page: { limit, nextCursor: null } };
    }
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
    if (USE_MOCK) {
      const all = await mockBase.getAll();
      return all.slice(0, limit);
    }
    try {
      const res = await this.listAuditEvents({ limit });
      return res.data;
    } catch {
      return [];
    }
  },

  log(type, message) {
    if (!USE_MOCK) return null;
    return mockBase.insertSync({ type, message, time: new Date().toISOString() });
  },
};

export default activityService;
