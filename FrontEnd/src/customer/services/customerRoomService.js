import api, { USE_MOCK } from '../../shared/services/api.js';
import roomService from '../../shared/services/roomService.js';
import bookingService from '../../shared/services/bookingService.js';
import { ROOM_CATALOG } from '../data/roomCatalog.js';
import { ACTIVE_BOOKING_STATUSES } from '../../shared/utils/constants.js';
import { defaultSearch, totalGuests } from '../utils/bookingSearch.js';
import { parseMoney } from '../../shared/utils/formatters.js';

const FALLBACK_SPEC = {
  description: '',
  promoPercent: 0,
  area: null,
  bedType: '—',
  bedCount: 1,
  view: '',
  amenities: ['wifi', 'ac'],
  images: [],
  highlight: '',
};

const CODE_TO_FALLBACK_KEY = {
  STD: 'Standard',
  SUP: 'Superior',
  DLX: 'Deluxe',
  FAM: 'Family',
  STE: 'Suite',
};

export const typeSlug = (type) => String(type).toLowerCase();

export function isRoomAvailable(room, bookings, checkIn, checkOut) {
  if (room.status === 'Maintenance' || room.status === 'maintenance') return false;
  return !bookings.some(
    (b) =>
      b.roomCode === room.code &&
      ACTIVE_BOOKING_STATUSES.includes(b.status) &&
      b.checkIn < checkOut &&
      checkIn < b.checkOut,
  );
}

export function groupRoomTypes(rooms) {
  const byType = new Map();
  rooms.forEach((r) => {
    if (!byType.has(r.type)) byType.set(r.type, []);
    byType.get(r.type).push(r);
  });

  return [...byType.entries()]
    .map(([type, list]) => {
      const spec = ROOM_CATALOG[type] || FALLBACK_SPEC;
      const bookable = list.filter((r) => r.status !== 'Maintenance' && r.status !== 'maintenance');
      const base = bookable.length ? bookable : list;
      return {
        id: typeSlug(type),
        type,
        name: `Phòng ${type}`,
        price: Math.min(...base.map((r) => r.price)),
        capacity: Math.max(...base.map((r) => r.capacity)),
        totalRooms: bookable.length,
        floors: [...new Set(list.map((r) => r.floor))].sort((a, b) => a - b),
        ...spec,
        description: spec.description || list[0]?.description || '',
      };
    })
    .sort((a, b) => a.price - b.price);
}

function withAvailability(types, rooms, bookings, search) {
  const { checkIn, checkOut, rooms: wanted } = search;
  const guests = totalGuests(search);
  return types.map((t) => {
    const free = rooms.filter((r) => r.type === t.type && isRoomAvailable(r, bookings, checkIn, checkOut));
    const fitsGuests = guests <= t.capacity * wanted;
    return {
      ...t,
      availableCount: free.length,
      fitsGuests,
      available: free.length >= wanted && fitsGuests,
    };
  });
}

function mapBackendRoomTypeToCustomer(rt, search = defaultSearch()) {
  const fallbackKey = CODE_TO_FALLBACK_KEY[(rt.code || '').toUpperCase()];
  const spec = (fallbackKey && ROOM_CATALOG[fallbackKey]) || FALLBACK_SPEC;
  const wanted = Math.max(1, Number(search?.rooms) || 1);
  const guests = totalGuests(search || defaultSearch());
  const availableCount =
    rt.availableRoomCount !== undefined && rt.availableRoomCount !== null
      ? Number(rt.availableRoomCount)
      : Number(rt.operationalRoomCount || 0);
  const fitsGuests = guests <= (rt.capacity || 1) * wanted;

  const mediaUrls = (rt.media || []).map((m) => m.url).filter(Boolean);
  const images = mediaUrls.length > 0 ? mediaUrls : rt.coverUrl ? [rt.coverUrl] : spec.images || [];

  return {
    id: rt.code,
    roomTypeId: rt.id,
    code: rt.code,
    type: rt.name,
    name: rt.name,
    description: rt.description || spec.description || '',
    price: parseMoney(rt.baseNightlyRate),
    currency: rt.currency || 'VND',
    capacity: rt.capacity || 2,
    area: rt.areaSqm != null ? parseMoney(rt.areaSqm) : spec.area,
    bedType: rt.bedType || spec.bedType,
    bedCount: spec.bedCount || 1,
    view: spec.view || '',
    amenities: Array.isArray(rt.amenities) && rt.amenities.length > 0 ? rt.amenities : spec.amenities,
    images,
    coverUrl: rt.coverUrl || images[0] || '',
    highlight: spec.highlight || '',
    promoPercent: 0,
    totalRooms: rt.operationalRoomCount || 0,
    availableCount,
    fitsGuests,
    available: Boolean(rt.isBookable) && availableCount >= wanted && fitsGuests,
    isBookable: Boolean(rt.isBookable),
  };
}

async function loadAllMock() {
  const [rooms, bookings] = await Promise.all([roomService.getAll(), bookingService.getAll()]);
  return { rooms, bookings };
}

const customerRoomService = {
  async searchRoomTypes(search = defaultSearch()) {
    if (USE_MOCK) {
      const { rooms, bookings } = await loadAllMock();
      return withAvailability(groupRoomTypes(rooms), rooms, bookings, search);
    }

    const params = { limit: 50 };
    if (search?.checkIn) params.checkIn = search.checkIn;
    if (search?.checkOut) params.checkOut = search.checkOut;

    const { data } = await api.get('/catalog/room-types', { params });
    const list = (data?.data || []).map((rt) => mapBackendRoomTypeToCustomer(rt, search));
    return list.sort((a, b) => a.price - b.price);
  },

  async getRoomType(id, search = defaultSearch()) {
    if (USE_MOCK) {
      const { rooms, bookings } = await loadAllMock();
      const wanted = String(id || '').toLowerCase();
      const bySlug = groupRoomTypes(rooms).find((t) => t.id === wanted);
      const byRoom = rooms.find((r) => r.id.toLowerCase() === wanted || r.code.toLowerCase() === wanted);
      const type = bySlug || (byRoom ? groupRoomTypes(rooms).find((t) => t.type === byRoom.type) : null);
      if (!type) throw new Error('Không tìm thấy hạng phòng này');
      const all = withAvailability(groupRoomTypes(rooms), rooms, bookings, search);
      return { room: all.find((t) => t.id === type.id), others: all.filter((t) => t.id !== type.id) };
    }

    const code = String(id || '').trim().toUpperCase();
    const params = {};
    if (search?.checkIn) params.checkIn = search.checkIn;
    if (search?.checkOut) params.checkOut = search.checkOut;

    const [detailRes, all] = await Promise.all([
      api.get(`/catalog/room-types/${encodeURIComponent(code)}`, { params }),
      this.searchRoomTypes(search).catch(() => []),
    ]);
    const room = mapBackendRoomTypeToCustomer(detailRes.data?.data || detailRes.data, search);
    return {
      room,
      others: all.filter((t) => t.code !== room.code),
    };
  },

  async getOverview() {
    const search = defaultSearch();
    const types = await this.searchRoomTypes(search);
    const totalRooms = types.reduce((sum, t) => sum + (t.totalRooms || 0), 0);
    const minPrice = types.length ? Math.min(...types.map((t) => t.price)) : 0;
    return {
      stats: {
        totalRooms,
        typeCount: types.length,
        minPrice,
      },
      types,
    };
  },

  async pickRooms(type, checkIn, checkOut, count = 1, exclude = []) {
    if (!USE_MOCK) return [];
    const { rooms, bookings } = await loadAllMock();
    const free = rooms
      .filter((r) => r.type === type && !exclude.includes(r.code) && isRoomAvailable(r, bookings, checkIn, checkOut))
      .sort((a, b) => a.code.localeCompare(b.code));
    return free.length >= count ? free.slice(0, count) : [];
  },
};

export default customerRoomService;
