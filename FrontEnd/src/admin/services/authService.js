import api, {
  USE_MOCK,
  clearAccessToken,
  delay,
  refreshAuthSession,
  setAccessToken,
} from '../../shared/services/api.js';
import { seedUsers } from '../../shared/services/mockData.js';
import { mapBackendRolesToUiRole } from '../utils/permissions.js';

const users = seedUsers.map((u) => ({ ...u }));
const strip = ({ password, ...safe }) => safe; // eslint-disable-line no-unused-vars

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
    if (USE_MOCK) {
      await delay(500);
      const key = email.trim().toLowerCase();
      const user = users.find(
        (u) => (u.username.toLowerCase() === key || u.email.toLowerCase() === key) && u.password === password,
      );
      if (!user) throw new Error('Email hoặc mật khẩu không đúng');
      return { user: strip(user), token: `mock-token-${user.id}` };
    }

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
    if (USE_MOCK) return null;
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
    if (USE_MOCK) {
      await delay(400);
      throw new Error('Chức năng kích hoạt tài khoản yêu cầu kết nối Backend thật (VITE_USE_MOCK=false)');
    }

    const { data } = await api.post('/auth/activate', {
      token: String(token || '').trim(),
      password,
    });

    setAccessToken(data.accessToken);
    const user = await fetchMeProfile(data.user);
    return { user, token: data.accessToken };
  },

  async logout(all = false) {
    if (USE_MOCK) return;
    try {
      await api.post('/auth/logout', all ? { all: true } : undefined, { _skipAuthRefresh: true });
    } catch {
      /* Bỏ qua nếu session đã hết hạn */
    } finally {
      clearAccessToken();
    }
  },

  async changePassword(userId, currentPassword, newPassword) {
    if (USE_MOCK) {
      await delay(400);
      const user = users.find((u) => u.id === userId);
      if (!user) throw new Error('Không tìm thấy tài khoản');
      if (user.password !== currentPassword) throw new Error('Mật khẩu hiện tại không đúng');
      user.password = newPassword;
      return;
    }

    await api.post('/me/password', {
      currentPassword,
      newPassword,
    });
  },

  async updateProfile(userId, patch) {
    if (USE_MOCK) {
      await delay(300);
      const index = users.findIndex((u) => u.id === userId);
      if (index === -1) throw new Error('Không tìm thấy tài khoản');
      users[index] = { ...users[index], ...patch };
      return strip(users[index]);
    }

    const payload = {};
    if (patch.name !== undefined) payload.displayName = patch.name.trim();
    if (patch.phone !== undefined) payload.phone = patch.phone.trim();

    const { data } = await api.patch('/me', payload);
    return mapMeToAdminUser(data);
  },

  async requestPasswordReset(email) {
    if (USE_MOCK) {
      await delay(500);
      const exists = users.some((u) => u.email.toLowerCase() === email.trim().toLowerCase());
      return { sent: true, exists };
    }

    const { data } = await api.post('/auth/password-reset-requests', {
      email: email.trim(),
    });
    return data;
  },

  async confirmPasswordReset(token, password) {
    if (USE_MOCK) {
      await delay(400);
      throw new Error('Chức năng đặt lại mật khẩu yêu cầu kết nối Backend thật (VITE_USE_MOCK=false)');
    }

    const { data } = await api.post('/auth/password-reset-confirm', {
      token: String(token || '').trim(),
      password,
    });
    clearAccessToken();
    return data;
  },

  async listSessions() {
    if (USE_MOCK) return [];
    const { data } = await api.get('/me/sessions');
    return data?.data || data || [];
  },

  async revokeSession(sessionId) {
    if (USE_MOCK) return;
    await api.delete(`/me/sessions/${sessionId}`);
  },
};

export default authService;
