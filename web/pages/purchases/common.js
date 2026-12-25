// Shared by the purchase, order and return pages.
import { h, toast, api, can, fmt, button, badge, modal, form, field, picker, checkbox, moneyInput, paymentEditor, lookup, clearLookups, searchProducts, searchSuppliers, norm, jalali } from '../../ui.js';

export const cost = () => can('products.cost');

/** Picker with a last row that opens a form for something new. create(q) → item or null. */
function creatingPicker({ search, onpick, create, newLabel, allowed, clearOnPick, ...o }) {
  let chosen = o.value ?? null;
  const el = picker({
    ...o, clearOnPick,
    search: async q => {
      const rows = await search(q);
      return allowed && q && !rows[0]?.exact ? [...rows, { id: 'new', label: newLabel(q), q }] : rows;
    },
    onpick: async item => {
      if (item?.id !== 'new') { chosen = item; return onpick?.(item); }
      if (!clearOnPick) el.value = chosen;
      const made = await create(item.q);
      if (!made) return el.focus();
      if (!clearOnPick) el.value = made;
      chosen = made;
      onpick?.(made);
    },
  });
  return el;
}

/** Runs a small form in a modal; save(values) returns the result. Resolves to it, or null when closed. */
const quickForm = (title, fields, save) => new Promise(resolve => {
  let result = null;
  const f = form(fields);
  modal({ title, body: f, onclose: () => resolve(result), actions: [{ label: 'ذخیره', primary: true, run: async close => { if (f.validate()) { result = await save(f.values()); close(); } } }, { label: 'انصراف' }] });
});

const newSupplier = q => quickForm('تأمین‌کنندهٔ تازه', [
  { name: 'name', label: 'نام', required: true, value: q, span: 'full' }, { name: 'phone', label: 'تلفن', dir: 'ltr' },
  { name: 'payment_days', label: 'مهلت پرداخت', type: 'number', hint: 'چند روز بعد از خرید' }],
async v => {
  const { id } = await api.post('/api/suppliers', { ...v, payment_days: v.payment_days ?? 0, active: true });
  clearLookups('suppliers');
  return { id, label: v.name, name: v.name, payment_days: v.payment_days ?? 0 };
});
/** value and items: {id, label, payment_days}. */
export const supplierPicker = o => creatingPicker({ search: searchSuppliers, create: newSupplier, allowed: can('suppliers.edit'), newLabel: q => `ثبت تأمین‌کنندهٔ تازه: ${q}`, placeholder: 'نام یا تلفن تأمین‌کننده', ...o });

/** The supplier named by ?supplier_id= in the address, ready for supplierPicker; null when there is none or it can't be read. */
export async function supplierOf({ supplier_id: id }) {
  if (!id) return null;
  try {
    const s = await api.get(`/api/suppliers/${encodeURIComponent(id)}`);
    return { id: s.id, label: s.name, payment_days: s.payment_days };
  } catch (e) { toast(e.message, 'error'); return null; }
}

/** Form for a product that is not in the program yet; resolves to a row like those of searchProducts. */
export function newProduct(q, warehouse) {
  const code = /^[\d-]{6,}$/.test(norm(q));
  return quickForm('کالای تازه', [
    { name: 'name', label: 'نام کالا', required: true, value: code ? '' : q, span: 'full' },
    { name: 'barcode', label: 'بارکد', value: code ? norm(q) : '', dir: 'ltr' }, { name: 'code', label: 'کد کالا', dir: 'ltr', hint: 'خالی بماند تا خودکار ساخته شود.' },
    { name: 'unit_id', label: 'واحد', type: 'select', required: true, options: lookup('units') }, { name: 'sale_price', label: 'قیمت فروش', type: 'money' }],
  async ({ barcode, sale_price, code: own, ...v }) => {
    const made = await api.post('/api/products', { ...v, code: own || undefined, sale_price: sale_price ?? 0, purchase_price: 0, barcodes: barcode ? [{ barcode }] : [] });
    return (await searchProducts(made.code, { warehouse_id: warehouse?.() })).find(p => p.id === made.id);
  });
}
/** Adds products to a document: onpick(product row). */
export const productPicker = ({ onpick, warehouse, ...o }) => creatingPicker({
  search: q => searchProducts(q, { warehouse_id: warehouse?.() }), create: q => newProduct(q, warehouse), allowed: can('products.edit'), newLabel: q => `تعریف کالای تازه: ${q}`,
  clearOnPick: true, placeholder: 'نام، کد یا بارکد کالا', onpick: p => { if (p) onpick(p); }, ...o });

export const factorOf = (units, unitId) => units.find(u => u.unit_id === unitId)?.factor ?? 1000;
/** Money of a line for display while typing; the server has the last word. */
export const lineAmount = (price, qty) => Math.round((price ?? 0) * (qty ?? 0) / 1000);

export const kv = pairs => h('dl', { class: 'kv' }, pairs.filter(p => p && p[1] !== null && p[1] !== undefined && p[1] !== '').map(([k, v]) => [h('dt', k), h('dd', v)]));
export const table = (heads, rows) => h('div', { class: 'table-wrap' }, h('table', { class: 'data' }, h('thead', h('tr', heads.map(t => h('th', { scope: 'col' }, t)))), h('tbody', rows.map(r => h('tr', r.map(c => c instanceof HTMLTableCellElement ? c : h('td', c)))))));
export const num = text => h('td', { class: 'n' }, text);
export const nameCell = (name, ...notes) => h('div', { style: { minWidth: '170px' } }, h('div', name), notes.filter(Boolean).map(n => h('div', { class: 'hint' }, n)));

/** Batch, dates and serials of a line, as short notes. */
export const goodsNotes = i => [
  [i.lot_no && `سری ساخت ${i.lot_no}`, i.mfg_date && `تولید ${fmt.date(i.mfg_date)}`, i.expiry_date && `انقضا ${fmt.date(i.expiry_date)}`].filter(Boolean).join('، '),
  i.serials?.length ? `سریال: ${i.serials.join('، ')}` : ''];

/** Where the payment stands: [label, tone]. */
export function payState(p) {
  if (p.status === 'void') return ['باطل', 'muted'];
  if (p.remaining === undefined) return ['ثبت‌شده', 'ok'];
  if (p.remaining === 0) return ['تسویه', 'ok'];
  if (p.due_date && p.due_date < jalali.today()) return ['سررسید گذشته', 'bad'];
  return p.remaining < p.total ? ['بخشی مانده', 'warn'] : ['پرداخت‌نشده', 'warn'];
}
export const ORDER_STATES = { open: ['در انتظار', 'info'], partial: ['بخشی رسیده', 'warn'], received: ['کامل رسیده', 'ok'], cancelled: ['لغوشده', 'muted'] };
export const DOC_STATES = { posted: ['ثبت‌شده', 'ok'], void: ['باطل', 'muted'] };
export const orderBadges = o => [badge(...ORDER_STATES[o.status]), !!o.overdue && [' ', badge('دیرکرد', 'bad')]];

export const journalTable = rows => rows.length
  ? table(['شماره سند', 'تاریخ', 'شرح', ''], rows.map(j => [h('a', { href: `#/journal/${j.id}` }, j.number), num(fmt.date(j.entry_date)), j.description, j.kind === 'reversal' ? badge('سند برگشت', 'muted') : j.reversed_by ? badge('برگشت خورده', 'muted') : badge('جاری', 'ok')]))
  : h('p', { class: 'hint' }, 'سند حسابداری ندارد.');

/** The server wants the bank of an issued cheque as the fund it is drawn on. */
export const payParts = list => list.map(p => p.method === 'check' && p.check?.bank_account_id ? { ...p, fund_type: 'bank', fund_id: p.check.bank_account_id } : p);

/** Paying a supplier: own money, cheques of customers, and what the shop already has with the supplier.
 *  .due (set) amount to pay, .supplier (set) id, .validate(), .value = {payments, use_credit}. optional adds a check box that opens the payment rows. */
export function payBlock({ optional = false } = {}) {
  let due = 0, supplier = null, credit = 0, endorsed = [], checks = null;
  const mayPay = can('treasury.create');
  const editor = mayPay && paymentEditor({ total: 0, partyType: 'supplier', direction: 'out', allowCredit: true });
  const now = checkbox('همراه این فاکتور پولی پرداخت می‌شود', { value: !optional, onchange: () => paint() });
  const useBox = checkbox('', { onchange: () => paint() }), useAmount = moneyInput({ 'aria-label': 'مبلغ استفاده از طلب' });
  const creditRow = h('div', { class: 'toolbar', hidden: true }, useBox, useAmount);
  useAmount.style.width = '160px';
  let creditTyped = false;
  useAmount.addEventListener('input', () => { creditTyped = true; });
  useAmount.addEventListener('change', () => paint());
  const chips = h('div', { class: 'toolbar' });
  const checkPicker = mayPay && can('checks.view') && picker({
    placeholder: 'شماره چک یا نام صاحب آن', clearOnPick: true,
    search: async q => {
      checks ??= (await api.get('/api/checks', { direction: 'in', status: 'open', limit: 1000 })).rows;
      return checks.filter(c => !endorsed.includes(c) && norm(`${c.number} ${c.owner_name} ${c.party_name}`).includes(norm(q)))
        .map(c => ({ id: c.id, label: `چک ${c.number}، ${fmt.money(c.amount, { unit: true })}`, sub: [c.party_name, `سررسید ${fmt.date(c.due_date)}`].filter(Boolean).join(' · '), check: c }));
    },
    onpick: x => { if (x) { endorsed.push(x.check); paint(); } },
  });
  const rows = mayPay && h('div', { class: 'stack' }, editor, checkPicker && field('خرج کردن چک مشتری', checkPicker, { hint: 'چکی که نزد صندوق است و به تأمین‌کننده داده می‌شود.' }), chips);
  const el = h('div', { class: 'stack' }, creditRow, optional && mayPay && now, rows, !mayPay && h('p', { class: 'hint' }, 'این خرید نسیه ثبت می‌شود. برای ثبت پرداخت، دسترسی «ثبت دریافت و پرداخت» لازم است.'));

  function paint() {
    creditRow.hidden = !credit || !due;
    useBox.lastChild.textContent = `از ${fmt.money(credit, { unit: true })} طلب قبلی ما کم شود:`;
    useAmount.disabled = !useBox.checked;
    if (!creditTyped) useAmount.value = Math.min(credit, due);
    if (!mayPay) return;
    rows.hidden = !now.checked;
    chips.replaceChildren(...endorsed.map(c => button(`چک ${c.number}: ${fmt.money(c.amount, { unit: true })}`, { icon: 'close', title: 'برداشتن این چک', onclick: () => { endorsed = endorsed.filter(x => x !== c); paint(); } })));
    editor.total = Math.max(0, due - used() - endorsed.reduce((s, c) => s + c.amount, 0));
  }
  const used = () => creditRow.hidden || !useBox.checked ? 0 : Math.min(useAmount.value ?? 0, credit, due);
  Object.defineProperties(el, {
    due: { get: () => due, set: v => { due = Math.max(0, v ?? 0); paint(); } },
    supplier: { set: async id => {
      if (id === supplier) return;
      supplier = id; credit = 0; useBox.checked = false; creditTyped = false; paint();
      if (!id || !(cost() || can('treasury.view'))) return;
      const got = await api.get('/api/purchases/credits', { supplier_id: id });
      if (supplier === id) { credit = got.total; paint(); }
    } },
    value: { get: () => ({ use_credit: used(), payments: mayPay && now.checked ? [...payParts(editor.value), ...endorsed.map(c => ({ method: 'check', amount: c.amount, endorse_check_id: c.id }))] : [] }) },
    paid: { get: () => used() + (mayPay && now.checked ? endorsed.reduce((s, c) => s + c.amount, 0) + editor.total - editor.remaining : 0) },
  });
  el.validate = () => !mayPay || !now.checked || editor.validate();
  el.ready = editor?.ready;
  paint();
  return el;
}

/** Bar that stays at the bottom of a long form: totals on one side, buttons on the other. */
/** The button comes first: messages open at the other end and would cover it. */
export const saveBar = (...children) => h('div', { style: { position: 'sticky', bottom: '-28px', zIndex: 5, display: 'flex', flexWrap: 'wrap', gap: '8px 20px', alignItems: 'center', justifyContent: 'space-between', padding: '10px 0', marginBlockStart: '16px', background: 'var(--paper)', borderBlockStart: '1px solid var(--line)' } }, children);

/** F9 saves. Returns the function that removes the shortcut. */
export function saveKey(fn) {
  const press = e => { if (e.key === 'F9' && !document.querySelector('dialog[open]')) { e.preventDefault(); fn(); } };
  document.addEventListener('keydown', press);
  return () => document.removeEventListener('keydown', press);
}
/** Focus with the old value selected, so that typing replaces it. */
export const enter = input => { input.focus(); input.select(); };
export const rowIcon = (name, title, onclick, danger) => button('', { icon: name, title, ghost: true, danger, onclick });
