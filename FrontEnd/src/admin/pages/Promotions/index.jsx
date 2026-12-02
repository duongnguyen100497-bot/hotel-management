import { useCallback, useEffect, useState } from 'react';
import { Ban, Edit3, Loader2, Plus, RefreshCw, Tag } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import promotionService from '../../services/promotionService.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import { formatCurrency } from '../../../shared/utils/formatters.js';

function toLocalDatetimeInput(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function defaultForm() {
  const now = new Date();
  const nextMonth = new Date(now.getTime() + 30 * 24 * 60 * 60 * 1000);
  return {
    code: '',
    scope: 'ROOM',
    description: '',
    discountType: 'percentage',
    percent: '10',
    maxDiscount: '',
    amount: '',
    validFrom: toLocalDatetimeInput(now.toISOString()),
    validUntil: toLocalDatetimeInput(nextMonth.toISOString()),
    maxUses: '',
    maxUsesPerCustomer: '',
    enableMinAmount: false,
    minAmount: '',
    enableStayRange: false,
    stayFrom: '',
    stayTo: '',
    stayMode: 'checkin_in_range',
    enablePaymentSource: false,
    allowWallet: true,
    allowSepay: true,
    version: 1,
  };
}

function promoToForm(p) {
  const dp = p.discountParams || {};
  const cs = Array.isArray(p.constraints) ? p.constraints : [];
  const minC = cs.find((c) => c.kind === 'min_amount');
  const stayC = cs.find((c) => c.kind === 'stay_date_range');
  const payC = cs.find((c) => c.kind === 'payment_source');
  const allowed = payC?.params?.allowed || ['wallet', 'sepay'];
  return {
    code: p.code || '',
    scope: p.scope || 'ROOM',
    description: p.description || '',
    discountType: p.discountType || 'percentage',
    percent: dp.percent != null ? String(dp.percent) : '',
    maxDiscount: dp.maxDiscount != null ? String(dp.maxDiscount) : '',
    amount: dp.amount != null ? String(dp.amount) : '',
    validFrom: toLocalDatetimeInput(p.validFrom),
    validUntil: toLocalDatetimeInput(p.validUntil),
    maxUses: p.maxUses != null ? String(p.maxUses) : '',
    maxUsesPerCustomer: p.maxUsesPerCustomer != null ? String(p.maxUsesPerCustomer) : '',
    enableMinAmount: Boolean(minC),
    minAmount: minC?.params?.minAmount != null ? String(minC.params.minAmount) : '',
    enableStayRange: Boolean(stayC),
    stayFrom: stayC?.params?.from || '',
    stayTo: stayC?.params?.to || '',
    stayMode: stayC?.params?.mode || 'checkin_in_range',
    enablePaymentSource: Boolean(payC),
    allowWallet: allowed.includes('wallet'),
    allowSepay: allowed.includes('sepay'),
    version: p.version || 1,
  };
}

function buildPayload(form, isEdit) {
  const discountParams =
    form.discountType === 'percentage'
      ? {
          percent: Number(form.percent),
          ...(form.maxDiscount !== '' ? { maxDiscount: Number(form.maxDiscount) } : {}),
        }
      : { amount: Number(form.amount) };

  const constraints = [];
  if (form.enableMinAmount && form.minAmount !== '') {
    constraints.push({ kind: 'min_amount', params: { minAmount: Number(form.minAmount) } });
  }
  if (form.scope === 'ROOM' && form.enableStayRange && form.stayFrom && form.stayTo) {
    constraints.push({
      kind: 'stay_date_range',
      params: { from: form.stayFrom, to: form.stayTo, mode: form.stayMode || 'checkin_in_range' },
    });
  }
  if (form.scope === 'ROOM' && form.enablePaymentSource) {
    const allowed = [];
    if (form.allowWallet) allowed.push('wallet');
    if (form.allowSepay) allowed.push('sepay');
    constraints.push({ kind: 'payment_source', params: { allowed } });
  }

  const base = {
    description: form.description.trim(),
    discountParams,
    constraints,
    validFrom: new Date(form.validFrom).toISOString(),
    validUntil: new Date(form.validUntil).toISOString(),
    maxUses: form.scope === 'ROOM' && form.maxUses !== '' ? Number(form.maxUses) : null,
    maxUsesPerCustomer: form.scope === 'ROOM' && form.maxUsesPerCustomer !== '' ? Number(form.maxUsesPerCustomer) : null,
  };

  if (isEdit) {
    return { ...base, version: form.version };
  }
  return {
    ...base,
    code: form.code.trim().toUpperCase(),
    scope: form.scope,
    discountType: form.discountType,
  };
}

function formatDiscountLabel(p) {
  const dp = p.discountParams || {};
  if (p.discountType === 'percentage') {
    const cap = dp.maxDiscount ? ` (tối đa ${formatCurrency(Number(dp.maxDiscount))})` : '';
    return `Giảm ${dp.percent}%${cap}`;
  }
  return `Giảm ${formatCurrency(Number(dp.amount || 0))}`;
}

export default function PromotionsPage() {
  const toast = useToast();
  const [items, setItems] = useState([]);
  const [loading, setLoading] = useState(true);
  const [scopeFilter, setScopeFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(defaultForm);
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await promotionService.list({ scope: scopeFilter, status: statusFilter });
      setItems(Array.isArray(data) ? data : []);
    } catch (e) {
      toast.error(e.message || 'Không thể tải danh sách mã giảm giá');
    } finally {
      setLoading(false);
    }
  }, [scopeFilter, statusFilter, toast]);

  useEffect(() => {
    load();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setForm(defaultForm());
    setModalOpen(true);
  };

  const openEdit = (p) => {
    setEditing(p);
    setForm(promoToForm(p));
    setModalOpen(true);
  };

  const handleSave = async (e) => {
    e.preventDefault();
    setSaving(true);
    try {
      const payload = buildPayload(form, Boolean(editing));
      if (editing) {
        await promotionService.update(editing.id, payload);
        toast.success(`Đã cập nhật mã ${editing.code}`);
      } else {
        await promotionService.create(payload);
        toast.success(`Đã tạo mã giảm giá ${payload.code}`);
      }
      setModalOpen(false);
      await load();
    } catch (err) {
      toast.error(err.message || 'Lưu mã giảm giá thất bại');
    } finally {
      setSaving(false);
    }
  };

  const handleDisable = async (p) => {
    if (!window.confirm(`Vô hiệu hóa mã giảm giá "${p.code}"?`)) return;
    try {
      await promotionService.disable(p.id);
      toast.success(`Đã vô hiệu hóa mã ${p.code}`);
      await load();
    } catch (err) {
      toast.error(err.message || 'Không thể vô hiệu hóa mã');
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-navy-900">Mã giảm giá (Promotion Codes)</h1>
          <p className="text-sm text-slate-500">Quản lý mã giảm giá tiền phòng (ROOM) và dịch vụ đi kèm khi check-out (SERVICE).</p>
        </div>
        <div className="flex items-center gap-2">
          <button type="button" className="btn-secondary" onClick={load} disabled={loading}>
            <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> Làm mới
          </button>
          <button type="button" className="btn-primary" onClick={openCreate}>
            <Plus size={16} /> Tạo mã mới
          </button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-200 bg-white p-4">
        <select className="input !w-auto" value={scopeFilter} onChange={(e) => setScopeFilter(e.target.value)}>
          <option value="">Tất cả phạm vi</option>
          <option value="ROOM">Tiền phòng (ROOM)</option>
          <option value="SERVICE">Dịch vụ (SERVICE)</option>
        </select>
        <select className="input !w-auto" value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
          <option value="">Tất cả trạng thái</option>
          <option value="active">Đang hoạt động</option>
          <option value="disabled">Đã vô hiệu hóa</option>
        </select>
      </div>

      <div className="overflow-x-auto rounded-xl border border-slate-200 bg-white shadow-sm">
        <table className="min-w-full divide-y divide-slate-200 text-sm">
          <thead className="bg-slate-50 text-left text-xs font-semibold uppercase text-slate-500">
            <tr>
              <th className="px-4 py-3">Mã</th>
              <th className="px-4 py-3">Phạm vi</th>
              <th className="px-4 py-3">Mức giảm</th>
              <th className="px-4 py-3">Lượt dùng</th>
              <th className="px-4 py-3">Hiệu lực</th>
              <th className="px-4 py-3">Trạng thái</th>
              <th className="px-4 py-3 text-right">Thao tác</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {loading ? (
              <tr>
                <td colSpan={7} className="px-4 py-10 text-center text-slate-400">
                  <Loader2 size={18} className="mx-auto animate-spin" />
                </td>
              </tr>
            ) : items.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-10 text-center text-slate-400">
                  Chưa có mã giảm giá nào.
                </td>
              </tr>
            ) : (
              items.map((p) => {
                const isExpired = new Date(p.validUntil) < new Date();
                return (
                  <tr key={p.id} className="hover:bg-slate-50/70">
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-2 font-mono font-semibold text-navy-900">
                        <Tag size={14} className="text-sky-600" />
                        {p.code}
                      </div>
                      {p.description && <p className="mt-0.5 text-xs text-slate-500">{p.description}</p>}
                    </td>
                    <td className="px-4 py-3">
                      <span
                        className={`inline-flex rounded-full px-2.5 py-0.5 text-xs font-medium ${
                          p.scope === 'ROOM' ? 'bg-sky-100 text-sky-800' : 'bg-purple-100 text-purple-800'
                        }`}
                      >
                        {p.scope === 'ROOM' ? 'Tiền phòng' : 'Dịch vụ'}
                      </span>
                    </td>
                    <td className="px-4 py-3 font-medium text-slate-800">{formatDiscountLabel(p)}</td>
                    <td className="px-4 py-3 text-slate-700">
                      {p.scope === 'SERVICE' ? (
                        <span className="text-xs text-slate-500">Không giới hạn</span>
                      ) : p.maxUses != null ? (
                        <span>
                          <b>{p.usedCount}</b> / {p.maxUses}
                          <span className="ml-1.5 text-xs text-slate-400">(còn {p.remaining ?? Math.max(0, p.maxUses - p.usedCount)})</span>
                        </span>
                      ) : (
                        <span>{p.usedCount} / ∞</span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-xs text-slate-600">
                      <div>Từ: {new Date(p.validFrom).toLocaleString('vi-VN')}</div>
                      <div>Đến: {new Date(p.validUntil).toLocaleString('vi-VN')}</div>
                    </td>
                    <td className="px-4 py-3">
                      {p.status === 'disabled' ? (
                        <span className="inline-flex rounded-full bg-slate-200 px-2.5 py-0.5 text-xs font-medium text-slate-700">Đã vô hiệu hóa</span>
                      ) : isExpired ? (
                        <span className="inline-flex rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-medium text-amber-800">Hết hạn</span>
                      ) : (
                        <span className="inline-flex rounded-full bg-emerald-100 px-2.5 py-0.5 text-xs font-medium text-emerald-800">Hoạt động</span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button type="button" className="btn-secondary !px-2.5 !py-1 text-xs" onClick={() => openEdit(p)}>
                          <Edit3 size={13} /> Sửa
                        </button>
                        {p.status === 'active' && (
                          <button
                            type="button"
                            className="inline-flex items-center gap-1 rounded-lg border border-rose-200 px-2.5 py-1 text-xs font-medium text-rose-700 hover:bg-rose-50"
                            onClick={() => handleDisable(p)}
                          >
                            <Ban size={13} /> Vô hiệu hóa
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>

      {modalOpen && (
        <Modal
          open
          onClose={saving ? undefined : () => setModalOpen(false)}
          title={editing ? `Cập nhật mã ${editing.code}` : 'Tạo mã giảm giá mới'}
          size="lg"
          footer={
            <>
              <button type="button" className="btn-secondary" onClick={() => setModalOpen(false)} disabled={saving}>
                Hủy
              </button>
              <button type="submit" form="promo-form" className="btn-primary" disabled={saving}>
                {saving && <Loader2 size={15} className="animate-spin" />}
                {editing ? 'Lưu thay đổi' : 'Tạo mã'}
              </button>
            </>
          }
        >
          <form id="promo-form" onSubmit={handleSave} className="space-y-4 text-sm">
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div>
                <label className="mb-1 block font-medium text-slate-700">Mã code *</label>
                <input
                  required
                  disabled={Boolean(editing)}
                  className="input uppercase"
                  placeholder="VD: SUMMER20"
                  value={form.code}
                  onChange={(e) => setForm((f) => ({ ...f, code: e.target.value.toUpperCase() }))}
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">Phạm vi áp dụng *</label>
                <select
                  disabled={Boolean(editing)}
                  className="input"
                  value={form.scope}
                  onChange={(e) => setForm((f) => ({ ...f, scope: e.target.value }))}
                >
                  <option value="ROOM">Tiền phòng (ROOM)</option>
                  <option value="SERVICE">Dịch vụ đi kèm (SERVICE)</option>
                </select>
              </div>
            </div>

            <div>
              <label className="mb-1 block font-medium text-slate-700">Mô tả</label>
              <input
                className="input"
                placeholder="Mô tả ngắn hiển thị cho quản trị viên"
                value={form.description}
                onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))}
              />
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
              <div>
                <label className="mb-1 block font-medium text-slate-700">Kiểu giảm giá *</label>
                <select
                  disabled={Boolean(editing)}
                  className="input"
                  value={form.discountType}
                  onChange={(e) => setForm((f) => ({ ...f, discountType: e.target.value }))}
                >
                  <option value="percentage">Phần trăm (%)</option>
                  <option value="fixed_amount">Số tiền cố định (VND)</option>
                </select>
              </div>
              {form.discountType === 'percentage' ? (
                <>
                  <div>
                    <label className="mb-1 block font-medium text-slate-700">Phần trăm giảm (1-100) *</label>
                    <input
                      required
                      type="number"
                      min="1"
                      max="100"
                      step="0.01"
                      className="input"
                      value={form.percent}
                      onChange={(e) => setForm((f) => ({ ...f, percent: e.target.value }))}
                    />
                  </div>
                  <div>
                    <label className="mb-1 block font-medium text-slate-700">Giảm tối đa (VND)</label>
                    <input
                      type="number"
                      min="1"
                      className="input"
                      placeholder="Không giới hạn"
                      value={form.maxDiscount}
                      onChange={(e) => setForm((f) => ({ ...f, maxDiscount: e.target.value }))}
                    />
                  </div>
                </>
              ) : (
                <div className="sm:col-span-2">
                  <label className="mb-1 block font-medium text-slate-700">Số tiền giảm cố định (VND) *</label>
                  <input
                    required
                    type="number"
                    min="1"
                    className="input"
                    placeholder="VD: 200000"
                    value={form.amount}
                    onChange={(e) => setForm((f) => ({ ...f, amount: e.target.value }))}
                  />
                </div>
              )}
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div>
                <label className="mb-1 block font-medium text-slate-700">Hiệu lực từ *</label>
                <input
                  required
                  type="datetime-local"
                  className="input"
                  value={form.validFrom}
                  onChange={(e) => setForm((f) => ({ ...f, validFrom: e.target.value }))}
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">Hiệu lực đến *</label>
                <input
                  required
                  type="datetime-local"
                  className="input"
                  value={form.validUntil}
                  onChange={(e) => setForm((f) => ({ ...f, validUntil: e.target.value }))}
                />
              </div>
            </div>

            {form.scope === 'ROOM' ? (
              <div className="grid grid-cols-1 gap-4 rounded-xl bg-slate-50 p-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block font-medium text-slate-700">Tổng lượt sử dụng tối đa</label>
                  <input
                    type="number"
                    min={editing?.usedCount || 1}
                    className="input"
                    placeholder="Để trống nếu không giới hạn"
                    value={form.maxUses}
                    onChange={(e) => setForm((f) => ({ ...f, maxUses: e.target.value }))}
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-slate-700">Số lượt tối đa / khách</label>
                  <input
                    type="number"
                    min="1"
                    className="input"
                    placeholder="Để trống nếu không giới hạn"
                    value={form.maxUsesPerCustomer}
                    onChange={(e) => setForm((f) => ({ ...f, maxUsesPerCustomer: e.target.value }))}
                  />
                </div>
              </div>
            ) : (
              <p className="rounded-lg bg-purple-50 px-3 py-2 text-xs text-purple-800">
                Mã dịch vụ (SERVICE) không giới hạn số lượt sử dụng và không kiểm tra nguồn tiền thanh toán.
              </p>
            )}

            {/* Dynamic Constraints */}
            <div className="space-y-3 rounded-xl border border-slate-200 p-4">
              <h4 className="font-semibold text-navy-900">Ràng buộc điều kiện</h4>

              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={form.enableMinAmount}
                  onChange={(e) => setForm((f) => ({ ...f, enableMinAmount: e.target.checked }))}
                />
                <span>Giá trị tạm tính (trước VAT) tối thiểu</span>
              </label>
              {form.enableMinAmount && (
                <input
                  type="number"
                  min="1"
                  className="input"
                  placeholder="VD: 1000000"
                  value={form.minAmount}
                  onChange={(e) => setForm((f) => ({ ...f, minAmount: e.target.value }))}
                />
              )}

              {form.scope === 'ROOM' && (
                <>
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={form.enableStayRange}
                      onChange={(e) => setForm((f) => ({ ...f, enableStayRange: e.target.checked }))}
                    />
                    <span>Giới hạn khoảng ngày lưu trú</span>
                  </label>
                  {form.enableStayRange && (
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                      <input type="date" className="input" value={form.stayFrom} onChange={(e) => setForm((f) => ({ ...f, stayFrom: e.target.value }))} />
                      <input type="date" className="input" value={form.stayTo} onChange={(e) => setForm((f) => ({ ...f, stayTo: e.target.value }))} />
                      <select className="input" value={form.stayMode} onChange={(e) => setForm((f) => ({ ...f, stayMode: e.target.value }))}>
                        <option value="checkin_in_range">Check-in trong khoảng</option>
                        <option value="full_stay_in_range">Cả kỳ lưu trú trong khoảng</option>
                      </select>
                    </div>
                  )}

                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={form.enablePaymentSource}
                      onChange={(e) => setForm((f) => ({ ...f, enablePaymentSource: e.target.checked }))}
                    />
                    <span>Giới hạn nguồn tiền thanh toán</span>
                  </label>
                  {form.enablePaymentSource && (
                    <div className="flex items-center gap-6 pl-6">
                      <label className="flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={form.allowWallet}
                          onChange={(e) => setForm((f) => ({ ...f, allowWallet: e.target.checked }))}
                        />
                        <span>Ví điện tử (Wallet)</span>
                      </label>
                      <label className="flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={form.allowSepay}
                          onChange={(e) => setForm((f) => ({ ...f, allowSepay: e.target.checked }))}
                        />
                        <span>Chuyển khoản (SePay)</span>
                      </label>
                    </div>
                  )}
                </>
              )}
            </div>
          </form>
        </Modal>
      )}
    </div>
  );
}
