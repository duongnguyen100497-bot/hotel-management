import { BOOKING_POLICY } from '../data/bookingPolicy.js';
import { parseMoney } from '../../shared/utils/formatters.js';

// Tính giá đặt phòng tạm tính (chưa gồm phí dịch vụ theo Hard Invariant #4: chỉ có tiền phòng + VAT).
// Khi có quote thật từ POST /api/v1/availability/quote, ưu tiên hiển thị số liệu từ Backend.
export function unitPrice(price, promoPercent = 0) {
  const base = parseMoney(price);
  const p = Number(promoPercent) || 0;
  return p > 0 ? Math.round(base * (1 - p / 100)) : base;
}

export function calcPricing({ price, nights, rooms = 1, promoPercent = 0, vatRate = BOOKING_POLICY.vatRate }) {
  const n = Math.max(0, Number(nights) || 0);
  const r = Math.max(1, Number(rooms) || 1);
  const perNight = unitPrice(price, promoPercent);
  const roomCharge = perNight * n * r;
  const rate = Number(vatRate) || 0;
  const vat = Math.round(roomCharge * rate);
  return {
    perNight,
    nights: n,
    rooms: r,
    roomCharge,
    vatRate: rate,
    vat,
    total: roomCharge + vat,
  };
}
