import api, { USE_MOCK } from './api.js';
import { createMockService } from './createMockService.js';
import { seedCustomers } from './mockData.js';
import bookingService from './bookingService.js';
import { ACTIVE_BOOKING_STATUSES } from '../utils/constants.js';

const mock = createMockService({
  prefix: 'KH',
  pad: 3,
  initial: seedCustomers,
  unique: [{ field: 'idNumber', message: 'CCCD/Hộ chiếu đã tồn tại trong hệ thống' }],
  sortBy: (a, b) => a.id.localeCompare(b.id),
});

const customerService = {
  internal: mock.internal,

  async getAll(params = {}) {
    if (USE_MOCK) return mock.getAll();
    const { data } = await api.get('/customers', {
      params: { limit: 100, ...params },
    });
    return data?.data || [];
  },

  async getById(id) {
    if (USE_MOCK) return mock.getById(id);
    const { data } = await api.get(`/customers/${id}`);
    return data;
  },

  async create(payload) {
    if (USE_MOCK) return mock.create(payload);
    const body = {
      fullName: payload.fullName.trim(),
      phone: payload.phone.replace(/[\s.-]/g, ''),
    };
    if (payload.email?.trim()) body.email = payload.email.trim().toLowerCase();
    if (payload.nationalityCode?.trim()) body.nationalityCode = payload.nationalityCode.trim();
    if (payload.governmentId?.trim()) body.governmentId = payload.governmentId.trim();
    if (payload.address?.trim()) body.address = payload.address.trim();

    const { data } = await api.post('/customers', body);
    return data;
  },

  async update(id, payload) {
    if (USE_MOCK) return mock.update(id, payload);
    const body = {};
    if (payload.fullName !== undefined) body.fullName = payload.fullName.trim();
    if (payload.phone !== undefined) body.phone = payload.phone.replace(/[\s.-]/g, '');
    if (payload.email !== undefined) body.email = payload.email.trim().toLowerCase();
    if (payload.nationalityCode !== undefined) body.nationalityCode = payload.nationalityCode.trim();
    if (payload.governmentId !== undefined) body.governmentId = payload.governmentId.trim();
    if (payload.address !== undefined) body.address = payload.address.trim();
    if (payload.version !== undefined) body.version = payload.version;

    const { data } = await api.patch(`/customers/${id}`, body);
    return data;
  },

  async archive(id, reason = '') {
    if (USE_MOCK) {
      const hasActive = bookingService.internal
        .get()
        .some((b) => b.customerId === id && ACTIVE_BOOKING_STATUSES.includes(b.status));
      if (hasActive) throw new Error('Khách hàng đang có đặt phòng chưa hoàn tất, không thể xóa');
      return mock.remove(id);
    }
    const body = reason.trim() ? { reason: reason.trim() } : {};
    const { data } = await api.post(`/customers/${id}/archive`, body);
    return data;
  },

  async remove(id) {
    return this.archive(id, 'Archived via admin panel');
  },
};

export default customerService;
