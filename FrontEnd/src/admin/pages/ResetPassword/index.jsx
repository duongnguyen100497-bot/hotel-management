import { useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { AlertCircle, CheckCircle2, Eye, EyeOff, KeyRound, Loader2, Lock } from 'lucide-react';
import Logo from '../../components/common/Logo.jsx';
import { Input } from '../../components/common/FormField.jsx';
import { useSettings } from '../../../shared/contexts/SettingsContext.jsx';
import useForm from '../../hooks/useForm.js';
import authService from '../../services/authService.js';
import { ROUTES } from '../../routes/paths.js';
import { CUSTOMER_ROUTES } from '../../../customer/routes/paths.js';
import { firstError, isStrongPassword, required } from '../../../shared/utils/validators.js';

const validate = (v) => ({
  password: firstError(required(v.password, 'Mật khẩu mới'), isStrongPassword(v.password, 'Mật khẩu mới')),
  confirmPassword: firstError(
    required(v.confirmPassword, 'Xác nhận mật khẩu mới'),
    v.confirmPassword && v.confirmPassword !== v.password ? 'Xác nhận mật khẩu không khớp' : '',
  ),
});

export default function ResetPassword() {
  const [searchParams] = useSearchParams();
  const token = (searchParams.get('token') || '').trim();
  const { hotel } = useSettings();

  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [serverError, setServerError] = useState('');
  const [done, setDone] = useState(false);

  const { values, errors, handleChange, handleSubmit } = useForm(
    { password: '', confirmPassword: '' },
    validate,
  );

  const submit = async ({ password }) => {
    setSubmitting(true);
    setServerError('');
    try {
      await authService.confirmPasswordReset(token, password);
      setDone(true);
    } catch (err) {
      if (err?.status === 401 || err?.status === 422 || err?.status === 409) {
        setServerError(
          'Link đặt lại mật khẩu không hợp lệ hoặc đã hết hạn. Vui lòng yêu cầu gửi lại email quên mật khẩu.',
        );
      } else {
        setServerError(err?.message || 'Không thể đặt lại mật khẩu. Vui lòng thử lại.');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="grid min-h-screen lg:grid-cols-2">
      <div className="relative hidden flex-col justify-between overflow-hidden bg-gradient-to-br from-navy-950 via-navy-900 to-navy-700 p-12 text-white lg:flex">
        <div className="pointer-events-none absolute -right-24 -top-24 h-96 w-96 rounded-full bg-sky-400/10 blur-3xl" />
        <div className="pointer-events-none absolute -bottom-32 -left-20 h-96 w-96 rounded-full bg-sky-300/10 blur-3xl" />
        <Logo size={48} dark />
        <div className="relative max-w-md">
          <div className="mb-4 inline-flex h-12 w-12 items-center justify-center rounded-xl bg-white/10 text-sky-300">
            <KeyRound size={24} />
          </div>
          <h1 className="text-3xl font-semibold leading-tight !text-white">
            Đặt lại mật khẩu tài khoản
          </h1>
          <p className="mt-4 text-sky-200/80">
            Liên kết đặt lại mật khẩu có hiệu lực trong 30 phút và chỉ sử dụng 1 lần. Sau khi đổi mật khẩu thành công, mọi phiên đăng nhập cũ sẽ tự động được thu hồi để bảo vệ tài khoản của bạn.
          </p>
        </div>
        <p className="relative text-xs text-sky-200/60">© {new Date().getFullYear()} {hotel.name}. Bảo lưu mọi quyền.</p>
      </div>

      <div className="flex items-center justify-center bg-white p-6 sm:p-10">
        <div className="w-full max-w-md animate-slide-up">
          <Logo size={44} className="mb-8 lg:hidden" />

          {done ? (
            <div className="rounded-2xl border border-emerald-200 bg-emerald-50/70 p-6 text-center">
              <span className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-emerald-100 text-emerald-600">
                <CheckCircle2 size={24} />
              </span>
              <h2 className="mt-4 text-lg font-semibold text-slate-900">Đặt lại mật khẩu thành công</h2>
              <p className="mt-2 text-sm text-slate-600">
                Toàn bộ phiên đăng nhập cũ đã được đăng xuất. Vui lòng đăng nhập lại bằng mật khẩu mới của bạn.
              </p>
              <div className="mt-5 flex flex-col gap-2 sm:flex-row sm:justify-center">
                <Link to={ROUTES.LOGIN} className="btn-primary">
                  Đăng nhập Quản trị
                </Link>
                <Link to={CUSTOMER_ROUTES.LOGIN} className="btn-secondary">
                  Đăng nhập Khách hàng
                </Link>
              </div>
            </div>
          ) : !token ? (
            <div className="rounded-2xl border border-red-200 bg-red-50/70 p-6 text-center">
              <span className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-red-100 text-red-600">
                <AlertCircle size={24} />
              </span>
              <h2 className="mt-4 text-lg font-semibold text-slate-900">Liên kết đặt lại mật khẩu không hợp lệ</h2>
              <p className="mt-2 text-sm text-slate-600">
                Đường dẫn thiếu mã xác thực. Vui lòng mở trực tiếp liên kết từ email hoặc yêu cầu gửi lại email quên mật khẩu.
              </p>
              <div className="mt-5 flex flex-col gap-2 sm:flex-row sm:justify-center">
                <Link to={ROUTES.LOGIN} className="btn-primary">
                  Đăng nhập Quản trị
                </Link>
                <Link to={CUSTOMER_ROUTES.LOGIN} className="btn-secondary">
                  Đăng nhập Khách hàng
                </Link>
              </div>
            </div>
          ) : (
            <>
              <h2 className="text-2xl font-semibold">Tạo mật khẩu mới</h2>
              <p className="mt-1 text-sm text-slate-500">
                Mật khẩu cần tối thiểu 8 ký tự, bao gồm ít nhất 1 chữ cái và 1 chữ số.
              </p>

              {serverError && (
                <div role="alert" className="mt-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">
                  {serverError}
                </div>
              )}

              <form onSubmit={handleSubmit(submit)} noValidate className="mt-6 space-y-4">
                <div className="relative">
                  <Input
                    label="Mật khẩu mới"
                    name="password"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete="new-password"
                    placeholder="Tối thiểu 8 ký tự (gồm chữ và số)"
                    value={values.password}
                    onChange={handleChange}
                    error={errors.password}
                    className="[&_input]:pl-9 [&_input]:pr-10"
                    required
                  />
                  <Lock size={16} className="pointer-events-none absolute left-3 top-[2.3rem] text-slate-400" />
                  <button
                    type="button"
                    onClick={() => setShowPassword((s) => !s)}
                    className="absolute right-3 top-[2.3rem] text-slate-400 hover:text-slate-600"
                    aria-label={showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'}
                  >
                    {showPassword ? <EyeOff size={17} /> : <Eye size={17} />}
                  </button>
                </div>

                <div className="relative">
                  <Input
                    label="Xác nhận mật khẩu mới"
                    name="confirmPassword"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete="new-password"
                    placeholder="Nhập lại mật khẩu mới"
                    value={values.confirmPassword}
                    onChange={handleChange}
                    error={errors.confirmPassword}
                    className="[&_input]:pl-9"
                    required
                  />
                  <KeyRound size={16} className="pointer-events-none absolute left-3 top-[2.3rem] text-slate-400" />
                </div>

                <button type="submit" disabled={submitting} className="btn-primary w-full py-2.5">
                  {submitting && <Loader2 size={16} className="animate-spin" />}
                  {submitting ? 'Đang cập nhật...' : 'Xác nhận đặt lại mật khẩu'}
                </button>
              </form>

              <p className="mt-6 text-center text-sm text-slate-500">
                Quay lại{' '}
                <Link to={ROUTES.LOGIN} className="font-medium text-navy-600 hover:text-navy-800 hover:underline">
                  Đăng nhập Quản trị
                </Link>
                {' · '}
                <Link to={CUSTOMER_ROUTES.LOGIN} className="font-medium text-navy-600 hover:text-navy-800 hover:underline">
                  Đăng nhập Khách hàng
                </Link>
              </p>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
