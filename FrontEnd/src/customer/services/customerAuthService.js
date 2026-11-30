import customerService from '../../shared/services/customerService.js';
import { persistOnlineData } from '../../shared/services/onlineDataStore.js';
import api, {
  USE_MOCK,
  clearAccessToken,
  delay,
  refreshAuthSession,
  setAccessToken,
} from '../../shared/services/api.js';
import { hashPassword, passwordIssues, randomSalt } from '../utils/password.js';
import { firstError, isEmail, isPhone, minLength, required } from '../../shared/utils/validators.js';

const ACCOUNTS_KEY = 'hms_customer_accounts';
const SESSION_KEY = 'hms_customer_session';

// Tài khoản DEMO: khi kết nối Backend thật dùng tài khoản từ `make seed-demo`.
export const DEMO_ACCOUNT = USE_MOCK
  ? { email: 'demo@grandnavy.vn', password: 'Demo@123', customerId: 'KH001' }
  : { email: 'customer1@example.com', password: 'DemoUser123!', customerId: null };

const store = (kind) => {
  try {
    return window[kind];
  } catch {
    return null;
  }
};
const readJson = (storage, key, fallback) => {
  try {
    const raw = storage?.getItem(key);
    return raw ? JSON.parse(raw) : fallback;
  } catch {
    return fallback;
  }
};
const writeJson = (storage, key, value) => {
  try {
    storage?.setItem(key, JSON.stringify(value));
  } catch {
    /* ignore */
  }
};

const normEmail = (e) => String(e || '').trim().toLowerCase();
const loadAccounts = () => readJson(store('localStorage'), ACCOUNTS_KEY, []);
const saveAccounts = (list) => writeJson(store('localStorage'), ACCOUNTS_KEY, list);

async function ensureDemo() {
  const list = loadAccounts();
  if (list.some((a) => a.email === DEMO_ACCOUNT.email)) return list;
  const salt = randomSalt();
  const demo = {
    id: 'TK-DEMO',
    customerId: DEMO_ACCOUNT.customerId,
    email: DEMO_ACCOUNT.email,
    salt,
    passwordHash: await hashPassword(DEMO_ACCOUNT.password, salt),
    createdAt: new Date().toISOString(),
    demo: true,
  };
  const next = [demo, ...list];
  saveAccounts(next);
  return next;
}

export function validateRegister(v) {
  const errors = {};
  const set = (k, msg) => msg && (errors[k] = msg);
  set('fullName', firstError(required(v.fullName, 'Họ tên'), minLength(v.fullName, 2, 'Họ tên')));
  set('email', firstError(required(v.email, 'Email'), isEmail(v.email)));
  set('phone', firstError(required(v.phone, 'Số điện thoại'), isPhone(v.phone)));
  const issues = passwordIssues(v.password);
  if (!v.password) errors.password = 'Mật khẩu không được để trống';
  else if (issues.length) errors.password = `Mật khẩu cần: ${issues.join(', ').toLowerCase()}`;
  if (!v.confirmPassword) errors.confirmPassword = 'Vui lòng nhập lại mật khẩu';
  else if (v.confirmPassword !== v.password) errors.confirmPassword = 'Mật khẩu nhập lại không khớp';
  if (!v.agree) errors.agree = 'Bạn cần đồng ý với điều khoản để tiếp tục';
  return errors;
}

export function validateLogin(v) {
  const errors = {};
  const e = firstError(required(v.email, 'Email'), isEmail(v.email));
  if (e) errors.email = e;
  if (!v.password) errors.password = 'Mật khẩu không được để trống';
  return errors;
}

const toMockView = (account) => {
  const customer = customerService.internal.get().find((c) => c.id === account.customerId) || null;
  return {
    account: { id: account.id, email: account.email, customerId: account.customerId, demo: Boolean(account.demo) },
    customer,
  };
};

function mapMeToCustomerSession(me, fallbackUser = null) {
  const u = me?.user || fallbackUser || {};
  const c = me?.customer || null;
  const customer = c
    ? {
        id: c.id,
        fullName: c.fullName || u.displayName || '',
        email: c.email || u.email || '',
        phone: c.phone || '',
        idNumber: c.governmentId || '',
        governmentId: c.governmentId || '',
        nationality: c.nationalityCode || 'VN',
        nationalityCode: c.nationalityCode || 'VN',
        address: c.address || '',
        version: c.version ?? 1,
      }
    : {
        id: u.id,
        fullName: u.displayName || '',
        email: u.email || '',
        phone: '',
        idNumber: '',
        nationality: 'VN',
        address: '',
      };

  return {
    account: {
      id: u.id,
      email: u.email || '',
      customerId: customer.id,
      kind: u.kind || 'customer',
      demo: false,
    },
    customer,
  };
}

async function fetchCustomerMe(fallbackUser = null) {
  const { data } = await api.get('/me');
  return mapMeToCustomerSession(data, fallbackUser);
}

const customerAuthService = {
  // Khôi phục phiên mock (chỉ chạy khi USE_MOCK=true).
  restoreSession() {
    if (!USE_MOCK) return null;
    const accountId =
      readJson(store('localStorage'), SESSION_KEY, null) || readJson(store('sessionStorage'), SESSION_KEY, null);
    if (!accountId) return null;
    const account = loadAccounts().find((a) => a.id === accountId);
    return account ? toMockView(account) : null;
  },

  async restoreSessionAsync() {
    if (USE_MOCK) return this.restoreSession();
    try {
      const data = await refreshAuthSession();
      if (!data?.accessToken || data?.user?.kind !== 'customer') {
        clearAccessToken();
        return null;
      }
      return await fetchCustomerMe(data.user);
    } catch {
      clearAccessToken();
      return null;
    }
  },

  async register(values) {
    const errors = validateRegister(values);
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

    if (USE_MOCK) {
      await delay(300);
      const accounts = await ensureDemo();
      const email = normEmail(values.email);
      if (accounts.some((a) => a.email === email)) {
        throw Object.assign(new Error('Email này đã được đăng ký. Hãy đăng nhập hoặc dùng email khác.'), {
          fields: { email: 'Email đã được đăng ký' },
        });
      }
      const customer = await customerService.create({
        fullName: values.fullName.trim(),
        phone: values.phone.replace(/[\s.-]/g, ''),
        email,
        idNumber: '',
        nationality: 'Việt Nam',
        address: '',
        source: 'online',
      });
      const salt = randomSalt();
      const account = {
        id: `TK${String(accounts.length + 1).padStart(4, '0')}`,
        customerId: customer.id,
        email,
        salt,
        passwordHash: await hashPassword(values.password, salt),
        createdAt: new Date().toISOString(),
      };
      saveAccounts([...accounts, account]);
      persistOnlineData();
      this.startSession(account.id, true);
      return toMockView(account);
    }

    const { data } = await api.post('/auth/register', {
      email: normEmail(values.email),
      password: values.password,
      displayName: values.fullName.trim(),
      phone: values.phone.replace(/[\s.-]/g, ''),
    });

    setAccessToken(data.accessToken);
    return fetchCustomerMe(data.user);
  },

  async login({ email, password, remember }) {
    const errors = validateLogin({ email, password });
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

    if (USE_MOCK) {
      await delay(300);
      const accounts = await ensureDemo();
      const account = accounts.find((a) => a.email === normEmail(email));
      const fail = () => new Error('Email hoặc mật khẩu không đúng');
      if (!account) throw fail();
      if ((await hashPassword(password, account.salt)) !== account.passwordHash) throw fail();
      this.startSession(account.id, Boolean(remember));
      return toMockView(account);
    }

    const { data } = await api.post('/auth/login', {
      email: normEmail(email),
      password,
    });

    if (data?.user?.kind !== 'customer') {
      setAccessToken(data?.accessToken);
      await api.post('/auth/logout', undefined, { _skipAuthRefresh: true }).catch(() => {});
      clearAccessToken();
      throw new Error('Tài khoản nhân viên vui lòng đăng nhập tại trang quản trị (/admin/login)');
    }

    setAccessToken(data.accessToken);
    return fetchCustomerMe(data.user);
  },

  startSession(accountId, remember) {
    if (!USE_MOCK) return;
    this.logoutMock();
    writeJson(store(remember ? 'localStorage' : 'sessionStorage'), SESSION_KEY, accountId);
  },

  logoutMock() {
    ['localStorage', 'sessionStorage'].forEach((k) => {
      try {
        store(k)?.removeItem(SESSION_KEY);
      } catch {
        /* ignore */
      }
    });
  },

  async logout() {
    if (USE_MOCK) {
      this.logoutMock();
      return;
    }
    try {
      await api.post('/auth/logout', undefined, { _skipAuthRefresh: true });
    } catch {
      /* ignore */
    } finally {
      clearAccessToken();
    }
  },

  async updateProfile(customerId, values) {
    const errors = {};
    const name = firstError(required(values.fullName, 'Họ tên'), minLength(values.fullName, 2, 'Họ tên'));
    const phone = firstError(required(values.phone, 'Số điện thoại'), isPhone(values.phone));
    if (name) errors.fullName = name;
    if (phone) errors.phone = phone;
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

    if (USE_MOCK) {
      const updated = await customerService.update(customerId, {
        fullName: values.fullName.trim(),
        phone: values.phone.replace(/[\s.-]/g, ''),
        nationality: values.nationality,
        address: (values.address || '').trim(),
      });
      persistOnlineData();
      return updated;
    }

    const payload = {
      displayName: values.fullName.trim(),
      fullName: values.fullName.trim(),
      phone: values.phone.replace(/[\s.-]/g, ''),
      address: (values.address || '').trim(),
    };
    if (values.nationalityCode) payload.nationalityCode = values.nationalityCode;
    if (values.governmentId !== undefined) payload.governmentId = values.governmentId.trim();

    const { data } = await api.patch('/me', payload);
    return mapMeToCustomerSession(data).customer;
  },

  async changePassword(accountId, { current, next, confirm }) {
    const errors = {};
    if (!current) errors.current = 'Vui lòng nhập mật khẩu hiện tại';
    const issues = passwordIssues(next);
    if (!next) errors.next = 'Vui lòng nhập mật khẩu mới';
    else if (issues.length) errors.next = `Mật khẩu cần: ${issues.join(', ').toLowerCase()}`;
    if (next && next === current) errors.next = 'Mật khẩu mới phải khác mật khẩu hiện tại';
    if (!confirm) errors.confirm = 'Vui lòng nhập lại mật khẩu mới';
    else if (confirm !== next) errors.confirm = 'Mật khẩu nhập lại không khớp';
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

    if (USE_MOCK) {
      await delay(300);
      const accounts = loadAccounts();
      const account = accounts.find((a) => a.id === accountId);
      if (!account) throw new Error('Không tìm thấy tài khoản');
      if ((await hashPassword(current, account.salt)) !== account.passwordHash) {
        throw Object.assign(new Error('Mật khẩu hiện tại không đúng'), {
          fields: { current: 'Mật khẩu hiện tại không đúng' },
        });
      }
      const salt = randomSalt();
      const passwordHash = await hashPassword(next, salt);
      saveAccounts(accounts.map((a) => (a.id === accountId ? { ...a, salt, passwordHash } : a)));
      return;
    }

    await api.post('/me/password', {
      currentPassword: current,
      newPassword: next,
    });
  },

  async requestPasswordReset(email) {
    if (USE_MOCK) {
      await delay(400);
      return { status: 'accepted' };
    }
    const { data } = await api.post('/auth/password-reset-requests', {
      email: normEmail(email),
    });
    return data;
  },
};

export default customerAuthService;
