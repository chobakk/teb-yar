// Printed invoice, pre-invoice and return, for A4, A5 and receipt printers.
// Settings used: print_paper, print_template (classic, modern, simple), print_footer (or that of the branch), and print_options, a JSON object that
// switches parts on or off: logo, address, codes, seller, payments, balance, words, signature, note.
import { h, fmt, api, state, amountInWords, moneyUnit, printHTML, letterhead, printHeader } from '../ui.js';

export const PRINT_DEFAULTS = { logo: true, address: true, codes: false, seller: true, payments: true, balance: false, words: true, signature: true, note: true };
function options() {
  try { return { ...PRINT_DEFAULTS, ...JSON.parse(state.settings.print_options || '{}') }; } catch { return PRINT_DEFAULTS; }
}

const CSS = `
.doc-title { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; margin-block-end: 6px; } .doc-title h1 { margin: 0; } .doc-title dl, .buyer { display: flex; flex-wrap: wrap; gap: 2px 18px; } .doc-title dl > div, .buyer > div { display: flex; gap: 5px; } dt { color: #333; } dd { font-weight: 700; }
.buyer { padding: 6px 10px; border: 1px solid #777; margin-block-end: 8px; } .buyer .full { flex-basis: 100%; }
.after { display: grid; grid-template-columns: 1fr minmax(230px, 40%); gap: 14px; margin-block-start: 8px; break-inside: avoid; align-items: start; } .sums { width: 100%; border-collapse: collapse; } .sums td { padding: 3px 8px; border: 1px solid #777; } .sums td:last-child { text-align: end; } .sums .grand td { font-weight: 700; font-size: 12pt; border-block-width: 2px; }
.words { font-weight: 700; } .more > * { margin-block-end: 5px; } .plan { display: flex; flex-wrap: wrap; gap: 2px 14px; font-size: 9.5pt; }
.signs { display: grid; grid-template-columns: 1fr 1fr; margin-block-start: 18px; padding-block-end: 46px; text-align: center; break-inside: avoid; } .foot { margin-block-start: 10px; text-align: center; font-size: 10pt; white-space: pre-line; } .void { padding: 4px; margin-block-end: 6px; border: 2px solid #000; text-align: center; font-weight: 700; }
.modern .print-header { border: 0; padding: 10px 14px; background: #17595f; color: #fff; border-radius: 6px; } .modern .print-header img { background: #fff; border-radius: 50%; } .modern .print-table th { background: #17595f; color: #fff; } .modern .print-table th, .modern .print-table td { border-width: 0 0 1px; border-color: #b9c8ca; } .modern .print-table tbody tr:nth-child(even) { background: #f2f7f7; } .modern .buyer { border: 0; border-inline-start: 4px solid #17595f; background: #f2f7f7; } .modern .sums td { border-width: 0 0 1px; border-color: #b9c8ca; } .modern .sums .grand td { background: #e5f0f0; } .modern .doc-title h1 { color: #17595f; }
.simple .print-table th, .simple .print-table td, .simple .sums td { border-width: 0 0 1px; border-color: #999; } .simple .print-table th { background: none; } .simple .buyer { border: 0; padding-inline: 0; }
.a5 .doc { font-size: 9.5pt; } .a5 .print-table { font-size: 8.5pt; } .a5 .after { grid-template-columns: 1fr 46%; }
.roll .doc-title { display: block; text-align: center; } .roll .doc-title dl { justify-content: center; } .roll .buyer { padding: 3px 0; border-width: 0 0 1px; border-style: dashed; margin-block-end: 3px; } .roll .good { padding-block: 3px; border-block-end: 1px dashed #777; break-inside: avoid; } .roll .good > div { display: flex; justify-content: space-between; gap: 6px; } .roll .after { display: block; margin-block-start: 4px; } .roll .sums td { border: 0; padding: 1px 0; } .roll .sums .grand td { border-block: 1px solid #000; padding-block: 3px; } .roll .signs { display: none; } .roll .more { margin-block-start: 6px; }
`;

const pair = (label, value, full) => value ? h('div', { class: full ? 'full' : null }, h('dt', `${label}:`), h('dd', value)) : null;
const buyer = (s, o) => h('dl', { class: 'buyer' }, pair('خریدار', s.customer_name || 'مشتری متفرقه'), pair('تلفن', s.customer_phone), pair('کد ملی', s.customer_national_id), pair('کد اقتصادی', s.customer_economic_code), o.address && pair('نشانی', s.customer_address, true));
const sumTable = rows => h('table', { class: 'sums' }, h('tbody', rows.filter(Boolean).map(([label, value, cls]) => h('tr', { class: cls }, h('td', label), h('td', { class: 'n' }, fmt.money(value))))));
const lineNote = i => [i.lot_no && `سری ${i.lot_no}`, i.serials?.length && `سریال ${i.serials.join('، ')}`, i.note].filter(Boolean).join(' · ');

/** Table of goods for paper, short blocks for a receipt roll. rows: {name, sub, code, qty, unit, price, discount, tax, total}. */
function goods(rows, roll, o) {
  if (roll) return h('div', rows.map(r => h('div', { class: 'good' }, h('strong', r.name), r.sub && h('div', h('small', r.sub)), h('div', h('span', `${fmt.qty(r.qty)} ${r.unit}${r.price === null ? '' : ` × ${fmt.money(r.price)}`}`), h('span', { class: 'n' }, fmt.money(r.total))), r.discount > 0 && h('div', h('span', 'تخفیف'), h('span', { class: 'n' }, fmt.money(-r.discount))))));
  const cols = [['ردیف', (r, i) => fmt.num(i + 1), 'n'], o.codes && ['کد', r => r.code, 'n'], ['شرح کالا یا خدمات', r => [r.name, r.sub && h('div', h('small', r.sub))]], ['تعداد', r => `${fmt.qty(r.qty)} ${r.unit}`, 'nowrap'], rows.some(r => r.price !== null) && ['قیمت واحد', r => fmt.money(r.price), 'n'],
    rows.some(r => r.discount > 0) && ['تخفیف', r => fmt.money(r.discount), 'n'], rows.some(r => r.tax > 0) && ['مالیات', r => fmt.money(r.tax), 'n'], [`مبلغ (${moneyUnit()})`, r => fmt.money(r.total), 'n']].filter(Boolean);
  return h('table', { class: 'print-table' }, h('thead', h('tr', cols.map(c => h('th', c[0])))), h('tbody', rows.map((r, i) => h('tr', cols.map(c => h('td', { class: c[2] }, c[1](r, i)))))));
}

function page({ title, facts, voided, party, table, sums, more, signs, paper, o, shop }) {
  const roll = paper.startsWith('thermal'), head = printHeader(shop);
  if (!o.logo) head.querySelector('img').remove();
  return h('div', { class: `doc ${['modern', 'simple'].includes(state.settings.print_template) && !roll ? state.settings.print_template : ''} ${roll ? 'roll' : ''}` }, head,
    h('div', { class: 'doc-title' }, h('h1', title), h('dl', facts.map(f => pair(...f)))), voided && h('div', { class: 'void' }, 'باطل شده'), party, table,
    h('div', { class: 'after' }, h('div', { class: 'more' }, roll ? null : more), sumTable(sums), roll ? h('div', { class: 'more' }, more) : null),
    o.signature && h('div', { class: 'signs' }, signs.map(t => h('div', t))), shop.footer && h('p', { class: 'foot' }, shop.footer));
}
const print = (title, body, paper) => printHTML({ title, paper, css: CSS, body });

/** Prints an invoice or a pre-invoice. paper: a4, a5, thermal80, thermal58; the default is in the settings. */
export async function printSale(id, { paper = state.settings.print_paper || 'a4' } = {}) {
  const s = await api.get(`/api/sales/${id}`), o = options(), title = s.status === 'draft' ? 'پیش‌فاکتور' : 'فاکتور فروش';
  const plan = s.installments.filter(i => i.status !== 'void');
  const more = [
    o.words && h('p', h('span', 'مبلغ به حروف: '), h('span', { class: 'words' }, amountInWords(s.total))),
    o.payments && s.payments.length > 0 && h('p', `دریافت: ${s.payments.map(p => `${p.method_name} ${fmt.money(p.settled || p.amount)}${p.check_number ? ` (شماره ${p.check_number}، سررسید ${fmt.date(p.due_date)})` : ''}`).join('، ')}`),
    plan.length > 0 && h('div', h('span', 'اقساط:'), h('div', { class: 'plan' }, plan.map(i => h('span', `${fmt.num(i.seq)}) ${fmt.date(i.due_date)}: ${fmt.money(i.amount)}`)))),
    s.due_date && s.remaining > 0 && h('p', `سررسید پرداخت: ${fmt.date(s.due_date)}`),
    o.balance && s.customer_id && h('p', `مانده حساب خریدار: ${fmt.money(Math.abs(s.customer_balance), { unit: true })} ${s.customer_balance > 0 ? 'بدهکار' : s.customer_balance < 0 ? 'بستانکار' : ''}`),
    o.note && s.note && h('p', `توضیح: ${s.note}`), o.seller && s.seller_name && h('p', `فروشنده: ${s.seller_name}`),
  ].filter(Boolean);
  const table = goods(s.items.map(i => ({ name: i.product_name, sub: lineNote(i), code: i.product_code, qty: i.unit_qty, unit: i.unit_name, price: i.price, discount: i.discount, tax: i.tax, total: paper.startsWith('thermal') ? i.gross : i.gross - i.discount })), paper.startsWith('thermal'), o);
  const sums = [['جمع کالاها', s.gross], s.item_discount > 0 && ['تخفیف کالاها', -s.item_discount], s.invoice_discount > 0 && ['تخفیف فاکتور', -s.invoice_discount], s.tax > 0 && ['مالیات ارزش افزوده', s.tax], s.extra > 0 && ['حمل و خدمات', s.extra], s.installment_fee > 0 && ['کارمزد اقساط', s.installment_fee],
    [`قابل پرداخت (${moneyUnit()})`, s.total, 'grand'], s.status === 'posted' && s.remaining > 0 && s.paid > 0 && ['پرداخت‌شده', s.paid], s.status === 'posted' && s.remaining > 0 && ['مانده', s.remaining]];
  await print(`${title} ${s.number}`, page({ title, facts: [['شماره', s.number], ['تاریخ', `${fmt.date(s.doc_date)} ${s.doc_time}`]], voided: s.status === 'void', party: buyer(s, o), table, sums, more, signs: ['مهر و امضای فروشنده', 'امضای خریدار'], paper, o, shop: await letterhead(s.branch_id) }), paper);
}

/** Prints a sales return. */
export async function printSaleReturn(id, { paper = state.settings.print_paper || 'a4' } = {}) {
  const r = await api.get(`/api/sales-returns/${id}`), o = options();
  const more = [o.words && h('p', h('span', 'مبلغ به حروف: '), h('span', { class: 'words' }, amountInWords(r.total))), h('p', `علت: ${r.reason}`), r.payments.length > 0 && h('p', `پرداخت به مشتری: ${r.payments.map(p => `${p.method_name} ${fmt.money(p.amount)}`).join('، ')}`)].filter(Boolean);
  const table = goods(r.items.map(i => ({ name: i.product_name, sub: [i.damaged ? 'معیوب' : '', i.serials?.length && `سریال ${i.serials.join('، ')}`].filter(Boolean).join(' · '), code: i.product_code, qty: i.qty, unit: i.unit_name, price: null, discount: 0, tax: 0, total: i.net })), paper.startsWith('thermal'), o);
  const sums = [['جمع کالاهای برگشتی', r.net], r.tax > 0 && ['مالیات', r.tax], [`جمع مرجوعی (${moneyUnit()})`, r.total, 'grand'], r.settled > 0 && ['کم‌شده از مانده فاکتور', r.settled], r.refund > 0 && ['پرداخت به مشتری', r.refund]];
  await print(`مرجوعی ${r.number}`, page({ title: 'برگشت از فروش', facts: [['شماره', fmt.num(r.number)], ['تاریخ', fmt.date(r.doc_date)], ['فاکتور', r.sale_number]], voided: r.status === 'void', party: buyer(r, o), table, sums, more, signs: ['مهر و امضای فروشنده', 'امضای خریدار'], paper, o, shop: await letterhead(r.branch_id) }), paper);
}
