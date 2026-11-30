import { useEffect, useState } from 'react';
import { Loader2, Mail } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import { Input, Select } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import { POSITIONS } from '../../../shared/utils/constants.js';
import { firstError, isEmail, isPhone, minLength, required } from '../../../shared/utils/validators.js';

const EMPTY = {
  employeeCode: '',
  fullName: '',
  phone: '',
  email: '',
  positionTitle: POSITIONS[1],
};

const validate = (v) => ({
  employeeCode: firstError(
    required(v.employeeCode, 'Mã nhân viên'),
    /^[A-Za-z0-9_-]{3,24}$/.test(String(v.employeeCode || '').trim())
      ? ''
      : 'Mã NV gồm 3-24 ký tự: chữ, số, dấu - hoặc _',
  ),
  fullName: firstError(required(v.fullName, 'Họ và tên'), minLength(v.fullName.trim(), 2, 'Họ và tên')),
  phone: firstError(required(v.phone, 'Số điện thoại'), isPhone(v.phone)),
  email: firstError(required(v.email, 'Email'), isEmail(v.email)),
  positionTitle: required(v.positionTitle, 'Chức vụ'),
});

export default function EmployeeForm({ open, employee, availableRoles = [], onClose, onSubmit }) {
  const isEdit = Boolean(employee);
  const [saving, setSaving] = useState(false);
  const [selectedRoles, setSelectedRoles] = useState([]);
  const [roleError, setRoleError] = useState('');
  const { values, errors, handleChange, handleSubmit, reset } = useForm(EMPTY, validate);

  useEffect(() => {
    if (!open) return;
    setRoleError('');
    if (employee) {
      reset({
        employeeCode: employee.employeeCode || '',
        fullName: employee.fullName || '',
        phone: employee.phone || '',
        email: employee.email || '',
        positionTitle: employee.positionTitle || POSITIONS[1],
      });
      setSelectedRoles(Array.isArray(employee.roles) ? [...employee.roles] : []);
    } else {
      reset(EMPTY);
      const defaultRole = availableRoles.find((r) => r.code === 'front-desk')?.code || availableRoles[0]?.code;
      setSelectedRoles(defaultRole ? [defaultRole] : []);
    }
  }, [open, employee, availableRoles, reset]);

  const toggleRole = (code) => {
    setRoleError('');
    setSelectedRoles((prev) => (prev.includes(code) ? prev.filter((c) => c !== code) : [...prev, code]));
  };

  const submit = async (v) => {
    if (selectedRoles.length === 0) {
      setRoleError('Vui lòng chọn ít nhất 1 vai trò');
      return;
    }
    setSaving(true);
    try {
      const prevRoles = Array.isArray(employee?.roles) ? [...employee.roles].sort().join(',') : '';
      const nextRoles = [...selectedRoles].sort().join(',');

      await onSubmit({
        employeeCode: v.employeeCode.trim().toUpperCase(),
        fullName: v.fullName.trim(),
        phone: v.phone.replace(/[\s.-]/g, ''),
        email: v.email.trim().toLowerCase(),
        positionTitle: v.positionTitle.trim(),
        roleCodes: selectedRoles,
        rolesChanged: prevRoles !== nextRoles,
        userId: employee?.userId,
        version: employee?.version,
      });
    } finally {
      setSaving(false);
    }
  };

  const positionOptions = POSITIONS.includes(values.positionTitle)
    ? POSITIONS
    : [values.positionTitle, ...POSITIONS].filter(Boolean);

  return (
    <Modal
      open={open}
      onClose={saving ? undefined : onClose}
      title={isEdit ? `Chỉnh sửa nhân viên ${employee.employeeCode}` : 'Thêm nhân viên mới'}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving}>
            Hủy bỏ
          </button>
          <button type="submit" form="employee-form" className="btn-primary" disabled={saving}>
            {saving && <Loader2 size={16} className="animate-spin" />}
            {isEdit ? 'Lưu thay đổi' : 'Tạo & gửi email kích hoạt'}
          </button>
        </>
      }
    >
      <form id="employee-form" onSubmit={handleSubmit(submit)} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Input
          label="Mã nhân viên"
          name="employeeCode"
          value={values.employeeCode}
          onChange={handleChange}
          error={errors.employeeCode}
          placeholder="VD: EMP-FD-02"
          disabled={isEdit}
          readOnly={isEdit}
          required
        />
        <Input
          label="Email đăng nhập"
          name="email"
          type="email"
          value={values.email}
          onChange={handleChange}
          error={errors.email}
          placeholder="nhanvien@hotel.local"
          disabled={isEdit}
          readOnly={isEdit}
          required
        />
        <Input
          label="Họ và tên"
          name="fullName"
          value={values.fullName}
          onChange={handleChange}
          error={errors.fullName}
          className="sm:col-span-2"
          required
        />
        <Input
          label="Số điện thoại"
          name="phone"
          value={values.phone}
          onChange={handleChange}
          error={errors.phone}
          placeholder="0912345678"
          required
        />
        <Select
          label="Chức danh"
          name="positionTitle"
          value={values.positionTitle}
          onChange={handleChange}
          options={positionOptions}
          error={errors.positionTitle}
          required
        />

        <div className="sm:col-span-2">
          <p className="mb-2 text-sm font-medium text-slate-700">
            Vai trò phân quyền (RBAC) <span className="text-red-500">*</span>
          </p>
          {availableRoles.length === 0 ? (
            <p className="text-xs text-slate-400">Không tải được danh sách vai trò.</p>
          ) : (
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {availableRoles.map((r) => {
                const checked = selectedRoles.includes(r.code);
                return (
                  <label
                    key={r.id || r.code}
                    className={`flex cursor-pointer items-start gap-2.5 rounded-lg border px-3 py-2 text-sm transition-colors ${
                      checked ? 'border-navy-400 bg-sky-50/70' : 'border-slate-200 hover:bg-slate-50'
                    }`}
                  >
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() => toggleRole(r.code)}
                      className="mt-0.5 h-4 w-4 accent-navy-700"
                    />
                    <div>
                      <span className="block font-medium text-slate-800">{r.name}</span>
                      <span className="block font-mono text-xs text-slate-400">{r.code}</span>
                    </div>
                  </label>
                );
              })}
            </div>
          )}
          {roleError && <p className="mt-1.5 text-xs text-red-600">{roleError}</p>}
        </div>

        {!isEdit && (
          <div className="flex items-start gap-2.5 rounded-xl border border-sky-100 bg-sky-50/70 px-3.5 py-3 text-xs text-navy-800 sm:col-span-2">
            <Mail size={16} className="mt-0.5 shrink-0 text-navy-600" />
            <span>
              Không cần nhập mật khẩu. Sau khi tạo, hệ thống sẽ gửi email chứa liên kết kích hoạt tài khoản (hiệu lực 24 giờ) để nhân viên tự đặt mật khẩu lần đầu.
            </span>
          </div>
        )}
      </form>
    </Modal>
  );
}
