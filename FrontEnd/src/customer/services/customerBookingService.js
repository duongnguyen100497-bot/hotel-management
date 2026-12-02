import bookingService from '../../shared/services/bookingService.js';
import walletService from '../../shared/services/walletService.js';
import customerRoomService from './customerRoomService.js';
import api, { createIdempotencyKey } from '../../shared/services/api.js';
import { parseMoney } from '../../shared/utils/formatters.js';
import { NATIONALITY_OPTIONS } from '../../shared/utils/constants.js';
import { firstError, isEmail, isPhone, minLength, required } from '../../shared/utils/validators.js';

export const PAYMENT_MODES = {
  wallet: {
    key: 'wallet',
    label: 'Thanh toán bằng Ví của tôi',
    hint: 'Trừ trực tiếp 100% số dư khả dụng trong ví và xác nhận đặt phòng ngay lập tức.',
  },
  sepay: {
    key: 'sepay',
    label: 'Chuyển khoản ngân hàng (SePay)',
    hint: 'Tạo mã tham chiếu HMS duy nhất; sau khi chuyển khoản đúng số tiền, hệ thống tự động xác nhận.',
  },
  split: {
    key: 'split',
    label: 'Kết hợp Ví + Chuyển khoản SePay',
    hint: 'Tạm giữ một phần từ ví của bạn và chuyển khoản phần còn lại qua SePay.',
  },
};

export const SPECIAL_REQUEST_MAX = 500;

export function toNationalityCode(value) {
  if (!value) return 'VN';
  const found = NATIONALITY_OPTIONS.find((n) => n.value === value || n.label === value);
  if (found) return found.value;
  return String(value).trim().toUpperCase().slice(0, 8) || 'VN';
}

export function validateGuest(v) {
  const errors = {};
  const set = (k, msg) => msg && (errors[k] = msg);
  set('fullName', firstError(required(v.fullName, 'Họ và tên'), minLength(v.fullName, 2, 'Họ và tên')));
  set('email', firstError(required(v.email, 'Email'), isEmail(v.email)));
  set('phone', firstError(required(v.phone, 'Số điện thoại'), isPhone(v.phone)));
  set('nationality', required(v.nationality, 'Quốc tịch'));
  if ((v.request || '').length > SPECIAL_REQUEST_MAX) errors.request = `Tối đa ${SPECIAL_REQUEST_MAX} ký tự`;
  return errors;
}

const customerBookingService = {
  async quote({ roomTypeId, rooms = 1, checkIn, checkOut, adults = 2, children = 0 }) {
    return bookingService.quoteAvailability({
      checkIn,
      checkOut,
      items: [{ roomTypeId, roomCount: Number(rooms || 1) }],
      adults: Number(adults || 1),
      children: Number(children || 0),
    });
  },

  async listRoomAvailability({ roomTypeId, checkIn, checkOut }) {
    return bookingService.listRoomAvailability({ roomTypeId, checkIn, checkOut });
  },

  async createHold({ roomTypeId, rooms = 1, roomIds = [], checkIn, checkOut, adults = 2, children = 0 }) {
    const item = { roomTypeId, roomCount: Number(rooms || 1) };
    if (Array.isArray(roomIds) && roomIds.length > 0) {
      item.roomIds = roomIds;
      item.roomCount = roomIds.length;
    }
    return bookingService.createHold({
      checkIn,
      checkOut,
      items: [item],
      adults: Number(adults || 1),
      children: Number(children || 0),
    });
  },

  async releaseHold(holdId, holdToken) {
    return bookingService.releaseHold(holdId, holdToken);
  },

  // Chuyển đổi hold (đơn hoặc nhóm) thành booking thật trên Backend.
  async submitBookingFromHold({ hold, guest, search, idempotencyKey = createIdempotencyKey() }) {
    const guestErrors = validateGuest(guest);
    if (Object.keys(guestErrors).length) {
      throw Object.assign(new Error('Thông tin khách hàng chưa hợp lệ'), { fields: guestErrors });
    }

    const representativeGuest = {
      fullName: guest.fullName.trim(),
      phone: guest.phone.replace(/[\s.-]/g, '').trim(),
      email: guest.email.trim().toLowerCase(),
      nationalityCode: toNationalityCode(guest.nationality),
      specialRequest: (guest.request || '').trim(),
    };

    if (hold.holdMode === 'group' && hold.groupHoldId) {
      const group = await bookingService.createGroup(
        {
          groupHoldId: hold.groupHoldId,
          holdToken: hold.holdToken,
          adults: Number(search.adults || 1),
          children: Number(search.children || 0),
          specialRequest: (guest.request || '').trim(),
          representativeGuest,
        },
        idempotencyKey,
      );
      return {
        mode: 'group',
        group,
        bookings: group.bookings || [],
        referenceCode: group.referenceCode,
        totalAmount: group.totalAmount,
        bookingGroupId: group.id,
        bookingId: null,
      };
    }

    const booking = await bookingService.create(
      {
        holdId: hold.holdId,
        holdToken: hold.holdToken,
        adults: Number(search.adults || 1),
        children: Number(search.children || 0),
        specialRequest: (guest.request || '').trim(),
        representativeGuest,
      },
      idempotencyKey,
    );
    return {
      mode: 'individual',
      group: null,
      bookings: [booking],
      referenceCode: booking.referenceCode,
      totalAmount: booking.totalAmount,
      bookingGroupId: null,
      bookingId: booking.id,
    };
  },

  async getActivePaymentIntent({ bookingId, bookingGroupId }) {
    return walletService.getActivePaymentIntent({ bookingId, bookingGroupId });
  },

  async getPaymentIntent(intentId) {
    return walletService.getPaymentIntent(intentId);
  },

  async createPaymentIntent({ bookingId, bookingGroupId, walletAmount = 0 }, idempotencyKey = createIdempotencyKey()) {
    return walletService.createPaymentIntent({ bookingId, bookingGroupId, walletAmount }, idempotencyKey);
  },

  async cancelPaymentIntent(intentId) {
    return walletService.cancelPaymentIntent(intentId);
  },

  async applyRoomPromotion({ bookingId, bookingGroupId, code }) {
    const url = bookingGroupId
      ? `/booking-groups/${encodeURIComponent(bookingGroupId)}/promotion`
      : `/bookings/${encodeURIComponent(bookingId)}/promotion`;
    const { data } = await api.post(url, { code: String(code || '').trim().toUpperCase() });
    const res = data?.data || data;
    return {
      ...res,
      originalSubtotal: parseMoney(res?.originalSubtotal),
      discountAmount: parseMoney(res?.discountAmount),
      subtotalAfter: parseMoney(res?.subtotalAfter),
      vatAfter: parseMoney(res?.vatAfter),
      totalAfter: parseMoney(res?.totalAfter),
    };
  },

  async removeRoomPromotion({ bookingId, bookingGroupId }) {
    const url = bookingGroupId
      ? `/booking-groups/${encodeURIComponent(bookingGroupId)}/promotion`
      : `/bookings/${encodeURIComponent(bookingId)}/promotion`;
    const { data } = await api.delete(url);
    return data?.data || data;
  },

  async confirmFreeBooking({ bookingId, bookingGroupId }) {
    const url = bookingGroupId
      ? `/booking-groups/${encodeURIComponent(bookingGroupId)}/confirm-free`
      : `/bookings/${encodeURIComponent(bookingId)}/confirm-free`;
    const { data } = await api.post(url);
    return data?.data || data;
  },

  async getBookingStatus({ bookingId, bookingGroupId }) {
    if (bookingGroupId) {
      const group = await bookingService.getGroup(bookingGroupId);
      return { status: group.status, group, bookings: group.bookings || [] };
    }
    const booking = await bookingService.getById(bookingId);
    return { status: booking.status, group: null, bookings: [booking] };
  },

  async listMine() {
    const [bookings, roomTypes] = await Promise.all([
      bookingService.listMine({ limit: 100 }),
      customerRoomService.searchRoomTypes().catch(() => []),
    ]);
    const rtMap = new Map(roomTypes.map((rt) => [rt.roomTypeId, rt]));
    return bookings.map((b) => {
      const rt = rtMap.get(b.roomTypeId);
      return {
        ...b,
        roomTypeName: rt?.name || b.roomType || 'Hạng phòng',
        roomTypeCode: rt?.code || '',
        roomImage: rt?.images?.[0] || '',
      };
    });
  },

  async cancelMine(bookingId, reason = 'Khách hàng tự hủy trên website') {
    return bookingService.cancel(bookingId, reason);
  },
};

export default customerBookingService;
