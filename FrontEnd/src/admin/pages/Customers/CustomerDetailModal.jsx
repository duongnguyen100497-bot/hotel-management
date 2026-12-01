import { useCallback, useEffect, useState } from 'react';
import { Loader2, Pencil, PlusCircle, Trash2, Wallet } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import InfoRow from '../../components/common/InfoRow.jsx';
import Avatar from '../../components/common/Avatar.jsx';
import { BookingStatusBadge } from '../../components/common/StatusBadge.jsx';
import bookingService from '../../../shared/services/bookingService.js';
import walletService from '../../../shared/services/walletService.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import { formatCurrency, formatDate, parseMoney } from '../../../shared/utils/formatters.js';
import { nationalityLabel } from '../../../shared/utils/constants.js';

// Hồ sơ khách hàng + ví khách hàng (nạp tiền tại quầy) + lịch sử đặt phòng.
export default function CustomerDetailModal({ customer, onClose, onEdit, onDelete }) {
  const toast = useToast();
  const [history, setHistory] = useState(null);
  const [wallet, setWallet] = useState(null);
  const [walletLoading, setWalletLoading] = useState(false);
  const [depositAmount, setDepositAmount] = useState('');
  const [depositNote, setDepositNote] = useState('');
  const [depositing, setDepositing] = useState(false);

  const loadWallet = useCallback(async (customerId) => {
    setWalletLoading(true);
    try {
      const w = await walletService.getWallet(customerId);
      setWallet(w);
    } catch {
      setWallet(null);
    } finally {
      setWalletLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!customer) return undefined;
    let alive = true;
    setHistory(null);
    setDepositAmount('');
    setDepositNote('');
    bookingService.getByCustomer(customer.id).then((list) => {
      if (alive) setHistory(list);
    }).catch(() => {
      if (alive) setHistory([]);
    });
    loadWallet(customer.id);
    return () => {
      alive = false;
    };
  }, [customer, loadWallet]);

  if (!customer) return null;

  const handleDeposit = async (e) => {
    e.preventDefault();
    const amount = parseMoney(depositAmount);
    if (amount <= 0) {
      toast.error('Số tiền nạp phải lớn hơn 0');
      return;
    }
    setDepositing(true);
    try {
      const res = await walletService.manualDeposit({
        customerId: customer.id,
        amount,
        note: depositNote || 'Nạp tiền tại quầy',
      });
      setWallet(res.wallet);
      setDepositAmount('');
      setDepositNote('');
      toast.success(`Đã nạp ${formatCurrency(amount)} vào ví của ${customer.fullName}`);
    } catch (err) {
      toast.error(err.message || 'Không thể nạp tiền vào ví');
    } finally {
      setDepositing(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title="Hồ sơ khách hàng"
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={() => onDelete(customer)}>
            <Trash2 size={15} className="text-red-500" /> Lưu trữ
          </button>
          <button type="button" className="btn-primary" onClick={() => onEdit(customer)}>
            <Pencil size={15} /> Chỉnh sửa
          </button>
        </>
      }
    >
      <div className="mb-4 flex items-center gap-3">
        <Avatar name={customer.fullName} size={52} />
        <div>
          <p className="text-lg font-semibold text-navy-900">{customer.fullName}</p>
          <p className="font-mono text-xs text-slate-400">{customer.id}</p>
        </div>
      </div>
      <dl className="space-y-3">
        <InfoRow label="Số điện thoại">{customer.phone}</InfoRow>
        <InfoRow label="Email">{customer.email || '—'}</InfoRow>
        <InfoRow label="CCCD / Hộ chiếu">{customer.governmentId || customer.idNumber || '—'}</InfoRow>
        <InfoRow label="Quốc tịch">{nationalityLabel(customer.nationalityCode || customer.nationality)}</InfoRow>
        <InfoRow label="Địa chỉ">{customer.address || '—'}</InfoRow>
      </dl>

      {/* Ví khách hàng & Nạp tiền tại quầy */}
      <div className="mt-6 rounded-xl border border-sky-100 bg-sky-50/60 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="flex items-center gap-2 text-sm font-semibold text-navy-900">
            <Wallet size={16} className="text-navy-700" /> Ví khách hàng
          </h3>
          {walletLoading ? (
            <span className="text-xs text-slate-400">Đang tải...</span>
          ) : wallet ? (
            <div className="flex gap-4 text-sm">
              <span>
                Khả dụng: <strong className="text-emerald-700">{formatCurrency(wallet.availableBalance)}</strong>
              </span>
              {wallet.heldBalance > 0 && (
                <span>
                  Tạm giữ: <strong className="text-amber-700">{formatCurrency(wallet.heldBalance)}</strong>
                </span>
              )}
            </div>
          ) : (
            <span className="text-xs text-slate-400">Không có quyền xem ví</span>
          )}
        </div>

        {wallet && (
          <form onSubmit={handleDeposit} className="mt-3 flex flex-wrap items-center gap-2">
            <input
              type="number"
              min="1000"
              step="10000"
              value={depositAmount}
              onChange={(e) => setDepositAmount(e.target.value)}
              placeholder="Số tiền nạp (VND)"
              className="input !w-44 bg-white !py-1.5 text-sm"
            />
            <input
              type="text"
              value={depositNote}
              onChange={(e) => setDepositNote(e.target.value)}
              placeholder="Ghi chú nạp tiền..."
              className="input min-w-[160px] flex-1 bg-white !py-1.5 text-sm"
            />
            <button type="submit" className="btn-primary !py-1.5 text-xs" disabled={depositing}>
              {depositing ? <Loader2 size={14} className="animate-spin" /> : <PlusCircle size={14} />} Nạp tiền
            </button>
          </form>
        )}
      </div>

      <h3 className="mb-2 mt-6 text-sm font-semibold text-navy-900">Lịch sử đặt phòng</h3>
      {history === null ? (
        <p className="text-sm text-slate-400">Đang tải...</p>
      ) : history.length === 0 ? (
        <p className="rounded-xl bg-slate-50 py-6 text-center text-sm text-slate-400">Khách chưa có lịch sử đặt phòng.</p>
      ) : (
        <div className="overflow-x-auto rounded-xl border border-slate-100">
          <table className="w-full min-w-max text-left text-sm">
            <thead>
              <tr className="bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
                <th className="px-4 py-2.5 font-semibold">Mã</th>
                <th className="px-4 py-2.5 font-semibold">Thời gian</th>
                <th className="px-4 py-2.5 font-semibold">Tổng tiền</th>
                <th className="px-4 py-2.5 font-semibold">Trạng thái</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {history.map((b) => (
                <tr key={b.id}>
                  <td className="px-4 py-2.5 font-mono text-xs font-medium text-navy-800">{b.referenceCode || b.id}</td>
                  <td className="px-4 py-2.5">
                    {formatDate(b.checkIn)} → {formatDate(b.checkOut)}
                  </td>
                  <td className="px-4 py-2.5">{formatCurrency(b.totalAmount ?? b.total)}</td>
                  <td className="px-4 py-2.5">
                    <BookingStatusBadge status={b.status} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Modal>
  );
}
