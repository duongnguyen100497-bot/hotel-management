import { useCallback } from 'react';
import { CheckCircle2, ConciergeBell, Trophy } from 'lucide-react';
import StatCard from '../../components/dashboard/StatCard.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import { ActiveBadge } from '../../components/common/StatusBadge.jsx';
import { ErrorState, LoadingState } from '../../components/common/StateViews.jsx';
import useFetch from '../../../shared/hooks/useFetch.js';
import reportService from '../../services/reportService.js';
import { downloadCsv } from '../../utils/exportCsv.js';
import { formatCurrency } from '../../../shared/utils/formatters.js';
import { ExportButtons, periodLabel, periodSlug } from './ReportFilters.jsx';

export default function ServiceReport({ filter }) {
  const fetcher = useCallback(() => reportService.getServiceReport(filter), [filter]);
  const { data, loading, error, reload } = useFetch(fetcher);

  if (loading) return <LoadingState label="Đang tải danh mục dịch vụ..." />;
  if (error) return <ErrorState message={error} onRetry={reload} />;

  const { rows, summary } = data;

  const exportExcel = () =>
    downloadCsv(
      `danh-muc-dich-vu-${periodSlug(filter)}.csv`,
      [
        { header: 'Mã DV', key: 'code' },
        { header: 'Dịch vụ', key: 'name' },
        { header: 'Nhóm', key: 'type' },
        { header: 'Đơn giá chưa VAT (VND)', key: 'price' },
      ],
      rows,
    );

  const columns = [
    { key: 'code', header: 'Mã', render: (r) => <span className="font-mono text-xs font-semibold text-navy-800">{r.code}</span> },
    { key: 'name', header: 'Dịch vụ', render: (r) => <span className="font-medium text-slate-800">{r.name}</span> },
    { key: 'type', header: 'Nhóm dịch vụ', hideBelow: 'sm' },
    { key: 'price', header: 'Đơn giá (chưa VAT)', className: 'text-right', render: (r) => <span className="font-semibold text-navy-900">{formatCurrency(r.price)}</span> },
    { key: 'active', header: 'Trạng thái', render: (r) => <ActiveBadge active={r.active} /> },
  ];

  return (
    <div className="print-area space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">Danh mục & Bảng giá dịch vụ · {periodLabel(filter)}</h2>
        <ExportButtons onExcel={exportExcel} />
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <StatCard title="Tổng số dịch vụ" value={summary.totalServices} icon={ConciergeBell} tone="navy" />
        <StatCard title="Đang hoạt động" value={summary.activeServices} icon={CheckCircle2} tone="green" />
        <StatCard title="Giá cao nhất" value={summary.highest?.name || '—'} subtitle={summary.highest ? formatCurrency(summary.highest.price) : ''} icon={Trophy} tone="amber" />
      </div>

      <div className="card overflow-hidden">
        {rows.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-12 text-slate-400">
            <ConciergeBell size={26} />
            <p className="text-sm">Chưa có dịch vụ nào.</p>
          </div>
        ) : (
          <DataTable columns={columns} data={rows} pageSize={10} />
        )}
      </div>
    </div>
  );
}
