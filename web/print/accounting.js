// Printed voucher and financial statements (A4).
import { h, fmt, amountInWords, moneyUnit, printHTML, letterhead, printHeader, plainTable, state, jalali } from '../ui.js';

const css = `
.acc-meta { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 2px 24px; margin-block-end: 8px; font-size: 10pt; }
.acc-title { text-align: center; margin-block: 6px 10px; } .acc-title h1 { margin: 0; } .acc-title p { font-size: 10pt; }
.acc-sign { display: flex; justify-content: space-between; margin-block-start: 30px; font-size: 10pt; break-inside: avoid; } .acc-sign span { min-width: 28%; padding-block-end: 44px; text-align: center; }
.acc-foot { margin-block-start: 10px; font-size: 9pt; }
.sheet { width: 100%; border-collapse: collapse; font-size: 10pt; } .sheet td, .sheet th { padding: 3px 6px; border-block-end: 1px solid #ccc; text-align: start; font-weight: 400; }
.sheet thead th { background: #eee; border-block: 1px solid #777; font-weight: 700; } .sheet .n { text-align: end; } .sheet tr { break-inside: avoid; } .sheet a { color: inherit; text-decoration: none; }
.sheet .head td, .sheet .sum td, .sheet .total td { font-weight: 700; } .sheet .sum td { border-block-start: 1px solid #555; } .sheet .total td { border-block: 1px solid #000; border-block-end: 3px double #000; background: #f3f3f3; }
.sheet .d1 td:first-child { padding-inline-start: 20px; } .sheet .d2 td:first-child { padding-inline-start: 36px; }
.sheet .mid { text-align: center; } .sheet.boxed td, .sheet.boxed th { border: 1px solid #999; } .print h2 { margin-block: 12px 6px; }
.acc-two { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; align-items: start; }
.print .print-table { font-size: 8.8pt; } .print-table .n { text-align: end; }`;
const signatures = (...names) => h('div', { class: 'acc-sign' }, names.map(n => h('span', n)));

export async function printEntry(e, kind) {
  const cols = [{ label: 'ردیف', type: 'num' }, { label: 'کد' }, { label: 'حساب' }, { label: 'شرح' }, { label: 'بدهکار', type: 'money' }, { label: 'بستانکار', type: 'money' }];
  const total = e.lines.reduce((s, l) => s + l.debit, 0);
  const rows = e.lines.map((l, i) => [i + 1, l.code, [l.account_name, l.party_name].filter(Boolean).join('، '), l.description, l.debit || null, l.credit || null]);
  return printHTML({
    title: `سند حسابداری ${e.number}`, paper: 'a4', css,
    body: h('div', printHeader(await letterhead(e.branch_id)), h('div', { class: 'acc-title' }, h('h1', 'سند حسابداری')),
      h('div', { class: 'acc-meta' }, h('span', `شماره سند: ${e.number}`), h('span', `تاریخ: ${fmt.date(e.entry_date)}`), h('span', `نوع: ${kind}`), e.branch_name && h('span', `شعبه: ${e.branch_name}`)),
      h('div', { class: 'acc-meta' }, h('span', `شرح: ${e.description}`), h('span', `مبالغ به ${moneyUnit()}`)),
      plainTable(cols, rows, ['', '', 'جمع', amountInWords(total), total, total]),
      signatures(`تنظیم‌کننده: ${e.username}`, 'حسابدار', 'مدیر')),
  });
}

/** One statement on A4: header of the shop or of one branch, title, period line, body node, note, signatures. */
export const printStatement = async ({ title, sub, body, note, landscape, branch }) => printHTML({
  title, paper: 'a4', landscape, css,
  body: h('div', printHeader(await letterhead(branch)), h('div', { class: 'acc-title' }, h('h1', title), h('p', sub), h('p', `مبالغ به ${moneyUnit()}`)), body,
    note && h('p', { class: 'acc-foot' }, note), signatures('تهیه‌کننده', 'حسابدار', 'مدیر'),
    h('p', { class: 'acc-foot' }, `تاریخ چاپ: ${fmt.date(jalali.today())}، چاپ‌کننده: ${state.user?.full_name ?? ''}`)),
});
