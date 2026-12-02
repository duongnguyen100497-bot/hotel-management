import api from './api.js';

const customerService = {
  async getAll(params = {}) {
    const { data } = await api.get('/customers', {
      params: { limit: 100, ...params },
    });
    return data?.data || [];
  },

  async getById(id) {
    const { data } = await api.get(`/customers/${id}`);
    return data;
  },

  async create(payload) {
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
    const body = reason.trim() ? { reason: reason.trim() } : {};
    const { data } = await api.post(`/customers/${id}/archive`, body);
    return data;
  },

  async remove(id) {
    return customerService.archive(id, 'Archived via admin panel');
  },
};

export default customerService;
