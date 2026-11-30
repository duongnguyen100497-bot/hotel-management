import { useCallback, useEffect, useMemo, useState } from 'react';
import { Archive, BedDouble, Eye, Layers, LayoutGrid, List, Pencil, Plus } from 'lucide-react';
import PageHeader from '../../components/common/PageHeader.jsx';
import SearchInput from '../../components/common/SearchInput.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import ConfirmDialog from '../../components/common/ConfirmDialog.jsx';
import Tabs from '../../components/common/Tabs.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import { ActiveBadge, RoomStatusBadge } from '../../components/common/StatusBadge.jsx';
import RoomForm from './RoomForm.jsx';
import RoomTypeForm from './RoomTypeForm.jsx';
import RoomGrid from './RoomGrid.jsx';
import RoomDetailModal from './RoomDetailModal.jsx';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import roomService from '../../../shared/services/roomService.js';
import { ROOM_STATUS, ROOM_STATUS_LIST } from '../../../shared/utils/constants.js';
import { formatCurrency } from '../../../shared/utils/formatters.js';

export default function Rooms() {
  const toast = useToast();
  const [section, setSection] = useState('rooms');
  const [rooms, setRooms] = useState([]);
  const [roomTypes, setRoomTypes] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const [view, setView] = useState('table');
  const [search, setSearch] = useState('');
  const [floor, setFloor] = useState('');
  const [typeId, setTypeId] = useState('');
  const [status, setStatus] = useState('');

  const [roomFormState, setRoomFormState] = useState({ open: false, room: null });
  const [typeFormState, setTypeFormState] = useState({ open: false, roomType: null });
  const [detailRoom, setDetailRoom] = useState(null);
  const [archiveTarget, setArchiveTarget] = useState(null);
  const [archiving, setArchiving] = useState(false);

  const loadAll = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [roomList, typeList] = await Promise.all([roomService.getAll(), roomService.listRoomTypes()]);
      setRooms(roomList);
      setRoomTypes(typeList);
    } catch (e) {
      setError(e.message || 'Không thể tải danh sách phòng');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const floors = useMemo(() => [...new Set(rooms.map((r) => r.floor))].sort((a, b) => a - b), [rooms]);

  const filteredRooms = useMemo(() => {
    const q = search.trim().toLowerCase();
    return rooms.filter(
      (r) =>
        (!q ||
          (r.code || '').toLowerCase().includes(q) ||
          (r.name || '').toLowerCase().includes(q) ||
          (r.roomTypeName || '').toLowerCase().includes(q)) &&
        (!floor || r.floor === Number(floor)) &&
        (!typeId || r.roomTypeId === typeId) &&
        (!status || r.status === status),
    );
  }, [rooms, search, floor, typeId, status]);

  const statusCounts = useMemo(
    () => Object.fromEntries(ROOM_STATUS_LIST.map((s) => [s, rooms.filter((r) => r.status === s).length])),
    [rooms],
  );

  const hasFilter = search || floor || typeId || status;
  const clearFilters = () => {
    setSearch('');
    setFloor('');
    setTypeId('');
    setStatus('');
  };

  const handleRoomSubmit = async (values) => {
    try {
      if (roomFormState.room) {
        await roomService.update(roomFormState.room.id, values);
        toast.success(`Đã cập nhật ${values.name}`);
      } else {
        await roomService.create(values);
        toast.success(`Đã thêm ${values.name}`);
      }
      setRoomFormState({ open: false, room: null });
      await loadAll();
    } catch (e) {
      toast.error(e.message);
    }
  };

  const handleRoomTypeSubmit = async (values) => {
    try {
      if (typeFormState.roomType) {
        await roomService.updateRoomType(typeFormState.roomType.id, values);
        toast.success(`Đã cập nhật hạng phòng ${values.name}`);
      } else {
        await roomService.createRoomType(values);
        toast.success(`Đã thêm hạng phòng ${values.name}`);
      }
      setTypeFormState({ open: false, roomType: null });
      await loadAll();
    } catch (e) {
      toast.error(e.message);
    }
  };

  const handleMarkMaintenance = async (room) => {
    try {
      const updated = await roomService.markMaintenance(room.id, 'Chuyển bảo trì từ quản trị', room.version);
      toast.success(`${room.name}: đã chuyển sang Bảo trì`);
      await loadAll();
      setDetailRoom((prev) => (prev ? { ...prev, ...updated } : null));
    } catch (e) {
      toast.error(e.message);
    }
  };

  const handleMarkReady = async (room) => {
    try {
      const updated = await roomService.markReady(room.id, 'Phòng đã sẵn sàng đón khách', room.version);
      toast.success(`${room.name}: đã sẵn sàng (Available)`);
      await loadAll();
      setDetailRoom((prev) => (prev ? { ...prev, ...updated } : null));
    } catch (e) {
      toast.error(e.message);
    }
  };

  const confirmArchive = async () => {
    if (!archiveTarget) return;
    setArchiving(true);
    try {
      await roomService.archive(archiveTarget.id, archiveTarget.version);
      toast.success(`Đã lưu trữ ${archiveTarget.name}`);
      setArchiveTarget(null);
      await loadAll();
    } catch (e) {
      toast.error(e.message);
      setArchiveTarget(null);
    } finally {
      setArchiving(false);
    }
  };

  const roomColumns = [
    { key: 'code', header: 'Mã phòng', render: (r) => <span className="font-semibold text-navy-800">{r.code}</span> },
    { key: 'name', header: 'Tên phòng' },
    {
      key: 'type',
      header: 'Hạng phòng',
      hideBelow: 'sm',
      render: (r) => (
        <span>
          {r.roomTypeName || r.type}{' '}
          {r.roomTypeCode && <span className="font-mono text-xs text-slate-400">({r.roomTypeCode})</span>}
        </span>
      ),
    },
    { key: 'price', header: 'Giá (chưa VAT)', hideBelow: 'md', render: (r) => formatCurrency(r.price) },
    { key: 'floor', header: 'Tầng', hideBelow: 'md', render: (r) => `Tầng ${r.floor}` },
    { key: 'status', header: 'Trạng thái', render: (r) => <RoomStatusBadge status={r.status} /> },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (r) => (
        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
          <button type="button" className="btn-icon" title="Chi tiết & Trạng thái" onClick={() => setDetailRoom(r)}>
            <Eye size={16} />
          </button>
          <button
            type="button"
            className="btn-icon"
            title="Chỉnh sửa"
            onClick={() => setRoomFormState({ open: true, room: r })}
          >
            <Pencil size={16} />
          </button>
          <button
            type="button"
            className="btn-icon hover:!bg-red-50 hover:!text-red-600"
            title="Lưu trữ phòng"
            onClick={() => setArchiveTarget(r)}
          >
            <Archive size={16} />
          </button>
        </div>
      ),
    },
  ];

  const roomTypeColumns = [
    { key: 'code', header: 'Mã', render: (rt) => <span className="font-mono font-semibold text-navy-800">{rt.code}</span> },
    {
      key: 'name',
      header: 'Tên hạng phòng',
      render: (rt) => (
        <div className="flex items-center gap-2.5">
          {rt.coverUrl && <img src={rt.coverUrl} alt="" className="h-9 w-12 rounded object-cover" />}
          <div>
            <p className="font-medium text-slate-800">{rt.name}</p>
            <p className="text-xs text-slate-400">{rt.bedType || '—'}{rt.areaSqm ? ` · ${rt.areaSqm} m²` : ''}</p>
          </div>
        </div>
      ),
    },
    {
      key: 'baseNightlyRate',
      header: 'Giá / đêm (chưa VAT)',
      render: (rt) => <span className="font-semibold text-navy-900">{formatCurrency(rt.baseNightlyRate)}</span>,
    },
    { key: 'capacity', header: 'Sức chứa', hideBelow: 'sm', render: (rt) => `${rt.capacity} người` },
    {
      key: 'isBookable',
      header: 'Mở bán',
      render: (rt) => <ActiveBadge active={rt.isBookable} />,
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (rt) => (
        <button
          type="button"
          className="btn-icon"
          title="Chỉnh sửa & Ảnh MinIO"
          onClick={() => setTypeFormState({ open: true, roomType: rt })}
        >
          <Pencil size={16} />
        </button>
      ),
    },
  ];

  const tabs = [
    { key: 'rooms', label: `Phòng vật lý (${rooms.length})`, icon: BedDouble },
    { key: 'roomTypes', label: `Hạng phòng (${roomTypes.length})`, icon: Layers },
  ];

  return (
    <div>
      <PageHeader title="Quản lý phòng & Hạng phòng" description={`${rooms.length} phòng · ${roomTypes.length} hạng phòng`}>
        {section === 'rooms' ? (
          <>
            <div className="flex rounded-lg bg-slate-100 p-0.5">
              {[
                { key: 'table', icon: List, label: 'Danh sách' },
                { key: 'grid', icon: LayoutGrid, label: 'Room Grid' },
              ].map(({ key, icon: Icon, label }) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setView(key)}
                  className={`flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm font-medium transition-colors ${
                    view === key ? 'bg-white text-navy-800 shadow-sm' : 'text-slate-500 hover:text-navy-700'
                  }`}
                >
                  <Icon size={15} />
                  <span className="hidden sm:inline">{label}</span>
                </button>
              ))}
            </div>
            <button
              type="button"
              className="btn-primary"
              onClick={() => setRoomFormState({ open: true, room: null })}
            >
              <Plus size={16} /> Thêm phòng
            </button>
          </>
        ) : (
          <button
            type="button"
            className="btn-primary"
            onClick={() => setTypeFormState({ open: true, roomType: null })}
          >
            <Plus size={16} /> Thêm hạng phòng
          </button>
        )}
      </PageHeader>

      <Tabs tabs={tabs} active={section} onChange={setSection} className="mb-4" />

      {section === 'rooms' ? (
        <>
          <div className="mb-4 flex flex-wrap gap-2">
            {ROOM_STATUS_LIST.map((s) => (
              <button
                key={s}
                type="button"
                onClick={() => setStatus(status === s ? '' : s)}
                className={`flex items-center gap-2 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors ${
                  status === s ? 'border-navy-600 bg-navy-800 text-white' : 'border-slate-200 bg-white text-slate-600 hover:border-navy-300'
                }`}
              >
                <span className={`h-2 w-2 rounded-full ${ROOM_STATUS[s].dot}`} />
                {ROOM_STATUS[s].label}
                <span className={status === s ? 'text-sky-200' : 'text-slate-400'}>{statusCounts[s]}</span>
              </button>
            ))}
          </div>

          <div className="card overflow-hidden">
            <div className="grid grid-cols-1 gap-3 border-b border-slate-100 p-4 sm:grid-cols-2 xl:grid-cols-5">
              <SearchInput value={search} onChange={setSearch} placeholder="Tìm mã, tên phòng, hạng phòng..." className="sm:col-span-2" />
              <select className="input" value={floor} onChange={(e) => setFloor(e.target.value)} aria-label="Lọc theo tầng">
                <option value="">Tất cả tầng</option>
                {floors.map((f) => (
                  <option key={f} value={f}>
                    Tầng {f}
                  </option>
                ))}
              </select>
              <select className="input" value={typeId} onChange={(e) => setTypeId(e.target.value)} aria-label="Lọc theo hạng phòng">
                <option value="">Tất cả hạng phòng</option>
                {roomTypes.map((rt) => (
                  <option key={rt.id} value={rt.id}>
                    {rt.name} ({rt.code})
                  </option>
                ))}
              </select>
              <select className="input" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Lọc theo trạng thái">
                <option value="">Tất cả trạng thái</option>
                {ROOM_STATUS_LIST.map((s) => (
                  <option key={s} value={s}>
                    {ROOM_STATUS[s].label}
                  </option>
                ))}
              </select>
            </div>

            <DataState
              loading={loading}
              error={error}
              onRetry={loadAll}
              isEmpty={filteredRooms.length === 0}
              emptyProps={{
                icon: BedDouble,
                title: hasFilter ? 'Không tìm thấy phòng phù hợp' : 'Chưa có phòng nào',
                description: hasFilter ? 'Thử thay đổi từ khóa hoặc bộ lọc.' : 'Bắt đầu bằng cách thêm phòng đầu tiên.',
                action: hasFilter ? (
                  <button type="button" className="btn-secondary" onClick={clearFilters}>
                    Xóa bộ lọc
                  </button>
                ) : (
                  <button type="button" className="btn-primary" onClick={() => setRoomFormState({ open: true, room: null })}>
                    <Plus size={16} /> Thêm phòng
                  </button>
                ),
              }}
            >
              {view === 'table' ? (
                <DataTable columns={roomColumns} data={filteredRooms} onRowClick={setDetailRoom} />
              ) : (
                <RoomGrid rooms={filteredRooms} onSelect={setDetailRoom} />
              )}
            </DataState>
          </div>
        </>
      ) : (
        <div className="card overflow-hidden">
          <DataState
            loading={loading}
            error={error}
            onRetry={loadAll}
            isEmpty={roomTypes.length === 0}
            emptyProps={{
              icon: Layers,
              title: 'Chưa có hạng phòng nào',
              description: 'Thêm hạng phòng đầu tiên để thiết lập giá niêm yết.',
              action: (
                <button type="button" className="btn-primary" onClick={() => setTypeFormState({ open: true, roomType: null })}>
                  <Plus size={16} /> Thêm hạng phòng
                </button>
              ),
            }}
          >
            <DataTable
              columns={roomTypeColumns}
              data={roomTypes}
              onRowClick={(rt) => setTypeFormState({ open: true, roomType: rt })}
            />
          </DataState>
        </div>
      )}

      <RoomForm
        open={roomFormState.open}
        room={roomFormState.room}
        roomTypes={roomTypes}
        onClose={() => setRoomFormState({ open: false, room: null })}
        onSubmit={handleRoomSubmit}
      />
      <RoomTypeForm
        open={typeFormState.open}
        roomType={typeFormState.roomType}
        onClose={() => setTypeFormState({ open: false, roomType: null })}
        onSubmit={handleRoomTypeSubmit}
        onMediaChanged={loadAll}
      />
      <RoomDetailModal
        room={detailRoom}
        onClose={() => setDetailRoom(null)}
        onEdit={(r) => {
          setDetailRoom(null);
          setRoomFormState({ open: true, room: r });
        }}
        onArchive={(r) => {
          setDetailRoom(null);
          setArchiveTarget(r);
        }}
        onMarkMaintenance={handleMarkMaintenance}
        onMarkReady={handleMarkReady}
      />
      <ConfirmDialog
        open={Boolean(archiveTarget)}
        danger
        loading={archiving}
        title="Lưu trữ phòng"
        message={
          <>
            Lưu trữ <b>{archiveTarget?.name}</b> ({archiveTarget?.code})? Phòng sẽ ngừng khai thác nhưng dữ liệu lịch sử vẫn được giữ nguyên.
          </>
        }
        confirmText="Lưu trữ phòng"
        onConfirm={confirmArchive}
        onCancel={() => setArchiveTarget(null)}
      />
    </div>
  );
}
