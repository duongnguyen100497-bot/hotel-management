import { useEffect, useState } from 'react';
import { Archive, CheckCircle2, History, Loader2, Pencil, Wrench } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import InfoRow from '../../components/common/InfoRow.jsx';
import { RoomStatusBadge } from '../../components/common/StatusBadge.jsx';
import roomService from '../../../shared/services/roomService.js';
import { formatCurrency, formatDateTime } from '../../../shared/utils/formatters.js';

export default function RoomDetailModal({ room, onClose, onEdit, onArchive, onMarkMaintenance, onMarkReady }) {
  const [history, setHistory] = useState(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!room) return undefined;
    let alive = true;
    setHistory(null);
    roomService
      .getStateHistory(room.id, 10)
      .then((list) => {
        if (alive) setHistory(list);
      })
      .catch(() => {
        if (alive) setHistory([]);
      });
    return () => {
      alive = false;
    };
  }, [room]);

  if (!room) return null;

  const status = room.operationalStatus || room.status;
  const canMaintenance = status === 'available' || status === 'cleaning';
  const canReady = status === 'maintenance' || status === 'cleaning';

  const runAction = async (fn) => {
    setBusy(true);
    try {
      await fn();
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={Boolean(room)}
      onClose={busy ? undefined : onClose}
      title={`${room.name} (${room.code})`}
      subtitle={`${room.roomTypeName || room.type} · Tầng ${room.floor}`}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" disabled={busy} onClick={() => onArchive(room)}>
            <Archive size={15} className="text-red-500" /> Lưu trữ
          </button>
          <button type="button" className="btn-primary" disabled={busy} onClick={() => onEdit(room)}>
            <Pencil size={15} /> Chỉnh sửa
          </button>
        </>
      }
    >
      <dl className="space-y-3">
        <InfoRow label="Trạng thái vận hành">
          <RoomStatusBadge status={status} />
        </InfoRow>
        <InfoRow label="Hạng phòng">{room.roomTypeName || room.type} ({room.roomTypeCode || '—'})</InfoRow>
        <InfoRow label="Giá niêm yết (chưa VAT)">{formatCurrency(room.price)} / đêm</InfoRow>
        <InfoRow label="Sức chứa">{room.capacity} người</InfoRow>
        <InfoRow label="Mô tả">{room.description || '—'}</InfoRow>
      </dl>

      <div className="mt-5 rounded-xl bg-slate-50 p-4">
        <p className="mb-2 text-sm font-semibold text-navy-900">Chuyển trạng thái vận hành</p>
        <p className="mb-3 text-xs text-slate-500">
          Trạng thái <b>Đang sử dụng</b> & <b>Đang dọn dẹp</b> được tự động cập nhật bởi quy trình Check-in / Check-out.
        </p>
        <div className="flex flex-wrap gap-2">
          {canMaintenance && (
            <button
              type="button"
              className="btn-secondary !py-1.5 text-xs"
              disabled={busy}
              onClick={() => runAction(() => onMarkMaintenance(room))}
            >
              {busy ? <Loader2 size={14} className="animate-spin" /> : <Wrench size={14} />}
              Chuyển sang Bảo trì
            </button>
          )}
          {canReady && (
            <button
              type="button"
              className="btn-primary !py-1.5 text-xs"
              disabled={busy}
              onClick={() => runAction(() => onMarkReady(room))}
            >
              {busy ? <Loader2 size={14} className="animate-spin" /> : <CheckCircle2 size={14} />}
              Đánh dấu Sẵn sàng (Available)
            </button>
          )}
          {!canMaintenance && !canReady && (
            <span className="text-xs text-slate-400">
              Phòng đang có khách lưu trú — chỉ thay đổi trạng thái sau khi Check-out.
            </span>
          )}
        </div>
      </div>

      <div className="mt-5">
        <p className="mb-2 flex items-center gap-1.5 text-sm font-semibold text-navy-900">
          <History size={15} /> Lịch sử trạng thái phòng
        </p>
        {history === null ? (
          <p className="text-sm text-slate-400">Đang tải...</p>
        ) : history.length === 0 ? (
          <p className="text-sm text-slate-400">Chưa có lịch sử chuyển trạng thái.</p>
        ) : (
          <ul className="divide-y divide-slate-100 rounded-xl border border-slate-100">
            {history.map((h) => (
              <li key={h.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs">
                <div className="flex items-center gap-2">
                  <RoomStatusBadge status={h.fromStatus} />
                  <span className="text-slate-400">→</span>
                  <RoomStatusBadge status={h.toStatus} />
                  {h.reason && <span className="text-slate-600">· {h.reason}</span>}
                </div>
                <span className="text-slate-400">{formatDateTime(h.occurredAt || h.createdAt)}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Modal>
  );
}
