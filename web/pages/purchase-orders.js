// Orders to suppliers: list, form, detail, turning an order into a purchase.
import { h, api, can, fmt, go, button, badge, card, confirmBox, toast, busy, statTile, tabs, pageHead, emptyState, errorPanel, filterBar, dataTable, form, qtyInput, moneyInput, jalali, newRequestId, searchSuppliers, searchProducts, onScan, enterNext, historyBox } from '../ui.js';
import { cost, kv, table, num, nameCell, supplierPicker, supplierOf, productPicker, lineAmount, orderBadges, saveBar, saveKey, enter, rowIcon, payState } from './purchases/common.js';
import { printOrder } from '../print/purchases.js';

const pending = o => o.status === 'open' || o.status === 'partial';

function listPage(el, query) {
  const bar = filterBar([
    { name: 'q', label: 'جستجو', placeholder: 'شماره یا تأمین‌کننده' }, { name: 'range', label: 'تاریخ سفارش', type: 'daterange', value: 'all' },
    { name: 'supplier_id', label: 'تأمین‌کننده', type: 'picker', search: searchSuppliers, placeholder: 'همه', value: query.supplier_id ? Number(query.supplier_id) : null },
    { name: 'status', label: 'وضعیت', type: 'select', value: query.status ?? null, options: [['pending', 'هنوز کامل نرسیده'], ['overdue', 'دیرکرد تحویل'], ['open', 'در انتظار'], ['partial', 'بخشی رسیده'], ['received', 'کامل رسیده'], ['cancelled', 'لغوشده']].map(([value, label]) => ({ value, label })) },
  ], () => list.reload());
  const list = dataTable({
    exportName: 'سفارش‌های خرید', onrow: r => go(`#/purchase-orders/${r.id}`), rowClass: r => r.status === 'cancelled' ? 'muted' : null,
    empty: emptyState('سفارشی با این شرایط پیدا نشد.', can('purchases.create') && { label: 'سفارش تازه', icon: 'plus', run: () => go('#/purchase-orders/new') }),
    load: p => { const { range, ...v } = bar.values(); return api.get('/api/purchase-orders', { ...v, from: range.from, to: range.to, ...p }); },
    columns: [{ key: 'number', label: 'شماره', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'supplier_name', label: 'تأمین‌کننده', sortable: true }, { key: 'expected_date', label: 'تاریخ تحویل', type: 'date', sortable: true }, { key: 'item_count', label: 'ردیف', type: 'num' },
      { key: 'progress', label: 'رسیده', type: 'percent' }, cost() && { key: 'total', label: 'مبلغ', type: 'money', sum: true, sortable: true }, { key: 'status', label: 'وضعیت', render: orderBadges }],
    actions: [{ label: 'رسید کالا و ثبت خرید', icon: 'truck', show: r => pending(r) && can('purchases.create'), run: r => go(`#/purchases/new?order=${r.id}`) }, { label: 'ویرایش', icon: 'edit', show: r => r.status !== 'cancelled' && can('purchases.edit') && cost(), run: r => go(`#/purchase-orders/${r.id}/edit`) }, { label: 'چاپ', icon: 'print', run: async r => printOrder(await api.get(`/api/purchase-orders/${r.id}`)) }],
  });
  el.append(pageHead('سفارش خرید', { actions: [can('purchases.create') && button('سفارش تازه', { primary: true, icon: 'plus', onclick: () => go('#/purchase-orders/new') })] }), bar, list);
}

/** Products asked for in ?items=[{product_id,qty}], e.g. from the reorder list of the stock page. */
async function wanted(text) {
  let list;
  try { list = JSON.parse(text).filter(i => i.product_id && i.qty > 0); } catch { toast('فهرست کالاهای پیشنهادی خوانده نشد.', 'error'); return []; }
  const { rows } = list.length ? await api.get('/api/products', { ids: list.map(i => i.product_id).join(','), limit: 1000 }) : { rows: [] };
  const found = list.map(i => ({ product: rows.find(r => r.id === i.product_id), qty: i.qty })).filter(i => i.product);
  if (found.length < list.length) toast(`${fmt.num(list.length - found.length)} کالای این فهرست پیدا نشد و در سفارش نیامد.`, 'error');
  return found;
}

async function orderForm(el, query, old) {
  const start = old ? old.items.map(i => ({ product: { id: i.product_id, name: i.product_name, unit_name: i.unit_name, stock: i.stock }, qty: i.qty, price: i.price, received: i.received_qty })) : query.items ? await wanted(query.items) : [];
  const supplier = old ? { id: old.supplier_id, label: old.supplier_name } : await supplierOf(query);
  const requestId = newRequestId();
  let rows = [];
  const head = form([
    { name: 'supplier_id', label: 'تأمین‌کننده', type: 'custom', required: true, span: 2, input: supplierPicker({ value: supplier }), validate: v => v ? null : 'تأمین‌کننده را انتخاب کنید.' },
    { name: 'doc_date', label: 'تاریخ سفارش', type: 'date', required: true, value: old?.doc_date ?? jalali.today(), validate: v => v > jalali.today() ? 'تاریخ نمی‌تواند بعد از امروز باشد.' : null },
    { name: 'expected_date', label: 'تاریخ تحویل', type: 'date', value: old?.expected_date, validate: (v, all) => v && v < all.doc_date ? 'تاریخ تحویل قبل از تاریخ سفارش است.' : null },
    { name: 'note', label: 'توضیح', value: old?.note, span: old ? 2 : 'full' }, old && { name: 'reason', label: 'دلیل ویرایش', span: 2 }], { columns: 4, onsubmit: () => add.focus() });
  const body = h('tbody'), grand = h('strong', { class: 'n', style: { fontSize: '18px' } });
  const add = productPicker({ onpick: p => { if (p.is_service) toast('برای خدمات سفارش خرید لازم نیست.', 'info'); else enter(addRow({ product: p }).qty); } });
  const wrap = h('div', { class: 'table-wrap' }, h('table', { class: 'lines' }, h('thead', h('tr', ['', 'کالا', 'موجودی', 'تعداد', 'واحد', 'قیمت واحد', 'جمع', ''].map(t => h('th', { scope: 'col' }, t)))), body));
  const nothing = h('p', { class: 'hint' }, 'کالاهایی را که می‌خواهید سفارش بدهید جست‌وجو کنید یا بارکدشان را بخوانید.');
  function addRow(v) {
    const p = v.product, r = { product: p };
    r.qty = qtyInput({ value: v.qty ?? 1000, 'aria-label': `تعداد، ${p.name}` });
    r.price = moneyInput({ value: (v.price ?? p.purchase_price) || null, 'aria-label': `قیمت واحد، ${p.name}` });
    r.no = h('td', { class: 'n muted' }); r.total = h('td', { class: 'n' });
    r.tr = h('tr', r.no, h('td', { style: { minWidth: '200px' } }, h('div', p.name), v.received > 0 && h('div', { class: 'hint' }, `${fmt.qty(v.received)} رسیده`)), num(fmt.qty(p.stock)), h('td', r.qty), h('td', p.unit_name), h('td', r.price), r.total,
      h('td', { class: 'row-actions' }, rowIcon('trash', `حذف ${p.name}`, () => { rows = rows.filter(x => x !== r); r.tr.remove(); show(); add.focus(); }, true)));
    enterNext(r.tr, () => add.focus());
    rows.push(r); body.append(r.tr); show();
    return r;
  }
  function show() {
    wrap.hidden = !rows.length; nothing.hidden = !!rows.length;
    let sum = 0;
    rows.forEach((r, i) => { const n = lineAmount(r.price.value, r.qty.value); sum += n; r.no.textContent = i + 1; r.total.textContent = fmt.money(n); });
    grand.textContent = fmt.money(sum, { unit: true });
  }
  body.addEventListener('input', show);
  const saveBtn = button('ذخیره (F9)', { primary: true, icon: 'check', onclick: () => save() });
  const save = () => busy(saveBtn, async () => {
    if (!head.validate()) return;
    if (!rows.length) { toast('دست‌کم یک کالا اضافه کنید.', 'error'); add.focus(); return; }
    const lame = rows.find(r => !r.qty.value);
    if (lame) { toast(`تعداد «${lame.product.name}» را وارد کنید.`, 'error'); lame.qty.focus(); return; }
    const v = head.values(), data = { ...v, expected_date: v.expected_date ?? '', items: rows.map(r => ({ product_id: r.product.id, qty: r.qty.value, price: r.price.value ?? 0 })) };
    const res = old ? await api.put(`/api/purchase-orders/${old.id}`, data, { requestId }) : await api.post('/api/purchase-orders', data, { requestId });
    toast(old ? 'سفارش ویرایش شد.' : `سفارش ${res.number} ثبت شد.`);
    go(`#/purchase-orders/${res.id}`);
  });
  const stopKey = saveKey(save), stopScan = onScan(async code => {
    try {
      const p = (await searchProducts(code)).find(x => x.exact);
      if (!p) return toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
      const r = rows.find(x => x.product.id === p.id);
      if (r) { r.qty.value += 1000; show(); } else addRow({ product: p });
    } catch (e) { toast(e.message, 'error'); }
  });
  el.append(pageHead(old ? `ویرایش سفارش ${old.number}` : 'سفارش خرید تازه', { actions: [button('انصراف', { onclick: () => history.back() })] }),
    h('div', { class: 'stack' }, card(null, head), card('کالاها', h('div', { class: 'stack' }, h('div', { style: { maxWidth: '480px' } }, add), nothing, wrap))),
    saveBar(saveBtn, h('div', { class: 'toolbar' }, 'جمع سفارش:', grand)));
  start.forEach(addRow); show();
  (supplier ? add : head.input('supplier_id')).focus();
  return () => { stopKey(); stopScan(); };
}

async function detail(el, id) {
  const o = await api.get(`/api/purchase-orders/${id}`), seen = cost(), open = pending(o);
  const cancel = async () => {
    const ok = await confirmBox('مقدار نرسیدهٔ این سفارش دیگر پیگیری نمی‌شود. خریدهای ثبت‌شده سر جای خود می‌مانند.', { title: `لغو سفارش ${o.number}`, danger: true, reason: true, okLabel: 'لغو سفارش' });
    if (!ok) return;
    await api.post(`/api/purchase-orders/${id}/cancel`, ok);
    toast('سفارش لغو شد.'); el.replaceChildren(); await detail(el, id);
  };
  el.append(
    pageHead(`سفارش خرید ${o.number}`, { sub: [o.supplier_name, fmt.dateLong(o.doc_date)].join('، '), actions: [
      open && can('purchases.create') && button(o.status === 'partial' ? 'ثبت خرید باقی‌مانده' : 'رسید کالا و ثبت خرید', { primary: true, icon: 'truck', onclick: () => go(`#/purchases/new?order=${id}`) }),
      o.status !== 'cancelled' && seen && can('purchases.edit') && button('ویرایش', { icon: 'edit', onclick: () => go(`#/purchase-orders/${id}/edit`) }), button('چاپ', { icon: 'print', run: () => printOrder(o) }),
      open && can('purchases.edit') && button('لغو سفارش', { icon: 'ban', danger: true, run: cancel })] }),
    h('div', { class: 'stats' }, h('div', { class: 'stat' }, h('div', { class: 'stat-label' }, 'وضعیت'), h('div', { class: 'stat-value' }, orderBadges(o))), statTile({ label: 'تاریخ تحویل', value: o.expected_date ? fmt.date(o.expected_date) : 'تعیین نشده', tone: o.overdue ? 'bad' : null }), seen && statTile({ label: 'مبلغ سفارش', value: fmt.money(o.total, { unit: true }) })),
    h('div', { class: 'split' }, tabs([
      { key: 'items', label: 'کالاها', render: () => table(['کالا', 'سفارش', 'رسیده', 'مانده', 'واحد', ...(seen ? ['قیمت واحد', 'جمع'] : [])], o.items.map(i => [nameCell(i.product_name, `کد ${i.product_code}`), num(fmt.qty(i.qty)), num(fmt.qty(i.received_qty)), num(i.left_qty ? fmt.qty(i.left_qty) : badge('کامل', 'ok')), i.unit_name, ...(seen ? [num(fmt.money(i.price)), num(fmt.money(lineAmount(i.price, i.qty)))] : [])])) },
      { key: 'purchases', label: `خریدهای این سفارش (${fmt.num(o.purchases.length)})`, render: () => o.purchases.length ? table(['خرید', 'تاریخ', seen && 'مبلغ', ''].filter(x => x !== false), o.purchases.map(p => [h('a', { href: `#/purchases/${p.id}` }, p.number), num(fmt.date(p.doc_date)), seen && num(fmt.money(p.total)), badge(...payState({ status: p.status }))].filter(x => x !== false))) : h('p', { class: 'hint' }, 'هنوز خریدی از این سفارش ثبت نشده است.') },
      can('audit.view') && { key: 'history', label: 'تاریخچه', render: () => historyBox('purchase_order', id) },
    ].filter(Boolean)),
    card('مشخصات', kv([['تأمین‌کننده', can('suppliers.view') ? h('a', { href: `#/suppliers/${o.supplier_id}` }, o.supplier_name) : o.supplier_name], ['تلفن', o.supplier_phone && h('span', { class: 'ltr' }, o.supplier_phone)], ['ثبت‌کننده', o.user_name], ['توضیح', o.note]]))));
}

export default {
  title: 'سفارش خرید',
  async render(el, { id, path, query }) {
    if (!id) return listPage(el, query);
    if (id === 'new' && !can('purchases.create')) return void el.append(errorPanel('شما به این بخش دسترسی ندارید.'));
    if (id === 'new') return orderForm(el, query);
    if (path[1] === 'edit') {
      const o = await api.get(`/api/purchase-orders/${id}`);
      if (o.status === 'cancelled') { el.append(emptyState('این سفارش لغو شده است و ویرایش نمی‌شود.')); return; }
      return orderForm(el, query, o);
    }
    return detail(el, id);
  },
};
