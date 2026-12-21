import api from './api.js';
import { parseMoney } from '../utils/formatters.js';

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
  async listRoomTypes(params = {}) {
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

  async getAllWithTypes(params = {}) {
    const [roomsRes, roomTypes] = await Promise.all([
      api.get('/rooms', { params: { limit: 100, ...params } }),
      roomService.listRoomTypes().catch(() => []),
    ]);
    const typeMap = new Map(roomTypes.map((t) => [t.id, t]));
    const rooms = (roomsRes.data?.data || []).map((r) => normalizeRoom(r, typeMap));
    return { rooms, roomTypes };
  },

  async getAll(params = {}) {
    const { rooms } = await roomService.getAllWithTypes(params);
    return rooms;
  },

  async create(payload) {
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

  async getArchiveImpact(id) {
    const { data } = await api.get(`/rooms/${id}/archive-impact`);
    return data?.data || data;
  },

  async archive(id, version, { force = false, reason = '' } = {}) {
    const body = {};
    if (version !== undefined) body.version = version;
    if (force) body.force = true;
    if (reason && reason.trim()) body.reason = reason.trim();
    const { data } = await api.post(`/rooms/${id}/archive`, body);
    const room = normalizeRoom(data?.data || data);
    return {
      ...room,
      archiveMeta: data?.meta || { cancelledBookingsCount: 0, releasedHoldsCount: 0 },
    };
  },

  async remove(id, version) {
    return roomService.archive(id, version);
  },

  async markMaintenance(id, reason = 'Bảo trì định kỳ', version) {
    const body = { reason: reason.trim() || 'Bảo trì phòng' };
    if (version !== undefined) body.version = version;
    const { data } = await api.post(`/rooms/${id}/maintenance`, body);
    return normalizeRoom(data?.data || data);
  },

  async markReady(id, reason = '', version) {
    const body = {};
    if (reason.trim()) body.reason = reason.trim();
    if (version !== undefined) body.version = version;
    const { data } = await api.post(`/rooms/${id}/ready`, body);
    return normalizeRoom(data?.data || data);
  },

  async getStateHistory(id, limit = 20) {
    const { data } = await api.get(`/rooms/${id}/state-history`, { params: { limit } });
    return data?.data || [];
  },
};

export default roomService;
