import api, { createIdempotencyKey, withIdempotencyKey } from './api.js';
import { parseMoney } from '../utils/formatters.js';

export function mapBackendBooking(b) {
  if (!b) return null;
  const guest = b.representativeGuest || null;
  const subtotalAmount = parseMoney(b.subtotalAmount);
  const vatAmount = parseMoney(b.vatAmount);
  const totalAmount = parseMoney(b.totalAmount);
  const nightlyRate = parseMoney(b.nightlyRateSnapshot);
  const adults = Number(b.adults || 0);
  const children = Number(b.children || 0);

  return {
    ...b,
    code: b.referenceCode || b.id,
    referenceCode: b.referenceCode || b.id,
    nightlyRateSnapshot: nightlyRate,
    vatRateSnapshot: parseMoney(b.vatRateSnapshot),
    subtotalAmount,
    vatAmount,
    totalAmount,
    // Alias tiện dụng cho các màn hình dùng chung
    total: totalAmount,
    grandTotal: totalAmount,
    guests: adults + children || 1,
    customerName: guest?.fullName || b.customerName || '—',
    phone: guest?.phone || b.phone || '—',
    contactEmail: guest?.email || b.contactEmail || '',
    nationalityCode: guest?.nationalityCode || '',
    note: b.specialRequest || guest?.specialRequest || '',
  };
}

export function mapBackendBookingGroup(g) {
  if (!g) return null;
  return {
    ...g,
    subtotalAmount: parseMoney(g.subtotalAmount),
    vatAmount: parseMoney(g.vatAmount),
    totalAmount: parseMoney(g.totalAmount),
    bookings: (g.bookings || []).map(mapBackendBooking),
  };
}

function buildGuestSnapshot(guest = {}) {
  const snapshot = {
    fullName: String(guest.fullName || '').trim(),
    phone: String(guest.phone || '').replace(/[\s.-]/g, '').trim(),
  };
  const email = String(guest.email || '').trim().toLowerCase();
  if (email) snapshot.email = email;
  const nat = String(guest.nationalityCode || '').trim().toUpperCase();
  if (nat && nat.length <= 8) snapshot.nationalityCode = nat;
  const req = String(guest.specialRequest || '').trim();
  if (req) snapshot.specialRequest = req;
  return snapshot;
}

const bookingService = {
  async quoteAvailability({ checkIn, checkOut, items, adults = 1, children = 0 }) {
    const payload = {
      checkIn,
      checkOut,
      items: (items || []).map((it) => ({
        roomTypeId: it.roomTypeId,
        roomCount: Number(it.roomCount || 1),
      })),
      adults: Number(adults || 1),
      children: Number(children || 0),
    };
    const { data } = await api.post('/availability/quote', payload);
    const quote = data?.data || data;
    return {
      ...quote,
      vatRate: parseMoney(quote?.vatRate),
      subtotalAmount: parseMoney(quote?.subtotalAmount),
      vatAmount: parseMoney(quote?.vatAmount),
      totalAmount: parseMoney(quote?.totalAmount),
      items: (quote?.items || []).map((it) => ({
        ...it,
        nightlyRate: parseMoney(it.nightlyRate),
        subtotalAmount: parseMoney(it.subtotalAmount),
        vatAmount: parseMoney(it.vatAmount),
        totalAmount: parseMoney(it.totalAmount),
      })),
    };
  },

  async listRoomAvailability({ roomTypeId, checkIn, checkOut }) {
    const { data } = await api.get('/availability/rooms', {
      params: { roomTypeId, checkIn, checkOut },
    });
    return data?.data || data;
  },

  async createHold({ customerId, checkIn, checkOut, items, adults = 1, children = 0 }) {
    const payload = {
      checkIn,
      checkOut,
      items: (items || []).map((it) => {
        const row = {
          roomTypeId: it.roomTypeId,
          roomCount: Number(it.roomCount || 1),
        };
        if (Array.isArray(it.roomIds) && it.roomIds.length > 0) {
          row.roomIds = it.roomIds;
        }
        return row;
      }),
      adults: Number(adults || 1),
      children: Number(children || 0),
    };
    if (customerId) payload.customerId = customerId;
    const { data } = await api.post('/holds', payload);
    const res = data?.data || data;
    return {
      ...res,
      quote: res?.quote
        ? {
            ...res.quote,
            vatRate: parseMoney(res.quote.vatRate),
            subtotalAmount: parseMoney(res.quote.subtotalAmount),
            vatAmount: parseMoney(res.quote.vatAmount),
            totalAmount: parseMoney(res.quote.totalAmount),
          }
        : null,
    };
  },

  async releaseHold(holdId, holdToken) {
    if (!holdId) return { released: false };
    const headers = holdToken ? { 'X-Hold-Token': holdToken } : undefined;
    const { data } = await api.delete(`/holds/${encodeURIComponent(holdId)}`, { headers });
    return data?.data || data;
  },

  async getAll({ status, customerId, bookingGroupId, limit = 100, cursor } = {}) {
    const params = { limit };
    if (status) params.status = status;
    if (customerId) params.customerId = customerId;
    if (bookingGroupId) params.bookingGroupId = bookingGroupId;
    if (cursor) params.cursor = cursor;

    const { data } = await api.get('/bookings', { params });
    return (data?.data || []).map(mapBackendBooking);
  },

  async getById(id) {
    const { data } = await api.get(`/bookings/${encodeURIComponent(id)}`);
    return mapBackendBooking(data?.data || data);
  },

  async getByCustomer(customerId) {
    return bookingService.getAll({ customerId, limit: 100 });
  },

  async create(input, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      adults: Number(input.adults ?? input.guests ?? 1),
      children: Number(input.children ?? 0),
      representativeGuest: buildGuestSnapshot(input.representativeGuest || {
        fullName: input.customerName,
        phone: input.phone,
        email: input.email,
        nationalityCode: input.nationalityCode,
        specialRequest: input.specialRequest || input.note,
      }),
    };
    if (input.customerId) payload.customerId = input.customerId;
    if (input.holdId) payload.holdId = input.holdId;
    if (input.holdToken) payload.holdToken = input.holdToken;
    if (input.roomTypeId) payload.roomTypeId = input.roomTypeId;
    if (input.roomId) payload.roomId = input.roomId;
    if (input.checkIn) payload.checkIn = input.checkIn;
    if (input.checkOut) payload.checkOut = input.checkOut;
    const reqNote = String(input.specialRequest ?? input.note ?? '').trim();
    if (reqNote) payload.specialRequest = reqNote;

    const { data } = await api.post('/bookings', payload, withIdempotencyKey(idempotencyKey));
    return mapBackendBooking(data?.data || data);
  },

  async createGroup(input, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      groupHoldId: input.groupHoldId,
      holdToken: input.holdToken,
      adults: Number(input.adults ?? 1),
      children: Number(input.children ?? 0),
      representativeGuest: buildGuestSnapshot(input.representativeGuest || {}),
    };
    if (input.customerId) payload.customerId = input.customerId;
    const reqNote = String(input.specialRequest || '').trim();
    if (reqNote) payload.specialRequest = reqNote;
    if (Array.isArray(input.roomGuests) && input.roomGuests.length > 0) {
      payload.roomGuests = input.roomGuests;
    }

    const { data } = await api.post('/booking-groups', payload, withIdempotencyKey(idempotencyKey));
    return mapBackendBookingGroup(data?.data || data);
  },

  async getGroup(groupId) {
    const { data } = await api.get(`/booking-groups/${encodeURIComponent(groupId)}`);
    return mapBackendBookingGroup(data?.data || data);
  },

  async listMine({ status, limit = 100, cursor } = {}) {
    const params = { limit };
    if (status) params.status = status;
    if (cursor) params.cursor = cursor;
    const { data } = await api.get('/me/bookings', { params });
    return (data?.data || []).map(mapBackendBooking);
  },

  async listMyGroups({ limit = 50, cursor } = {}) {
    const params = { limit };
    if (cursor) params.cursor = cursor;
    const { data } = await api.get('/me/booking-groups', { params });
    return (data?.data || []).map(mapBackendBookingGroup);
  },

  async confirm(id, reason = '') {
    const payload = reason ? { reason: String(reason).trim() } : {};
    const { data } = await api.post(`/bookings/${encodeURIComponent(id)}/confirm`, payload);
    return mapBackendBooking(data?.data || data);
  },

  async cancel(id, reason = '') {
    const payload = reason ? { reason: String(reason).trim() } : {};
    const { data } = await api.post(`/bookings/${encodeURIComponent(id)}/cancel`, payload);
    return mapBackendBooking(data?.data || data);
  },

  async batchCancel(bookingIds, reason = '') {
    const payload = { bookingIds };
    if (reason) payload.reason = String(reason).trim();
    const { data } = await api.post('/bookings/batch/cancel', payload);
    return (data?.data || []).map(mapBackendBooking);
  },
};

export default bookingService;
