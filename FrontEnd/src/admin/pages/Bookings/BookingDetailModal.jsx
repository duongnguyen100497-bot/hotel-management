import { Ban, CheckCircle2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import InfoRow from '../../components/common/InfoRow.jsx';
import { BookingStatusBadge } from '../../components/common/StatusBadge.jsx';
import { diffDays } from '../../../shared/utils/dateUtils.js';
import { formatCurrency, formatDate, formatDateTime } from '../../../shared/utils/formatters.js';

export default function BookingDetailModal({ booking, onClose, onConfirm, onCancel }) {
  if (!booking) return null;
  const canConfirm = booking.status === 'pending';
  const canCancel = booking.status === 'pending' || booking.status === 'confirmed';

  return (
    <Modal
      open
      onClose={onClose}
      title={`Đặt phòng ${booking.referenceCode || booking.id}`}
      subtitle={booking.customerName}
      size="lg"
      footer={
        <>
          {canCancel && (
            <button type="button" className="btn-secondary" onClick={() => onCancel(booking)}>
              <Ban size={15} className="text-red-500" /> Hủy đặt phòng
            </button>
          )}
          {canConfirm && (
            <button type="button" className="btn-primary" onClick={() => onConfirm(booking)}>
              <CheckCircle2 size={15} /> Xác nhận đặt phòng
            </button>
          )}
          {!canConfirm && (
            <button type="button" className="btn-secondary" onClick={onClose}>
              Đóng
            </button>
          )}
        </>
      }
    >
      <dl className="space-y-3">
        <InfoRow label="Mã đặt phòng">
          <span className="font-mono font-semibold text-navy-800">{booking.referenceCode}</span>
        </InfoRow>
        <InfoRow label="Trạng thái">
          <BookingStatusBadge status={booking.status} />
        </InfoRow>
        <InfoRow label="Khách đại diện">{booking.customerName}</InfoRow>
        <InfoRow label="Số điện thoại">{booking.phone}</InfoRow>
        {booking.contactEmail && <InfoRow label="Email">{booking.contactEmail}</InfoRow>}
        <InfoRow label="Phòng">
          {booking.roomCode} – {booking.roomTypeName}
        </InfoRow>
        <InfoRow label="Nhận phòng">{formatDate(booking.checkIn)}</InfoRow>
        <InfoRow label="Trả phòng">{formatDate(booking.checkOut)}</InfoRow>
        <InfoRow label="Số đêm">{booking.nights || diffDays(booking.checkIn, booking.checkOut)} đêm</InfoRow>
        <InfoRow label="Số khách">
          {booking.adults || 1} người lớn{booking.children ? `, ${booking.children} trẻ em` : ''}
        </InfoRow>
        <InfoRow label="Tiền phòng (chưa VAT)">{formatCurrency(booking.subtotalAmount)}</InfoRow>
        <InfoRow label={`Thuế VAT (${Math.round((booking.vatRateSnapshot || 0) * 100)}%)`}>{formatCurrency(booking.vatAmount)}</InfoRow>
        <InfoRow label="Tổng cộng">
          <span className="text-base font-semibold text-navy-800">{formatCurrency(booking.totalAmount)}</span>
        </InfoRow>
        {booking.expiresAt && booking.status === 'pending' && (
          <InfoRow label="Hạn giữ phòng">{formatDateTime(booking.expiresAt)}</InfoRow>
        )}
        {booking.specialRequest && <InfoRow label="Yêu cầu đặc biệt">{booking.specialRequest}</InfoRow>}
        {booking.cancelReason && <InfoRow label="Lý do hủy">{booking.cancelReason}</InfoRow>}
        <InfoRow label="Ngày tạo">{formatDateTime(booking.createdAt)}</InfoRow>
      </dl>
    </Modal>
  );
}
