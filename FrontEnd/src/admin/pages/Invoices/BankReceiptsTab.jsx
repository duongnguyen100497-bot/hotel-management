import { useCallback, useState } from 'react';
import { CheckCircle2, Landmark, Loader2, RefreshCw } from 'lucide-react';
import DataTable from '../../components/common/DataTable.jsx';
import Modal from '../../components/common/Modal.jsx';
import { Badge } from '../../components/common/StatusBadge.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import { Select, Textarea } from '../../components/common/FormField.jsx';
import useFetch from '../../../shared/hooks/useFetch.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import reconcileService, { BANK_RECEIPT_STATUS } from '../../services/reconcileService.js';
import customerService from '../../../shared/services/customerService.js';
import { formatCurrency, formatDateTime } from '../../../shared/utils/formatters.js';

export default function BankReceiptsTab() {
  const toast = useToast();
  const [statusFilter, setStatusFilter] = useState('unmatched');
  const [target, setTarget] = useState(null);
  const [action, setAction] = useState('credit_customer_wallet');
  const [customerId, setCustomerId] = useState('');
  const [note, setNote] = useState('');
  const [saving, setSaving] = useState(false);

  const loadReceipts = useCallback(() => reconcileService.listBankReceipts({ status: statusFilter, limit: 50 }), [statusFilter]);
  const { data, loading, error, reload, refresh } = useFetch(loadReceipts);
  const customersQuery = useFetch(useCallback(() => customerService.getAll().catch(() => []), []));

  const receipts = data?.data || [];
  const customers = customersQuery.data || [];

  const openReconcile = (receipt) => {
    setTarget(receipt);
    setAction('credit_customer_wallet');
    setCustomerId('');
    setNote('');
  };

  const submitReconcile = async (e) => {
    e.preventDefault();
    if (!target) return;
    if (action === 'credit_customer_wallet' && !customerId) {
      toast.error('Vui lòng chọn khách hàng để cộng tiền vào ví');
      return;
    }
    setSaving(true);
    try {
      await reconcileService.reconcileBankReceipt(target.id, {
        action,
        customerId: action === 'credit_customer_wallet' ? customerId : undefined,
        note: note || (action === 'credit_customer_wallet' ? 'Đối soát thủ công cộng ví khách hàng' : 'Đánh dấu đã xử lý'),
      });
      toast.success('Đã đối soát giao dịch ngân hàng thành công');
      setTarget(null);
      refresh();
    } catch (err) {
      toast.error(err.message || 'Không thể đối soát giao dịch');
    } finally {
      setSaving(false);
    }
  };

  const columns = [
    { key: 'providerTxId', header: 'Mã GD SePay', render: (r) => <span className="font-mono text-xs font-semibold text-navy-800">{r.providerTxId}</span> },
    { key: 'parsedReference', header: 'Mã tham chiếu', render: (r) => <span className="font-mono text-xs">{r.parsedReference || '—'}</span> },
    { key: 'transferContent', header: 'Nội dung CK', hideBelow: 'lg', render: (r) => <span className="max-w-xs truncate text-xs text-slate-600">{r.transferContent || '—'}</span> },
    { key: 'amount', header: 'Số tiền', className: 'text-right', render: (r) => <span className="font-semibold text-navy-900">{formatCurrency(r.amount)}</span> },
    { key: 'receivedAt', header: 'Thời gian nhận', hideBelow: 'md', render: (r) => formatDateTime(r.receivedAt) },
    {
      key: 'status',
      header: 'Trạng thái',
      render: (r) => {
        const meta = BANK_RECEIPT_STATUS[r.status] || { label: r.status, badge: 'bg-slate-100 text-slate-600 ring-slate-400/20' };
        return <Badge className={meta.badge}>{meta.label}</Badge>;
      },
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (r) =>
        r.status === 'unmatched' ? (
          <button type="button" className="btn-primary !py-1 text-xs" onClick={() => openReconcile(r)}>
            <CheckCircle2 size={14} /> Đối soát
          </button>
        ) : (
          <span className="text-xs text-slate-400">{r.reconcileNote || '—'}</span>
        ),
    },
  ];

  return (
    <div className="card overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 p-4">
        <div className="flex items-center gap-3">
          <select
            className="input !w-56"
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
            aria-label="Lọc trạng thái giao dịch ngân hàng"
          >
            <option value="unmatched">Chưa khớp (Cần đối soát)</option>
            <option value="all">Tất cả trạng thái</option>
            <option value="matched">Đã khớp tự động</option>
            <option value="late_credited_wallet">Chuyển trễ (Đã nạp ví)</option>
            <option value="reconciled">Đã đối soát thủ công</option>
            <option value="rejected">Từ chối</option>
          </select>
        </div>
        <button type="button" className="btn-secondary" onClick={refresh}>
          <RefreshCw size={15} /> Làm mới
        </button>
      </div>

      <DataState
        loading={loading}
        error={error}
        onRetry={reload}
        isEmpty={receipts.length === 0}
        emptyProps={{
          icon: Landmark,
          title: 'Không có giao dịch ngân hàng nào',
          description: statusFilter === 'unmatched' ? 'Tất cả giao dịch SePay đã được xử lý.' : 'Chưa ghi nhận giao dịch chuyển khoản nào.',
        }}
      >
        <DataTable columns={columns} data={receipts} />
      </DataState>

      <Modal
        open={Boolean(target)}
        onClose={saving ? undefined : () => setTarget(null)}
        title={`Đối soát giao dịch ${target?.providerTxId || ''}`}
        subtitle={target ? `Số tiền: ${formatCurrency(target.amount)} · Nội dung: ${target.transferContent || '—'}` : ''}
        footer={
          <>
            <button type="button" className="btn-secondary" onClick={() => setTarget(null)} disabled={saving}>Hủy</button>
            <button type="submit" form="reconcile-form" className="btn-primary" disabled={saving}>
              {saving && <Loader2 size={15} className="animate-spin" />} Xác nhận đối soát
            </button>
          </>
        }
      >
        <form id="reconcile-form" onSubmit={submitReconcile} className="space-y-4">
          <Select
            label="Hành động đối soát"
            value={action}
            onChange={(e) => setAction(e.target.value)}
            options={[
              { value: 'credit_customer_wallet', label: 'Cộng tiền vào ví khách hàng' },
              { value: 'mark_resolved', label: 'Đánh dấu đã xử lý (không cộng ví)' },
            ]}
          />
          {action === 'credit_customer_wallet' && (
            <Select
              label="Chọn khách hàng thụ hưởng"
              value={customerId}
              onChange={(e) => setCustomerId(e.target.value)}
              placeholder="-- Chọn khách hàng --"
              options={customers.map((c) => ({ value: c.id, label: `${c.fullName} (${c.phone})` }))}
              required
            />
          )}
          <Textarea
            label="Ghi chú đối soát"
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Ví dụ: Khách chuyển sai nội dung, đã xác minh sao kê và cộng ví..."
          />
        </form>
      </Modal>
    </div>
  );
}
