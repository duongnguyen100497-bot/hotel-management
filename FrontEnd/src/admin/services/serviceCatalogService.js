import api, { USE_MOCK } from '../../shared/services/api.js';
import { createMockService } from '../../shared/services/createMockService.js';
import { seedServices } from '../../shared/services/mockData.js';
import { parseMoney } from '../../shared/utils/formatters.js';

const mock = createMockService({
  prefix: 'DV',
  pad: 3,
  initial: seedServices,
  unique: [{ field: 'name', message: 'Tên dịch vụ đã tồn tại' }],
  sortBy: (a, b) => a.id.localeCompare(b.id),
});

function normalizeService(s) {
  if (!s) return s;
  return {
    ...s,
    price: parseMoney(s.unitPrice ?? s.price),
    active: s.isActive ?? s.active ?? true,
  };
}

const serviceCatalogService = {
  internal: mock.internal,

  async getAll(params = {}) {
    if (USE_MOCK) return mock.getAll();
    const { data } = await api.get('/services', { params: { limit: 100, ...params } });
    return (data?.data || []).map(normalizeService);
  },

  async create(payload) {
    if (USE_MOCK) return mock.create(payload);
    const body = {
      code: payload.code.trim().toUpperCase(),
      name: payload.name.trim(),
      category: payload.category,
      unitPrice: String(payload.unitPrice),
      currency: (payload.currency || 'VND').trim().toUpperCase(),
      isActive: payload.isActive !== false,
    };
    if (payload.description?.trim()) body.description = payload.description.trim();

    const { data } = await api.post('/services', body);
    return normalizeService(data?.data || data);
  },

  async update(id, payload) {
    if (USE_MOCK) return mock.update(id, payload);
    const body = { version: payload.version };
    if (payload.name !== undefined) body.name = payload.name.trim();
    if (payload.category !== undefined) body.category = payload.category;
    if (payload.unitPrice !== undefined) body.unitPrice = String(payload.unitPrice);
    if (payload.currency !== undefined) body.currency = payload.currency.trim().toUpperCase();
    if (payload.description !== undefined) body.description = payload.description.trim();
    if (payload.isActive !== undefined) body.isActive = Boolean(payload.isActive);

    const { data } = await api.patch(`/services/${id}`, body);
    return normalizeService(data?.data || data);
  },

  async deactivate(id, version) {
    if (USE_MOCK) return mock.remove(id);
    const body = version !== undefined ? { version } : {};
    const { data } = await api.post(`/services/${id}/deactivate`, body);
    return normalizeService(data?.data || data);
  },

  async remove(id, version) {
    return this.deactivate(id, version);
  },
};

export default serviceCatalogService;
