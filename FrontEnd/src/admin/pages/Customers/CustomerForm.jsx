import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import { Input, Select } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import { NATIONALITY_OPTIONS } from '../../../shared/utils/constants.js';
import { firstError, isEmail, isPhone, minLength, required } from '../../../shared/utils/validators.js';

const EMPTY = {
  fullName: '',
  phone: '',
  email: '',
  governmentId: '',
  nationalityCode: 'VN',
  address: '',
};

const validate = (v) => ({
  fullName: firstError(required(v.fullName, 'Họ và tên'), minLength(v.fullName.trim(), 2, 'Họ và tên')),
  phone: firstError(required(v.phone, 'Số điện thoại'), isPhone(v.phone)),
  email: isEmail(v.email),
  governmentId: v.governmentId?.trim() ? minLength(v.governmentId.trim(), 6, 'CCCD/Hộ chiếu') : '',
});

export default function CustomerForm({ open, customer, onClose, onSubmit }) {
  const isEdit = Boolean(customer);
  const [saving, setSaving] = useState(false);
  const { values, errors, handleChange, handleSubmit, reset } = useForm(EMPTY, validate);

  useEffect(() => {
    if (!open) return;
    if (customer) {
      reset({
        fullName: customer.fullName || '',
        phone: customer.phone || '',
        email: customer.email || '',
        governmentId: customer.governmentId || customer.idNumber || '',
        nationalityCode: customer.nationalityCode || 'VN',
        address: customer.address || '',
      });
    } else {
      reset(EMPTY);
    }
  }, [open, customer, reset]);

  const submit = async (v) => {
    setSaving(true);
    try {
      await onSubmit({
        fullName: v.fullName.trim(),
        phone: v.phone.replace(/[\s.-]/g, ''),
        email: v.email.trim(),
        governmentId: v.governmentId.trim(),
        nationalityCode: v.nationalityCode,
        address: v.address.trim(),
        version: customer?.version,
      });
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={saving ? undefined : onClose}
      title={isEdit ? `Chỉnh sửa khách hàng` : 'Thêm khách hàng mới (Walk-in)'}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving}>
            Hủy bỏ
          </button>
          <button type="submit" form="customer-form" className="btn-primary" disabled={saving}>
            {saving && <Loader2 size={16} className="animate-spin" />}
            {isEdit ? 'Lưu thay đổi' : 'Thêm khách hàng'}
          </button>
        </>
      }
    >
      <form id="customer-form" onSubmit={handleSubmit(submit)} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Input label="Họ và tên" name="fullName" value={values.fullName} onChange={handleChange} error={errors.fullName} className="sm:col-span-2" required />
        <Input label="Số điện thoại" name="phone" value={values.phone} onChange={handleChange} error={errors.phone} placeholder="0901234567" required />
        <Input label="Email" name="email" type="email" value={values.email} onChange={handleChange} error={errors.email} placeholder="ten@email.com" />
        <Input label="CCCD / Hộ chiếu" name="governmentId" value={values.governmentId} onChange={handleChange} error={errors.governmentId} placeholder="Tùy chọn" />
        <Select label="Quốc tịch" name="nationalityCode" value={values.nationalityCode} onChange={handleChange} options={NATIONALITY_OPTIONS} />
        <Input label="Địa chỉ" name="address" value={values.address} onChange={handleChange} className="sm:col-span-2" />
      </form>
    </Modal>
  );
}
