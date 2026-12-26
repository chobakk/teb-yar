import { h, api, fmt, can, go, button, card, form, filterBar, dataTable, pageHead, confirmBox, toast, lookup, newRequestId, jalali, historyBox } from '../ui.js';
import { goodsGrid, goodsTable, kv, lineDetails, printDocument, queryItems, statusBadge, STATUS } from './stock-lines.js';

const place = (warehouse, branch, other) => branch === other ? warehouse : `${warehouse} (${branch})`;

function list(el) {
  let filters = {};
  const table = dataTable({
    title: 'حواله‌های انتقال', columns: [
      { key: 'number', label: 'شماره', type: 'num', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'from_name', label: 'از انبار', render: r => place(r.from_name, r.from_branch, r.to_branch) },
      { key: 'to_name', label: 'به انبار', render: r => place(r.to_name, r.to_branch, r.from_branch) }, { key: 'items', label: 'ردیف', type: 'num' }, can('products.cost') && { key: 'value', label: 'ارزش', type: 'money', sum: true, sortable: true },
      { key: 'note', label: 'توضیح' }, { key: 'user_name', label: 'ثبت‌کننده' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: STATUS },
    ],
    load: p => api.get('/api/transfers', { ...filters, ...p }), onrow: r => go(`#/transfers/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '', empty: 'هنوز کالایی بین انبارها جابه‌جا نشده است.',
  });
  el.append(pageHead('انتقال بین انبارها', { actions: [{ label: 'انتقال جدید', icon: 'plus', primary: true, run: () => go('#/transfers/new') }] }),
    filterBar([{ name: 'q', label: 'جستجو', placeholder: 'شماره، کالا یا توضیح' }, { name: 'warehouse_id', label: 'انبار', type: 'select', options: lookup('warehouses') },
      { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'posted', label: 'ثبت‌شده' }, { value: 'void', label: 'باطل' }] }, { name: 'range', label: 'تاریخ', type: 'daterange', value: 'all' }],
    ({ range, ...v }) => { filters = { ...v, ...range }; table.reload(); }), table);
}

async function edit(el, id, query) {
  const [doc, own, all] = await Promise.all([id ? api.get(`/api/transfers/${id}`) : null, lookup('warehouses'), api.get('/api/stock/warehouses')]), requestId = newRequestId();
  if (doc?.status === 'void') return go(`#/transfers/${id}`);
  if (all.length < 2) {
    el.append(pageHead('انتقال جدید'), card(null, h('p', 'برای انتقال، دست‌کم دو انبار لازم است. انبار جدید را در تنظیمات تعریف کنید.')));
    return;
  }
  const from = doc?.from_warehouse_id ?? own[0]?.id, branches = new Set(all.map(w => w.branch_id)).size > 1;
  const head = form([
    { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: doc?.doc_date ?? jalali.today() },
    { name: 'from_warehouse_id', label: 'از انبار', type: 'select', required: true, options: own, value: from },
    { name: 'to_warehouse_id', label: 'به انبار', type: 'select', required: true, options: all.map(w => ({ value: w.id, label: branches ? `${w.name} (${w.branch_name})` : w.name })), value: doc?.to_warehouse_id ?? all.find(w => w.id !== from)?.id, validate: (v, a) => v === a.from_warehouse_id ? 'انبار مقصد باید با مبدأ فرق داشته باشد.' : null },
    { name: 'note', label: 'توضیح', value: doc?.note },
    doc && { name: 'reason', label: 'دلیل ویرایش', hint: 'در تاریخچهٔ حواله می‌ماند.', span: 'full' },
  ], { columns: 4, onsubmit: () => grid.focus() });
  const grid = goodsGrid({ mode: 'out', warehouse: () => head.input('from_warehouse_id').value, items: doc?.items ?? queryItems(query) });
  head.input('from_warehouse_id').addEventListener('change', () => grid.refresh().catch(e => toast(e.message, 'error')));
  const save = button(doc ? 'ذخیرهٔ تغییرات' : 'ثبت انتقال', { primary: true, icon: 'check', run: async () => {
    if (!head.validate() || !grid.validate()) return;
    const body = { ...head.values(), version: doc?.version, items: grid.items() };
    const r = doc ? await api.put(`/api/transfers/${id}`, body) : await api.post('/api/transfers', body, { requestId });
    toast(`حوالهٔ انتقال شماره ${r.number} ذخیره شد.`);
    go(`#/transfers/${r.id}`);
  } });
  el.append(pageHead(doc ? `ویرایش حوالهٔ انتقال شماره ${doc.number}` : 'انتقال جدید', { sub: 'کالا با همان بهای تمام‌شده به انبار دیگر می‌رود و سود و زیانی ندارد.', actions: [button('انصراف', { onclick: () => go(id ? `#/transfers/${id}` : '#/transfers') }), save] }),
    card(null, head), card('کالاها', grid));
  await grid.ready;
  grid.focus();
  return grid.stop;
}

async function view(el, id) {
  const d = await api.get(`/api/transfers/${id}`), live = d.status === 'posted' && d.can_edit && can('stock.docs');
  const rows = d.items.map((r, i) => ({ ...r, row: i + 1, details: lineDetails(r) }));
  const columns = [{ key: 'row', label: '#', type: 'num' }, { key: 'code', label: 'کد' }, { key: 'name', label: 'کالا' }, { key: 'qty', label: 'تعداد', type: 'qty' }, { key: 'unit_name', label: 'واحد' }, rows.some(r => r.details) && { key: 'details', label: 'سری و سریال' }].filter(Boolean);
  const shown = [...columns, can('products.cost') && { key: 'value', label: 'ارزش', type: 'money' }].filter(Boolean);
  const foot = cols => cols.map(c => c.key === 'name' ? 'جمع' : ['qty', 'value'].includes(c.key) ? rows.reduce((s, r) => s + r[c.key], 0) : '');
  const title = `حوالهٔ انتقال شماره ${d.number}`, from = place(d.from_name, d.from_branch, d.to_branch), to = place(d.to_name, d.to_branch, d.from_branch);
  el.append(pageHead(title, { actions: [
    { label: 'بازگشت به فهرست', icon: 'arrow-right', run: () => go('#/transfers') },
    { label: 'چاپ حواله', icon: 'print', run: () => printDocument({ branch: d.from_branch_id === d.to_branch_id && d.from_branch_id, title, info: [['تاریخ', fmt.date(d.doc_date)], ['ثبت‌کننده', d.user_name], ['از انبار', from], ['به انبار', to]], columns, rows: rows.map(r => columns.map(c => r[c.key])), foot: foot(columns), note: d.note, signs: ['تحویل‌دهنده', 'راننده', 'تحویل‌گیرنده'] }) },
    live && { label: 'ویرایش', icon: 'edit', run: () => go(`#/transfers/${id}/edit`) },
    live && { label: 'ابطال', icon: 'ban', danger: true, run: async () => {
      const ok = await confirmBox(`${title} باطل شود؟ کالاها به «${d.from_name}» برمی‌گردد.`, { danger: true, reason: true, okLabel: 'ابطال حواله' });
      if (!ok) return;
      await api.post(`/api/transfers/${id}/void`, ok); toast('حواله باطل شد.'); go(`#/transfers/${id}`);
    } },
  ].filter(Boolean) }),
  card(null, kv([['وضعیت', statusBadge(d.status)], ['دلیل ابطال', d.void_reason], ['تاریخ', fmt.date(d.doc_date)], ['از انبار', from], ['به انبار', to], ['توضیح', d.note], ['ثبت‌کننده', `${d.user_name}، ${fmt.dateTime(d.created_at)}`]])),
  card('کالاها', goodsTable(shown, rows, foot(shown))), can('audit.view') ? card('تاریخچه', historyBox('transfer', id)) : '');
}

export default { title: 'انتقال بین انبارها', render(el, { id, path, query }) {
  if (!id) return list(el);
  return id === 'new' || path[1] === 'edit' ? edit(el, id === 'new' ? null : id, query) : view(el, id);
} };
