import api from '../../shared/services/api.js';

const promotionService = {
  async list({ scope = '', status = '', limit = 100, offset = 0 } = {}) {
    const params = { limit, offset };
    if (scope) params.scope = scope;
    if (status) params.status = status;
    const { data } = await api.get('/promotions', { params });
    return data?.data || [];
  },

  async getById(id) {
    const { data } = await api.get(`/promotions/${encodeURIComponent(id)}`);
    return data?.data || data;
  },

  async create(payload) {
    const { data } = await api.post('/promotions', payload);
    return data?.data || data;
  },

  async update(id, payload) {
    const { data } = await api.put(`/promotions/${encodeURIComponent(id)}`, payload);
    return data?.data || data;
  },

  async disable(id) {
    const { data } = await api.post(`/promotions/${encodeURIComponent(id)}/disable`);
    return data?.data || data;
  },
};

export default promotionService;
