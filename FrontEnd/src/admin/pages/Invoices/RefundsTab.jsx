import { useCallback, useState } from 'react';
import { Loader2, RotateCcw } from 'lucide-react';
import { Input, Select, Textarea } from '../../components/common/FormField.jsx';
import useFetch from '../../../shared/hooks/useFetch.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import bookingService from '../../../shared/services/bookingService.js';
import reconcileService from '../../services/reconcileService.js';
import { formatCurrency, formatDate, parseMoney } from '../../../shared/utils/formatters.js';

export default function RefundsTab() {
  const toast = useToast();
  const loadBookings = useCallback(() => bookingService.getAll({ limit: 100 }), []);
  const { data: bookings, loading } = useFetch(loadBookings);

  const [bookingId, setBookingId] = useState('');
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');
  const [saving, setSaving] = useState(false);

  const list = bookings || [];
  const selected = list.find((b) => b.id === bookingId);
  const maxRefundable = selected ? parseMoney(selected.totalAmount) : 0;

  const submit = async (e) => {
    e.preventDefault();
    const amt = parseMoney(amount);
    if (!bookingId) {
      toast.error('Vui lòng chọn đặt phòng cần hoàn tiền');
      return;
    }
    if (amt <= 0) {
      toast.error('Số tiền hoàn phải lớn hơn 0');
      return;
    }
    if (maxRefundable > 0 && amt > maxRefundable) {
      toast.error(`Số tiền hoàn không được vượt quá số tiền đã thanh toán (${formatCurrency(maxRefundable)})`);
      return;
    }
    if (!reason.trim()) {
      toast.error('Vui lòng nhập lý do hoàn tiền');
      return;
    }
    setSaving(true);
    try {
      await reconcileService.createRefund({ bookingId, amount: amt, reason });
      toast.success(`Đã hoàn ${formatCurrency(amt)} về ví khách hàng cho đặt phòng ${selected?.referenceCode || ''}`);
      setBookingId('');
      setAmount('');
      setReason('');
    } catch (err) {
      toast.error(err.message || 'Không thể thực hiện hoàn tiền');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="card max-w-2xl p-6">
      <h2 className="flex items-center gap-2 text-base font-semibold text-navy-900">
        <RotateCcw size={18} className="text-navy-600" /> Hoàn tiền thủ công về ví khách hàng
      </h2>
      <p className="mt-1 text-sm text-slate-500">
        Ghi nhận hoàn tiền (một phần hoặc toàn phần) cho các đặt phòng đã thanh toán. Số tiền sẽ được cộng trực tiếp vào số dư khả dụng trên ví khách hàng và không vượt quá tổng đã thanh toán ròng.
      </p>

      <form onSubmit={submit} className="mt-5 space-y-4">
        <Select
          label="Đặt phòng"
          value={bookingId}
          onChange={(e) => setBookingId(e.target.value)}
          disabled={loading}
          placeholder={loading ? 'Đang tải danh sách đặt phòng...' : '-- Chọn đặt phòng --'}
          options={list.map((b) => ({
            value: b.id,
            label: `${b.referenceCode} – ${b.customerName} (${formatDate(b.checkIn)} · ${formatCurrency(b.totalAmount)})`,
          }))}
          required
        />
        <Input
          label="Số tiền hoàn (VND)"
          type="number"
          min="1"
          max={maxRefundable > 0 ? maxRefundable : undefined}
          step="1"
          value={amount}
          onChange={(e) => setAmount(e.target.value)}
          placeholder={maxRefundable > 0 ? `Nhập số tiền (tối đa ${formatCurrency(maxRefundable)})` : 'Ví dụ: 500000'}
          hint={maxRefundable > 0 ? `Số tiền tối đa có thể hoàn: ${formatCurrency(maxRefundable)}` : undefined}
          required
        />
        <Textarea
          label="Lý do hoàn tiền"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          placeholder="Ví dụ: Hỗ trợ hoàn phí dịch vụ / chính sách thiện chí..."
          required
        />
        <button type="submit" className="btn-primary" disabled={saving}>
          {saving ? <Loader2 size={16} className="animate-spin" /> : <RotateCcw size={16} />}
          Xác nhận hoàn tiền về ví
        </button>
      </form>
    </div>
  );
}
