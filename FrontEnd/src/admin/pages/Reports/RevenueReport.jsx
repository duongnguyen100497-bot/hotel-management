import { useCallback } from 'react';
import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { ArrowDownLeft, Banknote, TrendingUp, Trophy } from 'lucide-react';
import ChartCard, { chartTooltipStyle } from '../../components/dashboard/ChartCard.jsx';
import StatCard from '../../components/dashboard/StatCard.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import { ErrorState, LoadingState } from '../../components/common/StateViews.jsx';
import useFetch from '../../../shared/hooks/useFetch.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import reportService from '../../services/reportService.js';
import { formatCompactVnd, formatCurrency } from '../../../shared/utils/formatters.js';
import { ExportButtons, periodLabel } from './ReportFilters.jsx';

export default function RevenueReport({ filter }) {
  const toast = useToast();
  const fetcher = useCallback(() => reportService.getRevenueReport(filter), [filter]);
  const { data, loading, error, reload } = useFetch(fetcher);

  if (loading) return <LoadingState label="Đang tải báo cáo doanh thu..." />;
  if (error) return <ErrorState message={error} onRetry={reload} />;

  const { series, summary, byChannel } = data;

  const exportCsv = async () => {
    try {
      const filename = await reportService.exportReportCsv({ reportType: 'revenue', filter });
      toast.success(`Đã xuất tệp ${filename}`);
    } catch (e) {
      toast.error(e.message || 'Không thể xuất báo cáo CSV');
    }
  };

  const columns = [
    { key: 'label', header: filter.mode === 'day' ? 'Ngày' : filter.mode === 'month' ? 'Tháng' : 'Năm', render: (r) => <span className="font-medium">{r.label}</span> },
    { key: 'gross', header: 'Tổng thu (Gross)', className: 'text-right', render: (r) => formatCurrency(r.gross) },
    { key: 'refunds', header: 'Hoàn tiền', className: 'text-right', render: (r) => <span className="text-red-600">{formatCurrency(r.refunds)}</span> },
    { key: 'total', header: 'Doanh thu ròng (Net)', className: 'text-right', render: (r) => <span className="font-semibold text-navy-900">{formatCurrency(r.total)}</span> },
  ];

  return (
    <div className="print-area space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">Báo cáo doanh thu · {periodLabel(filter)}</h2>
        <ExportButtons onExcel={exportCsv} />
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard title="Doanh thu ròng (Net)" value={formatCurrency(summary.total)} icon={TrendingUp} tone="navy" />
        <StatCard title="Tổng thu (Gross)" value={formatCurrency(summary.gross)} icon={Banknote} tone="green" />
        <StatCard title="Hoàn tiền (Refunds)" value={formatCurrency(summary.refunds)} icon={ArrowDownLeft} tone="red" />
        <StatCard
          title="Kỳ cao nhất"
          value={formatCurrency(summary.best.total)}
          subtitle={`${summary.best.label} · TB ${formatCompactVnd(summary.average)}/kỳ`}
          icon={Trophy}
          tone="amber"
        />
      </div>

      {/* Doanh thu theo kênh thanh toán */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        {[
          ['Ví khách hàng', byChannel.wallet],
          ['SePay', byChannel.sepay],
          ['Tiền mặt tại quầy', byChannel.cash],
          ['Chuyển khoản tại quầy', byChannel.bankTransfer],
        ].map(([label, val]) => (
          <div key={label} className="card p-4">
            <p className="text-xs text-slate-400">{label}</p>
            <p className="mt-1 text-base font-bold text-navy-900">{formatCurrency(val)}</p>
          </div>
        ))}
      </div>

      <ChartCard title="Biểu đồ doanh thu" subtitle="Tổng thu và doanh thu ròng theo kỳ">
        <div className="h-80">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={series} margin={{ top: 4, right: 4, left: -8, bottom: 0 }}>
              <CartesianGrid strokeDasharray="3 3" vertical={false} stroke="#e2e8f0" />
              <XAxis dataKey="label" tickLine={false} axisLine={false} tick={{ fontSize: 12, fill: '#94a3b8' }} />
              <YAxis tickLine={false} axisLine={false} tick={{ fontSize: 12, fill: '#94a3b8' }} tickFormatter={(v) => formatCompactVnd(v)} width={56} />
              <Tooltip cursor={{ fill: '#f0f8ff' }} contentStyle={chartTooltipStyle} formatter={(v, name) => [formatCurrency(v), name]} />
              <Legend iconType="circle" wrapperStyle={{ fontSize: 12 }} />
              <Bar dataKey="gross" name="Tổng thu (Gross)" fill="#7cc8fb" radius={[6, 6, 0, 0]} maxBarSize={32} />
              <Bar dataKey="total" name="Doanh thu ròng (Net)" fill="#2c4d90" radius={[6, 6, 0, 0]} maxBarSize={32} />
            </BarChart>
          </ResponsiveContainer>
        </div>
      </ChartCard>

      <div className="card overflow-hidden">
        <DataTable columns={columns} data={series} rowKey="periodKey" pageSize={12} />
      </div>
    </div>
  );
}
