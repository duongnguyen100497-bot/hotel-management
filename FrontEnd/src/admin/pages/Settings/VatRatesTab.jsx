import { useCallback, useEffect, useState } from 'react';
import { Loader2, Pencil, Percent, Plus } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import Toggle from '../../components/common/Toggle.jsx';
import { Input } from '../../components/common/FormField.jsx';
import { ActiveBadge } from '../../components/common/StatusBadge.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import vatService from '../../services/vatService.js';

export default function VatRatesTab() {
  const toast = useToast();
  const [rates, setRates] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);
  const [modalState, setModalState] = useState({ open: false, item: null });
  const [form, setForm] = useState({ code: '', name: '', percent: '10', isActive: false });
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setRates(await vatService.list());
    } catch (e) {
      setError(e.message || 'Không thể tải danh sách thuế suất VAT');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const openCreate = () => {
    setForm({ code: '', name: '', percent: '10', isActive: false });
    setModalState({ open: true, item: null });
  };

  const openEdit = (item) => {
    setForm({
      code: item.code,
      name: item.name,
      percent: String(Number(item.rate) * 100),
      isActive: Boolean(item.isActive),
    });
    setModalState({ open: true, item });
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    const pct = Number(form.percent);
    if (!Number.isFinite(pct) || pct < 0 || pct > 100) {
      toast.error('Thuế suất phải nằm trong khoảng 0% - 100%');
      return;
    }
    const decimalRate = (pct / 100).toFixed(4);
    setSaving(true);
    try {
      if (modalState.item) {
        await vatService.update(modalState.item.id, {
          name: form.name,
          rate: decimalRate,
          isActive: form.isActive,
          version: modalState.item.version,
        });
        toast.success('Đã cập nhật thuế suất VAT');
      } else {
        await vatService.create({
          code: form.code,
          name: form.name,
          rate: decimalRate,
          isActive: form.isActive,
        });
        toast.success('Đã thêm thuế suất VAT mới');
      }
      setModalState({ open: false, item: null });
      await load();
    } catch (err) {
      toast.error(err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async (item, nextActive) => {
    try {
      if (nextActive) {
        await vatService.update(item.id, { isActive: true, version: item.version });
        toast.success(`Đã kích hoạt ${item.name} làm thuế suất hiện hành`);
      } else {
        await vatService.deactivate(item.id, item.version);
        toast.success(`Đã ngừng áp dụng ${item.name}`);
      }
      await load();
    } catch (err) {
      toast.error(err.message);
    }
  };

  const columns = [
    { key: 'code', header: 'Mã VAT', render: (r) => <span className="font-mono font-semibold text-navy-800">{r.code}</span> },
    { key: 'name', header: 'Tên mức thuế' },
    {
      key: 'rate',
      header: 'Thuế suất',
      render: (r) => <span className="font-semibold text-navy-900">{(Number(r.rate) * 100).toFixed(1)}%</span>,
    },
    {
      key: 'isActive',
      header: 'Trạng thái',
      render: (r) => (
        <div className="flex items-center gap-2">
          <Toggle checked={Boolean(r.isActive)} onChange={(v) => handleToggle(r, v)} label={`Kích hoạt ${r.name}`} />
          <ActiveBadge active={Boolean(r.isActive)} />
        </div>
      ),
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (r) => (
        <button type="button" className="btn-icon" title="Chỉnh sửa" onClick={() => openEdit(r)}>
          <Pencil size={16} />
        </button>
      ),
    },
  ];

  return (
    <div className="card overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 p-5">
        <div>
          <h2 className="text-base font-semibold">Quản lý thuế suất VAT</h2>
          <p className="text-sm text-slate-500">
            Mức thuế VAT đang kích hoạt sẽ được tự động snapshot vào báo giá đặt phòng và hóa đơn.
          </p>
        </div>
        <button type="button" className="btn-primary" onClick={openCreate}>
          <Plus size={16} /> Thêm thuế suất
        </button>
      </div>

      <DataState
        loading={loading}
        error={error}
        onRetry={load}
        isEmpty={rates.length === 0}
        emptyProps={{
          icon: Percent,
          title: 'Chưa có mức thuế VAT',
          description: 'Thêm mức thuế VAT đầu tiên (VD: 10%).',
        }}
      >
        <DataTable columns={columns} data={rates} />
      </DataState>

      <Modal
        open={modalState.open}
        onClose={saving ? undefined : () => setModalState({ open: false, item: null })}
        title={modalState.item ? `Chỉnh sửa ${modalState.item.code}` : 'Thêm thuế suất VAT'}
        size="sm"
        footer={
          <>
            <button
              type="button"
              className="btn-secondary"
              disabled={saving}
              onClick={() => setModalState({ open: false, item: null })}
            >
              Hủy bỏ
            </button>
            <button type="submit" form="vat-form" className="btn-primary" disabled={saving}>
              {saving && <Loader2 size={16} className="animate-spin" />}
              {modalState.item ? 'Lưu thay đổi' : 'Tạo mới'}
            </button>
          </>
        }
      >
        <form id="vat-form" onSubmit={handleSubmit} className="space-y-4">
          <Input
            label="Mã thuế suất"
            value={form.code}
            onChange={(e) => setForm((f) => ({ ...f, code: e.target.value }))}
            placeholder="VD: VAT_8"
            disabled={Boolean(modalState.item)}
            readOnly={Boolean(modalState.item)}
            required
          />
          <Input
            label="Tên hiển thị"
            value={form.name}
            onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
            placeholder="VD: Thuế GTGT ưu đãi 8%"
            required
          />
          <Input
            label="Thuế suất (%)"
            type="number"
            min="0"
            max="100"
            step="0.5"
            value={form.percent}
            onChange={(e) => setForm((f) => ({ ...f, percent: e.target.value }))}
            required
          />
          <div className="flex items-center justify-between rounded-lg border border-slate-200 px-3 py-2.5">
            <span className="text-sm font-medium text-slate-700">Kích hoạt áp dụng ngay</span>
            <Toggle
              checked={Boolean(form.isActive)}
              onChange={(isActive) => setForm((f) => ({ ...f, isActive }))}
              label="Kích hoạt áp dụng ngay"
            />
          </div>
        </form>
      </Modal>
    </div>
  );
}
