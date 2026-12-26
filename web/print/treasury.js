// Printed papers of the treasury pages, and the few labels and helpers those pages share.
import { h, fmt, api, lookup, amountInWords, moneyUnit, printHTML, letterhead, printHeader, plainTable, confirmBox, toast, state } from '../ui.js';

export const METHOD = { cash: 'نقدی', card: 'کارت‌خوان', transfer: 'انتقال بانکی', check: 'چک' };
export const PURPOSE = { party: 'تسویهٔ حساب', deposit: 'بیعانه / پیش‌پرداخت', other: 'سایر' };
/** Cheque state → [label, tone]; the words differ a little for received and issued cheques. */
export const CHECK_STATE = {
  in: { open: ['نزد صندوق', 'info'], deposited: ['در جریان وصول', 'info'], endorsed: ['خرج شده', 'muted'], cleared: ['وصول شد', 'ok'], bounced: ['برگشتی', 'bad'], returned: ['پس داده شد', 'muted'], void: ['باطل', 'muted'] },
  out: { open: ['پاس‌نشده', 'info'], cleared: ['پاس شد', 'ok'], bounced: ['برگشتی', 'bad'], returned: ['پس گرفته شد', 'muted'], revoked: ['ابطال شد', 'muted'], void: ['باطل', 'muted'] },
};

/** Label/value list; pairs without a value are left out. */
export const kv = pairs => h('dl', { class: 'kv' }, pairs.filter(p => p && p[1] !== null && p[1] !== undefined && p[1] !== '' && p[1] !== false).map(([k, v]) => [h('dt', k), h('dd', v)]));
export const link = (href, text) => h('a', { href }, text);

/** Cash boxes and bank accounts in one select; the value is 'cashbox:1' or 'bank:2'. */
export const fundOptions = async () => {
  const [c, b] = await Promise.all([lookup('cashboxes'), lookup('banks')]);
  return [...c.map(x => ({ value: `cashbox:${x.id}`, label: x.name })), ...b.map(x => ({ value: `bank:${x.id}`, label: x.name }))];
};
export const splitFund = (v, type = 'fund_type', id = 'fund_id') => { const [t, i] = (v ?? '').split(':'); return { [type]: t ?? '', [id]: Number(i) || null }; };

const SOURCES = { receipt: ['دریافت', '#/receipts/'], payment: ['پرداخت', '#/payments/'], expense: ['هزینه', '#/expenses/', '?kind=expense'], income: ['درآمد', '#/expenses/', '?kind=income'], check_event: ['چک', '#/checks/'],
  shift: ['اختلاف پایان شیفت', '#/shifts/'], shift_open: ['اختلاف شروع شیفت', '#/shifts/'], fund_transfer: ['انتقال وجه', '#/funds?tab=transfers&id='], fund_opening: ['موجودی اول'], opening: ['موجودی اول'] };
/** Link to the document behind a cash movement (needs source_type and link_id). */
export const sourceLink = r => { const [name, href, tail = ''] = SOURCES[r.source_type] ?? [r.source_type]; return href ? link(href + r.link_id + tail, name) : name; };

/** Asks for the reason and voids. Resolves to true when it is done. */
export async function voidDoc(path, text) {
  const ok = await confirmBox(text, { danger: true, reason: true, okLabel: 'ابطال' });
  if (!ok) return false;
  await api.post(`${path}/void`, ok);
  toast('سند باطل شد.');
  return true;
}

/** Prints the receipt of one or more documents of the same form (one per payment method). paper: a5, thermal80 or thermal58. */
export async function printMoney(kind, docs, paper = /^thermal/.test(state.settings.print_paper) ? state.settings.print_paper : 'a5') {
  const d = docs[0], total = docs.reduce((s, x) => s + x.amount, 0), title = kind === 'receipt' ? 'رسید دریافت وجه' : 'رسید پرداخت وجه', thermal = /^thermal/.test(paper);
  const who = d.party_name || d.account_name || 'مشتری متفرقه';
  const detail = x => x.check ? [`شماره ${x.check.number}`, x.check.bank_name || x.check.bank_account_name, `سررسید ${fmt.date(x.check.due_date)}`].filter(Boolean).join('، ') : [x.fund_name, x.tracking_no && `پیگیری ${x.tracking_no}`].filter(Boolean).join('، ');
  const invoices = [...new Set(docs.flatMap(x => (x.allocations ?? []).map(a => a.number)))].join('، ');
  const body = h('div', printHeader(await letterhead(d.branch_id)), h('h1', title),
    kv([['شماره', docs.map(x => x.number).join('، ')], ['تاریخ', fmt.date(d.doc_date)], [kind === 'receipt' ? 'دریافت از' : 'پرداخت به', who], ['بابت', d.description || PURPOSE[d.purpose]], ['فاکتور', invoices]]),
    thermal ? h('div', docs.map(x => h('p', `${METHOD[x.method]}: ${fmt.money(x.amount, { unit: true })}`, h('br'), detail(x))))
      : plainTable([{ label: 'روش' }, { label: 'مشخصات' }, { label: `مبلغ (${moneyUnit()})`, type: 'money' }], docs.map(x => [METHOD[x.method], detail(x), x.amount]), ['جمع', '', total]),
    h('p', h('strong', `مبلغ: ${fmt.money(total, { unit: true })}`)), h('p', `به حروف: ${amountInWords(total)}`),
    h('div', { class: 'signs' }, h('span', kind === 'receipt' ? 'امضای دریافت‌کننده' : 'امضای پرداخت‌کننده'), h('span', kind === 'receipt' ? 'امضای پرداخت‌کننده' : 'امضای دریافت‌کننده')));
  return printHTML({ title, body, paper, css: '.kv{margin-block:8px}.kv dt{color:#000}.print-table{margin-block:8px}.signs{display:flex;justify-content:space-around;margin-top:14mm}.thermal .signs{margin-top:8mm;font-size:8pt}' });
}

/** Statement of a cash box or bank account with its opening and closing balance. */
export async function printStatement(fund, r, rows, range) {
  const cols = [{ label: 'تاریخ', type: 'date' }, { label: 'شرح' }, { label: 'پیگیری' }, { label: 'ورود', type: 'money' }, { label: 'خروج', type: 'money' }, { label: 'مانده', type: 'money' }];
  const period = [range.from && `از ${fmt.date(range.from)}`, range.to && `تا ${fmt.date(range.to)}`].filter(Boolean).join(' ') || 'همه تاریخ‌ها';
  const body = h('div', printHeader(await letterhead(fund.branch_id)), h('h1', `صورت گردش «${fund.name}»`), h('p', { class: 'print-note' }, `${period}، مبالغ به ${moneyUnit()}`),
    plainTable(cols, [['', 'مانده از قبل', '', '', '', r.opening], ...rows.map(x => [x.doc_date, x.description, x.tracking_no, x.amount_in || null, x.amount_out || null, x.balance])], ['', 'جمع', '', r.sums.amount_in, r.sums.amount_out, r.closing]));
  return printHTML({ title: `صورت گردش ${fund.name}`, body, paper: 'a4' });
}
