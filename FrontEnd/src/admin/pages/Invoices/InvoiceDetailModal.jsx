import { useCallback, useEffect, useState } from 'react';
import { CheckCircle2, Loader2, Printer } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import { PaymentStatusBadge } from '../../components/common/StatusBadge.jsx';
import { useSettings } from '../../../shared/contexts/SettingsContext.jsx';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import invoiceService from '../../../shared/services/invoiceService.js';
import { INVOICE_PAYMENT_METHODS, invoicePaymentMethodLabel } from '../../../shared/utils/constants.js';
import { printModalContent } from '../../utils/print.js';
import { formatCurrency, formatDateTime, parseMoney } from '../../../shared/utils/formatters.js';

// Chi tiết hóa đơn bất biến: tải đầy đủ lines, prepaidAllocations, payments & thu phần còn thiếu tại quầy.
export default function InvoiceDetailModal({ invoice, onClose, onPaid }) {
  const { hotel } = useSettings();
  const toast = useToast();

  const [detail, setDetail] = useState(null);
  const [loading, setLoading] = useState(false);
  const [method, setMethod] = useState('cash');
  const [amountInput, setAmountInput] = useState('');
  const [note, setNote] = useState('');
  const [paying, setPaying] = useState(false);

  const loadDetail = useCallback(async (id) => {
    if (!id) return;
    setLoading(true);
    try {
      const res = await invoiceService.getById(id);
      setDetail(res);
      setAmountInput(res?.invoice?.remainingDueAmount > 0 ? String(Math.round(res.invoice.remainingDueAmount)) : '');
    } catch (e) {
      toast.error(e.message || 'Không thể tải chi tiết hóa đơn');
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    if (!invoice?.id) {
      setDetail(null);
      return;
    }
    setMethod('cash');
    setNote('');
    loadDetail(invoice.id);
  }, [invoice?.id, loadDetail]);

  if (!invoice) return null;

  const inv = detail?.invoice || invoice;
  const lines = detail?.lines || [];
  const payments = detail?.payments || [];
  const prepaid = detail?.prepaidAllocations || [];
  const remaining = parseMoney(inv.remainingDueAmount);
  const canPay = inv.status !== 'paid' && remaining > 0;

  const recordPayment = async () => {
    const amt = parseMoney(amountInput);
    if (amt <= 0 || amt > remaining) {
      toast.error(`Số tiền thanh toán phải lớn hơn 0 và không vượt quá ${formatCurrency(remaining)}`);
      return;
    }
    setPaying(true);
    try {
      const res = await invoiceService.recordPayment(inv.id, {
        method,
        amount: amt,
        note: note || `Thu tiền tại quầy (${invoicePaymentMethodLabel(method)})`,
      });
      toast.success(`Đã ghi nhận thanh toán ${formatCurrency(amt)} cho hóa đơn ${inv.referenceCode}`);
      setNote('');
      await loadDetail(inv.id);
      onPaid?.(res.invoice);
    } catch (e) {
      toast.error(e.message || 'Không thể ghi nhận thanh toán');
    } finally {
      setPaying(false);
    }
  };

  return (
    <Modal
      open
      onClose={paying ? undefined : onClose}
      title={`Hóa đơn ${inv.referenceCode || inv.id}`}
      subtitle={`Phát hành lúc ${formatDateTime(inv.issuedAt || inv.createdAt)}`}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={paying}>
            Đóng
          </button>
          <button type="button" className="btn-secondary" onClick={printModalContent}>
            <Printer size={16} /> In hóa đơn
          </button>
        </>
      }
    >
      <div className="text-sm">
        <div className="flex flex-col gap-3 border-b border-slate-200 pb-4 sm:flex-row sm:items-start sm:justify-between">
          <div>
            <p className="text-lg font-bold text-navy-900">{hotel.name}</p>
            <p className="text-slate-500">{hotel.address}</p>
            <p className="text-slate-500">
              {hotel.phone} · {hotel.email}
            </p>
          </div>
          <div className="sm:text-right">
            <p className="text-xl font-bold uppercase tracking-wide text-navy-800">Hóa đơn</p>
            <p className="font-mono font-semibold text-slate-700">{inv.referenceCode}</p>
            <div className="mt-1">
              <PaymentStatusBadge status={inv.status} />
            </div>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-x-6 gap-y-1.5 py-4 sm:grid-cols-2">
          {invoice.customerName && (
            <p>
              <span className="text-slate-400">Khách hàng: </span>
              <b className="text-slate-800">{invoice.customerName}</b>
            </p>
          )}
          <p>
            <span className="text-slate-400">Mã đặt phòng: </span>
            <b className="font-mono text-xs text-slate-800">{inv.bookingId}</b>
          </p>
          {inv.paidAt && (
            <p>
              <span className="text-slate-400">Tất toán lúc: </span>
              <b className="text-slate-800">{formatDateTime(inv.paidAt)}</b>
            </p>
          )}
        </div>

        {/* Danh sách dòng hóa đơn bất biến */}
        <div className="overflow-x-auto">
          {loading && !detail ? (
            <p className="py-6 text-center text-slate-400">Đang tải chi tiết hóa đơn...</p>
          ) : (
            <table className="w-full min-w-[520px] text-left">
              <thead>
                <tr className="border-y border-slate-200 bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
                  <th className="px-3 py-2 font-semibold">Hạng mục</th>
                  <th className="px-3 py-2 text-right font-semibold">SL</th>
                  <th className="px-3 py-2 text-right font-semibold">Đơn giá</th>
                  <th className="px-3 py-2 text-right font-semibold">VAT</th>
                  <th className="px-3 py-2 text-right font-semibold">Thành tiền</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {lines.map((line) => (
                  <tr key={line.id || line.lineNo}>
                    <td className="px-3 py-2">{line.description}</td>
                    <td className="px-3 py-2 text-right">{line.quantity}</td>
                    <td className="px-3 py-2 text-right">{formatCurrency(line.unitPrice)}</td>
                    <td className="px-3 py-2 text-right text-slate-500">
                      {Math.round(line.vatRate * 100)}% ({formatCurrency(line.vatAmount)})
                    </td>
                    <td className="px-3 py-2 text-right font-medium">{formatCurrency(line.lineTotal)}</td>
                  </tr>
                ))}
                {lines.length === 0 && (
                  <tr>
                    <td colSpan={5} className="px-3 py-4 text-center text-slate-400">
                      Không có dòng hạng mục.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          )}
        </div>

        {/* Tổng hợp tiền & VAT */}
        <div className="ml-auto mt-4 w-full space-y-1.5 sm:w-80">
          <div className="flex justify-between text-slate-600">
            <span>Tạm tính (chưa VAT)</span>
            <span>{formatCurrency(inv.subtotalAmount)}</span>
          </div>
          <div className="flex justify-between text-slate-600">
            <span>Thuế VAT</span>
            <span>{formatCurrency(inv.vatAmount)}</span>
          </div>
          <div className="flex justify-between border-t border-slate-200 pt-2 text-base font-bold text-navy-900">
            <span>Tổng hóa đơn</span>
            <span>{formatCurrency(inv.totalAmount)}</span>
          </div>
          <div className="flex justify-between text-emerald-700">
            <span>Đã thanh toán (trả trước + tại quầy)</span>
            <span>- {formatCurrency(inv.alreadyPaidAmount)}</span>
          </div>
          <div className="flex justify-between border-t border-slate-200 pt-2 text-base font-bold text-amber-700">
            <span>Còn phải thu</span>
            <span>{formatCurrency(remaining)}</span>
          </div>
        </div>

        {/* Lịch sử thanh toán trước & tại quầy */}
        {(prepaid.length > 0 || payments.length > 0) && (
          <div className="mt-5 space-y-2 rounded-xl bg-slate-50 p-4 text-xs">
            <p className="font-semibold uppercase tracking-wide text-slate-500">Lịch sử thanh toán</p>
            {prepaid.map((a) => (
              <div key={a.id} className="flex items-center justify-between text-slate-600">
                <span>
                  Thanh toán trước ({a.source === 'wallet' ? 'Ví khách hàng' : 'Chuyển khoản SePay'}) · {formatDateTime(a.settledAt)}
                </span>
                <span className="font-semibold text-emerald-700">{formatCurrency(a.amount)}</span>
              </div>
            ))}
            {payments.map((p) => (
              <div key={p.id} className="flex items-center justify-between text-slate-600">
                <span>
                  <span className="font-mono">{p.referenceCode}</span> · {invoicePaymentMethodLabel(p.method)} · {formatDateTime(p.recordedAt)}
                </span>
                <span className="font-semibold text-emerald-700">{formatCurrency(p.amount)}</span>
              </div>
            ))}
          </div>
        )}

        {/* Form thu tiền tại quầy nếu còn thiếu */}
        {canPay && (
          <div className="mt-5 rounded-xl border border-amber-200 bg-amber-50/70 p-4">
            <p className="mb-3 text-sm font-semibold text-navy-900">Thu tiền tại quầy (Ghi nhận thanh toán)</p>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <select
                className="input bg-white"
                value={method}
                onChange={(e) => setMethod(e.target.value)}
                disabled={paying}
                aria-label="Phương thức thanh toán"
              >
                {INVOICE_PAYMENT_METHODS.map((m) => (
                  <option key={m.value} value={m.value}>
                    {m.label}
                  </option>
                ))}
              </select>
              <input
                type="number"
                min="1"
                max={Math.round(remaining)}
                step="1000"
                value={amountInput}
                onChange={(e) => setAmountInput(e.target.value)}
                disabled={paying}
                placeholder="Số tiền thu (VND)"
                className="input bg-white"
              />
              <button type="button" className="btn-primary" onClick={recordPayment} disabled={paying}>
                {paying ? <Loader2 size={16} className="animate-spin" /> : <CheckCircle2 size={16} />}
                Xác nhận thu tiền
              </button>
            </div>
            <input
              type="text"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              disabled={paying}
              placeholder="Ghi chú thanh toán (tùy chọn)..."
              className="input mt-2.5 bg-white"
            />
          </div>
        )}

        <p className="mt-6 text-center text-xs text-slate-400">Cảm ơn quý khách đã lựa chọn {hotel.name}.</p>
      </div>
    </Modal>
  );
}
