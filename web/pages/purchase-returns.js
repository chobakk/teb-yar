// Goods sent back to a supplier.
import { h, api, can, fmt, go, button, badge, card, checkbox, confirmBox, toast, busy, statTile, tabs, pageHead, emptyState, errorPanel, filterBar, dataTable, field, form, picker, qtyInput, moneyInput, jalali, newRequestId, lookup, searchSuppliers, paymentEditor, historyBox, enterNext } from '../ui.js';
import { cost, kv, table, num, nameCell, goodsNotes, DOC_STATES, journalTable, saveBar, saveKey, supplierOf } from './purchases/common.js';
import { printReturn } from '../print/purchases.js';

function listPage(el, query) {
  const bar = filterBar([
    { name: 'q', label: 'جستجو', placeholder: 'شماره، خرید یا دلیل' }, { name: 'range', label: 'تاریخ', type: 'daterange', value: 'year' },
    { name: 'supplier_id', label: 'تأمین‌کننده', type: 'picker', search: searchSuppliers, placeholder: 'همه', value: query.supplier_id ? Number(query.supplier_id) : null },
    { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'posted', label: 'ثبت‌شده' }, { value: 'void', label: 'باطل' }] },
  ], () => list.reload());
  const list = dataTable({
    exportName: 'برگشت از خرید', empty: 'برگشتی با این شرایط پیدا نشد.', onrow: r => go(`#/purchase-returns/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : null,
    load: p => { const { range, ...v } = bar.values(); return api.get('/api/purchase-returns', { ...v, from: range.from, to: range.to, ...p }); },
    columns: [{ key: 'number', label: 'شماره', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'purchase_number', label: 'خرید' }, { key: 'supplier_name', label: 'تأمین‌کننده', sortable: true }, { key: 'reason', label: 'دلیل' },
      cost() && { key: 'total', label: 'مبلغ', type: 'money', sum: true, sortable: true }, { key: 'status', label: 'وضعیت', type: 'badge', tones: DOC_STATES }],
    actions: [{ label: 'ویرایش', icon: 'edit', show: r => r.status === 'posted' && cost(), run: r => go(`#/purchase-returns/${r.id}/edit`) }, { label: 'چاپ', icon: 'print', run: async r => printReturn(await api.get(`/api/purchase-returns/${r.id}`)) }],
  });
  el.append(pageHead('برگشت از خرید', { actions: [can('purchases.return') && button('برگشت جدید', { primary: true, icon: 'plus', onclick: () => go('#/purchase-returns/new') })] }), bar, list);
}

async function choosePurchase(el, query) {
  const supplier = await supplierOf(query);
  const find = picker({
    placeholder: 'شماره خرید، شماره فاکتور یا نام تأمین‌کننده',
    search: async q => (await api.get('/api/purchases', { q, supplier_id: supplier?.id, status: 'posted', limit: 20 })).rows.map(r => ({ id: r.id, label: `خرید ${r.number}، ${r.supplier_name}`, sub: [fmt.date(r.doc_date), r.supplier_invoice_no && `فاکتور ${r.supplier_invoice_no}`, r.total !== undefined && fmt.money(r.total, { unit: true })].filter(Boolean).join(' · ') })),
    onpick: p => { if (p) go(`#/purchase-returns/new?purchase=${p.id}`); },
  });
  el.append(pageHead('برگشت از خرید جدید', { sub: supplier ? `کالا از کدام خرید ${supplier.label} برگشت داده می‌شود؟` : 'کالا از کدام خرید برگشت داده می‌شود؟' }), h('div', { style: { maxWidth: '480px' } }, field('خرید', find)));
  find.focus();
}

async function returnForm(el, purchaseId, old) {
  const [p, warehouses] = await Promise.all([api.get(`/api/purchases/${purchaseId}`), lookup('warehouses')]);
  if (p.status !== 'posted') { el.append(emptyState('این خرید باطل شده است و برگشت ندارد.')); return; }
  const mine = new Map((old?.items ?? []).map(i => [i.purchase_item_id, i])), requestId = newRequestId(), seen = cost();
  const rows = p.items.map(i => {
    const was = mine.get(i.id), left = i.qty - i.returned_qty + (was?.qty ?? 0);
    const r = { i, left, qty: qtyInput({ value: was?.qty, 'aria-label': `تعداد برگشتی ${i.product_name}`, disabled: !left || !!i.track_serial }), amount: h('td', { class: 'n' }) };
    r.qty.style.maxWidth = '120px';
    if (i.track_serial) {
      const chosen = new Set(was?.serials), offered = i.serials.filter(s => i.serials_in_stock.includes(s) || chosen.has(s));
      r.serials = offered.map(s => { const c = checkbox(s, { value: chosen.has(s), onchange: () => { r.qty.value = r.serials.filter(x => x.checked).length * 1000 || null; } }); c.serial = s; return c; });
    }
    return r;
  });
  const body = h('tbody', rows.map(r => h('tr',
    h('td', { style: { minWidth: '200px' } }, nameCell(r.i.product_name, goodsNotes({ ...r.i, serials: null })[0]), r.serials && (r.serials.length ? h('div', { class: 'toolbar' }, r.serials) : h('div', { class: 'hint' }, 'هیچ سریالی از این ردیف در انبار نیست.'))),
    num(fmt.qty(r.i.qty)), num(fmt.qty(r.left)), h('td', r.qty), h('td', r.i.base_unit_name), seen && r.amount)));
  const all = button('همه را برگردان', { onclick: () => {
    for (const r of rows) { if (r.serials) { for (const c of r.serials) c.checked = true; r.qty.value = r.serials.length * 1000 || null; } else r.qty.value = r.left || null; }
    changed();
  } });
  const head = form([{ name: 'doc_date', label: 'تاریخ برگشت', type: 'date', required: true, value: old?.doc_date ?? jalali.today(), validate: v => v > jalali.today() ? 'تاریخ نمی‌تواند بعد از امروز باشد.' : v < p.doc_date ? 'تاریخ برگشت قبل از تاریخ خرید است.' : null },
    { name: 'warehouse_id', label: 'از انبار', type: 'select', required: true, options: warehouses, value: old?.warehouse_id ?? p.warehouse_id }, { name: 'reason', label: 'دلیل برگشت', required: true, value: old?.reason, span: 2, placeholder: 'مثلاً معیوب، اشتباه در ارسال' }], { columns: 4 });

  // Money: the return first lowers what is still owed for this invoice; the rest can come back now.
  const mayRefund = can('treasury.create'), refunds = (old?.receipts ?? []).filter(r => r.status === 'posted');
  const partOf = r => ({ method: r.method, fund_type: r.fund_type, fund_id: r.fund_id, amount: r.amount, tracking_no: r.tracking_no, check: r.check_number && { number: r.check_number, due_date: r.check_due_date, bank_name: r.check_bank_name, bank_branch: r.check_bank_branch, owner_name: r.check_owner_name, sayad_id: r.check_sayad_id } });
  const editor = mayRefund && paymentEditor({ total: 0, partyType: 'supplier', direction: 'in', allowCredit: true, value: refunds.length ? refunds.map(partOf) : undefined });
  const now = checkbox('تأمین‌کننده همین حالا پول را پس می‌دهد', { value: refunds.length > 0, onchange: () => { editor.hidden = !now.checked; } });
  if (editor) editor.hidden = !now.checked;
  const story = h('div', { class: 'stack' }), problem = h('p', { class: 'form-error', role: 'status', hidden: true });
  const refundBox = h('div', { class: 'stack', hidden: true }, now, editor);
  let quote = null, timer = 0, seq = 0;
  const items = () => rows.filter(r => r.qty.value > 0).map(r => ({ purchase_item_id: r.i.id, qty: r.qty.value, serials: r.serials ? r.serials.filter(c => c.checked).map(c => c.serial) : [] }));
  function changed() { clearTimeout(timer); timer = setTimeout(() => recount().catch(() => {}), 200); }
  async function recount() {
    clearTimeout(timer);
    if (!seen) return;
    const me = ++seq;
    try {
      const q = await api.post('/api/purchase-returns/quote', { id: old?.id, purchase_id: p.id, items: items() });
      if (me !== seq) return;
      quote = q; problem.hidden = true;
      for (const r of rows) r.amount.textContent = r.qty.value ? fmt.money(Math.round((r.i.net + r.i.tax) * r.qty.value / r.i.qty)) : '';
      story.replaceChildren(h('div', { class: 'totals' }, 'بهای کالا', h('span', { class: 'n' }, fmt.money(q.net)), 'مالیات', h('span', { class: 'n' }, fmt.money(q.tax)), h('strong', 'جمع برگشت'), h('strong', { class: 'n' }, fmt.money(q.total, { unit: true })),
        ...(q.settles ? ['از بدهی این فاکتور کم می‌شود', h('span', { class: 'n' }, fmt.money(q.settles))] : []), ...(q.free ? ['طلب ما از تأمین‌کننده', h('span', { class: 'n' }, fmt.money(q.free))] : [])));
      refundBox.hidden = !mayRefund || !q.free;
      if (editor) editor.total = q.free;
    } catch (e) { if (me === seq) { problem.textContent = e.message; problem.hidden = false; } throw e; }
  }
  const saveBtn = button('ثبت برگشت (F9)', { primary: true, icon: 'check', onclick: () => save() });
  const save = () => busy(saveBtn, async () => {
    if (!head.validate()) return;
    if (!items().length) { toast('تعداد کالای برگشتی را وارد کنید.', 'error'); return; }
    await recount();
    const refund = !refundBox.hidden && now.checked;
    if (refund && !editor.validate()) return;
    const data = { ...head.values(), purchase_id: p.id, items: items(), refunds: refund ? editor.value : [] };
    const res = old ? await api.put(`/api/purchase-returns/${old.id}`, data, { requestId }) : await api.post('/api/purchase-returns', data, { requestId });
    toast(old ? 'برگشت ویرایش شد.' : `برگشت ${res.number} ثبت شد.`);
    go(`#/purchase-returns/${res.id}`);
  });
  body.addEventListener('input', changed); body.addEventListener('change', changed);
  enterNext(body, () => head.input('reason').focus());
  el.append(
    pageHead(old ? `ویرایش برگشت ${old.number}` : 'برگشت از خرید جدید', { sub: `خرید ${p.number}، ${p.supplier_name}، ${fmt.date(p.doc_date)}`, actions: [button('انصراف', { onclick: () => history.back() })] }),
    h('div', { class: 'stack' }, card(null, head),
      card('کالاهای برگشتی', h('div', { class: 'stack' }, h('div', { class: 'table-wrap' }, h('table', { class: 'lines' }, h('thead', h('tr', ['کالا', 'خریده‌شده', 'قابل برگشت', 'تعداد برگشتی', 'واحد', seen && 'مبلغ با مالیات'].filter(Boolean).map(t => h('th', { scope: 'col' }, t)))), body)), h('div', all), problem)),
      seen && card('حساب تأمین‌کننده', h('div', { class: 'stack', style: { maxWidth: '760px' } }, story, refundBox, h('p', { class: 'hint' }, 'اگر پولی پس گرفته نشود، مبلغ اضافه طلب شما می‌ماند و در خرید بعدی قابل استفاده است.')))),
    saveBar(saveBtn));
  if (seen) recount().catch(() => {});
  rows.find(r => !r.qty.disabled)?.qty.focus({ preventScroll: true });
  const stopKey = saveKey(save);
  return () => { stopKey(); clearTimeout(timer); seq++; };
}

async function detail(el, id) {
  const r = await api.get(`/api/purchase-returns/${id}`), live = r.status === 'posted', seen = cost();
  const undo = async () => {
    const ok = await confirmBox('کالاها به انبار برمی‌گردد و بدهی به تأمین‌کننده دوباره برقرار می‌شود. پولی که بابت این برگشت گرفته شده هم باطل می‌شود.', { title: `ابطال برگشت ${r.number}`, danger: true, reason: true, okLabel: 'ابطال برگشت' });
    if (!ok) return;
    await api.post(`/api/purchase-returns/${id}/void`, ok);
    toast('برگشت باطل شد.'); el.replaceChildren(); await detail(el, id);
  };
  const free = live && seen ? r.total - r.settled - r.receipts.filter(x => x.status === 'posted').reduce((s, x) => s + x.amount, 0) : 0;
  el.append(
    pageHead(`برگشت از خرید ${r.number}`, { sub: [r.supplier_name, fmt.dateLong(r.doc_date)].join('، '), actions: [live && seen && can('purchases.return') && button('ویرایش', { icon: 'edit', onclick: () => go(`#/purchase-returns/${id}/edit`) }), button('چاپ', { icon: 'print', run: () => printReturn(r) }), live && can('purchases.return') && button('ابطال', { icon: 'ban', danger: true, run: undo })] }),
    ...[!live && h('p', { class: 'form-error', style: { marginBlockEnd: '16px' } }, 'این برگشت باطل شده است.'),
    seen && live && h('div', { class: 'stats' }, statTile({ label: 'جمع برگشت', value: fmt.money(r.total, { unit: true }) }), statTile({ label: 'کم‌شده از بدهی فاکتورها', value: fmt.money(r.settled, { unit: true }) }), statTile({ label: 'پس‌گرفته', value: fmt.money(r.total - r.settled - free, { unit: true }) }), statTile({ label: 'طلب باقی‌مانده', value: fmt.money(free, { unit: true }), tone: free ? 'warn' : 'ok' }))].filter(Boolean),
    h('div', { class: 'split' }, tabs([
      { key: 'items', label: 'کالاها', render: () => table(['کالا', 'تعداد', 'واحد', ...(seen ? ['بهای کالا', 'مالیات'] : [])], r.items.map(i => [nameCell(i.product_name, ...goodsNotes(i)), num(fmt.qty(i.qty)), i.unit_name, ...(seen ? [num(fmt.money(i.net)), num(fmt.money(i.tax))] : [])])) },
      seen && { key: 'money', label: 'پول پس‌گرفته', render: () => r.receipts.length ? table(['دریافت', 'تاریخ', 'روش', 'به', 'مبلغ', ''], r.receipts.map(m => [can('treasury.view') ? h('a', { href: `#/receipts/${m.id}` }, m.number) : m.number, num(fmt.date(m.doc_date)), m.method_name, m.check_number ? `چک ${m.check_number}` : m.fund_name, num(fmt.money(m.amount)), badge(...DOC_STATES[m.status])])) : h('p', { class: 'hint' }, 'بابت این برگشت پولی گرفته نشده است.') },
      can('accounting.view') && { key: 'journal', label: 'سند حسابداری', render: () => journalTable(r.journal) },
      can('audit.view') && { key: 'history', label: 'تاریخچه', render: () => historyBox('purchase_return', id) },
    ].filter(Boolean)),
    card('مشخصات', kv([['خرید', h('a', { href: `#/purchases/${r.purchase_id}` }, `شماره ${r.purchase_number}`)], ['تاریخ خرید', fmt.date(r.purchase_date)], ['فاکتور تأمین‌کننده', r.supplier_invoice_no && h('span', { class: 'ltr' }, r.supplier_invoice_no)], ['انبار', r.warehouse_name], ['دلیل', r.reason], ['ثبت‌کننده', r.user_name]]))));
}

export default {
  title: 'برگشت از خرید',
  async render(el, { id, path, query }) {
    if (!id) return listPage(el, query);
    if (id === 'new' && !can('purchases.return')) return void el.append(errorPanel('شما به این بخش دسترسی ندارید.'));
    if (id === 'new') return query.purchase ? returnForm(el, query.purchase) : choosePurchase(el, query);
    if (path[1] === 'edit') {
      const old = await api.get(`/api/purchase-returns/${id}`);
      if (old.status !== 'posted') { el.append(emptyState('این برگشت باطل شده است و ویرایش نمی‌شود.')); return; }
      return returnForm(el, old.purchase_id, old);
    }
    return detail(el, id);
  },
};
