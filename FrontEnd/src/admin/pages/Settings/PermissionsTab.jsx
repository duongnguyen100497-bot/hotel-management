import { useCallback, useEffect, useMemo, useState } from 'react';
import { Loader2, Lock, Plus, Save, Shield, Trash2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import ConfirmDialog from '../../components/common/ConfirmDialog.jsx';
import { Input } from '../../components/common/FormField.jsx';
import { DataState } from '../../components/common/StateViews.jsx';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import rbacService from '../../services/rbacService.js';

function groupPermissions(perms) {
  const groups = new Map();
  perms.forEach((p) => {
    const prefix = (p.code || '').split('.')[0] || 'other';
    if (!groups.has(prefix)) groups.set(prefix, []);
    groups.get(prefix).push(p);
  });
  return [...groups.entries()];
}

const sameSet = (a, b) => a.length === b.length && a.every((x) => b.includes(x));

export default function PermissionsTab() {
  const toast = useToast();
  const [roles, setRoles] = useState([]);
  const [permissions, setPermissions] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const [selectedRoleId, setSelectedRoleId] = useState(null);
  const [draftCodes, setDraftCodes] = useState([]);
  const [saving, setSaving] = useState(false);

  const [createOpen, setCreateOpen] = useState(false);
  const [newRole, setNewRole] = useState({ code: '', name: '', description: '' });
  const [creating, setCreating] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState(null);
  const [deleting, setDeleting] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [roleList, permList] = await Promise.all([rbacService.listRoles(), rbacService.listPermissions()]);
      const activeRoles = roleList.filter((r) => !r.archivedAt);
      setRoles(activeRoles);
      setPermissions(permList);
      setSelectedRoleId((prev) => {
        if (prev && activeRoles.some((r) => r.id === prev)) return prev;
        return activeRoles.find((r) => !r.isRoot)?.id || activeRoles[0]?.id || null;
      });
    } catch (e) {
      setError(e.message || 'Không thể tải danh mục vai trò & quyền');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const selectedRole = useMemo(
    () => roles.find((r) => r.id === selectedRoleId) || null,
    [roles, selectedRoleId],
  );

  const savedCodes = useMemo(
    () => (selectedRole?.permissions || []).map((p) => p.code),
    [selectedRole],
  );

  useEffect(() => {
    setDraftCodes(savedCodes);
  }, [savedCodes]);

  const grouped = useMemo(() => groupPermissions(permissions), [permissions]);
  const dirty = selectedRole && !selectedRole.isRoot && !sameSet(draftCodes, savedCodes);

  const toggleCode = (code) => {
    if (!selectedRole || selectedRole.isRoot) return;
    setDraftCodes((prev) => (prev.includes(code) ? prev.filter((c) => c !== code) : [...prev, code]));
  };

  const handleSave = async () => {
    if (!selectedRole || selectedRole.isRoot) return;
    setSaving(true);
    try {
      const updated = await rbacService.setRolePermissions(
        selectedRole.id,
        draftCodes,
        'Updated permissions from admin settings',
      );
      setRoles((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
      toast.success(`Đã cập nhật ${draftCodes.length} quyền cho vai trò "${selectedRole.name}"`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setSaving(false);
    }
  };

  const handleCreateRole = async (e) => {
    e.preventDefault();
    if (!newRole.code.trim() || !newRole.name.trim()) {
      toast.error('Vui lòng nhập đầy đủ mã vai trò và tên vai trò');
      return;
    }
    setCreating(true);
    try {
      const created = await rbacService.createRole(newRole);
      setRoles((prev) => [...prev, { ...created, permissions: created.permissions || [] }]);
      setSelectedRoleId(created.id);
      setCreateOpen(false);
      setNewRole({ code: '', name: '', description: '' });
      toast.success(`Đã tạo vai trò "${created.name}"`);
    } catch (e2) {
      toast.error(e2.message);
    } finally {
      setCreating(false);
    }
  };

  const handleDeleteRole = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await rbacService.deleteRole(deleteTarget.id);
      setRoles((prev) => prev.filter((r) => r.id !== deleteTarget.id));
      if (selectedRoleId === deleteTarget.id) setSelectedRoleId(null);
      toast.success(`Đã xóa vai trò "${deleteTarget.name}"`);
    } catch (e) {
      toast.error(e.message);
    } finally {
      setDeleting(false);
      setDeleteTarget(null);
    }
  };

  return (
    <DataState
      loading={loading}
      error={error}
      onRetry={load}
      isEmpty={roles.length === 0}
      emptyProps={{
        icon: Shield,
        title: 'Chưa có vai trò nào',
        description: 'Không tìm thấy dữ liệu phân quyền từ hệ thống.',
      }}
    >
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        {/* Danh sách vai trò */}
        <div className="card overflow-hidden lg:col-span-4">
          <div className="flex items-center justify-between border-b border-slate-100 px-4 py-3.5">
            <h2 className="text-sm font-semibold text-navy-900">Vai trò ({roles.length})</h2>
            <button type="button" className="btn-secondary !px-2.5 !py-1.5 text-xs" onClick={() => setCreateOpen(true)}>
              <Plus size={14} /> Thêm vai trò
            </button>
          </div>
          <div className="divide-y divide-slate-100">
            {roles.map((r) => {
              const active = r.id === selectedRole?.id;
              return (
                <div
                  key={r.id}
                  onClick={() => setSelectedRoleId(r.id)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => e.key === 'Enter' && setSelectedRoleId(r.id)}
                  className={`flex cursor-pointer items-start justify-between gap-2 px-4 py-3 transition-colors ${
                    active ? 'bg-sky-50/80' : 'hover:bg-slate-50'
                  }`}
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      {r.isRoot && <Lock size={13} className="shrink-0 text-amber-600" />}
                      <p className={`truncate text-sm font-semibold ${active ? 'text-navy-900' : 'text-slate-800'}`}>
                        {r.name}
                      </p>
                    </div>
                    <p className="font-mono text-xs text-slate-400">{r.code}</p>
                    <p className="mt-0.5 text-xs text-slate-500">
                      {r.isRoot ? 'Toàn quyền (Root Bypass)' : `${(r.permissions || []).length} quyền`}
                    </p>
                  </div>
                  {!r.isSystem && !r.isRoot && (
                    <button
                      type="button"
                      className="btn-icon shrink-0 hover:!bg-red-50 hover:!text-red-600"
                      title="Xóa vai trò tùy chỉnh"
                      onClick={(e) => {
                        e.stopPropagation();
                        setDeleteTarget(r);
                      }}
                    >
                      <Trash2 size={14} />
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </div>

        {/* Chi tiết quyền của vai trò đang chọn */}
        <div className="card overflow-hidden lg:col-span-8">
          {selectedRole && (
            <>
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-5 py-4">
                <div>
                  <h2 className="text-base font-semibold text-navy-900">
                    {selectedRole.name}{' '}
                    <span className="font-mono text-xs font-normal text-slate-400">({selectedRole.code})</span>
                  </h2>
                  <p className="text-xs text-slate-500">
                    {selectedRole.isRoot
                      ? 'Vai trò Quản trị hệ thống (Root) luôn có toàn quyền bất biến và không thể chỉnh sửa.'
                      : selectedRole.description || 'Chọn các quyền cho vai trò này. Thay đổi có hiệu lực ngay lập tức.'}
                  </p>
                </div>
                {!selectedRole.isRoot && (
                  <button type="button" className="btn-primary" disabled={!dirty || saving} onClick={handleSave}>
                    {saving ? <Loader2 size={16} className="animate-spin" /> : <Save size={16} />}
                    Lưu phân quyền
                  </button>
                )}
              </div>

              <div className="max-h-[540px] space-y-5 overflow-y-auto p-5">
                {grouped.map(([group, perms]) => (
                  <div key={group}>
                    <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">{group}</h3>
                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                      {perms.map((p) => {
                        const checked = selectedRole.isRoot || draftCodes.includes(p.code);
                        return (
                          <label
                            key={p.id}
                            className={`flex items-start gap-2.5 rounded-lg border px-3 py-2 text-sm transition-colors ${
                              selectedRole.isRoot
                                ? 'cursor-not-allowed border-slate-100 bg-slate-50/70 opacity-80'
                                : checked
                                  ? 'cursor-pointer border-navy-300 bg-sky-50/60'
                                  : 'cursor-pointer border-slate-200 hover:bg-slate-50'
                            }`}
                          >
                            <input
                              type="checkbox"
                              checked={checked}
                              disabled={selectedRole.isRoot}
                              onChange={() => toggleCode(p.code)}
                              className="mt-0.5 h-4 w-4 accent-navy-700"
                            />
                            <div className="min-w-0">
                              <span className="block font-medium text-slate-800">{p.name}</span>
                              <span className="block font-mono text-xs text-slate-400">{p.code}</span>
                            </div>
                          </label>
                        );
                      })}
                    </div>
                  </div>
                ))}
              </div>
            </>
          )}
        </div>
      </div>

      <Modal
        open={createOpen}
        onClose={creating ? undefined : () => setCreateOpen(false)}
        title="Tạo vai trò tùy chỉnh"
        size="sm"
        footer={
          <>
            <button type="button" className="btn-secondary" onClick={() => setCreateOpen(false)} disabled={creating}>
              Hủy bỏ
            </button>
            <button type="submit" form="create-role-form" className="btn-primary" disabled={creating}>
              {creating && <Loader2 size={16} className="animate-spin" />} Tạo vai trò
            </button>
          </>
        }
      >
        <form id="create-role-form" onSubmit={handleCreateRole} className="space-y-4">
          <Input
            label="Mã vai trò (code)"
            placeholder="VD: housekeeping-lead"
            value={newRole.code}
            onChange={(e) => setNewRole((prev) => ({ ...prev, code: e.target.value }))}
            required
          />
          <Input
            label="Tên vai trò"
            placeholder="VD: Trưởng bộ phận buồng phòng"
            value={newRole.name}
            onChange={(e) => setNewRole((prev) => ({ ...prev, name: e.target.value }))}
            required
          />
          <Input
            label="Mô tả"
            placeholder="Mô tả phạm vi trách nhiệm..."
            value={newRole.description}
            onChange={(e) => setNewRole((prev) => ({ ...prev, description: e.target.value }))}
          />
        </form>
      </Modal>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        danger
        loading={deleting}
        title="Xóa vai trò tùy chỉnh"
        message={
          <>
            Xóa vai trò <b>{deleteTarget?.name}</b> ({deleteTarget?.code})? Chỉ có thể xóa vai trò chưa có người dùng nào được gán.
          </>
        }
        confirmText="Xóa vai trò"
        onConfirm={handleDeleteRole}
        onCancel={() => setDeleteTarget(null)}
      />
    </DataState>
  );
}
