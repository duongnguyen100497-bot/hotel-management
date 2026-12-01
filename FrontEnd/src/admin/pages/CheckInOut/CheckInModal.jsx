import { useEffect, useState } from 'react';
import { Loader2, LogIn } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import InfoRow from '../../components/common/InfoRow.jsx';
import { Textarea } from '../../components/common/FormField.jsx';
import { diffDays } from '../../../shared/utils/dateUtils.js';
import { nationalityLabel } from '../../../shared/utils/constants.js';
import { formatCurrency, formatDate, formatDateTime } from '../../../shared/utils/formatters.js';

// target: { booking, viewOnly? } – hiển thị thông tin đặt phòng + khách hàng, xác nhận check-in.
export default function CheckInModal({ target, customer, onClose, onConfirm }) {
  const [note, setNote] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (target) setNote('');
  }, [target]);

  if (!target) return null;
  const { booking, viewOnly } = target;

  const confirm = async () => {
    setSaving(true);
    try {
      await onConfirm(booking, note);
    } catch {
      /* lỗi đã được thông báo ở trang cha */
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open
      onClose={saving ? undefined : onClose}
      title={viewOnly ? `Thông tin đặt phòng ${booking.referenceCode}` : 'Xác nhận check-in'}
      subtitle={`Phòng ${booking.roomCode} · ${booking.roomTypeName}`}
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving}>
            {viewOnly ? 'Đóng' : 'Hủy bỏ'}
          </button>
          {!viewOnly && (
            <button type="button" className="btn-primary" onClick={confirm} disabled={saving}>
              {saving ? <Loader2 size={16} className="animate-spin" /> : <LogIn size={16} />}
              Xác nhận check-in
            </button>
          )}
        </>
      }
    >
      <h3 className="mb-2 text-sm font-semibold text-navy-900">Thông tin đặt phòng</h3>
      <dl className="space-y-2.5">
        <InfoRow label="Mã đặt phòng">
          <span className="font-mono font-semibold text-navy-800">{booking.referenceCode}</span>
        </InfoRow>
        <InfoRow label="Lưu trú">
          {formatDate(booking.checkIn)} → {formatDate(booking.checkOut)} ({booking.nights || diffDays(booking.checkIn, booking.checkOut)} đêm)
        </InfoRow>
        <InfoRow label="Số khách">
          {booking.adults || 1} người lớn{booking.children ? `, ${booking.children} trẻ em` : ''}
        </InfoRow>
        <InfoRow label="Tổng tiền phòng (gồm VAT)">{formatCurrency(booking.totalAmount ?? booking.total)}</InfoRow>
        <InfoRow label="Yêu cầu đặc biệt">{booking.specialRequest || booking.note || '—'}</InfoRow>
      </dl>

      <h3 className="mb-2 mt-5 text-sm font-semibold text-navy-900">Thông tin khách hàng</h3>
      <dl className="space-y-2.5">
        <InfoRow label="Họ và tên">{customer?.fullName || booking.customerName}</InfoRow>
        <InfoRow label="Số điện thoại">{customer?.phone || booking.phone}</InfoRow>
        <InfoRow label="CCCD / Hộ chiếu">{customer?.governmentId || customer?.idNumber || '—'}</InfoRow>
        <InfoRow label="Quốc tịch">{nationalityLabel(customer?.nationalityCode || customer?.nationality || booking.nationalityCode)}</InfoRow>
      </dl>

      {!viewOnly && (
        <div className="mt-5 space-y-3">
          <Textarea
            label="Ghi chú check-in (tùy chọn)"
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Ví dụ: Đã đối chiếu CCCD, bàn giao 2 thẻ từ..."
          />
          <div className="rounded-xl bg-sky-50 p-3 text-sm text-slate-600">
            Thời gian nhận phòng ghi nhận: <b className="text-navy-800">{formatDateTime(new Date().toISOString())}</b>. Phòng sẽ chuyển
            sang trạng thái <b>Đang sử dụng</b> và mở phiên lưu trú (Stay).
          </div>
        </div>
      )}
    </Modal>
  );
}
