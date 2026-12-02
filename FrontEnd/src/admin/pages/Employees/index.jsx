import { useEffect, useMemo, useState } from 'react';
import { Mail, Pencil, Plus, UserCog, UserX } from 'lucide-react';
import PageHeader from '../../components/common/PageHeader.jsx';
import SearchInput from '../../components/common/SearchInput.jsx';
import DataTable from '../../components/common/DataTable.jsx';
import ConfirmDialog from '../../components/common/ConfirmDialog.jsx';
import Avatar from '../../components/common/Avatar.jsx';
import { EmployeeStatusBadge } from '../../components/common/StatusBadge.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import EmployeeForm from './EmployeeForm.jsx';
import useCrud from '../../hooks/useCrud.js';
import { useAuth } from '../../contexts/AuthContext.jsx';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import employeeService from '../../services/employeeService.js';
import rbacService from '../../services/rbacService.js';
import { EMPLOYEE_STATUS, EMPLOYEE_STATUS_LIST } from '../../../shared/utils/constants.js';
import { matchesSearch } from '../../utils/text.js';

export default function Employees() {
  const toast = useToast();
  const { user } = useAuth();
  const { items, loading, error, reload, create, update, replaceItem } = useCrud(employeeService);

  const [roles, setRoles] = useState([]);
  const [search, setSearch] = useState('');
  const [position, setPosition] = useState('');
  const [status, setStatus] = useState('');
  const [formState, setFormState] = useState({ open: false, employee: null });
  const [deactivateTarget, setDeactivateTarget] = useState(null);
  const [deactivating, setDeactivating] = useState(false);
  const [resendingId, setResendingId] = useState(null);

  useEffect(() => {
    rbacService
      .listRoles()
      .then((list) => setRoles(list.filter((r) => !r.archivedAt)))
      .catch(() => {});
  }, []);

  const roleNameMap = useMemo(
    () => Object.fromEntries(roles.map((r) => [r.code, r.name])),
    [roles],
  );

  const positionOptions = useMemo(
    () => [...new Set(items.map((e) => e.positionTitle).filter(Boolean))],
    [items],
  );

  const filtered = useMemo(
    () =>
      items.filter(
        (e) =>
          matchesSearch(e, ['employeeCode', 'fullName', 'phone', 'email', 'positionTitle'], search) &&
          (!position || e.positionTitle === position) &&
          (!status || e.effectiveStatus === status),
      ),
    [items, search, position, status],
  );

  const hasFilter = Boolean(search || position || status);
  const activeCount = items.filter((e) => e.effectiveStatus === 'active').length;
  const pendingCount = items.filter((e) => e.effectiveStatus === 'pending_activation').length;
  const closeForm = () => setFormState({ open: false, employee: null });

  const handleSubmit = async (payload) => {
    try {
      if (formState.employee) {
        await update(formState.employee.id, payload);
        toast.success(`Đã cập nhật nhân viên ${payload.fullName}`);
      } else {
        const created = await create(payload);
        toast.success(`Đã tạo nhân viên ${created.employeeCode} và gửi email kích hoạt`);
      }
      closeForm();
    } catch (e) {
      toast.error(e.message);
    }
  };

  const handleResendActivation = async (employee) => {
    setResendingId(employee.id);
    try {
      await employeeService.resendActivation(employee.id);
      toast.success(`Đã gửi lại email kích hoạt tới ${employee.email}`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setResendingId(null);
    }
  };

  const askDeactivate = (employee) => {
    if (employee.userId === user?.id || employee.email === user?.email) {
      toast.error('Bạn không thể vô hiệu hóa tài khoản đang đăng nhập');
      return;
    }
    setDeactivateTarget(employee);
  };

  const confirmDeactivate = async () => {
    setDeactivating(true);
    try {
      const updated = await employeeService.deactivate(deactivateTarget.id, 'Vô hiệu hóa từ trang quản trị');
      replaceItem(updated);
      toast.success(`Đã vô hiệu hóa nhân viên ${deactivateTarget.fullName}`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setDeactivating(false);
      setDeactivateTarget(null);
    }
  };

  const columns = [
    {
      key: 'employeeCode',
      header: 'Mã NV',
      render: (e) => <span className="font-semibold text-navy-800">{e.employeeCode}</span>,
    },
    {
      key: 'fullName',
      header: 'Họ và tên',
      render: (e) => (
        <div className="flex items-center gap-2.5">
          <Avatar name={e.fullName} size={32} />
          <div>
            <p className="font-medium text-slate-800">{e.fullName}</p>
            <p className="text-xs text-slate-400">{e.email}</p>
          </div>
        </div>
      ),
    },
    { key: 'phone', header: 'Số điện thoại', hideBelow: 'sm' },
    { key: 'positionTitle', header: 'Chức danh', hideBelow: 'md' },
    {
      key: 'roles',
      header: 'Vai trò',
      hideBelow: 'lg',
      render: (e) => (
        <div className="flex flex-wrap gap-1">
          {(e.roles || []).map((code) => (
            <span key={code} className="rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600">
              {roleNameMap[code] || code}
            </span>
          ))}
        </div>
      ),
    },
    {
      key: 'effectiveStatus',
      header: 'Trạng thái',
      render: (e) => <EmployeeStatusBadge status={e.effectiveStatus} />,
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (e) => (
        <div className="flex justify-end gap-1">
          {e.effectiveStatus === 'pending_activation' && (
            <button
              type="button"
              className="btn-icon text-amber-600 hover:!bg-amber-50"
              title="Gửi lại email kích hoạt"
              disabled={resendingId === e.id}
              onClick={() => handleResendActivation(e)}
            >
              <Mail size={16} />
            </button>
          )}
          <button
            type="button"
            className="btn-icon"
            title="Chỉnh sửa"
            onClick={() => setFormState({ open: true, employee: e })}
          >
            <Pencil size={16} />
          </button>
          {e.effectiveStatus !== 'deactivated' && (
            <button
              type="button"
              className="btn-icon hover:!bg-red-50 hover:!text-red-600"
              title="Vô hiệu hóa nhân viên"
              onClick={() => askDeactivate(e)}
            >
              <UserX size={16} />
            </button>
          )}
        </div>
      ),
    },
  ];

  return (
    <div>
      <PageHeader
        title="Quản lý nhân viên"
        description={`${items.length} nhân viên · ${activeCount} đang làm việc${pendingCount ? ` · ${pendingCount} chờ kích hoạt` : ''}`}
      >
        <button type="button" className="btn-primary" onClick={() => setFormState({ open: true, employee: null })}>
          <Plus size={16} /> Thêm nhân viên
        </button>
      </PageHeader>

      <div className="card overflow-hidden">
        <div className="grid grid-cols-1 gap-3 border-b border-slate-100 p-4 sm:grid-cols-2 xl:grid-cols-4">
          <SearchInput
            value={search}
            onChange={setSearch}
            placeholder="Tìm tên, mã NV, SĐT, email, chức danh..."
            className="sm:col-span-2"
          />
          <select
            className="input"
            value={position}
            onChange={(e) => setPosition(e.target.value)}
            aria-label="Lọc theo chức danh"
          >
            <option value="">Tất cả chức danh</option>
            {positionOptions.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
          <select
            className="input"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            aria-label="Lọc theo trạng thái"
          >
            <option value="">Tất cả trạng thái</option>
            {EMPLOYEE_STATUS_LIST.map((s) => (
              <option key={s} value={s}>
                {EMPLOYEE_STATUS[s]?.label || s}
              </option>
            ))}
          </select>
        </div>

        <DataState
          loading={loading}
          error={error}
          onRetry={reload}
          isEmpty={filtered.length === 0}
          emptyProps={{
            icon: UserCog,
            title: hasFilter ? 'Không tìm thấy nhân viên' : 'Chưa có nhân viên',
            description: hasFilter ? 'Thử thay đổi từ khóa hoặc bộ lọc.' : 'Thêm nhân viên đầu tiên.',
            action: hasFilter ? (
              <button
                type="button"
                className="btn-secondary"
                onClick={() => {
                  setSearch('');
                  setPosition('');
                  setStatus('');
                }}
              >
                Xóa bộ lọc
              </button>
            ) : undefined,
          }}
        >
          <DataTable columns={columns} data={filtered} />
        </DataState>
      </div>

      <EmployeeForm
        open={formState.open}
        employee={formState.employee}
        availableRoles={roles}
        onClose={closeForm}
        onSubmit={handleSubmit}
      />
      <ConfirmDialog
        open={Boolean(deactivateTarget)}
        danger
        loading={deactivating}
        title="Vô hiệu hóa nhân viên"
        message={
          <>
            Vô hiệu hóa tài khoản nhân viên <b>{deactivateTarget?.fullName}</b> ({deactivateTarget?.employeeCode})? Nhân viên sẽ bị đăng xuất ngay lập tức khỏi hệ thống.
          </>
        }
        confirmText="Vô hiệu hóa"
        onConfirm={confirmDeactivate}
        onCancel={() => setDeactivateTarget(null)}
      />
    </div>
  );
}
