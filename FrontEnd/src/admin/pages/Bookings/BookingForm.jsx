import { useEffect, useMemo, useState } from 'react';
import { Loader2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import { Input, Select, Textarea } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import { addDays, diffDays, isValidDate, todayStr } from '../../../shared/utils/dateUtils.js';
import { formatCurrency, parseMoney } from '../../../shared/utils/formatters.js';
import { firstError, positiveNumber, required } from '../../../shared/utils/validators.js';

const emptyForm = () => ({
  customerId: '',
  roomTypeId: '',
  roomId: '',
  checkIn: todayStr(),
  checkOut: addDays(todayStr(), 1),
  adults: 2,
  children: 0,
  specialRequest: '',
  autoConfirm: true,
});

export default function BookingForm({ open, customers, roomTypes, rooms, onClose, onSubmit }) {
  const [saving, setSaving] = useState(false);

  const validate = (v) => {
    const rt = roomTypes.find((t) => t.id === v.roomTypeId);
    const totalGuests = Number(v.adults || 0) + Number(v.children || 0);
    return {
      customerId: required(v.customerId, 'Khách hàng'),
      roomTypeId: required(v.roomTypeId, 'Hạng phòng'),
      checkIn: firstError(
        required(v.checkIn, 'Ngày nhận phòng'),
        v.checkIn && !isValidDate(v.checkIn) ? 'Ngày nhận phòng không hợp lệ' : '',
        v.checkIn && v.checkIn < todayStr() ? 'Ngày nhận phòng không được ở quá khứ' : '',
      ),
      checkOut: firstError(
        required(v.checkOut, 'Ngày trả phòng'),
        v.checkOut && !isValidDate(v.checkOut) ? 'Ngày trả phòng không hợp lệ' : '',
        v.checkIn && v.checkOut && v.checkOut <= v.checkIn ? 'Ngày trả phòng phải sau ngày nhận phòng' : '',
      ),
      adults: firstError(
        required(v.adults, 'Số người lớn'),
        positiveNumber(v.adults, 'Số người lớn'),
        rt && totalGuests > rt.capacity ? `Hạng phòng ${rt.name} tối đa ${rt.capacity} khách` : '',
      ),
    };
  };

  const { values, errors, setValues, handleChange, handleSubmit, reset } = useForm(emptyForm(), validate);

  useEffect(() => {
    if (!open) return;
    reset(emptyForm());
  }, [open, reset]);

  const roomOptions = useMemo(
    () =>
      rooms.filter(
        (r) => r.roomTypeId === values.roomTypeId && r.status !== 'maintenance' && r.status !== 'Maintenance',
      ),
    [rooms, values.roomTypeId],
  );

  const selectedRoomType = roomTypes.find((rt) => rt.id === values.roomTypeId);
  const nights = values.checkIn && values.checkOut ? Math.max(0, diffDays(values.checkIn, values.checkOut)) : 0;
  const rate = selectedRoomType ? parseMoney(selectedRoomType.baseNightlyRate ?? selectedRoomType.price) : 0;
  const subtotal = nights * rate;

  const onTypeChange = (e) => setValues((v) => ({ ...v, roomTypeId: e.target.value, roomId: '' }));

  const submit = async (v) => {
    const customer = customers.find((c) => c.id === v.customerId);
    if (!customer) return;
    setSaving(true);
    try {
      await onSubmit({
        customerId: customer.id,
        roomTypeId: v.roomTypeId,
        roomId: v.roomId || undefined,
        checkIn: v.checkIn,
        checkOut: v.checkOut,
        adults: Number(v.adults || 1),
        children: Number(v.children || 0),
        specialRequest: v.specialRequest.trim(),
        autoConfirm: Boolean(v.autoConfirm),
        representativeGuest: {
          fullName: customer.fullName,
          phone: customer.phone,
          email: customer.email || '',
          nationalityCode: customer.nationalityCode || 'VN',
          specialRequest: v.specialRequest.trim(),
        },
      });
    } catch {
      /* toast handled by parent */
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={saving ? undefined : onClose}
      title="Tạo đặt phòng mới (Walk-in)"
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving}>
            Hủy bỏ
          </button>
          <button type="submit" form="booking-form" className="btn-primary" disabled={saving}>
            {saving && <Loader2 size={16} className="animate-spin" />}
            Tạo đặt phòng
          </button>
        </>
      }
    >
      <form id="booking-form" onSubmit={handleSubmit(submit)} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Select
          label="Khách hàng"
          name="customerId"
          value={values.customerId}
          onChange={handleChange}
          error={errors.customerId}
          placeholder="-- Chọn khách hàng --"
          options={customers.map((c) => ({ value: c.id, label: `${c.fullName} (${c.phone})` }))}
          className="sm:col-span-2"
          required
        />
        <Select
          label="Hạng phòng"
          name="roomTypeId"
          value={values.roomTypeId}
          onChange={onTypeChange}
          error={errors.roomTypeId}
          placeholder="-- Chọn hạng phòng --"
          options={roomTypes.map((rt) => ({
            value: rt.id,
            label: `${rt.code} – ${rt.name} (${formatCurrency(parseMoney(rt.baseNightlyRate ?? rt.price))}/đêm)`,
          }))}
          required
        />
        <Select
          label="Phòng cụ thể (tùy chọn)"
          name="roomId"
          value={values.roomId}
          onChange={handleChange}
          disabled={!values.roomTypeId}
          placeholder={values.roomTypeId ? '-- Tự động chọn phòng trống --' : 'Chọn hạng phòng trước'}
          options={roomOptions.map((r) => ({ value: r.id, label: `${r.code} – Tầng ${r.floor}` }))}
        />
        <Input label="Ngày nhận phòng" name="checkIn" type="date" value={values.checkIn} onChange={handleChange} error={errors.checkIn} required />
        <Input label="Ngày trả phòng" name="checkOut" type="date" min={values.checkIn} value={values.checkOut} onChange={handleChange} error={errors.checkOut} required />
        <Input label="Số người lớn" name="adults" type="number" min="1" value={values.adults} onChange={handleChange} error={errors.adults} required />
        <Input label="Số trẻ em" name="children" type="number" min="0" value={values.children} onChange={handleChange} />
        <Textarea
          label="Yêu cầu đặc biệt / Ghi chú"
          name="specialRequest"
          value={values.specialRequest}
          onChange={handleChange}
          className="sm:col-span-2"
          placeholder="Yêu cầu đặc biệt của khách..."
        />

        <label className="flex cursor-pointer items-center gap-2 text-sm font-medium text-slate-700 sm:col-span-2">
          <input
            type="checkbox"
            checked={values.autoConfirm}
            onChange={(e) => setValues((v) => ({ ...v, autoConfirm: e.target.checked }))}
            className="h-4 w-4 rounded border-slate-300 text-navy-700"
          />
          Tự động xác nhận đặt phòng ngay sau khi tạo (Walk-in)
        </label>

        <div className="rounded-xl bg-sky-50 p-4 sm:col-span-2">
          <div className="flex items-center justify-between text-sm text-slate-600">
            <span>
              {nights} đêm × {selectedRoomType ? formatCurrency(rate) : '—'} (chưa gồm VAT)
            </span>
            <span className="text-lg font-semibold text-navy-900">{formatCurrency(subtotal)}</span>
          </div>
          <p className="mt-1 text-xs text-slate-400">Thuế VAT và tổng tiền chính xác sẽ được hệ thống tính tự động khi lưu.</p>
        </div>
      </form>
    </Modal>
  );
}
