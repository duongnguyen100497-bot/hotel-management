import { useMemo, useState } from 'react';
import { Ban, ConciergeBell, Pencil, Plus } from 'lucide-react';
import PageHeader from '../../components/common/PageHeader.jsx';
import SearchInput from '../../components/common/SearchInput.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import ConfirmDialog from '../../components/common/ConfirmDialog.jsx';
import Toggle from '../../components/common/Toggle.jsx';
import { ActiveBadge } from '../../components/common/StatusBadge.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import ServiceForm from './ServiceForm.jsx';
import useCrud from '../../hooks/useCrud.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import serviceCatalogService from '../../services/serviceCatalogService.js';
import { SERVICE_CATEGORY_OPTIONS, serviceCategoryLabel } from '../../../shared/utils/constants.js';
import { formatCurrency } from '../../../shared/utils/formatters.js';
import { matchesSearch } from '../../utils/text.js';

export default function Services() {
  const toast = useToast();
  const { items, loading, error, reload, create, update, replaceItem } = useCrud(serviceCatalogService);

  const [search, setSearch] = useState('');
  const [category, setCategory] = useState('');
  const [status, setStatus] = useState('');
  const [formState, setFormState] = useState({ open: false, service: null });
  const [deactivateTarget, setDeactivateTarget] = useState(null);
  const [deactivating, setDeactivating] = useState(false);
  const [togglingId, setTogglingId] = useState(null);

  const filtered = useMemo(
    () =>
      items.filter(
        (s) =>
          matchesSearch(s, ['code', 'name', 'category', 'description'], search) &&
          (!category || s.category === category) &&
          (!status || String(s.isActive ?? s.active) === status),
      ),
    [items, search, category, status],
  );

  const hasFilter = Boolean(search || category || status);
  const activeCount = items.filter((s) => s.isActive ?? s.active).length;
  const closeForm = () => setFormState({ open: false, service: null });

  const handleSubmit = async (payload) => {
    try {
      if (formState.service) {
        await update(formState.service.id, payload);
        toast.success(`Đã cập nhật dịch vụ ${payload.name}`);
      } else {
        const created = await create(payload);
        toast.success(`Đã thêm dịch vụ ${created.code}`);
      }
      closeForm();
    } catch (e) {
      toast.error(e.message);
    }
  };

  const handleToggle = async (service, isActive) => {
    setTogglingId(service.id);
    try {
      const updated = isActive
        ? await serviceCatalogService.update(service.id, { isActive: true, version: service.version })
        : await serviceCatalogService.deactivate(service.id, service.version);
      replaceItem(updated);
      toast.success(`${service.name}: ${isActive ? 'đang hoạt động' : 'tạm ngưng'}`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setTogglingId(null);
    }
  };

  const confirmDeactivate = async () => {
    setDeactivating(true);
    try {
      const updated = await serviceCatalogService.deactivate(deactivateTarget.id, deactivateTarget.version);
      replaceItem(updated);
      toast.success(`Đã tạm ngưng dịch vụ ${deactivateTarget.name}`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setDeactivating(false);
      setDeactivateTarget(null);
    }
  };

  const columns = [
    { key: 'code', header: 'Mã DV', render: (s) => <span className="font-mono font-semibold text-navy-800">{s.code}</span> },
    {
      key: 'name',
      header: 'Dịch vụ',
      render: (s) => (
        <div className="max-w-xs">
          <p className="font-medium text-slate-800">{s.name}</p>
          <p className="truncate text-xs text-slate-400">{s.description}</p>
        </div>
      ),
    },
    {
      key: 'category',
      header: 'Danh mục',
      hideBelow: 'sm',
      render: (s) => (
        <span className="rounded-full bg-sky-50 px-2.5 py-0.5 text-xs font-medium text-navy-700">
          {serviceCategoryLabel(s.category)}
        </span>
      ),
    },
    {
      key: 'unitPrice',
      header: 'Đơn giá (chưa VAT)',
      render: (s) => <span className="font-medium">{formatCurrency(s.unitPrice ?? s.price)}</span>,
    },
    {
      key: 'isActive',
      header: 'Trạng thái',
      render: (s) => {
        const isActive = Boolean(s.isActive ?? s.active);
        return (
          <div className="flex items-center gap-2" onClick={(e) => e.stopPropagation()}>
            <Toggle
              checked={isActive}
              disabled={togglingId === s.id}
              onChange={(v) => handleToggle(s, v)}
              label={`Bật/tắt ${s.name}`}
            />
            <span className="hidden lg:inline">
              <ActiveBadge active={isActive} />
            </span>
          </div>
        );
      },
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (s) => (
        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
          <button
            type="button"
            className="btn-icon"
            title="Chỉnh sửa"
            onClick={() => setFormState({ open: true, service: s })}
          >
            <Pencil size={16} />
          </button>
          {(s.isActive ?? s.active) && (
            <button
              type="button"
              className="btn-icon hover:!bg-red-50 hover:!text-red-600"
              title="Ngừng cung cấp"
              onClick={() => setDeactivateTarget(s)}
            >
              <Ban size={16} />
            </button>
          )}
        </div>
      ),
    },
  ];

  return (
    <div>
      <PageHeader title="Quản lý dịch vụ" description={`${items.length} dịch vụ · ${activeCount} đang hoạt động`}>
        <button type="button" className="btn-primary" onClick={() => setFormState({ open: true, service: null })}>
          <Plus size={16} /> Thêm dịch vụ
        </button>
      </PageHeader>

      <div className="card overflow-hidden">
        <div className="grid grid-cols-1 gap-3 border-b border-slate-100 p-4 sm:grid-cols-2 xl:grid-cols-4">
          <SearchInput value={search} onChange={setSearch} placeholder="Tìm tên, mã DV, mô tả..." className="sm:col-span-2" />
          <select
            className="input"
            value={category}
            onChange={(e) => setCategory(e.target.value)}
            aria-label="Lọc theo danh mục"
          >
            <option value="">Tất cả danh mục</option>
            {SERVICE_CATEGORY_OPTIONS.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </select>
          <select
            className="input"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            aria-label="Lọc theo trạng thái"
          >
            <option value="">Tất cả trạng thái</option>
            <option value="true">Đang hoạt động</option>
            <option value="false">Tạm ngưng</option>
          </select>
        </div>

        <DataState
          loading={loading}
          error={error}
          onRetry={reload}
          isEmpty={filtered.length === 0}
          emptyProps={{
            icon: ConciergeBell,
            title: hasFilter ? 'Không tìm thấy dịch vụ' : 'Chưa có dịch vụ',
            description: hasFilter ? 'Thử thay đổi từ khóa hoặc bộ lọc.' : 'Thêm dịch vụ đầu tiên của khách sạn.',
            action: hasFilter ? (
              <button
                type="button"
                className="btn-secondary"
                onClick={() => {
                  setSearch('');
                  setCategory('');
                  setStatus('');
                }}
              >
                Xóa bộ lọc
              </button>
            ) : undefined,
          }}
        >
          <DataTable columns={columns} data={filtered} />
        </DataState>
      </div>

      <ServiceForm open={formState.open} service={formState.service} onClose={closeForm} onSubmit={handleSubmit} />
      <ConfirmDialog
        open={Boolean(deactivateTarget)}
        danger
        loading={deactivating}
        title="Ngừng cung cấp dịch vụ"
        message={
          <>
            Tạm ngưng dịch vụ <b>{deactivateTarget?.name}</b>? Hóa đơn đã lập trước đó không bị ảnh hưởng.
          </>
        }
        confirmText="Tạm ngưng"
        onConfirm={confirmDeactivate}
        onCancel={() => setDeactivateTarget(null)}
      />
    </div>
  );
}
