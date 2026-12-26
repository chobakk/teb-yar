// Installments: who owes what and when, taking payments, reminders.
import { h, api, can, fmt, state, jalali, go, button, badge, field, modal, toast, newRequestId, checkbox, moneyInput, dateInput, textInput, textArea, filterBar, dataTable, pageHead, statTile, paymentEditor, latin } from '../ui.js';
import { METHOD, link, voidDoc, printMoney } from '../print/treasury.js';

const status = r => r.status === 'paid' ? badge('پرداخت‌شده', 'ok') : r.days_late > 0 ? badge(`${fmt.num(r.days_late)} روز دیرکرد`, 'bad') : r.due_date === jalali.today() ? badge('امروز', 'warn') : r.paid ? badge('بخشی پرداخت‌شده', 'info') : badge('سررسید نشده', 'muted');
const saleLink = (id, number) => can('sales.view') ? link(`#/sales/${id}`, `فاکتور ${number}`) : `فاکتور ${number}`;

/** Takes one payment for one or more installments of a customer. Amount and late fee of each can be changed. */
export function payDialog(rows, done) {
  const requestId = newRequestId(), date = dateInput({ value: jalali.today() }), note = textInput(), pay = paymentEditor({ direction: 'in' }), sum = h('strong');
  const lines = rows.map(r => ({ r, amount: moneyInput({ value: r.remaining, 'aria-label': `مبلغ قسط ${r.seq}` }), fee: moneyInput({ value: r.suggested_fee || null, placeholder: '0', 'aria-label': `جریمهٔ قسط ${r.seq}` }) }));
  const total = () => lines.reduce((s, l) => s + (l.amount.value ?? 0) + (l.fee.value ?? 0), 0);
  const paint = () => { sum.textContent = fmt.money(total(), { unit: true }); pay.total = total(); };
  const table = h('div', { class: 'table-wrap' }, h('table', { class: 'data lines' }, h('thead', h('tr', ['قسط', 'سررسید', 'مانده', 'مبلغ دریافتی', 'جریمهٔ دیرکرد'].map(x => h('th', x)))), h('tbody', lines.map(l => h('tr', h('td', `${l.r.seq} از ${l.r.of_count}، فاکتور ${l.r.sale_number}`), h('td', { class: 'n' }, fmt.date(l.r.due_date), l.r.days_late ? h('div', { class: 'neg' }, `${fmt.num(l.r.days_late)} روز گذشته`) : null), h('td', { class: 'n' }, fmt.money(l.r.remaining)), h('td', { style: { minWidth: '130px' } }, l.amount), h('td', { style: { minWidth: '120px' } }, l.fee))))));
  table.addEventListener('input', paint);
  const dateField = field('تاریخ', date, { required: true });
  const box = modal({ title: `دریافت قسط از ${rows[0].customer_name}`, width: 860, body: h('div', { class: 'stack' }, table,
    lines.some(l => l.r.suggested_fee) && h('div', { class: 'toolbar' }, button('بخشیدن جریمه', { ghost: true, onclick: () => { for (const l of lines) l.fee.value = null; paint(); } }), h('span', { class: 'hint' }, 'جریمه را می‌توانید کم یا زیاد کنید.')),
    h('p', 'جمع دریافتی: ', sum), pay, h('div', { class: 'form' }, dateField, field('توضیح', note))),
  actions: [{ label: 'ثبت دریافت', primary: true, run: close => save(close) }, { label: 'ثبت و چاپ رسید', icon: 'print', run: close => save(close, true) }, { label: 'انصراف' }] });
  paint();
  async function save(close, print) {
    const over = lines.find(l => (l.amount.value ?? 0) > l.r.remaining);
    if (over) { toast(`مبلغ قسط ${over.r.seq} از ماندهٔ آن بیشتر است.`, 'error'); return over.amount.focus(); }
    dateField.error(!date.value || date.value > jalali.today() ? 'تاریخ را درست وارد کنید؛ تاریخ آینده پذیرفته نیست.' : null);
    if (!total()) { toast('مبلغی وارد نشده است.', 'error'); return lines[0].amount.focus(); }
    if (!pay.validate() || !date.value || date.value > jalali.today()) return;
    const items = lines.map(l => ({ id: l.r.id, amount: l.amount.value ?? 0, late_fee: l.fee.value ?? 0 })).filter(i => i.amount + i.late_fee > 0);
    const r = await api.post('/api/installments/pay', { doc_date: date.value, description: note.value.trim(), items, parts: pay.value }, { requestId });
    close(); toast('دریافت قسط ثبت شد.');
    if (print) await printMoney('receipt', await Promise.all(r.ids.map(i => api.get(`/api/receipts/${i}`))));
    done();
  }
  return box;
}

function reminder(r) {
  const late = r.days_late > 0;
  const text = textArea({ rows: 6, value: `${r.customer_name} عزیز، سلام.\n${late ? `قسط ${r.seq} فاکتور ${r.sale_number} به مبلغ ${fmt.money(r.remaining, { unit: true })} در تاریخ ${fmt.date(r.due_date)} سررسید شده و هنوز پرداخت نشده است.` : `یادآوری: سررسید قسط ${r.seq} فاکتور ${r.sale_number} به مبلغ ${fmt.money(r.remaining, { unit: true })} تاریخ ${fmt.date(r.due_date)} است.`}\n${[state.settings.shop_name, state.settings.shop_phone].filter(Boolean).join('، ')}` });
  const phone = latin(r.phone).replace(/\D/g, ''), world = phone.replace(/^0098|^0/, '').replace(/^(?!98)/, '98');
  const send = (label, href) => h('a', { class: 'btn', target: '_blank', rel: 'noopener', onclick: e => { e.currentTarget.href = href(encodeURIComponent(text.value)); }, href: '#' }, label);
  modal({ title: 'یادآوری قسط', width: 480, body: h('div', { class: 'stack' }, field('متن پیام', text), phone ? h('p', { class: 'hint' }, 'تلفن مشتری: ', h('span', { class: 'ltr' }, phone)) : h('p', { class: 'hint' }, 'برای این مشتری شماره تلفنی ثبت نشده است؛ متن را کپی کنید.'),
    h('div', { class: 'toolbar' }, button('کپی متن', { icon: 'copy', primary: true, run: async () => { await navigator.clipboard.writeText(text.value); toast('متن کپی شد.'); } }), phone && send('واتساپ', t => `https://wa.me/${world}?text=${t}`), phone && send('پیامک', t => `sms:+${world}?body=${t}`))) });
}

async function overview(el, query) {
  const stats = h('div', { class: 'stats' }), chosen = new Map();
  const loadStats = async () => {
    const s = await api.get('/api/installments/summary'), tile = (label, key, tone) => statTile({ label, value: fmt.money(s[key], { unit: true }), sub: `${fmt.num(s[`${key}_n`] ?? s.n)} قسط`, tone: s[key] ? tone : '' });
    stats.replaceChildren(tile('سررسید گذشته', 'overdue', 'bad'), tile('سررسید امروز', 'today', 'warn'), tile(`تا ${fmt.num(s.soon_days)} روز آینده`, 'soon'), tile('همهٔ اقساط باز', 'remaining'));
  };
  const reload = () => { chosen.clear(); paintPay(); loadStats(); return table.reload({ keepPage: true }); };
  const payText = h('span'), payBtn = button(payText, { primary: true, icon: 'money', onclick: () => payDialog([...chosen.values()], reload) });
  const paintPay = () => { payBtn.hidden = !chosen.size; payText.textContent = `دریافت ${fmt.num(chosen.size)} قسط انتخاب‌شده، ${fmt.money([...chosen.values()].reduce((s, r) => s + r.remaining, 0), { unit: true })}`; };
  const pick = r => {
    if (r.status !== 'open') return '';
    const b = checkbox('', { checked: chosen.has(r.id), 'aria-label': `انتخاب قسط ${r.seq} ${r.customer_name}`, onchange: () => {
      const other = [...chosen.values()].find(x => x.customer_id !== r.customer_id);
      if (b.checked && other) { b.checked = false; return toast(`اقساط ${other.customer_name} انتخاب شده است. در هر دریافت فقط اقساط یک مشتری ثبت می‌شود.`, 'info'); }
      b.checked ? chosen.set(r.id, r) : chosen.delete(r.id); paintPay();
    } });
    return b;
  };
  const only = { customer_id: query.customer_id, sale_id: query.sale_id };
  let filter = {};
  const bar = filterBar([{ name: 'status', label: 'نمایش', type: 'select', value: query.status ?? 'open', placeholder: 'همه', options: [{ value: 'open', label: 'همهٔ اقساط باز' }, { value: 'overdue', label: 'سررسید گذشته' }, { value: 'today', label: 'سررسید امروز' }, { value: 'upcoming', label: 'سررسید آینده' }, { value: 'paid', label: 'پرداخت‌شده' }] }, { name: 'range', label: 'سررسید', type: 'daterange', value: 'all' }, { name: 'q', label: 'جستجو', value: query.q, placeholder: 'نام، تلفن یا فاکتور' }], v => { const { range, ...x } = v; filter = { ...x, status: x.status ?? 'all', ...range }; chosen.clear(); paintPay(); table.reload(); });
  filter = { status: bar.values().status, q: bar.values().q };
  const table = dataTable({
    title: 'اقساط', toolbar: [payBtn], onrow: r => go(`#/installments/sale/${r.sale_id}`), empty: 'قسطی با این مشخصات نیست.',
    columns: [{ key: 'pick', label: '', render: pick, width: 40 }, { key: 'customer_name', label: 'مشتری', sortable: true }, { key: 'phone', label: 'تلفن', render: r => h('span', { class: 'ltr' }, r.phone) }, { key: 'sale_number', label: 'فاکتور' }, { key: 'seq', label: 'قسط', render: r => `${r.seq} از ${r.of_count}` }, { key: 'due_date', label: 'سررسید', type: 'date', sortable: true }, { key: 'state', label: 'وضعیت', type: 'badge', render: status }, { key: 'amount', label: 'مبلغ قسط', type: 'money', sum: true, sortable: true }, { key: 'remaining', label: 'مانده', type: 'money', sum: true, sortable: true }],
    load: p => api.get('/api/installments', { ...p, ...filter, ...only }),
    actions: [{ label: 'دریافت قسط', icon: 'money', show: r => r.status === 'open', run: r => { payDialog([r], reload); } }, { label: 'یادآوری به مشتری', icon: 'phone', show: r => r.status === 'open', run: r => reminder(r) }, { label: 'همهٔ اقساط این فاکتور', icon: 'calendar', run: r => go(`#/installments/sale/${r.sale_id}`) }],
  });
  await loadStats(); paintPay();
  el.append(pageHead('اقساط'), stats, only.customer_id || only.sale_id ? h('p', 'فقط اقساط یک مشتری یا فاکتور نشان داده می‌شود. ', link('#/installments', 'نمایش همه')) : '', bar, table);
}

async function schedule(el, id) {
  const r = await api.get(`/api/installments/sale/${id}`), first = r.rows[0], open = r.rows.filter(x => x.status === 'open'), reload = () => go(location.hash);
  const left = open.reduce((s, x) => s + x.remaining, 0);
  el.append(pageHead(`اقساط فاکتور ${r.sale.number}`, { sub: first.customer_name, actions: open.length ? [open.length > 1 && { label: 'تسویهٔ کامل', icon: 'check', run: () => { payDialog(open, reload); } }, { label: `دریافت قسط ${open[0].seq}`, icon: 'money', primary: true, run: () => { payDialog([open[0]], reload); } }].filter(Boolean) : [badge('تسویه شده', 'ok')] }),
    h('div', { class: 'stats' }, statTile({ label: 'مبلغ فاکتور', value: fmt.money(r.sale.total, { unit: true }) }), statTile({ label: 'ماندهٔ اقساط', value: fmt.money(left, { unit: true }) }), statTile({ label: 'قسط باز', value: `${fmt.num(open.length)} از ${fmt.num(r.rows.length)}` })),
    r.sale.remaining !== left ? h('p', { class: 'hint' }, `ماندهٔ خود فاکتور ${fmt.money(r.sale.remaining, { unit: true })} است و با جمع اقساط فرق دارد؛ برگشت کالا یا دریافت جداگانه می‌تواند دلیل آن باشد.`) : '',
    h('p', saleLink(id, r.sale.number), `، ${fmt.date(r.sale.doc_date)}`, first.phone ? h('span', '، تلفن ', h('span', { class: 'ltr' }, first.phone)) : ''),
    dataTable({ title: `برنامهٔ اقساط فاکتور ${r.sale.number}`, rows: r.rows, pageSize: 100, columns: [{ key: 'seq', label: 'قسط', type: 'num' }, { key: 'due_date', label: 'سررسید', type: 'date' }, { key: 'state', label: 'وضعیت', type: 'badge', render: status }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true }, { key: 'paid', label: 'پرداخت‌شده', type: 'money', sum: true }, { key: 'late_fee_paid', label: 'جریمهٔ دریافتی', type: 'money', sum: true }, { key: 'remaining', label: 'مانده', type: 'money', sum: true }],
      actions: [{ label: 'دریافت', icon: 'money', show: x => x.status === 'open', run: x => { payDialog([x], reload); } }, { label: 'یادآوری', icon: 'phone', show: x => x.status === 'open', run: x => reminder(x) }] }),
    dataTable({ title: 'دریافت‌های این اقساط', rows: r.payments, pageSize: 100, empty: 'هنوز قسطی دریافت نشده است.', columns: [{ key: 'number', label: 'شمارهٔ دریافت', render: x => can('treasury.view') ? link(`#/receipts/${x.receipt_id}`, String(x.number)) : x.number }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'seq', label: 'قسط', type: 'num' }, { key: 'method', label: 'روش', render: x => METHOD[x.method] }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true }, { key: 'late_fee', label: 'جریمه', type: 'money', sum: true }],
      actions: [can('treasury.edit') && { label: 'برگرداندن این دریافت', icon: 'undo', danger: true, run: async x => { if (await voidDoc(`/api/installments/payments/${x.receipt_id}`, `دریافت شماره ${x.number} باطل شود؟ همهٔ قسط‌هایی که با آن پرداخت شده‌اند دوباره باز می‌شوند.`)) reload(); } }] }));
}

export default {
  title: 'اقساط',
  async render(el, { id, path, query }) { await (id === 'sale' && path[1] ? schedule(el, path[1]) : overview(el, query)); },
};
