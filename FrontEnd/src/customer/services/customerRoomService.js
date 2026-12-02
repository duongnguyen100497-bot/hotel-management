import api from '../../shared/services/api.js';
import { ROOM_CATALOG } from '../data/roomCatalog.js';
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

const customerRoomService = {
  async searchRoomTypes(search = defaultSearch()) {
    const params = { limit: 50 };
    if (search?.checkIn) params.checkIn = search.checkIn;
    if (search?.checkOut) params.checkOut = search.checkOut;

    const { data } = await api.get('/catalog/room-types', { params });
    const list = (data?.data || []).map((rt) => mapBackendRoomTypeToCustomer(rt, search));
    return list.sort((a, b) => a.price - b.price);
  },

  async getRoomType(id, search = defaultSearch(), { includeOthers = true } = {}) {
    const code = String(id || '').trim().toUpperCase();
    const params = {};
    if (search?.checkIn) params.checkIn = search.checkIn;
    if (search?.checkOut) params.checkOut = search.checkOut;

    const [detailRes, all] = await Promise.all([
      api.get(`/catalog/room-types/${encodeURIComponent(code)}`, { params }),
      includeOthers ? customerRoomService.searchRoomTypes(search).catch(() => []) : Promise.resolve([]),
    ]);
    const room = mapBackendRoomTypeToCustomer(detailRes.data?.data || detailRes.data, search);
    return {
      room,
      others: includeOthers ? all.filter((t) => t.code !== room.code) : [],
    };
  },

  async getOverview() {
    const search = defaultSearch();
    const types = await customerRoomService.searchRoomTypes(search);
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
};

export default customerRoomService;
