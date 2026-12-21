import { CalendarDays, Moon, Tag, Users } from 'lucide-react';
import Photo from './Photo.jsx';
import { countNights } from '../utils/bookingSearch.js';
import { calcPricing } from '../utils/pricing.js';
import { formatCurrency, formatDate, parseMoney } from '../../shared/utils/formatters.js';

function Line({ label, value, strong, accent, subValue }) {
  return (
    <div
      className={`flex items-baseline justify-between gap-4 ${
        strong ? 'text-brand' : accent ? 'text-sm text-emerald-700' : 'text-sm text-slate-600'
      }`}
    >
      <dt className={strong ? 'font-bold' : accent ? 'font-medium' : ''}>{label}</dt>
      <dd className="text-right">
        {subValue && <span className="block text-xs font-medium text-muted line-through">{subValue}</span>}
        <span className={strong ? 'text-2xl font-extrabold' : accent ? 'font-semibold text-emerald-700' : 'font-medium text-ink'}>
          {value}
        </span>
      </dd>
    </div>
  );
}

// Thẻ tóm tắt đặt phòng + chi tiết giá (ưu tiên quote thật từ POST /api/v1/availability/quote và mã giảm giá nếu có).
export default function PriceSummary({ room, search, quote = null, promotion = null }) {
  const nights = quote?.nights ?? countNights(search.checkIn, search.checkOut);
  const fallback = calcPricing({ price: room.price, nights, rooms: search.rooms, promoPercent: room.promoPercent });
  const item = quote?.items?.[0];

  const perNight = item ? parseMoney(item.nightlyRate) : fallback.perNight;
  const roomCount = item ? item.roomCount : fallback.rooms;
  const subtotal = quote ? parseMoney(quote.subtotalAmount) : fallback.roomCharge;
  const vatRatePercent = quote ? Math.round(parseMoney(quote.vatRate) * 100) : Math.round(fallback.vatRate * 100);
  const originalVatAmount = quote ? parseMoney(quote.vatAmount) : fallback.vat;
  const originalTotalAmount = quote ? parseMoney(quote.totalAmount) : fallback.total;

  const hasPromo = Boolean(promotion);
  const discountAmount = hasPromo ? parseMoney(promotion.discountAmount) : 0;
  const subtotalAfter = hasPromo ? parseMoney(promotion.subtotalAfter) : subtotal;
  const vatAmount = hasPromo ? parseMoney(promotion.vatAfter) : originalVatAmount;
  const totalAmount = hasPromo ? parseMoney(promotion.totalAfter) : originalTotalAmount;

  return (
    <aside aria-label="Tóm tắt đặt phòng" className="overflow-hidden rounded-3xl border border-slate-100 bg-white shadow-lift">
      <Photo src={room.images[0]} variant={room.id} alt={`${room.name}${room.images[0] ? '' : ' (ảnh minh họa)'}`} className="aspect-[16/8] w-full" />
      <div className="p-6">
        <h2 className="text-xl font-bold text-brand">{room.name}</h2>
        <p className="mt-0.5 text-sm text-muted">{room.bedType}{room.area ? `, ${room.area} m²` : ''}</p>

        <ul className="mt-4 space-y-2 text-sm text-slate-700">
          <li className="flex items-center gap-2.5"><CalendarDays size={16} className="text-accent" /> {formatDate(search.checkIn)} – {formatDate(search.checkOut)}</li>
          <li className="flex items-center gap-2.5"><Moon size={16} className="text-accent" /> {nights} đêm, {roomCount} phòng</li>
          <li className="flex items-center gap-2.5"><Users size={16} className="text-accent" /> {search.adults} người lớn{search.children ? `, ${search.children} trẻ em` : ''}</li>
        </ul>

        <dl className="mt-5 space-y-2.5 border-t border-slate-100 pt-5">
          <Line label={`${formatCurrency(perNight)} × ${nights} đêm × ${roomCount} phòng`} value={formatCurrency(subtotal)} />
          {hasPromo && (
            <>
              <Line
                accent
                label={
                  <span className="inline-flex items-center gap-1.5">
                    <Tag size={14} /> Giảm giá (<span className="font-mono">{promotion.code}</span>)
                  </span>
                }
                value={`-${formatCurrency(discountAmount)}`}
              />
              <Line label="Tạm tính sau giảm" value={formatCurrency(subtotalAfter)} />
            </>
          )}
          <Line label={`Thuế VAT (${vatRatePercent}%)`} value={formatCurrency(vatAmount)} />
          <div className="border-t border-slate-100 pt-3">
            <Line
              strong
              label="Tổng thanh toán"
              subValue={hasPromo && discountAmount > 0 ? formatCurrency(originalTotalAmount) : null}
              value={formatCurrency(totalAmount)}
            />
          </div>
        </dl>
      </div>
    </aside>
  );
}
