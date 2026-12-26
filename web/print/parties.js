// A4 statement of a customer or supplier. s: the answer of /statement, rows: the rows to print.
import { h, fmt, jalali, moneyUnit, amountInWords, plainTable, letterhead, printHeader, printHTML } from '../ui.js';

const who = n => n > 0 ? 'بدهکار' : n < 0 ? 'بستانکار' : 'تسویه';

export async function printStatement(k, s, rows, balanceKey) {
  const p = s.party, period = s.from || s.to ? `${s.from ? `از ${fmt.date(s.from)} ` : ''}تا ${fmt.date(s.to || jalali.today())}` : `تا ${fmt.date(jalali.today())}`;
  const line = (...parts) => parts.filter(Boolean).join('  |  ');
  const columns = [{ label: 'ردیف', type: 'num' }, { label: 'تاریخ', type: 'date' }, { label: 'سند' }, { label: 'شرح' }, { label: 'بدهکار', type: 'money' }, { label: 'بستانکار', type: 'money' }, { label: 'مانده', type: 'money' }, { label: 'تشخیص' }];
  const body = [['', s.from || null, 'مانده قبل', '', null, null, Math.abs(s.opening), who(s.opening)],
    ...rows.map((r, i) => [i + 1, r.doc_date, `${r.doc_title} ${r.doc_number}`, r.description, r.debit || null, r.credit || null, Math.abs(r[balanceKey]), who(r[balanceKey])])];
  const sum = key => rows.reduce((n, r) => n + r[key], 0);
  return printHTML({ title: `صورت‌حساب ${p.name}`, paper: 'a4', css: '.statement p { margin-block: 3px; } .statement .closing { margin-block: 10px; padding: 6px 10px; border: 1px solid #000; font-weight: 700; } .statement h2 { margin-block: 12px 4px; } .signs { display: flex; justify-content: space-around; margin-block-start: 34px; break-inside: avoid; }',
    body: h('div', { class: 'statement' }, printHeader(await letterhead()), h('h1', `صورت‌حساب ${k.one}`),
      h('p', h('strong', p.name), `  (کد ${p.code})`), h('p', line(p.phone && `تلفن: ${p.phone}`, p.national_id && `کد/شناسه ملی: ${p.national_id}`, p.economic_code && `کد اقتصادی: ${p.economic_code}`)), p.address && h('p', p.address),
      h('p', `دوره: ${period}  |  مبالغ به ${moneyUnit()}`),
      plainTable(columns, body, ['', '', 'جمع دوره', '', sum('debit'), sum('credit'), Math.abs(s.closing), who(s.closing)]),
      h('p', { class: 'closing' }, s.closing ? `مانده پایان دوره: ${fmt.money(Math.abs(s.closing), { unit: true })} ${who(s.closing)} (${amountInWords(Math.abs(s.closing))})` : 'حساب در پایان دوره تسویه است.'),
      s.checks?.length > 0 && [h('h2', 'چک‌های وصول‌نشده'), plainTable([{ label: 'شماره چک' }, { label: 'سررسید', type: 'date' }, { label: 'بانک' }, { label: 'مبلغ', type: 'money' }], s.checks.map(c => [c.number, c.due_date, c.bank_name, c.amount]))],
      s.installments?.length > 0 && [h('h2', 'قسط‌های پرداخت‌نشده'), plainTable([{ label: 'فاکتور' }, { label: 'قسط', type: 'num' }, { label: 'سررسید', type: 'date' }, { label: 'مبلغ', type: 'money' }], s.installments.map(i => [i.sale_number, i.seq, i.due_date, i.remaining]))],
      h('div', { class: 'signs' }, h('span', 'مهر و امضای فروشگاه'), h('span', `امضای ${k.one}`))) });
}
