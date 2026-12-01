import api, { createIdempotencyKey, withIdempotencyKey } from '../../shared/services/api.js';
import { parseMoney } from '../../shared/utils/formatters.js';

export const BANK_RECEIPT_STATUS = {
  unmatched: { label: 'Chưa khớp (Cần đối soát)', badge: 'bg-amber-50 text-amber-700 ring-amber-600/20' },
  matched: { label: 'Đã khớp tự động', badge: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20' },
  late_credited_wallet: { label: 'Chuyển trễ (Đã nạp ví)', badge: 'bg-sky-50 text-sky-700 ring-sky-600/20' },
  reconciled: { label: 'Đã đối soát thủ công', badge: 'bg-indigo-50 text-indigo-700 ring-indigo-600/20' },
  rejected: { label: 'Từ chối', badge: 'bg-red-50 text-red-700 ring-red-600/20' },
};

function mapBankReceipt(r) {
  return {
    ...r,
    amount: parseMoney(r.amount),
  };
}

const reconcileService = {
  async listBankReceipts({ status = 'all', from, to, cursor, limit = 50 } = {}) {
    const params = { status, limit };
    if (from) params.from = from;
    if (to) params.to = to;
    if (cursor) params.cursor = cursor;

    const { data } = await api.get('/admin/bank-receipts', { params });
    return {
      data: (data?.data || []).map(mapBankReceipt),
      page: data?.page || { limit, nextCursor: null },
    };
  },

  async reconcileBankReceipt(receiptId, { action, customerId, note = '' }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      action,
      note: String(note || '').trim(),
    };
    if (customerId) payload.customerId = customerId;

    const { data } = await api.post(
      `/admin/bank-receipts/${encodeURIComponent(receiptId)}/reconcile`,
      payload,
      withIdempotencyKey(idempotencyKey),
    );
    return {
      receipt: data?.receipt ? mapBankReceipt(data.receipt) : null,
      wallet: data?.wallet || null,
      entry: data?.entry || null,
    };
  },

  async createRefund({ bookingId, amount, reason }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      bookingId,
      amount: parseMoney(amount).toFixed(2),
      reason: String(reason || '').trim(),
    };
    const { data } = await api.post('/refunds', payload, withIdempotencyKey(idempotencyKey));
    return data;
  },
};

export default reconcileService;
