import { useMemo, useState } from 'react';
import { Archive, History, Pencil, Plus, Users } from 'lucide-react';
import PageHeader from '../../components/common/PageHeader.jsx';
import SearchInput from '../../components/common/SearchInput.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import ConfirmDialog from '../../components/common/ConfirmDialog.jsx';
import Avatar from '../../components/common/Avatar.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import CustomerForm from './CustomerForm.jsx';
import CustomerDetailModal from './CustomerDetailModal.jsx';
import useCrud from '../../hooks/useCrud.js';
import useFetch from '../../../shared/hooks/useFetch.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import customerService from '../../../shared/services/customerService.js';
import bookingService from '../../../shared/services/bookingService.js';
import { NATIONALITY_OPTIONS, nationalityLabel } from '../../../shared/utils/constants.js';

export default function Customers() {
  const toast = useToast();
  const { items, loading, error, reload, create, update, remove } = useCrud(customerService);
  const bookingsQuery = useFetch(bookingService.getAll);

  const [search, setSearch] = useState('');
  const [nationalityCode, setNationalityCode] = useState('');
  const [formState, setFormState] = useState({ open: false, customer: null });
  const [detail, setDetail] = useState(null);
  const [archiveTarget, setArchiveTarget] = useState(null);
  const [archiving, setArchiving] = useState(false);

  const stayCount = useMemo(() => {
    const map = {};
    (bookingsQuery.data || [])
      .filter((b) => ['Checked-in', 'Checked-out', 'checked_in', 'checked_out'].includes(b.status))
      .forEach((b) => {
        map[b.customerId] = (map[b.customerId] || 0) + 1;
      });
    return map;
  }, [bookingsQuery.data]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return items.filter((c) => {
      const govId = (c.governmentId || c.idNumber || '').toLowerCase();
      const nat = c.nationalityCode || c.nationality || '';
      const matchSearch =
        !q ||
        (c.fullName || '').toLowerCase().includes(q) ||
        (c.id || '').toLowerCase().includes(q) ||
        (c.phone || '').includes(q) ||
        (c.email || '').toLowerCase().includes(q) ||
        govId.includes(q);
      const matchNat = !nationalityCode || nat === nationalityCode;
      return matchSearch && matchNat;
    });
  }, [items, search, nationalityCode]);

  const hasFilter = search || nationalityCode;
  const openEdit = (customer) => {
    setDetail(null);
    setFormState({ open: true, customer });
  };
  const closeForm = () => setFormState({ open: false, customer: null });

  const handleSubmit = async (payload) => {
    try {
      if (formState.customer) {
        await update(formState.customer.id, payload);
        toast.success(`Đã cập nhật khách hàng ${payload.fullName}`);
      } else {
        await create(payload);
        toast.success(`Đã thêm khách hàng ${payload.fullName}`);
      }
      closeForm();
    } catch (e) {
      toast.error(e.message);
    }
  };

  const askArchive = (customer) => {
    setDetail(null);
    setArchiveTarget(customer);
  };

  const confirmArchive = async () => {
    setArchiving(true);
    try {
      await remove(archiveTarget.id);
      toast.success(`Đã lưu trữ khách hàng ${archiveTarget.fullName}`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setArchiving(false);
      setArchiveTarget(null);
    }
  };

  const columns = [
    {
      key: 'fullName',
      header: 'Họ và tên',
      render: (c) => (
        <div className="flex items-center gap-2.5">
          <Avatar name={c.fullName} size={32} />
          <div>
            <p className="font-medium text-slate-800">{c.fullName}</p>
            <p className="text-xs text-slate-400">{c.email || 'Chưa có email'}</p>
          </div>
        </div>
      ),
    },
    { key: 'phone', header: 'Số điện thoại', hideBelow: 'sm' },
    {
      key: 'governmentId',
      header: 'CCCD / Hộ chiếu',
      hideBelow: 'lg',
      render: (c) => c.governmentId || c.idNumber || <span className="text-slate-300">—</span>,
    },
    {
      key: 'nationalityCode',
      header: 'Quốc tịch',
      hideBelow: 'md',
      render: (c) => nationalityLabel(c.nationalityCode || c.nationality),
    },
    {
      key: 'source',
      header: 'Nguồn',
      hideBelow: 'md',
      render: (c) => (
        <span className="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-600">
          {c.source === 'online' ? 'Trực tuyến' : 'Tại quầy'}
        </span>
      ),
    },
    {
      key: 'stays',
      header: 'Lượt lưu trú',
      hideBelow: 'lg',
      render: (c) => (bookingsQuery.data ? `${stayCount[c.id] || 0} lượt` : '…'),
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (c) => (
        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
          <button type="button" className="btn-icon" title="Chi tiết & Lịch sử" onClick={() => setDetail(c)}>
            <History size={16} />
          </button>
          <button type="button" className="btn-icon" title="Chỉnh sửa" onClick={() => openEdit(c)}>
            <Pencil size={16} />
          </button>
          <button
            type="button"
            className="btn-icon hover:!bg-red-50 hover:!text-red-600"
            title="Lưu trữ khách hàng"
            onClick={() => askArchive(c)}
          >
            <Archive size={16} />
          </button>
        </div>
      ),
    },
  ];

  return (
    <div>
      <PageHeader title="Quản lý khách hàng" description={`${items.length} khách hàng`}>
        <button type="button" className="btn-primary" onClick={() => setFormState({ open: true, customer: null })}>
          <Plus size={16} /> Thêm khách hàng
        </button>
      </PageHeader>

      <div className="card overflow-hidden">
        <div className="grid grid-cols-1 gap-3 border-b border-slate-100 p-4 sm:grid-cols-3">
          <SearchInput value={search} onChange={setSearch} placeholder="Tìm tên, SĐT, email, CCCD..." className="sm:col-span-2" />
          <select
            className="input"
            value={nationalityCode}
            onChange={(e) => setNationalityCode(e.target.value)}
            aria-label="Lọc theo quốc tịch"
          >
            <option value="">Tất cả quốc tịch</option>
            {NATIONALITY_OPTIONS.map((n) => (
              <option key={n.value} value={n.value}>
                {n.label}
              </option>
            ))}
          </select>
        </div>

        <DataState
          loading={loading}
          error={error}
          onRetry={reload}
          isEmpty={filtered.length === 0}
          emptyProps={{
            icon: Users,
            title: hasFilter ? 'Không tìm thấy khách hàng' : 'Chưa có khách hàng',
            description: hasFilter ? 'Thử thay đổi từ khóa hoặc bộ lọc.' : 'Thêm khách hàng đầu tiên.',
            action: hasFilter ? (
              <button
                type="button"
                className="btn-secondary"
                onClick={() => {
                  setSearch('');
                  setNationalityCode('');
                }}
              >
                Xóa bộ lọc
              </button>
            ) : undefined,
          }}
        >
          <DataTable columns={columns} data={filtered} onRowClick={setDetail} />
        </DataState>
      </div>

      <CustomerForm open={formState.open} customer={formState.customer} onClose={closeForm} onSubmit={handleSubmit} />
      <CustomerDetailModal customer={detail} onClose={() => setDetail(null)} onEdit={openEdit} onDelete={askArchive} />
      <ConfirmDialog
        open={Boolean(archiveTarget)}
        danger
        loading={archiving}
        title="Lưu trữ khách hàng"
        message={
          <>
            Lưu trữ hồ sơ khách hàng <b>{archiveTarget?.fullName}</b>? Chỉ có thể lưu trữ khi khách không còn đặt phòng đang hoạt động.
          </>
        }
        confirmText="Lưu trữ"
        onConfirm={confirmArchive}
        onCancel={() => setArchiveTarget(null)}
      />
    </div>
  );
}
