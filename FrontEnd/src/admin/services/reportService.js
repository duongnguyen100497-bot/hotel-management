import api from '../../shared/services/api.js';
import { daysInMonth, makeDate } from '../../shared/utils/dateUtils.js';
import roomService from '../../shared/services/roomService.js';
import bookingService from '../../shared/services/bookingService.js';
import customerService from '../../shared/services/customerService.js';
import serviceCatalogService from './serviceCatalogService.js';
import { nationalityLabel } from '../../shared/utils/constants.js';
import { parseMoney } from '../../shared/utils/formatters.js';

export function filterToDateRange({ mode = 'month', year, month }) {
  const y = Number(year) || new Date().getFullYear();
  const m = Number(month) || new Date().getMonth() + 1;
  if (mode === 'day') {
    const lastDay = daysInMonth(y, m);
    return {
      from: makeDate(y, m, 1),
      to: makeDate(y, m, lastDay),
      groupBy: 'day',
      period: 'daily',
    };
  }
  if (mode === 'year') {
    return {
      from: makeDate(y - 4, 1, 1),
      to: makeDate(y, 12, 31),
      groupBy: 'year',
      period: 'yearly',
    };
  }
  return {
    from: makeDate(y, 1, 1),
    to: makeDate(y, 12, 31),
    groupBy: 'month',
    period: 'monthly',
  };
}

function formatBucketLabel(key, mode) {
  if (!key) return '—';
  if (mode === 'day' && key.length >= 10) return `${key.slice(8, 10)}/${key.slice(5, 7)}`;
  if (mode === 'month' && key.length >= 7) return `T${Number(key.slice(5, 7))}`;
  return key;
}

const reportService = {
  async getRevenueReport(filter) {
    const { from, to, groupBy } = filterToDateRange(filter);
    const { data } = await api.get('/reports/revenue', { params: { from, to, groupBy } });

    const breakdown = data?.breakdown || [];
    const series = breakdown.map((b) => ({
      periodKey: b.periodKey,
      label: formatBucketLabel(b.periodKey, filter.mode),
      gross: parseMoney(b.grossCollected),
      refunds: parseMoney(b.refunds),
      total: parseMoney(b.netRevenue),
      wallet: parseMoney(b.byChannel?.wallet),
      sepay: parseMoney(b.byChannel?.sepay),
      cash: parseMoney(b.byChannel?.cash),
      bankTransfer: parseMoney(b.byChannel?.bankTransfer),
    }));

    const total = parseMoney(data?.netRevenue);
    const gross = parseMoney(data?.grossCollected);
    const refunds = parseMoney(data?.refunds);
    const best = series.length
      ? series.reduce((a, b) => (b.total > a.total ? b : a), series[0])
      : { label: '—', total: 0 };

    return {
      series,
      byChannel: {
        wallet: parseMoney(data?.byChannel?.wallet),
        sepay: parseMoney(data?.byChannel?.sepay),
        cash: parseMoney(data?.byChannel?.cash),
        bankTransfer: parseMoney(data?.byChannel?.bankTransfer),
      },
      summary: {
        total,
        gross,
        refunds,
        bookingFaceValue: parseMoney(data?.bookingFaceValue),
        average: series.length ? Math.round(total / series.length) : 0,
        best,
      },
      raw: data,
    };
  },

  async getOccupancyReport(filter) {
    const { from, to, period } = filterToDateRange(filter);
    const [occRes, roomsRes] = await Promise.allSettled([
      api.get('/reports/occupancy', { params: { from, to, period } }),
      roomService.getAll(),
    ]);
    if (occRes.status === 'rejected') throw occRes.reason;

    const data = occRes.value.data;
    const totalRooms = roomsRes.status === 'fulfilled' ? roomsRes.value.length : 0;
    const buckets = data?.buckets || [];
    const series = buckets.map((b) => ({
      periodKey: b.periodKey,
      label: formatBucketLabel(b.periodKey, filter.mode),
      rate: Math.round(parseMoney(b.averageOccupancyRate) * 100),
      sold: Number(b.totalOccupiedRoomDays || 0),
      availableRoomDays: Number(b.totalAvailableRoomDays || 0),
    }));

    const rates = series.map((s) => s.rate);
    return {
      series,
      totalRooms,
      summary: {
        average: Math.round(parseMoney(data?.averageOccupancyRate) * 100),
        max: rates.length ? Math.max(...rates) : 0,
        min: rates.length ? Math.min(...rates) : 0,
        soldTotal: Number(data?.totalOccupiedRoomDays || 0),
      },
      raw: data,
    };
  },

  async getReturningCustomersReport(filter) {
    const period = filter.mode === 'year' ? 'yearly' : 'monthly';
    const params = { period, year: Number(filter.year) || new Date().getFullYear() };
    if (period === 'monthly') params.month = Number(filter.month) || new Date().getMonth() + 1;

    const { data } = await api.get('/reports/returning-customers', { params });
    return {
      ...data,
      returningRatePercent: Math.round(parseMoney(data?.returningRate) * 100),
    };
  },

  async getCustomerReport(filter) {
    const [cohortRes, custRes, bookingsRes] = await Promise.allSettled([
      reportService.getReturningCustomersReport(filter),
      customerService.getAll(),
      bookingService.getAll({ limit: 100 }),
    ]);

    const cohort = cohortRes.status === 'fulfilled' ? cohortRes.value : null;
    const customers = custRes.status === 'fulfilled' ? custRes.value : [];
    const bookings = (bookingsRes.status === 'fulfilled' ? bookingsRes.value : []).filter(
      (b) => !['cancelled', 'expired'].includes(String(b.status || '').toLowerCase()),
    );

    const nationalityMap = {};
    customers.forEach((c) => {
      const label = nationalityLabel(c.nationalityCode || c.nationality);
      nationalityMap[label] = (nationalityMap[label] || 0) + 1;
    });
    const nationalities = Object.entries(nationalityMap)
      .map(([name, value]) => ({ name, value }))
      .sort((a, b) => b.value - a.value);

    const spend = {};
    const stays = {};
    bookings.forEach((b) => {
      spend[b.customerId] = (spend[b.customerId] || 0) + parseMoney(b.totalAmount ?? b.total);
      stays[b.customerId] = (stays[b.customerId] || 0) + 1;
    });

    const topCustomers = customers
      .map((c) => ({
        ...c,
        nationality: nationalityLabel(c.nationalityCode || c.nationality),
        spent: spend[c.id] || 0,
        stays: stays[c.id] || 0,
      }))
      .sort((a, b) => b.spent - a.spent)
      .slice(0, 8);

    const foreignCount = customers.filter((c) => {
      const code = String(c.nationalityCode || c.nationality || '').toUpperCase();
      return code && code !== 'VN' && code !== 'VIỆT NAM';
    }).length;

    return {
      cohort,
      nationalities,
      topCustomers,
      summary: {
        totalCustomers: customers.length,
        activePaidCustomers: cohort?.totalActivePaidCustomers ?? 0,
        returning: cohort?.returningCustomerCount ?? Object.values(stays).filter((n) => n >= 2).length,
        returningRatePercent: cohort?.returningRatePercent ?? 0,
        foreign: foreignCount,
      },
    };
  },

  async getServiceReport() {
    const services = await serviceCatalogService.getAll();
    const rows = services.map((s) => ({
      id: s.id,
      code: s.code,
      name: s.name,
      type: s.type || s.category,
      price: parseMoney(s.unitPrice ?? s.price),
      active: Boolean(s.isActive ?? s.active),
    }));
    return {
      rows,
      summary: {
        totalServices: rows.length,
        activeServices: rows.filter((r) => r.active).length,
        highest: rows.length ? rows.reduce((a, b) => (b.price > a.price ? b : a), rows[0]) : null,
      },
    };
  },

  async exportReportCsv({ reportType, filter }) {
    const { from, to, groupBy, period } = filterToDateRange(filter);
    const payload =
      reportType === 'occupancy'
        ? { reportType: 'occupancy', from, to, period }
        : { reportType: 'revenue', from, to, groupBy };

    const response = await api.post('/reports/exports', payload, { responseType: 'blob' });
    const disposition = response.headers?.['content-disposition'] || '';
    const match = /filename="?([^"]+)"?/.exec(disposition);
    const filename = match?.[1] || `${reportType}-report-${from}-to-${to}.csv`;

    const blob = new Blob([response.data], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
    return filename;
  },
};

export default reportService;
