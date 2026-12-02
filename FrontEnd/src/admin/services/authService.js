import api, {
  clearAccessToken,
  refreshAuthSession,
  setAccessToken,
} from '../../shared/services/api.js';
import { mapBackendRolesToUiRole } from '../utils/permissions.js';

const isBackofficeKind = (kind) => kind === 'staff' || kind === 'admin';

function mapMeToAdminUser(me, fallbackUser = null) {
  const u = me?.user || fallbackUser || {};
  const emp = me?.employee || null;
  const roles = Array.isArray(me?.roles) ? me.roles : [];
  const uiRole = u.kind === 'admin' && roles.length === 0 ? 'admin' : mapBackendRolesToUiRole(roles);

  return {
    id: u.id,
    email: u.email || '',
    name: emp?.fullName || u.displayName || u.email || '',
    displayName: u.displayName || emp?.fullName || '',
    username: emp?.employeeCode || (u.email ? u.email.split('@')[0] : ''),
    phone: emp?.phone || '',
    positionTitle: emp?.positionTitle || '',
    employeeId: emp?.id || null,
    kind: u.kind || 'staff',
    status: u.status || 'active',
    roles,
    role: uiRole,
    isRoot: roles.includes('system-administrator') || u.kind === 'admin',
  };
}

async function fetchMeProfile(fallbackUser = null) {
  const { data } = await api.get('/me');
  return mapMeToAdminUser(data, fallbackUser);
}

const authService = {
  async login(email, password) {
    const { data } = await api.post('/auth/login', {
      email: email.trim(),
      password,
    });

    if (!isBackofficeKind(data?.user?.kind)) {
      setAccessToken(data?.accessToken);
      await api.post('/auth/logout', undefined, { _skipAuthRefresh: true }).catch(() => {});
      clearAccessToken();
      throw new Error('Tài khoản khách hàng không có quyền truy cập trang quản trị');
    }

    setAccessToken(data.accessToken);
    const user = await fetchMeProfile(data.user);
    return { user, token: data.accessToken };
  },

  async restoreSession() {
    try {
      const data = await refreshAuthSession();
      if (!data?.accessToken || !isBackofficeKind(data?.user?.kind)) {
        clearAccessToken();
        return null;
      }
      const user = await fetchMeProfile(data.user);
      return { user, token: data.accessToken };
    } catch {
      clearAccessToken();
      return null;
    }
  },

  async activateAccount(token, password) {
    const { data } = await api.post('/auth/activate', {
      token: String(token || '').trim(),
      password,
    });

    setAccessToken(data.accessToken);
    const user = await fetchMeProfile(data.user);
    return { user, token: data.accessToken };
  },

  async logout(all = false) {
    try {
      await api.post('/auth/logout', all ? { all: true } : undefined, { _skipAuthRefresh: true });
    } catch {
      /* Bỏ qua nếu session đã hết hạn */
    } finally {
      clearAccessToken();
    }
  },

  async changePassword(_userId, currentPassword, newPassword) {
    await api.post('/me/password', {
      currentPassword,
      newPassword,
    });
  },

  async updateProfile(_userId, patch) {
    const payload = {};
    if (patch.name !== undefined) payload.displayName = patch.name.trim();
    if (patch.phone !== undefined) payload.phone = patch.phone.trim();

    const { data } = await api.patch('/me', payload);
    return mapMeToAdminUser(data);
  },

  async requestPasswordReset(email) {
    const { data } = await api.post('/auth/password-reset-requests', {
      email: email.trim(),
    });
    return data;
  },

  async confirmPasswordReset(token, password) {
    const { data } = await api.post('/auth/password-reset-confirm', {
      token: String(token || '').trim(),
      password,
    });
    clearAccessToken();
    return data;
  },

  async listSessions() {
    const { data } = await api.get('/me/sessions');
    return data?.data || data || [];
  },

  async revokeSession(sessionId) {
    await api.delete(`/me/sessions/${sessionId}`);
  },
};

export default authService;
