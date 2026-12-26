import { h, api, fmt, can, go, button, card, form, filterBar, dataTable, pageHead, menu, confirmBox, toast, lookup, newRequestId, jalali, historyBox } from '../ui.js';
import { goodsGrid, goodsTable, kv, lineDetails, printDocument, queryItems, statusBadge, STATUS } from './stock-lines.js';

const KIND = { // title, grid mode, reasons offered, hint
  receipt: ['رسید انبار', 'in', [], 'ورود کالایی که خرید نیست؛ مثل هدیه یا کالای پیداشده. برای خرید، فاکتور خرید ثبت کنید.'],
  issue: ['حوالهٔ خروج', 'out', ['مصرف داخلی', 'نمونهٔ تبلیغاتی', 'هدیه'], 'خروج کالایی که فروش نیست؛ مثل مصرف داخلی.'],
  waste: ['ضایعات', 'out', ['تاریخ گذشته', 'شکسته یا معیوب', 'گم‌شده'], 'کالای خراب، شکسته یا تاریخ‌گذشته از موجودی کم می‌شود.'],
  adjust: ['اصلاح موجودی', 'adjust', ['اشتباه در ثبت', 'مغایرت با شمارش'], 'کم یا زیاد کردن موجودی چند کالا. برای شمارش کل انبار از انبارگردانی استفاده کنید.'],
  opening: ['موجودی اولیه', 'in', [], 'موجودی کالاها در شروع کار با برنامه.'],
};
const NEEDS_REASON = ['issue', 'waste', 'adjust'];

function list(el) {
  let filters = {};
  const table = dataTable({
    title: 'سندهای انبار', columns: [
      { key: 'number', label: 'شماره', type: 'num', sortable: true }, { key: 'kind', label: 'نوع', type: 'text', render: r => KIND[r.kind][0] }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true },
      { key: 'warehouse_name', label: 'انبار' }, { key: 'reason', label: 'دلیل' }, { key: 'items', label: 'ردیف', type: 'num' }, can('products.cost') && { key: 'value', label: 'ارزش', type: 'money', sum: true, sortable: true },
      { key: 'user_name', label: 'ثبت‌کننده' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: STATUS },
    ],
    load: p => api.get('/api/stock-docs', { ...filters, ...p }), onrow: r => go(`#/stock-docs/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '', empty: 'سندی با این مشخصات نیست.',
  });
  const add = button('سند جدید', { icon: 'plus', primary: true, 'aria-haspopup': 'menu', onclick: () => menu(add, Object.entries(KIND).map(([k, v]) => ({ label: v[0], run: () => go(`#/stock-docs/new?kind=${k}`) }))) });
  el.append(pageHead('ورود، خروج و ضایعات', { actions: [add] }),
    filterBar([{ name: 'q', label: 'جستجو', placeholder: 'شماره، کالا یا دلیل' }, { name: 'kind', label: 'نوع', type: 'select', options: Object.entries(KIND).map(([value, v]) => ({ value, label: v[0] })) },
      { name: 'warehouse_id', label: 'انبار', type: 'select', options: lookup('warehouses') }, { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'posted', label: 'ثبت‌شده' }, { value: 'void', label: 'باطل' }] },
      { name: 'range', label: 'تاریخ', type: 'daterange', value: 'all' }], ({ range, ...v }) => { filters = { ...v, ...range }; table.reload(); }), table);
}

async function edit(el, id, query) {
  const doc = id ? await api.get(`/api/stock-docs/${id}`) : null, kind = doc?.kind ?? (KIND[query.kind] ? query.kind : 'receipt'), [title, mode, reasons, hint] = KIND[kind];
  const warehouses = await lookup('warehouses'), requestId = newRequestId();
  if (doc?.status === 'void') return go(`#/stock-docs/${id}`);
  const listId = 'doc-reasons';
  const head = form([
    { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: doc?.doc_date ?? jalali.today() },
    { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: warehouses, value: doc?.warehouse_id ?? (Number(query.warehouse_id) || warehouses[0]?.id) },
    { name: 'reason', label: 'دلیل', required: NEEDS_REASON.includes(kind), value: doc?.reason ?? query.reason, list: reasons.length ? listId : null },
    { name: 'note', label: 'توضیح', value: doc?.note },
    doc && { name: 'edit_reason', label: 'دلیل ویرایش', hint: 'در تاریخچهٔ سند می‌ماند.', span: 'full' },
  ], { columns: 4, onsubmit: () => grid.focus() });
  const grid = goodsGrid({ mode, warehouse: () => head.input('warehouse_id').value, items: doc?.items ?? queryItems(query) });
  head.input('warehouse_id').addEventListener('change', () => grid.refresh().catch(e => toast(e.message, 'error')));
  const back = id ? `#/stock-docs/${id}` : '#/stock-docs';
  const save = button(doc ? 'ذخیرهٔ تغییرات' : `ثبت ${title}`, { primary: true, icon: 'check', run: async () => {
    if (!head.validate() || !grid.validate()) return;
    const body = { ...head.values(), kind, version: doc?.version, items: grid.items() };
    const r = doc ? await api.put(`/api/stock-docs/${id}`, body) : await api.post('/api/stock-docs', body, { requestId });
    toast(`${title} شماره ${r.number} ذخیره شد.`);
    go(`#/stock-docs/${r.id}`);
  } });
  el.append(pageHead(doc ? `ویرایش ${title} شماره ${doc.number}` : `${title} جدید`, { sub: hint, actions: [button('انصراف', { onclick: () => go(back) }), save] }),
    card(null, head, h('datalist', { id: listId }, reasons.map(r => h('option', { value: r }, r)))), card('کالاها', grid));
  await grid.ready;
  grid.focus();
  return grid.stop;
}

async function view(el, id) {
  const d = await api.get(`/api/stock-docs/${id}`), money = can('products.cost'), adjust = d.kind === 'adjust', live = d.status === 'posted' && can('stock.docs');
  const rows = d.items.map((r, i) => ({ ...r, row: i + 1, details: lineDetails(r) }));
  const columns = [{ key: 'row', label: '#', type: 'num' }, { key: 'code', label: 'کد' }, { key: 'name', label: 'کالا' }, { key: 'qty', label: adjust ? 'تعداد (− کسری)' : 'تعداد', type: 'qty' }, { key: 'unit_name', label: 'واحد' },
    money && { key: 'unit_cost', label: 'بهای واحد', type: 'money' }, money && { key: 'value', label: 'ارزش', type: 'money' }, rows.some(r => r.details) && { key: 'details', label: 'سری، انقضا و سریال' }].filter(Boolean);
  const sum = k => rows.reduce((s, r) => s + r[k], 0), foot = columns.map((c, i) => c.key === 'name' ? 'جمع' : c.key === 'qty' || c.key === 'value' ? sum(c.key) : '');
  const title = `${d.title} شماره ${d.number}`;
  el.append(pageHead(title, { actions: [
    { label: 'بازگشت به فهرست', icon: 'arrow-right', run: () => go('#/stock-docs') },
    { label: 'چاپ', icon: 'print', run: () => printDocument({ branch: d.branch_id, title, info: [['تاریخ', fmt.date(d.doc_date)], ['انبار', d.warehouse_name], ['دلیل', d.reason], ['ثبت‌کننده', d.user_name]], columns, rows: rows.map(r => columns.map(c => r[c.key])), foot, note: d.note, signs: ['انباردار', 'تحویل‌گیرنده', 'مدیر'] }) },
    live && { label: 'ویرایش', icon: 'edit', run: () => go(`#/stock-docs/${id}/edit`) },
    live && { label: 'ابطال', icon: 'ban', danger: true, run: async () => {
      const ok = await confirmBox(`${title} باطل شود؟ موجودی و سند حسابداری آن برمی‌گردد.`, { danger: true, reason: true, okLabel: 'ابطال سند' });
      if (!ok) return;
      await api.post(`/api/stock-docs/${id}/void`, ok); toast('سند باطل شد.'); go(`#/stock-docs/${id}`);
    } },
  ].filter(Boolean) }),
  card(null, kv([['وضعیت', statusBadge(d.status)], ['دلیل ابطال', d.void_reason], ['تاریخ', fmt.date(d.doc_date)], ['انبار', d.warehouse_name], ['دلیل', d.reason], ['توضیح', d.note], ['ثبت‌کننده', `${d.user_name}، ${fmt.dateTime(d.created_at)}`]])),
  card('کالاها', goodsTable(columns, rows, foot)), can('audit.view') ? card('تاریخچه', historyBox('stock_document', id)) : '');
}

export default { title: 'ورود، خروج و ضایعات', render(el, { id, path, query }) {
  if (!id) return list(el);
  return id === 'new' || path[1] === 'edit' ? edit(el, id === 'new' ? null : id, query) : view(el, id);
} };
