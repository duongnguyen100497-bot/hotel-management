import api from '../../shared/services/api.js';

const vatService = {
  async list() {
    const { data } = await api.get('/vat-rates');
    return data?.data || [];
  },

  async create({ code, name, rate, isActive = false }) {
    const { data } = await api.post('/vat-rates', {
      code: code.trim().toUpperCase(),
      name: name.trim(),
      rate: String(rate),
      isActive: Boolean(isActive),
    });
    return data?.data || data;
  },

  async update(id, { name, rate, isActive, version }) {
    const body = { version };
    if (name !== undefined) body.name = name.trim();
    if (rate !== undefined) body.rate = String(rate);
    if (isActive !== undefined) body.isActive = Boolean(isActive);
    const { data } = await api.patch(`/vat-rates/${id}`, body);
    return data?.data || data;
  },

  async deactivate(id, version) {
    const body = version !== undefined ? { version } : {};
    const { data } = await api.post(`/vat-rates/${id}/deactivate`, body);
    return data?.data || data;
  },
};

export default vatService;
