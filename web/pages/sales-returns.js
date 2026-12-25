// Sales returns: list, #/sales-returns/{id}, and the form #/sales-returns/new?sale={id} (?replaces={id} corrects one).
import { h, fmt, can, api, button, go, badge, card, pageHead, filterBar, dataTable, picker, field, qtyInput, checkbox, textInput, dateInput, confirmBox, toast, paymentEditor, historyBox, moneyUnit, emptyState, newRequestId, jalali } from '../ui.js';
import { SALE_STATUS, printMenu, loadSale } from './sales/common.js';
import { printSaleReturn } from '../print/sales.js';

export default {
  title: 'مرجوعی فروش',
  render: (el, { id, query }) => id === 'new' ? entry(el, query) : id ? detail(el, id) : list(el),
};

function list(el) {
  let filters;
  const bar = filterBar([
    { name: 'q', label: 'جستجو', placeholder: 'شماره، فاکتور، مشتری، دلیل' }, { name: 'range', label: 'تاریخ', type: 'daterange', value: 'month' },
    { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'posted', label: 'ثبت‌شده' }, { value: 'void', label: 'باطل' }] },
  ], v => { filters = v; table.reload(); });
  filters = bar.values();
  const table = dataTable({
    title: 'مرجوعی‌های فروش', onrow: r => go(`#/sales-returns/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '', empty: 'مرجوعی با این مشخصات نیست.',
    load: p => { const { range, ...rest } = filters; return api.get('/api/sales-returns', { ...p, ...rest, ...range }); },
    columns: [
      { key: 'number', label: 'شماره', type: 'num', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true },
      { key: 'sale_number', label: 'فاکتور', sortable: true, render: r => h('a', { href: `#/sales/${r.sale_id}` }, r.sale_number) }, { key: 'customer_name', label: 'مشتری', sortable: true },
      { key: 'total', label: 'مبلغ', type: 'money', sum: true, sortable: true }, { key: 'refund', label: 'پرداخت به مشتری', type: 'money', sum: true, sortable: true },
      { key: 'reason', label: 'دلیل' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: SALE_STATUS, sortable: false },
    ],
  });
  el.append(pageHead('مرجوعی فروش', { actions: can('sales.return') ? [{ label: 'مرجوعی جدید', icon: 'plus', primary: true, run: () => go('#/sales-returns/new') }] : [] }), bar, table);
}

/** First step without an invoice: find it. */
function chooseSale(el) {
  const find = picker({ placeholder: 'شماره فاکتور یا نام مشتری', onpick: s => s && go(`#/sales-returns/new?sale=${s.id}`),
    search: async q => (await api.get('/api/sales', { q, status: 'posted', limit: 20 })).rows.map(s => ({ ...s, label: `فاکتور ${s.number}، ${s.customer_name}`, sub: `${fmt.date(s.doc_date)} · ${fmt.money(s.total, { unit: true })}` })) });
  el.append(pageHead('مرجوعی جدید'), h('div', { style: { maxWidth: '480px' } }, field('کدام فاکتور؟', find, { hint: 'مرجوعی همیشه از روی فاکتور فروش ثبت می‌شود.' })));
  find.focus();
}

const CSS = `@media (max-width: 700px) {
  .return-rows, .return-rows tbody { display: block; } .return-rows thead { display: none; }
  .return-rows tr { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; align-items: center; padding: 10px; border-block-end: 1px solid var(--line); } .return-rows td { padding: 0; border: 0; } .return-rows td:first-child { grid-column: 1 / -1; } .return-rows td:nth-child(2) { grid-column: 1 / -1; } .return-rows td:nth-child(2)::before { content: 'قابل برگشت: '; }
}`;

async function entry(el, query) {
  const old = query.replaces ? await api.get(`/api/sales-returns/${query.replaces}`) : null;
  if (!old && !query.sale) return chooseSale(el);
  const s = await loadSale(old?.sale_id ?? query.sale), before = id => old?.items.find(i => i.sale_item_id === id), requestId = newRequestId();
  const rows = s.items.map(i => ({ i, was: before(i.id), left: i.qty - i.returned_qty + (before(i.id)?.qty ?? 0) })).filter(r => r.left > 0);
  if (s.status !== 'posted' || !rows.length) {
    el.append(pageHead('مرجوعی جدید'), emptyState(s.status !== 'posted' ? 'فقط کالای فاکتور ثبت‌شده برگشت داده می‌شود.' : 'همه کالاهای این فاکتور قبلاً برگشت داده شده است.', { label: 'دیدن فاکتور', run: () => go(`#/sales/${s.id}`) }));
    return;
  }
  const date = dateInput({ value: old?.doc_date ?? jalali.today() }), reason = textInput({ value: old?.reason ?? '' }), reasonField = field('دلیل مرجوعی', reason, { required: true });
  const sums = h('div', { class: 'totals' }), problem = h('p', { class: 'form-error', role: 'alert', hidden: true }), payBox = h('div', { class: 'stack' });
  let money = null, refund = null, turn = 0;
  const say = text => { problem.textContent = text ?? ''; problem.hidden = !text; };

  for (const r of rows) {
    r.serials = new Set(r.was?.serials ?? []);
    r.damaged = checkbox('معیوب', { value: r.was?.damaged === 1, onchange: compute });
    if (r.i.track_serial) {
      const sold = r.i.serials;
      r.box = h('div', { class: 'toolbar' }, sold.map(x => checkbox(x, { value: r.serials.has(x), onchange: e => { e.target.checked ? r.serials.add(x) : r.serials.delete(x); compute(); } })));
      r.qty = () => r.serials.size * 1000;
    } else {
      const input = qtyInput({ value: r.was?.qty ?? null, 'aria-label': `تعداد برگشتی ${r.i.product_name}`, oninput: compute });
      r.box = h('div', { class: 'toolbar', style: { flexWrap: 'nowrap' } }, input, button('همه', { ghost: true, onclick: () => { input.value = r.left; compute(); } }));
      r.qty = () => input.value ?? 0; r.input = input;
    }
    r.sum = h('td', { class: 'n' });
  }
  const body = o => ({ sale_id: s.id, replaces: old?.id ?? 0, doc_date: date.value ?? '', reason: reason.value.trim(), items: rows.filter(r => r.qty() > 0).map(r => ({ sale_item_id: r.i.id, qty: r.qty(), damaged: r.damaged.checked, serials: [...r.serials] })), ...o });

  async function compute() {
    const me = ++turn;
    if (!rows.some(r => r.qty() > 0)) { money = null; say(null); return paint(); }
    try { const m = await api.post('/api/sales-returns', body({ check: true })); if (me !== turn) return; money = m; say(null); } catch (e) { if (me !== turn) return; money = null; say(e.message); }
    paint();
  }
  function paint() {
    save.disabled = !money;
    sums.replaceChildren(...(money ? [['بهای کالاها', money.net], money.tax > 0 && ['مالیات', money.tax], ['جمع مرجوعی', money.total, 'strong'], money.settled > 0 && ['از مانده فاکتور کم می‌شود', money.settled], ['قابل پرداخت به مشتری', money.refundable, 'strong']] : [['جمع مرجوعی', 0, 'strong']]).filter(Boolean).flatMap(([k, v, c]) => [h('span', { class: c }, k), h('span', { class: `n ${c ?? ''}` }, fmt.money(v))]));
    const due = money?.refundable ?? 0;
    if (!due) { refund = null; payBox.replaceChildren(); return; }
    if (refund) { refund.total = due; return; }
    refund = paymentEditor({ total: due, direction: 'out', allowCredit: !!s.customer_id, value: old?.payments.length ? old.payments : null });
    payBox.replaceChildren(...[h('h2', 'پرداخت به مشتری'), s.customer_id && h('p', { class: 'hint' }, 'هر مبلغی که حالا پس ندهید، بستانکاری مشتری می‌ماند و در خرید بعدی مصرف می‌شود.'), refund].filter(Boolean));
  }
  const save = button(old ? 'ثبت مرجوعی اصلاح‌شده' : 'ثبت مرجوعی', { primary: true, run: async () => {
    if (!reason.value.trim()) { reasonField.error('دلیل مرجوعی را بنویسید.'); reason.focus(); return; }
    if (refund && !refund.validate()) return;
    const done = await api.post('/api/sales-returns', body({ refund: refund?.value ?? [] }), { requestId });
    toast(`مرجوعی ${done.number} ثبت شد.`);
    go(`#/sales-returns/${done.id}`);
  } });
  el.append(h('style', CSS), pageHead(old ? `اصلاح مرجوعی ${old.number}` : `مرجوعی از فاکتور ${s.number}`, { sub: `${s.customer_name ?? 'مشتری متفرقه'}، ${fmt.date(s.doc_date)}`, actions: [button('همه کالاها', { onclick: () => { for (const r of rows) { if (r.input) r.input.value = r.left; else for (const c of r.box.children) { c.checked = true; r.serials.add(c.textContent); } } compute(); } })] }),
    h('div', { class: 'split' }, h('div', { class: 'stack' },
      h('div', { class: 'table-wrap' }, h('table', { class: 'lines return-rows' }, h('thead', h('tr', ['کالا', 'قابل برگشت', 'تعداد برگشتی', 'وضعیت کالا'].map(t => h('th', { scope: 'col' }, t)))),
        h('tbody', rows.map(r => h('tr', h('td', r.i.product_name, h('div', { class: 'hint' }, `${fmt.money(r.i.net + r.i.tax, { unit: true })} برای ${fmt.qty(r.i.unit_qty)} ${r.i.unit_name}`)), h('td', { class: 'nowrap' }, `${fmt.qty(r.left)} ${r.i.base_unit_name}`), h('td', r.box), h('td', r.i.is_service ? '' : r.damaged)))))),
      h('p', { class: 'hint' }, 'کالای سالم به انبار برمی‌گردد. کالای معیوب به ضایعات می‌رود و دوباره فروخته نمی‌شود.'),
      h('div', { class: 'form' }, reasonField, field('تاریخ', date))),
    h('div', { class: 'stack' }, card(`مبلغ (${moneyUnit()})`, sums), problem, save)), payBox);
  payBox.style.maxWidth = '760px';
  paint(); if (old) compute();
  rows[0].input?.focus();
}

async function detail(el, id) {
  const r = await api.get(`/api/sales-returns/${id}`), posted = r.status === 'posted';
  const kv = rows => h('dl', { class: 'kv' }, rows.filter(x => x && x[1]).map(([k, v]) => [h('dt', k), h('dd', v)]));
  el.append(
    pageHead(h('span', `مرجوعی ${fmt.num(r.number)} `, badge(...SALE_STATUS[r.status])), {
      sub: fmt.dateLong(r.doc_date), actions: [
        printMenu('چاپ یا ذخیره PDF', paper => printSaleReturn(id, { paper }), { primary: true }),
        posted && can('sales.return') && { label: 'اصلاح', icon: 'edit', run: () => go(`#/sales-returns/new?replaces=${id}`) },
        posted && can('sales.return') && { label: 'ابطال', icon: 'ban', danger: true, run: async () => {
          const ok = await confirmBox('کالاها دوباره از انبار کم می‌شود و پولی که به مشتری داده‌اید برگشت می‌خورد. مرجوعی باطل شود؟', { reason: true, danger: true, okLabel: 'ابطال' });
          if (!ok) return;
          await api.post(`/api/sales-returns/${id}/void`, ok);
          toast('مرجوعی باطل شد.'); go(`#/sales-returns/${id}`);
        } },
      ].filter(Boolean),
    }),
    h('div', { class: 'split' }, h('div', { class: 'stack' },
      dataTable({ rows: r.items, columns: [
        { key: 'product_name', label: 'کالا', render: i => h('div', i.product_name, i.serials.length > 0 && h('div', { class: 'hint' }, `سریال ${i.serials.join('، ')}`)) }, { key: 'qty', label: 'تعداد', render: i => `${fmt.qty(i.qty)} ${i.unit_name}` },
        { key: 'damaged', label: 'وضعیت کالا', type: 'badge', tones: { 0: ['سالم', 'ok'], 1: ['معیوب', 'warn'] } }, { key: 'net', label: 'بها', type: 'money', sum: true }, r.tax > 0 && { key: 'tax', label: 'مالیات', type: 'money', sum: true }, { key: 'total', label: 'جمع', type: 'money', sum: true }] }),
      r.payments.length > 0 && dataTable({ title: 'پرداخت به مشتری', rows: r.payments, onrow: can('treasury.view') ? p => go(`#/payments/${p.id}`) : undefined, columns: [{ key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'method_name', label: 'روش' }, { key: 'fund_name', label: 'صندوق یا بانک' }, { key: 'amount', label: 'مبلغ', type: 'money' }] }),
      r.entries?.length > 0 && dataTable({ title: 'اسناد حسابداری', rows: r.entries, onrow: e => go(`#/journal/${e.id}`), columns: [{ key: 'number', label: 'سند', type: 'num' }, { key: 'entry_date', label: 'تاریخ', type: 'date' }, { key: 'description', label: 'شرح' }, { key: 'amount', label: 'مبلغ', type: 'money' }] }),
      can('audit.view') && card('تاریخچه', historyBox('sale_return', id))),
    h('div', { class: 'stack' }, card('مشخصات', kv([['فاکتور', h('a', { href: `#/sales/${r.sale_id}` }, r.sale_number)], ['مشتری', r.customer_name ?? 'مشتری متفرقه'], ['دلیل', r.reason], ['انبار', r.warehouse_name], ['جمع مرجوعی', fmt.money(r.total, { unit: true })],
      r.settled > 0 && ['کم‌شده از مانده فاکتور', fmt.money(r.settled, { unit: true })], r.refund > 0 && ['پرداخت به مشتری', fmt.money(r.refund, { unit: true })], posted && r.total - r.settled - r.refund > 0 && ['بستانکاری مشتری', fmt.money(r.total - r.settled - r.refund, { unit: true })], ['ثبت‌کننده', r.user_name]])))));
}
