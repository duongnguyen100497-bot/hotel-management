import api, { USE_MOCK } from './api.js';
import { createMockService } from './createMockService.js';
import { seedRooms } from './mockData.js';
import bookingService from './bookingService.js';
import { ACTIVE_BOOKING_STATUSES } from '../utils/constants.js';
import { parseMoney } from '../utils/formatters.js';

const mock = createMockService({
  initial: seedRooms,
  idFrom: (p) => p.code,
  unique: [{ field: 'code', message: 'Mã phòng đã tồn tại' }],
  sortBy: (a, b) => a.code.localeCompare(b.code),
});

function normalizeRoomType(rt) {
  if (!rt) return rt;
  return {
    ...rt,
    baseNightlyRateNum: parseMoney(rt.baseNightlyRate),
    areaSqmNum: rt.areaSqm != null ? parseMoney(rt.areaSqm) : null,
    amenities: Array.isArray(rt.amenities) ? rt.amenities : [],
    media: Array.isArray(rt.media) ? rt.media : [],
  };
}

function normalizeRoom(room, typeMap = null) {
  if (!room) return room;
  const rt = typeMap ? typeMap.get(room.roomTypeId) : null;
  const status = room.operationalStatus || room.status || 'available';
  return {
    ...room,
    status,
    operationalStatus: status,
    type: room.roomTypeName || rt?.name || room.roomTypeCode || '',
    price: rt ? parseMoney(rt.baseNightlyRate) : parseMoney(room.price),
    media: Array.isArray(room.media) ? room.media : [],
  };
}

const roomService = {
  internal: mock.internal,

  async listRoomTypes(params = {}) {
    if (USE_MOCK) return [];
    const { data } = await api.get('/room-types', { params: { limit: 100, ...params } });
    return (data?.data || []).map(normalizeRoomType);
  },

  async createRoomType(payload) {
    const body = {
      code: payload.code.trim().toUpperCase(),
      name: payload.name.trim(),
      baseNightlyRate: String(payload.baseNightlyRate),
      currency: (payload.currency || 'VND').trim().toUpperCase(),
      capacity: Number(payload.capacity),
      isBookable: payload.isBookable !== false,
    };
    if (payload.description?.trim()) body.description = payload.description.trim();
    if (payload.areaSqm !== undefined && payload.areaSqm !== '' && payload.areaSqm !== null) {
      body.areaSqm = String(payload.areaSqm);
    }
    if (payload.bedType?.trim()) body.bedType = payload.bedType.trim();
    if (Array.isArray(payload.amenities)) body.amenities = payload.amenities;

    const { data } = await api.post('/room-types', body);
    return normalizeRoomType(data?.data || data);
  },

  async updateRoomType(id, payload) {
    const body = {
      name: payload.name.trim(),
      description: (payload.description || '').trim(),
      baseNightlyRate: String(payload.baseNightlyRate),
      currency: (payload.currency || 'VND').trim().toUpperCase(),
      capacity: Number(payload.capacity),
      bedType: (payload.bedType || '').trim(),
      amenities: Array.isArray(payload.amenities) ? payload.amenities : [],
      isBookable: Boolean(payload.isBookable),
      version: payload.version,
    };
    if (payload.areaSqm !== undefined && payload.areaSqm !== '' && payload.areaSqm !== null) {
      body.areaSqm = String(payload.areaSqm);
    } else {
      body.clearAreaSqm = true;
    }

    const { data } = await api.patch(`/room-types/${id}`, body);
    return normalizeRoomType(data?.data || data);
  },

  async getAll(params = {}) {
    if (USE_MOCK) return mock.getAll();
    const [roomsRes, types] = await Promise.all([
      api.get('/rooms', { params: { limit: 100, ...params } }),
      this.listRoomTypes().catch(() => []),
    ]);
    const typeMap = new Map(types.map((t) => [t.id, t]));
    return (roomsRes.data?.data || []).map((r) => normalizeRoom(r, typeMap));
  },

  async create(payload) {
    if (USE_MOCK) return mock.create({ ...payload, code: payload.code.trim().toUpperCase() });
    const body = {
      code: payload.code.trim().toUpperCase(),
      name: payload.name.trim(),
      roomTypeId: payload.roomTypeId,
      floor: Number(payload.floor),
    };
    if (payload.capacity !== undefined && payload.capacity !== '') body.capacity = Number(payload.capacity);
    if (payload.description?.trim()) body.description = payload.description.trim();

    const { data } = await api.post('/rooms', body);
    return normalizeRoom(data?.data || data);
  },

  async update(id, payload) {
    if (USE_MOCK) return mock.update(id, payload);
    const body = {
      version: payload.version,
    };
    if (payload.code !== undefined) body.code = payload.code.trim().toUpperCase();
    if (payload.name !== undefined) body.name = payload.name.trim();
    if (payload.roomTypeId !== undefined) body.roomTypeId = payload.roomTypeId;
    if (payload.floor !== undefined) body.floor = Number(payload.floor);
    if (payload.capacity !== undefined) body.capacity = Number(payload.capacity);
    if (payload.description !== undefined) body.description = payload.description.trim();

    const { data } = await api.patch(`/rooms/${id}`, body);
    return normalizeRoom(data?.data || data);
  },

  async archive(id, version) {
    if (USE_MOCK) {
      const room = mock.internal.get().find((r) => r.id === id);
      if (room?.status === 'Occupied') throw new Error('Không thể xóa phòng đang có khách lưu trú');
      const hasActive = bookingService.internal
        .get()
        .some((b) => b.roomCode === id && ACTIVE_BOOKING_STATUSES.includes(b.status));
      if (hasActive) throw new Error('Phòng đang có đặt phòng chưa hoàn tất, không thể xóa');
      return mock.remove(id);
    }
    const body = version !== undefined ? { version } : {};
    const { data } = await api.post(`/rooms/${id}/archive`, body);
    return normalizeRoom(data?.data || data);
  },

  async remove(id, version) {
    return this.archive(id, version);
  },

  async markMaintenance(id, reason = 'Bảo trì định kỳ', version) {
    if (USE_MOCK) return mock.update(id, { status: 'Maintenance' });
    const body = { reason: reason.trim() || 'Bảo trì phòng' };
    if (version !== undefined) body.version = version;
    const { data } = await api.post(`/rooms/${id}/maintenance`, body);
    return normalizeRoom(data?.data || data);
  },

  async markReady(id, reason = '', version) {
    if (USE_MOCK) return mock.update(id, { status: 'Available' });
    const body = {};
    if (reason.trim()) body.reason = reason.trim();
    if (version !== undefined) body.version = version;
    const { data } = await api.post(`/rooms/${id}/ready`, body);
    return normalizeRoom(data?.data || data);
  },

  async getStateHistory(id, limit = 20) {
    if (USE_MOCK) return [];
    const { data } = await api.get(`/rooms/${id}/state-history`, { params: { limit } });
    return data?.data || [];
  },

  updateStatus(id, status) {
    return mock.update(id, { status });
  },

  setStatusSync(id, status) {
    mock.internal.set(mock.internal.get().map((r) => (r.id === id ? { ...r, status } : r)));
  },
};

export default roomService;
