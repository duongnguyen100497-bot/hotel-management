import api, {
  clearAccessToken,
  refreshAuthSession,
  setAccessToken,
} from '../../shared/services/api.js';
import { passwordIssues } from '../utils/password.js';
import { firstError, isEmail, isPhone, minLength, required } from '../../shared/utils/validators.js';

// Tài khoản DEMO từ `make seed-demo`.
export const DEMO_ACCOUNT = { email: 'customer1@example.com', password: 'DemoUser123!', customerId: null };

const normEmail = (e) => String(e || '').trim().toLowerCase();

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
  async restoreSessionAsync() {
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

    const { data } = await api.post('/auth/register', {
      email: normEmail(values.email),
      password: values.password,
      displayName: values.fullName.trim(),
      phone: values.phone.replace(/[\s.-]/g, ''),
    });

    setAccessToken(data.accessToken);
    return fetchCustomerMe(data.user);
  },

  async login({ email, password }) {
    const errors = validateLogin({ email, password });
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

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

  async logout() {
    try {
      await api.post('/auth/logout', undefined, { _skipAuthRefresh: true });
    } catch {
      /* ignore */
    } finally {
      clearAccessToken();
    }
  },

  async updateProfile(_customerId, values) {
    const errors = {};
    const name = firstError(required(values.fullName, 'Họ tên'), minLength(values.fullName, 2, 'Họ tên'));
    const phone = firstError(required(values.phone, 'Số điện thoại'), isPhone(values.phone));
    if (name) errors.fullName = name;
    if (phone) errors.phone = phone;
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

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

  async changePassword(_accountId, { current, next, confirm }) {
    const errors = {};
    if (!current) errors.current = 'Vui lòng nhập mật khẩu hiện tại';
    const issues = passwordIssues(next);
    if (!next) errors.next = 'Vui lòng nhập mật khẩu mới';
    else if (issues.length) errors.next = `Mật khẩu cần: ${issues.join(', ').toLowerCase()}`;
    if (next && next === current) errors.next = 'Mật khẩu mới phải khác mật khẩu hiện tại';
    if (!confirm) errors.confirm = 'Vui lòng nhập lại mật khẩu mới';
    else if (confirm !== next) errors.confirm = 'Mật khẩu nhập lại không khớp';
    if (Object.keys(errors).length) throw Object.assign(new Error('Thông tin chưa hợp lệ'), { fields: errors });

    await api.post('/me/password', {
      currentPassword: current,
      newPassword: next,
    });
  },

  async requestPasswordReset(email) {
    const { data } = await api.post('/auth/password-reset-requests', {
      email: normEmail(email),
    });
    return data;
  },
};

export default customerAuthService;
