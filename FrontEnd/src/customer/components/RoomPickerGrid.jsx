import { BedDouble, CheckCircle2, Clock, Loader2, Lock, RefreshCw, Wrench } from 'lucide-react';
import { BOOKING_POLICY } from '../data/bookingPolicy.js';

const STATE_META = {
  available: {
    label: 'Còn trống',
    dot: 'bg-emerald-500',
    card: 'border-emerald-200 bg-white text-brand hover:border-accent hover:bg-accent-soft/30 cursor-pointer',
    badge: 'bg-emerald-50 text-emerald-700',
    icon: BedDouble,
  },
  holding: {
    label: 'Đang giữ chỗ / Chờ TT',
    dot: 'bg-amber-500',
    card: 'border-amber-200 bg-amber-50/70 text-amber-900 opacity-65 cursor-not-allowed',
    badge: 'bg-amber-100 text-amber-800',
    icon: Clock,
  },
  booked: {
    label: 'Đã đặt / Đang ở',
    dot: 'bg-rose-500',
    card: 'border-rose-200 bg-rose-50/60 text-rose-900 opacity-55 cursor-not-allowed',
    badge: 'bg-rose-100 text-rose-700',
    icon: Lock,
  },
  maintenance: {
    label: 'Đang bảo trì',
    dot: 'bg-slate-400',
    card: 'border-slate-200 bg-slate-100 text-slate-600 opacity-50 cursor-not-allowed',
    badge: 'bg-slate-200 text-slate-600',
    icon: Wrench,
  },
};

export default function RoomPickerGrid({
  rooms = [],
  selectedIds = [],
  loading = false,
  error = '',
  maxSelectable = BOOKING_POLICY.maxRoomsPerBooking,
  onToggle,
  onRefresh,
}) {
  const counts = {
    available: rooms.filter((r) => r.availabilityStatus === 'available').length,
    holding: rooms.filter((r) => r.availabilityStatus === 'holding').length,
    booked: rooms.filter((r) => r.availabilityStatus === 'booked').length,
    maintenance: rooms.filter((r) => r.availabilityStatus === 'maintenance').length,
  };

  return (
    <div className="mt-6 rounded-3xl border border-slate-100 bg-white p-5 shadow-soft sm:p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-base font-bold text-brand">Chọn phòng cụ thể</h3>
          <p className="mt-0.5 text-xs text-muted">
            Chọn tối đa {maxSelectable} phòng còn trống cho khoảng thời gian bạn chọn. Trạng thái được kiểm tra trực tiếp theo lịch nhận/trả phòng.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <span className="rounded-full bg-accent-soft px-3 py-1 text-xs font-bold text-accent">
            Đã chọn: {selectedIds.length} phòng
          </span>
          {onRefresh && (
            <button
              type="button"
              onClick={onRefresh}
              disabled={loading}
              className="inline-flex h-8 w-8 items-center justify-center rounded-full border border-slate-200 text-slate-600 transition hover:border-accent hover:text-accent disabled:opacity-50"
              title="Cập nhật tình trạng phòng"
              aria-label="Cập nhật tình trạng phòng"
            >
              <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
            </button>
          )}
        </div>
      </div>

      {/* Chú thích 4 trạng thái phòng */}
      <div className="mt-4 flex flex-wrap gap-x-4 gap-y-2 border-y border-slate-100 py-3 text-xs text-slate-600">
        {[
          { key: 'available', text: `Còn trống (${counts.available})` },
          { key: 'holding', text: `Đang giữ chỗ / Chờ thanh toán (${counts.holding})` },
          { key: 'booked', text: `Đã đặt / Đang ở (${counts.booked})` },
          { key: 'maintenance', text: `Đang bảo trì (${counts.maintenance})` },
        ].map(({ key, text }) => (
          <span key={key} className="inline-flex items-center gap-1.5">
            <span className={`h-2.5 w-2.5 rounded-full ${STATE_META[key].dot}`} aria-hidden="true" />
            {text}
          </span>
        ))}
      </div>

      {loading && rooms.length === 0 ? (
        <div className="flex items-center justify-center gap-2 py-10 text-sm text-muted">
          <Loader2 size={18} className="animate-spin text-accent" /> Đang kiểm tra danh sách phòng…
        </div>
      ) : error ? (
        <p role="alert" className="mt-4 rounded-2xl bg-red-50 px-4 py-3 text-sm text-danger">
          {error}
        </p>
      ) : rooms.length === 0 ? (
        <p className="py-8 text-center text-sm text-muted">Hạng phòng này chưa có phòng vật lý nào.</p>
      ) : (
        <div className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-3">
          {rooms.map((rm) => {
            const status = rm.availabilityStatus || (rm.selectable ? 'available' : 'booked');
            const meta = STATE_META[status] || STATE_META.booked;
            const selected = selectedIds.includes(rm.id);
            const atLimit = !selected && selectedIds.length >= maxSelectable;
            const disabled = !rm.selectable || atLimit;
            const Icon = selected ? CheckCircle2 : meta.icon;

            return (
              <button
                key={rm.id}
                type="button"
                disabled={disabled}
                onClick={() => rm.selectable && onToggle(rm.id)}
                aria-pressed={selected}
                title={
                  !rm.selectable
                    ? `Phòng ${rm.code}: ${meta.label}`
                    : atLimit
                      ? `Tối đa ${maxSelectable} phòng mỗi lần đặt`
                      : `Chọn phòng ${rm.code}`
                }
                className={`relative flex flex-col items-start rounded-2xl border p-3.5 text-left transition focus:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-1 ${
                  selected
                    ? 'border-accent bg-accent-soft text-brand ring-2 ring-accent/25'
                    : disabled && rm.selectable
                      ? 'cursor-not-allowed border-slate-200 bg-slate-50 text-slate-400 opacity-60'
                      : meta.card
                }`}
              >
                <div className="flex w-full items-center justify-between gap-2">
                  <span className="font-mono text-base font-extrabold">{rm.code}</span>
                  <Icon size={16} className={selected ? 'text-accent' : 'shrink-0 opacity-80'} />
                </div>
                <span className="mt-0.5 text-xs text-muted">Tầng {rm.floor}</span>
                <span
                  className={`mt-2.5 inline-flex items-center rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                    selected ? 'bg-accent text-white' : meta.badge
                  }`}
                >
                  {selected ? 'Đã chọn' : meta.label}
                </span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
