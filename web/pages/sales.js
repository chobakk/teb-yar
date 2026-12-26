// Sales invoices: list, and #/sales/{id} for one invoice.
import { h, fmt, can, api, button, go, badge, card, tabs, pageHead, filterBar, dataTable, lookup, picker, searchCustomers, modal, checkbox, textInput, field, toast, attachmentsBox, historyBox, state, newRequestId } from '../ui.js';
import { SALE_STATUS, payState, balanceText, printMenu, shareButton } from './sales/common.js';
import { printSale } from '../print/sales.js';

export default {
  title: 'فاکتورهای فروش',
  render: (el, { id, query }) => id ? detail(el, id) : list(el, query),
};

async function list(el, query) {
  const [users, branches] = await Promise.all([lookup('users'), lookup('branches')]);
  let filters = { range: { from: '', to: '' } };
  const bar = filterBar([
    { name: 'q', label: 'جستجو', placeholder: 'شماره، مشتری، توضیح', value: query.q },
    { name: 'range', label: 'تاریخ', type: 'daterange', value: query.from || query.to ? { from: query.from ?? '', to: query.to ?? '' } : query.range ?? 'month' },
    { name: 'status', label: 'نوع', type: 'select', placeholder: 'فاکتورها', options: [{ value: 'posted', label: 'ثبت‌شده' }, { value: 'draft', label: 'پیش‌فاکتور' }, { value: 'void', label: 'باطل' }], value: query.status },
    { name: 'pay', label: 'پرداخت', type: 'select', options: [{ value: 'paid', label: 'تسویه‌شده' }, { value: 'open', label: 'مانده‌دار' }, { value: 'partial', label: 'بخشی پرداخت‌شده' }, { value: 'unpaid', label: 'پرداخت‌نشده' }], value: query.pay },
    { name: 'customer_id', label: 'مشتری', type: 'picker', search: searchCustomers, placeholder: 'همه', value: query.customer_id ? +query.customer_id : null },
    { name: 'seller_id', label: 'فروشنده', type: 'select', options: users },
    branches.length > 1 && { name: 'branch_id', label: 'شعبه', type: 'select', options: branches },
    { name: 'min', label: 'مبلغ از', type: 'money' }, { name: 'max', label: 'مبلغ تا', type: 'money' },
  ].filter(Boolean), v => { filters = v; table.reload(); });
  filters = bar.values();
  const table = dataTable({
    title: 'فاکتورهای فروش', columns: [
      { key: 'number', label: 'شماره', sortable: true, render: r => h('a', { href: `#/sales/${r.id}` }, r.number) },
      { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true },
      { key: 'customer_name', label: 'مشتری', sortable: true },
      { key: 'total', label: 'مبلغ', type: 'money', sum: true, sortable: true },
      { key: 'paid', label: 'پرداخت‌شده', type: 'money', sum: true, sortable: true },
      { key: 'remaining', label: 'مانده', type: 'money', sum: true, sortable: true },
      { key: 'returned', label: 'مرجوعی', type: 'money', sum: true, sortable: false },
      can('reports.profit') && { key: 'profit', label: 'سود', type: 'money', sum: true, sortable: true },
      { key: 'status', label: 'وضعیت', type: 'badge', sortable: false, render: r => h('span', { class: 'nowrap' }, badge(...payState(r)), r.is_installment ? [' ', badge('قسطی', 'info')] : null) },
      { key: 'seller_name', label: 'فروشنده', sortable: true },
    ],
    load: p => { const { range, ...rest } = filters; return api.get('/api/sales', { ...p, ...rest, ...range }); },
    onrow: r => go(`#/sales/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '',
    empty: 'فاکتوری با این مشخصات نیست.',
    actions: [
      { label: 'چاپ', icon: 'print', run: r => printSale(r.id) },
      { label: 'ویرایش', icon: 'edit', show: r => r.status === 'draft' ? can('sales.create') : r.status === 'posted' && can('sales.edit'), run: r => go(`#/pos/${r.id}`) },
      { label: 'کپی در فاکتور جدید', icon: 'copy', show: () => can('sales.create'), run: r => go(`#/pos?copy=${r.id}`) },
      { label: 'مرجوعی', icon: 'undo', show: r => r.status === 'posted' && can('sales.return'), run: r => go(`#/sales-returns/new?sale=${r.id}`) },
    ],
  });
  el.append(pageHead('فاکتورهای فروش', { actions: [can('sales.create') && { label: 'پیش‌فاکتور جدید', icon: 'file', run: () => go('#/pos?draft=1') }, can('sales.create') && { label: 'فروش جدید (F2)', icon: 'plus', primary: true, run: () => go('#/pos') }].filter(Boolean) }), bar, table);
}

/** Asks for the reason and, when money was received, whether it is given back. */
function voidDialog(s, done) {
  const received = s.payments.filter(p => p.own).reduce((n, p) => n + p.amount, 0), money = fmt.money(received, { unit: true }), requestId = newRequestId();
  const reason = textInput(), box = field('دلیل ابطال', reason, { required: true }), refund = checkbox(`پول دریافتی (${money}) به مشتری پس داده شد`, { value: true });
  const m = modal({
    title: `ابطال ${s.status === 'draft' ? 'پیش‌فاکتور' : 'فاکتور'} ${s.number}`, width: 480,
    body: h('div', { class: 'stack' }, s.status === 'posted' && h('p', 'کالاها به انبار برمی‌گردد و سند حسابداری فاکتور برگشت می‌خورد. این کار قابل بازگشت نیست.'), box,
      received > 0 && (s.customer_id ? h('div', refund, h('p', { class: 'hint' }, 'اگر تیک را بردارید، این پول به‌عنوان بستانکاری مشتری می‌ماند.')) : h('p', `پول دریافتی (${money}) هم از صندوق یا بانک برگشت می‌خورد.`))),
    actions: [{ label: 'ابطال', danger: true, run: async close => {
      if (!reason.value.trim()) { box.error('دلیل را بنویسید.'); reason.focus(); return; }
      await api.post(`/api/sales/${s.id}/void`, { reason: reason.value.trim(), refund: received > 0 && refund.checked }, { requestId });
      close(); toast('باطل شد.'); done();
    } }, { label: 'انصراف' }],
  });
  reason.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); m.el.querySelector('footer .danger').click(); } });
}

async function detail(el, id) {
  const s = await api.get(`/api/sales/${id}`), draft = s.status === 'draft', posted = s.status === 'posted', reload = () => go(`#/sales/${id}`);
  const money = n => fmt.money(n), returned = s.returns.filter(r => r.status === 'posted').reduce((n, r) => n + r.total, 0);
  const left = s.items.some(i => i.returned_qty < i.qty);
  const kv = rows => h('dl', { class: 'kv' }, rows.filter(r => r && r[1] !== '' && r[1] !== null && r[1] !== undefined).map(([k, v]) => [h('dt', k), h('dd', v)]));
  const totals = rows => h('div', { class: 'totals' }, rows.filter(Boolean).map(([k, v, cls]) => [h('span', { class: cls }, k), h('span', { class: `n ${cls ?? ''}` }, money(v))]));
  el.append(...[
    pageHead(h('span', `${draft ? 'پیش‌فاکتور' : 'فاکتور فروش'} ${s.number} `, badge(...payState(s)), s.is_installment ? [' ', badge('قسطی', 'info')] : null), {
      sub: `${fmt.dateLong(s.doc_date)}${s.doc_time ? `، ساعت ${s.doc_time}` : ''}`,
      actions: [
        draft && can('sales.create') && { label: 'تبدیل به فاکتور', icon: 'check', primary: true, run: () => go(`#/pos/${id}`) },
        printMenu('چاپ یا ذخیره PDF', paper => printSale(id, { paper }), { primary: !draft }),
        shareButton(s),
        !draft && s.status !== 'void' && can('sales.edit') && { label: 'ویرایش', icon: 'edit', run: () => go(`#/pos/${id}`) },
        posted && left && can('sales.return') && { label: 'مرجوعی', icon: 'undo', run: () => go(`#/sales-returns/new?sale=${id}`) },
        can('sales.create') && { label: 'کپی', icon: 'copy', run: () => go(`#/pos?copy=${id}`) },
        (posted && can('sales.void') || draft && can('sales.create')) && button('ابطال', { icon: 'ban', danger: true, onclick: () => voidDialog(s, reload) }),
      ].filter(Boolean),
    }),
    s.status === 'void' && h('p', { class: 'form-error', style: { marginBlockEnd: '16px' } }, `این سند باطل شده است. دلیل: ${s.void_reason}`),
    h('div', { class: 'split' },
      h('div', { class: 'stack', style: { gridTemplateColumns: 'minmax(0, 1fr)' } },
        dataTable({ rows: s.items, pageSize: 500, columns: [
          { key: 'product_name', label: 'کالا', render: i => h('div', can('products.view') ? h('a', { href: `#/products/${i.product_id}` }, i.product_name) : i.product_name, [i.discount_rule && `تخفیف: ${i.discount_rule}`, i.lot_no && `سری ${i.lot_no}`, i.serials.length && `سریال ${i.serials.join('، ')}`, i.note].filter(Boolean).map(t => h('div', { class: 'hint' }, t))) },
          { key: 'unit_qty', label: 'تعداد', render: i => `${fmt.qty(i.unit_qty)} ${i.unit_name}` },
          { key: 'price', label: 'قیمت', type: 'money' }, s.item_discount > 0 && { key: 'discount', label: 'تخفیف', type: 'money' }, s.invoice_discount > 0 && { key: 'invoice_discount', label: 'سهم تخفیف فاکتور', type: 'money' }, s.tax > 0 && { key: 'tax', label: 'مالیات', type: 'money' },
          { key: 'net', label: 'خالص', type: 'money', sum: true },
          returned > 0 && { key: 'returned_qty', label: 'برگشتی', render: i => i.returned_qty ? `${fmt.qty(i.returned_qty)} ${i.base_unit_name}` : '' },
        ] }),
        tabs([
          !draft && { key: 'pay', label: 'دریافت‌ها', render: () => h('div', { class: 'stack' },
            dataTable({ rows: s.payments, empty: 'برای این فاکتور پولی دریافت نشده است.', onrow: can('treasury.view') ? p => go(`#/receipts/${p.id}`) : undefined, columns: [{ key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'method_name', label: 'روش', render: p => p.check_number ? `چک ${p.check_number}، سررسید ${fmt.date(p.due_date)}` : p.method_name }, { key: 'fund_name', label: 'صندوق یا بانک' }, { key: 'tracking_no', label: 'شماره پیگیری' }, { key: 'settled', label: 'مبلغ این فاکتور', type: 'money', sum: true }] }),
            s.remaining > 0 && s.customer_id && can('treasury.create') && !s.is_installment && h('div', h('a', { class: 'btn', href: `#/receipts/new?party_type=customer&party_id=${s.customer_id}&sale_id=${id}` }, 'ثبت دریافت'))) },
          s.installments.length > 0 && { key: 'plan', label: 'اقساط', render: () => dataTable({ rows: s.installments, columns: [{ key: 'seq', label: 'قسط', type: 'num' }, { key: 'due_date', label: 'سررسید', type: 'date' }, { key: 'amount', label: 'مبلغ', type: 'money' }, { key: 'paid', label: 'پرداخت‌شده', type: 'money' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: { open: ['باز', 'warn'], paid: ['پرداخت‌شده', 'ok'], void: ['لغو', 'muted'] } }] }) },
          s.returns.length > 0 && { key: 'returns', label: 'مرجوعی‌ها', render: () => dataTable({ rows: s.returns, onrow: r => go(`#/sales-returns/${r.id}`), columns: [{ key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'reason', label: 'دلیل' }, { key: 'total', label: 'مبلغ', type: 'money' }, { key: 'refund', label: 'پرداخت به مشتری', type: 'money' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: SALE_STATUS }] }) },
          s.entries?.length > 0 && { key: 'entries', label: 'اسناد حسابداری', render: () => dataTable({ rows: s.entries, onrow: e => go(`#/journal/${e.id}`), columns: [{ key: 'number', label: 'سند', type: 'num' }, { key: 'entry_date', label: 'تاریخ', type: 'date' }, { key: 'description', label: 'شرح' }, { key: 'amount', label: 'مبلغ', type: 'money' }] }) },
          { key: 'files', label: 'پیوست‌ها', render: () => attachmentsBox('sale', id, { readonly: !can('sales.create') }) },
          { key: 'history', label: 'تاریخچه', render: () => historyBox('sale', id) },
        ].filter(Boolean))),
      h('div', { class: 'stack' },
        card(`مبالغ (${state.settings.currency === 'rial' ? 'ریال' : 'تومان'})`, totals([['جمع کالاها', s.gross], s.item_discount > 0 && ['تخفیف ردیف‌ها', -s.item_discount], s.invoice_discount > 0 && ['تخفیف فاکتور', -s.invoice_discount], s.tax > 0 && ['مالیات', s.tax], s.extra > 0 && ['حمل و خدمات', s.extra], s.installment_fee > 0 && ['کارمزد اقساط', s.installment_fee],
          ['جمع کل', s.total, 'strong'], !draft && ['پرداخت و تسویه', s.paid], posted && ['مانده', s.remaining, s.remaining > 0 ? 'strong neg' : ''], returned > 0 && ['مرجوعی', returned], s.cost !== undefined && posted && ['بهای تمام‌شده', s.cost], s.profit !== undefined && ['سود', s.profit, 'strong']])),
        card('مشخصات', kv([['مشتری', s.customer_id ? (can('customers.view') ? h('a', { href: `#/customers/${s.customer_id}` }, s.customer_name) : s.customer_name) : 'مشتری متفرقه'], ['تلفن', s.customer_phone && h('span', { class: 'ltr' }, s.customer_phone)], s.customer_id && ['مانده حساب', balanceText(s.customer_balance)], ['سررسید', fmt.date(s.due_date)],
          ['فروشنده', s.seller_name], ['انبار', s.warehouse_name], ['شعبه', s.branch_name], s.points_earned > 0 && ['امتیاز گرفته', fmt.num(s.points_earned)], s.redeem_points > 0 && ['امتیاز خرج‌شده', fmt.num(s.redeem_points)], ['توضیح', s.note], ['ثبت‌کننده', s.user_name]])))),
  ].filter(Boolean));
}
