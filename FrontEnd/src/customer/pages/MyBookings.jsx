import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { CalendarX, Check, Clock, Copy, CreditCard, FileText, Info, KeyRound, Landmark, Loader2, MapPin, Phone, Wallet } from 'lucide-react';
import AccountNav from '../components/AccountNav.jsx';
import Photo from '../components/Photo.jsx';
import StatusBadge from '../components/StatusBadge.jsx';
import { EmptyBlock, ErrorBlock } from '../components/States.jsx';
import Modal from '../components/Modal.jsx';
import ConfirmDialog from '../components/ConfirmDialog.jsx';
import { useSettings } from '../../shared/contexts/SettingsContext.jsx';
import { useToast } from '../../shared/contexts/ToastContext.jsx';
import useFetch from '../../shared/hooks/useFetch.js';
import useDocumentTitle from '../hooks/useDocumentTitle.js';
import customerBookingService from '../services/customerBookingService.js';
import invoiceService from '../../shared/services/invoiceService.js';
import walletService, { buildDemoSepayCommand, buildVietQrUrl } from '../../shared/services/walletService.js';
import { CUSTOMER_ROUTES } from '../routes/paths.js';
import { PAYMENT_STATUS } from '../../shared/utils/constants.js';
import { STATUS_TABS, bookingGrandTotal, cancelEligibility, normalizeBookingStatus } from '../utils/bookingRules.js';
import { countNights } from '../utils/bookingSearch.js';
import { formatCurrency, formatDate, formatDateTime, parseMoney } from '../../shared/utils/formatters.js';

const Kv = ({ k, v }) => (
  <div className="flex justify-between gap-4 py-2 text-sm">
    <dt className="text-muted">{k}</dt>
    <dd className="text-right font-medium text-ink">{v || '—'}</dd>
  </div>
);

function BookingCard({ b, checkInTime, freeCancelHours, onDetail, onInvoice, onGuide, onPay, onCancel }) {
  const nights = b.nights || countNights(b.checkIn, b.checkOut);
  const st = normalizeBookingStatus(b.status);
  const rule = cancelEligibility(b, checkInTime, freeCancelHours);
  const canGuide = st === 'pending' || st === 'confirmed' || st === 'checked_in';
  const canPay = st === 'pending';
  const canCancel = st === 'pending' || st === 'confirmed';

  return (
    <article className="overflow-hidden rounded-3xl border border-slate-100 bg-white shadow-soft sm:flex">
      <Photo
        src={b.roomImage}
        variant={(b.roomTypeCode || 'standard').toLowerCase()}
        alt={b.roomTypeName || 'Phòng nghỉ'}
        className="aspect-[16/9] w-full shrink-0 sm:aspect-auto sm:w-56"
      />
      <div className="flex flex-1 flex-col p-5">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p className="font-mono text-sm font-semibold text-accent">{b.referenceCode || b.id}</p>
            <h3 className="mt-0.5 text-lg font-bold text-brand">
              {b.roomTypeName || 'Hạng phòng'}
              {b.roomTypeCode ? <span className="ml-1.5 text-sm font-normal text-muted">({b.roomTypeCode})</span> : null}
            </h3>
          </div>
          <StatusBadge status={b.status} />
        </div>
        <dl className="mt-3 grid gap-x-6 gap-y-1 text-sm sm:grid-cols-3">
          <div>
            <dt className="text-xs text-muted">Nhận phòng</dt>
            <dd className="font-medium">{formatDate(b.checkIn)}</dd>
          </div>
          <div>
            <dt className="text-xs text-muted">Trả phòng</dt>
            <dd className="font-medium">{formatDate(b.checkOut)}</dd>
          </div>
          <div>
            <dt className="text-xs text-muted">Số đêm / Tổng tiền</dt>
            <dd className="font-medium">{nights} đêm, {formatCurrency(bookingGrandTotal(b))}</dd>
          </div>
        </dl>
        {st === 'pending' && b.expiresAt && (
          <p className="mt-2 text-xs text-amber-700">
            Hạn thanh toán: <strong>{formatDateTime(b.expiresAt)}</strong>
          </p>
        )}
        <div className="mt-auto flex flex-wrap gap-2 pt-5">
          {canPay && (
            <button type="button" className="c-btn-primary c-btn-sm" onClick={() => onPay(b)}>
              <CreditCard size={14} /> Thanh toán ngay
            </button>
          )}
          <button type="button" className="c-btn-outline c-btn-sm" onClick={() => onDetail(b)}><Info size={14} /> Chi tiết</button>
          <button type="button" className="c-btn-outline c-btn-sm" onClick={() => onInvoice(b)}><FileText size={14} /> Hóa đơn</button>
          {canGuide && <button type="button" className="c-btn-outline c-btn-sm" onClick={() => onGuide(b)}><KeyRound size={14} /> Hướng dẫn</button>}
          {canCancel && (
            <button type="button" className="c-btn-ghost c-btn-sm !text-danger hover:!bg-red-50" onClick={() => onCancel(b)}>
              <CalendarX size={14} /> Hủy đặt phòng
            </button>
          )}
        </div>
        {canCancel && <p className="mt-2 text-xs text-muted">{rule.reason}</p>}
      </div>
    </article>
  );
}

function PayPendingModal({ booking, onClose, onPaid }) {
  const toast = useToast();
  const [mode, setMode] = useState('wallet');
  const [submitting, setSubmitting] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [loadingIntent, setLoadingIntent] = useState(true);
  const [intent, setIntent] = useState(null);
  const [copied, setCopied] = useState('');
  const [qrFailed, setQrFailed] = useState(false);

  useEffect(() => {
    setQrFailed(false);
  }, [intent?.id]);

  const loadWallet = useCallback(() => walletService.getWallet().catch(() => null), []);
  const { data: wallet, loading: walletLoading, reload: reloadWallet } = useFetch(loadWallet);

  const bookingId = booking?.bookingGroupId ? undefined : booking?.id;
  const bookingGroupId = booking?.bookingGroupId || undefined;

  useEffect(() => {
    if (!booking) return undefined;
    let active = true;
    setLoadingIntent(true);
    setIntent(null);
    customerBookingService
      .getActivePaymentIntent({ bookingId, bookingGroupId })
      .then((existing) => {
        if (active && existing) setIntent(existing);
      })
      .catch(() => {
        /* ignore lookup failure and let user create a new intent */
      })
      .finally(() => {
        if (active) setLoadingIntent(false);
      });
    return () => {
      active = false;
    };
  }, [booking, bookingId, bookingGroupId]);

  if (!booking) return null;
  const total = bookingGrandTotal(booking);
  const balance = parseMoney(wallet?.availableBalance ?? 0);
  const canWallet = balance >= total && total > 0;
  const busy = submitting || cancelling;

  const submitPay = async () => {
    setSubmitting(true);
    try {
      const walletAmount = mode === 'wallet' ? total : 0;
      const res = await customerBookingService.createPaymentIntent({
        bookingId,
        bookingGroupId,
        walletAmount,
      });
      if (res.intent?.status === 'paid') {
        toast.success(`Đã thanh toán thành công cho ${booking.referenceCode}!`);
        onPaid();
        onClose();
      } else {
        setIntent(res.intent);
      }
    } catch (e) {
      if (e?.status === 409) {
        const existing = await customerBookingService
          .getActivePaymentIntent({ bookingId, bookingGroupId })
          .catch(() => null);
        if (existing) {
          setIntent(existing);
          toast.info('Đang hiển thị mã thanh toán đang hoạt động cho đơn này.');
          return;
        }
      }
      toast.error(e.message || 'Không thể tạo yêu cầu thanh toán.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleCancelIntent = async () => {
    if (!intent?.id) return;
    setCancelling(true);
    try {
      await customerBookingService.cancelPaymentIntent(intent.id);
      setIntent(null);
      reloadWallet();
      toast.success('Đã hủy mã thanh toán cũ. Bạn có thể chọn phương thức mới.');
    } catch (e) {
      toast.error(e.message || 'Không thể hủy mã thanh toán hiện tại.');
    } finally {
      setCancelling(false);
    }
  };

  const copyText = async (text, key) => {
    try {
      await navigator.clipboard.writeText(String(text || ''));
      setCopied(key);
      setTimeout(() => setCopied((prev) => (prev === key ? '' : prev)), 1800);
    } catch {
      /* ignore */
    }
  };

  return (
    <Modal
      open
      onClose={busy ? undefined : onClose}
      title={`Thanh toán đặt phòng ${booking.referenceCode}`}
      size="md"
      footer={
        intent ? (
          <>
            <button type="button" className="c-btn-outline" onClick={handleCancelIntent} disabled={busy}>
              {cancelling && <Loader2 size={16} className="animate-spin" />}
              Hủy mã & đổi phương thức
            </button>
            <button type="button" className="c-btn-primary" onClick={() => { onPaid(); onClose(); }} disabled={busy}>
              Đã hiểu
            </button>
          </>
        ) : (
          <>
            <button type="button" className="c-btn-outline" onClick={onClose} disabled={busy}>Đóng</button>
            <button type="button" className="c-btn-primary" onClick={submitPay} disabled={busy || loadingIntent || (mode === 'wallet' && !canWallet)}>
              {submitting && <Loader2 size={16} className="animate-spin" />}
              {mode === 'wallet' ? `Trừ ví ${formatCurrency(total)}` : 'Tạo mã chuyển khoản SePay'}
            </button>
          </>
        )
      }
    >
      {loadingIntent ? (
        <div className="flex items-center justify-center gap-2 py-8 text-sm text-muted">
          <Loader2 size={16} className="animate-spin" />
          Đang kiểm tra mã thanh toán hiện có…
        </div>
      ) : intent ? (() => {
        const qrUrl = intent.bankAmount > 0
          ? buildVietQrUrl({
              bankCode: intent.bankCode || 'VCB',
              receivingAccount: intent.receivingAccount || '0000000000',
              amount: intent.bankAmount,
              reference: intent.bankReference,
              accountName: intent.accountName || '',
            })
          : '';
        return (
          <div className="space-y-3 text-sm">
            <p className="rounded-xl bg-amber-50 px-3 py-2 text-amber-800">
              Quét mã VietQR hoặc chuyển khoản chính xác thông tin dưới đây để hệ thống tự động xác nhận đặt phòng:
            </p>
            {qrUrl && !qrFailed && (
              <div className="flex flex-col items-center rounded-2xl border border-slate-100 bg-surface p-3">
                <img
                  src={qrUrl}
                  alt={`Mã QR thanh toán ${intent.bankReference}`}
                  onError={() => setQrFailed(true)}
                  className="max-h-56 w-auto rounded-xl bg-white p-1 shadow-soft"
                />
              </div>
            )}
            <dl className="divide-y divide-slate-100">
              <Kv
                k="Ngân hàng / Số TK"
                v={
                  <span className="inline-flex flex-col items-end">
                    <span className="font-mono font-bold text-brand">
                      {intent.bankCode || 'VCB'} · {intent.receivingAccount || '0000000000'}
                    </span>
                    {intent.accountName && <span className="text-xs text-muted">{intent.accountName}</span>}
                  </span>
                }
              />
              <Kv k="Số tiền" v={<strong className="text-accent">{formatCurrency(intent.bankAmount)}</strong>} />
              <Kv
                k="Nội dung CK"
                v={
                  <span className="inline-flex items-center gap-2">
                    <strong className="font-mono text-brand">{intent.bankReference}</strong>
                    <button type="button" onClick={() => copyText(intent.bankReference, 'ref')} className="rounded border px-2 py-0.5 text-xs">
                      {copied === 'ref' ? <Check size={12} className="inline text-success" /> : <Copy size={12} className="inline" />}
                    </button>
                  </span>
                }
              />
              {intent.expiresAt && <Kv k="Hết hạn lúc" v={formatDateTime(intent.expiresAt)} />}
            </dl>
            {intent.walletAmount > 0 && (
              <p className="text-xs text-slate-600">
                Đã tạm giữ <strong className="text-brand">{formatCurrency(intent.walletAmount)}</strong> từ ví của bạn. Nếu muốn đổi phương thức, bấm <strong>Hủy mã & đổi phương thức</strong> để hoàn lại tiền tạm giữ vào ví.
              </p>
            )}
            <div>
              <button
                type="button"
                onClick={() => copyText(buildDemoSepayCommand(intent), 'demo')}
                title={buildDemoSepayCommand(intent)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-semibold text-brand hover:border-accent hover:text-accent"
              >
                {copied === 'demo' ? <Check size={13} className="text-success" /> : <Copy size={13} />}
                {copied === 'demo' ? 'Đã chép lệnh demo SePay' : 'Copy lệnh demo SePay'}
              </button>
            </div>
          </div>
        );
      })() : (
        <div className="space-y-4">
          <div className="flex items-center justify-between rounded-xl bg-surface px-4 py-3 text-sm">
            <span className="text-muted">Số tiền cần thanh toán</span>
            <strong className="text-lg text-brand">{formatCurrency(total)}</strong>
          </div>
          <div className="flex items-center justify-between rounded-xl bg-surface px-4 py-3 text-sm">
            <span className="text-muted">Số dư ví khả dụng</span>
            <strong className="text-ink">{walletLoading ? 'Đang tải…' : formatCurrency(balance)}</strong>
          </div>
          <div className="space-y-2">
            <label className={`flex cursor-pointer items-center gap-3 rounded-xl border p-3.5 text-sm ${!canWallet ? 'cursor-not-allowed opacity-60' : mode === 'wallet' ? 'border-accent bg-accent-soft' : 'border-slate-200'}`}>
              <input type="radio" name="paymode" checked={mode === 'wallet'} disabled={!canWallet} onChange={() => setMode('wallet')} />
              <Wallet size={18} className="text-accent" />
              <span>Thanh toán 100% bằng Ví {!canWallet && '(Không đủ số dư)'}</span>
            </label>
            <label className={`flex cursor-pointer items-center gap-3 rounded-xl border p-3.5 text-sm ${mode === 'sepay' ? 'border-accent bg-accent-soft' : 'border-slate-200'}`}>
              <input type="radio" name="paymode" checked={mode === 'sepay'} onChange={() => setMode('sepay')} />
              <Landmark size={18} className="text-accent" />
              <span>Chuyển khoản ngân hàng SePay</span>
            </label>
          </div>
        </div>
      )}
    </Modal>
  );
}

function CustomerInvoiceBody({ booking }) {
  const load = useCallback(async () => {
    const mine = await invoiceService.listMine({ limit: 50 }).catch(() => []);
    const matched = mine.find((inv) => inv.bookingId === booking.id);
    if (!matched) return null;
    return invoiceService.getById(matched.id);
  }, [booking.id]);

  const { data: detail, loading, error } = useFetch(load);

  if (loading) return <p role="status" className="py-6 text-center text-sm text-muted">Đang tải hóa đơn…</p>;
  if (error) return <p role="alert" className="py-6 text-center text-sm text-danger">{error}</p>;

  if (detail?.invoice) {
    const inv = detail.invoice;
    const lines = detail.lines || [];
    const statusLabel = PAYMENT_STATUS[inv.status]?.label || inv.status;
    return (
      <div>
        <div className="flex items-center justify-between">
          <p className="font-mono text-sm font-semibold text-accent">{inv.referenceCode}</p>
          <span className="rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-semibold text-brand">{statusLabel}</span>
        </div>
        <dl className="mt-3 divide-y divide-slate-100">
          {lines.map((line) => (
            <Kv
              key={line.id || line.lineNo}
              k={`${line.description} (${line.quantity})`}
              v={formatCurrency(line.lineTotal)}
            />
          ))}
          <Kv k="Tạm tính (chưa VAT)" v={formatCurrency(inv.subtotalAmount)} />
          <Kv k="Thuế VAT" v={formatCurrency(inv.vatAmount)} />
          <Kv k="Tổng hóa đơn" v={<strong className="text-base text-brand">{formatCurrency(inv.totalAmount)}</strong>} />
          <Kv k="Đã thanh toán" v={<span className="text-success">{formatCurrency(inv.alreadyPaidAmount)}</span>} />
          {inv.remainingDueAmount > 0 && (
            <Kv k="Còn phải thanh toán" v={<strong className="text-amber-700">{formatCurrency(inv.remainingDueAmount)}</strong>} />
          )}
        </dl>
      </div>
    );
  }

  return (
    <div>
      <p className="rounded-xl bg-amber-50 px-3 py-2 text-sm text-amber-800">
        Hóa đơn chính thức được phát hành khi trả phòng. Dưới đây là chi tiết giá chốt tại thời điểm đặt phòng.
      </p>
      <dl className="mt-3 divide-y divide-slate-100">
        <Kv k="Giá mỗi đêm" v={formatCurrency(booking.nightlyRateSnapshot || 0)} />
        <Kv k="Tiền phòng (chưa VAT)" v={formatCurrency(booking.subtotalAmount ?? booking.total)} />
        <Kv k={`Thuế VAT (${Math.round((booking.vatRateSnapshot || 0) * 100)}%)`} v={formatCurrency(booking.vatAmount ?? 0)} />
        <Kv k="Tổng thanh toán" v={<strong className="text-base text-brand">{formatCurrency(bookingGrandTotal(booking))}</strong>} />
      </dl>
    </div>
  );
}

export default function MyBookings() {
  useDocumentTitle('Đặt phòng của tôi');
  const { hotel } = useSettings();
  const toast = useToast();
  const [params, setParams] = useSearchParams();
  const rawTab = params.get('tab') === 'history' ? 'done' : params.get('tab');
  const tab = STATUS_TABS.some((t) => t.key === rawTab) ? rawTab : 'all';

  const load = useCallback(() => customerBookingService.listMine(), []);
  const { data, loading, error, reload, refresh } = useFetch(load);

  const [detail, setDetail] = useState(null);
  const [invoice, setInvoice] = useState(null);
  const [guide, setGuide] = useState(null);
  const [payTarget, setPayTarget] = useState(null);
  const [toCancel, setToCancel] = useState(null);
  const [cancelling, setCancelling] = useState(false);

  const bookings = data || [];
  const counts = useMemo(() => Object.fromEntries(STATUS_TABS.map((t) => [t.key, bookings.filter(t.match).length])), [bookings]);
  const shown = bookings.filter(STATUS_TABS.find((t) => t.key === tab).match);
  const freeCancelHours = Number(hotel.freeCancelHours || 24);

  const requestCancel = (b) => {
    const rule = cancelEligibility(b, hotel.checkInTime, freeCancelHours);
    if (rule.ok) setToCancel({ booking: b, rule });
    else toast.error(rule.reason);
  };

  const doCancel = async () => {
    if (!toCancel) return;
    setCancelling(true);
    try {
      await customerBookingService.cancelMine(toCancel.booking.id);
      toast.success(
        toCancel.rule.freeRefund
          ? `Đã hủy đặt phòng ${toCancel.booking.referenceCode}. Tiền đã thanh toán (nếu có) sẽ được hoàn 100% về ví.`
          : `Đã hủy đặt phòng ${toCancel.booking.referenceCode}.`,
      );
      setToCancel(null);
      refresh();
    } catch (e) {
      toast.error(e.message);
      setToCancel(null);
    } finally {
      setCancelling(false);
    }
  };

  return (
    <div className="c-container grid gap-8 py-10 pb-20 lg:grid-cols-[17rem_1fr] lg:gap-12">
      <aside className="lg:sticky lg:top-24 lg:self-start"><AccountNav active={tab === 'done' ? 'history' : 'bookings'} /></aside>

      <section aria-labelledby="mb-title" className="min-w-0">
        <h1 id="mb-title" className="text-3xl font-extrabold tracking-tight text-brand">{tab === 'done' ? 'Lịch sử đặt phòng' : 'Đặt phòng của tôi'}</h1>

        <div role="tablist" aria-label="Lọc theo trạng thái" className="mt-6 flex gap-2 overflow-x-auto pb-1">
          {STATUS_TABS.map((t) => (
            <button
              key={t.key}
              role="tab"
              type="button"
              aria-selected={tab === t.key}
              onClick={() => setParams(t.key === 'all' ? {} : { tab: t.key }, { replace: true })}
              className={`shrink-0 rounded-full px-4 py-2 text-sm font-semibold transition ${tab === t.key ? 'bg-brand text-white' : 'bg-surface text-slate-600 hover:bg-accent-soft hover:text-accent'}`}
            >
              {t.label}
              {!loading && <span className={`ml-1.5 ${tab === t.key ? 'text-sky-200' : 'text-muted'}`}>{counts[t.key]}</span>}
            </button>
          ))}
        </div>

        <div className="mt-6 space-y-5">
          {loading ? (
            <div role="status" aria-label="Đang tải">{[0, 1].map((i) => <div key={i} className="mb-5 h-44 animate-pulse rounded-3xl bg-slate-100" />)}</div>
          ) : error ? (
            <ErrorBlock message={error} onRetry={reload} />
          ) : shown.length === 0 ? (
            <EmptyBlock
              title={bookings.length === 0 ? 'Bạn chưa có đặt phòng nào' : 'Không có đặt phòng trong mục này'}
              description={bookings.length === 0 ? 'Chọn ngày và hạng phòng để bắt đầu kỳ nghỉ của bạn.' : 'Thử chọn mục khác ở trên.'}
              action={<Link to={CUSTOMER_ROUTES.ROOMS} className="c-btn-primary">Tìm phòng</Link>}
            />
          ) : (
            shown.map((b) => (
              <BookingCard
                key={b.id}
                b={b}
                checkInTime={hotel.checkInTime}
                freeCancelHours={freeCancelHours}
                onDetail={setDetail}
                onInvoice={setInvoice}
                onGuide={setGuide}
                onPay={setPayTarget}
                onCancel={requestCancel}
              />
            ))
          )}
        </div>
      </section>

      <Modal open={Boolean(detail)} onClose={() => setDetail(null)} title={detail ? `Đặt phòng ${detail.referenceCode || detail.id}` : ''} size="md" footer={<button type="button" className="c-btn-outline" onClick={() => setDetail(null)}>Đóng</button>}>
        {detail && (
          <dl className="divide-y divide-slate-100">
            <Kv k="Trạng thái" v={<StatusBadge status={detail.status} />} />
            <Kv k="Hạng phòng" v={`${detail.roomTypeName || 'Hạng phòng'}${detail.roomTypeCode ? ` (${detail.roomTypeCode})` : ''}`} />
            <Kv k="Nhận phòng" v={`${formatDate(detail.checkIn)} từ ${hotel.checkInTime}`} />
            <Kv k="Trả phòng" v={`${formatDate(detail.checkOut)} trước ${hotel.checkOutTime}`} />
            <Kv k="Số đêm" v={`${detail.nights || countNights(detail.checkIn, detail.checkOut)} đêm`} />
            <Kv k="Số khách" v={`${detail.adults || 1} người lớn${detail.children ? `, ${detail.children} trẻ em` : ''}`} />
            <Kv k="Người nhận phòng" v={detail.customerName} />
            <Kv k="Điện thoại" v={detail.phone} />
            {detail.contactEmail && <Kv k="Email" v={detail.contactEmail} />}
            <Kv k="Yêu cầu đặc biệt" v={detail.specialRequest || detail.note} />
            <Kv k="Tiền phòng (chưa VAT)" v={formatCurrency(detail.subtotalAmount ?? detail.total)} />
            <Kv k={`Thuế VAT (${Math.round((detail.vatRateSnapshot || 0) * 100)}%)`} v={formatCurrency(detail.vatAmount ?? 0)} />
            <Kv k="Tổng cộng" v={<strong className="text-brand">{formatCurrency(bookingGrandTotal(detail))}</strong>} />
            {detail.cancelReason && <Kv k="Lý do hủy" v={detail.cancelReason} />}
            <Kv k="Ngày đặt" v={formatDateTime(detail.createdAt)} />
          </dl>
        )}
      </Modal>

      <Modal open={Boolean(invoice)} onClose={() => setInvoice(null)} title={invoice ? `Hóa đơn – ${invoice.referenceCode || invoice.id}` : ''} size="md" footer={<button type="button" className="c-btn-outline" onClick={() => setInvoice(null)}>Đóng</button>}>
        {invoice && <CustomerInvoiceBody booking={invoice} />}
      </Modal>

      <Modal open={Boolean(guide)} onClose={() => setGuide(null)} title="Hướng dẫn nhận phòng" size="md" footer={<button type="button" className="c-btn-outline" onClick={() => setGuide(null)}>Đóng</button>}>
        {guide && (
          <ol className="space-y-4 text-sm text-slate-700">
            <li className="flex gap-3"><Clock size={18} className="mt-0.5 shrink-0 text-accent" /><span>Nhận phòng ngày <strong>{formatDate(guide.checkIn)}</strong> từ <strong>{hotel.checkInTime}</strong>. Trả phòng trước <strong>{hotel.checkOutTime}</strong> ngày {formatDate(guide.checkOut)}.</span></li>
            <li className="flex gap-3"><KeyRound size={18} className="mt-0.5 shrink-0 text-accent" /><span>Đến quầy lễ tân, đọc mã đặt phòng <strong className="font-mono">{guide.referenceCode || guide.id}</strong> và xuất trình CCCD/hộ chiếu của người nhận phòng ({guide.customerName}).</span></li>
            <li className="flex gap-3"><MapPin size={18} className="mt-0.5 shrink-0 text-accent" /><span>{hotel.name}, {hotel.address}.</span></li>
            <li className="flex gap-3"><Phone size={18} className="mt-0.5 shrink-0 text-accent" /><span>Đến muộn hoặc cần hỗ trợ, gọi {hotel.phone}. Lễ tân phục vụ 24/7.</span></li>
            {normalizeBookingStatus(guide.status) === 'pending' && (
              <li className="rounded-xl bg-amber-50 px-3 py-2 text-amber-800">Đặt phòng đang chờ thanh toán / xác nhận. Hãy hoàn tất thanh toán trước thời hạn giữ phòng.</li>
            )}
          </ol>
        )}
      </Modal>

      {payTarget && <PayPendingModal booking={payTarget} onClose={() => setPayTarget(null)} onPaid={refresh} />}

      <ConfirmDialog
        open={Boolean(toCancel)}
        danger
        loading={cancelling}
        title="Hủy đặt phòng"
        confirmText="Hủy đặt phòng"
        cancelText="Giữ đặt phòng"
        message={
          toCancel
            ? `Bạn chắc chắn muốn hủy đặt phòng ${toCancel.booking.referenceCode || toCancel.booking.id} (${formatDate(toCancel.booking.checkIn)})? ${toCancel.rule.reason}`
            : ''
        }
        onConfirm={doCancel}
        onCancel={() => setToCancel(null)}
      />
    </div>
  );
}
