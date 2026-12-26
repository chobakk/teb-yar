// The month report as text, as a sheet and on paper. Used by the page too, so all three say the same.
import { h, fmt, moneyUnit, printHTML, letterhead, printHeader, plainTable } from '../ui.js';

const MINUS = new Set(['discount', 'returns', 'cogs', 'variance', 'expense', 'loss']); // sections that lower the profit
const money = v => fmt.money(v, { unit: true });

/** The answer in one sentence, as nodes. */
export function monthStory(m) {
  const f = m.figures, b = (v, tone) => h('b', { class: tone }, money(v)), when = m.running ? `از اول ${m.label} تا امروز ` : `در ${m.label} `;
  const spent = f.spent ? [b(f.spent), ' هزینه کردید'] : ['هزینه‌ای ثبت نشد'], other = f.income ? [' و ', b(f.income), ' درآمد دیگر داشتید'] : [];
  const end = f.profit > 0 ? [' و در نهایت ', b(f.profit, 'good'), ' سود کردید.'] : f.profit < 0 ? [' و در نهایت ', b(-f.profit, 'bad'), ' زیان کردید.'] : [' و در نهایت نه سود کردید و نه زیان.'];
  if (!f.sales && !f.cost) return !f.spent && !f.income ? [when, 'چیزی ثبت نشده است.'] : [when, 'فروشی ثبت نشد، ', spent, other, end];
  return [when, b(f.sales), ' فروختید، ', b(f.cost), ' آن بهای خرید همان کالاها بود، ', spent, other, end];
}

// Why cash moved by another amount than the profit: [when the effect lowered cash, when it raised it].
const FACTORS = {
  receivables: ['از فروش‌ها هنوز نقد نشده (نسیه یا چک)', 'از طلب‌های قبلی وصول شد'],
  stock: ['صرف پر کردن انبار شد', 'از کالای انبار فروخته شد که پولش قبلاً داده شده بود'],
  payables: ['بابت بدهی‌های قبلی به تأمین‌کنندگان پرداخت شد', 'از خریدها هنوز پرداخت نشده است'],
  tax: ['بابت مالیات خرید یا تسویه مالیات رفت', 'مالیات از مشتریان گرفته شد که هنوز باید پرداخت شود'],
  owner: ['را مالک برداشت کرد', 'را مالک به کسب‌وکار اضافه کرد'],
  other: ['صرف موارد دیگر شد', 'از موارد دیگر آمد'],
};
/** One sentence: why the change of cash is not the profit. */
export function cashStory(m) {
  const { change, factors } = m.cash, profit = m.figures.profit;
  if (change === profit) return 'تغییر پول نقد با سود این ماه برابر است.';
  // the two largest reasons, first the one that points the way cash differs from profit
  const up = change > profit, top = Object.entries(factors).filter(([, v]) => v).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1])).slice(0, 2).sort((a, b) => (b[1] > 0 === up) - (a[1] > 0 === up));
  const said = top.map(([k, v]) => `${money(Math.abs(v))} ${FACTORS[k][v > 0 ? 1 : 0]}`), against = top.length > 1 && top[0][1] > 0 !== top[1][1] > 0;
  return `پول صندوق و بانک ${change === 0 ? 'تغییری نکرد' : `${money(Math.abs(change))} ${change > 0 ? 'بیشتر' : 'کمتر'} شد`} ولی ${profit < 0 ? 'زیان' : 'سود'} ${money(Math.abs(profit))} است، چون ${said.join(against ? '؛ در مقابل، ' : ' و ')}.`;
}

/** Lines of the calculation with the sign a shopkeeper expects: «منهای تخفیف» with a positive amount. */
export const stepRows = m => m.steps.map(s => {
  const k = MINUS.has(s.key) ? -1 : 1, v = n => n * k || 0;
  return { ...s, op: s.total ? '=' : s.key === 'gross' ? '' : k < 0 ? '−' : '+', value: v(s.amount), previous: v(s.previous), last_year: v(s.last_year) };
});

const balanceRows = m => [['موجودی کالا به بهای خرید', m.balances.stock], ['صندوق', m.balances.cash], ['بانک', m.balances.bank], ['طلب از مشتریان', m.balances.customers_owe], ['بدهی به تأمین‌کنندگان', m.balances.suppliers_owed],
  ['چک‌های دریافتی وصول‌نشده', m.balances.checks_in], ['چک‌های پرداختی پاس‌نشده', m.balances.checks_out], ['طلب مشتریان از شما', m.balances.customers_credit], ['طلب شما از تأمین‌کنندگان', m.balances.suppliers_owe]].filter(([, v], i) => i < 5 || v);

/** The whole report as one table for Excel. */
export function monthSheetRows(m) {
  const columns = [{ label: 'بخش', type: 'text' }, { label: 'شرح', type: 'text' }, { label: m.label, type: 'money' }, { label: m.previous.label, type: 'money' }, { label: m.last_year.label, type: 'money' }];
  return { columns, rows: [
    ...stepRows(m).map(s => ['محاسبه سود', [s.op, s.label].filter(Boolean).join(' '), s.value, s.previous, s.last_year]),
    ...m.products.map(p => ['سود کالاها', p.label, p.profit, null, null]), ...m.customers.map(c => ['خرید مشتریان', c.label, c.net, null, null]),
    ...m.cash.items.flatMap(i => [i.money_in && ['پول دریافت‌شده', i.label, i.money_in, null, null], i.money_out && ['پول پرداخت‌شده', i.label, i.money_out, null, null]].filter(Boolean)),
    ...balanceRows(m).map(([label, v]) => [m.running ? 'وضعیت امروز' : 'وضعیت پایان ماه', label, v, null, null]),
  ] };
}

const CSS = `.month h1 { margin-block: 6px 2px; } .month .story { font-size: 12.5pt; line-height: 1.8; margin-block: 4px 6px; } .month .story b { white-space: nowrap; }
.month h2 { margin-block: 9px 3px; font-size: 11pt; break-after: avoid; } .month .pair { display: grid; grid-template-columns: 1fr 1fr; gap: 0 14px; align-items: start; } .month .total td { font-weight: 700; background: #eee; } .month .op { width: 18px; text-align: center; } .month .n { white-space: nowrap; }
.month { padding-inline: 1px; } .month .print-table { font-size: 8.5pt; } .month .print-table :is(td, th) { padding-block: 1.5px; } .month section { break-inside: avoid; } .month footer { margin-block-start: 10px; font-size: 8.5pt; color: #333; }`;

/** Prints the report on A4. */
export async function printMonth(m) {
  const text = label => ({ label, type: 'text' }), sum = label => ({ label, type: 'money' }), section = (title, ...body) => h('section', h('h2', title), body);
  const steps = stepRows(m), calc = plainTable([text(''), text('شرح'), sum(m.running ? 'تا امروز' : m.label), sum(m.previous.label), sum(m.last_year.label)], steps.map(s => [s.op, s.label, s.value, m.previous.empty ? null : s.previous, m.last_year.empty ? null : s.last_year]));
  steps.forEach((s, i) => { const row = calc.tBodies[0].rows[i]; row.cells[0].className = 'op'; if (s.total) row.className = 'total'; });
  const products = m.products.filter(p => p.profit > 0).slice(0, 5), customers = m.customers.slice(0, 5);
  return printHTML({ title: `گزارش ${m.label}`, paper: 'a4', css: CSS, body: h('div', { class: 'month' }, printHeader(await letterhead(m.branch_id)),
    h('h1', `گزارش ${m.label}${m.branch ? `، ${m.branch}` : ''}`), h('p', { class: 'print-note' }, `از ${fmt.date(m.from)} تا ${fmt.date(m.to)}، مبالغ جدول‌ها به ${moneyUnit()}`),
    h('p', { class: 'story' }, monthStory(m)),
    section('محاسبه سود', calc),
    h('div', { class: 'pair' },
      section('سودآورترین کالاها', plainTable([text('کالا'), { label: 'تعداد', type: 'qty' }, sum('سود')], products.map(p => [p.label, p.qty, p.profit]))),
      section('بهترین مشتریان', plainTable([text('مشتری'), sum('خرید')], customers.map(c => [c.label, c.net]))),
      section('پول دریافتی و پرداختی', plainTable([text('عنوان'), sum('دریافت'), sum('پرداخت')], m.cash.items.map(i => [i.label, i.money_in || null, i.money_out || null]), ['جمع', m.cash.in, m.cash.out])),
      section(m.running ? 'وضعیت امروز' : 'وضعیت پایان ماه', plainTable([text('عنوان'), sum('مبلغ')], balanceRows(m)))),
    h('p', { style: 'margin-block-start:8px' }, cashStory(m)),
    h('footer', `چاپ: ${fmt.dateTime(new Date().toLocaleString('sv'))}`)) });
}
