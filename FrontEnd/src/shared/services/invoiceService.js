import api, { USE_MOCK, createIdempotencyKey, withIdempotencyKey } from './api.js';
import { createMockService } from './createMockService.js';
import { seedInvoices } from './mockData.js';
import { parseMoney } from '../utils/formatters.js';

const mockBase = createMockService({
  prefix: 'HD',
  pad: 4,
  initial: seedInvoices,
  sortBy: (a, b) => (b.createdAt || '').localeCompare(a.createdAt || ''),
});

export const invoiceTotal = (inv) => {
  if (!inv) return 0;
  if (inv.totalAmount != null) return parseMoney(inv.totalAmount);
  return parseMoney(inv.roomCharge || 0) + parseMoney(inv.serviceCharge || 0) + parseMoney(inv.surcharge || 0);
};

export function mapBackendInvoice(inv) {
  if (!inv) return null;
  const subtotalAmount = parseMoney(inv.subtotalAmount);
  const vatAmount = parseMoney(inv.vatAmount);
  const totalAmount = parseMoney(inv.totalAmount);
  const alreadyPaidAmount = parseMoney(inv.alreadyPaidAmount);
  const remainingDueAmount = parseMoney(inv.remainingDueAmount);

  return {
    ...inv,
    code: inv.referenceCode || inv.id,
    referenceCode: inv.referenceCode || inv.id,
    subtotalAmount,
    vatAmount,
    totalAmount,
    alreadyPaidAmount,
    remainingDueAmount,
    paymentStatus: inv.status,
  };
}

function mapInvoiceLine(line) {
  return {
    ...line,
    quantity: parseMoney(line.quantity),
    unitPrice: parseMoney(line.unitPrice),
    vatRate: parseMoney(line.vatRate),
    subtotalAmount: parseMoney(line.subtotalAmount),
    vatAmount: parseMoney(line.vatAmount),
    lineTotal: parseMoney(line.lineTotal),
  };
}

function mapInvoicePayment(p) {
  return {
    ...p,
    amount: parseMoney(p.amount),
  };
}

function mapAllocation(a) {
  return {
    ...a,
    amount: parseMoney(a.amount),
  };
}

const invoiceService = {
  async getAll({ customerId, status, from, to, cursor, limit = 100 } = {}) {
    if (USE_MOCK) return mockBase.getAll();
    const params = { limit };
    if (customerId) params.customerId = customerId;
    if (status) params.status = status;
    if (from) params.from = from;
    if (to) params.to = to;
    if (cursor) params.cursor = cursor;

    const { data } = await api.get('/invoices', { params });
    return (data?.data || []).map(mapBackendInvoice);
  },

  async listMine({ status, from, to, cursor, limit = 50 } = {}) {
    if (USE_MOCK) return mockBase.getAll();
    const params = { limit };
    if (status) params.status = status;
    if (from) params.from = from;
    if (to) params.to = to;
    if (cursor) params.cursor = cursor;

    const { data } = await api.get('/me/invoices', { params });
    return (data?.data || []).map(mapBackendInvoice);
  },

  async getById(id) {
    if (USE_MOCK) {
      const inv = await mockBase.getById(id);
      return { invoice: inv, lines: [], payments: [], prepaidAllocations: [] };
    }
    const { data } = await api.get(`/invoices/${encodeURIComponent(id)}`);
    const detail = data?.data || data;
    return {
      invoice: mapBackendInvoice(detail?.invoice),
      lines: (detail?.lines || []).map(mapInvoiceLine),
      payments: (detail?.payments || []).map(mapInvoicePayment),
      prepaidAllocations: (detail?.prepaidAllocations || []).map(mapAllocation),
    };
  },

  async recordPayment(invoiceId, { method, amount, note = '' }, idempotencyKey = createIdempotencyKey()) {
    const payload = {
      method,
      amount: parseMoney(amount).toFixed(2),
      note: String(note || '').trim(),
    };
    const { data } = await api.post(
      `/invoices/${encodeURIComponent(invoiceId)}/payments`,
      payload,
      withIdempotencyKey(idempotencyKey),
    );
    const res = data?.data || data;
    return {
      payment: res?.payment ? mapInvoicePayment(res.payment) : null,
      invoice: mapBackendInvoice(res?.invoice),
      replayed: Boolean(res?.replayed),
    };
  },

  // Giữ fallback cho mock nếu cần
  create: mockBase.create,
  update: mockBase.update,
  internal: mockBase.internal,
};

export default invoiceService;
