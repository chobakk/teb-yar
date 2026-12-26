// صورت‌های مالی: تراز آزمایشی، ترازنامه، سود و زیان، جریان وجوه نقد.
import { h, state, api, fmt, can, jalali, badge, button, pageHead, tabs, filterBar, select, dateInput, errorPanel, emptyState, exportXLSX, moneyUnit } from '../ui.js';
import { printStatement } from '../print/accounting.js';
import { PARTY, branchField } from './journal.js';

const screenCSS = `
.statement-bar { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: end; gap: 0 16px; } .statement-bar .filters { flex: 1 1 560px; } .statement-bar .toolbar { margin-block-end: 12px; }
.sheet { width: 100%; border-collapse: separate; border-spacing: 0; } .sheet th, .sheet td { padding: 6px 12px; text-align: start; border-block-end: 1px solid var(--line); font-weight: 400; }
.sheet thead th { background: var(--soft); color: var(--ink-2); font-size: 13px; font-weight: 500; } .sheet .n { text-align: end; } .sheet .mid { text-align: center; } .sheet a { color: inherit; text-decoration: none; } .sheet a:hover { color: var(--primary); text-decoration: underline; }
.sheet .head td, .sheet .sum td, .sheet .total td { font-weight: 700; } .sheet .sum td { background: var(--soft); } .sheet .total td { background: var(--primary-soft); border-block: 1px solid var(--line-strong); }
.sheet .d1 td:first-child { padding-inline-start: 28px; } .sheet .d2 td:first-child { padding-inline-start: 46px; color: var(--ink-2); }
.sheet.boxed th:nth-child(even):not([rowspan]), .sheet.boxed tr:first-child th.mid { border-inline-end: 1px solid var(--line); }
.statement .sheet { border: 0; } .cols.statement { align-items: start; } .cols.statement > .sheet { border: 1px solid var(--line); border-radius: 8px; overflow: hidden; } .table-wrap.statement { max-height: none; max-width: 900px; }
@media (max-width: 560px) { .sheet th, .sheet td { padding-inline: 8px; } .sheet .d1 td:first-child { padding-inline-start: 18px; } .sheet .d2 td:first-child { padding-inline-start: 28px; } }`;
const text = r => `از ${fmt.date(r.from) || 'ابتدا'} تا ${fmt.date(r.to) || 'امروز'}`;
const ledger = (id, r, party) => '#/ledgers?' + new URLSearchParams({ book: party ? 'party' : 'account', account_id: id, ...party, ...(r.from ? { from: r.from } : {}), ...(r.to ? { to: r.to } : {}) });
/** Accounts write negative amounts in brackets. */
const paren = v => v < 0 ? h('span', { class: 'neg' }, `(${fmt.money(-v)})`) : fmt.money(v);

/** One line of a statement: {name, link, cls, values:[…]}. The same lines are drawn on screen, on paper and in Excel. */
const sheet = (heads, lines) => h('table', { class: 'sheet' }, h('thead', h('tr', heads.map((t, i) => h('th', { class: i ? 'n' : null }, t)))),
  h('tbody', lines.map(l => h('tr', { class: l.cls }, h('td', l.link ? h('a', { href: l.link }, l.name) : l.name), l.values.map(v => h('td', { class: 'n' }, v === null || v === undefined ? '' : typeof v === 'string' ? v : paren(v)))))));

/** A tab: filters on top, the statement below. load(values) → {title, sub, node, print, columns, rows, note}. */
async function panel(el, fields, load) {
  const branch = await branchField(), out = h('div');
  let shown = null, turn = 0;
  const filters = filterBar([...fields, branch].filter(Boolean), draw);
  const print = button('چاپ', { icon: 'print', disabled: true, run: () => printStatement({ title: shown.title, sub: shown.sub, body: shown.print ?? shown.node, note: shown.note, landscape: shown.landscape, branch: shown.branch }) });
  const excel = can('export.use') && button('فایل اکسل', { icon: 'excel', disabled: true, run: () => exportXLSX(`${shown.title} ${shown.sub}`, shown.columns, shown.rows) });
  el.append(h('div', { class: 'statement-bar' }, filters, h('div', { class: 'toolbar' }, print, excel || null)), out);
  async function draw() {
    const me = ++turn, v = filters.values();
    try {
      const r = await load({ ...v, branch_id: v.branch_id ?? '' });
      if (me !== turn) return;
      if (branch && v.branch_id) r.sub += `، ${branch.options.find(b => b.id === v.branch_id)?.name}`;
      r.branch = v.branch_id ?? state.user?.branch_id;
      shown = r;
      out.replaceChildren(h('div', { class: 'stack' }, h('div', h('h2', r.title), h('p', { class: 'hint' }, `${r.sub}، مبالغ به ${moneyUnit()}`)), r.check, r.node, r.note && h('p', { class: 'hint' }, r.note)));
    } catch (e) {
      if (me !== turn) return;
      shown = null; out.replaceChildren(errorPanel(e.message, draw));
    }
    print.disabled = !shown; if (excel) excel.disabled = !shown;
  }
  await draw();
}
const verdict = (ok, good, bad) => h('p', badge(ok ? good : bad, ok ? 'ok' : 'bad'));
const range = { name: 'range', label: 'دوره', type: 'daterange', value: 'year' };
const amountCols = (first, ...heads) => [{ label: 'کد' }, { label: first }, ...heads.map(label => ({ label, type: 'money' }))];

// ---------- تراز آزمایشی ----------
const TRIAL = { opening: ['مانده اول دوره', 'opening_debit', 'opening_credit'], turnover: ['گردش دوره', 'debit', 'credit'], total: ['جمع مانده اول و گردش', 'total_debit', 'total_credit'], closing: ['مانده آخر دوره', 'closing_debit', 'closing_credit'] };
const GROUPS = { 2: ['closing'], 4: ['turnover', 'closing'], 6: ['opening', 'turnover', 'closing'], 8: ['opening', 'turnover', 'total', 'closing'] };
const trial = el => panel(el, [
  { name: 'level', label: 'سطح', type: 'custom', input: select([{ value: 1, label: 'گروه' }, { value: 2, label: 'کل' }, { value: 3, label: 'معین' }, { value: 4, label: 'تفصیلی' }], { value: 2 }) },
  { name: 'columns', label: 'ستون‌ها', type: 'custom', input: select([2, 4, 6, 8].map(n => ({ value: n, label: `${n} ستونی` })), { value: 6 }) },
  range, { name: 'closing', label: 'با سند بستن حساب‌ها', type: 'checkbox' },
], async v => {
  const r = await api.get('/api/statements/trial', { level: v.level, ...v.range, closing: v.closing ? 1 : '', branch_id: v.branch_id });
  const groups = GROUPS[v.columns].map(g => TRIAL[g]), keys = groups.flatMap(g => g.slice(1));
  const name = x => x.party_name ? `${x.name}، ${x.party_name}` : x.name;
  const link = x => x.party_id ? ledger(x.account_id, v.range, { party_type: x.party_type, party_id: x.party_id }) : ledger(x.account_id, v.range);
  const cell = n => h('td', { class: 'n' }, n ? fmt.money(n) : '');
  const node = h('table', { class: 'sheet boxed' },
    h('thead', h('tr', h('th', { rowspan: 2 }, 'کد'), h('th', { rowspan: 2 }, 'حساب'), groups.map(g => h('th', { colspan: 2, class: 'mid' }, g[0]))), h('tr', groups.map(() => [h('th', { class: 'n' }, 'بدهکار'), h('th', { class: 'n' }, 'بستانکار')]))),
    h('tbody', r.rows.map(x => h('tr', h('td', { class: 'nowrap' }, x.code), h('td', h('a', { href: link(x), title: PARTY[x.party_type] }, name(x))), keys.map(k => cell(x[k])))),
      h('tr', { class: 'total' }, h('td'), h('td', 'جمع'), keys.map(k => h('td', { class: 'n' }, fmt.money(r.sums[k]))))));
  return {
    title: `تراز آزمایشی ${v.columns} ستونی`, sub: `سطح ${['', 'گروه', 'کل', 'معین', 'تفصیلی'][v.level]}، ${text(v.range)}`, landscape: v.columns > 4,
    check: verdict(r.balanced, 'جمع بدهکار و بستانکار برابر است', 'جمع بدهکار و بستانکار برابر نیست. از پشتیبانی کمک بگیرید.'),
    node: r.rows.length ? h('div', { class: 'table-wrap' }, node) : emptyState('در این بازه سندی ثبت نشده است.'), print: node,
    columns: amountCols('حساب', ...groups.flatMap(g => [`${g[0]}، بدهکار`, `${g[0]}، بستانکار`])),
    rows: [...r.rows.map(x => [x.code, name(x), ...keys.map(k => x[k])]), ['', 'جمع', ...keys.map(k => r.sums[k])]],
  };
});

// ---------- ترازنامه ----------
const balance = el => panel(el, [{ name: 'date', label: 'در تاریخ', type: 'custom', input: dateInput({ value: jalali.today() }) }], async v => {
  const r = await api.get('/api/statements/balance', v), at = { to: r.date };
  const tree = nodes => nodes.flatMap(g => [{ name: g.name, cls: 'head', values: [g.amount] }, ...g.children.flatMap(k => [{ name: k.name, cls: 'd1', values: [k.amount] },
    ...(k.children.length > 1 || k.children[0].name !== k.name ? k.children.map(a => ({ name: a.name, code: a.code, cls: 'd2', link: ledger(a.id, at), values: [a.amount] })) : [])])]);
  const right = [...tree(r.assets), { name: 'جمع دارایی‌ها', cls: 'total', values: [r.total_assets] }];
  const profit = [r.earlier_profit && { name: 'سود (زیان) دوره‌های قبلِ بسته‌نشده', cls: 'd1', values: [r.earlier_profit] }, { name: `سود (زیان) دورهٔ جاری، از ${fmt.date(r.period_start)}`, cls: 'd1', values: [r.period_profit] }].filter(Boolean);
  const left = [...tree(r.liabilities), { name: 'جمع بدهی‌ها', cls: 'sum', values: [r.total_liabilities] }, ...tree(r.equity), ...profit, { name: 'جمع حقوق صاحبان سرمایه', cls: 'sum', values: [r.total_equity] },
    { name: 'جمع بدهی‌ها و سرمایه', cls: 'total', values: [r.total_liabilities + r.total_equity] }];
  const two = cls => h('div', { class: cls }, sheet(['دارایی‌ها', 'مبلغ'], right), sheet(['بدهی‌ها و سرمایه', 'مبلغ'], left));
  return {
    title: 'ترازنامه', sub: `در تاریخ ${fmt.date(r.date)}`, node: two('cols statement'), print: two('acc-two'),
    check: verdict(r.balanced, 'دارایی‌ها با جمع بدهی‌ها و سرمایه برابر است', 'دارایی‌ها با جمع بدهی‌ها و سرمایه برابر نیست. از پشتیبانی کمک بگیرید.'),
    columns: amountCols('شرح', 'مبلغ'), rows: [...right, ...left].map(l => [l.code ?? '', l.name, ...l.values]),
  };
});

// ---------- سود و زیان ----------
const income = el => panel(el, [range, { name: 'compare', label: 'مقایسه با', type: 'custom', input: select([{ value: 'prev', label: 'دورهٔ قبل' }, { value: 'year', label: 'همین دوره در سال قبل' }, { value: 'none', label: 'بدون مقایسه' }], { value: 'prev' }) }], async v => {
  const r = await api.get('/api/statements/income', { ...v.range, compare: v.compare, branch_id: v.branch_id }), a = r.current, b = r.previous;
  const change = (x, y, minus) => !y ? '' : fmt.percent(Math.round((minus ? y - x : x - y) * 10000 / Math.abs(y))); // a cost that grew shows a positive change
  const line = (name, x, y, o = {}) => ({ name, ...o, values: b ? [x, y ?? 0, change(x, y ?? 0, o.minus)] : [x], raw: b ? [x, y ?? 0] : [x] });
  const sign = o => o.minus ? -1 : 1;
  /** The accounts of a section, matched between the two periods. */
  const accounts = (key, o = {}) => {
    const all = new Map([...a[key], ...(b?.[key] ?? [])].map(l => [l.account_id, l])), find = (p, id) => (p?.[key].find(l => l.account_id === id)?.amount ?? 0) * sign(o);
    return [...all.values()].sort((x, y) => x.code.localeCompare(y.code)).map(l => line(l.name, find(a, l.account_id), find(b, l.account_id), { cls: 'd1', code: l.code, link: ledger(l.account_id, a), minus: o.minus }));
  };
  const sum = (name, key, cls = 'sum', k = 1) => line(name, a[key] * k, b && b[key] * k, { cls, minus: k < 0 });
  const lines = [
    ...accounts('sales_lines'), sum('فروش خالص', 'net_sales'),
    ...accounts('cogs_lines', { minus: true }), sum('سود (زیان) ناخالص', 'gross_profit'),
    ...accounts('expense_lines', { minus: true }), sum('جمع هزینه‌ها', 'expenses', 'sum', -1),
    ...accounts('other_income_lines'), sum('جمع سایر درآمدها', 'other_income'),
    sum(a.net_profit < 0 ? 'زیان خالص' : 'سود خالص', 'net_profit', 'total'),
  ];
  const heads = b ? [text(a), text(b), 'تغییر'] : ['مبلغ'];
  return {
    title: 'صورت سود و زیان', sub: text(v.range.from ? a : v.range), node: h('div', { class: 'table-wrap statement' }, sheet(['شرح', ...heads], lines)), print: sheet(['شرح', ...heads], lines),
    note: a.net_sales > 0 ? `حاشیهٔ سود ناخالص ${fmt.percent(Math.round(a.gross_profit * 10000 / a.net_sales))} و حاشیهٔ سود خالص ${fmt.percent(Math.round(a.net_profit * 10000 / a.net_sales))} فروش است. مالیات ارزش افزوده جزو فروش نیست.` : null,
    columns: amountCols('شرح', ...heads.slice(0, 2)), rows: lines.map(l => [l.code ?? '', l.name, ...l.raw]),
  };
});

// ---------- جریان وجوه نقد ----------
const cash = el => panel(el, [range], async v => {
  const r = await api.get('/api/statements/cashflow', { ...v.range, branch_id: v.branch_id });
  const lines = [{ name: 'موجودی نقد و بانک در اول دوره', cls: 'head', values: [r.opening] },
    ...r.groups.flatMap(g => [{ name: g.title, cls: 'head', values: [g.amount] }, ...(g.lines.length > 1 || g.lines[0].name !== g.title ? g.lines.map(l => ({ name: l.name, code: l.code, cls: 'd1', link: ledger(l.account_id, v.range), values: [l.amount] })) : [])]),
    { name: 'خالص جریان نقد دوره', cls: 'sum', values: [r.net] }, { name: 'موجودی نقد و بانک در آخر دوره', cls: 'total', values: [r.closing] }];
  const funds = r.funds.map(f => ({ name: f.party_name || f.account_name, link: f.party_id ? ledger(f.account_id, v.range, { party_type: f.party_type, party_id: f.party_id }) : null, values: [f.opening, f.inflow, -f.outflow, f.closing] }));
  const both = wrap => [wrap(sheet(['شرح', 'مبلغ'], lines)), funds.length ? h('h2', 'به تفکیک صندوق و بانک') : null, funds.length ? wrap(sheet(['صندوق یا بانک', 'اول دوره', 'ورود', 'خروج', 'آخر دوره'], funds)) : null];
  return {
    title: 'صورت جریان وجوه نقد', sub: `روش مستقیم، ${text(v.range)}`, node: h('div', { class: 'stack' }, both(x => h('div', { class: 'table-wrap statement' }, x))), print: h('div', both(x => x)),
    check: verdict(r.balanced, 'موجودی اول با جریان دوره به موجودی آخر می‌رسد', 'جریان دوره با موجودی آخر نمی‌خواند. از پشتیبانی کمک بگیرید.'),
    note: 'برگشت‌ها و اصلاح‌ها از همان ردیف کم شده‌اند. انتقال بین صندوق و بانک جریان نقد نیست و نشان داده نمی‌شود.',
    columns: amountCols('شرح', 'مبلغ'), rows: lines.map(l => [l.code ?? '', l.name, ...l.values]),
  };
});

export default {
  title: 'صورت‌های مالی',
  render(el, { path }) {
    const items = [{ key: 'trial', label: 'تراز آزمایشی', render: trial }, { key: 'balance', label: 'ترازنامه', render: balance }, { key: 'income', label: 'سود و زیان', render: income }, { key: 'cash', label: 'جریان وجوه نقد', render: cash }];
    el.append(h('style', screenCSS), pageHead('صورت‌های مالی', { sub: 'همهٔ عددها از سندهای ثبت‌شده می‌آید. روی نام حساب بزنید تا گردش آن را ببینید.' }),
      tabs(items, { value: items.some(i => i.key === path[0]) ? path[0] : 'trial', onchange: k => history.replaceState(null, '', `#/statements/${k}`) }));
  },
};
