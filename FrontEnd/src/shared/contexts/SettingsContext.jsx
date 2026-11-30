import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import api, { USE_MOCK } from '../services/api.js';
import { defaultHotelInfo } from '../services/mockData.js';

const SettingsContext = createContext(null);
const KEY = 'hms_hotel';

const DEFAULT_BACKEND_HOTEL = {
  name: defaultHotelInfo.name,
  address: defaultHotelInfo.address,
  phone: defaultHotelInfo.phone,
  email: defaultHotelInfo.email,
  timezone: 'Asia/Ho_Chi_Minh',
  currency: 'VND',
  checkInTime: '14:00',
  checkOutTime: '12:00',
  individualHoldTtlMinutes: 15,
  groupHoldTtlMinutes: 30,
  freeCancelHours: 24,
  logoMediaId: null,
  logoUrl: '',
  logo: null,
  version: 1,
};

const readMockHotel = () => {
  try {
    const raw = localStorage.getItem(KEY);
    return raw ? { ...DEFAULT_BACKEND_HOTEL, ...JSON.parse(raw) } : DEFAULT_BACKEND_HOTEL;
  } catch {
    return DEFAULT_BACKEND_HOTEL;
  }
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
  const [hotel, setHotel] = useState(() => (USE_MOCK ? readMockHotel() : DEFAULT_BACKEND_HOTEL));
  const [loading, setLoading] = useState(!USE_MOCK);

  const reloadHotel = useCallback(async () => {
    if (USE_MOCK) return hotel;
    setLoading(true);
    try {
      const { data } = await api.get('/hotel/settings');
      const normalized = normalizeHotel(data?.data || data);
      setHotel(normalized);
      return normalized;
    } catch {
      return hotel;
    } finally {
      setLoading(false);
    }
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!USE_MOCK) {
      reloadHotel();
    }
  }, [reloadHotel]);

  const updateHotel = useCallback(async (patch) => {
    if (USE_MOCK) {
      let updated;
      setHotel((prev) => {
        updated = { ...prev, ...patch };
        try {
          localStorage.setItem(KEY, JSON.stringify(updated));
        } catch {
          /* ignore */
        }
        return updated;
      });
      return updated;
    }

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
