// A4 prints of a purchase, an order and a return to the supplier.
import { h, fmt, amountInWords, moneyUnit, printHTML, letterhead, printHeader, plainTable, can } from '../ui.js';

const css = `
.pur-meta { display: grid; grid-template-columns: 1fr 1fr; gap: 2px 24px; margin-block-end: 8px; font-size: 10pt; }
.pur-foot { display: grid; grid-template-columns: 1fr 72mm; gap: 16px; margin-block-start: 10px; font-size: 10pt; break-inside: avoid; }
.pur-foot .totals { gap: 2px 16px; }
.pur-sign { display: flex; justify-content: space-around; margin-block-start: 26px; font-size: 10pt; break-inside: avoid; } .pur-sign span { padding-block-end: 40px; }`;
const meta = pairs => h('div', { class: 'pur-meta' }, pairs.filter(p => p[1]).map(([k, v]) => h('span', `${k}: ${v}`)));
/** branch: whose name and logo stand on top. foot: label and amount rows; the one with total=true is printed bold and in words. */
const page = async (branch, title, info, columns, rows, foot, signs, note) => printHTML({
  title, paper: 'a4', css,
  body: h('div', printHeader(await letterhead(branch)), h('h1', title), meta(info), can('products.cost') && h('p', { class: 'print-note' }, `مبالغ به ${moneyUnit()}`), plainTable(columns, rows),
    h('div', { class: 'pur-foot' }, h('div', foot && h('p', `به حروف: ${amountInWords(foot.find(r => r[2])[1])}`), note && h('p', `توضیح: ${note}`)), foot && h('div', { class: 'totals' }, foot.map(([k, v, total]) => [h('span', { class: total ? 'strong' : null }, k), h('span', { class: total ? 'n strong' : 'n' }, fmt.money(v))]))),
    h('div', { class: 'pur-sign' }, signs.map(s => h('span', s)))),
});
const moneyColumns = labels => can('products.cost') ? labels.map(label => ({ label, type: 'money' })) : [];
const moneyCells = values => can('products.cost') ? values : [];
const goods = i => [i.product_name, i.lot_no && `سری ${i.lot_no}`, i.expiry_date && `انقضا ${fmt.date(i.expiry_date)}`, i.serials?.length && `سریال ${i.serials.join('، ')}`].filter(Boolean).join('، ');
const supplier = d => [['تأمین‌کننده', d.supplier_name], ['تلفن', d.supplier_phone], ['نشانی', d.supplier_address]];

export const printPurchase = p => page(p.branch_id, `فاکتور خرید ${p.number}${p.status === 'void' ? ' (باطل)' : ''}`,
  [...supplier(p), ['کد اقتصادی', p.supplier_economic_code], ['تاریخ', fmt.date(p.doc_date)], ['فاکتور تأمین‌کننده', p.supplier_invoice_no], ['سررسید', fmt.date(p.due_date)], ['انبار', p.warehouse_name]],
  [{ label: 'ردیف', type: 'num' }, { label: 'کد' }, { label: 'کالا' }, { label: 'تعداد', type: 'qty' }, { label: 'واحد' }, ...moneyColumns(['قیمت واحد', 'تخفیف', 'مالیات', 'جمع'])],
  p.items.map((i, k) => [k + 1, i.product_code, goods(i), i.unit_qty, i.unit_name, ...moneyCells([i.price, i.discount + i.invoice_discount, i.tax, i.net + i.tax])]),
  can('products.cost') && [['جمع ردیف‌ها', p.gross], ['تخفیف', p.item_discount + p.invoice_discount], ['مالیات', p.tax], ['کرایه حمل', p.freight], ['هزینه‌های دیگر', p.other_cost], ['مبلغ کل', p.total, true], ['مانده', p.status === 'posted' ? p.remaining : 0]].filter(r => r[1] || r[2]),
  ['انباردار', 'حسابدار', 'مدیر'], p.note);

export const printOrder = o => page(null, `سفارش خرید ${o.number}${o.status === 'cancelled' ? ' (لغوشده)' : ''}`,
  [...supplier(o), ['تاریخ سفارش', fmt.date(o.doc_date)], ['تاریخ تحویل', fmt.date(o.expected_date)]],
  [{ label: 'ردیف', type: 'num' }, { label: 'کد' }, { label: 'کالا' }, { label: 'تعداد', type: 'qty' }, { label: 'واحد' }, ...moneyColumns(['قیمت واحد', 'جمع'])],
  o.items.map((i, k) => [k + 1, i.product_code, i.product_name, i.qty, i.unit_name, ...moneyCells([i.price, Math.round(i.price * i.qty / 1000)])]),
  can('products.cost') && o.total > 0 && [['جمع سفارش', o.total, true]], ['سفارش‌دهنده', 'تأییدکننده'], o.note);

export const printReturn = r => page(r.branch_id, `برگشت از خرید ${r.number}${r.status === 'void' ? ' (باطل)' : ''}`,
  [...supplier(r), ['تاریخ', fmt.date(r.doc_date)], ['از خرید شماره', r.purchase_number], ['فاکتور تأمین‌کننده', r.supplier_invoice_no], ['دلیل', r.reason]],
  [{ label: 'ردیف', type: 'num' }, { label: 'کد' }, { label: 'کالا' }, { label: 'تعداد', type: 'qty' }, { label: 'واحد' }, ...moneyColumns(['بهای کالا', 'مالیات', 'جمع'])],
  r.items.map((i, k) => [k + 1, i.product_code, goods(i), i.qty, i.unit_name, ...moneyCells([i.net, i.tax, i.net + i.tax])]),
  can('products.cost') && [['بهای کالا', r.net], ['مالیات', r.tax], ['جمع برگشت', r.total, true]].filter(x => x[1] || x[2]), ['تحویل‌دهنده', 'تحویل‌گیرندهٔ تأمین‌کننده']);
