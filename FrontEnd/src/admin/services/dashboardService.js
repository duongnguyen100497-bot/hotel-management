import api from '../../shared/services/api.js';
import { addDays, daysInMonth, makeDate, todayStr } from '../../shared/utils/dateUtils.js';
import { ROOM_STATUS, ROOM_STATUS_LIST } from '../../shared/utils/constants.js';
import roomService from '../../shared/services/roomService.js';
import bookingService from '../../shared/services/bookingService.js';
import customerService from '../../shared/services/customerService.js';
import activityService from './activityService.js';
import { parseMoney } from '../../shared/utils/formatters.js';

const settled = (res, fallback) => (res.status === 'fulfilled' ? res.value : fallback);

const dashboardService = {
  async getOverview() {
    const today = todayStr();
    const year = Number(today.slice(0, 4));
    const month = Number(today.slice(5, 7));
    const monthStart = makeDate(year, month, 1);
    const monthEnd = makeDate(year, month, daysInMonth(year, month));
    const yearStart = makeDate(year, 1, 1);
    const yearEnd = makeDate(year, 12, 31);
    const day14Start = addDays(today, -13);
    const day7Start = addDays(today, -6);

    const [
      roomsRes,
      roomTypesRes,
      bookingsRes,
      customersRes,
      rev14Res,
      revMonthRes,
      revYearRes,
      occ7Res,
      activitiesRes,
    ] = await Promise.allSettled([
      roomService.getAll(),
      roomService.listRoomTypes(),
      bookingService.getAll({ limit: 100 }),
      customerService.getAll(),
      api.get('/reports/revenue', { params: { from: day14Start, to: today, groupBy: 'day' } }),
      api.get('/reports/revenue', { params: { from: monthStart, to: monthEnd, groupBy: 'month' } }),
      api.get('/reports/revenue', { params: { from: yearStart, to: yearEnd, groupBy: 'month' } }),
      api.get('/reports/occupancy', { params: { from: day7Start, to: today, period: 'daily' } }),
      activityService.getRecent(8),
    ]);

    const rooms = settled(roomsRes, []);
    const roomTypes = settled(roomTypesRes, []);
    const rawBookings = settled(bookingsRes, []);
    const customers = settled(customersRes, []);
    const activities = settled(activitiesRes, []);

    const roomMap = new Map(rooms.map((r) => [r.id, r]));
    const rtMap = new Map(roomTypes.map((rt) => [rt.id, rt]));
    const custMap = new Map(customers.map((c) => [c.id, c]));

    const bookings = rawBookings.map((b) => {
      const room = roomMap.get(b.roomId);
      const rt = rtMap.get(b.roomTypeId);
      const cust = custMap.get(b.customerId);
      return {
        ...b,
        roomCode: room?.code || b.roomCode || '—',
        roomType: rt?.name || room?.type || b.roomType || '—',
        customerName: b.representativeGuest?.fullName || cust?.fullName || b.customerName || '—',
      };
    });

    const countStatus = (status) =>
      rooms.filter((r) => String(r.status || '').toLowerCase() === status).length;

    const totalRooms = rooms.length;
    const occupied = countStatus('occupied');
    const available = countStatus('available');
    const maintenance = countStatus('maintenance');
    const occupancyRate = totalRooms ? Math.round((occupied / totalRooms) * 100) : 0;

    const staying = bookings.filter((b) => b.status === 'checked_in' || b.status === 'Checked-in');

    // Doanh thu thật từ /reports/revenue (0 nếu user không có quyền report.read)
    const rev14Data = rev14Res.status === 'fulfilled' ? rev14Res.value.data : null;
    const revMonthData = revMonthRes.status === 'fulfilled' ? revMonthRes.value.data : null;
    const revYearData = revYearRes.status === 'fulfilled' ? revYearRes.value.data : null;
    const occ7Data = occ7Res.status === 'fulfilled' ? occ7Res.value.data : null;

    const rev14Map = new Map((rev14Data?.breakdown || []).map((b) => [b.periodKey, parseMoney(b.netRevenue)]));
    const revenueToday = rev14Map.get(today) || 0;
    const revenueMonth = revMonthData ? parseMoney(revMonthData.netRevenue) : 0;

    const revenueByDay = Array.from({ length: 14 }, (_, i) => {
      const date = addDays(today, i - 13);
      return { label: `${date.slice(8, 10)}/${date.slice(5, 7)}`, total: rev14Map.get(date) || 0 };
    });

    const revYearMap = new Map((revYearData?.breakdown || []).map((b) => [b.periodKey, parseMoney(b.netRevenue)]));
    const revenueByMonth = Array.from({ length: 12 }, (_, i) => {
      const key = `${year}-${String(i + 1).padStart(2, '0')}`;
      return { label: `T${i + 1}`, total: revYearMap.get(key) || 0 };
    });

    const occ7Map = new Map(
      (occ7Data?.buckets || []).map((b) => [b.periodKey, Math.round(parseMoney(b.averageOccupancyRate) * 100)]),
    );
    const occupancySeries = Array.from({ length: 7 }, (_, i) => {
      const date = addDays(today, i - 6);
      return {
        label: `${date.slice(8, 10)}/${date.slice(5, 7)}`,
        rate: occ7Map.has(date) ? occ7Map.get(date) : i === 6 ? occupancyRate : 0,
      };
    });

    const roomStatus = ROOM_STATUS_LIST.map((status) => ({
      status,
      name: ROOM_STATUS[status].label,
      value: countStatus(status),
      color: ROOM_STATUS[status].hex,
    }));

    const limit = addDays(today, 2);
    const upcomingCheckIn = bookings
      .filter((b) => ['confirmed', 'pending'].includes(b.status) && b.checkIn >= today && b.checkIn <= limit)
      .sort((a, b) => a.checkIn.localeCompare(b.checkIn))
      .slice(0, 6);
    const upcomingCheckOut = staying
      .filter((b) => b.checkOut <= limit)
      .sort((a, b) => a.checkOut.localeCompare(b.checkOut))
      .slice(0, 6);
    const recentBookings = [...bookings]
      .sort((a, b) => (b.createdAt || '').localeCompare(a.createdAt || ''))
      .slice(0, 6);

    return {
      stats: {
        totalRooms,
        occupied,
        available,
        maintenance,
        guestsStaying: staying.reduce((s, b) => s + (b.guests || 0), 0),
        revenueToday,
        revenueMonth,
        occupancyRate,
      },
      upcomingCheckIn,
      upcomingCheckOut,
      recentBookings,
      revenueByDay,
      revenueByMonth,
      occupancySeries,
      roomStatus,
      activities,
    };
  },
};

export default dashboardService;
