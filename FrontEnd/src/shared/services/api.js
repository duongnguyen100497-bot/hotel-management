import axios from 'axios';

export const AUTH_EXPIRED_EVENT = 'hms:auth-expired';

const DEFAULT_ERROR_MESSAGES = {
  UNAUTHENTICATED: 'Phiên đăng nhập không hợp lệ hoặc đã hết hạn. Vui lòng đăng nhập lại.',
  FORBIDDEN: 'Bạn không có quyền thực hiện thao tác này.',
  NOT_FOUND: 'Không tìm thấy dữ liệu yêu cầu.',
  CONFLICT: 'Dữ liệu bị xung đột. Vui lòng kiểm tra lại.',
  VERSION_CONFLICT: 'Dữ liệu vừa được người khác cập nhật. Vui lòng tải lại trang.',
  INSUFFICIENT_WALLET_BALANCE: 'Số dư ví không đủ để thực hiện giao dịch.',
  VALIDATION_FAILED: 'Thông tin nhập vào chưa hợp lệ.',
  RATE_LIMITED: 'Bạn thao tác quá nhanh. Vui lòng thử lại sau ít phút.',
  SERVICE_UNAVAILABLE: 'Dịch vụ tạm thời gián đoạn. Vui lòng thử lại sau.',
  INTERNAL_ERROR: 'Lỗi hệ thống. Vui lòng thử lại sau.',
};

const SKIP_REFRESH_PATHS = [
  '/auth/login',
  '/auth/register',
  '/auth/refresh',
  '/auth/activate',
  '/auth/password-reset-requests',
  '/auth/password-reset-confirm',
];

let accessToken = null;
let refreshPromise = null;

export const getAccessToken = () => accessToken;

export const setAccessToken = (token) => {
  accessToken = token || null;
};

export const clearAccessToken = () => {
  accessToken = null;
};

export function createIdempotencyKey() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `idem-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

export function withIdempotencyKey(key) {
  return { headers: { 'Idempotency-Key': key || createIdempotencyKey() } };
}

export function normalizeApiError(error) {
  if (!error) return new Error('Đã xảy ra lỗi không xác định');
  if (error.__normalized) return error;

  const status = error.response?.status;
  const envelope = error.response?.data?.error;

  if (envelope) {
    const code = envelope.code || 'INTERNAL_ERROR';
    const message = envelope.message || DEFAULT_ERROR_MESSAGES[code] || 'Yêu cầu thất bại';
    const err = new Error(message);
    err.__normalized = true;
    err.code = code;
    err.status = status;
    err.requestId = envelope.requestId;
    if (Array.isArray(envelope.fields) && envelope.fields.length > 0) {
      err.fields = Object.fromEntries(
        envelope.fields.filter((f) => f?.field).map((f) => [f.field, f.message || 'Giá trị không hợp lệ']),
      );
    }
    return err;
  }

  if (error.code === 'ECONNABORTED') {
    const err = new Error('Kết nối tới máy chủ quá thời gian chờ. Vui lòng thử lại.');
    err.__normalized = true;
    err.code = 'TIMEOUT';
    return err;
  }

  if (!error.response) {
    const err = new Error('Không thể kết nối tới máy chủ Backend. Vui lòng kiểm tra server đang chạy.');
    err.__normalized = true;
    err.code = 'NETWORK_ERROR';
    return err;
  }

  const err = new Error(error.message || 'Yêu cầu thất bại');
  err.__normalized = true;
  err.status = status;
  return err;
}

const api = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api/v1',
  timeout: 15000,
  withCredentials: true,
  headers: { 'Content-Type': 'application/json' },
});

api.interceptors.request.use((config) => {
  if (accessToken && !config.headers.Authorization) {
    config.headers.Authorization = `Bearer ${accessToken}`;
  }
  return config;
});

function shouldSkipRefresh(url = '') {
  return SKIP_REFRESH_PATHS.some((path) => url.includes(path));
}

export async function refreshAuthSession() {
  if (!refreshPromise) {
    refreshPromise = api
      .post('/auth/refresh', undefined, { _skipAuthRefresh: true })
      .then((res) => {
        const token = res.data?.accessToken || null;
        setAccessToken(token);
        return res.data;
      })
      .catch((err) => {
        clearAccessToken();
        throw err;
      })
      .finally(() => {
        refreshPromise = null;
      });
  }
  return refreshPromise;
}

api.interceptors.response.use(
  (response) => response,
  async (error) => {
    const original = error.config;
    const status = error.response?.status;

    if (
      status === 401 &&
      original &&
      !original._retry &&
      !original._skipAuthRefresh &&
      !shouldSkipRefresh(original.url)
    ) {
      original._retry = true;
      try {
        const refreshed = await refreshAuthSession();
        if (refreshed?.accessToken) {
          original.headers = original.headers || {};
          original.headers.Authorization = `Bearer ${refreshed.accessToken}`;
          return api(original);
        }
      } catch (refreshErr) {
        if (typeof window !== 'undefined') {
          window.dispatchEvent(new CustomEvent(AUTH_EXPIRED_EVENT));
        }
        return Promise.reject(normalizeApiError(refreshErr));
      }
    }

    return Promise.reject(normalizeApiError(error));
  },
);

export const USE_MOCK = import.meta.env.VITE_USE_MOCK === 'true';

// Giả lập độ trễ mạng cho các module vẫn còn dùng Mock Data ở các phase sau.
export const delay = (ms = 400) => new Promise((resolve) => setTimeout(resolve, ms));

export default api;
