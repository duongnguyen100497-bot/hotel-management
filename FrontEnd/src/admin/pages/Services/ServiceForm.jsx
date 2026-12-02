import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import Toggle from '../../components/common/Toggle.jsx';
import { Input, Select, Textarea } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import { SERVICE_CATEGORY_OPTIONS } from '../../../shared/utils/constants.js';
import { firstError, minLength, positiveNumber, required } from '../../../shared/utils/validators.js';

const EMPTY = {
  code: '',
  name: '',
  unitPrice: '',
  category: SERVICE_CATEGORY_OPTIONS[0].value,
  description: '',
  isActive: true,
};

const validate = (v) => ({
  code: firstError(
    required(v.code, 'Mã dịch vụ'),
    /^[A-Za-z0-9_-]{2,24}$/.test(String(v.code || '').trim()) ? '' : 'Mã DV gồm 2-24 ký tự chữ, số, - hoặc _',
  ),
  name: firstError(required(v.name, 'Tên dịch vụ'), minLength(v.name.trim(), 2, 'Tên dịch vụ')),
  unitPrice: firstError(required(v.unitPrice, 'Đơn giá (chưa VAT)'), positiveNumber(v.unitPrice, 'Đơn giá')),
  category: required(v.category, 'Danh mục'),
});

export default function ServiceForm({ open, service, onClose, onSubmit }) {
  const isEdit = Boolean(service);
  const [saving, setSaving] = useState(false);
  const { values, errors, setValues, handleChange, handleSubmit, reset } = useForm(EMPTY, validate);

  useEffect(() => {
    if (!open) return;
    if (service) {
      reset({
        code: service.code || '',
        name: service.name || '',
        unitPrice: String(service.price ?? service.unitPrice ?? ''),
        category: service.category || SERVICE_CATEGORY_OPTIONS[0].value,
        description: service.description || '',
        isActive: service.isActive ?? service.active ?? true,
      });
    } else {
      reset(EMPTY);
    }
  }, [open, service, reset]);

  const submit = async (v) => {
    setSaving(true);
    try {
      await onSubmit({
        code: v.code.trim().toUpperCase(),
        name: v.name.trim(),
        unitPrice: Number(v.unitPrice),
        currency: service?.currency || 'VND',
        category: v.category,
        description: v.description.trim(),
        isActive: Boolean(v.isActive),
        version: service?.version,
      });
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={saving ? undefined : onClose}
      title={isEdit ? `Chỉnh sửa dịch vụ ${service.code}` : 'Thêm dịch vụ mới'}
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving}>
            Hủy bỏ
          </button>
          <button type="submit" form="service-form" className="btn-primary" disabled={saving}>
            {saving && <Loader2 size={16} className="animate-spin" />}
            {isEdit ? 'Lưu thay đổi' : 'Thêm dịch vụ'}
          </button>
        </>
      }
    >
      <form id="service-form" onSubmit={handleSubmit(submit)} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Input
          label="Mã dịch vụ"
          name="code"
          value={values.code}
          onChange={handleChange}
          error={errors.code}
          placeholder="VD: SPA-90M"
          disabled={isEdit}
          readOnly={isEdit}
          required
        />
        <Select
          label="Danh mục"
          name="category"
          value={values.category}
          onChange={handleChange}
          options={SERVICE_CATEGORY_OPTIONS}
          error={errors.category}
          required
        />
        <Input
          label="Tên dịch vụ"
          name="name"
          value={values.name}
          onChange={handleChange}
          error={errors.name}
          placeholder="VD: Massage 90 phút"
          className="sm:col-span-2"
          required
        />
        <Input
          label="Đơn giá (VND, chưa gồm VAT)"
          name="unitPrice"
          type="number"
          min="0"
          step="1000"
          value={values.unitPrice}
          onChange={handleChange}
          error={errors.unitPrice}
          className="sm:col-span-2"
          required
        />
        <Textarea
          label="Mô tả"
          name="description"
          value={values.description}
          onChange={handleChange}
          className="sm:col-span-2"
          placeholder="Mô tả ngắn về dịch vụ..."
        />
        <div className="flex items-center justify-between rounded-lg border border-slate-200 px-3 py-2.5 sm:col-span-2">
          <div>
            <p className="text-sm font-medium text-slate-700">Trạng thái hoạt động</p>
            <p className="text-xs text-slate-400">Dịch vụ tạm ngưng sẽ không được thêm vào lưu trú mới.</p>
          </div>
          <Toggle
            checked={Boolean(values.isActive)}
            onChange={(isActive) => setValues((v) => ({ ...v, isActive }))}
            label="Trạng thái hoạt động"
          />
        </div>
      </form>
    </Modal>
  );
}
