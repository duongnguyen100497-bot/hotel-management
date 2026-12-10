import api, { createIdempotencyKey, withIdempotencyKey } from './api.js';
import { parseMoney } from '../utils/formatters.js';

export const LEDGER_ENTRY_META = {
  manual_deposit: { label: 'Nạp tiền tại quầy', sign: 1, tone: 'success' },
  sepay_deposit: { label: 'Chuyển khoản SePay', sign: 1, tone: 'success' },
  late_transfer_credit: { label: 'Chuyển khoản trễ vào ví', sign: 1, tone: 'success' },
  refund_credited: { label: 'Hoàn tiền đặt phòng', sign: 1, tone: 'success' },
  hold_released: { label: 'Giải phóng tiền tạm giữ', sign: 1, tone: 'accent' },
  hold_reserved: { label: 'Tạm giữ thanh toán', sign: -1, tone: 'warning' },
  payment_captured: { label: 'Thanh toán đặt phòng', sign: -1, tone: 'danger' },
  invoice_payment: { label: 'Thanh toán hóa đơn', sign: -1, tone: 'danger' },
  withdrawal_demo: { label: 'Rút tiền (Demo)', sign: -1, tone: 'muted' },
};

export const PAYMENT_INTENT_STATUS = {
  created: { label: 'Khởi tạo', tone: 'muted' },
  awaiting_bank_transfer: { label: 'Chờ chuyển khoản SePay', tone: 'warning' },
  paid: { label: 'Đã thanh toán', tone: 'success' },
  expired: { label: 'Hết hạn thanh toán', tone: 'muted' },
  cancelled: { label: 'Đã hủy', tone: 'danger' },
  failed: { label: 'Thất bại', tone: 'danger' },
};

function formatDecimalAmount(amount) {
  const num = parseMoney(amount);
  return num.toFixed(2);
}

function mapWallet(w) {
  if (!w) return null;
  return {
    ...w,
    availableBalance: parseMoney(w.availableBalance),
    heldBalance: parseMoney(w.heldBalance),
    currency: w.currency || 'VND',
  };
}

function mapLedgerEntry(e) {
  return {
    ...e,
    amount: parseMoney(e.amount),
    availableAfter: parseMoney(e.availableAfter),
    heldAfter: parseMoney(e.heldAfter),
  };
}

function mapPaymentIntent(intent) {
  if (!intent) return null;
  return {
    ...intent,
    totalAmount: parseMoney(intent.totalAmount),
    walletAmount: parseMoney(intent.walletAmount),
    bankAmount: parseMoney(intent.bankAmount),
  };
}

export const MIN_REAL_DEPOSIT_AMOUNT = 2000;
export const MAX_WALLET_BALANCE = 999999999999;

function mapTopupIntent(intent) {
  if (!intent) return null;
  return {
    ...intent,
    requestedWalletAmount: parseMoney(intent.requestedWalletAmount),
    expectedTransferAmount: parseMoney(intent.expectedTransferAmount),
    creditedWalletAmount: parseMoney(intent.creditedWalletAmount),
    depositMultiplier: Number(intent.depositMultiplier || 1),
  };
}

export function buildVietQrUrl({ bankCode = 'VCB', receivingAccount = '0000000000', amount = 0, reference = '', accountName = '' } = {}) {
  const bank = encodeURIComponent(String(bankCode || 'VCB').trim());
  const acc = encodeURIComponent(String(receivingAccount || '0000000000').trim());
  const params = new URLSearchParams();
  if (amount > 0) params.set('amount', String(Math.round(amount)));
  if (reference) params.set('addInfo', String(reference).trim());
  if (accountName) params.set('accountName', String(accountName).trim());
  return `https://img.vietqr.io/image/${bank}-${acc}-compact2.png?${params.toString()}`;
}

export function buildSepayQrUrl({ bankCode = 'VCB', receivingAccount = '0000000000', amount = 0, reference = '' } = {}) {
  const params = new URLSearchParams();
  params.set('acc', String(receivingAccount || '0000000000').trim());
  params.set('bank', String(bankCode || 'VCB').trim());
  if (amount > 0) params.set('amount', String(Math.round(amount)));
  if (reference) params.set('des', String(reference).trim());
  params.set('template', 'compact');
  return `https://qr.sepay.vn/img?${params.toString()}`;
}

export function buildDemoSepayCommand(intent) {
  const ref = String(intent?.bankReference || '').trim();
  const amount = Math.round(parseMoney(intent?.expectedTransferAmount ?? intent?.bankAmount ?? 0));
  const account = String(intent?.receivingAccount || '0000000000').trim();
  return `set -a && source BackEnd/.env && set +a && ./BackEnd/scripts/simulate-sepay.sh --scenario valid --ref ${ref} --amount ${amount} --account ${account}`;
}

const walletService = {
  async getWallet(customerId) {
    const params = customerId ? { customerId } : undefined;
    const { data } = await api.get('/wallet', { params });
    return mapWallet(data?.data || data);
  },

  async listLedger({ customerId, entryType, from, to, cursor, limit = 50 } = {}) {
    const params = { limit };
    if (customerId) params.customerId = customerId;
    if (entryType) params.entryType = entryType;
    if (from) params.from = from;
    if (to) params.to = to;
    if (cursor) params.cursor = cursor;

    const { data } = await api.get('/wallet/ledger', { params });
    return {
      data: (data?.data || []).map(mapLedgerEntry),
      page: data?.page || { limit, nextCursor: null },
    };
  },

  async manualDeposit({ customerId, amount, note = '' }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      customerId,
      amount: formatDecimalAmount(amount),
      note: String(note || '').trim(),
    };
    const { data } = await api.post('/wallet/deposits', payload, withIdempotencyKey(idempotencyKey));
    return {
      wallet: mapWallet(data?.wallet),
      entry: data?.entry ? mapLedgerEntry(data.entry) : null,
      replayed: Boolean(data?.replayed),
    };
  },

  async withdrawDemo({ amount, note = '' }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      amount: formatDecimalAmount(amount),
      note: String(note || '').trim(),
    };
    const { data } = await api.post('/wallet/withdrawals', payload, withIdempotencyKey(idempotencyKey));
    return {
      wallet: mapWallet(data?.wallet),
      entry: data?.entry ? mapLedgerEntry(data.entry) : null,
      replayed: Boolean(data?.replayed),
    };
  },

  async getActivePaymentIntent({ bookingId, bookingGroupId } = {}) {
    const params = {};
    if (bookingId) params.bookingId = bookingId;
    if (bookingGroupId) params.bookingGroupId = bookingGroupId;
    const { data } = await api.get('/payment-intents/active', { params });
    return mapPaymentIntent(data?.intent);
  },

  async getPaymentIntent(intentId) {
    const { data } = await api.get(`/payment-intents/${encodeURIComponent(intentId)}`);
    return mapPaymentIntent(data?.data || data);
  },

  async createPaymentIntent({ bookingId, bookingGroupId, walletAmount = 0 }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      walletAmount: formatDecimalAmount(walletAmount),
    };
    if (bookingId) payload.bookingId = bookingId;
    if (bookingGroupId) payload.bookingGroupId = bookingGroupId;

    const { data } = await api.post('/payment-intents', payload, withIdempotencyKey(idempotencyKey));
    return {
      intent: mapPaymentIntent(data?.intent),
      allocations: data?.allocations || [],
      replayed: Boolean(data?.replayed),
    };
  },

  async cancelPaymentIntent(intentId) {
    const { data } = await api.post(`/payment-intents/${encodeURIComponent(intentId)}/cancel`);
    return mapPaymentIntent(data?.data || data);
  },

  async getActiveTopupIntent() {
    const { data } = await api.get('/wallet/topup-intents/active');
    return mapTopupIntent(data?.intent);
  },

  async createTopupIntent({ walletAmount }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      walletAmount: formatDecimalAmount(walletAmount),
    };
    const { data } = await api.post('/wallet/topup-intents', payload, withIdempotencyKey(idempotencyKey));
    return {
      intent: mapTopupIntent(data?.intent),
      replayed: Boolean(data?.replayed),
    };
  },

  async cancelTopupIntent(intentId) {
    const { data } = await api.post(`/wallet/topup-intents/${encodeURIComponent(intentId)}/cancel`);
    return mapTopupIntent(data?.data || data);
  },
};

export default walletService;
