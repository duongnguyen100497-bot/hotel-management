// Hằng số dùng chung toàn hệ thống.

export const PAGE_SIZE = 8;

/* ---------------- Phòng ---------------- */
export const ROOM_TYPES = ['Standard', 'Superior', 'Deluxe', 'Family', 'Suite'];

const ROOM_STATUS_META = {
  available: {
    label: 'Phòng trống',
    badge: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20',
    card: 'border-emerald-300 bg-emerald-50 hover:bg-emerald-100/70',
    dot: 'bg-emerald-500',
    hex: '#10b981',
  },
  occupied: {
    label: 'Đang sử dụng',
    badge: 'bg-red-50 text-red-700 ring-red-600/20',
    card: 'border-red-300 bg-red-50 hover:bg-red-100/70',
    dot: 'bg-red-500',
    hex: '#ef4444',
  },
  cleaning: {
    label: 'Đang dọn dẹp',
    badge: 'bg-cyan-50 text-cyan-700 ring-cyan-600/20',
    card: 'border-cyan-300 bg-cyan-50 hover:bg-cyan-100/70',
    dot: 'bg-cyan-500',
    hex: '#06b6d4',
  },
  maintenance: {
    label: 'Đang bảo trì',
    badge: 'bg-slate-100 text-slate-600 ring-slate-500/20',
    card: 'border-slate-300 bg-slate-100 hover:bg-slate-200/70',
    dot: 'bg-slate-500',
    hex: '#64748b',
  },
};

export const ROOM_STATUS = {
  ...ROOM_STATUS_META,
  // Fallback aliases cho các màn hình chưa chuyển hoàn toàn ở Phase I-5/I-6
  Available: ROOM_STATUS_META.available,
  Occupied: ROOM_STATUS_META.occupied,
  Cleaning: ROOM_STATUS_META.cleaning,
  Maintenance: ROOM_STATUS_META.maintenance,
  Reserved: {
    label: 'Đã đặt trước',
    badge: 'bg-amber-50 text-amber-700 ring-amber-600/20',
    card: 'border-amber-300 bg-amber-50 hover:bg-amber-100/70',
    dot: 'bg-amber-500',
    hex: '#f59e0b',
  },
};
export const ROOM_STATUS_LIST = ['available', 'occupied', 'cleaning', 'maintenance'];

/* ---------------- Đặt phòng ---------------- */
const BOOKING_STATUS_META = {
  pending: { label: 'Chờ xác nhận', badge: 'bg-amber-50 text-amber-700 ring-amber-600/20' },
  confirmed: { label: 'Đã xác nhận', badge: 'bg-sky-100 text-navy-700 ring-sky-500/20' },
  checked_in: { label: 'Đang lưu trú', badge: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20' },
  checked_out: { label: 'Đã trả phòng', badge: 'bg-slate-100 text-slate-600 ring-slate-500/20' },
  cancelled: { label: 'Đã hủy', badge: 'bg-red-50 text-red-700 ring-red-600/20' },
  expired: { label: 'Hết hạn giữ phòng', badge: 'bg-slate-100 text-slate-500 ring-slate-400/20' },
};

export const BOOKING_STATUS = {
  ...BOOKING_STATUS_META,
  // Fallback aliases cho các màn hình chưa chuyển hoàn toàn ở Phase I-5/I-6
  Pending: BOOKING_STATUS_META.pending,
  Confirmed: BOOKING_STATUS_META.confirmed,
  'Checked-in': BOOKING_STATUS_META.checked_in,
  'Checked-out': BOOKING_STATUS_META.checked_out,
  Cancelled: BOOKING_STATUS_META.cancelled,
  Expired: BOOKING_STATUS_META.expired,
};
export const BOOKING_STATUS_LIST = ['pending', 'confirmed', 'checked_in', 'checked_out', 'cancelled', 'expired'];

// Các trạng thái còn hiệu lực (đang chiếm phòng / chưa hoàn tất).
export const ACTIVE_BOOKING_STATUSES = ['pending', 'confirmed', 'checked_in', 'Pending', 'Confirmed', 'Checked-in'];

/* ---------------- Khách hàng ---------------- */
export const NATIONALITY_OPTIONS = [
  { value: 'VN', label: 'Việt Nam' },
  { value: 'US', label: 'Hoa Kỳ' },
  { value: 'JP', label: 'Nhật Bản' },
  { value: 'KR', label: 'Hàn Quốc' },
  { value: 'CN', label: 'Trung Quốc' },
  { value: 'GB', label: 'Anh' },
  { value: 'FR', label: 'Pháp' },
  { value: 'DE', label: 'Đức' },
  { value: 'AU', label: 'Úc' },
  { value: 'TH', label: 'Thái Lan' },
  { value: 'OTHER', label: 'Khác' },
];

export const NATIONALITIES = NATIONALITY_OPTIONS.map((n) => n.label);

export const nationalityLabel = (code) => {
  if (!code) return '—';
  const found = NATIONALITY_OPTIONS.find((n) => n.value === code || n.label === code);
  return found ? found.label : code;
};

/* ---------------- Dịch vụ ---------------- */
export const SERVICE_CATEGORY_OPTIONS = [
  { value: 'food_beverage', label: 'Ẩm thực / Minibar' },
  { value: 'laundry', label: 'Giặt ủi' },
  { value: 'wellness', label: 'Spa & Chăm sóc sức khỏe' },
  { value: 'transport', label: 'Đưa đón / Vận chuyển' },
  { value: 'room_addon', label: 'Tiện ích phòng (Extra Bed...)' },
  { value: 'other', label: 'Khác' },
];

export const SERVICE_TYPES = SERVICE_CATEGORY_OPTIONS.map((c) => c.label);

export const serviceCategoryLabel = (category) => {
  const found = SERVICE_CATEGORY_OPTIONS.find((c) => c.value === category || c.label === category);
  return found ? found.label : category || 'Khác';
};

/* ---------------- Hóa đơn ---------------- */
export const INVOICE_PAYMENT_METHODS = [
  { value: 'cash', label: 'Tiền mặt' },
  { value: 'bank_transfer', label: 'Chuyển khoản ngân hàng' },
  { value: 'wallet', label: 'Ví khách hàng' },
];

export const invoicePaymentMethodLabel = (method) => {
  const found = INVOICE_PAYMENT_METHODS.find((m) => m.value === method || m.label === method);
  return found ? found.label : method || '—';
};

export const PAYMENT_METHODS = INVOICE_PAYMENT_METHODS.map((m) => m.label);

const INVOICE_STATUS_META = {
  issued: { label: 'Chưa thanh toán', badge: 'bg-amber-50 text-amber-700 ring-amber-600/20' },
  partially_paid: { label: 'Thanh toán một phần', badge: 'bg-sky-50 text-sky-700 ring-sky-600/20' },
  paid: { label: 'Đã thanh toán', badge: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20' },
};

export const PAYMENT_STATUS = {
  ...INVOICE_STATUS_META,
  'Đã thanh toán': INVOICE_STATUS_META.paid,
  'Chưa thanh toán': INVOICE_STATUS_META.issued,
  'Thanh toán một phần': INVOICE_STATUS_META.partially_paid,
};
export const PAYMENT_STATUS_LIST = ['issued', 'partially_paid', 'paid'];

/* ---------------- Nhân viên ---------------- */
export const POSITIONS = ['Quản lý khách sạn', 'Nhân viên lễ tân', 'Buồng phòng', 'Nhân viên kế toán', 'Bảo vệ', 'Bếp'];

export const EMPLOYEE_STATUS = {
  active: { label: 'Đang làm việc', badge: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20' },
  pending_activation: { label: 'Chờ kích hoạt', badge: 'bg-amber-50 text-amber-700 ring-amber-600/20' },
  deactivated: { label: 'Ngừng hoạt động', badge: 'bg-slate-100 text-slate-600 ring-slate-500/20' },
  inactive: { label: 'Ngừng hoạt động', badge: 'bg-slate-100 text-slate-600 ring-slate-500/20' },
};
export const EMPLOYEE_STATUS_LIST = ['active', 'pending_activation', 'deactivated'];
