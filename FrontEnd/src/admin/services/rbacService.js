import api from '../../shared/services/api.js';

const rbacService = {
  async listRoles() {
    const { data } = await api.get('/roles');
    return data?.data || [];
  },

  async listPermissions() {
    const { data } = await api.get('/permissions');
    return data?.data || [];
  },

  async createRole({ code, name, description = '' }) {
    const payload = { code: code.trim(), name: name.trim() };
    if (description.trim()) payload.description = description.trim();
    const { data } = await api.post('/roles', payload);
    return data;
  },

  async updateRole(id, { name, description = '' }) {
    const payload = { name: name.trim() };
    if (description.trim()) payload.description = description.trim();
    const { data } = await api.patch(`/roles/${id}`, payload);
    return data;
  },

  async deleteRole(id) {
    await api.delete(`/roles/${id}`);
  },

  async setRolePermissions(roleId, permissionCodes, reason = '') {
    const payload = { permissionCodes };
    if (reason.trim()) payload.reason = reason.trim();
    const { data } = await api.put(`/roles/${roleId}/permissions`, payload);
    return data;
  },

  async setUserRoles(userId, roleCodes, reason = '') {
    const payload = { roleCodes };
    if (reason.trim()) payload.reason = reason.trim();
    const { data } = await api.put(`/users/${userId}/roles`, payload);
    return data;
  },

  async listUsers(limit = 100) {
    const { data } = await api.get('/users', { params: { limit } });
    return data?.data || [];
  },
};

export default rbacService;
