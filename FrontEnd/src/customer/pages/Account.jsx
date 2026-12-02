import { useCallback, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { ArrowDownLeft, ArrowUpRight, CalendarCheck, Loader2, Lock, Moon, PlusCircle, RefreshCw, Trophy, Wallet } from 'lucide-react';
import AccountNav from '../components/AccountNav.jsx';
import StatusBadge from '../components/StatusBadge.jsx';
import TopupWalletModal from '../components/TopupWalletModal.jsx';
import { FormAlert, PasswordMeter, TextField } from '../components/FormControls.jsx';
import { ErrorBlock } from '../components/States.jsx';
import { useCustomerAuth } from '../contexts/CustomerAuthContext.jsx';
import { useToast } from '../../shared/contexts/ToastContext.jsx';
import useFetch from '../../shared/hooks/useFetch.js';
import useDocumentTitle from '../hooks/useDocumentTitle.js';
import customerBookingService from '../services/customerBookingService.js';
import walletService, { LEDGER_ENTRY_META } from '../../shared/services/walletService.js';
import { CUSTOMER_ROUTES } from '../routes/paths.js';
import { NATIONALITIES, nationalityLabel } from '../../shared/utils/constants.js';
import { countNights } from '../utils/bookingSearch.js';
import { passwordStrength } from '../utils/password.js';
import { formatCurrency, formatDate, formatDateTime, parseMoney } from '../../shared/utils/formatters.js';
import { bookingGrandTotal, normalizeBookingStatus } from '../utils/bookingRules.js';

const TABS = ['overview', 'wallet', 'profile', 'password'];
const TITLES = {
  overview: 'Tổng quan tài khoản',
  wallet: 'Ví của tôi',
  profile: 'Thông tin cá nhân',
  password: 'Đổi mật khẩu',
};

function Stat({ icon: Icon, value, label }) {
  return (
    <div className="rounded-3xl border border-slate-100 bg-white p-5 shadow-soft">
      <span className="flex h-11 w-11 items-center justify-center rounded-2xl bg-accent-soft text-accent"><Icon size={22} /></span>
      <p className="mt-4 text-3xl font-extrabold text-brand">{value}</p>
      <p className="mt-0.5 text-sm text-muted">{label}</p>
    </div>
  );
}

function Overview() {
  const { customer, account } = useCustomerAuth();
  const load = useCallback(async () => {
    const [bookings, wallet] = await Promise.all([
      customerBookingService.listMine(),
      walletService.getWallet().catch(() => null),
    ]);
    return { bookings, wallet };
  }, []);
  const { data, loading, error, reload } = useFetch(load);
  if (loading) {
    return (
      <div role="status" aria-label="Đang tải" className="grid gap-4 sm:grid-cols-3">
        {[0, 1, 2].map((i) => <div key={i} className="h-36 animate-pulse rounded-3xl bg-slate-100" />)}
      </div>
    );
  }
  if (error) return <ErrorBlock message={error} onRetry={reload} />;

  const bookings = data?.bookings || [];
  const wallet = data?.wallet;
  const counted = bookings.filter((b) => !['cancelled', 'expired'].includes(normalizeBookingStatus(b.status)));
  const upcoming = bookings
    .filter((b) => ['pending', 'confirmed'].includes(normalizeBookingStatus(b.status)))
    .sort((a, b) => a.checkIn.localeCompare(b.checkIn));
  const done = bookings.filter((b) => normalizeBookingStatus(b.status) === 'checked_out');
  const stayedNights = done.reduce((s, b) => s + countNights(b.checkIn, b.checkOut), 0);
  const next = upcoming[0];

  return (
    <div className="space-y-8">
      <div className="grid gap-4 sm:grid-cols-3">
        <Stat icon={CalendarCheck} value={counted.length} label="Tổng số lần đặt phòng" />
        <Stat icon={Trophy} value={upcoming.length} label="Đặt phòng sắp tới" />
        <Stat icon={Moon} value={stayedNights} label="Đêm đã lưu trú" />
      </div>

      {wallet && (
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-3xl border border-accent/20 bg-accent-soft/50 p-6">
          <div className="flex items-center gap-4">
            <span className="flex h-12 w-12 items-center justify-center rounded-2xl bg-accent text-white">
              <Wallet size={24} />
            </span>
            <div>
              <p className="text-xs font-semibold uppercase tracking-wide text-muted">Số dư ví khả dụng</p>
              <p className="text-2xl font-extrabold text-brand">{formatCurrency(wallet.availableBalance)}</p>
              {wallet.heldBalance > 0 && (
                <p className="text-xs text-muted">Đang tạm giữ cho giao dịch chờ: {formatCurrency(wallet.heldBalance)}</p>
              )}
            </div>
          </div>
          <Link to={`${CUSTOMER_ROUTES.ACCOUNT}?tab=wallet`} className="c-btn-primary c-btn-sm">Quản lý ví</Link>
        </div>
      )}

      <section aria-labelledby="next-title">
        <h2 id="next-title" className="text-xl font-bold text-brand">Chuyến đi sắp tới</h2>
        {next ? (
          <div className="mt-4 flex flex-wrap items-center justify-between gap-4 rounded-3xl border border-slate-100 bg-white p-6 shadow-soft">
            <div>
              <p className="font-mono text-sm font-semibold text-accent">{next.referenceCode || next.id}</p>
              <p className="mt-1 text-lg font-bold text-brand">{next.roomTypeName || `Phòng ${next.roomType || ''}`}</p>
              <p className="mt-1 text-sm text-muted">
                {formatDate(next.checkIn)} – {formatDate(next.checkOut)} ({countNights(next.checkIn, next.checkOut)} đêm), {formatCurrency(bookingGrandTotal(next))}
              </p>
            </div>
            <div className="flex items-center gap-3">
              <StatusBadge status={next.status} />
              <Link to={CUSTOMER_ROUTES.MY_BOOKINGS} className="c-btn-outline c-btn-sm">Xem chi tiết</Link>
            </div>
          </div>
        ) : (
          <div className="mt-4 rounded-3xl border border-dashed border-slate-300 p-8 text-center">
            <p className="font-semibold text-brand">Bạn chưa có chuyến đi nào sắp tới</p>
            <Link to={CUSTOMER_ROUTES.ROOMS} className="c-btn-primary mt-4">Tìm phòng</Link>
          </div>
        )}
      </section>

      <section aria-labelledby="info-title">
        <h2 id="info-title" className="text-xl font-bold text-brand">Thông tin tài khoản</h2>
        <dl className="mt-4 grid gap-x-8 gap-y-4 rounded-3xl bg-surface p-6 sm:grid-cols-2">
          {[
            ['Họ và tên', customer.fullName],
            ['Email', account.email],
            ['Số điện thoại', customer.phone],
            ['Quốc tịch', nationalityLabel(customer.nationalityCode || customer.nationality)],
            ['Địa chỉ', customer.address],
            ['Thành viên từ', formatDate(customer.createdAt)],
          ].map(([k, v]) => (
            <div key={k}>
              <dt className="text-xs text-muted">{k}</dt>
              <dd className="mt-0.5 font-semibold text-ink">{v || 'Chưa cập nhật'}</dd>
            </div>
          ))}
        </dl>
      </section>
    </div>
  );
}

function WalletTab() {
  const toast = useToast();
  const [entryType, setEntryType] = useState('');
  const [withdrawAmount, setWithdrawAmount] = useState('');
  const [withdrawNote, setWithdrawNote] = useState('');
  const [withdrawing, setWithdrawing] = useState(false);
  const [withdrawError, setWithdrawError] = useState('');
  const [topupOpen, setTopupOpen] = useState(false);

  const load = useCallback(async () => {
    const [wallet, ledgerRes] = await Promise.all([
      walletService.getWallet(),
      walletService.listLedger({ entryType: entryType || undefined, limit: 50 }),
    ]);
    return { wallet, ledger: ledgerRes.data || [] };
  }, [entryType]);

  const { data, loading, error, reload, refresh } = useFetch(load);

  const handleWithdraw = async (e) => {
    e.preventDefault();
    setWithdrawError('');
    const amount = parseMoney(withdrawAmount);
    if (amount <= 0) {
      setWithdrawError('Vui lòng nhập số tiền rút lớn hơn 0.');
      return;
    }
    if (data?.wallet && amount > data.wallet.availableBalance) {
      setWithdrawError('Số tiền rút vượt quá số dư khả dụng.');
      return;
    }
    setWithdrawing(true);
    try {
      await walletService.withdrawDemo({ amount, note: withdrawNote || 'Rút tiền demo từ website' });
      toast.success(`Đã rút ${formatCurrency(amount)} khỏi ví (Demo)`);
      setWithdrawAmount('');
      setWithdrawNote('');
      refresh();
    } catch (err) {
      setWithdrawError(err.message || 'Không thể thực hiện rút tiền.');
    } finally {
      setWithdrawing(false);
    }
  };

  if (loading && !data) {
    return (
      <div role="status" aria-label="Đang tải ví" className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="h-32 animate-pulse rounded-3xl bg-slate-100" />
          <div className="h-32 animate-pulse rounded-3xl bg-slate-100" />
        </div>
        <div className="h-64 animate-pulse rounded-3xl bg-slate-100" />
      </div>
    );
  }
  if (error) return <ErrorBlock message={error} onRetry={reload} />;

  const wallet = data?.wallet;
  const ledger = data?.ledger || [];

  return (
    <div className="space-y-8">
      {/* Thẻ số dư */}
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="rounded-3xl border border-accent/20 bg-gradient-to-br from-brand to-brand-dark p-6 text-white shadow-lift">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-sky-200">Số dư khả dụng</span>
            <Wallet size={20} className="text-sky-200" />
          </div>
          <p className="mt-3 text-3xl font-extrabold">{formatCurrency(wallet?.availableBalance || 0)}</p>
          <p className="mt-1 text-xs text-sky-200/80">Dùng để thanh toán đặt phòng hoặc hóa đơn lưu trú</p>
          <button
            type="button"
            onClick={() => setTopupOpen(true)}
            className="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-white px-4 py-2 text-sm font-bold text-brand shadow-soft transition hover:bg-sky-50"
          >
            <PlusCircle size={16} className="text-accent" /> Nạp tiền vào ví
          </button>
        </div>

        <div className="rounded-3xl border border-slate-100 bg-white p-6 shadow-soft">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-muted">Đang tạm giữ</span>
            <Lock size={20} className="text-amber-500" />
          </div>
          <p className="mt-3 text-3xl font-extrabold text-brand">{formatCurrency(wallet?.heldBalance || 0)}</p>
          <p className="mt-1 text-xs text-muted">Khoản ví đang giữ cho giao dịch chuyển khoản kết hợp SePay</p>
        </div>
      </div>

      {/* Form rút tiền demo */}
      <section className="rounded-3xl border border-slate-100 bg-white p-6 shadow-soft">
        <h2 className="text-lg font-bold text-brand">Rút tiền từ ví (Demo)</h2>
        <p className="mt-1 text-sm text-muted">
          Mô phỏng rút tiền từ số dư khả dụng. Bạn có thể bấm <strong>Nạp tiền vào ví</strong> ở trên để nạp tự động qua chuyển khoản SePay.
        </p>
        <form onSubmit={handleWithdraw} noValidate className="mt-4 grid gap-4 sm:grid-cols-3">
          {withdrawError && <div className="sm:col-span-3"><FormAlert>{withdrawError}</FormAlert></div>}
          <TextField
            label="Số tiền (VND)"
            type="number"
            min="1000"
            step="10000"
            value={withdrawAmount}
            onChange={(e) => { setWithdrawAmount(e.target.value); setWithdrawError(''); }}
            placeholder="500000"
            required
          />
          <TextField
            label="Ghi chú"
            value={withdrawNote}
            onChange={(e) => setWithdrawNote(e.target.value)}
            placeholder="Ví dụ: Rút về tài khoản cá nhân"
          />
          <div className="flex items-end">
            <button type="submit" className="c-btn-primary w-full py-3" disabled={withdrawing || (wallet?.availableBalance || 0) <= 0}>
              {withdrawing && <Loader2 size={16} className="animate-spin" />} Rút tiền
            </button>
          </div>
        </form>
      </section>

      {/* Lịch sử sổ cái ví */}
      <section className="rounded-3xl border border-slate-100 bg-white p-6 shadow-soft">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-lg font-bold text-brand">Lịch sử giao dịch ví</h2>
          <div className="flex items-center gap-2">
            <select
              value={entryType}
              onChange={(e) => setEntryType(e.target.value)}
              aria-label="Lọc loại giao dịch"
              className="rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
            >
              <option value="">Tất cả loại giao dịch</option>
              {Object.entries(LEDGER_ENTRY_META).map(([k, v]) => (
                <option key={k} value={k}>{v.label}</option>
              ))}
            </select>
            <button type="button" onClick={refresh} className="c-btn-outline c-btn-sm" title="Làm mới">
              <RefreshCw size={15} />
            </button>
          </div>
        </div>

        {ledger.length === 0 ? (
          <p className="mt-6 rounded-2xl bg-surface py-10 text-center text-sm text-muted">Chưa có giao dịch ví nào.</p>
        ) : (
          <div className="mt-4 overflow-x-auto">
            <table className="w-full min-w-[600px] text-left text-sm">
              <thead>
                <tr className="border-b border-slate-100 text-xs uppercase text-muted">
                  <th className="py-3 pr-4 font-semibold">Thời gian</th>
                  <th className="py-3 pr-4 font-semibold">Loại giao dịch</th>
                  <th className="py-3 pr-4 font-semibold">Ghi chú</th>
                  <th className="py-3 pr-4 text-right font-semibold">Số tiền</th>
                  <th className="py-3 text-right font-semibold">Số dư sau GD</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {ledger.map((e) => {
                  const meta = LEDGER_ENTRY_META[e.entryType] || { label: e.entryType, sign: 1 };
                  const isCredit = meta.sign > 0;
                  return (
                    <tr key={e.id}>
                      <td className="whitespace-nowrap py-3 pr-4 text-xs text-muted">{formatDateTime(e.createdAt)}</td>
                      <td className="py-3 pr-4 font-medium text-brand">
                        <span className="inline-flex items-center gap-1.5">
                          {isCredit ? (
                            <ArrowDownLeft size={15} className="text-success" />
                          ) : (
                            <ArrowUpRight size={15} className="text-danger" />
                          )}
                          {meta.label}
                        </span>
                      </td>
                      <td className="py-3 pr-4 text-slate-600">{e.note || '—'}</td>
                      <td className={`whitespace-nowrap py-3 pr-4 text-right font-bold ${isCredit ? 'text-success' : 'text-danger'}`}>
                        {isCredit ? '+' : '-'}{formatCurrency(Math.abs(e.amount))}
                      </td>
                      <td className="whitespace-nowrap py-3 text-right font-medium text-ink">
                        {formatCurrency(e.availableAfter)}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <TopupWalletModal
        open={topupOpen}
        wallet={wallet}
        onClose={() => setTopupOpen(false)}
        onSuccess={refresh}
      />
    </div>
  );
}

function ProfileForm() {
  const { customer, account, updateProfile } = useCustomerAuth();
  const toast = useToast();
  const [values, setValues] = useState({
    fullName: customer.fullName || '',
    phone: customer.phone || '',
    nationality: nationalityLabel(customer.nationalityCode || customer.nationality) || 'Việt Nam',
    address: customer.address || '',
  });
  const [errors, setErrors] = useState({});
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);
  const set = (k) => (e) => {
    setValues((v) => ({ ...v, [k]: e.target.value }));
    setErrors((er) => ({ ...er, [k]: undefined }));
  };

  const submit = async (e) => {
    e.preventDefault();
    setSaving(true);
    setFormError('');
    try {
      await updateProfile(values);
      toast.success('Đã lưu thông tin cá nhân');
    } catch (err) {
      if (err.fields) setErrors(err.fields);
      else setFormError(err.message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate className="grid max-w-2xl gap-5 sm:grid-cols-2">
      <div className="sm:col-span-2"><FormAlert>{formError}</FormAlert></div>
      <TextField className="sm:col-span-2" label="Họ và tên" autoComplete="name" value={values.fullName} onChange={set('fullName')} error={errors.fullName} required />
      <TextField label="Email" value={account.email} readOnly disabled hint="Email đăng nhập không thể thay đổi." />
      <TextField label="Số điện thoại" type="tel" autoComplete="tel" value={values.phone} onChange={set('phone')} error={errors.phone} required />
      <TextField as="select" label="Quốc tịch" value={values.nationality} onChange={set('nationality')}>
        {NATIONALITIES.map((n) => <option key={n} value={n}>{n}</option>)}
      </TextField>
      <TextField label="Địa chỉ" value={values.address} onChange={set('address')} autoComplete="street-address" />
      <div className="sm:col-span-2">
        <button type="submit" className="c-btn-primary c-btn-lg" disabled={saving}>
          {saving && <Loader2 size={18} className="animate-spin" />} Lưu thay đổi
        </button>
      </div>
    </form>
  );
}

function PasswordForm() {
  const { changePassword } = useCustomerAuth();
  const toast = useToast();
  const empty = { current: '', next: '', confirm: '' };
  const [values, setValues] = useState(empty);
  const [errors, setErrors] = useState({});
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);
  const set = (k) => (e) => {
    setValues((v) => ({ ...v, [k]: e.target.value }));
    setErrors((er) => ({ ...er, [k]: undefined }));
  };

  const submit = async (e) => {
    e.preventDefault();
    setSaving(true);
    setFormError('');
    try {
      await changePassword(values);
      setValues(empty);
      setErrors({});
      toast.success('Đã đổi mật khẩu');
    } catch (err) {
      if (err.fields) setErrors(err.fields);
      else setFormError(err.message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate className="max-w-md space-y-5">
      <FormAlert>{formError}</FormAlert>
      <TextField label="Mật khẩu hiện tại" type="password" autoComplete="current-password" value={values.current} onChange={set('current')} error={errors.current} required />
      <div>
        <TextField label="Mật khẩu mới" type="password" autoComplete="new-password" value={values.next} onChange={set('next')} error={errors.next} hint="Tối thiểu 8 ký tự, gồm chữ và số." required />
        <PasswordMeter score={passwordStrength(values.next)} />
      </div>
      <TextField label="Nhập lại mật khẩu mới" type="password" autoComplete="new-password" value={values.confirm} onChange={set('confirm')} error={errors.confirm} required />
      <button type="submit" className="c-btn-primary c-btn-lg" disabled={saving}>
        {saving && <Loader2 size={18} className="animate-spin" />} Đổi mật khẩu
      </button>
    </form>
  );
}

export default function Account() {
  const [params] = useSearchParams();
  const tab = TABS.includes(params.get('tab')) ? params.get('tab') : 'overview';
  useDocumentTitle(TITLES[tab]);
  return (
    <div className="c-container grid gap-8 py-10 pb-20 lg:grid-cols-[17rem_1fr] lg:gap-12">
      <aside className="lg:sticky lg:top-24 lg:self-start"><AccountNav active={tab} /></aside>
      <section aria-labelledby="account-title" className="min-w-0">
        <h1 id="account-title" className="mb-6 text-3xl font-extrabold tracking-tight text-brand">{TITLES[tab]}</h1>
        {tab === 'overview' && <Overview />}
        {tab === 'wallet' && <WalletTab />}
        {tab === 'profile' && <ProfileForm />}
        {tab === 'password' && <PasswordForm />}
      </section>
    </div>
  );
}
