import api from '../../shared/services/api.js';
import rbacService from './rbacService.js';

function normalizeEmployee(emp) {
  if (!emp) return emp;
  const effectiveStatus =
    emp.accountStatus === 'pending_activation'
      ? 'pending_activation'
      : emp.employmentStatus === 'deactivated' || emp.accountStatus === 'deactivated'
        ? 'deactivated'
        : emp.employmentStatus || 'active';

  return {
    ...emp,
    effectiveStatus,
    roles: Array.isArray(emp.roles) ? emp.roles : [],
  };
}

const employeeService = {
  async getAll(params = {}) {
    const { data } = await api.get('/admin/employees', {
      params: { limit: 100, ...params },
    });
    return (data?.data || []).map(normalizeEmployee);
  },

  async getById(id) {
    const { data } = await api.get(`/admin/employees/${id}`);
    return normalizeEmployee(data);
  },

  async create(payload) {
    const body = {
      employeeCode: payload.employeeCode.trim().toUpperCase(),
      fullName: payload.fullName.trim(),
      phone: payload.phone.replace(/[\s.-]/g, ''),
      email: payload.email.trim().toLowerCase(),
      positionTitle: payload.positionTitle.trim(),
      roleCodes: Array.isArray(payload.roleCodes) ? payload.roleCodes : [],
    };
    const { data } = await api.post('/admin/employees', body);
    return normalizeEmployee(data?.employee || data);
  },

  async update(id, payload) {
    const body = {
      fullName: payload.fullName.trim(),
      phone: payload.phone.replace(/[\s.-]/g, ''),
      positionTitle: payload.positionTitle.trim(),
    };
    if (payload.version !== undefined) body.version = payload.version;

    const { data } = await api.patch(`/admin/employees/${id}`, body);
    let updated = normalizeEmployee(data);

    if (payload.userId && Array.isArray(payload.roleCodes) && payload.rolesChanged) {
      await rbacService.setUserRoles(payload.userId, payload.roleCodes, 'Updated from employee management');
      updated = await this.getById(id);
    }

    return updated;
  },

  async resendActivation(id) {
    const { data } = await api.post(`/admin/employees/${id}/resend-activation`);
    return data;
  },

  async deactivate(id, reason = '') {
    const body = reason.trim() ? { reason: reason.trim() } : {};
    const { data } = await api.post(`/admin/employees/${id}/deactivate`, body);
    return normalizeEmployee(data);
  },

  async remove(id) {
    return this.deactivate(id, 'Deactivated via admin panel');
  },
};

export default employeeService;
