import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import api from '../services/api.js';

const SettingsContext = createContext(null);

const DEFAULT_BACKEND_HOTEL = {
  name: 'Grand Saigon Hotel',
  address: '123 Đường Trần Phú, Quận 1, TP. Hồ Chí Minh',
  phone: '028 3822 1234',
  email: 'support@grandsaigonhotels.store',
  timezone: 'Asia/Ho_Chi_Minh',
  currency: 'VND',
  checkInTime: '14:00',
  checkOutTime: '12:00',
  individualHoldTtlMinutes: 15,
  groupHoldTtlMinutes: 30,
  freeCancelHours: 24,
  depositMultiplier: 1,
  logoMediaId: null,
  logoUrl: '',
  logo: null,
  version: 1,
};

function normalizeHotel(raw) {
  if (!raw) return DEFAULT_BACKEND_HOTEL;
  return {
    ...DEFAULT_BACKEND_HOTEL,
    ...raw,
    checkInTime: (raw.checkInTime || '14:00').slice(0, 5),
    checkOutTime: (raw.checkOutTime || '12:00').slice(0, 5),
    logo: raw.logoUrl || null,
  };
}

// Thông tin khách sạn dùng chung (Sidebar, Login, Customer Header/Footer, hóa đơn...).
export function SettingsProvider({ children }) {
  const [hotel, setHotel] = useState(DEFAULT_BACKEND_HOTEL);
  const [loading, setLoading] = useState(true);

  const reloadHotel = useCallback(async () => {
    setLoading(true);
    try {
      const { data } = await api.get('/hotel/settings');
      const normalized = normalizeHotel(data?.data || data);
      setHotel(normalized);
      return normalized;
    } catch {
      return DEFAULT_BACKEND_HOTEL;
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    reloadHotel();
  }, [reloadHotel]);

  const updateHotel = useCallback(async (patch) => {

    const body = {
      name: patch.name.trim(),
      address: patch.address.trim(),
      phone: patch.phone.trim(),
      email: patch.email.trim(),
      timezone: (patch.timezone || 'Asia/Ho_Chi_Minh').trim(),
      currency: (patch.currency || 'VND').trim(),
      checkInTime: patch.checkInTime,
      checkOutTime: patch.checkOutTime,
      individualHoldTtlMinutes: Number(patch.individualHoldTtlMinutes),
      groupHoldTtlMinutes: Number(patch.groupHoldTtlMinutes),
      freeCancelHours: Number(patch.freeCancelHours),
      depositMultiplier: Math.max(1, Math.round(Number(patch.depositMultiplier || 1))),
    };
    if (patch.logoMediaId) body.logoMediaId = patch.logoMediaId;
    if (patch.version !== undefined) body.version = patch.version;

    const { data } = await api.put('/hotel/settings', body);
    const normalized = normalizeHotel(data?.data || data);
    setHotel(normalized);
    return normalized;
  }, []);

  const value = useMemo(
    () => ({ hotel, loading, reloadHotel, updateHotel }),
    [hotel, loading, reloadHotel, updateHotel],
  );
  return <SettingsContext.Provider value={value}>{children}</SettingsContext.Provider>;
}

export const useSettings = () => useContext(SettingsContext);
