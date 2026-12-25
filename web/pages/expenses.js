// Expenses, other income, their categories and the yearly table.
import { h, api, can, fmt, jalali, button, badge, card, modal, toast, confirmBox, newRequestId, clearLookups, lookup, form, filterBar, dataTable, pageHead, emptyState, tabs, select, checkbox, moneyInput, dateInput, attachmentsBox, historyBox, barChart } from '../ui.js';
import { kv, link, fundOptions, splitFund, voidDoc } from '../print/treasury.js';

const WORDS = { expense: { name: 'هزینه', one: 'هزینه‌ای', list: 'هزینه‌ها', add: 'ثبت هزینه' }, income: { name: 'درآمد', one: 'درآمدی', list: 'درآمدهای دیگر', add: 'ثبت درآمد' } };
const path = kind => `/api/${kind}s`;
const notFuture = v => v > jalali.today() ? 'تاریخ آینده پذیرفته نیست.' : null;

async function expenseForm(kind, d, done) {
  const requestId = newRequestId(), w = WORDS[kind];
  const [cats, funds, branches] = await Promise.all([api.get('/api/expense-categories', { kind }), fundOptions(), lookup('branches')]);
  const warn = h('p', { class: 'form-error', role: 'status', hidden: true });
  const f = form([
    { name: 'category_id', label: 'دسته', type: 'select', required: true, placeholder: d ? undefined : 'انتخاب کنید', options: cats.filter(c => c.active || c.id === d?.category_id), value: d?.category_id }, { name: 'amount', label: 'مبلغ', type: 'money', required: true, value: d?.amount },
    { name: 'fund', label: kind === 'expense' ? 'پرداخت از' : 'واریز به', type: 'select', required: true, options: funds, value: d ? `${d.fund_type}:${d.fund_id}` : undefined }, { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: d?.doc_date ?? jalali.today(), validate: notFuture },
    { name: 'tracking_no', label: 'شمارهٔ پیگیری', value: d?.tracking_no, dir: 'ltr', onchange: async e => {
      const found = await api.get('/api/treasury/tracking', { tracking_no: e.target.value, kind: d && kind, id: d?.id }).catch(() => []);
      warn.hidden = !found.length; warn.textContent = found.length ? `این شماره پیگیری قبلاً برای سندی به مبلغ ${fmt.money(found[0].amount, { unit: true })} در ${fmt.date(found[0].doc_date)} ثبت شده است.` : '';
    } },
    { name: 'branch_id', label: 'شعبه', type: 'select', required: true, options: branches, value: d?.branch_id, visible: () => branches.length > 1 },
    { name: 'description', label: 'شرح', value: d?.description, span: 'full' }, d && { name: 'reason', label: 'دلیل ویرایش', required: true, span: 'full' },
  ]);
  modal({ title: d ? `ویرایش ${w.name} شماره ${d.number}` : w.add, width: 620, body: [f, warn], actions: [{ label: 'ذخیره', primary: true, run: async close => {
    if (!f.validate()) return;
    const { fund, ...v } = f.values(), body = { ...v, ...splitFund(fund), version: d?.version };
    const r = await (d ? api.put(`${path(kind)}/${d.id}`, body, { requestId }) : api.post(path(kind), body, { requestId }));
    close(); toast(`${w.name} ذخیره شد.`); done(r.id);
  } }, { label: 'انصراف' }] });
}

async function detail(kind, id, changed) {
  const w = WORDS[kind], d = await api.get(`${path(kind)}/${id}`), edit = d.status === 'posted' && can('expenses.edit');
  modal({ title: `${w.name} شماره ${d.number}`, width: 640, body: h('div', { class: 'stack' },
    kv([['وضعیت', d.status === 'void' && badge('باطل', 'bad')], ['دسته', d.category_name], ['مبلغ', h('strong', fmt.money(d.amount, { unit: true }))], [kind === 'expense' ? 'پرداخت از' : 'واریز به', d.fund_name], ['تاریخ', fmt.dateLong(d.doc_date)], ['شمارهٔ پیگیری', d.tracking_no], ['شرح', d.description], ['شعبه', d.branch_name], ['ثبت‌کننده', `${d.user_name}، ${fmt.dateTime(d.created_at)}`], ['سند حسابداری', d.journals.length && can('accounting.view') ? d.journals.map(j => link(`#/journal/${j.id}`, `سند ${j.number}`)) : null]]),
    card('پیوست‌ها', attachmentsBox(kind, id, { readonly: !can('expenses.edit') })), card('تاریخچه', historyBox(kind, id))),
  actions: [edit && { label: 'ویرایش', icon: 'edit', run: async close => { close(); await expenseForm(kind, d, changed); } }, edit && { label: 'ابطال', icon: 'ban', danger: true, run: async close => { if (await voidDoc(`${path(kind)}/${id}`, `${w.name} شماره ${d.number} باطل شود؟`)) { close(); changed(); } } }, { label: 'بستن' }].filter(Boolean) });
}

/** Last month's expenses as a list to tick, with amounts that can be changed, saved for this month. */
async function copyMonth(done) {
  const requestId = newRequestId(), before = jalali.fromISO(jalali.addMonths(jalali.today(), -1)), [from, to] = jalali.monthRange(before.jy, before.jm);
  const { rows } = await api.get(path('expense'), { from, to, limit: 500 });
  if (!rows.length) return toast(`در ${jalali.monthName(before.jm)} هزینه‌ای ثبت نشده است.`, 'info');
  const lines = [...rows].reverse().map(r => {
    const next = jalali.addMonths(r.doc_date, 1);
    return { r, on: checkbox('', { checked: true, 'aria-label': `انتخاب ${r.category_name}` }), amount: moneyInput({ value: r.amount, 'aria-label': 'مبلغ' }), date: dateInput({ value: next > jalali.today() ? jalali.today() : next, 'aria-label': 'تاریخ' }) };
  });
  const sum = h('strong'), paint = () => { sum.textContent = fmt.money(lines.filter(l => l.on.checked).reduce((s, l) => s + (l.amount.value ?? 0), 0), { unit: true }); };
  const body = h('div', { class: 'stack', onchange: paint, oninput: paint }, h('p', `هزینه‌های ${jalali.monthName(before.jm)} در این ماه تکرار می‌شود. ردیف‌هایی را که لازم نیست بردارید و مبلغ‌ها را درست کنید.`),
    h('div', { class: 'table-wrap' }, h('table', { class: 'data lines' }, h('thead', h('tr', ['', 'دسته', 'شرح', 'پرداخت از', 'تاریخ', 'مبلغ'].map(x => h('th', x)))), h('tbody', lines.map(l => h('tr', h('td', l.on), h('td', l.r.category_name), h('td', l.r.description), h('td', l.r.fund_name), h('td', { style: { minWidth: '140px' } }, l.date), h('td', { style: { minWidth: '140px' } }, l.amount)))))),
    h('p', 'جمع: ', sum));
  paint();
  modal({ title: 'کپی هزینه‌های ماه قبل', width: 860, body, actions: [{ label: 'ثبت هزینه‌ها', primary: true, run: async close => {
    const items = lines.filter(l => l.on.checked).map(l => ({ doc_date: l.date.value, category_id: l.r.category_id, amount: l.amount.value, fund_type: l.r.fund_type, fund_id: l.r.fund_id, description: l.r.description, branch_id: l.r.branch_id }));
    if (!items.length) return toast('ردیفی انتخاب نشده است.', 'error');
    const r = await api.post(path('expense'), { items }, { requestId });
    close(); toast(`${fmt.num(r.ids.length)} هزینه ثبت شد.`); done();
  } }, { label: 'انصراف' }] });
}

async function list(box, kind, query) {
  const w = WORDS[kind], read = ({ range, fund, ...v }) => ({ ...v, ...range, ...splitFund(fund) });
  let filter = {};
  const bar = filterBar([{ name: 'range', label: 'تاریخ', type: 'daterange', value: 'month' }, { name: 'category_id', label: 'دسته', type: 'select', options: await api.get('/api/expense-categories', { kind }), value: Number(query.category_id) || undefined }, { name: 'fund', label: 'صندوق یا بانک', type: 'select', options: await fundOptions() }, { name: 'q', label: 'جستجو', placeholder: 'شرح، شماره، پیگیری' }, { name: 'status', label: 'وضعیت', type: 'select', placeholder: 'ثبت‌شده', options: [{ value: 'void', label: 'باطل‌شده' }, { value: 'all', label: 'همه' }] }], v => { filter = read(v); table.reload(); });
  filter = read(bar.values());
  const reload = () => table.reload({ keepPage: true });
  const table = dataTable({
    title: w.list, onrow: r => detail(kind, r.id, reload), rowClass: r => r.status === 'void' ? 'muted' : '',
    toolbar: can('expenses.edit') ? [button(w.add, { icon: 'plus', primary: true, run: () => expenseForm(kind, null, () => table.reload()) }), kind === 'expense' && button('کپی هزینه‌های ماه قبل', { icon: 'copy', run: () => copyMonth(() => table.reload()) })].filter(Boolean) : [],
    columns: [{ key: 'number', label: 'شماره', type: 'num', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'category_name', label: 'دسته', sortable: true }, { key: 'description', label: 'شرح' }, { key: 'fund_name', label: kind === 'expense' ? 'پرداخت از' : 'واریز به' }, { key: 'tracking_no', label: 'پیگیری' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: { posted: ['ثبت‌شده', 'ok'], void: ['باطل', 'bad'] } }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true, sortable: true }],
    load: p => api.get(path(kind), { ...p, ...filter }), empty: emptyState(`در این بازه ${w.one} ثبت نشده است.`),
    actions: can('expenses.edit') ? [{ label: 'ویرایش', icon: 'edit', show: r => r.status === 'posted', run: r => expenseForm(kind, r, reload) }, { label: 'ابطال', icon: 'ban', danger: true, show: r => r.status === 'posted', run: async r => { if (await voidDoc(`${path(kind)}/${r.id}`, `${w.name} ${r.category_name} به مبلغ ${fmt.money(r.amount, { unit: true })} باطل شود؟`)) reload(); } }] : [],
  });
  box.append(bar, table);
}

async function categoryForm(c, done) {
  const requestId = newRequestId(), accounts = can('accounting.view') || c ? (await lookup('accounts')).filter(a => a.level === 3 && !['cogs', 'inv_variance'].includes(a.sys_key)) : [];
  const of = kind => accounts.filter(a => a.type === (kind === 'income' ? 'revenue' : 'expense')).map(a => ({ value: a.id, label: `${a.code} ${a.name}` }));
  const account = select(of(c?.kind), { placeholder: 'ساخت حساب تازه با همین نام', value: c?.account_id });
  const f = form([{ name: 'kind', label: 'نوع', type: 'select', required: true, disabled: !!c, value: c?.kind, options: [{ value: 'expense', label: 'هزینه' }, { value: 'income', label: 'درآمد' }], onchange: e => { account.value = null; account.setOptions(of(e.target.value)); } }, { name: 'name', label: 'نام دسته', required: true, value: c?.name }, { name: 'account_id', label: 'حساب در دفتر', type: 'custom', input: account, span: 'full', hint: 'معمولاً لازم نیست چیزی انتخاب کنید.' }, c && { name: 'active', label: 'فعال', type: 'checkbox', value: !!c.active }]);
  modal({ title: c ? `ویرایش «${c.name}»` : 'دستهٔ تازه', width: 520, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
    if (!f.validate()) return;
    await (c ? api.put(`/api/expense-categories/${c.id}`, f.values(), { requestId }) : api.post('/api/expense-categories', f.values(), { requestId }));
    clearLookups(); close(); toast('دسته ذخیره شد.'); done();
  } }, { label: 'انصراف' }] });
}

function categories(box) {
  const table = dataTable({
    exportName: 'دسته‌های هزینه و درآمد', toolbar: can('expenses.edit') ? [button('دستهٔ تازه', { icon: 'plus', primary: true, run: () => categoryForm(null, () => table.reload()) })] : [], rowClass: r => r.active ? '' : 'muted',
    columns: [{ key: 'name', label: 'نام' }, { key: 'kind', label: 'نوع', type: 'badge', tones: { expense: ['هزینه', 'warn'], income: ['درآمد', 'ok'] } }, { key: 'account_name', label: 'حساب در دفتر', render: r => `${r.account_code} ${r.account_name}` }, { key: 'used', label: 'تعداد سند', type: 'num' }, { key: 'active', label: 'وضعیت', type: 'badge', tones: { 1: ['فعال', 'ok'], 0: ['غیرفعال', 'muted'] } }],
    load: () => api.get('/api/expense-categories'),
    actions: can('expenses.edit') ? [{ label: 'ویرایش', icon: 'edit', run: r => categoryForm(r, () => table.reload()) }, { label: 'حذف', icon: 'trash', danger: true, show: r => r.active, run: async r => {
      if (!await confirmBox(`دستهٔ «${r.name}» حذف شود؟${r.used ? ' چون سند دارد فقط غیرفعال می‌شود.' : ''}`, { danger: true, okLabel: 'حذف' })) return;
      await api.del(`/api/expense-categories/${r.id}`); clearLookups(); table.reload();
    } }] : [],
  });
  box.append(table);
}

function yearly(box) {
  const thisYear = jalali.fromISO(jalali.today()).jy, out = h('div', { class: 'stack' });
  const kind = select([{ value: 'expense', label: 'هزینه‌ها' }, { value: 'income', label: 'درآمدهای دیگر' }], { 'aria-label': 'نوع' }), year = select(Array.from({ length: 6 }, (_, i) => ({ value: thisYear - i, label: String(thisYear - i) })), { 'aria-label': 'سال' });
  const draw = async () => {
    const r = await api.get(`${path(kind.value)}/report`, { year: year.value }), months = r.months.map((_, i) => jalali.monthName(i + 1));
    if (!r.rows.length) return out.replaceChildren(emptyState('در این سال چیزی ثبت نشده است.'));
    out.replaceChildren(card('جمع هر ماه', barChart({ labels: months, series: [{ name: kind.option.label, values: r.months }], format: v => fmt.money(v), height: 220 })),
      dataTable({ title: `${kind.option.label} به تفکیک دسته و ماه، ${year.value}`, landscape: true, rows: r.rows.map(x => ({ name: x.name, total: x.total, ...Object.fromEntries(x.months.map((v, i) => [`m${i}`, v])) })), pageSize: 100,
        columns: [{ key: 'name', label: 'دسته' }, ...months.map((label, i) => ({ key: `m${i}`, label, type: 'money', sum: true, render: x => x[`m${i}`] ? fmt.money(x[`m${i}`]) : '' })), { key: 'total', label: 'جمع سال', type: 'money', sum: true }] }));
  };
  for (const s of [kind, year]) { s.style.width = 'auto'; s.addEventListener('change', draw); }
  box.append(h('div', { class: 'toolbar', style: { marginBlockEnd: '12px' } }, kind, year), out);
  return draw();
}

export default {
  title: 'هزینه و درآمد',
  async render(el, { id, query }) {
    const t = tabs([{ key: 'expense', label: 'هزینه‌ها', render: box => list(box, 'expense', query) }, { key: 'income', label: 'درآمدهای دیگر', render: box => list(box, 'income', query) }, { key: 'report', label: 'گزارش سالانه', render: yearly }, { key: 'categories', label: 'دسته‌ها', render: categories }], { value: query.tab ?? (query.kind === 'income' ? 'income' : 'expense') });
    el.append(pageHead('هزینه و درآمد'), t);
    if (id) await detail(query.kind === 'income' ? 'income' : 'expense', Number(id), () => t.refresh());
  },
};
