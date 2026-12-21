import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Landmark,
  Loader2,
  Pencil,
  RefreshCw,
  Split,
  Tag,
  Wallet,
  X,
  XCircle,
} from 'lucide-react';
import SearchBooking from '../components/SearchBooking.jsx';
import BookingStepper from '../components/BookingStepper.jsx';
import PriceSummary from '../components/PriceSummary.jsx';
import RoomPickerGrid from '../components/RoomPickerGrid.jsx';
import VietQrCard from '../components/VietQrCard.jsx';
import { TextField } from '../components/FormControls.jsx';
import { EmptyBlock, ErrorBlock } from '../components/States.jsx';
import { useCustomerAuth } from '../contexts/CustomerAuthContext.jsx';
import { useSettings } from '../../shared/contexts/SettingsContext.jsx';
import { useToast } from '../../shared/contexts/ToastContext.jsx';
import useFetch from '../../shared/hooks/useFetch.js';
import useDocumentTitle from '../hooks/useDocumentTitle.js';
import customerRoomService from '../services/customerRoomService.js';
import customerBookingService, {
  PAYMENT_MODES,
  SPECIAL_REQUEST_MAX,
  toNationalityCode,
  validateGuest,
} from '../services/customerBookingService.js';
import walletService, { buildDemoSepayCommand } from '../../shared/services/walletService.js';
import { createIdempotencyKey } from '../../shared/services/api.js';
import { BOOKING_POLICY } from '../data/bookingPolicy.js';
import { CUSTOMER_ROUTES } from '../routes/paths.js';
import { NATIONALITY_OPTIONS, nationalityLabel } from '../../shared/utils/constants.js';
import { countNights, queryToSearch, searchToQuery, totalGuests, validateSearch } from '../utils/bookingSearch.js';
import { formatCurrency, formatDate, parseMoney } from '../../shared/utils/formatters.js';

function useCountdown(expiresAt) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!expiresAt) return undefined;
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [expiresAt]);

  if (!expiresAt) return { secondsLeft: 0, expired: false, label: '00:00' };
  const diff = Math.max(0, Math.floor((new Date(expiresAt).getTime() - now) / 1000));
  const mins = String(Math.floor(diff / 60)).padStart(2, '0');
  const secs = String(diff % 60).padStart(2, '0');
  return { secondsLeft: diff, expired: diff <= 0, label: `${mins}:${secs}` };
}

function ReviewBlock({ title, onEdit, children }) {
  return (
    <section className="rounded-2xl border border-slate-100 p-5">
      <div className="flex items-center justify-between">
        <h3 className="font-bold text-brand">{title}</h3>
        {onEdit && (
          <button type="button" onClick={onEdit} className="inline-flex items-center gap-1 text-sm font-semibold text-accent hover:underline">
            <Pencil size={14} /> Sửa
          </button>
        )}
      </div>
      <div className="mt-3 text-sm text-slate-700">{children}</div>
    </section>
  );
}

const Kv = ({ k, v }) => (
  <div className="flex justify-between gap-4 py-1">
    <dt className="text-muted">{k}</dt>
    <dd className="text-right font-medium text-ink">{v || '—'}</dd>
  </div>
);

function CopyButton({ value, label = 'Sao chép' }) {
  const [copied, setCopied] = useState(false);
  const onCopy = async () => {
    try {
      await navigator.clipboard.writeText(String(value || ''));
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      /* ignore */
    }
  };
  return (
    <button
      type="button"
      onClick={onCopy}
      title={String(value || '')}
      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-semibold text-brand hover:border-accent hover:text-accent"
    >
      {copied ? <Check size={13} className="text-success" /> : <Copy size={13} />}
      {copied ? 'Đã chép' : label}
    </button>
  );
}

function PromotionRevalidationBanner({ className = '' }) {
  return (
    <div
      role="note"
      className={`flex items-start gap-2.5 rounded-2xl border border-amber-200 bg-amber-50/90 px-4 py-3 text-xs leading-relaxed text-amber-900 ${className}`}
    >
      <AlertTriangle size={16} className="mt-0.5 shrink-0 text-amber-600" />
      <div>
        <p>
          Mã giảm giá chỉ được kiểm tra số lượng lần đầu khi bạn áp dụng, và sẽ được <strong>kiểm tra lại khi bạn thanh toán</strong>. Nếu mã đã hết lượt tại thời điểm đó, thanh toán sẽ không áp dụng được mã.
        </p>
        <p className="mt-0.5 italic text-amber-800">
          (Chuyển khoản: nếu mã hết lượt, số tiền bạn đã chuyển sẽ được cộng vào ví.)
        </p>
      </div>
    </div>
  );
}

export default function Booking() {
  const { roomId } = useParams();
  const navigate = useNavigate();
  const { account, customer } = useCustomerAuth();
  const { hotel } = useSettings();
  const toast = useToast();
  const [params, setParams] = useSearchParams();
  const search = useMemo(() => queryToSearch(params), [params]);
  const searchKey = searchToQuery(search);

  const load = useCallback(
    () => customerRoomService.getRoomType(roomId, search, { includeOthers: false }),
    [roomId, searchKey], // eslint-disable-line react-hooks/exhaustive-deps
  );
  const { data, loading, error, reload } = useFetch(load);
  const room = data?.room;
  useDocumentTitle(room ? `Đặt ${room.name}` : 'Đặt phòng');

  const [step, setStep] = useState(1);
  const [quote, setQuote] = useState(null);
  const [quoteLoading, setQuoteLoading] = useState(false);
  const [quoteError, setQuoteError] = useState('');

  // Danh sách phòng vật lý theo lịch [checkIn, checkOut) + danh sách phòng khách chọn
  const [roomList, setRoomList] = useState([]);
  const [roomsLoading, setRoomsLoading] = useState(false);
  const [roomsError, setRoomsError] = useState('');
  const [selectedRoomIds, setSelectedRoomIds] = useState([]);
  const [roomsRefreshTick, setRoomsRefreshTick] = useState(0);
  const preselectedRef = useRef(false);

  const [guest, setGuest] = useState(() => ({
    fullName: customer?.fullName || '',
    email: account?.email || '',
    phone: customer?.phone || '',
    nationality: toNationalityCode(customer?.nationalityCode || customer?.nationality || 'VN'),
    request: '',
  }));
  const [guestErrors, setGuestErrors] = useState({});
  const [agree, setAgree] = useState(false);
  const [agreeError, setAgreeError] = useState('');

  // Redis hold state (Bước 3 -> Bước 4)
  const [hold, setHold] = useState(null);
  const [holding, setHolding] = useState(false);
  const [holdError, setHoldError] = useState('');
  const holdRef = useRef(null);
  holdRef.current = hold;

  // Wallet & payment state (Bước 4)
  const [wallet, setWallet] = useState(null);
  const [walletLoading, setWalletLoading] = useState(false);
  const [paymentMode, setPaymentMode] = useState('wallet');
  const [splitWalletInput, setSplitWalletInput] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState('');
  const [createdTarget, setCreatedTarget] = useState(null); // { mode, bookings, referenceCode, totalAmount, bookingId, bookingGroupId }
  const bookingIdempRef = useRef(createIdempotencyKey());
  const intentIdempRef = useRef(createIdempotencyKey());

  // Promotion state (Bước 4)
  const [promoCodeInput, setPromoCodeInput] = useState('');
  const [appliedPromo, setAppliedPromo] = useState(null);
  const [applyingPromo, setApplyingPromo] = useState(false);
  const [promoError, setPromoError] = useState('');
  const [promoViolations, setPromoViolations] = useState([]);

  // Kết quả (Bước 5)
  const [outcome, setOutcome] = useState(null); // { ok, bookingResult?, intent?, status?, message? }
  const [checkingStatus, setCheckingStatus] = useState(false);
  const pollingInFlightRef = useRef(false);

  const holdTimer = useCountdown(hold?.expiresAt);
  const intentTimer = useCountdown(outcome?.intent?.expiresAt);

  // Kiểm tra ngày nhận/trả phòng (không phụ thuộc search.rooms vì số phòng chọn ở bảng bên dưới)
  const searchErrors = validateSearch({ ...search, rooms: 1 });
  const searchOk = Object.keys(searchErrors).length === 0;
  const effectiveRoomCount = Math.max(1, selectedRoomIds.length);
  const effectiveSearch = useMemo(() => ({ ...search, rooms: effectiveRoomCount }), [search, effectiveRoomCount]);

  // Tải danh sách từng phòng vật lý + trạng thái (trống / giữ chỗ / đã đặt / bảo trì) cho [checkIn, checkOut)
  useEffect(() => {
    if (!room?.roomTypeId || !searchOk) {
      setRoomList([]);
      return undefined;
    }
    let alive = true;
    setRoomsLoading(true);
    setRoomsError('');
    customerBookingService
      .listRoomAvailability({
        roomTypeId: room.roomTypeId,
        checkIn: search.checkIn,
        checkOut: search.checkOut,
      })
      .then((res) => {
        if (!alive) return;
        const list = res?.rooms || [];
        setRoomList(list);
        const selectableIds = new Set(list.filter((r) => r.selectable).map((r) => r.id));
        setSelectedRoomIds((prev) => {
          const validPrev = prev.filter((id) => selectableIds.has(id));
          if (validPrev.length > 0) return validPrev;
          if (!preselectedRef.current && list.length > 0) {
            preselectedRef.current = true;
            const wanted = Math.min(Math.max(1, Number(search.rooms) || 1), BOOKING_POLICY.maxRoomsPerBooking);
            return list.filter((r) => r.selectable).slice(0, wanted).map((r) => r.id);
          }
          return validPrev;
        });
      })
      .catch((err) => {
        if (alive) {
          setRoomList([]);
          setRoomsError(err.message || 'Không thể tải danh sách phòng trống.');
        }
      })
      .finally(() => {
        if (alive) setRoomsLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [room?.roomTypeId, search.checkIn, search.checkOut, searchOk, roomsRefreshTick]); // eslint-disable-line react-hooks/exhaustive-deps

  // Tải báo giá thật từ POST /api/v1/availability/quote theo số phòng đã chọn
  useEffect(() => {
    if (!room?.roomTypeId || !searchOk || selectedRoomIds.length === 0) {
      setQuote(null);
      return undefined;
    }
    let alive = true;
    setQuoteLoading(true);
    setQuoteError('');
    customerBookingService
      .quote({
        roomTypeId: room.roomTypeId,
        rooms: selectedRoomIds.length,
        checkIn: search.checkIn,
        checkOut: search.checkOut,
        adults: search.adults,
        children: search.children,
      })
      .then((q) => {
        if (alive) setQuote(q);
      })
      .catch((err) => {
        if (alive) {
          setQuote(null);
          setQuoteError(err.message || 'Không thể lấy báo giá từ hệ thống.');
        }
      })
      .finally(() => {
        if (alive) setQuoteLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [room?.roomTypeId, search.checkIn, search.checkOut, search.adults, search.children, selectedRoomIds.length, searchOk]); // eslint-disable-line react-hooks/exhaustive-deps

  // Giải phóng hold nếu rời trang khi chưa tạo booking
  const createdRef = useRef(null);
  createdRef.current = createdTarget;
  useEffect(() => {
    return () => {
      if (holdRef.current && !createdRef.current) {
        customerBookingService.releaseHold(holdRef.current.holdId, holdRef.current.holdToken).catch(() => {});
      }
    };
  }, []);

  // Tải số dư ví khi vào bước 4
  const loadWallet = useCallback(async () => {
    setWalletLoading(true);
    try {
      const w = await walletService.getWallet();
      setWallet(w);
    } catch {
      setWallet(null);
    } finally {
      setWalletLoading(false);
    }
  }, []);

  useEffect(() => {
    if (step === 4) loadWallet();
  }, [step, loadWallet]);

  const onSearch = (values) => {
    if (hold) {
      customerBookingService.releaseHold(hold.holdId, hold.holdToken).catch(() => {});
      setHold(null);
    }
    setCreatedTarget(null);
    setAppliedPromo(null);
    setPromoError('');
    setPromoViolations([]);
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      new URLSearchParams(searchToQuery(values)).forEach((v, k) => next.set(k, v));
      return next;
    }, { replace: true });
  };

  const checkPaymentStatus = useCallback(async (silent = false) => {
    if (!outcome?.bookingResult || pollingInFlightRef.current) return;
    pollingInFlightRef.current = true;
    if (!silent) setCheckingStatus(true);
    try {
      // Kiểm tra trực tiếp trạng thái PaymentIntent trước; tránh gọi trùng GET /bookings/:id mỗi nhịp polling.
      if (outcome.intent?.id) {
        const latestIntent = await customerBookingService.getPaymentIntent(outcome.intent.id).catch(() => null);
        if (latestIntent) {
          if (latestIntent.status === 'paid') {
            setOutcome((prev) => ({
              ...prev,
              status: 'confirmed',
              intent: latestIntent,
            }));
            toast.success('Đã nhận thanh toán! Đặt phòng của bạn đã được xác nhận.');
            return;
          }
          if (latestIntent.status === 'failed') {
            setOutcome((prev) => ({
              ...prev,
              status: 'cancelled',
              intent: latestIntent,
            }));
            if (!silent) {
              toast.error('Thanh toán không thành công do mã giảm giá đã hết lượt. Tiền đã được cộng vào ví của bạn.');
            }
            return;
          }
          if (latestIntent.status === 'expired' || latestIntent.status === 'cancelled') {
            setOutcome((prev) => ({
              ...prev,
              intent: latestIntent,
            }));
            if (!silent) {
              toast.info('Mã chuyển khoản đã hết hạn hoặc bị hủy.');
            }
            return;
          }
          // Khi đang chờ chuyển khoản (awaiting_bank_transfer) và là polling ngầm, không cần gọi thêm GET /bookings/:id.
          if (silent) {
            return;
          }
        }
      }

      // Chỉ gọi GET /bookings/:id khi người dùng chủ động bấm nút kiểm tra (hoặc không có intent.id).
      const res = await customerBookingService.getBookingStatus({
        bookingId: outcome.bookingResult.bookingId,
        bookingGroupId: outcome.bookingResult.bookingGroupId,
      });
      const isConfirmed = res.status === 'confirmed' || res.status === 'checked_in';
      setOutcome((prev) => {
        if (prev?.status === res.status && !isConfirmed) return prev;
        return {
          ...prev,
          status: res.status,
          intent: isConfirmed ? { ...prev.intent, status: 'paid' } : prev.intent,
        };
      });
      if (isConfirmed) {
        toast.success('Đã nhận thanh toán! Đặt phòng của bạn đã được xác nhận.');
      } else if (!silent) {
        toast.info('Chưa ghi nhận chuyển khoản. Vui lòng thử kiểm tra lại sau vài giây.');
      }
    } catch (e) {
      if (!silent) toast.error(e.message || 'Không thể kiểm tra trạng thái.');
    } finally {
      pollingInFlightRef.current = false;
      if (!silent) setCheckingStatus(false);
    }
  }, [outcome?.bookingResult, outcome?.intent?.id, toast]);

  // Tự động kiểm tra trạng thái SePay intent ở Bước 5 mỗi 5s (dừng ngay khi đã paid/failed/expired/cancelled hoặc tab ẩn)
  const intentTerminal = ['paid', 'failed', 'expired', 'cancelled'].includes(outcome?.intent?.status);
  useEffect(() => {
    if (step !== 5 || !outcome?.ok || !outcome?.intent?.id) return undefined;
    if (intentTerminal || outcome.status === 'confirmed' || intentTimer.expired) {
      return undefined;
    }
    const timer = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) return;
      checkPaymentStatus(true);
    }, 5000);
    return () => clearInterval(timer);
  }, [step, outcome?.ok, outcome?.intent?.id, outcome?.status, intentTerminal, intentTimer.expired, checkPaymentStatus]);

  // Tự động chuyển về trang đặt phòng khi SePay thất bại vì mã giảm giá hết lượt
  const promoFailedInStep5 =
    step === 5 &&
    outcome?.intent?.status === 'failed' &&
    ['PROMOTION_EXHAUSTED', 'PROMOTION_EXPIRED', 'PROMOTION_CUSTOMER_LIMIT'].includes(outcome?.intent?.failureCode);

  useEffect(() => {
    if (!promoFailedInStep5) return undefined;
    const t = setTimeout(() => {
      navigate(CUSTOMER_ROUTES.ROOMS, { replace: true });
    }, 4500);
    return () => clearTimeout(t);
  }, [promoFailedInStep5, navigate]);

  const back = `${CUSTOMER_ROUTES.ROOMS}?${searchKey}`;

  if (loading && !room) {
    return (
      <div className="c-container py-14" role="status" aria-label="Đang tải">
        <div className="h-10 w-1/2 animate-pulse rounded bg-slate-200" />
        <div className="mt-8 h-96 animate-pulse rounded-3xl bg-slate-100" />
      </div>
    );
  }
  if (error) {
    return (
      <div className="c-container py-14">
        {error.includes('Không tìm thấy') ? (
          <EmptyBlock title="Không tìm thấy hạng phòng" description="Hãy chọn lại hạng phòng từ danh sách." action={<Link to={CUSTOMER_ROUTES.ROOMS} className="c-btn-primary">Xem phòng nghỉ</Link>} />
        ) : (
          <ErrorBlock message={error} onRetry={reload} />
        )}
      </div>
    );
  }
  if (!room) return null;

  const activeQuote = hold?.quote || quote;
  const originalTotalPayable = parseMoney(activeQuote?.totalAmount ?? 0);
  const totalPayable = appliedPromo ? parseMoney(appliedPromo.totalAfter) : originalTotalPayable;
  const isFreeAfterPromo = Boolean(appliedPromo) && totalPayable === 0;
  const availableBalance = parseMoney(wallet?.availableBalance ?? 0);
  const canPayFullWallet = totalPayable > 0 && availableBalance >= totalPayable;
  const canSplit = totalPayable > 0 && availableBalance > 0;
  const selectedRooms = roomList.filter((r) => selectedRoomIds.includes(r.id));
  const selectedRoomCodes = selectedRooms.map((r) => r.code).join(', ');
  const guestsCount = totalGuests(search);
  const guestsFit = selectedRoomIds.length > 0 && guestsCount <= (room.capacity || 2) * selectedRoomIds.length;
  const canContinueRoom = searchOk && selectedRoomIds.length > 0 && guestsFit && (!activeQuote || activeQuote.available);
  const nights = activeQuote?.nights ?? countNights(search.checkIn, search.checkOut);
  const freeCancelHours = Number(hotel.freeCancelHours || 24);

  const toggleRoom = (id) => {
    setSelectedRoomIds((prev) => {
      if (prev.includes(id)) return prev.filter((x) => x !== id);
      if (prev.length >= BOOKING_POLICY.maxRoomsPerBooking) return prev;
      return [...prev, id];
    });
  };

  const setField = (key) => (e) => {
    setGuest((g) => ({ ...g, [key]: e.target.value }));
    setGuestErrors((er) => ({ ...er, [key]: undefined }));
  };

  const goGuestNext = () => {
    const found = validateGuest(guest);
    setGuestErrors(found);
    if (Object.keys(found).length === 0) setStep(3);
  };

  // Bước 3 -> Bước 4: Gọi POST /api/v1/holds để giữ phòng thật trên Redis + PostgreSQL
  const acquireHoldAndContinue = async () => {
    if (!agree) {
      setAgreeError('Vui lòng xác nhận bạn đã đọc chính sách hủy phòng');
      return;
    }
    setAgreeError('');
    setHoldError('');

    // Nếu đã có hold còn hạn thì đi thẳng bước 4
    if (hold && !holdTimer.expired) {
      setStep(4);
      return;
    }

    setHolding(true);
    try {
      const res = await customerBookingService.createHold({
        roomTypeId: room.roomTypeId,
        rooms: selectedRoomIds.length,
        roomIds: selectedRoomIds,
        checkIn: search.checkIn,
        checkOut: search.checkOut,
        adults: search.adults,
        children: search.children,
      });
      setHold(res);
      setCreatedTarget(null);
      setAppliedPromo(null);
      setPromoError('');
      setPromoViolations([]);
      bookingIdempRef.current = createIdempotencyKey();
      intentIdempRef.current = createIdempotencyKey();

      // Tải ví để chọn sẵn phương thức phù hợp
      const w = await walletService.getWallet().catch(() => null);
      setWallet(w);
      const bal = parseMoney(w?.availableBalance ?? 0);
      const tot = parseMoney(res?.quote?.totalAmount ?? totalPayable);
      if (bal >= tot && tot > 0) {
        setPaymentMode('wallet');
      } else if (bal > 0) {
        setPaymentMode('sepay');
        setSplitWalletInput(String(Math.min(bal, Math.max(0, tot - 100000))));
      } else {
        setPaymentMode('sepay');
      }
      setStep(4);
    } catch (e) {
      setHoldError(e.message || 'Không thể giữ phòng lúc này. Vui lòng thử lại.');
    } finally {
      setHolding(false);
    }
  };

  const releaseHoldAndBack = async (targetStep) => {
    if (hold && !createdTarget) {
      await customerBookingService.releaseHold(hold.holdId, hold.holdToken).catch(() => {});
      setHold(null);
    }
    setSubmitError('');
    setStep(targetStep);
  };

  // Đảm bảo đã có booking/booking-group pending từ hold trước khi áp mã giảm giá hoặc tạo payment intent
  const ensurePendingTarget = async () => {
    if (createdTarget) return createdTarget;
    const target = await customerBookingService.submitBookingFromHold({
      hold,
      guest,
      search,
      idempotencyKey: bookingIdempRef.current,
    });
    setCreatedTarget(target);
    return target;
  };

  const handleApplyPromo = async () => {
    const code = promoCodeInput.trim().toUpperCase();
    if (!code || applyingPromo) return;
    if (!hold || holdTimer.expired) {
      setPromoError('Phiên giữ phòng đã hết hạn. Vui lòng giữ phòng lại.');
      return;
    }
    setApplyingPromo(true);
    setPromoError('');
    setPromoViolations([]);
    try {
      const target = await ensurePendingTarget();
      const res = await customerBookingService.applyRoomPromotion({
        bookingId: target.bookingId,
        bookingGroupId: target.bookingGroupId,
        code,
      });
      setAppliedPromo(res);
      intentIdempRef.current = createIdempotencyKey();
      toast.success(`Đã áp dụng mã ${res.code} (-${formatCurrency(res.discountAmount)})`);
    } catch (e) {
      setPromoError(e.message || 'Không thể áp dụng mã giảm giá.');
      setPromoViolations(Array.isArray(e.violations) ? e.violations : []);
    } finally {
      setApplyingPromo(false);
    }
  };

  const handleRemovePromo = async () => {
    if (!createdTarget || applyingPromo) return;
    setApplyingPromo(true);
    setPromoError('');
    setPromoViolations([]);
    try {
      await customerBookingService.removeRoomPromotion({
        bookingId: createdTarget.bookingId,
        bookingGroupId: createdTarget.bookingGroupId,
      });
      setAppliedPromo(null);
      setPromoCodeInput('');
      intentIdempRef.current = createIdempotencyKey();
      toast.info('Đã gỡ mã giảm giá.');
    } catch (e) {
      setPromoError(e.message || 'Không thể gỡ mã giảm giá.');
    } finally {
      setApplyingPromo(false);
    }
  };

  // Bước 4 -> Bước 5: Tạo booking/booking-group từ hold + tạo Payment Intent (Wallet / SePay / Split) hoặc confirm-free (0 đ)
  const confirmAndPay = async () => {
    if (submitting) return;
    if (!hold || holdTimer.expired) {
      setSubmitError('Phiên giữ phòng đã hết hạn. Vui lòng giữ phòng lại để tiếp tục.');
      return;
    }

    if (isFreeAfterPromo) {
      setSubmitting(true);
      setSubmitError('');
      try {
        const target = await ensurePendingTarget();
        await customerBookingService.confirmFreeBooking({
          bookingId: target.bookingId,
          bookingGroupId: target.bookingGroupId,
        });
        setOutcome({
          ok: true,
          bookingResult: { ...target, totalAmount: 0 },
          intent: { status: 'paid', totalAmount: 0, walletAmount: 0, bankAmount: 0 },
          status: 'confirmed',
        });
        setStep(5);
      } catch (e) {
        if (e?.code === 'PROMOTION_EXHAUSTED' || e?.code === 'PROMOTION_EXPIRED' || e?.code === 'PROMOTION_CUSTOMER_LIMIT') {
          setAppliedPromo(null);
          intentIdempRef.current = createIdempotencyKey();
          toast.error('Mã giảm giá đã hết lượt hoặc không còn hiệu lực. Giá đã được khôi phục về giá gốc.');
        }
        setSubmitError(e.message || 'Không thể xác nhận đặt phòng.');
      } finally {
        setSubmitting(false);
      }
      return;
    }

    let walletAmount = 0;
    if (paymentMode === 'wallet') {
      if (!canPayFullWallet) {
        setSubmitError('Số dư ví không đủ để thanh toán toàn bộ đơn đặt phòng.');
        return;
      }
      walletAmount = totalPayable;
    } else if (paymentMode === 'split') {
      walletAmount = parseMoney(splitWalletInput);
      if (walletAmount <= 0 || walletAmount >= totalPayable) {
        setSubmitError(`Số tiền trừ từ ví phải lớn hơn 0 và nhỏ hơn ${formatCurrency(totalPayable)}.`);
        return;
      }
      if (walletAmount > availableBalance) {
        setSubmitError(`Số tiền trừ từ ví vượt quá số dư khả dụng (${formatCurrency(availableBalance)}).`);
        return;
      }
    }

    setSubmitting(true);
    setSubmitError('');
    try {
      const target = await ensurePendingTarget();
      const paymentRes = await customerBookingService.createPaymentIntent(
        {
          bookingId: target.bookingId,
          bookingGroupId: target.bookingGroupId,
          walletAmount,
        },
        intentIdempRef.current,
      );

      const paid = paymentRes?.intent?.status === 'paid';
      setOutcome({
        ok: true,
        bookingResult: { ...target, totalAmount: totalPayable },
        intent: paymentRes.intent,
        status: paid ? 'confirmed' : 'pending',
        hadPromotion: Boolean(appliedPromo),
      });
      setStep(5);
    } catch (e) {
      if (e?.code === 'PROMOTION_EXHAUSTED' || e?.code === 'PROMOTION_EXPIRED' || e?.code === 'PROMOTION_CUSTOMER_LIMIT') {
        setAppliedPromo(null);
        intentIdempRef.current = createIdempotencyKey();
        toast.error('Mã giảm giá đã hết lượt tại thời điểm thanh toán. Ví không bị trừ và giá đã trở về giá gốc.');
      }
      setSubmitError(e.message || 'Không thể hoàn tất đặt phòng và thanh toán.');
    } finally {
      setSubmitting(false);
    }
  };

  const heading = (
    <div className="mb-8">
      <h1 className="text-3xl font-extrabold tracking-tight text-brand sm:text-4xl">Đặt phòng</h1>
      <p className="mt-2 text-muted">Hoàn tất giữ phòng và thanh toán an toàn qua Ví hoặc chuyển khoản SePay.</p>
    </div>
  );

  /* ---------------- Bước 5: Kết quả ---------------- */
  if (step === 5 && outcome) {
    const isPaid = outcome.intent?.status === 'paid' || outcome.status === 'confirmed';
    const intent = outcome.intent;
    const br = outcome.bookingResult;

    if (promoFailedInStep5) {
      return (
        <div className="c-container max-w-3xl py-12">
          <div className="rounded-[2rem] border border-red-100 bg-white p-8 text-center shadow-lift sm:p-12" role="alert">
            <span className="mx-auto flex h-20 w-20 items-center justify-center rounded-full bg-red-50 text-danger">
              <XCircle size={44} />
            </span>
            <h1 className="mt-5 text-2xl font-extrabold text-brand sm:text-3xl">Thanh toán không thành công</h1>
            <p className="mx-auto mt-3 max-w-lg text-sm leading-relaxed text-slate-700">
              Thanh toán không thành công do mã giảm giá đã hết lượt. Tiền đã được cộng vào ví của bạn, vui lòng đặt phòng lại.
            </p>
            <p className="mt-2 text-xs text-muted">Đang tự động chuyển về trang đặt phòng…</p>
            <div className="mt-7 flex flex-wrap justify-center gap-3">
              <Link to={CUSTOMER_ROUTES.ROOMS} className="c-btn-primary c-btn-lg">Đặt phòng lại ngay</Link>
              <Link to={`${CUSTOMER_ROUTES.ACCOUNT}?tab=wallet`} className="c-btn-outline c-btn-lg">Kiểm tra ví của tôi</Link>
            </div>
          </div>
        </div>
      );
    }

    return (
      <div className="c-container max-w-3xl py-12">
        {outcome.ok ? (
          <div className="rounded-[2rem] border border-slate-100 bg-white p-8 shadow-lift sm:p-10">
            <div className="text-center">
              <span className={`mx-auto flex h-20 w-20 items-center justify-center rounded-full ${isPaid ? 'bg-green-50 text-success' : 'bg-amber-50 text-amber-600'}`}>
                {isPaid ? <CheckCircle2 size={44} /> : <Clock size={44} />}
              </span>
              <h1 className="mt-5 text-3xl font-extrabold text-brand">
                {isPaid ? 'Đặt phòng đã được xác nhận!' : 'Chờ thanh toán chuyển khoản SePay'}
              </h1>
              <p className="mx-auto mt-2 max-w-lg text-muted">
                {isPaid
                  ? 'Thanh toán đã hoàn tất. Đặt phòng của bạn đã chuyển sang trạng thái Đã xác nhận.'
                  : 'Vui lòng chuyển khoản đúng số tiền và nội dung tham chiếu bên dưới trước khi hết thời gian giữ phòng.'}
              </p>
            </div>

            {/* Hướng dẫn chuyển khoản SePay nếu chưa paid */}
            {!isPaid && intent && intent.bankAmount > 0 && (
              <div className="mt-7 rounded-2xl border-2 border-accent/30 bg-accent-soft/40 p-6">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="flex items-center gap-2 text-base font-bold text-brand">
                    <Landmark size={18} className="text-accent" /> Thông tin chuyển khoản SePay
                  </h2>
                  {intent.expiresAt && (
                    <span className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-bold ${intentTimer.expired ? 'bg-red-100 text-danger' : 'bg-white text-brand shadow-soft'}`}>
                      <Clock size={13} /> {intentTimer.expired ? 'Đã hết hạn' : `Còn ${intentTimer.label}`}
                    </span>
                  )}
                </div>

                <div className="mt-4 grid gap-5 sm:grid-cols-[232px_1fr] sm:items-start">
                  <VietQrCard
                    bankCode={intent.bankCode || 'VCB'}
                    receivingAccount={intent.receivingAccount || '0000000000'}
                    amount={intent.bankAmount}
                    reference={intent.bankReference}
                    accountName={intent.accountName || ''}
                  />

                  <dl className="space-y-3 text-sm">
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-white px-4 py-3">
                      <div>
                        <dt className="text-xs text-muted">Ngân hàng / Số tài khoản thụ hưởng</dt>
                        <dd className="font-mono text-base font-bold text-brand">
                          {intent.bankCode || 'VCB'} · {intent.receivingAccount || '0000000000'}
                        </dd>
                        {intent.accountName && (
                          <p className="mt-0.5 text-xs font-medium text-slate-600">{intent.accountName}</p>
                        )}
                      </div>
                      <CopyButton value={intent.receivingAccount || '0000000000'} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-white px-4 py-3">
                      <div>
                        <dt className="text-xs text-muted">Số tiền cần chuyển (chính xác)</dt>
                        <dd className="text-lg font-extrabold text-accent">{formatCurrency(intent.bankAmount)}</dd>
                      </div>
                      <CopyButton value={Math.round(intent.bankAmount)} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-white px-4 py-3">
                      <div>
                        <dt className="text-xs text-muted">Nội dung chuyển khoản (bắt buộc giữ nguyên)</dt>
                        <dd className="font-mono text-lg font-extrabold tracking-wider text-brand">{intent.bankReference}</dd>
                      </div>
                      <CopyButton value={intent.bankReference} />
                    </div>
                  </dl>
                </div>

                {intent.walletAmount > 0 && (
                  <p className="mt-3 text-xs text-slate-600">
                    Đã tạm giữ <strong className="text-brand">{formatCurrency(intent.walletAmount)}</strong> từ ví của bạn. Khoản này sẽ tự động tất toán khi nhận đủ chuyển khoản.
                  </p>
                )}

                {/* Banner cảnh báo bắt buộc vị trí #3: màn QR / chuyển khoản SePay */}
                {(outcome.hadPromotion || intent.promotionApplicationId) && (
                  <PromotionRevalidationBanner className="mt-4" />
                )}

                <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
                  <CopyButton value={buildDemoSepayCommand(intent)} label="Copy lệnh demo SePay" />
                  <button type="button" className="c-btn-primary c-btn-sm" onClick={() => checkPaymentStatus(false)} disabled={checkingStatus}>
                    {checkingStatus ? <Loader2 size={15} className="animate-spin" /> : <RefreshCw size={15} />}
                    Kiểm tra trạng thái thanh toán
                  </button>
                </div>
              </div>
            )}

            <div className="mt-7 rounded-2xl bg-surface p-5">
              <p className="text-sm text-muted">{br.mode === 'group' ? 'Mã đặt phòng nhóm' : 'Mã đặt phòng'}</p>
              <div className="mt-1.5 flex flex-wrap gap-2">
                <span className="rounded-lg bg-white px-3 py-1.5 font-mono text-base font-bold text-brand shadow-soft">
                  {br.referenceCode}
                </span>
                {br.mode === 'group' &&
                  br.bookings.map((b) => (
                    <span key={b.id} className="rounded-lg bg-white/80 px-2.5 py-1.5 font-mono text-xs font-semibold text-slate-600">
                      {b.referenceCode}
                    </span>
                  ))}
              </div>
              <dl className="mt-4 divide-y divide-slate-200 text-sm">
                <Kv k="Hạng phòng" v={`${room.name} × ${selectedRoomIds.length || effectiveRoomCount}${selectedRoomCodes ? ` (${selectedRoomCodes})` : ''}`} />
                <Kv k="Nhận phòng" v={`${formatDate(search.checkIn)} từ ${hotel.checkInTime}`} />
                <Kv k="Trả phòng" v={`${formatDate(search.checkOut)} trước ${hotel.checkOutTime}`} />
                <Kv k="Trạng thái" v={isPaid ? 'Đã xác nhận' : 'Chờ thanh toán'} />
                <Kv k="Tổng thanh toán" v={formatCurrency(br.totalAmount)} />
              </dl>
            </div>

            <div className="mt-8 flex flex-wrap justify-center gap-3">
              <Link to={CUSTOMER_ROUTES.MY_BOOKINGS} className="c-btn-primary c-btn-lg">Xem đặt phòng của tôi</Link>
              <Link to={`${CUSTOMER_ROUTES.ACCOUNT}?tab=wallet`} className="c-btn-outline c-btn-lg">Xem ví của tôi</Link>
            </div>
          </div>
        ) : (
          <div className="rounded-[2rem] border border-red-100 bg-white p-8 text-center shadow-lift sm:p-12" role="alert">
            <span className="mx-auto flex h-20 w-20 items-center justify-center rounded-full bg-red-50 text-danger"><XCircle size={44} /></span>
            <h1 className="mt-6 text-3xl font-extrabold text-brand">Chưa thể đặt phòng</h1>
            <p className="mx-auto mt-3 max-w-md text-muted">{outcome.message}</p>
            <div className="mt-8 flex flex-wrap justify-center gap-3">
              <button type="button" className="c-btn-primary c-btn-lg" onClick={() => { setOutcome(null); setStep(1); reload(); }}>Chọn lại ngày hoặc phòng</button>
              <Link to={back} className="c-btn-outline c-btn-lg">Xem hạng phòng khác</Link>
            </div>
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="c-container py-10 pb-20">
      {heading}
      <div className="mb-10">
        <BookingStepper
          current={step}
          onGo={(n) => {
            if (submitting || holding) return;
            if (step === 4 && n < 4) releaseHoldAndBack(n);
            else setStep(n);
          }}
        />
      </div>

      <div className="grid gap-10 lg:grid-cols-[1fr_24rem] lg:gap-12">
        <div>
          {/* ---- Bước 1 ---- */}
          {step === 1 && (
            <section aria-labelledby="step1">
              <h2 id="step1" className="text-2xl font-bold text-brand">Chọn ngày ở và phòng cụ thể</h2>
              <p className="mt-1 text-muted">
                Bạn đang đặt <strong className="text-ink">{room.name}</strong> (tối đa {room.capacity} khách/phòng). Chọn ngày nhận/trả phòng và chọn trực tiếp phòng trống bên dưới.
              </p>
              <div className="mt-6">
                <SearchBooking initial={search} onSearch={onSearch} submitLabel="Cập nhật" className="!shadow-soft" hideRooms autoApply />
              </div>

              {searchOk && (
                <RoomPickerGrid
                  rooms={roomList}
                  selectedIds={selectedRoomIds}
                  loading={roomsLoading}
                  error={roomsError}
                  maxSelectable={BOOKING_POLICY.maxRoomsPerBooking}
                  onToggle={toggleRoom}
                  onRefresh={() => setRoomsRefreshTick((t) => t + 1)}
                />
              )}

              {quoteLoading && (
                <p className="mt-5 flex items-center gap-2 text-sm text-muted">
                  <Loader2 size={16} className="animate-spin text-accent" /> Đang tính báo giá theo phòng đã chọn…
                </p>
              )}

              {quoteError && (
                <p role="alert" className="mt-5 flex items-start gap-2 rounded-2xl bg-red-50 px-4 py-3 text-sm font-medium text-danger">
                  <AlertCircle size={18} className="mt-0.5 shrink-0" /> {quoteError}
                </p>
              )}

              {searchOk && !roomsLoading && !quoteLoading && !quoteError && (
                <p role="status" className={`mt-5 flex items-start gap-2 rounded-2xl px-4 py-3 text-sm font-medium ${canContinueRoom ? 'bg-green-50 text-success' : 'bg-amber-50 text-amber-800'}`}>
                  {canContinueRoom ? <CheckCircle2 size={18} className="mt-0.5 shrink-0" /> : <AlertCircle size={18} className="mt-0.5 shrink-0" />}
                  {selectedRoomIds.length === 0
                    ? 'Vui lòng chọn ít nhất 1 phòng còn trống ở danh sách phía trên để tiếp tục.'
                    : !guestsFit
                      ? `Số khách hiện tại (${guestsCount} khách) vượt sức chứa của ${selectedRoomIds.length} phòng (${room.capacity * selectedRoomIds.length} khách). Hãy chọn thêm phòng hoặc giảm số khách.`
                      : `Đã chọn ${selectedRoomIds.length} phòng (${selectedRoomCodes}) cho ${nights} đêm. Tổng dự kiến ${formatCurrency(totalPayable)} đã gồm VAT.`}
                </p>
              )}

              <div className="mt-8 flex flex-wrap justify-between gap-3">
                <Link to={back} className="c-btn-ghost"><ArrowLeft size={16} /> Chọn hạng phòng khác</Link>
                <button type="button" className="c-btn-primary c-btn-lg" disabled={!canContinueRoom || quoteLoading || roomsLoading} onClick={() => setStep(2)}>
                  Tiếp tục <ArrowRight size={18} />
                </button>
              </div>
            </section>
          )}

          {/* ---- Bước 2 ---- */}
          {step === 2 && (
            <section aria-labelledby="step2">
              <h2 id="step2" className="text-2xl font-bold text-brand">Thông tin khách đại diện</h2>
              <p className="mt-1 text-muted">Thông tin người sẽ nhận phòng. Hệ thống lưu bản chụp độc lập cho từng đặt phòng.</p>
              <form noValidate onSubmit={(e) => { e.preventDefault(); goGuestNext(); }} className="mt-6 grid gap-5 sm:grid-cols-2">
                <TextField className="sm:col-span-2" label="Họ và tên" autoComplete="name" value={guest.fullName} onChange={setField('fullName')} error={guestErrors.fullName} required />
                <TextField label="Email" type="email" autoComplete="email" value={guest.email} onChange={setField('email')} error={guestErrors.email} required />
                <TextField label="Số điện thoại" type="tel" autoComplete="tel" value={guest.phone} onChange={setField('phone')} error={guestErrors.phone} placeholder="0912345678" required />
                <TextField as="select" className="sm:col-span-2" label="Quốc tịch" value={guest.nationality} onChange={setField('nationality')} error={guestErrors.nationality} required>
                  {NATIONALITY_OPTIONS.map((n) => (
                    <option key={n.value} value={n.value}>{n.label}</option>
                  ))}
                </TextField>
                <TextField
                  as="textarea"
                  rows={4}
                  className="sm:col-span-2"
                  label="Yêu cầu đặc biệt"
                  value={guest.request}
                  onChange={setField('request')}
                  error={guestErrors.request}
                  maxLength={SPECIAL_REQUEST_MAX + 50}
                  hint={`Ví dụ: tầng cao, giường phụ, đến muộn. Đã nhập ${guest.request.length}/${SPECIAL_REQUEST_MAX} ký tự.`}
                />
                <div className="mt-2 flex flex-wrap justify-between gap-3 sm:col-span-2">
                  <button type="button" className="c-btn-ghost" onClick={() => setStep(1)}><ArrowLeft size={16} /> Quay lại</button>
                  <button type="submit" className="c-btn-primary c-btn-lg">Tiếp tục <ArrowRight size={18} /></button>
                </div>
              </form>
            </section>
          )}

          {/* ---- Bước 3 ---- */}
          {step === 3 && (
            <section aria-labelledby="step3">
              <h2 id="step3" className="text-2xl font-bold text-brand">Kiểm tra thông tin & Giữ phòng</h2>
              <div className="mt-6 space-y-4">
                <ReviewBlock title="Phòng và thời gian" onEdit={() => setStep(1)}>
                  <dl className="divide-y divide-slate-100">
                    <Kv k="Hạng phòng" v={`${room.name} × ${selectedRoomIds.length}`} />
                    <Kv k="Phòng đã chọn" v={selectedRoomCodes || '—'} />
                    <Kv k="Nhận phòng" v={`${formatDate(search.checkIn)} từ ${hotel.checkInTime}`} />
                    <Kv k="Trả phòng" v={`${formatDate(search.checkOut)} trước ${hotel.checkOutTime}`} />
                    <Kv k="Số đêm" v={`${nights} đêm`} />
                    <Kv k="Số khách" v={`${search.adults} người lớn${search.children ? `, ${search.children} trẻ em` : ''}`} />
                  </dl>
                </ReviewBlock>
                <ReviewBlock title="Thông tin khách hàng" onEdit={() => setStep(2)}>
                  <dl className="divide-y divide-slate-100">
                    <Kv k="Họ và tên" v={guest.fullName} />
                    <Kv k="Email" v={guest.email} />
                    <Kv k="Số điện thoại" v={guest.phone} />
                    <Kv k="Quốc tịch" v={nationalityLabel(guest.nationality)} />
                    <Kv k="Yêu cầu đặc biệt" v={guest.request} />
                  </dl>
                </ReviewBlock>
                <div className="rounded-2xl bg-surface p-5 text-sm text-slate-600">
                  <p className="font-bold text-brand">Chính sách giữ phòng & hủy phòng</p>
                  <ul className="mt-2 list-disc space-y-1 pl-5">
                    <li>Phòng sẽ được giữ tạm thời trong <strong>{selectedRoomIds.length > 1 ? hotel.groupHoldTtlMinutes || 30 : hotel.individualHoldTtlMinutes || 15} phút</strong> để bạn hoàn tất thanh toán.</li>
                    <li>Hủy miễn phí (hoàn 100% tự động về ví) nếu hủy trước giờ nhận phòng ít nhất <strong>{freeCancelHours} giờ</strong>.</li>
                    <li>Hủy trong vòng {freeCancelHours} giờ trước giờ nhận phòng sẽ không được hoàn tiền tự động.</li>
                  </ul>
                  <label className="mt-4 flex cursor-pointer items-start gap-2.5 font-medium text-slate-800">
                    <input
                      type="checkbox"
                      checked={agree}
                      onChange={(e) => { setAgree(e.target.checked); setAgreeError(''); }}
                      aria-invalid={Boolean(agreeError)}
                      className="mt-0.5 h-4 w-4 rounded border-slate-300 text-accent focus:ring-accent"
                    />
                    Tôi đã đọc và đồng ý với chính sách giữ phòng và hủy phòng.
                  </label>
                  {agreeError && <p role="alert" className="mt-2 text-danger">{agreeError}</p>}
                </div>

                {holdError && (
                  <p role="alert" className="flex items-start gap-2 rounded-2xl bg-red-50 px-4 py-3 text-sm font-medium text-danger">
                    <AlertCircle size={18} className="mt-0.5 shrink-0" /> {holdError}
                  </p>
                )}
              </div>
              <div className="mt-8 flex flex-wrap justify-between gap-3">
                <button type="button" className="c-btn-ghost" onClick={() => setStep(2)} disabled={holding}><ArrowLeft size={16} /> Quay lại</button>
                <button type="button" className="c-btn-primary c-btn-lg" onClick={acquireHoldAndContinue} disabled={holding}>
                  {holding ? <><Loader2 size={18} className="animate-spin" /> Đang giữ phòng…</> : <>Giữ phòng & Thanh toán <ArrowRight size={18} /></>}
                </button>
              </div>
            </section>
          )}

          {/* ---- Bước 4: Đếm ngược Hold + Chọn Thanh toán Ví / SePay ---- */}
          {step === 4 && (
            <section aria-labelledby="step4">
              <div className={`mb-6 flex flex-wrap items-center justify-between gap-3 rounded-2xl border px-5 py-4 ${holdTimer.expired ? 'border-red-200 bg-red-50 text-danger' : 'border-amber-200 bg-amber-50 text-amber-900'}`}>
                <div className="flex items-center gap-3">
                  <Clock size={20} className="shrink-0" />
                  <div className="text-sm">
                    {holdTimer.expired ? (
                      <p className="font-bold">Phiên giữ phòng đã hết hạn</p>
                    ) : (
                      <>
                        <p className="font-bold">
                          Đang giữ {hold?.holds?.length || search.rooms} phòng ({(hold?.holds || []).map((h) => h.roomCode).join(', ') || room.code})
                        </p>
                        <p className="text-xs opacity-85">Hoàn tất thanh toán trước khi hết giờ để xác nhận đặt phòng.</p>
                      </>
                    )}
                  </div>
                </div>
                <span className="rounded-xl bg-white px-3.5 py-1.5 font-mono text-lg font-extrabold text-brand shadow-soft">
                  {holdTimer.label}
                </span>
              </div>

              {/* Mã giảm giá tiền phòng (ROOM) */}
              <div className="mb-6 rounded-2xl border border-slate-200 bg-white p-5">
                <div className="flex items-center justify-between gap-2">
                  <h3 className="flex items-center gap-2 text-base font-bold text-brand">
                    <Tag size={17} className="text-accent" /> Mã giảm giá tiền phòng
                  </h3>
                  {appliedPromo && (
                    <button
                      type="button"
                      onClick={handleRemovePromo}
                      disabled={applyingPromo || submitting}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50"
                    >
                      <X size={13} /> Gỡ mã
                    </button>
                  )}
                </div>

                {!appliedPromo ? (
                  <div className="mt-3">
                    <div className="flex gap-2">
                      <input
                        type="text"
                        value={promoCodeInput}
                        onChange={(e) => {
                          setPromoCodeInput(e.target.value.toUpperCase());
                          setPromoError('');
                          setPromoViolations([]);
                        }}
                        placeholder="Nhập mã giảm giá (VD: SUMMER20)"
                        className="c-input flex-1 uppercase"
                        disabled={applyingPromo || submitting || holdTimer.expired}
                      />
                      <button
                        type="button"
                        onClick={handleApplyPromo}
                        disabled={!promoCodeInput.trim() || applyingPromo || submitting || holdTimer.expired}
                        className="c-btn-primary c-btn-sm whitespace-nowrap"
                      >
                        {applyingPromo ? <Loader2 size={15} className="animate-spin" /> : 'Áp dụng'}
                      </button>
                    </div>
                    {promoError && (
                      <div role="alert" className="mt-2.5 rounded-xl bg-red-50 px-3.5 py-2.5 text-xs text-danger">
                        <p className="font-semibold">{promoError}</p>
                        {promoViolations.length > 0 && (
                          <ul className="mt-1 list-disc pl-4">
                            {promoViolations.map((v, idx) => (
                              <li key={`${v.rule}-${idx}`}>{v.message}</li>
                            ))}
                          </ul>
                        )}
                      </div>
                    )}
                  </div>
                ) : (
                  <div className="mt-3 space-y-2.5 text-sm">
                    <div className="rounded-xl bg-emerald-50 p-3.5 text-emerald-900">
                      <div className="flex items-center justify-between font-semibold">
                        <span>Mã đã áp dụng: <span className="font-mono">{appliedPromo.code}</span></span>
                        <span className="text-emerald-700">-{formatCurrency(appliedPromo.discountAmount)}</span>
                      </div>
                      <div className="mt-2 space-y-1 border-t border-emerald-200/70 pt-2 text-xs text-emerald-800">
                        <div className="flex justify-between">
                          <span>Giá gốc (gồm VAT)</span>
                          <span className="line-through">{formatCurrency(originalTotalPayable)}</span>
                        </div>
                        <div className="flex justify-between">
                          <span>Tạm tính sau giảm</span>
                          <span>{formatCurrency(appliedPromo.subtotalAfter)}</span>
                        </div>
                        <div className="flex justify-between">
                          <span>VAT tính lại sau giảm</span>
                          <span>{formatCurrency(appliedPromo.vatAfter)}</span>
                        </div>
                        <div className="flex justify-between text-sm font-bold text-brand">
                          <span>Tổng thanh toán mới</span>
                          <span>{formatCurrency(appliedPromo.totalAfter)}</span>
                        </div>
                      </div>
                      {Array.isArray(appliedPromo.allowedPaymentSources) && appliedPromo.allowedPaymentSources.length > 0 && (
                        <p className="mt-2 text-xs font-medium text-amber-800">
                          Lưu ý nguồn thanh toán được phép: {appliedPromo.allowedPaymentSources.map((s) => (s === 'wallet' ? 'Ví điện tử' : 'Chuyển khoản SePay')).join(', ')}.
                        </p>
                      )}
                    </div>
                    {/* Banner cảnh báo bắt buộc vị trí #1: ngay khi áp mã thành công */}
                    <PromotionRevalidationBanner />
                  </div>
                )}
              </div>

              <h2 id="step4" className="text-2xl font-bold text-brand">
                {isFreeAfterPromo ? 'Xác nhận đặt phòng miễn phí (0 ₫)' : 'Chọn phương thức thanh toán'}
              </h2>

              {/* Banner cảnh báo bắt buộc vị trí #2: ở bước chọn nguồn tiền */}
              {appliedPromo && !isFreeAfterPromo && (
                <PromotionRevalidationBanner className="mt-3" />
              )}

              {!isFreeAfterPromo && (
                <>
              <div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-2xl bg-surface px-4 py-3 text-sm">
                <span className="flex items-center gap-2 text-slate-600">
                  <Wallet size={17} className="text-accent" /> Số dư ví khả dụng:
                </span>
                <span className="font-bold text-brand">
                  {walletLoading ? 'Đang tải…' : formatCurrency(availableBalance)}
                </span>
              </div>

              <fieldset className="mt-5 space-y-3">
                <legend className="sr-only">Phương thức thanh toán</legend>

                {/* 1. Thanh toán 100% bằng ví */}
                <label
                  className={`flex items-start gap-4 rounded-2xl border p-5 transition ${
                    !canPayFullWallet
                      ? 'cursor-not-allowed border-slate-200 bg-slate-50 opacity-70'
                      : paymentMode === 'wallet'
                        ? 'cursor-pointer border-accent bg-accent-soft ring-2 ring-accent/20'
                        : 'cursor-pointer border-slate-200 hover:border-accent'
                  }`}
                >
                  <input
                    type="radio"
                    name="paymentMode"
                    value="wallet"
                    checked={paymentMode === 'wallet'}
                    disabled={!canPayFullWallet}
                    onChange={() => { setPaymentMode('wallet'); setSubmitError(''); }}
                    className="mt-1 h-4 w-4 text-accent focus:ring-accent"
                  />
                  <span className={`flex h-11 w-11 shrink-0 items-center justify-center rounded-xl ${paymentMode === 'wallet' ? 'bg-accent text-white' : 'bg-surface text-accent'}`}>
                    <Wallet size={22} />
                  </span>
                  <span className="flex-1">
                    <span className="block font-bold text-brand">
                      {PAYMENT_MODES.wallet.label}
                      {!canPayFullWallet && (
                        <span className="ml-2 rounded-full bg-slate-200 px-2 py-0.5 text-xs font-semibold text-slate-600">Số dư chưa đủ</span>
                      )}
                    </span>
                    <span className="mt-1 block text-sm text-muted">{PAYMENT_MODES.wallet.hint}</span>
                  </span>
                </label>

                {/* 2. Chuyển khoản SePay 100% */}
                <label
                  className={`flex cursor-pointer items-start gap-4 rounded-2xl border p-5 transition ${
                    paymentMode === 'sepay' ? 'border-accent bg-accent-soft ring-2 ring-accent/20' : 'border-slate-200 hover:border-accent'
                  }`}
                >
                  <input
                    type="radio"
                    name="paymentMode"
                    value="sepay"
                    checked={paymentMode === 'sepay'}
                    onChange={() => { setPaymentMode('sepay'); setSubmitError(''); }}
                    className="mt-1 h-4 w-4 text-accent focus:ring-accent"
                  />
                  <span className={`flex h-11 w-11 shrink-0 items-center justify-center rounded-xl ${paymentMode === 'sepay' ? 'bg-accent text-white' : 'bg-surface text-accent'}`}>
                    <Landmark size={22} />
                  </span>
                  <span className="flex-1">
                    <span className="block font-bold text-brand">{PAYMENT_MODES.sepay.label}</span>
                    <span className="mt-1 block text-sm text-muted">{PAYMENT_MODES.sepay.hint}</span>
                  </span>
                </label>

                {/* 3. Kết hợp Ví + SePay */}
                <label
                  className={`flex items-start gap-4 rounded-2xl border p-5 transition ${
                    !canSplit
                      ? 'cursor-not-allowed border-slate-200 bg-slate-50 opacity-70'
                      : paymentMode === 'split'
                        ? 'cursor-pointer border-accent bg-accent-soft ring-2 ring-accent/20'
                        : 'cursor-pointer border-slate-200 hover:border-accent'
                  }`}
                >
                  <input
                    type="radio"
                    name="paymentMode"
                    value="split"
                    checked={paymentMode === 'split'}
                    disabled={!canSplit}
                    onChange={() => { setPaymentMode('split'); setSubmitError(''); }}
                    className="mt-1 h-4 w-4 text-accent focus:ring-accent"
                  />
                  <span className={`flex h-11 w-11 shrink-0 items-center justify-center rounded-xl ${paymentMode === 'split' ? 'bg-accent text-white' : 'bg-surface text-accent'}`}>
                    <Split size={22} />
                  </span>
                  <span className="flex-1">
                    <span className="block font-bold text-brand">{PAYMENT_MODES.split.label}</span>
                    <span className="mt-1 block text-sm text-muted">{PAYMENT_MODES.split.hint}</span>
                    {paymentMode === 'split' && canSplit && (
                      <div className="mt-3 space-y-2" onClick={(e) => e.stopPropagation()}>
                        <input
                          type="number"
                          min="1000"
                          max={Math.min(availableBalance, Math.max(0, totalPayable - 1000))}
                          step="1"
                          value={splitWalletInput}
                          onChange={(e) => setSplitWalletInput(e.target.value)}
                          placeholder="Nhập số tiền trừ từ ví (VND)"
                          className="c-input bg-white"
                        />
                        <p className="text-xs text-slate-600">
                          Cần chuyển khoản thêm qua SePay:{' '}
                          <strong className="text-brand">{formatCurrency(Math.max(0, totalPayable - parseMoney(splitWalletInput)))}</strong>
                        </p>
                      </div>
                    )}
                  </span>
                </label>
              </fieldset>
                </>
              )}

              {submitError && (
                <p role="alert" className="mt-4 flex items-start gap-2 rounded-2xl bg-red-50 px-4 py-3 text-sm font-medium text-danger">
                  <AlertCircle size={18} className="mt-0.5 shrink-0" /> {submitError}
                </p>
              )}

              <div className="mt-8 flex flex-wrap justify-between gap-3">
                <button type="button" className="c-btn-ghost" onClick={() => releaseHoldAndBack(3)} disabled={submitting}>
                  <ArrowLeft size={16} /> Quay lại & hủy giữ phòng
                </button>
                {holdTimer.expired ? (
                  <button type="button" className="c-btn-primary c-btn-lg" onClick={acquireHoldAndContinue} disabled={holding}>
                    {holding ? <Loader2 size={18} className="animate-spin" /> : <RefreshCw size={18} />} Giữ phòng lại
                  </button>
                ) : (
                  <button type="button" className="c-btn-primary c-btn-lg" onClick={confirmAndPay} disabled={submitting}>
                    {submitting ? (
                      <><Loader2 size={18} className="animate-spin" /> Đang xử lý…</>
                    ) : isFreeAfterPromo ? (
                      <>Xác nhận đặt phòng (0 ₫)</>
                    ) : paymentMode === 'wallet' ? (
                      <>Thanh toán {formatCurrency(totalPayable)}</>
                    ) : (
                      <>Tạo đặt phòng & Lấy mã SePay</>
                    )}
                  </button>
                )}
              </div>
            </section>
          )}
        </div>

        <div className="lg:sticky lg:top-24 lg:self-start">
          <PriceSummary room={room} search={effectiveSearch} quote={activeQuote} promotion={appliedPromo} />
        </div>
      </div>
    </div>
  );
}
