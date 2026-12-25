// Cash boxes, bank accounts, their statements and transfers between them.
import { h, api, can, fmt, jalali, go, button, badge, card, modal, toast, confirmBox, newRequestId, clearLookups, lookup, form, filterBar, dataTable, pageHead, statTile, tabs, historyBox } from '../ui.js';
import { fundOptions, splitFund, sourceLink, voidDoc, printStatement } from '../print/treasury.js';

const TYPE = { cashbox: ['صندوق', 'info'], bank: ['بانک', 'ok'] };

async function fundForm(fund, done) {
  const requestId = newRequestId(), branches = await lookup('branches');
  const isBank = v => v.fund_type === 'bank';
  const f = form([
    { name: 'fund_type', label: 'نوع', type: 'select', required: true, disabled: !!fund, value: fund?.fund_type, options: [{ value: 'cashbox', label: 'صندوق نقدی' }, { value: 'bank', label: 'حساب بانکی' }] },
    { name: 'name', label: 'نام', required: true, value: fund?.name, placeholder: 'مثل صندوق اصلی یا ملت جاری' },
    { name: 'branch_id', label: 'شعبه', type: 'select', required: true, options: branches, value: fund?.branch_id, visible: v => !isBank(v) && branches.length > 1 },
    { name: 'bank_name', label: 'نام بانک', value: fund?.bank_name, visible: isBank }, { name: 'branch_name', label: 'شعبهٔ بانک', value: fund?.branch_name, visible: isBank },
    { name: 'account_no', label: 'شمارهٔ حساب', value: fund?.account_no, dir: 'ltr', visible: isBank }, { name: 'card_no', label: 'شمارهٔ کارت', value: fund?.card_no, dir: 'ltr', inputmode: 'numeric', visible: isBank },
    { name: 'sheba', label: 'شبا', value: fund?.sheba, dir: 'ltr', visible: isBank, placeholder: 'IR…' }, { name: 'has_pos', label: 'کارت‌خوان به این حساب وصل است', type: 'checkbox', value: !!fund?.has_pos, visible: isBank },
    { name: 'opening_amount', label: 'موجودی اول', type: 'money', signed: true, value: fund?.opening_amount || null, hint: 'پولی که پیش از شروع کار با برنامه در این حساب بوده است.' },
    { name: 'opening_date', label: 'تاریخ موجودی اول', type: 'date', value: fund?.opening_date ?? jalali.today(), validate: v => v > jalali.today() ? 'تاریخ آینده پذیرفته نیست.' : null },
    { name: 'opening_account', label: 'در برابر', type: 'select', required: true, options: [{ value: 'opening', label: 'تراز افتتاحیه' }, { value: 'capital', label: 'سرمایه' }], hint: 'اگر این پول را مالک آورده است «سرمایه» را انتخاب کنید.', visible: v => !!v.opening_amount && !fund?.opening_amount },
    fund && { name: 'active', label: 'فعال', type: 'checkbox', value: !!fund.active },
  ]);
  modal({ title: fund ? `ویرایش «${fund.name}»` : 'صندوق یا حساب بانکی تازه', width: 640, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
    if (!f.validate()) return;
    const v = f.values(), body = { ...v, opening_amount: v.opening_amount ?? 0 };
    await (fund ? api.put(`/api/funds/${fund.fund_type}/${fund.id}`, body, { requestId }) : api.post('/api/funds', body, { requestId }));
    clearLookups(); close(); toast('ذخیره شد.'); done();
  } }, { label: 'انصراف' }] });
}

async function transferForm(t, done, from) {
  const requestId = newRequestId(), options = await fundOptions();
  const f = form([
    { name: 'from', label: 'از', type: 'select', required: true, options, value: t ? `${t.from_type}:${t.from_id}` : from },
    { name: 'to', label: 'به', type: 'select', required: true, options, value: t ? `${t.to_type}:${t.to_id}` : options.find(o => o.value !== (from ?? options[0]?.value))?.value, validate: (v, all) => v === all.from ? 'مبدأ و مقصد نباید یکی باشند.' : null },
    { name: 'amount', label: 'مبلغ', type: 'money', required: true, value: t?.amount }, { name: 'fee', label: 'کارمزد بانک', type: 'money', value: t?.fee || null, hint: 'از حساب مبدأ کم و هزینه ثبت می‌شود.' },
    { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: t?.doc_date ?? jalali.today(), validate: v => v > jalali.today() ? 'تاریخ آینده پذیرفته نیست.' : null }, { name: 'tracking_no', label: 'شمارهٔ پیگیری', value: t?.tracking_no, dir: 'ltr' },
    { name: 'note', label: 'توضیح', value: t?.note, span: 'full' }, t && { name: 'reason', label: 'دلیل ویرایش', required: true, span: 'full' },
  ]);
  modal({ title: t ? `ویرایش انتقال شماره ${t.number}` : 'انتقال بین صندوق و بانک', width: 620, body: [f, t && can('audit.view') && card('تاریخچه', historyBox('fund_transfer', t.id))], actions: [{ label: 'ذخیره', primary: true, run: async close => {
    if (!f.validate()) return;
    const { from, to, ...v } = f.values(), body = { ...v, ...splitFund(from, 'from_type', 'from_id'), ...splitFund(to, 'to_type', 'to_id') };
    await (t ? api.put(`/api/fund-transfers/${t.id}`, body, { requestId }) : api.post('/api/fund-transfers', body, { requestId }));
    close(); toast('انتقال ذخیره شد.'); done();
  } }, { label: 'انصراف' }] });
}

async function overview(el, query) {
  const stats = h('div', { class: 'stats' });
  let transfers;
  const reload = () => { funds.reload({ keepPage: true }); transfers?.reload({ keepPage: true }); };
  const funds = dataTable({
    exportName: 'صندوق‌ها و بانک‌ها', onrow: can('treasury.view') && (r => go(`#/funds/${r.fund_type}/${r.id}`)), rowClass: r => r.active ? '' : 'muted',
    columns: [{ key: 'name', label: 'نام' }, { key: 'fund_type', label: 'نوع', type: 'badge', tones: TYPE }, { key: 'place', label: 'بانک یا شعبه', render: r => r.fund_type === 'bank' ? [r.bank_name, r.branch_name].filter(Boolean).join('، ') : r.branch_name },
      { key: 'number', label: 'شمارهٔ حساب یا کارت', render: r => h('span', { class: 'ltr' }, r.account_no || r.card_no || '') }, { key: 'state', label: 'وضعیت', type: 'badge', render: r => !r.active ? badge('غیرفعال') : r.shift_id ? badge('شیفت باز', 'info') : r.has_pos ? badge('کارت‌خوان', 'ok') : '' },
      { key: 'balance', label: 'موجودی', type: 'money', sum: true }],
    load: async () => {
      const r = await api.get('/api/funds');
      stats.replaceChildren(statTile({ label: 'پول نقد در صندوق‌ها', value: fmt.money(r.cash, { unit: true }) }), statTile({ label: 'موجودی بانک‌ها', value: fmt.money(r.bank, { unit: true }), tone: r.bank < 0 ? 'bad' : '' }), statTile({ label: 'جمع', value: fmt.money(r.cash + r.bank, { unit: true }) }));
      return r.rows;
    },
    actions: [
      can('treasury.view') && { label: 'صورت گردش', icon: 'file', run: r => go(`#/funds/${r.fund_type}/${r.id}`) },
      can('treasury.create') && { label: 'انتقال از این حساب', icon: 'swap', show: r => r.active, run: r => transferForm(null, reload, `${r.fund_type}:${r.id}`) },
      can('treasury.funds') && { label: 'ویرایش', icon: 'edit', run: r => fundForm(r, reload) },
      can('treasury.funds') && { label: 'حذف', icon: 'trash', danger: true, show: r => r.active, run: async r => {
        if (!await confirmBox(`«${r.name}» حذف شود؟ اگر گردش داشته باشد فقط غیرفعال می‌شود و سابقهٔ آن می‌ماند.`, { danger: true, okLabel: 'حذف' })) return;
        const x = await api.del(`/api/funds/${r.fund_type}/${r.id}`); clearLookups(); toast(x.deleted ? 'حذف شد.' : 'غیرفعال شد.'); reload();
      } }],
  });
  el.append(pageHead('صندوق‌ها و بانک‌ها', { actions: [can('treasury.funds') && { label: 'صندوق یا بانک تازه', icon: 'plus', run: () => fundForm(null, reload) }, can('treasury.create') && { label: 'انتقال وجه', icon: 'swap', primary: true, run: () => transferForm(null, reload) }].filter(Boolean) }), stats,
    tabs([{ key: 'funds', label: 'موجودی', render: () => funds }, { key: 'transfers', label: 'انتقال‌ها', render: box => {
      let filter = {};
      const bar = filterBar([{ name: 'range', label: 'تاریخ', type: 'daterange', value: query.id ? 'all' : 'month' }, { name: 'q', label: 'جستجو', placeholder: 'شماره، پیگیری، توضیح' }], v => { filter = { q: v.q, ...v.range }; transfers.reload(); });
      filter = { ...bar.values().range };
      transfers = dataTable({
        exportName: 'انتقال وجه', empty: 'در این بازه انتقالی ثبت نشده است.',
        columns: [{ key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'from_name', label: 'از' }, { key: 'to_name', label: 'به' }, { key: 'tracking_no', label: 'پیگیری' }, { key: 'note', label: 'توضیح' }, { key: 'fee', label: 'کارمزد', type: 'money', sum: true }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true, sortable: true }],
        load: p => api.get('/api/fund-transfers', { ...p, ...filter }), rowClass: r => String(r.id) === query.id ? 'strong' : '',
        actions: [can('treasury.edit') && { label: 'ویرایش', icon: 'edit', run: r => transferForm(r, reload) }, can('treasury.edit') && { label: 'ابطال', icon: 'ban', danger: true, run: async r => { if (await voidDoc(`/api/fund-transfers/${r.id}`, `انتقال شماره ${r.number} به مبلغ ${fmt.money(r.amount, { unit: true })} باطل شود؟`)) reload(); } }],
      });
      box.append(bar, transfers);
    } }], { value: query.tab ?? 'funds' }));
}

async function statement(el, type, id) {
  let filter = {}, fund = {};
  const url = `/api/funds/${type}/${id}/statement`, head = h('div'), stats = h('div', { class: 'stats' });
  const bar = filterBar([{ name: 'range', label: 'تاریخ', type: 'daterange', value: 'month' }, { name: 'all', label: 'نمایش سندهای برگشتی', type: 'checkbox' }], v => { filter = { ...v.range, all: v.all ? 1 : '' }; table.reload(); });
  filter = { ...bar.values().range };
  const printAll = async () => {
    const rows = [];
    let r;
    do { r = await api.get(url, { ...filter, limit: 5000, offset: rows.length }); rows.push(...r.rows); } while (rows.length < r.total && r.rows.length);
    await printStatement(fund, r, rows, filter);
  };
  const table = dataTable({
    exportName: 'صورت گردش', empty: 'در این بازه گردشی ثبت نشده است.', rowClass: r => r.reversal_of ? 'muted' : '',
    toolbar: [button('چاپ صورت گردش', { icon: 'print', run: printAll })],
    columns: [{ key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'source_type', label: 'سند', type: 'node', render: sourceLink, exportValue: r => sourceLink(r).textContent ?? sourceLink(r) }, { key: 'description', label: 'شرح' }, { key: 'tracking_no', label: 'پیگیری' },
      { key: 'amount_in', label: 'ورود', type: 'money', sum: true, render: r => r.amount_in ? fmt.money(r.amount_in) : '' }, { key: 'amount_out', label: 'خروج', type: 'money', sum: true, render: r => r.amount_out ? fmt.money(r.amount_out) : '' }, { key: 'balance', label: 'مانده', type: 'money' }].map(c => ({ ...c, sortable: false })),
    load: async p => {
      const r = await api.get(url, { ...p, ...filter });
      fund = r.fund;
      head.replaceChildren(pageHead(fund.name, { sub: [type === 'bank' ? fund.bank_name || 'حساب بانکی' : 'صندوق نقدی', fund.account_no].filter(Boolean).join('، '), actions: [button('بازگشت', { icon: 'arrow-right', ghost: true, onclick: () => go('#/funds') })] }));
      stats.replaceChildren(statTile({ label: 'ماندهٔ اول بازه', value: fmt.money(r.opening, { unit: true }) }), statTile({ label: 'ورود', value: fmt.money(r.sums.amount_in, { unit: true }) }), statTile({ label: 'خروج', value: fmt.money(r.sums.amount_out, { unit: true }) }), statTile({ label: 'ماندهٔ آخر بازه', value: fmt.money(r.closing, { unit: true }), tone: r.closing < 0 ? 'bad' : '' }));
      return r;
    },
  });
  el.append(head, bar, stats, table);
}

export default {
  title: 'صندوق‌ها و بانک‌ها',
  async render(el, { path, query }) { await (path.length > 1 ? statement(el, path[0], path[1]) : overview(el, query)); },
};
