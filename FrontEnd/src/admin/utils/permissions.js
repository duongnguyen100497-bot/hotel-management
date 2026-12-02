import { ROUTES } from '../routes/paths.js';

export const MODULES = [
  { key: 'dashboard', label: 'Dashboard', path: ROUTES.DASHBOARD },
  { key: 'rooms', label: 'Quản lý phòng', path: ROUTES.ROOMS },
  { key: 'bookings', label: 'Đặt phòng', path: ROUTES.BOOKINGS },
  { key: 'customers', label: 'Khách hàng', path: ROUTES.CUSTOMERS },
  { key: 'checkInOut', label: 'Nhận / Trả phòng', path: ROUTES.CHECK_IN_OUT },
  { key: 'services', label: 'Dịch vụ', path: ROUTES.SERVICES },
  { key: 'promotions', label: 'Mã giảm giá', path: ROUTES.PROMOTIONS },
  { key: 'invoices', label: 'Hóa đơn', path: ROUTES.INVOICES },
  { key: 'reports', label: 'Báo cáo', path: ROUTES.REPORTS },
  { key: 'employees', label: 'Nhân viên', path: ROUTES.EMPLOYEES },
  { key: 'settings', label: 'Cài đặt', path: ROUTES.SETTINGS },
];

export const ROLES = {
  admin: 'Quản trị viên',
  manager: 'Quản lý',
  receptionist: 'Lễ tân',
  accountant: 'Kế toán',
};

export const BACKEND_ROLE_MAP = {
  'system-administrator': 'admin',
  'hotel-manager': 'manager',
  'front-desk': 'receptionist',
  accounting: 'accountant',
};

export function mapBackendRolesToUiRole(roleCodes = []) {
  if (!Array.isArray(roleCodes) || roleCodes.length === 0) return 'receptionist';
  if (roleCodes.includes('system-administrator')) return 'admin';
  if (roleCodes.includes('hotel-manager')) return 'manager';
  if (roleCodes.includes('front-desk')) return 'receptionist';
  if (roleCodes.includes('accounting')) return 'accountant';
  return BACKEND_ROLE_MAP[roleCodes[0]] || roleCodes[0];
}

const all = MODULES.map((m) => m.key);

export const DEFAULT_PERMISSIONS = {
  admin: all,
  manager: all,
  receptionist: ['dashboard', 'rooms', 'bookings', 'customers', 'checkInOut', 'services', 'invoices', 'settings'],
  accountant: ['dashboard', 'invoices', 'reports', 'settings'],
};
