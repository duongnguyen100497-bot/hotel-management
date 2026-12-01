import api from '../../shared/services/api.js';
import { mapBackendBooking } from '../../shared/services/bookingService.js';
import roomService from '../../shared/services/roomService.js';
import { mapBackendInvoice } from '../../shared/services/invoiceService.js';
import { parseMoney } from '../../shared/utils/formatters.js';

function mapServiceConsumption(item) {
  return {
    ...item,
    quantity: parseMoney(item.quantity),
    unitPriceSnapshot: parseMoney(item.unitPriceSnapshot),
    vatRateSnapshot: parseMoney(item.vatRateSnapshot),
    subtotalAmount: parseMoney(item.subtotalAmount),
    vatAmount: parseMoney(item.vatAmount),
    totalAmount: parseMoney(item.totalAmount),
  };
}

const checkInOutService = {
  async checkIn(bookingId, note = '') {
    const payload = note ? { note: String(note).trim() } : {};
    const { data } = await api.post(`/bookings/${encodeURIComponent(bookingId)}/check-in`, payload);
    const res = data?.data || data;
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
    if (stayId && Array.isArray(newServices) && newServices.length > 0) {
      for (const svc of newServices) {
        if (svc.serviceId && Number(svc.quantity) > 0) {
          // eslint-disable-next-line no-await-in-loop
          await checkInOutService.addStayService(stayId, {
            serviceId: svc.serviceId,
            quantity: Number(svc.quantity),
          });
        }
      }
    }

    const payload = note ? { note: String(note).trim() } : {};
    const { data } = await api.post(`/bookings/${encodeURIComponent(bookingId)}/check-out`, payload);
    const res = data?.data || data;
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
