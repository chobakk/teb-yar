// اسناد حسابداری: list, detail, manual entry. Also holds the small pieces the other accounting pages share.
import { h, api, go, fmt, can, norm, state, lookup, button, card, badge, pageHead, dataTable, filterBar, modal, confirmBox, toast, busy, field, picker, select, textInput, moneyInput, dateInput,
  moneyUnit, jalali, newRequestId, attachmentsBox, historyBox, enterNext } from '../ui.js';
import { printEntry } from '../print/accounting.js';

// ---------- shared with accounts, ledgers and statements ----------
export const KINDS = { normal: ['خودکار', 'muted'], manual: ['دستی', 'info'], adjust: ['اصلاحی', 'warn'], reversal: ['برگشتی', 'bad'], closing: ['بستن حساب', 'ok'], opening: ['افتتاحیه', 'ok'] };
const SOURCES = { sale: 'فاکتور فروش', sale_return: 'مرجوعی فروش', purchase: 'فاکتور خرید', purchase_return: 'برگشت از خرید', receipt: 'دریافت', payment: 'پرداخت', stock_document: 'سند انبار', stock_count: 'انبارگردانی',
  transfer: 'انتقال بین انبارها', expense: 'هزینه', income: 'درآمد', fund_transfer: 'انتقال وجه', check_event: 'چک', party_adjustment: 'اصلاح حساب شخص', shift: 'شیفت صندوق', journal: 'سند دستی', opening: 'موجودی اول دوره',
  fund_opening: 'موجودی اول صندوق و بانک', stock_variance: 'تفاوت بهای موجودی', fiscal_period: 'بستن دوره', fiscal_opening: 'اختتامیه و افتتاحیه' };
export const PARTY = { customer: 'مشتری', supplier: 'تأمین‌کننده', user: 'کاربر', cashbox: 'صندوق', bank: 'بانک' };
const sourceText = r => [SOURCES[r.source_type] ?? r.source_type, r.source_number].filter(Boolean).join(' ');
/** Link to the document an entry came from; plain text when it has no page. */
export const sourceLink = r => r.source_path ? h('a', { href: `#/${r.source_path}` }, sourceText(r)) : sourceText(r);
export const money = v => fmt.money(v, { unit: true });
/** Branch choice for a filter bar, or null when there is nothing to choose. */
export async function branchField(value) {
  if (state.user?.branch_id) return null;
  const list = await lookup('branches');
  return list.length > 1 ? { name: 'branch_id', label: 'شعبه', type: 'select', options: list, placeholder: 'همه شعبه‌ها', value: value && Number(value) } : null;
}
/** Picker over a list of accounts (rows with id, code, name, level). */
export function accountPicker(list, { value, sub, ...o } = {}) {
  const items = list.map(a => ({ ...a, label: `${a.code} ${a.name}`, sub: sub?.(a), text: norm(a.name) }));
  return picker({ placeholder: 'کد یا نام حساب', ...o, value: value ? items.find(a => a.id === Number(value)) ?? null : null, search: async q => {
    const words = norm(q).split(' ');
    return items.filter(a => /^\d/.test(words[0]) ? a.code.startsWith(words[0]) : words.every(w => a.text.includes(w))).slice(0, 100);
  } });
}

// ---------- list ----------
async function renderList(el, query) {
  const [accounts, branch] = await Promise.all([lookup('accounts'), branchField()]);
  const choices = (o, label = x => x) => Object.entries(o).map(([value, v]) => ({ value, label: label(v) }));
  const filters = filterBar([
    { name: 'range', label: 'تاریخ', type: 'daterange', value: query.from ? { from: query.from, to: query.to } : 'month' },
    { name: 'q', label: 'شماره یا شرح', placeholder: 'جستجو…' },
    { name: 'kind', label: 'نوع سند', type: 'select', options: choices(KINDS, v => v[0]) },
    { name: 'source_type', label: 'منبع', type: 'select', options: choices(SOURCES) },
    { name: 'account_id', label: 'حساب', type: 'custom', input: accountPicker(accounts, { value: query.account_id }) },
    { name: 'min_amount', label: 'مبلغ از', type: 'money' }, { name: 'max_amount', label: 'مبلغ تا', type: 'money' }, branch,
  ].filter(Boolean), () => table.reload());
  const table = dataTable({
    exportName: 'اسناد حسابداری', empty: 'سندی با این مشخصات پیدا نشد. بازهٔ تاریخ را بزرگ‌تر کنید.',
    load: p => { const { range, ...v } = filters.values(); return api.get('/api/journal', { ...v, ...range, ...p }); },
    onrow: r => go(`#/journal/${r.id}`),
    columns: [
      { key: 'number', label: 'شماره', type: 'num', sortable: true, render: r => h('a', { href: `#/journal/${r.id}` }, fmt.num(r.number)) },
      { key: 'entry_date', label: 'تاریخ', type: 'date', sortable: true },
      { key: 'description', label: 'شرح', render: r => r.reversed_by ? [r.description, ' ', badge('برگشت خورده', 'bad')] : r.description, exportValue: r => r.description },
      { key: 'kind', label: 'نوع', type: 'badge', tones: KINDS },
      { key: 'source_type', label: 'منبع', render: sourceLink },
      { key: 'amount', label: 'مبلغ', type: 'money', sum: true, sortable: true },
      { key: 'username', label: 'ثبت‌کننده' },
    ],
  });
  el.append(pageHead('اسناد حسابداری', { sub: 'سند هر فاکتور، دریافت و هزینه خودش ثبت می‌شود. سند دستی فقط برای کارهای حسابداری است.',
    actions: can('accounting.edit') ? [button('سند اصلاحی', { icon: 'edit', onclick: () => go('#/journal/new?kind=adjust') }), button('سند دستی جدید', { icon: 'plus', primary: true, onclick: () => go('#/journal/new') })] : [] }), filters, table);
}

// ---------- detail ----------
async function renderEntry(el, id) {
  const e = await api.get(`/api/journal/${id}`);
  const link = (to, number) => h('a', { href: `#/journal/${to}` }, `سند ${number}`);
  const manual = e.source_type === 'journal', fiscal = e.source_type.startsWith('fiscal'), edit = can('accounting.edit');
  const reverse = async () => {
    const ok = await confirmBox(`سند ${e.number} برگشت بخورد؟\nیک سند برعکس آن ثبت می‌شود و اثر سند از بین می‌رود. خود سند در دفتر می‌ماند.`, { danger: true, reason: true, title: 'برگشت سند', okLabel: 'ثبت برگشت' });
    if (!ok) return;
    const r = await api.post(`/api/journal/${id}/reverse`, ok);
    toast('سند برگشت ثبت شد.');
    go(`#/journal/${r.id}`);
  };
  const notes = [
    e.reversed_by && ['این سند برگشت خورده است: ', link(e.reversed_by, e.reversed_by_number)],
    e.reversal_of && ['این سند برگشت ', link(e.reversal_of, e.reversal_of_number), ' است.'],
    e.replaces?.length && ['این سند جای ', link(e.replaces[0].id, e.replaces[0].number), ' را گرفته است.'],
    e.replaced_by?.length && ['نسخهٔ ویرایش‌شدهٔ این سند: ', link(e.replaced_by[0].id, e.replaced_by[0].number)],
    fiscal ? ['این سند با بستن دورهٔ مالی ثبت شده است و فقط با باز کردن دوره از صفحهٔ ', can('accounting.close') ? h('a', { href: '#/periods' }, 'دوره‌های مالی') : '«دوره‌های مالی»', ' برمی‌گردد.']
      : !manual && (e.source_path ? ['این سند خودکار است. برای تغییر آن، ', sourceLink(e), ' را ویرایش یا باطل کنید؛ سند هم خودش درست می‌شود.'] : ['این سند را خود برنامه ثبت کرده است و با دست تغییر نمی‌کند.']),
  ].filter(Boolean);
  const number = key => l => l[key] ? fmt.money(l[key]) : '';
  el.append(
    pageHead(`سند شمارهٔ ${e.number}`, { sub: fmt.dateLong(e.entry_date), actions: [
      button('اسناد', { icon: 'arrow-right', ghost: true, onclick: () => go('#/journal') }),
      button('چاپ', { icon: 'print', run: () => printEntry(e, KINDS[e.kind][0]) }),
      edit && manual && button('کپی', { icon: 'copy', onclick: () => go(`#/journal/new?copy=${id}`) }),
      edit && e.editable && button('برگشت سند', { icon: 'undo', danger: true, run: reverse }),
      edit && e.editable && button('ویرایش', { icon: 'edit', primary: true, onclick: () => go(`#/journal/${id}/edit`) }),
    ].filter(Boolean) }),
    h('div', { class: 'stack' },
      notes.length ? h('div', notes.map(n => h('p', n))) : null,
      card(null, h('dl', { class: 'kv' }, [
        ['شرح', e.description], ['نوع', badge(...KINDS[e.kind])], ['منبع', sourceLink(e)], ['دورهٔ مالی', `${e.period_name}${e.period_status === 'closed' ? ' (بسته)' : ''}`],
        e.branch_name && ['شعبه', e.branch_name], ['ثبت‌کننده', [h('bdi', e.username), '، ', h('bdi', fmt.dateTime(e.created_at))]],
      ].filter(Boolean).map(([k, v]) => [h('dt', k), h('dd', v)]))),
      dataTable({ rows: e.lines, exportName: `سند ${e.number}`, pageSize: 1000, columns: [
        { key: 'code', label: 'کد', render: l => h('a', { href: `#/ledgers?book=account&account_id=${l.account_id}` }, l.code) },
        { key: 'account_name', label: 'حساب', render: l => [l.account_name, h('div', { class: 'hint' }, l.total_name)], exportValue: l => l.account_name },
        { key: 'party_name', label: 'طرف حساب', render: l => l.party_id ? h('a', { href: `#/ledgers?book=party&party_type=${l.party_type}&party_id=${l.party_id}` }, l.party_name) : '' },
        { key: 'description', label: 'شرح ردیف' },
        { key: 'debit', label: 'بدهکار', type: 'money', sum: true, render: number('debit') },
        { key: 'credit', label: 'بستانکار', type: 'money', sum: true, render: number('credit') },
      ] }),
      h('div', { class: 'cols' }, card('پیوست‌ها', attachmentsBox('journal', id, { readonly: !edit })), card('تاریخچه', historyBox('journal', id)))));
}

// ---------- manual entry ----------
// Accounts whose details live outside the ledger. The server refuses them too.
const FUNDS = ['دریافت‌ها، پرداخت‌ها یا هزینه و درآمد', '#/receipts'], CHECKS = ['چک‌ها', '#/checks'];
const OWN_PAGES = { cash: FUNDS, bank: FUNDS, inventory: ['ورود، خروج و ضایعات', '#/stock-docs'], notes_rec: CHECKS, notes_collect: CHECKS, notes_pay: CHECKS };
const PARTY_OF = { ar: 'customer', customer_deposit: 'customer', ap: 'supplier', supplier_deposit: 'supplier' };
const FREE = ['customer', 'supplier', 'user'];

async function renderEditor(el, { id, copy, kind = 'manual' }) {
  const [accounts, branches, old] = await Promise.all([lookup('accounts'), state.user?.branch_id ? [] : lookup('branches'), id || copy ? api.get(`/api/journal/${id || copy}`) : null]);
  if (id && !old.editable) return go(`#/journal/${id}`);
  const leaves = accounts.filter(a => a.level === 3), requestId = newRequestId(), rows = [];
  const date = dateInput({ value: id ? old.entry_date : jalali.today() });
  const type = select([{ value: 'manual', label: 'دستی' }, { value: 'adjust', label: 'اصلاحی' }], { value: old?.kind === 'adjust' ? 'adjust' : old ? 'manual' : kind });
  const desc = textInput({ value: old?.description, placeholder: 'مثلاً: حقوق آذر ماه' });
  const branch = branches.length > 1 ? select(branches, { value: old?.branch_id ?? null, placeholder: 'همهٔ فروشگاه' }) : null;
  const why = id ? textInput() : null;

  const body = h('tbody'), sumD = h('td', { class: 'n' }), sumC = h('td', { class: 'n' }), balance = h('p', { role: 'status' });
  const total = key => rows.reduce((s, r) => s + (r[key].value ?? 0), 0);
  function paint() {
    const d = total('debit'), c = total('credit');
    sumD.textContent = fmt.money(d); sumC.textContent = fmt.money(c);
    balance.className = `badge ${d === c && d ? 'ok' : 'warn'}`;
    balance.textContent = d !== c ? `${d > c ? 'بستانکار' : 'بدهکار'} ${money(Math.abs(d - c))} کم است` : d ? 'سند متوازن است' : 'هنوز مبلغی نوشته نشده است';
    save.disabled = d !== c || !d;
    rows.forEach((r, i) => { r.tr.cells[0].textContent = i + 1; });
  }
  const findParties = async (types, q) => (await Promise.all(types.map(t => api.get('/api/books/parties', { type: t, q }).then(list => list.map(p => ({ id: `${t}:${p.id}`, label: p.name, sub: PARTY[t], type: t, party: p.id })))))).flat();
  function addRow(l) {
    const row = { types: FREE };
    const setAccount = a => {
      const need = PARTY_OF[a?.sys_key];
      row.types = need ? [need] : FREE;
      row.party.control.placeholder = need ? `${PARTY[need]} را انتخاب کنید` : 'اختیاری';
      if (row.party.item && !row.types.includes(row.party.item.type)) row.party.value = null;
    };
    row.account = accountPicker(leaves, { value: l?.account_id, 'aria-label': 'حساب', sub: a => OWN_PAGES[a.sys_key] && `فقط از صفحهٔ «${OWN_PAGES[a.sys_key][0]}»`, onpick: a => {
      const own = OWN_PAGES[a?.sys_key];
      if (own) {
        row.account.value = null;
        modal({ title: 'این حساب در سند دستی نمی‌آید', width: 440, body: h('p', `ریز حساب «${a.name}» جای دیگری نگه داشته می‌شود و با سند دستی از هم جدا می‌افتند. آن را از صفحهٔ «${own[0]}» تغییر دهید.`),
          actions: [{ label: 'باشد', primary: true }, { label: 'رفتن به آن صفحه', run: () => go(own[1]) }] });
        return;
      }
      setAccount(a);
      const diff = total('debit') - total('credit'); // the last line of an entry is usually the one that balances it
      if (a && diff && !row.debit.value && !row.credit.value) (diff > 0 ? row.credit : row.debit).value = Math.abs(diff);
      paint();
    } });
    row.party = picker({ 'aria-label': 'طرف حساب', placeholder: 'اختیاری', search: q => findParties(row.types, q), value: l?.party_id ? { id: `${l.party_type}:${l.party_id}`, label: l.party_name, type: l.party_type, party: l.party_id } : null });
    row.desc = textInput({ value: l?.description, 'aria-label': 'شرح ردیف' });
    row.debit = moneyInput({ value: l?.debit || null, 'aria-label': 'بدهکار' });
    row.credit = moneyInput({ value: l?.credit || null, 'aria-label': 'بستانکار' });
    const only = (a, b) => a.addEventListener('input', () => { if (a.value) b.value = null; paint(); });
    only(row.debit, row.credit); only(row.credit, row.debit);
    const drop = () => { rows.splice(rows.indexOf(row), 1); row.tr.remove(); if (rows.length < 2) addRow(); paint(); };
    row.tr = h('tr', h('td', { class: 'n muted' }), [row.account, row.party, row.desc, row.debit, row.credit].map(x => h('td', x)), h('td', { class: 'row-actions' }, button('', { icon: 'trash', ghost: true, title: 'حذف ردیف', onclick: drop })));
    if (l) setAccount(leaves.find(a => a.id === l.account_id));
    rows.push(row); body.append(row.tr);
    return row;
  }
  const used = r => r.account.value || r.debit.value || r.credit.value;
  /** Says what is missing, puts the cursor there and returns false. */
  function valid() {
    const miss = (input, text) => { toast(text, 'error'); (input.control ?? input).focus(); return false; };
    if (!date.value) return miss(date, 'تاریخ سند را بنویسید.');
    if (!desc.value.trim()) return miss(desc, 'شرح سند را بنویسید.');
    for (const r of rows.filter(used)) {
      if (!r.account.value) return miss(r.account, 'حساب این ردیف را انتخاب کنید.');
      const need = PARTY_OF[r.account.item.sys_key];
      if (need && !r.party.value) return miss(r.party, `برای «${r.account.item.name}» باید ${PARTY[need]} را انتخاب کنید.`);
      if (!r.debit.value && !r.credit.value) return miss(r.debit, 'مبلغ این ردیف را بنویسید.');
    }
    return !why || !!why.value.trim() || miss(why, 'دلیل ویرایش را بنویسید.');
  }
  const submit = () => busy(save, async () => {
    if (!valid()) return;
    const data = { entry_date: date.value, description: desc.value.trim(), kind: type.value, branch_id: branch ? branch.value ?? 0 : old?.branch_id ?? 0, reason: why?.value.trim(),
      lines: rows.filter(used).map(r => ({ account_id: r.account.value, party_type: r.party.item?.type ?? '', party_id: r.party.item?.party ?? 0, debit: r.debit.value ?? 0, credit: r.credit.value ?? 0, description: r.desc.value.trim() })) };
    const out = id ? await api.put(`/api/journal/${id}`, data, { requestId }) : await api.post('/api/journal', data, { requestId });
    toast(`سند شمارهٔ ${out.number} ثبت شد.`);
    go(`#/journal/${out.id}`);
  });
  const save = button(id ? 'ذخیره ویرایش' : 'ثبت سند', { icon: 'check', primary: true, onclick: submit });
  const add = () => { addRow().account.focus(); paint(); };
  (old?.lines ?? [null, null]).forEach(l => addRow(l));
  paint();
  enterNext(body, () => save.disabled ? add() : (why ?? save).focus());
  const top = h('div', { class: 'form', style: { '--cols': 4 } }, field('تاریخ', date, { required: true }), field('نوع سند', type), field('شرح سند', desc, { required: true, span: branch ? 1 : 2 }), branch && field('شعبه', branch));
  enterNext(top, () => rows[0].account.focus());
  el.addEventListener('keydown', e => { if (e.ctrlKey && e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); if (!save.disabled) submit(); } }, true); // before Enter moves to the next box
  el.append(
    pageHead(id ? `ویرایش سند ${old.number}` : copy ? `سند جدید از روی سند ${old.number}` : type.value === 'adjust' ? 'سند اصلاحی جدید' : 'سند دستی جدید', { actions: [button('انصراف', { onclick: () => go(id ? `#/journal/${id}` : '#/journal') }), save] }),
    h('div', { class: 'stack' },
      id && h('p', { class: 'hint' }, 'سند قبلی پاک نمی‌شود: برگشت می‌خورد و سند تازه‌ای با شمارهٔ جدید جای آن را می‌گیرد.'),
      top,
      h('div', { class: 'table-wrap' }, h('table', { class: 'lines', style: { minWidth: '900px' } },
        h('thead', h('tr', [['', 36], ['حساب', 250], ['طرف حساب', 190], ['شرح ردیف'], [`بدهکار (${moneyUnit()})`, 150], [`بستانکار (${moneyUnit()})`, 150], ['', 44]].map(([t, w]) => h('th', { style: w ? { width: `${w}px` } : null }, t)))),
        body, h('tfoot', h('tr', { class: 'strong' }, h('td'), h('td', { colspan: 3 }, 'جمع'), sumD, sumC, h('td'))))),
      h('div', { class: 'toolbar' }, button('ردیف جدید', { icon: 'plus', onclick: add }), balance),
      why && h('div', { style: { maxWidth: '480px' } }, field('دلیل ویرایش', why, { required: true })),
      h('p', { class: 'hint' }, 'Enter به خانهٔ بعد می‌رود و Ctrl+Enter سند را ثبت می‌کند. صندوق، بانک، موجودی کالا و چک‌ها صفحهٔ خودشان را دارند و در سند دستی نمی‌آیند.')));
  desc.focus();
}

export default {
  title: 'اسناد حسابداری',
  render(el, { path, query }) {
    if (path[0] === 'new') return renderEditor(el, query);
    if (path[1] === 'edit') return renderEditor(el, { id: path[0] });
    return path[0] ? renderEntry(el, path[0]) : renderList(el, query);
  },
};
