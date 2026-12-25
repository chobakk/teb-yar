import { h, api, fmt, can, go, button, card, field, form, filterBar, dataTable, pageHead, tabs, statTile, badge, picker, dateRange, qtyInput, toast, lookup, searchProducts, state } from '../ui.js';
import { KINDS, docLink, productLink, kv, scanProduct, pageScan } from './stock-lines.js';

const STOCK = { ok: ['موجود', 'ok'], low: ['رو به اتمام', 'warn'], out: ['ناموجود', 'bad'] };
const money = () => can('products.cost');
const link = params => `#/stock?${new URLSearchParams(params)}`;

const warehouseField = { name: 'warehouse_id', label: 'انبار', type: 'select' }, categoryField = { name: 'category_id', label: 'دسته', type: 'select' };
const common = async () => [{ ...warehouseField, options: await lookup('warehouses') }, { ...categoryField, options: await lookup('categories') }];
const search = { name: 'q', label: 'جستجو', placeholder: 'نام یا کد کالا' };
/** Filters above a table that reloads itself; build(filters) makes the table. */
function filtered(el, fields, build, initial = {}) {
  let filters = initial;
  const table = build(() => filters);
  el.append(filterBar(fields, ({ range, ...v }) => { filters = { ...v, ...range }; table.reload(); }), table);
  return table;
}

// ---------- stock ----------
async function stockTab(el) {
  const branches = await lookup('branches'), tiles = h('div', { class: 'stats' });
  let filters = {}, table;
  const build = () => dataTable({
    title: 'موجودی انبار', columns: [
      { key: 'code', label: 'کد', sortable: true }, { key: 'name', label: 'کالا', sortable: true }, { key: 'category_name', label: 'دسته', sortable: true }, filters.split === '1' && { key: 'warehouse_name', label: 'انبار', sortable: true },
      { key: 'qty', label: 'موجودی', type: 'qty', sortable: true }, { key: 'unit_name', label: 'واحد' }, money() && { key: 'avg_cost', label: 'میانگین بها', type: 'money', sortable: true }, money() && { key: 'value', label: 'ارزش', type: 'money', sum: true, sortable: true },
      { key: 'min_stock', label: 'حداقل', type: 'qty', sortable: true }, { key: 'consigned_out', label: 'امانی نزد دیگران', type: 'qty', render: r => r.consigned_out ? h('span', { title: `در دسترس: ${fmt.qty(r.qty - r.consigned_out)}` }, fmt.qty(r.consigned_out)) : '' },
      { key: 'state', label: 'وضعیت', type: 'badge', tones: STOCK },
    ],
    load: async p => {
      const r = await api.get('/api/stock', { ...filters, ...p }), s = r.sums;
      tiles.replaceChildren(...[statTile({ label: 'تعداد کالا', value: fmt.num(r.total) }), money() && statTile({ label: 'ارزش موجودی', value: fmt.money(s.value, { unit: true }) }),
        statTile({ label: 'رو به اتمام', value: fmt.num(s.low), tone: s.low ? 'warn' : '' }), statTile({ label: 'ناموجود', value: fmt.num(s.out), tone: s.out ? 'bad' : '' }),
        s.consigned_out > 0 && statTile({ label: 'امانی نزد دیگران', value: fmt.qty(s.consigned_out), sub: 'جزو موجودی است، ولی در مغازه نیست', link: '#/consignments' })].filter(Boolean));
      return r;
    },
    onrow: r => go(link({ tab: 'kardex', product_id: r.product_id, ...(r.warehouse_id ? { warehouse_id: r.warehouse_id } : {}) })), empty: 'کالایی با این مشخصات نیست.',
  });
  table = build();
  el.append(tiles, filterBar([search, ...await common(), branches.length > 1 && { name: 'branch_id', label: 'شعبه', type: 'select', options: branches },
    { name: 'state', label: 'وضعیت', type: 'select', options: [{ value: 'available', label: 'موجود' }, { value: 'low', label: 'رو به اتمام' }, { value: 'out', label: 'ناموجود' }] },
    { name: 'date', label: 'موجودی در تاریخ', type: 'date', placeholder: 'امروز' }, { name: 'split', label: 'به تفکیک انبار', type: 'checkbox' }].filter(Boolean), v => {
    const split = v.split ? '1' : '', same = (filters.split ?? '') === split;
    filters = { ...v, split };
    if (same) return table.reload();
    const old = table; table = build(); old.replaceWith(table); // the warehouse column comes and goes
  }), table);
  tiles.style.marginBlockEnd = '14px';
}

async function summaryTab(el) {
  const table = by => dataTable({ title: { warehouse: 'به تفکیک انبار', branch: 'به تفکیک شعبه', category: 'به تفکیک دسته' }[by], pageSize: 200, columns: [{ key: 'name', label: { warehouse: 'انبار', branch: 'شعبه', category: 'دسته' }[by] }, { key: 'items', label: 'تعداد کالا', type: 'num' },
    { key: 'qty', label: 'جمع موجودی', type: 'qty', sum: true }, money() && { key: 'value', label: 'ارزش', type: 'money', sum: true }], load: () => api.get('/api/stock/summary', { by, date }) });
  let date = null;
  const list = [table('warehouse'), (await lookup('branches')).length > 1 && table('branch'), table('category')].filter(Boolean);
  el.append(filterBar([{ name: 'date', label: 'در تاریخ', type: 'date', placeholder: 'امروز' }], v => { date = v.date; list.forEach(t => t.reload()); }), h('div', { class: 'cols', style: { '--min': '420px' } }, list.map(t => card(null, t))));
}

// ---------- movements ----------
const kindCell = r => [KINDS[r.base_kind] ?? r.base_kind, ' ', r.kind === 'reversal' ? badge('برگشت', 'warn') : r.reversed ? badge('باطل‌شده', 'muted') : null];
const kindText = r => (KINDS[r.base_kind] ?? r.base_kind ?? '') + (r.kind === 'reversal' ? ' (برگشت)' : r.reversed ? ' (باطل‌شده)' : '');
const moveColumns = {
  kind: { key: 'base_kind', label: 'نوع', type: 'node', sortable: false, render: r => h('span', { class: 'nowrap' }, r.kind ? kindCell(r) : ''), exportValue: kindText },
  doc: { key: 'doc_number', label: 'سند', type: 'node', sortable: false, render: r => h('span', docLink(r)), exportValue: r => [r.doc_title, r.doc_number].filter(Boolean).join(' ') },
};

async function kardexTab(el, query) {
  const box = h('div', { class: 'stack' }), productId = Number(query.product_id) || null;
  const product = picker({ search: searchProducts, placeholder: 'نام، کد یا بارکد کالا…', onpick: p => p && show(), value: null });
  const f = form([{ name: 'product', label: 'کالا', type: 'custom', input: product, span: 2 }, { name: 'warehouse_id', label: 'انبار', type: 'select', placeholder: 'همهٔ انبارها', options: await lookup('warehouses'), value: Number(query.warehouse_id) || null },
    { name: 'range', label: 'بازه', type: 'daterange', value: 'year' }], { columns: 4 });
  f.classList.add('filters'); f.classList.remove('form');
  f.input('warehouse_id').addEventListener('change', () => show()); f.input('range').addEventListener('change', () => show());
  el.append(f, box);
  let seq = 0;
  async function show() {
    const id = product.value, me = ++seq;
    if (!id) return box.replaceChildren(h('p', { class: 'empty' }, 'کالا را انتخاب کنید یا بارکد آن را اسکن کنید.'));
    const range = f.input('range').value, k = await api.get('/api/stock/kardex', { product_id: id, warehouse_id: f.input('warehouse_id').value, ...range });
    if (me !== seq) return;
    history.replaceState(null, '', link({ tab: 'kardex', product_id: id, ...(f.input('warehouse_id').value ? { warehouse_id: f.input('warehouse_id').value } : {}) }));
    if (!product.item?.label) product.value = { id, label: k.product.name };
    const tile = (label, qty, value, tone) => statTile({ label, value: `${fmt.qty(qty) || 0} ${k.product.unit_name}`, sub: money() ? fmt.money(value, { unit: true }) : null, tone });
    const rows = range.from ? [{ doc_date: range.from, doc_title: 'مانده از قبل', balance_qty: k.opening_qty, balance_value: k.opening_value }, ...k.rows] : k.rows;
    const some = key => k.rows.some(r => r[key]);
    box.replaceChildren(h('div', { class: 'stats' }, tile('مانده از قبل', k.opening_qty, k.opening_value), tile('وارد شده', k.sums.in_qty, k.sums.in_value, 'ok'), tile('خارج شده', k.sums.out_qty, k.sums.out_value), tile('ماندهٔ پایان', k.closing_qty, k.closing_value, 'info')),
      dataTable({ title: `کاردکس ${k.product.name}`, rows, pageSize: 200, landscape: true, rowClass: r => r.reversed || r.kind === 'reversal' ? 'muted' : '', empty: 'در این بازه گردشی نیست.', columns: [
        { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: false }, moveColumns.kind, moveColumns.doc, some('party_name') && { key: 'party_name', label: 'طرف حساب', sortable: false }, !f.input('warehouse_id').value && { key: 'warehouse_name', label: 'انبار', sortable: false },
        { key: 'in_qty', label: 'وارده', type: 'qty', sortable: false, sum: true, render: r => r.in_qty ? fmt.qty(r.in_qty) : '' }, { key: 'out_qty', label: 'صادره', type: 'qty', sortable: false, sum: true, render: r => r.out_qty ? fmt.qty(r.out_qty) : '' }, { key: 'balance_qty', label: 'مانده', type: 'qty', sortable: false },
        money() && { key: 'value', label: 'ارزش گردش', type: 'money', sortable: false }, money() && { key: 'balance_value', label: 'ارزش مانده', type: 'money', sortable: false }, some('lot_no') && { key: 'lot_no', label: 'سری', sortable: false }, some('reason') && { key: 'reason', label: 'شرح', sortable: false }] }));
  }
  if (productId) { product.value = { id: productId, label: '' }; product.item.label = ''; }
  await show();
  if (!productId) product.focus();
  return async code => {
    const hit = await scanProduct(code);
    if (!hit) return toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
    product.value = hit.product; show();
  };
}

async function movementsTab(el) {
  const kinds = [...Object.entries(KINDS).filter(([k]) => !k.startsWith('transfer')), ['transfer', 'انتقال بین انبارها']].map(([value, label]) => ({ value, label }));
  filtered(el, [search, ...await common(), { name: 'kind', label: 'نوع', type: 'select', options: kinds }, { name: 'range', label: 'بازه', type: 'daterange', value: 'month' }], filters => dataTable({
    title: 'همهٔ گردش‌های انبار', landscape: true, columns: [{ key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'code', label: 'کد' }, { key: 'name', label: 'کالا', type: 'node', render: productLink, exportValue: r => r.name }, moveColumns.kind, moveColumns.doc, { key: 'party_name', label: 'طرف حساب' }, { key: 'warehouse_name', label: 'انبار' },
      { key: 'in_qty', label: 'وارده', type: 'qty', sum: true, render: r => r.in_qty ? fmt.qty(r.in_qty) : '' }, { key: 'out_qty', label: 'صادره', type: 'qty', sum: true, render: r => r.out_qty ? fmt.qty(r.out_qty) : '' }, money() && { key: 'value', label: 'ارزش', type: 'money', sum: true }, { key: 'user_name', label: 'کاربر' }],
    rowClass: r => r.reversed || r.kind === 'reversal' ? 'muted' : '', load: p => api.get('/api/stock/movements', { ...filters(), ...p }), empty: 'در این بازه گردشی نیست.',
  }), dateRange({ value: 'month' }).value);
}

async function turnoverTab(el) {
  const pair = (key, label) => [{ key: `${key}_qty`, label, type: 'qty', sum: true, sortable: true }, money() && { key: `${key}_value`, label: `ارزش ${label}`, type: 'money', sum: true, sortable: true }];
  filtered(el, [search, ...await common(), { name: 'range', label: 'بازه', type: 'daterange', value: 'month' }], filters => dataTable({
    title: 'گردش دوره', landscape: true, columns: [{ key: 'code', label: 'کد', sortable: true }, { key: 'name', label: 'کالا', type: 'node', sortable: true, render: productLink, exportValue: r => r.name }, { key: 'unit_name', label: 'واحد' }, ...pair('opening', 'اول دوره'), ...pair('in', 'وارده'), ...pair('out', 'صادره'), ...pair('closing', 'پایان دوره')],
    load: p => api.get('/api/stock/turnover', { ...filters(), ...p }), empty: 'در این بازه گردشی نیست.',
  }), dateRange({ value: 'month' }).value);
}

// ---------- reports ----------
async function lowTab(el) {
  filtered(el, [search, (await common())[1]], filters => dataTable({
    title: 'کالاهای رو به اتمام', columns: [{ key: 'code', label: 'کد', sortable: true }, { key: 'name', label: 'کالا', type: 'node', sortable: true, render: productLink, exportValue: r => r.name }, { key: 'category_name', label: 'دسته', sortable: true }, { key: 'total_qty', label: 'موجودی', type: 'qty' }, { key: 'min_stock', label: 'حداقل', type: 'qty', sortable: true },
      { key: 'shortage', label: 'کمبود تا حداقل', type: 'qty', sortable: true }, { key: 'unit_name', label: 'واحد' }, { key: 'state', label: 'وضعیت', type: 'badge', tones: STOCK }],
    toolbar: [button('پیشنهاد خرید', { icon: 'truck', onclick: () => go(link({ tab: 'reorder' })) })], load: p => api.get('/api/stock', { state: 'low', ...filters(), ...p }), empty: 'همهٔ کالاها بیشتر از حداقل موجودی دارند.',
  }));
}

async function reorderTab(el) {
  const chosen = new Map(), total = h('strong');
  let filters = {};
  const sums = () => { const n = [...chosen.values()].filter(q => q > 0).length; order.disabled = !n; total.textContent = n ? `${fmt.num(n)} کالا انتخاب شده` : 'کالایی انتخاب نشده'; };
  const order = button('ساخت سفارش خرید', { icon: 'truck', primary: true, onclick: () => {
    const items = [...chosen].filter(([, qty]) => qty > 0).map(([product_id, qty]) => ({ product_id, qty }));
    go(`#/purchase-orders/new?${new URLSearchParams({ ...(filters.supplier_id ? { supplier_id: filters.supplier_id } : {}), items: JSON.stringify(items) })}`);
  } });
  const table = dataTable({
    title: 'پیشنهاد خرید', pageSize: 100, landscape: true, toolbar: [total, can('purchases.create') && order],
    columns: [{ key: 'pick', label: '', type: 'node', render: r => h('input', { type: 'checkbox', checked: chosen.has(r.product_id), 'aria-label': `انتخاب ${r.name}`, onchange: e => { e.target.checked ? chosen.set(r.product_id, r.suggest_qty) : chosen.delete(r.product_id); sums(); } }) },
      { key: 'name', label: 'کالا', type: 'node', render: r => h('div', { style: { minWidth: '170px' } }, productLink(r), ' ', h('small', { class: 'muted' }, r.unit_name)), exportValue: r => `${r.name} (${r.unit_name})` }, { key: 'qty', label: 'موجودی', type: 'qty' }, { key: 'sold', label: 'فروش دوره', type: 'qty' }, { key: 'daily_sales', label: 'میانگین روزانه', type: 'qty' },
      { key: 'days_of_cover', label: 'چند روز کافی است', type: 'num', render: r => r.days_of_cover === null ? 'بدون فروش' : fmt.num(r.days_of_cover) }, { key: 'min_stock', label: 'حداقل', type: 'qty' }, { key: 'on_order', label: 'در راه', type: 'qty' },
      { key: 'suggest_qty', label: 'تعداد پیشنهادی', type: 'qty', render: r => qtyInput({ value: r.suggest_qty, 'aria-label': `تعداد خرید ${r.name}`, style: { width: '100px' }, onchange: e => { r.suggest_qty = e.target.value ?? 0; if (chosen.has(r.product_id)) chosen.set(r.product_id, r.suggest_qty); sums(); } }) },
      { key: 'last_supplier', label: 'آخرین تأمین‌کننده' }, money() && { key: 'last_price', label: 'آخرین قیمت', type: 'money' }],
    load: async () => { const r = await api.get('/api/stock/reorder', filters); chosen.clear(); r.rows.forEach(x => chosen.set(x.product_id, x.suggest_qty)); sums(); return r; }, empty: 'با این فروش و موجودی، فعلاً خریدی لازم نیست.',
  });
  el.append(h('p', { class: 'hint' }, 'پیشنهاد = فروش روزانه × روزهای پوشش + حداقل موجودی − موجودی − سفارش‌های در راه، گردشده به بالا.'),
    filterBar([{ name: 'days', label: 'فروش چند روز گذشته؟', type: 'number', value: 30 }, { name: 'cover', label: 'برای چند روز خرید شود؟', type: 'number', value: 30 }, search, ...await common(), can('suppliers.view') && { name: 'supplier_id', label: 'آخرین تأمین‌کننده', type: 'select', options: await lookup('suppliers') }].filter(Boolean), v => { filters = v; table.reload(); }), table);
}

async function stagnantTab(el) {
  const n = Number(state.settings.stagnant_days) || 90;
  filtered(el, [{ name: 'days', label: 'بدون فروش در چند روز؟', type: 'number', value: n }, search, ...await common()], filters => dataTable({
    title: 'کالاهای راکد', columns: [{ key: 'code', label: 'کد' }, { key: 'name', label: 'کالا', type: 'node', render: productLink, exportValue: r => r.name }, { key: 'category_name', label: 'دسته' }, { key: 'qty', label: 'موجودی', type: 'qty' }, { key: 'unit_name', label: 'واحد' },
      money() && { key: 'value', label: 'پول خوابیده', type: 'money', sum: true }, { key: 'last_sale', label: 'آخرین فروش', type: 'date', render: r => r.last_sale ? fmt.date(r.last_sale) : 'بدون فروش' }, { key: 'in_since', label: 'در انبار از', type: 'date' }, { key: 'idle_days', label: 'روز بدون فروش', type: 'num' }],
    pageSize: 100, load: () => api.get('/api/stock/stagnant', filters()), empty: 'کالای راکدی نیست.',
  }));
}

async function expiryTab(el) {
  const n = Number(state.settings.alert_expiry_days) || 90;
  filtered(el, [{ name: 'days', label: 'تا چند روز دیگر؟', type: 'number', value: n }, { name: 'state', label: 'وضعیت', type: 'select', options: [{ value: 'expired', label: 'فقط تاریخ‌گذشته' }] }, search, ...await common()], filters => dataTable({
    title: 'تاریخ انقضا', columns: [{ key: 'expiry_date', label: 'انقضا', type: 'date' }, { key: 'state', label: 'وضعیت', type: 'badge', render: r => r.state === 'expired' ? badge('تاریخ گذشته', 'bad') : badge(r.days_left ? `${fmt.num(r.days_left)} روز مانده` : 'امروز آخرین روز است', 'warn') }, { key: 'name', label: 'کالا', type: 'node', render: productLink, exportValue: r => r.name },
      { key: 'lot_no', label: 'سری ساخت' }, { key: 'warehouse_name', label: 'انبار' }, { key: 'qty', label: 'تعداد', type: 'qty' }, { key: 'unit_name', label: 'واحد' }, money() && { key: 'value', label: 'ارزش', type: 'money', sum: true }],
    actions: [{ label: 'ثبت ضایعات', icon: 'trash', danger: true, show: () => can('stock.docs'), run: r => go(`#/stock-docs/new?${new URLSearchParams({ kind: 'waste', reason: 'تاریخ گذشته', warehouse_id: r.warehouse_id, items: JSON.stringify([{ product_id: r.product_id, qty: r.qty, lot_no: r.lot_no }]) })}`) }],
    pageSize: 100, load: () => api.get('/api/stock/expiry', filters()), empty: 'در این بازه کالایی منقضی نمی‌شود.',
  }));
}

function serialsTab(el) {
  const box = h('div', { class: 'stack' });
  let timer, seq = 0;
  const find = async q => {
    const me = ++seq;
    if (q.trim().length < 2) return box.replaceChildren(h('p', { class: 'empty' }, 'شمارهٔ سریال را اسکن کنید یا چند نویسه از آن را بنویسید.'));
    try {
      const r = await api.get('/api/stock/serials', { q });
      if (me !== seq) return;
      box.replaceChildren(...(r.rows.length ? r.rows.map(serialCard) : [h('p', { class: 'empty' }, 'سریالی با این شماره پیدا نشد.')]));
    } catch (e) { toast(e.message, 'error'); }
  };
  const input = h('input', { class: 'input', type: 'search', dir: 'ltr', autocomplete: 'off', oninput: () => { clearTimeout(timer); timer = setTimeout(() => find(input.value), 300); }, onkeydown: e => { if (e.key === 'Enter') { clearTimeout(timer); find(input.value); input.select(); } } });
  el.append(h('div', { style: { maxWidth: '420px', marginBlockEnd: '14px' } }, field('شمارهٔ سریال', input)), box);
  find(''); setTimeout(() => input.focus()); // the tab is not in the page yet
  return code => { input.value = code; find(code); };
}
const serialCard = r => card(null, h('div', { class: 'page-head', style: { marginBlockEnd: '8px' } }, h('h2', h('span', { class: 'ltr' }, r.serial), ' · ', productLink(r)), badge(r.status === 'in_stock' ? `در ${r.warehouse_name}` : r.sale ? 'فروخته‌شده' : 'خارج از انبار', r.status === 'in_stock' ? 'ok' : 'info')),
  kv([['خرید', r.purchase && [docLink(r.purchase), `، ${fmt.date(r.purchase.doc_date)} از ${r.purchase.party_name}`]], ['فروش', r.sale && [docLink(r.sale), `، ${fmt.date(r.sale.doc_date)} به ${r.sale.party_name}`]]]),
  h('ol', { style: { marginBlockStart: '8px' } }, r.moves.map(m => h('li', { class: m.reversed ? 'muted' : '' }, `${fmt.date(m.doc_date)} · ${KINDS[m.kind] ?? m.kind} · ${m.warehouse_name} · `, docLink(m), m.reversed ? ' (باطل‌شده)' : ''))));

export default { title: 'موجودی انبار', render(el, { query }) {
  let onCode = null;
  const scan = {};
  const TABS = [['stock', 'موجودی', stockTab], ['summary', 'خلاصهٔ انبارها', summaryTab], ['kardex', 'کاردکس کالا', kardexTab], ['movements', 'همهٔ گردش‌ها', movementsTab], ['turnover', 'گردش دوره', turnoverTab], ['low', 'رو به اتمام', lowTab], ['reorder', 'پیشنهاد خرید', reorderTab],
    ['stagnant', 'کالاهای راکد', stagnantTab], ['expiry', 'تاریخ انقضا', expiryTab], ['serials', 'جستجوی سریال', serialsTab]];
  const first = TABS.some(t => t[0] === query.tab) ? query.tab : 'stock';
  const view = tabs(TABS.map(([key, label, run]) => ({ key, label, render: async panel => { scan[key] = await run(panel, key === first ? query : {}); if (view?.value === key || !view) onCode = scan[key]; } })),
    { value: first, onchange: key => { onCode = scan[key]; history.replaceState(null, '', link({ tab: key })); } });
  el.append(pageHead('موجودی انبار', { actions: [can('stock.docs') && { label: 'سند انبار', icon: 'plus', run: () => go('#/stock-docs') }, can('stock.count') && { label: 'انبارگردانی', icon: 'check', run: () => go('#/stock-count') }].filter(Boolean) }), view);
  return pageScan(async code => { // a scan opens the kardex of that product, or goes to the tab that waits for one
    try {
      if (onCode) return await onCode(code);
      const hit = await scanProduct(code);
      hit ? go(link({ tab: 'kardex', product_id: hit.product.id })) : toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
    } catch (e) { toast(e.message, 'error'); }
  });
} };
