// Tiện ích ngày tháng (dùng chuỗi 'YYYY-MM-DD' theo giờ địa phương để tránh lệch múi giờ)
const pad = (n) => String(n).padStart(2, '0');
const ISO_DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

// Kiểm tra chuỗi 'YYYY-MM-DD' có phải ngày dương lịch hợp lệ hay không (tránh JS Date tự rollover VD: 2027-02-30 -> 2027-03-02).
export const isValidDate = (value) => {
  if (typeof value !== 'string' || !ISO_DATE_RE.test(value)) return false;
  const [year, month, day] = value.split('-').map(Number);
  if (month < 1 || month > 12 || day < 1 || day > 31) return false;
  const d = new Date(0);
  d.setUTCFullYear(year, month - 1, day);
  return d.getUTCFullYear() === year && d.getUTCMonth() === month - 1 && d.getUTCDate() === day;
};

export const toISODate = (value) => {
  const d = new Date(value);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

export const todayStr = () => toISODate(new Date());

export const parseDate = (dateStr) => new Date(`${dateStr}T00:00:00`);

export const addDays = (dateStr, n) => {
  const d = parseDate(dateStr);
  d.setDate(d.getDate() + n);
  return toISODate(d);
};

export const diffDays = (from, to) =>
  Math.round((parseDate(to) - parseDate(from)) / 86400000);

// month: 1-12
export const daysInMonth = (year, month) => new Date(year, month, 0).getDate();

export const makeDate = (year, month, day) => `${year}-${pad(month)}-${pad(day)}`;
