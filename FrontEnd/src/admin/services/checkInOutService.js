import api, { USE_MOCK } from '../../shared/services/api.js';
import bookingService, { mapBackendBooking } from '../../shared/services/bookingService.js';
import roomService from '../../shared/services/roomService.js';
import { mapBackendInvoice } from '../../shared/services/invoiceService.js';
import { parseMoney } from '../../shared/utils/formatters.js';

const STAY_MAP_KEY = 'hms_booking_stay_map';

function readStayMap() {
  try {
    const raw = window.localStorage.getItem(STAY_MAP_KEY);
    return raw ? JSON.parse(raw) : {};
  } catch {
    return {};
  }
}

function writeStayMap(map) {
  try {
    window.localStorage.setItem(STAY_MAP_KEY, JSON.stringify(map));
  } catch {
    /* ignore */
  }
}

function mapServiceConsumption(item) {
  return {
    ...item,
    unitPriceSnapshot: parseMoney(item.unitPriceSnapshot),
    vatRateSnapshot: parseMoney(item.vatRateSnapshot),
    quantity: parseMoney(item.quantity),
    subtotalAmount: parseMoney(item.subtotalAmount),
    vatAmount: parseMoney(item.vatAmount),
    totalAmount: parseMoney(item.totalAmount),
  };
}

// Luồng nghiệp vụ StayOps: check-in, dịch vụ phát sinh trong thời gian lưu trú, check-out xuất hóa đơn, đánh dấu phòng sẵn sàng.
const checkInOutService = {
  getCachedStayId(bookingId) {
    if (!bookingId) return '';
    return readStayMap()[bookingId] || '';
  },

  setCachedStayId(bookingId, stayId) {
    if (!bookingId || !stayId) return;
    const map = readStayMap();
    map[bookingId] = stayId;
    writeStayMap(map);
  },

  clearCachedStayId(bookingId) {
    if (!bookingId) return;
    const map = readStayMap();
    delete map[bookingId];
    writeStayMap(map);
  },

  async checkIn(bookingId, note = '') {
    if (USE_MOCK) {
      return bookingService.update(bookingId, { status: 'Checked-in', checkInTime: new Date().toISOString() });
    }
    const payload = note ? { note: String(note).trim() } : {};
    const { data } = await api.post(`/bookings/${encodeURIComponent(bookingId)}/check-in`, payload);
    const res = data?.data || data;
    if (res?.stay?.id) {
      this.setCachedStayId(bookingId, res.stay.id);
    }
    return {
      stay: res?.stay || null,
      booking: mapBackendBooking(res?.booking),
      room: res?.room || null,
    };
  },

  async listStayServices(stayId) {
    const { data } = await api.get(`/stays/${encodeURIComponent(stayId)}/services`);
    const summary = data?.data || data;
    return {
      stayId: summary?.stayId || stayId,
      items: (summary?.items || []).map(mapServiceConsumption),
      subtotalAmount: parseMoney(summary?.subtotalAmount),
      vatAmount: parseMoney(summary?.vatAmount),
      totalAmount: parseMoney(summary?.totalAmount),
    };
  },

  async addStayService(stayId, { serviceId, quantity, consumedAt }) {
    const payload = {
      serviceId,
      quantity: Number(quantity),
    };
    if (consumedAt) payload.consumedAt = consumedAt;
    const { data } = await api.post(`/stays/${encodeURIComponent(stayId)}/services`, payload);
    return mapServiceConsumption(data?.data || data);
  },

  async checkOut(bookingId, { note = '', stayId = '', newServices = [] } = {}) {
    const effectiveStayId = stayId || this.getCachedStayId(bookingId);
    if (effectiveStayId && Array.isArray(newServices) && newServices.length > 0) {
      for (const svc of newServices) {
        if (svc.serviceId && Number(svc.quantity) > 0) {
          // eslint-disable-next-line no-await-in-loop
          await this.addStayService(effectiveStayId, {
            serviceId: svc.serviceId,
            quantity: Number(svc.quantity),
          });
        }
      }
    }

    const payload = note ? { note: String(note).trim() } : {};
    const { data } = await api.post(`/bookings/${encodeURIComponent(bookingId)}/check-out`, payload);
    const res = data?.data || data;
    this.clearCachedStayId(bookingId);
    return {
      stay: res?.stay || null,
      booking: mapBackendBooking(res?.booking),
      room: res?.room || null,
      invoice: mapBackendInvoice(res?.invoice),
      lines: res?.lines || [],
    };
  },

  async markRoomReady(roomId, reason = 'Hoàn tất dọn phòng') {
    return roomService.markReady(roomId, reason);
  },
};

export default checkInOutService;
