import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import customerAuthService from '../services/customerAuthService.js';
import { AUTH_EXPIRED_EVENT, USE_MOCK } from '../../shared/services/api.js';

// Phiên đăng nhập của KHÁCH HÀNG.
const CustomerAuthContext = createContext(null);

export function CustomerAuthProvider({ children }) {
  const [session, setSession] = useState(() => customerAuthService.restoreSession());
  const [initializing, setInitializing] = useState(!USE_MOCK);

  useEffect(() => {
    if (USE_MOCK) return undefined;
    let cancelled = false;

    customerAuthService
      .restoreSessionAsync()
      .then((restored) => {
        if (!cancelled && restored) setSession(restored);
      })
      .finally(() => {
        if (!cancelled) setInitializing(false);
      });

    const onExpired = () => setSession(null);
    window.addEventListener(AUTH_EXPIRED_EVENT, onExpired);
    return () => {
      cancelled = true;
      window.removeEventListener(AUTH_EXPIRED_EVENT, onExpired);
    };
  }, []);

  const login = useCallback(async (values) => {
    const next = await customerAuthService.login(values);
    setSession(next);
    return next;
  }, []);

  const register = useCallback(async (values) => {
    const next = await customerAuthService.register(values);
    setSession(next);
    return next;
  }, []);

  const logout = useCallback(async () => {
    await customerAuthService.logout();
    setSession(null);
  }, []);

  const updateProfile = useCallback(
    async (values) => {
      const customer = await customerAuthService.updateProfile(session.account.customerId, values);
      setSession((s) => ({ ...s, customer }));
      return customer;
    },
    [session],
  );

  const changePassword = useCallback(
    (values) => customerAuthService.changePassword(session.account.id, values),
    [session],
  );

  const value = useMemo(
    () => ({
      account: session?.account || null,
      customer: session?.customer || null,
      initializing,
      isAuthenticated: Boolean(session),
      login,
      register,
      logout,
      updateProfile,
      changePassword,
    }),
    [session, initializing, login, register, logout, updateProfile, changePassword],
  );

  return <CustomerAuthContext.Provider value={value}>{children}</CustomerAuthContext.Provider>;
}

export function useCustomerAuth() {
  const ctx = useContext(CustomerAuthContext);
  if (!ctx) throw new Error('useCustomerAuth phải được dùng bên trong CustomerAuthProvider');
  return ctx;
}
