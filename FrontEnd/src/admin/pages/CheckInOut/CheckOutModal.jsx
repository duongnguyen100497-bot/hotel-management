import { useCallback, useEffect, useMemo, useState } from 'react';
import { Loader2, LogOut, Plus, Tag, X } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import { Textarea } from '../../components/common/FormField.jsx';
import checkInOutService from '../../services/checkInOutService.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import { formatCurrency, formatDate, parseMoney } from '../../../shared/utils/formatters.js';

// Xác nhận check-out: xem & bổ sung dịch vụ phát sinh trong Stay -> phát hành hóa đơn bất biến -> chuyển phòng sang "Đang dọn dẹp".
export default function CheckOutModal({ booking, customer, services, onClose, onConfirm }) {
  const toast = useToast();
  const [stayId, setStayId] = useState('');
  const [existing, setExisting] = useState(null);
  const [loadingServices, setLoadingServices] = useState(false);
  const [qty, setQty] = useState({});
  const [addingService, setAddingService] = useState(false);
  const [note, setNote] = useState('');
  const [promoCode, setPromoCode] = useState('');
  const [promoPreview, setPromoPreview] = useState(null);
  const [promoError, setPromoError] = useState('');
  const [previewingPromo, setPreviewingPromo] = useState(false);
  const [saving, setSaving] = useState(false);

  const loadStayServices = useCallback(async (sid) => {
    if (!sid) {
      setExisting(null);
      return;
    }
    setLoadingServices(true);
    try {
      const summary = await checkInOutService.listStayServices(sid);
      setExisting(summary);
    } catch {
      setExisting(null);
    } finally {
      setLoadingServices(false);
    }
  }, []);

  useEffect(() => {
    if (!booking) return;
    const sid = booking.stayId || '';
    setStayId(sid);
    setQty({});
    setNote('');
    setPromoCode('');
    setPromoPreview(null);
    setPromoError('');
    loadStayServices(sid);
  }, [booking, loadStayServices]);

  const newServices = useMemo(
    () =>
      (services || [])
        .filter((s) => Number(qty[s.id]) > 0)
        .map((s) => ({
          serviceId: s.id,
          name: s.name,
          quantity: Number(qty[s.id]),
          unitPrice: parseMoney(s.unitPrice ?? s.price),
        })),
    [services, qty],
  );

  if (!booking) return null;

  const existingTotal = existing?.totalAmount || 0;
  const effectiveServiceTotal = promoPreview ? promoPreview.serviceTotalAfter : existingTotal;
  const pendingServicesSubtotal = newServices.reduce((sum, it) => sum + it.quantity * it.unitPrice, 0);
  const roomSubtotal = parseMoney(booking.subtotalAmount ?? booking.total);
  const roomVat = parseMoney(booking.vatAmount ?? 0);
  const roomTotal = parseMoney(booking.totalAmount ?? booking.total);
  const estimatedGrandTotal = roomTotal + effectiveServiceTotal + pendingServicesSubtotal;

  const previewServicePromo = async () => {
    if (!stayId || !promoCode.trim()) return;
    setPreviewingPromo(true);
    setPromoError('');
    try {
      const res = await checkInOutService.previewCheckoutPromotion(stayId, promoCode);
      setPromoPreview(res);
      toast.success(`Đã áp thử mã dịch vụ ${res.code} (-${formatCurrency(res.serviceDiscountAmount)})`);
    } catch (e) {
      setPromoPreview(null);
      setPromoError(e.message || 'Mã giảm giá dịch vụ không hợp lệ');
    } finally {
      setPreviewingPromo(false);
    }
  };

  const clearServicePromo = () => {
    setPromoCode('');
    setPromoPreview(null);
    setPromoError('');
  };

  const recordServicesNow = async () => {
    if (!stayId || newServices.length === 0) return;
    setAddingService(true);
    try {
      for (const s of newServices) {
        // eslint-disable-next-line no-await-in-loop
        await checkInOutService.addStayService(stayId, { serviceId: s.serviceId, quantity: s.quantity });
      }
      toast.success(`Đã ghi nhận ${newServices.length} dịch vụ vào phiên lưu trú`);
      setQty({});
      await loadStayServices(stayId);
    } catch (e) {
      toast.error(e.message || 'Không thể thêm dịch vụ');
    } finally {
      setAddingService(false);
    }
  };

  const confirm = async () => {
    setSaving(true);
    try {
      await onConfirm(booking, {
        note,
        stayId,
        newServices,
        servicePromotionCode: promoPreview?.code || promoCode.trim(),
      });
    } catch {
      /* lỗi đã được thông báo ở trang cha */
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open
      onClose={saving || addingService ? undefined : onClose}
      title="Dịch vụ lưu trú & Check-out"
      subtitle={`${booking.customerName} · Phòng ${booking.roomCode} (${booking.referenceCode})`}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving || addingService}>
            Hủy bỏ
          </button>
          <button type="button" className="btn-primary" onClick={confirm} disabled={saving || addingService}>
            {saving ? <Loader2 size={16} className="animate-spin" /> : <LogOut size={16} />}
            Xác nhận check-out & Xuất hóa đơn
          </button>
        </>
      }
    >
      <div className="grid grid-cols-2 gap-3 rounded-xl bg-slate-50 p-4 text-sm sm:grid-cols-4">
        <div>
          <p className="text-xs text-slate-400">Khách hàng</p>
          <p className="font-medium text-slate-800">{customer?.fullName || booking.customerName}</p>
        </div>
        <div>
          <p className="text-xs text-slate-400">Điện thoại</p>
          <p className="font-medium text-slate-800">{customer?.phone || booking.phone}</p>
        </div>
        <div>
          <p className="text-xs text-slate-400">Nhận phòng</p>
          <p className="font-medium text-slate-800">{formatDate(booking.checkIn)}</p>
        </div>
        <div>
          <p className="text-xs text-slate-400">Trả phòng dự kiến</p>
          <p className="font-medium text-slate-800">{formatDate(booking.checkOut)}</p>
        </div>
      </div>

      {/* Dịch vụ đã ghi nhận trong Stay */}
      <div className="mt-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-navy-900">Dịch vụ đã sử dụng trong kỳ lưu trú</h3>
          {stayId && <span className="font-mono text-[11px] text-slate-400">Stay: {stayId.slice(0, 8)}…</span>}
        </div>

        {loadingServices ? (
          <p className="mt-2 text-xs text-slate-400">Đang tải danh sách dịch vụ...</p>
        ) : existing?.items?.length > 0 ? (
          <ul className="mt-2 divide-y divide-slate-100 rounded-xl border border-slate-100 text-sm">
            {existing.items.map((it) => (
              <li key={it.id} className="flex items-center justify-between px-3 py-2">
                <span>
                  <span className="font-medium text-slate-800">{it.serviceNameSnapshot}</span>
                  <span className="ml-2 text-xs text-slate-400">
                    {it.quantity} × {formatCurrency(it.unitPriceSnapshot)} (VAT {Math.round(it.vatRateSnapshot * 100)}%)
                  </span>
                </span>
                <span className="font-semibold text-navy-800">{formatCurrency(it.totalAmount)}</span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="mt-1 text-xs text-slate-400">
            {stayId ? 'Chưa ghi nhận dịch vụ phát sinh nào.' : 'Không tìm thấy phiên lưu trú cho đặt phòng này.'}
          </p>
        )}
      </div>

      {/* Thêm dịch vụ phát sinh mới (khi có stayId) */}
      {stayId && services.length > 0 && (
        <div className="mt-5">
          <div className="mb-2 flex items-center justify-between">
            <h3 className="text-sm font-semibold text-navy-900">Ghi nhận thêm dịch vụ</h3>
            {newServices.length > 0 && (
              <button
                type="button"
                className="btn-secondary !py-1 text-xs"
                onClick={recordServicesNow}
                disabled={addingService || saving}
              >
                {addingService ? <Loader2 size={13} className="animate-spin" /> : <Plus size={13} />}
                Lưu dịch vụ ngay ({newServices.length})
              </button>
            )}
          </div>
          <div className="grid max-h-48 grid-cols-1 gap-2 overflow-y-auto sm:grid-cols-2">
            {services.map((s) => (
              <label key={s.id} className="flex items-center justify-between gap-3 rounded-lg border border-slate-200 px-3 py-2 text-sm">
                <span className="min-w-0">
                  <span className="block truncate font-medium text-slate-700">{s.name}</span>
                  <span className="text-xs text-slate-400">{formatCurrency(parseMoney(s.unitPrice ?? s.price))} (chưa VAT)</span>
                </span>
                <input
                  type="number"
                  min="0"
                  value={qty[s.id] ?? ''}
                  placeholder="0"
                  onChange={(e) => setQty((q) => ({ ...q, [s.id]: e.target.value }))}
                  className="input !w-20 text-center"
                  aria-label={`Số lượng ${s.name}`}
                />
              </label>
            ))}
          </div>
        </div>
      )}

      {/* Mã giảm giá dịch vụ (SERVICE) */}
      {stayId && existing?.items?.length > 0 && (
        <div className="mt-5 rounded-xl border border-purple-100 bg-purple-50/40 p-3.5">
          <label className="mb-1.5 flex items-center gap-1.5 text-sm font-semibold text-navy-900">
            <Tag size={14} className="text-purple-600" />
            Mã giảm giá dịch vụ (tùy chọn)
          </label>
          <div className="flex gap-2">
            <input
              className="input flex-1 uppercase"
              placeholder="Nhập mã SERVICE (VD: SPA20)"
              value={promoCode}
              onChange={(e) => {
                setPromoCode(e.target.value.toUpperCase());
                setPromoError('');
              }}
              disabled={saving || previewingPromo}
            />
            <button
              type="button"
              className="btn-secondary whitespace-nowrap"
              onClick={previewServicePromo}
              disabled={!promoCode.trim() || saving || previewingPromo}
            >
              {previewingPromo ? <Loader2 size={14} className="animate-spin" /> : 'Xem trước / Áp dụng'}
            </button>
            {promoPreview && (
              <button type="button" className="btn-secondary !px-2.5" onClick={clearServicePromo} title="Gỡ mã">
                <X size={14} />
              </button>
            )}
          </div>
          {promoError && <p className="mt-1.5 text-xs text-rose-600">{promoError}</p>}
          {promoPreview && (
            <div className="mt-2.5 space-y-1 rounded-lg bg-white p-2.5 text-xs">
              <div className="font-semibold text-emerald-700">
                Mã {promoPreview.code}: giảm {formatCurrency(promoPreview.serviceDiscountAmount)} trên tiền dịch vụ
              </div>
              {promoPreview.lines.map((ln) => (
                <div key={ln.serviceConsumptionId} className="flex justify-between text-slate-600">
                  <span>{ln.serviceName}</span>
                  <span>
                    -{formatCurrency(ln.discountAmount)} → <b>{formatCurrency(ln.lineTotalAfter)}</b> (gồm VAT)
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      <div className="mt-4">
        <Textarea
          label="Ghi chú check-out (tùy chọn)"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="Ví dụ: Đã kiểm tra phòng, thu lại thẻ từ..."
        />
      </div>

      <div className="mt-5 space-y-1.5 rounded-xl bg-sky-50 p-4 text-sm">
        <div className="flex justify-between text-slate-600">
          <span>Tiền phòng (chưa VAT)</span>
          <span>{formatCurrency(roomSubtotal)}</span>
        </div>
        <div className="flex justify-between text-slate-600">
          <span>Thuế VAT tiền phòng ({Math.round((booking.vatRateSnapshot || 0) * 100)}%)</span>
          <span>{formatCurrency(roomVat)}</span>
        </div>
        {existingTotal > 0 && (
          <div className="flex justify-between text-slate-600">
            <span>Dịch vụ đã ghi nhận (gồm VAT)</span>
            <span>{formatCurrency(existingTotal)}</span>
          </div>
        )}
        {promoPreview && (
          <div className="flex justify-between font-medium text-emerald-700">
            <span>Giảm giá dịch vụ ({promoPreview.code}) — sau giảm gồm VAT</span>
            <span>{formatCurrency(promoPreview.serviceTotalAfter)}</span>
          </div>
        )}
        {pendingServicesSubtotal > 0 && (
          <div className="flex justify-between text-slate-600">
            <span>Dịch vụ sắp ghi nhận (chưa VAT)</span>
            <span>{formatCurrency(pendingServicesSubtotal)}</span>
          </div>
        )}
        <div className="flex justify-between border-t border-sky-200 pt-2 text-base font-semibold text-navy-900">
          <span>Tổng ước tính</span>
          <span>{formatCurrency(estimatedGrandTotal)}</span>
        </div>
      </div>

      <p className="mt-3 text-xs text-slate-400">
        Hệ thống sẽ tự động khấu trừ số tiền khách đã thanh toán trước (Ví / SePay), xuất hóa đơn bất biến và chuyển phòng {booking.roomCode} sang <b>Đang dọn dẹp</b>.
      </p>
    </Modal>
  );
}
