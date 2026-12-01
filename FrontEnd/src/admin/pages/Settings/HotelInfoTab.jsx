import { useEffect, useState } from 'react';
import { Hotel, Loader2, Save } from 'lucide-react';
import { Input } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import { useSettings } from '../../../shared/contexts/SettingsContext.jsx';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import { firstError, isEmail, isPhone, positiveNumber, nonNegativeNumber, required } from '../../../shared/utils/validators.js';

const validate = (v) => ({
  name: required(v.name, 'Tên khách sạn'),
  address: required(v.address, 'Địa chỉ'),
  phone: firstError(required(v.phone, 'Số điện thoại'), isPhone(v.phone)),
  email: firstError(required(v.email, 'Email'), isEmail(v.email)),
  timezone: required(v.timezone, 'Múi giờ'),
  currency: required(v.currency, 'Đơn vị tiền tệ'),
  checkInTime: required(v.checkInTime, 'Giờ nhận phòng'),
  checkOutTime: required(v.checkOutTime, 'Giờ trả phòng'),
  individualHoldTtlMinutes: firstError(
    required(v.individualHoldTtlMinutes, 'TTL giữ phòng lẻ'),
    positiveNumber(v.individualHoldTtlMinutes, 'TTL giữ phòng lẻ'),
  ),
  groupHoldTtlMinutes: firstError(
    required(v.groupHoldTtlMinutes, 'TTL giữ phòng nhóm'),
    positiveNumber(v.groupHoldTtlMinutes, 'TTL giữ phòng nhóm'),
  ),
  freeCancelHours: firstError(
    required(v.freeCancelHours, 'Giờ hủy miễn phí'),
    nonNegativeNumber(v.freeCancelHours, 'Giờ hủy miễn phí'),
  ),
  depositMultiplier: firstError(
    required(v.depositMultiplier, 'Hệ số nạp ví'),
    positiveNumber(v.depositMultiplier, 'Hệ số nạp ví'),
    Number.isInteger(Number(v.depositMultiplier)) && Number(v.depositMultiplier) <= 1000000
      ? ''
      : 'Hệ số nạp phải là số nguyên từ 1 đến 1.000.000',
  ),
});

function toFormValues(h) {
  return {
    name: h.name || '',
    address: h.address || '',
    phone: h.phone || '',
    email: h.email || '',
    timezone: h.timezone || 'Asia/Ho_Chi_Minh',
    currency: h.currency || 'VND',
    checkInTime: (h.checkInTime || '14:00').slice(0, 5),
    checkOutTime: (h.checkOutTime || '12:00').slice(0, 5),
    individualHoldTtlMinutes: String(h.individualHoldTtlMinutes ?? 15),
    groupHoldTtlMinutes: String(h.groupHoldTtlMinutes ?? 30),
    freeCancelHours: String(h.freeCancelHours ?? 24),
    depositMultiplier: String(h.depositMultiplier ?? 1),
  };
}

export default function HotelInfoTab() {
  const toast = useToast();
  const { hotel, reloadHotel, updateHotel } = useSettings();
  const [saving, setSaving] = useState(false);
  const { values, errors, handleChange, handleSubmit, reset } = useForm(toFormValues(hotel), validate);

  useEffect(() => {
    reloadHotel().then((fresh) => {
      if (fresh) reset(toFormValues(fresh));
    });
  }, [reloadHotel, reset]);

  const submit = async (v) => {
    setSaving(true);
    try {
      const updated = await updateHotel({
        name: v.name.trim(),
        address: v.address.trim(),
        phone: v.phone.trim(),
        email: v.email.trim(),
        timezone: v.timezone.trim(),
        currency: v.currency.trim().toUpperCase(),
        checkInTime: v.checkInTime,
        checkOutTime: v.checkOutTime,
        individualHoldTtlMinutes: Number(v.individualHoldTtlMinutes),
        groupHoldTtlMinutes: Number(v.groupHoldTtlMinutes),
        freeCancelHours: Number(v.freeCancelHours),
        depositMultiplier: Math.max(1, Math.round(Number(v.depositMultiplier || 1))),
        logoMediaId: hotel.logoMediaId || undefined,
        version: hotel.version,
      });
      if (updated) reset(toFormValues(updated));
      toast.success('Đã lưu cấu hình khách sạn');
    } catch (e) {
      toast.error(e.message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={handleSubmit(submit)} noValidate className="card p-5 sm:p-6">
      <div className="mb-6 flex items-center gap-4">
        {hotel.logoUrl ? (
          <img
            src={hotel.logoUrl}
            alt="Logo khách sạn"
            className="h-16 w-16 rounded-xl border border-slate-200 bg-white object-contain p-1"
          />
        ) : (
          <span className="flex h-16 w-16 items-center justify-center rounded-xl bg-gradient-to-br from-sky-300 to-sky-500 text-navy-950">
            <Hotel size={30} />
          </span>
        )}
        <div>
          <h2 className="text-base font-semibold">Cấu hình khách sạn & Chính sách đặt phòng</h2>
          <p className="text-sm text-slate-500">
            Đồng bộ trực tiếp với máy chủ (Phiên bản cấu hình: v{hotel.version ?? 1}).
          </p>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Input label="Tên khách sạn" name="name" value={values.name} onChange={handleChange} error={errors.name} className="sm:col-span-2" required />
        <Input label="Địa chỉ" name="address" value={values.address} onChange={handleChange} error={errors.address} className="sm:col-span-2" required />
        <Input label="Số điện thoại" name="phone" value={values.phone} onChange={handleChange} error={errors.phone} required />
        <Input label="Email liên hệ" name="email" type="email" value={values.email} onChange={handleChange} error={errors.email} required />
        <Input label="Múi giờ (IANA)" name="timezone" value={values.timezone} onChange={handleChange} error={errors.timezone} hint="VD: Asia/Ho_Chi_Minh" required />
        <Input label="Tiền tệ" name="currency" value={values.currency} onChange={handleChange} error={errors.currency} hint="VD: VND" required />
        <Input label="Giờ nhận phòng" name="checkInTime" type="time" value={values.checkInTime} onChange={handleChange} error={errors.checkInTime} required />
        <Input label="Giờ trả phòng" name="checkOutTime" type="time" value={values.checkOutTime} onChange={handleChange} error={errors.checkOutTime} required />
        <Input
          label="TTL giữ phòng lẻ (phút)"
          name="individualHoldTtlMinutes"
          type="number"
          min="1"
          value={values.individualHoldTtlMinutes}
          onChange={handleChange}
          error={errors.individualHoldTtlMinutes}
          hint="Mặc định 15 phút"
          required
        />
        <Input
          label="TTL giữ phòng nhóm (phút)"
          name="groupHoldTtlMinutes"
          type="number"
          min="1"
          value={values.groupHoldTtlMinutes}
          onChange={handleChange}
          error={errors.groupHoldTtlMinutes}
          hint="Mặc định 30 phút"
          required
        />
        <Input
          label="Thời hạn hủy miễn phí trước check-in (giờ)"
          name="freeCancelHours"
          type="number"
          min="0"
          value={values.freeCancelHours}
          onChange={handleChange}
          error={errors.freeCancelHours}
          hint="Hủy trước số giờ này được tự động hoàn 100% về ví"
          required
        />
        <Input
          label="Hệ số nạp ví SePay (x lần)"
          name="depositMultiplier"
          type="number"
          min="1"
          max="1000000"
          step="1"
          value={values.depositMultiplier}
          onChange={handleChange}
          error={errors.depositMultiplier}
          hint={`VD: hệ số x${Math.max(1, Number(values.depositMultiplier) || 1)} → chuyển 2.000 ₫ sẽ cộng ${(2000 * Math.max(1, Number(values.depositMultiplier) || 1)).toLocaleString('vi-VN')} ₫ vào ví`}
          required
        />
      </div>

      <div className="mt-6 flex justify-end">
        <button type="submit" className="btn-primary" disabled={saving}>
          {saving ? <Loader2 size={16} className="animate-spin" /> : <Save size={16} />}
          Lưu thay đổi
        </button>
      </div>
    </form>
  );
}
