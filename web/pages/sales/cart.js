// Open invoices of the sale screen. They are plain data, kept in memory and in localStorage, so a reload, a power cut or closing the program loses nothing.
import { api, state, newRequestId, norm } from '../../ui.js';

const storeKey = () => `pos-carts-${state.user?.id}`;
let owner = null, carts = [], currentKey = null;

export function openCarts() {
  if (owner !== state.user?.id) {
    owner = state.user?.id; carts = []; currentKey = null;
    try { ({ carts, currentKey } = JSON.parse(localStorage.getItem(storeKey())) ?? { carts: [], currentKey: null }); } catch { carts = []; }
  }
  return carts;
}
export function keep() { try { localStorage.setItem(storeKey(), JSON.stringify({ carts, currentKey })); } catch { /* storage full: memory still has it */ } }

export const newCart = (o = {}) => ({
  key: newRequestId(), requestId: newRequestId(), id: null, number: '', version: 0, status: null, draft: false, customer: null, warehouse_id: null, seller_id: state.user?.id ?? null, price_level_id: 1, doc_date: null,
  items: [], invoice_discount: 0, invoice_discount_rate: null, redeem_points: 0, extra: 0, note: '', reason: '', due_date: null, payments: null, installment: null, use_credit: null, ...o,
});
export const isEmpty = c => !c.id && !c.items.length && !c.customer;
export const current = () => carts.find(c => c.key === currentKey) ?? null;
export function show(cart) {
  if (!carts.includes(cart)) carts.push(cart);
  currentKey = cart.key;
  carts = carts.filter(c => c === cart || !isEmpty(c)); // empty ones are not worth keeping
  keep();
}
export function drop(cart) { carts = carts.filter(c => c !== cart); if (currentKey === cart.key) currentKey = carts.at(-1)?.key ?? null; keep(); }

/** The part of a product row that an invoice line needs. */
export const productOf = p => ({ id: p.id, name: p.name, code: p.code, is_service: p.is_service, track_serial: p.track_serial, track_expiry: p.track_expiry, units: p.units });
export const newItem = (p, qty = 1000) => ({ product: productOf(p), unit_id: p.scanned_unit_id ?? p.unit_id, unit_qty: p.track_serial ? 0 : qty, price: null, discount: null, discount_rate: null, lot_no: '', serials: [], note: '' });

/** Adds a product; a plain line of the same product and unit just counts up. Returns the line. */
export function addProduct(cart, p, qty = 1000) {
  const unit = p.scanned_unit_id ?? p.unit_id;
  const same = !p.track_serial && cart.items.find(i => i.product.id === p.id && i.unit_id === unit && i.price === null && i.discount === null && i.discount_rate === null && !i.lot_no);
  if (same) { same.unit_qty = (same.unit_qty ?? 0) + qty; return same; }
  const item = newItem(p, qty);
  cart.items.push(item);
  return item;
}

/** What the server gets. pay: {payments, use_credit, installment, due_date}. */
export const payload = (c, pay = {}) => ({
  id: c.id ?? 0, version: c.version, draft: c.draft, doc_date: c.doc_date ?? '', customer_id: c.customer?.id ?? 0, warehouse_id: c.warehouse_id, seller_id: c.seller_id ?? 0, price_level_id: c.price_level_id ?? 0,
  items: c.items.map(i => ({ id: i.id ?? 0, product_id: i.product.id, unit_id: i.unit_id, unit_qty: i.unit_qty ?? 0, price: i.price, discount: i.discount, discount_rate: i.discount_rate, lot_no: i.lot_no, serials: i.serials, note: i.note })),
  invoice_discount: c.invoice_discount, invoice_discount_rate: c.invoice_discount_rate, redeem_points: c.redeem_points, extra: c.extra, note: c.note, reason: c.reason, due_date: c.due_date ?? '',
  ...(c.id && c.status === 'posted' ? {} : { payments: [] }), use_credit: c.use_credit, ...pay,
});

async function unitsOf(i) { // the picker knows a product's units; one that is no longer sold has just the unit it was sold in
  const found = (await api.get('/api/pick/products', { q: norm(i.product_code) })).find(p => p.id === i.product_id);
  return found?.units ?? [{ unit_id: i.unit_id, name: i.unit_name, factor: i.unit_factor }];
}
/** Cart from a stored invoice: to edit it, or as a copy with today's prices. */
export async function cartFrom(s, copy = false) {
  const items = await Promise.all(s.items.map(async i => ({
    product: { id: i.product_id, name: i.product_name, code: i.product_code, is_service: i.is_service, track_serial: i.track_serial, track_expiry: i.track_expiry, units: await unitsOf(i) },
    unit_id: i.unit_id, unit_qty: copy && i.track_serial ? 0 : i.unit_qty, note: i.note, discount: null, discount_rate: null,
    ...(copy ? { price: null, lot_no: '', serials: [] } : { id: i.id, price: i.price, ...(i.discount_auto ? {} : { discount: i.discount_rate === null ? i.discount : null, discount_rate: i.discount_rate }), lot_no: i.lot_no, serials: i.serials }),
  })));
  const customer = s.customer_id ? { id: s.customer_id, name: s.customer_name, label: s.customer_name, phone: s.customer_phone } : null;
  if (copy) return newCart({ customer, items, warehouse_id: s.warehouse_id, note: s.note });
  const own = s.payments.filter(p => p.own);
  return newCart({
    id: s.id, number: s.number, version: s.version, status: s.status, draft: s.status === 'draft', customer, items, warehouse_id: s.warehouse_id, seller_id: s.seller_id, price_level_id: s.price_level_id ?? 1, doc_date: s.doc_date,
    invoice_discount: s.invoice_discount - s.points_value, redeem_points: s.redeem_points, extra: s.extra, note: s.note, due_date: s.due_date || null,
    payments: own.map(p => ({ method: p.method, fund_type: p.fund_type, fund_id: p.fund_id, amount: p.amount, tracking_no: p.tracking_no, check: p.check ?? null })),
    installment: s.is_installment ? { fee: s.installment_fee, rows: s.installments.map(i => ({ due_date: i.due_date, amount: i.amount })) } : null,
    credit_kept: s.payments.some(p => !p.own && p.settled > 0), remaining: s.remaining,
  });
}
