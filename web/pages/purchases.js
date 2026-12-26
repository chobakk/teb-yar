// Purchase invoices: list, supplier debts, price comparison, detail and entry form.
import { h, api, can, fmt, go, button, badge, card, checkbox, modal, toast, statTile, tabs, pageHead, emptyState, errorPanel, filterBar, dataTable, dateInput, field, jalali, newRequestId, lookup, searchSuppliers, searchProducts, picker, attachmentsBox, historyBox } from '../ui.js';
import { cost, kv, table, num, nameCell, goodsNotes, payState, DOC_STATES, journalTable, payBlock } from './purchases/common.js';
import { purchaseForm } from './purchases/form.js';
import { printPurchase } from '../print/purchases.js';

const supplierFilter = { name: 'supplier_id', label: 'تأمین‌کننده', type: 'picker', search: searchSuppliers, placeholder: 'همه' };

/** Pays an invoice from a dialog, then calls done(). */
function payDialog(p, done) {
  const pay = payBlock(), requestId = newRequestId(), date = dateInput({ value: jalali.today() });
  pay.supplier = p.supplier_id; pay.due = p.remaining;
  modal({
    title: `پرداخت خرید ${p.number}`, width: 720, body: [kv([['تأمین‌کننده', p.supplier_name], ['مانده', fmt.money(p.remaining, { unit: true })]]), h('div', { style: { width: '180px' } }, field('تاریخ پرداخت', date)), pay],
    actions: [{ label: 'ثبت پرداخت', primary: true, run: async close => {
      if (!pay.validate()) return;
      const r = await api.post(`/api/purchases/${p.id}/payments`, { doc_date: date.value, ...pay.value }, { requestId });
      close(); toast(r.remaining ? `پرداخت ثبت شد. ${fmt.money(r.remaining, { unit: true })} مانده است.` : 'پرداخت ثبت شد و فاکتور تسویه است.'); done();
    } }, { label: 'انصراف' }],
  });
}

function voidDialog(p, done) {
  const own = p.payments.filter(x => x.own && x.status === 'posted');
  const undo = own.length > 0 && can('treasury.edit') && checkbox('پرداخت‌های این فاکتور هم باطل شود و پول به صندوق و بانک برگردد', { value: true });
  const why = h('input', { class: 'input', type: 'text' }), whyField = field('دلیل ابطال', why, { required: true });
  modal({
    title: `ابطال خرید ${p.number}`, width: 480,
    body: [h('p', 'کالاها از انبار بیرون می‌رود و بدهی به تأمین‌کننده برمی‌گردد. فاکتور در فهرست با وضعیت «باطل» می‌ماند.'), undo && [undo, h('p', { class: 'hint' }, 'اگر علامت را بردارید، مبلغ پرداخت‌شده طلب شما از تأمین‌کننده می‌شود.')], whyField],
    actions: [{ label: 'ابطال خرید', danger: true, run: async close => {
      if (!why.value.trim()) { whyField.error('دلیل را بنویسید.'); why.focus(); return; }
      await api.post(`/api/purchases/${p.id}/void`, { reason: why.value.trim(), payments: undo && undo.checked ? 'void' : 'keep' });
      close(); toast('خرید باطل شد.'); done();
    } }, { label: 'انصراف' }],
  });
}

// ---------- list ----------
async function renderList(el, query) {
  const branches = await lookup('branches');
  const bar = filterBar([
    { name: 'q', label: 'جستجو', placeholder: 'شماره یا تأمین‌کننده', value: query.q },
    { name: 'range', label: 'تاریخ خرید', type: 'daterange', value: Object.keys(query).length ? 'all' : 'month' },
    { ...supplierFilter, value: query.supplier_id ? Number(query.supplier_id) : null },
    cost() && { name: 'state', label: 'وضعیت پرداخت', type: 'select', value: query.state ?? null, options: [['unpaid', 'پرداخت‌نشده'], ['partial', 'بخشی پرداخت‌شده'], ['paid', 'تسویه'], ['overdue', 'سررسید گذشته']].map(([value, label]) => ({ value, label })) },
    { name: 'status', label: 'وضعیت سند', type: 'select', value: query.status ?? null, options: [{ value: 'posted', label: 'ثبت‌شده' }, { value: 'void', label: 'باطل' }] },
    branches.length > 1 && { name: 'branch_id', label: 'شعبه', type: 'select', options: branches },
  ].filter(Boolean), () => list.reload());
  const params = () => { const { range, ...v } = bar.values(); return { ...v, from: range.from, to: range.to }; };
  const money = cost() ? [{ key: 'total', label: 'مبلغ کل', type: 'money', sum: true, sortable: true }, { key: 'paid', label: 'پرداخت‌شده', type: 'money', sum: true }, { key: 'remaining', label: 'مانده', type: 'money', sum: true, sortable: true }] : [];
  const list = dataTable({
    exportName: 'فاکتورهای خرید', empty: emptyState('خریدی با این شرایط پیدا نشد.', can('purchases.create') && { label: 'خرید جدید', icon: 'plus', run: () => go('#/purchases/new') }),
    load: p => api.get('/api/purchases', { ...params(), ...p }), onrow: r => go(`#/purchases/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : null,
    columns: [{ key: 'number', label: 'شماره', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'supplier_name', label: 'تأمین‌کننده', sortable: true }, { key: 'supplier_invoice_no', label: 'فاکتور تأمین‌کننده' },
      branches.length > 1 && { key: 'branch_name', label: 'شعبه' }, ...money, { key: 'due_date', label: 'سررسید', type: 'date', sortable: true },
      { key: 'status', label: 'وضعیت', render: r => [badge(...payState(r)), !!r.has_return && [' ', badge('برگشتی دارد', 'info')]] }],
    actions: [
      { label: 'پرداخت', icon: 'money', show: r => r.remaining > 0 && can('treasury.create'), run: r => payDialog(r, () => list.reload({ keepPage: true })) },
      { label: 'ویرایش', icon: 'edit', show: r => r.status === 'posted' && can('purchases.edit') && cost(), run: r => go(`#/purchases/${r.id}/edit`) },
      { label: 'برگشت به تأمین‌کننده', icon: 'undo', show: r => r.status === 'posted' && can('purchases.return'), run: r => go(`#/purchase-returns/new?purchase=${r.id}`) },
      { label: 'چاپ', icon: 'print', run: async r => printPurchase(await api.get(`/api/purchases/${r.id}`)) },
      { label: 'ثبت خرید مشابه', icon: 'copy', show: () => can('purchases.create'), run: r => go(`#/purchases/new?copy=${r.id}`) },
    ],
  });
  el.append(bar, list);
}

async function renderDues(el) {
  const d = await api.get('/api/purchases/dues');
  const late = r => r.days_late > 0 ? badge(`${fmt.num(r.days_late)} روز گذشته`, 'bad') : r.days_late === 0 ? badge('امروز', 'warn') : `${fmt.num(-r.days_late)} روز مانده`;
  const again = () => { el.replaceChildren(); renderDues(el); };
  el.append(h('div', { class: 'stack' },
    h('div', { class: 'stats' }, statTile({ label: 'کل بدهی فاکتورهای باز', value: fmt.money(d.sums.remaining, { unit: true }) }), statTile({ label: 'سررسید گذشته', value: fmt.money(d.sums.overdue, { unit: true }), tone: d.sums.overdue ? 'bad' : 'ok' }), statTile({ label: 'تأمین‌کنندگان طلبکار', value: fmt.num(d.suppliers.length) })),
    dataTable({ title: 'بدهی به هر تأمین‌کننده', rows: d.suppliers, empty: 'به هیچ تأمین‌کننده‌ای بدهی باز ندارید.', onrow: can('suppliers.view') ? r => go(`#/suppliers/${r.supplier_id}`) : null,
      columns: [{ key: 'supplier_name', label: 'تأمین‌کننده' }, { key: 'phone', label: 'تلفن' }, { key: 'count', label: 'فاکتور باز', type: 'num' }, { key: 'next_due', label: 'نزدیک‌ترین سررسید', type: 'date' }, { key: 'overdue', label: 'سررسید گذشته', type: 'money', sum: true }, { key: 'remaining', label: 'مانده فاکتورها', type: 'money', sum: true },
        { key: 'balance', label: 'مانده حساب', type: 'money', render: r => `${fmt.money(Math.abs(r.balance))} ${r.balance < 0 ? 'بدهکاریم' : r.balance > 0 ? 'طلبکاریم' : ''}` }] }),
    dataTable({ title: 'فاکتورهای باز به ترتیب سررسید', rows: d.rows, empty: 'فاکتور پرداخت‌نشده‌ای نیست.', onrow: r => go(`#/purchases/${r.id}`),
      columns: [{ key: 'number', label: 'شماره' }, { key: 'supplier_name', label: 'تأمین‌کننده' }, { key: 'doc_date', label: 'تاریخ خرید', type: 'date' }, { key: 'due_date', label: 'سررسید', type: 'date' }, { key: 'days_late', label: 'مهلت', render: late }, { key: 'total', label: 'مبلغ کل', type: 'money', sum: true }, { key: 'remaining', label: 'مانده', type: 'money', sum: true }],
      actions: [{ label: 'پرداخت', icon: 'money', show: () => can('treasury.create'), run: r => payDialog(r, again) }] })));
}

function renderPrices(el, query) {
  const out = h('div', { class: 'stack' }, h('p', { class: 'hint' }, 'یک کالا انتخاب کنید تا ببینید هر تأمین‌کننده آن را چند داده است.'));
  const show = async p => {
    if (!p) return;
    const d = await api.get('/api/purchases/prices', { product_id: p.id });
    const best = Math.min(...d.suppliers.map(s => s.last_price));
    out.replaceChildren(
      dataTable({ title: `قیمت خرید ${p.label}`, rows: d.suppliers, empty: 'از این کالا هنوز خریدی ثبت نشده است.',
        columns: [{ key: 'supplier_name', label: 'تأمین‌کننده' }, { key: 'last_price', label: 'آخرین قیمت', type: 'money' }, { key: 'mark', label: '', render: s => s.last_price === best && d.suppliers.length > 1 ? badge('ارزان‌ترین', 'ok') : '' }, { key: 'last_date', label: 'تاریخ آخرین خرید', type: 'date' },
          { key: 'lowest_price', label: 'کمترین قیمت', type: 'money' }, { key: 'average_price', label: 'میانگین', type: 'money' }, { key: 'times', label: 'دفعات خرید', type: 'num' }, { key: 'qty', label: 'مقدار کل', type: 'qty' }] }),
      ...(d.lines.length ? [dataTable({ title: 'خریدهای این کالا', rows: d.lines, onrow: r => go(`#/purchases/${r.id}`), columns: [{ key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'number', label: 'شماره خرید' }, { key: 'supplier_name', label: 'تأمین‌کننده' }, { key: 'qty', label: 'تعداد', type: 'qty' }, { key: 'price', label: 'قیمت خالص واحد', type: 'money' }] })] : []),
      h('p', { class: 'hint' }, 'قیمت‌ها برای واحد پایهٔ کالا، بعد از تخفیف و بدون مالیات و کرایه است.'));
  };
  const choose = picker({ search: searchProducts, placeholder: 'نام، کد یا بارکد کالا', onpick: p => show(p).catch(e => toast(e.message, 'error')) });
  el.append(h('div', { class: 'stack' }, h('div', { style: { maxWidth: '420px' } }, field('کالا', choose)), out));
  if (query.product_id) api.get('/api/purchases/prices', { product_id: query.product_id }).then(() => { choose.value = Number(query.product_id); return show({ id: query.product_id, label: '' }); }).catch(e => toast(e.message, 'error'));
}

function listPage(el, query) {
  el.append(pageHead('فاکتورهای خرید', { actions: [can('purchases.create') && button('خرید جدید', { primary: true, icon: 'plus', onclick: () => go('#/purchases/new') })] }));
  const sections = [{ key: 'list', label: 'فاکتورها', render: box => renderList(box, query) }, (cost() || can('treasury.view')) && { key: 'dues', label: 'بدهی به تأمین‌کنندگان', render: renderDues }, cost() && { key: 'prices', label: 'مقایسه قیمت خرید', render: box => renderPrices(box, query) }].filter(Boolean);
  el.append(sections.length > 1 ? tabs(sections, { value: sections.some(s => s.key === query.tab) ? query.tab : 'list' }) : h('div'));
  if (sections.length === 1) return renderList(el.lastChild, query);
}

// ---------- detail ----------
async function detail(el, id) {
  const p = await api.get(`/api/purchases/${id}`), live = p.status === 'posted', seen = cost();
  const again = () => { el.replaceChildren(); return detail(el, id); };
  const returned = p.returns.filter(r => r.status === 'posted').reduce((s, r) => s + (r.total ?? 0), 0);
  const items = dataTable({ rows: p.items.map(i => ({ ...i, all_discount: i.discount + i.invoice_discount })), exportName: `خرید ${p.number}`, columns: [
    { key: 'product_name', label: 'کالا', render: i => nameCell(can('products.view') ? h('a', { href: `#/products/${i.product_id}` }, i.product_name) : i.product_name, ...goodsNotes(i)), exportValue: i => i.product_name },
    { key: 'unit_qty', label: 'تعداد', type: 'qty' }, { key: 'unit_name', label: 'واحد' },
    ...(seen ? [{ key: 'price', label: 'قیمت واحد', type: 'money' }, { key: 'all_discount', label: 'تخفیف', type: 'money', sum: true }, { key: 'tax', label: 'مالیات', type: 'money', sum: true }, { key: 'net', label: 'خالص', type: 'money', sum: true },
      { key: 'value', label: 'بهای ورود به انبار', type: 'money', sum: true }] : []),
    { key: 'returned_qty', label: 'برگشتی', type: 'qty', render: i => i.returned_qty ? `${fmt.qty(i.returned_qty)} ${i.base_unit_name}` : '' }] });
  const payments = () => h('div', { class: 'stack' }, p.payments.length ? table(['شماره', 'تاریخ', 'روش', 'از', 'مبلغ', 'سهم این فاکتور', ''], p.payments.map(m => [
    can('treasury.view') ? h('a', { href: `#/payments/${m.id}` }, m.number) : m.number, num(fmt.date(m.doc_date)), m.method_name,
    m.check_id ? nameCell(`چک ${m.check_number}`, `سررسید ${fmt.date(m.check_due_date)}${m.check_direction === 'in' ? '، چک مشتری' : ''}`) : nameCell(m.fund_name, m.tracking_no && `پیگیری ${m.tracking_no}`),
    num(fmt.money(m.amount)), num(fmt.money(m.settled)), badge(...DOC_STATES[m.status])])) : h('p', { class: 'hint' }, 'هنوز پولی برای این فاکتور پرداخت نشده است.'),
  p.remaining > 0 && can('treasury.create') && h('div', button('ثبت پرداخت', { icon: 'money', onclick: () => payDialog(p, again) })));
  const returns = () => p.returns.length ? table(['شماره', 'تاریخ', 'دلیل', seen && 'مبلغ', ''].filter(x => x !== false), p.returns.map(r => [h('a', { href: `#/purchase-returns/${r.id}` }, r.number), num(fmt.date(r.doc_date)), r.reason, seen && num(fmt.money(r.total)), badge(...DOC_STATES[r.status])].filter(x => x !== false))) : h('p', { class: 'hint' }, 'کالایی از این خرید برگشت داده نشده است.');

  el.append(
    pageHead(`خرید ${p.number}`, { sub: [p.supplier_name, fmt.dateLong(p.doc_date)].join('، '), actions: [
      live && p.remaining > 0 && can('treasury.create') && button('پرداخت', { primary: true, icon: 'money', onclick: () => payDialog(p, again) }),
      live && seen && can('purchases.edit') && button('ویرایش', { icon: 'edit', onclick: () => go(`#/purchases/${id}/edit`) }),
      live && can('purchases.return') && button('برگشت کالا', { icon: 'undo', onclick: () => go(`#/purchase-returns/new?purchase=${id}`) }),
      button('چاپ', { icon: 'print', run: () => printPurchase(p) }),
      can('purchases.create') && seen && button('ثبت مشابه', { icon: 'copy', onclick: () => go(`#/purchases/new?copy=${id}`) }),
      live && can('purchases.void') && button('ابطال', { icon: 'ban', danger: true, onclick: () => voidDialog(p, again) })] }),
    ...[!live && h('p', { class: 'form-error', style: { marginBlockEnd: '16px' } }, `این خرید باطل شده است. دلیل: ${p.void_reason}`),
    seen && live && h('div', { class: 'stats' }, statTile({ label: 'مبلغ کل', value: fmt.money(p.total, { unit: true }) }), statTile({ label: 'پرداخت‌شده', value: fmt.money(p.paid, { unit: true }) }), returned > 0 && statTile({ label: 'برگشت کالا', value: fmt.money(returned, { unit: true }) }),
      statTile({ label: 'مانده بدهی', value: fmt.money(p.remaining, { unit: true }), sub: p.remaining ? `سررسید ${fmt.date(p.due_date)}` : 'تسویه شده', tone: p.remaining ? payState(p)[1] : 'ok' }))].filter(Boolean),
    h('div', { class: 'split' }, tabs([
      { key: 'items', label: 'کالاها', render: () => items },
      seen && { key: 'payments', label: `پرداخت‌ها (${fmt.num(p.payments.length)})`, render: payments },
      { key: 'returns', label: `برگشت‌ها (${fmt.num(p.returns.length)})`, render: returns },
      can('accounting.view') && { key: 'journal', label: 'سند حسابداری', render: () => journalTable(p.journal) },
      seen && { key: 'files', label: 'پیوست‌ها', render: () => attachmentsBox('purchase', id, { readonly: !can('purchases.create') }) },
      seen && { key: 'history', label: 'تاریخچه', render: () => historyBox('purchase', id) },
    ].filter(Boolean)),
    card('مشخصات', kv([['تأمین‌کننده', can('suppliers.view') ? h('a', { href: `#/suppliers/${p.supplier_id}` }, p.supplier_name) : p.supplier_name], ['تلفن', p.supplier_phone && h('span', { class: 'ltr' }, p.supplier_phone)], ['فاکتور تأمین‌کننده', p.supplier_invoice_no && h('span', { class: 'ltr' }, p.supplier_invoice_no)],
      ['انبار', p.warehouse_name], ['شعبه', p.branch_name], ['سفارش', p.order_id && h('a', { href: `#/purchase-orders/${p.order_id}` }, `شماره ${p.order_number}`)], ['ثبت‌کننده', p.user_name], ['توضیح', p.note]]),
    seen && h('div', { class: 'totals', style: { marginBlockStart: '12px' } }, [['جمع ردیف‌ها', p.gross], ['تخفیف', -(p.item_discount + p.invoice_discount)], ['مالیات', p.tax], ['کرایه حمل', p.freight], ['هزینه‌های دیگر', p.other_cost], ['مبلغ کل', p.total]].filter(([k, v]) => v || k === 'مبلغ کل').map(([k, v]) => [h('span', k), h('span', { class: 'n' }, fmt.money(v))])))));
}

export default {
  title: 'فاکتورهای خرید',
  async render(el, { id, path, query }) {
    if (!id) return listPage(el, query);
    if (id === 'new' && !can('purchases.create')) return void el.append(errorPanel('شما به این بخش دسترسی ندارید.'));
    if (id === 'new') return purchaseForm(el, { query });
    if (path[1] === 'edit') {
      const purchase = await api.get(`/api/purchases/${id}`);
      if (purchase.status !== 'posted') { el.append(emptyState('این خرید باطل شده است و ویرایش نمی‌شود.', { label: 'دیدن خرید', run: () => go(`#/purchases/${id}`) })); return; }
      return purchaseForm(el, { purchase });
    }
    return detail(el, id);
  },
};
