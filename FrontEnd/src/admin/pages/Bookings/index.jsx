import { useCallback, useMemo, useState } from 'react';
import { Ban, CalendarCheck, CheckCircle2, Eye, Plus, Trash2 } from 'lucide-react';
import PageHeader from '../../components/common/PageHeader.jsx';
import SearchInput from '../../components/common/SearchInput.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import ConfirmDialog from '../../components/common/ConfirmDialog.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import { BookingStatusBadge } from '../../components/common/StatusBadge.jsx';
import BookingForm from './BookingForm.jsx';
import BookingDetailModal from './BookingDetailModal.jsx';
import DateInput from '../../../shared/components/DateInput.jsx';
import useFetch from '../../../shared/hooks/useFetch.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import bookingService from '../../../shared/services/bookingService.js';
import customerService from '../../../shared/services/customerService.js';
import roomService from '../../../shared/services/roomService.js';
import { BOOKING_STATUS, BOOKING_STATUS_LIST } from '../../../shared/utils/constants.js';
import { formatCurrency, formatDate } from '../../../shared/utils/formatters.js';

export default function Bookings() {
  const toast = useToast();
  const loadBookings = useCallback(() => bookingService.getAll({ limit: 100 }), []);
  const { data: rawBookings, loading, error, reload, refresh } = useFetch(loadBookings);
  const customersQuery = useFetch(useCallback(() => customerService.getAll(), []));
  const roomsQuery = useFetch(useCallback(() => roomService.getAll(), []));
  const roomTypesQuery = useFetch(useCallback(() => roomService.listRoomTypes(), []));

  const [search, setSearch] = useState('');
  const [status, setStatus] = useState('');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [selectedIds, setSelectedIds] = useState([]);

  const [formOpen, setFormOpen] = useState(false);
  const [detail, setDetail] = useState(null);
  const [confirmTarget, setConfirmTarget] = useState(null);
  const [confirming, setConfirming] = useState(false);
  const [cancelTarget, setCancelTarget] = useState(null);
  const [batchCancelOpen, setBatchCancelOpen] = useState(false);
  const [cancelling, setCancelling] = useState(false);

  const roomMap = useMemo(() => new Map((roomsQuery.data || []).map((r) => [r.id, r])), [roomsQuery.data]);
  const roomTypeMap = useMemo(() => new Map((roomTypesQuery.data || []).map((rt) => [rt.id, rt])), [roomTypesQuery.data]);
  const customerMap = useMemo(() => new Map((customersQuery.data || []).map((c) => [c.id, c])), [customersQuery.data]);

  const items = useMemo(() => {
    return (rawBookings || []).map((b) => {
      const room = roomMap.get(b.roomId);
      const rt = roomTypeMap.get(b.roomTypeId);
      const cust = customerMap.get(b.customerId);
      return {
        ...b,
        roomCode: room?.code || b.roomCode || '—',
        roomTypeName: rt?.name || room?.type || b.roomType || '—',
        customerName: b.representativeGuest?.fullName || cust?.fullName || b.customerName || '—',
        phone: b.representativeGuest?.phone || cust?.phone || b.phone || '—',
      };
    });
  }, [rawBookings, roomMap, roomTypeMap, customerMap]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return items.filter(
      (b) =>
        (!q ||
          (b.referenceCode || '').toLowerCase().includes(q) ||
          (b.id || '').toLowerCase().includes(q) ||
          (b.customerName || '').toLowerCase().includes(q) ||
          (b.phone || '').includes(q) ||
          (b.roomCode || '').toLowerCase().includes(q)) &&
        (!status || b.status === status) &&
        (!from || b.checkOut >= from) &&
        (!to || b.checkIn <= to),
    );
  }, [items, search, status, from, to]);

  const hasFilter = search || status || from || to;
  const clearFilters = () => {
    setSearch('');
    setStatus('');
    setFrom('');
    setTo('');
  };

  const toggleSelect = (id) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleCreate = async ({ autoConfirm, ...payload }) => {
    try {
      const created = await bookingService.create(payload);
      if (autoConfirm) {
        await bookingService.confirm(created.id, 'Xác nhận đặt phòng tại quầy');
      }
      toast.success(`Đã tạo đặt phòng ${created.referenceCode}${autoConfirm ? ' (Đã xác nhận)' : ''}`);
      setFormOpen(false);
      refresh();
    } catch (e) {
      toast.error(e.message || 'Không thể tạo đặt phòng');
      throw e;
    }
  };

  const doConfirm = async () => {
    if (!confirmTarget) return;
    setConfirming(true);
    try {
      await bookingService.confirm(confirmTarget.id, 'Lễ tân xác nhận');
      toast.success(`Đã xác nhận đặt phòng ${confirmTarget.referenceCode}`);
      refresh();
    } catch (e) {
      toast.error(e.message || 'Không thể xác nhận đặt phòng');
    } finally {
      setConfirming(false);
      setConfirmTarget(null);
    }
  };

  const doCancel = async () => {
    if (!cancelTarget) return;
    setCancelling(true);
    try {
      await bookingService.cancel(cancelTarget.id, 'Hủy bởi nhân viên');
      toast.success(`Đã hủy đặt phòng ${cancelTarget.referenceCode}`);
      setSelectedIds((prev) => prev.filter((id) => id !== cancelTarget.id));
      refresh();
    } catch (e) {
      toast.error(e.message || 'Không thể hủy đặt phòng');
    } finally {
      setCancelling(false);
      setCancelTarget(null);
    }
  };

  const doBatchCancel = async () => {
    if (selectedIds.length === 0) return;
    setCancelling(true);
    try {
      const res = await bookingService.batchCancel(selectedIds, 'Hủy hàng loạt bởi nhân viên');
      toast.success(`Đã hủy ${res.length || selectedIds.length} đặt phòng`);
      setSelectedIds([]);
      refresh();
    } catch (e) {
      toast.error(e.message || 'Không thể hủy hàng loạt');
    } finally {
      setCancelling(false);
      setBatchCancelOpen(false);
    }
  };

  const columns = [
    {
      key: 'select',
      header: '',
      className: 'w-10',
      render: (b) => {
        const canSelect = b.status === 'pending' || b.status === 'confirmed';
        return canSelect ? (
          <input
            type="checkbox"
            checked={selectedIds.includes(b.id)}
            onClick={(e) => e.stopPropagation()}
            onChange={() => toggleSelect(b.id)}
            aria-label={`Chọn ${b.referenceCode}`}
            className="h-4 w-4 rounded border-slate-300 text-navy-700"
          />
        ) : null;
      },
    },
    {
      key: 'referenceCode',
      header: 'Mã đặt phòng',
      render: (b) => <span className="font-mono text-xs font-semibold text-navy-800">{b.referenceCode}</span>,
    },
    {
      key: 'customerName',
      header: 'Khách hàng',
      render: (b) => (
        <div>
          <p className="font-medium text-slate-800">{b.customerName}</p>
          <p className="text-xs text-slate-400">{b.phone}</p>
        </div>
      ),
    },
    {
      key: 'room',
      header: 'Phòng',
      hideBelow: 'md',
      render: (b) => (
        <div>
          <p className="font-medium">{b.roomCode}</p>
          <p className="text-xs text-slate-400">{b.roomTypeName}</p>
        </div>
      ),
    },
    { key: 'checkIn', header: 'Nhận phòng', hideBelow: 'lg', render: (b) => formatDate(b.checkIn) },
    { key: 'checkOut', header: 'Trả phòng', hideBelow: 'lg', render: (b) => formatDate(b.checkOut) },
    {
      key: 'totalAmount',
      header: 'Tổng tiền',
      hideBelow: 'sm',
      render: (b) => <span className="font-medium">{formatCurrency(b.totalAmount)}</span>,
    },
    { key: 'status', header: 'Trạng thái', render: (b) => <BookingStatusBadge status={b.status} /> },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (b) => (
        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
          <button type="button" className="btn-icon" title="Xem chi tiết" onClick={() => setDetail(b)}>
            <Eye size={16} />
          </button>
          {b.status === 'pending' && (
            <button
              type="button"
              className="btn-icon hover:!bg-emerald-50 hover:!text-emerald-600"
              title="Xác nhận đặt phòng"
              onClick={() => setConfirmTarget(b)}
            >
              <CheckCircle2 size={16} />
            </button>
          )}
          {(b.status === 'pending' || b.status === 'confirmed') && (
            <button
              type="button"
              className="btn-icon hover:!bg-red-50 hover:!text-red-600"
              title="Hủy đặt phòng"
              onClick={() => setCancelTarget(b)}
            >
              <Ban size={16} />
            </button>
          )}
        </div>
      ),
    },
  ];

  const lookupsReady = Boolean(customersQuery.data && roomsQuery.data && roomTypesQuery.data);

  return (
    <div>
      <PageHeader title="Quản lý đặt phòng" description={`${items.length} đặt phòng`}>
        <div className="flex flex-wrap items-center gap-2">
          {selectedIds.length > 0 && (
            <button type="button" className="btn-secondary !border-red-200 !text-red-600 hover:!bg-red-50" onClick={() => setBatchCancelOpen(true)}>
              <Trash2 size={15} /> Hủy {selectedIds.length} đặt phòng
            </button>
          )}
          <button type="button" className="btn-primary" onClick={() => setFormOpen(true)} disabled={!lookupsReady}>
            <Plus size={16} /> Tạo đặt phòng (Walk-in)
          </button>
        </div>
      </PageHeader>

      <div className="card overflow-hidden">
        <div className="grid grid-cols-1 gap-3 border-b border-slate-100 p-4 sm:grid-cols-2 xl:grid-cols-5">
          <SearchInput value={search} onChange={setSearch} placeholder="Tìm mã, tên khách, SĐT, phòng..." className="sm:col-span-2" />
          <select className="input" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Lọc theo trạng thái">
            <option value="">Tất cả trạng thái</option>
            {BOOKING_STATUS_LIST.map((s) => (
              <option key={s} value={s}>
                {BOOKING_STATUS[s].label}
              </option>
            ))}
          </select>
          <DateInput className="input" value={from} max={to || undefined} onChange={(e) => setFrom(e.target.value)} placeholder="Từ ngày (dd/mm/yyyy)" aria-label="Từ ngày" title="Từ ngày" />
          <DateInput className="input" value={to} min={from || undefined} onChange={(e) => setTo(e.target.value)} placeholder="Đến ngày (dd/mm/yyyy)" aria-label="Đến ngày" title="Đến ngày" />
        </div>

        <DataState
          loading={loading}
          error={error}
          onRetry={reload}
          isEmpty={filtered.length === 0}
          emptyProps={{
            icon: CalendarCheck,
            title: hasFilter ? 'Không tìm thấy đặt phòng phù hợp' : 'Chưa có đặt phòng',
            description: hasFilter ? 'Thử thay đổi từ khóa hoặc bộ lọc.' : 'Tạo đặt phòng đầu tiên cho khách.',
            action: hasFilter ? (
              <button type="button" className="btn-secondary" onClick={clearFilters}>
                Xóa bộ lọc
              </button>
            ) : undefined,
          }}
        >
          <DataTable columns={columns} data={filtered} onRowClick={setDetail} />
        </DataState>
      </div>

      {lookupsReady && (
        <BookingForm
          open={formOpen}
          customers={customersQuery.data}
          roomTypes={roomTypesQuery.data}
          rooms={roomsQuery.data}
          onClose={() => setFormOpen(false)}
          onSubmit={handleCreate}
        />
      )}

      <BookingDetailModal
        booking={detail}
        onClose={() => setDetail(null)}
        onConfirm={(b) => {
          setDetail(null);
          setConfirmTarget(b);
        }}
        onCancel={(b) => {
          setDetail(null);
          setCancelTarget(b);
        }}
      />

      <ConfirmDialog
        open={Boolean(confirmTarget)}
        loading={confirming}
        title="Xác nhận đặt phòng"
        message={
          <>
            Xác nhận đặt phòng <b>{confirmTarget?.referenceCode}</b> của <b>{confirmTarget?.customerName}</b>?
          </>
        }
        confirmText="Xác nhận"
        cancelText="Đóng"
        onConfirm={doConfirm}
        onCancel={() => setConfirmTarget(null)}
      />

      <ConfirmDialog
        open={Boolean(cancelTarget)}
        danger
        loading={cancelling}
        title="Hủy đặt phòng"
        message={
          <>
            Hủy đặt phòng <b>{cancelTarget?.referenceCode}</b> của <b>{cancelTarget?.customerName}</b>?
          </>
        }
        confirmText="Hủy đặt phòng"
        cancelText="Giữ lại"
        onConfirm={doCancel}
        onCancel={() => setCancelTarget(null)}
      />

      <ConfirmDialog
        open={batchCancelOpen}
        danger
        loading={cancelling}
        title="Hủy hàng loạt đặt phòng"
        message={<>Bạn chắc chắn muốn hủy <b>{selectedIds.length}</b> đặt phòng đã chọn?</>}
        confirmText="Hủy tất cả"
        cancelText="Quay lại"
        onConfirm={doBatchCancel}
        onCancel={() => setBatchCancelOpen(false)}
      />
    </div>
  );
}
