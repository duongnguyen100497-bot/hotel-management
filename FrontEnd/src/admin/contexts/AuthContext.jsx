import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import authService from '../services/authService.js';
import { AUTH_EXPIRED_EVENT, USE_MOCK } from '../../shared/services/api.js';
import { DEFAULT_PERMISSIONS } from '../utils/permissions.js';

const AuthContext = createContext(null);

const SESSION_KEY = 'hms_session';
const PERMISSION_KEY = 'hms_permissions';

const readJson = (storage, key) => {
  try {
    const raw = storage.getItem(key);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
};

const readMockSession = () => {
  if (!USE_MOCK) return null;
  const inLocal = readJson(localStorage, SESSION_KEY);
  if (inLocal) return { ...inLocal, remember: true };
  const inSession = readJson(sessionStorage, SESSION_KEY);
  return inSession ? { ...inSession, remember: false } : null;
};

const saveMockSession = (session) => {
  localStorage.removeItem(SESSION_KEY);
  sessionStorage.removeItem(SESSION_KEY);
  if (!USE_MOCK || !session) return;
  const { remember, ...data } = session;
  (remember ? localStorage : sessionStorage).setItem(SESSION_KEY, JSON.stringify(data));
};

export function AuthProvider({ children }) {
  const [session, setSession] = useState(readMockSession);
  const [initializing, setInitializing] = useState(!USE_MOCK);
  const [permissions, setPermissions] = useState(() => ({
    ...DEFAULT_PERMISSIONS,
    ...(readJson(localStorage, PERMISSION_KEY) || {}),
  }));

  useEffect(() => {
    if (USE_MOCK) return undefined;
    let cancelled = false;

    authService
      .restoreSession()
      .then((restored) => {
        if (!cancelled && restored) {
          setSession({ ...restored, remember: true });
        }
      })
      .finally(() => {
        if (!cancelled) setInitializing(false);
      });

    const onExpired = () => {
      setSession(null);
    };
    window.addEventListener(AUTH_EXPIRED_EVENT, onExpired);
    return () => {
      cancelled = true;
      window.removeEventListener(AUTH_EXPIRED_EVENT, onExpired);
    };
  }, []);

  const login = useCallback(async (email, password, remember = true) => {
    const { user, token } = await authService.login(email, password);
    const next = { user, token, remember };
    saveMockSession(next);
    setSession(next);
    return user;
  }, []);

  const activateAccount = useCallback(async (token, password) => {
    const res = await authService.activateAccount(token, password);
    const next = { ...res, remember: true };
    saveMockSession(next);
    setSession(next);
    return res.user;
  }, []);

  const logout = useCallback(async (all = false) => {
    await authService.logout(all);
    saveMockSession(null);
    setSession(null);
  }, []);

  // Cập nhật thông tin hồ sơ của người đang đăng nhập (sau khi đổi tên / hồ sơ).
  const updateUser = useCallback((patch) => {
    setSession((prev) => {
      if (!prev) return prev;
      const next = { ...prev, user: { ...prev.user, ...patch } };
      saveMockSession(next);
      return next;
    });
  }, []);

  const updatePermissions = useCallback((next) => {
    setPermissions(next);
    try {
      localStorage.setItem(PERMISSION_KEY, JSON.stringify(next));
    } catch {
      /* bỏ qua nếu hết dung lượng lưu trữ */
    }
  }, []);

  const resetPermissions = useCallback(() => {
    setPermissions(DEFAULT_PERMISSIONS);
    localStorage.removeItem(PERMISSION_KEY);
  }, []);

  const user = session?.user ?? null;

  // Root Admin (system-administrator) luôn có toàn quyền để không tự khóa mình khỏi hệ thống.
  const hasAccess = useCallback(
    (module) =>
      !!user &&
      (user.isRoot || user.role === 'admin' || (permissions[user.role] || []).includes(module)),
    [user, permissions],
  );

  const value = useMemo(
    () => ({
      user,
      initializing,
      isAuthenticated: !!user,
      permissions,
      login,
      activateAccount,
      logout,
      updateUser,
      updatePermissions,
      resetPermissions,
      hasAccess,
    }),
    [
      user,
      initializing,
      permissions,
      login,
      activateAccount,
      logout,
      updateUser,
      updatePermissions,
      resetPermissions,
      hasAccess,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export const useAuth = () => useContext(AuthContext);
