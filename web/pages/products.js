import { h, api, can, go, fmt, state, button, badge, card, statTile, pageHead, filterBar, dataTable, tabs, menu, confirmBox, toast, onScan, barcodeSVG, attachmentsBox, historyBox, emptyState, lookup } from '../ui.js';
import { categoryOptions, thumb, stockText, stockTone } from './products/common.js';
import { quickAdd, renderForm } from './products/form.js';

const parts = { // address → page
  new: (el, p) => renderForm(el, null, { copy: p.query.copy }),
  import: async el => (await import('./products/import.js')).renderImport(el),
  prices: async (el, p) => (await import('./products/prices.js')).renderBulkPrice(el, p.query),
  discounts: async el => (await import('./products/discounts.js')).renderDiscounts(el),
  lists: async (el, p) => (await import('./products/lists.js')).renderLists(el, p.query),
};
export default {
  title: 'کالاها',
  render(el, p) {
    if (p.id && !/^\d+$/.test(p.id) && !can('products.edit')) throw Object.assign(new Error('شما به این بخش دسترسی ندارید.'), { name: 'ApiError' });
    if (parts[p.id]) return parts[p.id](el, p);
    if (p.path[1] === 'edit' && can('products.edit')) return renderForm(el, p.id);
    return p.id ? renderDetail(el, p.id) : renderList(el, p.query);
  },
};

function renderList(el, query) {
  const edit = can('products.edit'), cost = can('products.cost'), chosen = new Map();
  const filters = filterBar([
    { name: 'q', label: 'جستجو', placeholder: 'نام، کد، مدل، برند یا بارکد', value: query.q },
    { name: 'category_id', label: 'دسته', type: 'select', options: categoryOptions(), value: query.category_id },
    { name: 'brand_id', label: 'برند', type: 'select', options: lookup('brands'), value: query.brand_id },
    { name: 'stock', label: 'موجودی', type: 'select', value: query.stock, options: [{ value: 'in', label: 'موجود' }, { value: 'low', label: 'رو به اتمام' }, { value: 'out', label: 'تمام‌شده' }] },
    { name: 'has_expiry', label: 'انقضا', type: 'select', value: query.has_expiry, options: [{ value: '1', label: 'تاریخ‌دار' }] },
    { name: 'active', label: 'وضعیت', type: 'select', value: query.active ?? '1', options: [{ value: '1', label: 'فعال' }, { value: '0', label: 'غیرفعال' }] },
  ], () => {
    const v = filters.values(), q = new URLSearchParams(Object.entries({ ...v, active: v.active ?? 'all' }).filter(([, x]) => x)); // the address keeps the filters for the way back
    history.replaceState(null, '', `#/products?${q}`);
    table.reload();
  });
  for (const [i, f] of [...filters.children].entries()) f.style.flex = i ? '1 1 130px' : '2 1 220px';

  const picked = h('div', { class: 'toolbar', role: 'status' });
  const showPicked = () => {
    const ids = [...chosen.keys()].join(',');
    picked.replaceChildren(...(chosen.size ? [h('span', `${fmt.num(chosen.size)} کالا انتخاب شده`), button('چاپ برچسب', { icon: 'barcode', onclick: () => go(`#/labels?items=${ids}`) }),
      edit && button('تغییر قیمت', { icon: 'percent', onclick: () => go(`#/products/prices?ids=${ids}`) }), button('لغو انتخاب', { ghost: true, onclick: () => { chosen.clear(); showPicked(); table.reload({ keepPage: true }); } })].filter(Boolean) : []));
  };
  const table = dataTable({
    exportName: 'کالاها', empty: h('div', emptyState('کالایی با این مشخصات پیدا نشد.', edit && { label: 'ثبت کالای جدید', icon: 'plus', run: () => add() })),
    load: p => { const v = filters.values(); return api.get('/api/products', { ...v, ...p }); },
    onrow: r => go(`#/products/${r.id}`), rowClass: r => r.active ? '' : 'muted', toolbar: [picked],
    columns: [
      { key: 'pick', label: '', type: 'node', width: 36, render: r => h('input', { type: 'checkbox', 'aria-label': `انتخاب ${r.name}`, checked: chosen.has(r.id), onchange: e => { e.target.checked ? chosen.set(r.id, r) : chosen.delete(r.id); showPicked(); } }) },
      { key: 'image', label: '', type: 'node', width: 52, render: r => thumb(r.image_id) },
      { key: 'code', label: 'کد', sortable: true, render: r => h('span', { class: 'ltr' }, r.code) },
      { key: 'name', label: 'نام کالا', sortable: true, render: r => h('div', { style: { minWidth: '170px' } }, h('span', { class: 'strong' }, r.name), ' ', !r.active && badge('غیرفعال'), (r.model || r.brand_name) && h('div', { class: 'hint' }, [r.brand_name, r.model].filter(Boolean).join(' · '))), },
      { key: 'category_name', label: 'دسته', sortable: true },
      { key: 'stock', label: 'موجودی', type: 'qty', sortable: true, render: r => badge(stockText(r), stockTone(r)) },
      cost && { key: 'purchase_price', label: 'قیمت خرید', type: 'money', sortable: true },
      { key: 'sale_price', label: 'قیمت فروش', type: 'money', sortable: true, render: r => r.sale_price ? fmt.money(r.sale_price) : badge('ندارد', 'warn') },
      cost && { key: 'stock_value', label: 'ارزش موجودی', type: 'money', sum: true, sortable: true },
      { key: 'barcode', label: 'بارکد', render: r => h('span', { class: 'ltr' }, r.barcode ?? '') },
    ],
    actions: [
      { label: 'ویرایش', icon: 'edit', show: () => edit, run: r => go(`#/products/${r.id}/edit`) },
      { label: 'چاپ برچسب', icon: 'barcode', run: r => go(`#/labels?items=${r.id}`) },
    ],
  });
  const add = barcode => quickAdd({ barcode, onsaved: () => table.reload() });
  const moreBtn = button('کارهای گروهی', { icon: 'more', 'aria-haspopup': 'menu', onclick: () => menu(moreBtn, [
    { label: 'ورود فهرست از اکسل', icon: 'excel', run: () => go('#/products/import') },
    { label: 'تغییر گروهی قیمت', icon: 'percent', run: () => go('#/products/prices') },
    { label: 'تخفیف‌های خودکار', icon: 'percent', run: () => go('#/products/discounts') },
    { label: 'دسته، برند، واحد و سطح قیمت', icon: 'tag', run: () => go('#/products/lists') },
  ]) });
  el.append(pageHead('کالاها', { actions: [edit && button('کالای جدید', { primary: true, icon: 'plus', onclick: () => add() }), button('چاپ برچسب', { icon: 'barcode', onclick: () => go('#/labels') }), edit && moreBtn].filter(Boolean) }), filters, table);
  return onScan(async code => {
    try {
      const r = (await api.get('/api/pick/products', { q: code, limit: 2 }))[0];
      if (r?.exact) return go(`#/products/${r.id}`);
      if (edit && await confirmBox(`کالایی با بارکد ${code} ثبت نشده است. کالای جدیدی با این بارکد ثبت می‌کنید؟`, { okLabel: 'ثبت کالا' })) add(code);
      else if (!edit) toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
    } catch (e) { toast(e.message, 'error'); }
  });
}

async function renderDetail(el, id) {
  const p = await api.get(`/api/products/${id}`), edit = can('products.edit'), cost = can('products.cost');
  const again = () => go(`#/products/${id}`);
  const activate = async active => {
    if (!active && p.stock_qty > 0 && !await confirmBox(`هنوز ${fmt.qty(p.stock_qty)} ${p.unit_name} از «${p.name}» موجود است. با غیرفعال کردن، این کالا در فروش و خرید دیده نمی‌شود، ولی موجودی و گزارش‌هایش می‌ماند. ادامه می‌دهید؟`, { okLabel: 'غیرفعال کن' })) return;
    await api.post(`/api/products/${id}/active`, { active });
    toast(active ? 'کالا فعال شد.' : 'کالا غیرفعال شد.'); again();
  };
  const remove = async () => {
    if (p.used) {
      if (!p.active) return toast(`«${p.name}» در سندها استفاده شده و حذف نمی‌شود. هم‌اکنون غیرفعال است.`, 'info');
      if (await confirmBox(`«${p.name}» در سندها استفاده شده و حذف نمی‌شود. به جای حذف، آن را غیرفعال می‌کنید؟ کالای غیرفعال در فروش و خرید دیده نمی‌شود.`, { okLabel: 'غیرفعال کن' })) await activate(false);
      return;
    }
    if (!await confirmBox(`کالای «${p.name}» برای همیشه حذف شود؟`, { danger: true, okLabel: 'حذف کالا' })) return;
    await api.del(`/api/products/${id}`);
    toast('کالا حذف شد.'); go('#/products');
  };
  const more = button('کارهای بیشتر', { icon: 'more', 'aria-haspopup': 'menu', onclick: () => menu(more, [
    edit && { label: 'رونوشت از این کالا', icon: 'copy', run: () => go(`#/products/new?copy=${id}`) },
    edit && !p.barcodes.length && { label: 'ساخت بارکد داخلی', icon: 'barcode', run: async () => { await api.post('/api/products/barcodes', { ids: [p.id] }); toast('بارکد ساخته شد.'); again(); } },
    edit && { label: p.active ? 'غیرفعال کردن' : 'فعال کردن', icon: p.active ? 'pause' : 'play', run: () => activate(!p.active) },
    can('products.delete') && { label: 'حذف کالا', icon: 'trash', danger: true, run: remove },
  ]) });
  const avg = p.stock_qty > 0 ? Math.round(p.stock_value * 1000 / p.stock_qty) : null;
  const margin = cost && p.purchase_price > 0 && p.sale_price > 0 ? Math.round((p.sale_price - p.purchase_price) * 10000 / p.purchase_price) : null;
  el.append(
    pageHead(p.name, { sub: h('span', 'کد ', h('span', { class: 'ltr' }, p.code), [p.brand_name, p.model, p.category_name].filter(Boolean).map(x => ` · ${x}`), !p.active && [' ', badge('غیرفعال')]), actions: [
      edit && button('ویرایش', { primary: true, icon: 'edit', onclick: () => go(`#/products/${id}/edit`) }),
      button('چاپ برچسب', { icon: 'barcode', onclick: () => go(`#/labels?items=${id}`) }),
      !p.is_service && can('stock.view') && button('گردش کالا', { icon: 'swap', onclick: () => go(`#/stock?tab=kardex&product_id=${id}`) }),
      (edit || can('products.delete')) && more].filter(Boolean) }),
    h('div', { class: 'stats' },
      statTile({ label: 'موجودی', value: stockText({ ...p, stock: p.stock_qty }), tone: stockTone({ ...p, stock: p.stock_qty }), sub: p.min_stock > 0 ? `حداقل: ${fmt.qty(p.min_stock)}` : null }),
      statTile({ label: 'قیمت فروش', value: fmt.money(p.sale_price, { unit: true }), sub: p.discount_rate ? `تخفیف ${fmt.percent(p.discount_rate)}` : null }),
      cost && statTile({ label: 'قیمت خرید', value: fmt.money(p.purchase_price, { unit: true }), sub: margin === null ? null : `${margin < 0 ? 'زیان' : 'سود'} فروش: ${fmt.percent(Math.abs(margin))}`, tone: margin < 0 ? 'bad' : '' }),
      cost && !p.is_service && statTile({ label: 'ارزش موجودی', value: fmt.money(p.stock_value, { unit: true }), sub: avg === null ? null : `میانگین بهای هر ${p.unit_name}: ${fmt.money(avg)}` })),
    tabs([
      { key: 'info', label: 'مشخصات', render: () => info(p) },
      !p.is_service && { key: 'stock', label: 'موجودی و سری‌ها', render: () => stockPanel(p) },
      { key: 'prices', label: 'تاریخچهٔ قیمت', render: () => dataTable({ exportName: `قیمت‌های ${p.name}`, empty: 'هنوز قیمتی ثبت نشده است.', load: q => api.get(`/api/products/${id}/prices`, q), columns: [
        { key: 'at', label: 'زمان', type: 'datetime' }, { key: 'field_name', label: 'نوع قیمت' }, { key: 'old_price', label: 'قیمت قبلی', type: 'money' }, { key: 'new_price', label: 'قیمت جدید', type: 'money' }, { key: 'diff', label: 'تفاوت', type: 'money' }, { key: 'reason', label: 'دلیل' }, { key: 'username', label: 'کاربر' }] }) },
      can('purchases.view') && { key: 'buys', label: 'خریدها', render: () => trade(p, 'purchases', 'تأمین‌کننده', cost) },
      can('sales.view') && { key: 'sells', label: 'فروش‌ها', render: () => trade(p, 'sales', 'مشتری', cost) },
      { key: 'files', label: 'پیوست‌ها', render: () => attachmentsBox('product', p.id, { readonly: !edit }) },
      { key: 'history', label: 'تاریخچهٔ تغییر', render: () => historyBox('product', p.id) },
    ].filter(Boolean)));
}

function info(p) {
  const row = (label, value) => value === null || value === undefined || value === '' ? null : [h('dt', label), h('dd', value)];
  return h('div', { class: 'split' },
    h('div', { class: 'stack' },
      card('مشخصات', h('dl', { class: 'kv' }, row('واحد', p.unit_name), p.units.map(u => row(`هر ${u.unit_name}`, `${fmt.qty(u.factor)} ${p.unit_name}`)), p.prices.map(x => row(`قیمت ${x.level_name}`, fmt.money(x.price, { unit: true }))),
        row('مالیات', p.is_service || state.settings.tax_enabled === '1' || p.tax_rate !== null ? (p.tax_rate === null ? 'طبق تنظیمات برنامه' : fmt.percent(p.tax_rate)) : null),
        row('پیگیری', [p.track_expiry && 'تاریخ انقضا', p.track_serial && 'شمارهٔ سریال'].filter(Boolean).join(' و ')), p.attrs.map(a => row(a.name, a.value)), row('آخرین تغییر', fmt.dateTime(p.updated_at)))),
      p.description && card('توضیحات', h('p', { style: { whiteSpace: 'pre-line' } }, p.description))),
    h('div', { class: 'stack' }, p.image_id && card(null, h('div', { style: { textAlign: 'center' } }, thumb(p.image_id, 240))),
      card('بارکدها', p.barcodes.length ? p.barcodes.map(b => h('div', { style: { textAlign: 'center', overflow: 'hidden' } }, b.unit_name && h('div', { class: 'hint' }, `بارکد ${b.unit_name}`), barcodeSVG(b.barcode, { height: 44 }))) : h('p', { class: 'hint' }, 'بارکدی ثبت نشده است.'))));
}

function stockPanel(p) {
  const near = r => r.expiry_date && (new Date(r.expiry_date) - Date.now()) / 86400000;
  const days = Number(state.settings.alert_expiry_days) || 90;
  return h('div', { class: 'stack' },
    dataTable({ title: 'موجودی انبارها', rows: p.stock, empty: 'این کالا در هیچ انباری موجود نیست.', columns: [{ key: 'warehouse_name', label: 'انبار' }, { key: 'qty', label: `موجودی (${p.unit_name})`, type: 'qty', sum: true }, can('products.cost') && { key: 'value', label: 'ارزش', type: 'money', sum: true }] }),
    p.batches.length > 0 && dataTable({ title: 'سری‌های ساخت و انقضا', rows: p.batches, columns: [{ key: 'warehouse_name', label: 'انبار' }, { key: 'lot_no', label: 'سری ساخت' }, { key: 'mfg_date', label: 'تاریخ تولید', type: 'date' }, { key: 'expiry_date', label: 'تاریخ انقضا', type: 'date' },
      { key: 'state', label: 'وضعیت', type: 'badge', render: r => !r.expiry_date ? '' : near(r) < 0 ? badge('گذشته', 'bad') : near(r) <= days ? badge('نزدیک انقضا', 'warn') : badge('سالم', 'ok') }, { key: 'qty', label: 'موجودی', type: 'qty', sum: true }] }),
    p.serials.length > 0 && dataTable({ title: 'سریال‌های موجود', rows: p.serials, columns: [{ key: 'serial', label: 'شمارهٔ سریال', render: r => h('span', { class: 'ltr' }, r.serial) }, { key: 'warehouse_name', label: 'انبار' }] }));
}

const trade = (p, kind, party, cost) => dataTable({
  exportName: `${kind === 'sales' ? 'فروش' : 'خرید'} ${p.name}`, empty: kind === 'sales' ? 'این کالا هنوز فروخته نشده است.' : 'این کالا هنوز خریداری نشده است.', load: q => api.get(`/api/products/${p.id}/${kind}`, q), onrow: r => go(`#/${kind}/${r.doc_id}`),
  columns: [{ key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'number', label: 'فاکتور' }, { key: 'party_name', label: party }, { key: 'unit_qty', label: 'تعداد', type: 'qty', render: r => `${fmt.qty(r.unit_qty)} ${r.unit_name}` },
    (kind === 'sales' || cost) && { key: 'price', label: 'قیمت', type: 'money' }, (kind === 'sales' || cost) && { key: 'net', label: 'مبلغ پس از تخفیف', type: 'money', sum: true },
    cost && { key: 'cost', label: kind === 'sales' ? 'بهای تمام‌شده' : 'بهای ورود به انبار', type: 'money', sum: true }, { key: 'returned_qty', label: 'مرجوعی', type: 'qty', sum: true, render: r => r.returned_qty ? badge(fmt.qty(r.returned_qty), 'warn') : '' }],
});
