import { BOOKING_POLICY } from '../data/bookingPolicy.js';
import { parseMoney } from '../../shared/utils/formatters.js';

const STATUS_META = {
  pending: { label: 'Chờ xác nhận', tone: 'warning' },
  confirmed: { label: 'Đã xác nhận', tone: 'accent' },
  checked_in: { label: 'Đang lưu trú', tone: 'success' },
  checked_out: { label: 'Hoàn thành', tone: 'muted' },
  cancelled: { label: 'Đã hủy', tone: 'danger' },
  expired: { label: 'Hết hạn giữ phòng', tone: 'muted' },
};

// Quy tắc nghiệp vụ phía khách hàng cho một booking (hỗ trợ cả enum canonical lowercase & alias cũ).
export const CUSTOMER_STATUS = {
  ...STATUS_META,
  Pending: STATUS_META.pending,
  Confirmed: STATUS_META.confirmed,
  'Checked-in': STATUS_META.checked_in,
  'Checked-out': STATUS_META.checked_out,
  Cancelled: STATUS_META.cancelled,
  Expired: STATUS_META.expired,
};

export const normalizeBookingStatus = (status) => {
  const s = String(status || '').toLowerCase().replace('-', '_');
  return STATUS_META[s] ? s : String(status || '').toLowerCase();
};

export const STATUS_TABS = [
  { key: 'all', label: 'Tất cả', match: () => true },
  { key: 'upcoming', label: 'Sắp tới', match: (b) => ['pending', 'confirmed'].includes(normalizeBookingStatus(b.status)) },
  { key: 'staying', label: 'Đang lưu trú', match: (b) => normalizeBookingStatus(b.status) === 'checked_in' },
  { key: 'done', label: 'Hoàn thành', match: (b) => normalizeBookingStatus(b.status) === 'checked_out' },
  { key: 'cancelled', label: 'Đã hủy / Hết hạn', match: (b) => ['cancelled', 'expired'].includes(normalizeBookingStatus(b.status)) },
];

// Mốc nhận phòng: ngày nhận + giờ nhận phòng của khách sạn (vd "14:00").
export function checkInMoment(booking, checkInTime = '14:00') {
  const timePart = /^\d{2}:\d{2}/.test(String(checkInTime || '')) ? String(checkInTime).slice(0, 5) : '14:00';
  return new Date(`${booking.checkIn}T${timePart}:00`);
}

// Kiểm tra khả năng hủy & điều kiện hoàn tiền 100% về ví theo freeCancelHours.
export function cancelEligibility(booking, checkInTime = '14:00', freeCancelHours = BOOKING_POLICY.freeCancelHours, now = new Date()) {
  const st = normalizeBookingStatus(booking.status);
  if (st !== 'pending' && st !== 'confirmed') {
    return {
      ok: false,
      freeRefund: false,
      reason: st === 'cancelled' ? 'Đặt phòng này đã được hủy.' : st === 'expired' ? 'Đặt phòng đã hết hạn giữ phòng.' : 'Chỉ hủy được đặt phòng chưa nhận phòng.',
    };
  }
  const hoursLeft = (checkInMoment(booking, checkInTime) - now) / 3600000;
  const freeHours = Number(freeCancelHours) || BOOKING_POLICY.freeCancelHours;
  const freeRefund = hoursLeft >= freeHours;
  return {
    ok: true,
    freeRefund,
    reason: freeRefund
      ? `Hủy trước ${freeHours} giờ nhận phòng — nếu đã thanh toán sẽ được hoàn 100% tự động về ví.`
      : `Đã trong vòng ${freeHours} giờ trước giờ nhận phòng — hủy lúc này sẽ không được hoàn tiền tự động về ví.`,
  };
}

// Số tiền khách phải trả cho booking.
export const bookingGrandTotal = (b) => parseMoney(b?.totalAmount ?? b?.grandTotal ?? b?.total ?? 0);
