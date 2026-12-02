import { useCallback, useMemo, useState } from 'react';
import { Clock, CreditCard, Eye, Landmark, Receipt, RotateCcw, Wallet } from 'lucide-react';
import PageHeader from '../../components/common/PageHeader.jsx';
import Tabs from '../../components/common/Tabs.jsx';
import SearchInput from '../../components/common/SearchInput.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import StatCard from '../../components/dashboard/StatCard.jsx';
import { PaymentStatusBadge } from '../../components/common/StatusBadge.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import InvoiceDetailModal from './InvoiceDetailModal.jsx';
import BankReceiptsTab from './BankReceiptsTab.jsx';
import RefundsTab from './RefundsTab.jsx';
import useFetch from '../../../shared/hooks/useFetch.js';
import invoiceService from '../../../shared/services/invoiceService.js';
import customerService from '../../../shared/services/customerService.js';
import { PAYMENT_STATUS, PAYMENT_STATUS_LIST } from '../../../shared/utils/constants.js';
import { formatCurrency, formatDate } from '../../../shared/utils/formatters.js';

const PAGE_TABS = [
  { key: 'invoices', label: 'Hóa đơn', icon: Receipt },
  { key: 'reconcile', label: 'Đối soát SePay', icon: Landmark },
  { key: 'refunds', label: 'Hoàn tiền', icon: RotateCcw },
];

export default function Invoices() {
  const [activeTab, setActiveTab] = useState('invoices');
  const loadInvoices = useCallback(() => invoiceService.getAll({ limit: 100 }), []);
  const { data: rawInvoices, loading, error, reload, refresh } = useFetch(loadInvoices);
  const customersQuery = useFetch(useCallback(() => customerService.getAll().catch(() => []), []));

  const [search, setSearch] = useState('');
  const [status, setStatus] = useState('');
  const [detail, setDetail] = useState(null);

  const custMap = useMemo(() => new Map((customersQuery.data || []).map((c) => [c.id, c])), [customersQuery.data]);

  const items = useMemo(
    () =>
      (rawInvoices || []).map((inv) => {
        const cust = custMap.get(inv.customerId);
        return {
          ...inv,
          customerName: cust?.fullName || inv.customerName || 'Khách hàng',
          customerPhone: cust?.phone || '',
        };
      }),
    [rawInvoices, custMap],
  );

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return items.filter(
      (inv) =>
        (!q ||
          (inv.referenceCode || '').toLowerCase().includes(q) ||
          (inv.customerName || '').toLowerCase().includes(q) ||
          (inv.customerPhone || '').includes(q) ||
          (inv.bookingId || '').toLowerCase().includes(q)) &&
        (!status || inv.status === status),
    );
  }, [items, search, status]);

  const stats = useMemo(() => {
    const totalCollected = items.reduce((s, i) => s + (i.alreadyPaidAmount || 0), 0);
    const totalDue = items.reduce((s, i) => s + (i.remainingDueAmount || 0), 0);
    const paidCount = items.filter((i) => i.status === 'paid').length;
    const unpaidCount = items.filter((i) => i.status !== 'paid').length;
    return { totalCollected, totalDue, paidCount, unpaidCount };
  }, [items]);

  const hasFilter = Boolean(search || status);

  const columns = [
    {
      key: 'referenceCode',
      header: 'Mã HĐ',
      render: (i) => <span className="font-mono text-xs font-semibold text-navy-800">{i.referenceCode}</span>,
    },
    {
      key: 'customerName',
      header: 'Khách hàng',
      render: (i) => (
        <div>
          <p className="font-medium text-slate-800">{i.customerName}</p>
          {i.customerPhone && <p className="text-xs text-slate-400">{i.customerPhone}</p>}
        </div>
      ),
    },
    { key: 'issuedAt', header: 'Ngày xuất', hideBelow: 'lg', render: (i) => formatDate(i.issuedAt || i.createdAt) },
    { key: 'subtotalAmount', header: 'Tạm tính', hideBelow: 'xl', className: 'text-right', render: (i) => formatCurrency(i.subtotalAmount) },
    { key: 'vatAmount', header: 'VAT', hideBelow: 'xl', className: 'text-right', render: (i) => formatCurrency(i.vatAmount) },
    {
      key: 'totalAmount',
      header: 'Tổng cộng',
      className: 'text-right',
      render: (i) => <span className="font-semibold text-navy-900">{formatCurrency(i.totalAmount)}</span>,
    },
    {
      key: 'alreadyPaidAmount',
      header: 'Đã thu',
      hideBelow: 'md',
      className: 'text-right',
      render: (i) => <span className="text-emerald-700">{formatCurrency(i.alreadyPaidAmount)}</span>,
    },
    {
      key: 'remainingDueAmount',
      header: 'Còn thiếu',
      hideBelow: 'sm',
      className: 'text-right',
      render: (i) => (
        <span className={i.remainingDueAmount > 0 ? 'font-semibold text-amber-700' : 'text-slate-400'}>
          {formatCurrency(i.remainingDueAmount)}
        </span>
      ),
    },
    { key: 'status', header: 'Trạng thái', render: (i) => <PaymentStatusBadge status={i.status} /> },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (i) => (
        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
          <button type="button" className="btn-icon" title="Xem chi tiết / In" onClick={() => setDetail(i)}>
            <Eye size={16} />
          </button>
          {i.status !== 'paid' && (
            <button type="button" className="btn-icon text-amber-600" title="Thu tiền tại quầy" onClick={() => setDetail(i)}>
              <CreditCard size={16} />
            </button>
          )}
        </div>
      ),
    },
  ];

  return (
    <div>
      <PageHeader title="Hóa đơn, Đối soát & Hoàn tiền" description="Quản lý hóa đơn lưu trú, đối soát chuyển khoản SePay và hoàn tiền về ví khách hàng." />
      <Tabs tabs={PAGE_TABS} active={activeTab} onChange={setActiveTab} className="mb-5" />

      {activeTab === 'invoices' && (
        <>
          <div className="mb-5 grid grid-cols-1 gap-4 sm:grid-cols-3">
            <StatCard title="Tổng hóa đơn" value={items.length} subtitle={`${stats.paidCount} đã thanh toán đủ`} icon={Receipt} tone="navy" />
            <StatCard title="Đã thu" value={formatCurrency(stats.totalCollected)} subtitle="Gồm trả trước & tại quầy" icon={Wallet} tone="green" />
            <StatCard title="Còn phải thu" value={formatCurrency(stats.totalDue)} subtitle={`${stats.unpaidCount} hóa đơn chưa thu đủ`} icon={Clock} tone="amber" />
          </div>

          <div className="card overflow-hidden">
            <div className="grid grid-cols-1 gap-3 border-b border-slate-100 p-4 sm:grid-cols-3">
              <SearchInput value={search} onChange={setSearch} placeholder="Tìm mã HĐ, khách hàng, SĐT..." className="sm:col-span-2" />
              <select className="input" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Lọc theo trạng thái">
                <option value="">Tất cả trạng thái</option>
                {PAYMENT_STATUS_LIST.map((s) => (
                  <option key={s} value={s}>
                    {PAYMENT_STATUS[s]?.label || s}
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
                icon: Receipt,
                title: hasFilter ? 'Không tìm thấy hóa đơn' : 'Chưa có hóa đơn',
                description: hasFilter ? 'Thử thay đổi từ khóa hoặc bộ lọc.' : 'Hóa đơn bất biến được phát hành tự động khi khách check-out.',
                action: hasFilter ? (
                  <button
                    type="button"
                    className="btn-secondary"
                    onClick={() => {
                      setSearch('');
                      setStatus('');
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

          <InvoiceDetailModal invoice={detail} onClose={() => setDetail(null)} onPaid={() => refresh()} />
        </>
      )}

      {activeTab === 'reconcile' && <BankReceiptsTab />}
      {activeTab === 'refunds' && <RefundsTab />}
    </div>
  );
}
