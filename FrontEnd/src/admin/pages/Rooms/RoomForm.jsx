import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import { Input, Select, Textarea } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import { firstError, positiveNumber, required } from '../../../shared/utils/validators.js';
import { formatCurrency } from '../../../shared/utils/formatters.js';

const EMPTY = {
  code: '',
  name: '',
  roomTypeId: '',
  floor: 1,
  capacity: 2,
  description: '',
};

const validate = (v) => ({
  code: firstError(
    required(v.code, 'Mã phòng'),
    /^[A-Za-z0-9-]{2,16}$/.test(String(v.code || '').trim()) ? '' : 'Mã phòng gồm 2-16 ký tự chữ hoặc số',
  ),
  name: required(v.name, 'Tên phòng'),
  roomTypeId: required(v.roomTypeId, 'Hạng phòng'),
  floor: firstError(required(v.floor, 'Tầng'), positiveNumber(v.floor, 'Tầng')),
  capacity: firstError(required(v.capacity, 'Sức chứa'), positiveNumber(v.capacity, 'Sức chứa')),
});

export default function RoomForm({ open, room, roomTypes = [], onClose, onSubmit }) {
  const isEdit = Boolean(room);
  const [saving, setSaving] = useState(false);
  const { values, errors, handleChange, handleSubmit, reset } = useForm(EMPTY, validate);

  useEffect(() => {
    if (!open) return;
    if (room) {
      reset({
        code: room.code || '',
        name: room.name || '',
        roomTypeId: room.roomTypeId || roomTypes[0]?.id || '',
        floor: room.floor ?? 1,
        capacity: room.capacity ?? 2,
        description: room.description || '',
      });
    } else {
      const first = roomTypes[0];
      reset({
        ...EMPTY,
        roomTypeId: first?.id || '',
        capacity: first?.capacity ?? 2,
      });
    }
  }, [open, room, roomTypes, reset]);

  const submit = async (v) => {
    setSaving(true);
    try {
      await onSubmit({
        code: v.code.trim().toUpperCase(),
        name: v.name.trim(),
        roomTypeId: v.roomTypeId,
        floor: Number(v.floor),
        capacity: Number(v.capacity),
        description: v.description.trim(),
        version: room?.version,
      });
    } finally {
      setSaving(false);
    }
  };

  const roomTypeOptions = roomTypes.map((rt) => ({
    value: rt.id,
    label: `${rt.name} (${rt.code}) — ${formatCurrency(rt.baseNightlyRate)}/đêm`,
  }));

  return (
    <Modal
      open={open}
      onClose={saving ? undefined : onClose}
      title={isEdit ? `Chỉnh sửa ${room.name}` : 'Thêm phòng vật lý mới'}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving}>
            Hủy bỏ
          </button>
          <button type="submit" form="room-form" className="btn-primary" disabled={saving}>
            {saving && <Loader2 size={16} className="animate-spin" />}
            {isEdit ? 'Lưu thay đổi' : 'Thêm phòng'}
          </button>
        </>
      }
    >
      <form id="room-form" onSubmit={handleSubmit(submit)} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Input
          label="Mã phòng"
          name="code"
          value={values.code}
          onChange={handleChange}
          error={errors.code}
          placeholder="VD: 305"
          required
        />
        <Input
          label="Tên phòng"
          name="name"
          value={values.name}
          onChange={handleChange}
          error={errors.name}
          placeholder="VD: Phòng 305"
          required
        />
        <Select
          label="Hạng phòng (quyết định giá niêm yết)"
          name="roomTypeId"
          value={values.roomTypeId}
          onChange={handleChange}
          options={roomTypeOptions}
          error={errors.roomTypeId}
          className="sm:col-span-2"
          required
        />
        <Input label="Tầng" name="floor" type="number" min="1" value={values.floor} onChange={handleChange} error={errors.floor} required />
        <Input label="Sức chứa (người)" name="capacity" type="number" min="1" value={values.capacity} onChange={handleChange} error={errors.capacity} required />
        <Textarea
          label="Mô tả"
          name="description"
          value={values.description}
          onChange={handleChange}
          className="sm:col-span-2"
          placeholder="Ghi chú riêng cho phòng vật lý..."
        />
      </form>
    </Modal>
  );
}
