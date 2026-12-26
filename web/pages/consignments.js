import { h, api, fmt, can, go, button, card, form, filterBar, dataTable, pageHead, badge, modal, confirmBox, toast, lookup, newRequestId, jalali, searchCustomers, searchSuppliers, searchProducts } from '../ui.js';
import { goodsGrid, kv, printDocument } from './stock-lines.js';

const DIRECTION = { out: 'امانی داده‌ایم', in: 'امانی گرفته‌ایم' };
const state = r => r.status === 'void' ? badge('باطل', 'bad') : r.status === 'returned' ? badge('برگشته', 'ok') : r.overdue ? badge('از مهلت گذشته', 'bad') : r.returned_qty ? badge('بخشی برگشته', 'warn') : badge('باز', 'info');

const canCreate = () => can('stock.docs') && (can('customers.view') || can('suppliers.view')); // the other side has to be picked from one of the lists

/** Fields for the other side: the kind of party and one picker for each kind. */
const partyFields = (d = {}) => [
  { name: 'party_type', label: 'طرف حساب', type: 'select', required: true, options: [(can('customers.view') || d.party_type === 'customer') && { value: 'customer', label: 'مشتری' }, (can('suppliers.view') || d.party_type === 'supplier') && { value: 'supplier', label: 'تأمین‌کننده' }].filter(Boolean), value: d.party_type },
  ...[['customer', 'نام مشتری', searchCustomers], ['supplier', 'نام تأمین‌کننده', searchSuppliers]].map(([type, label, search]) => ({ name: type, label, type: 'picker', required: true, search, value: d.party_id && d.party_type === type ? { id: d.party_id, label: d.party_name } : null, visible: v => v.party_type === type })),
];
const party = ({ customer, supplier, ...v }) => ({ ...v, party_id: customer ?? supplier });
const dueCheck = (v, a) => v && a.doc_date && v < a.doc_date ? 'مهلت باید بعد از تاریخ باشد.' : null;

function list(el) {
  let filters = { status: 'open' };
  const table = dataTable({
    title: 'کالاهای امانی', columns: [{ key: 'number', label: 'شماره', type: 'num', sortable: true }, { key: 'direction', label: 'نوع', render: r => DIRECTION[r.direction] }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true }, { key: 'name', label: 'کالا' }, { key: 'party_name', label: 'طرف حساب' },
      { key: 'qty', label: 'تعداد', type: 'qty' }, { key: 'returned_qty', label: 'برگشته', type: 'qty' }, { key: 'remaining', label: 'مانده', type: 'qty', sum: true, render: r => r.status === 'open' ? fmt.qty(r.remaining) : '0' }, { key: 'due_date', label: 'مهلت برگشت', type: 'date', sortable: true }, { key: 'status', label: 'وضعیت', type: 'badge', render: state }],
    actions: [{ label: 'ثبت برگشت', icon: 'undo', show: r => r.status === 'open' && can('stock.docs'), run: r => giveBack(r, () => table.reload({ keepPage: true })) }],
    load: p => api.get('/api/consignments', { ...filters, ...p }), onrow: r => go(`#/consignments/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '', empty: 'کالای امانی با این مشخصات نیست.',
  });
  const bar = filterBar([{ name: 'q', label: 'جستجو', placeholder: 'کالا، شخص یا شماره' }, { name: 'direction', label: 'نوع', type: 'select', options: Object.entries(DIRECTION).map(([value, label]) => ({ value, label })) },
    { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'open', label: 'باز' }, { value: 'overdue', label: 'از مهلت گذشته' }, { value: 'returned', label: 'برگشته' }, { value: 'void', label: 'باطل' }], value: 'open' }, { name: 'warehouse_id', label: 'انبار', type: 'select', options: lookup('warehouses') }], v => { filters = v; table.reload(); });
  el.append(pageHead('کالای امانی', { sub: 'کالایی که امانی داده‌اید مال شماست و در موجودی می‌ماند. کالای امانی گرفته‌شده جزو موجودی و حساب‌ها نیست.', actions: canCreate() ? [
    { label: 'امانی گرفتن', icon: 'download', run: () => go('#/consignments/new?direction=in') }, { label: 'امانی دادن', icon: 'upload', primary: true, run: () => go('#/consignments/new?direction=out') }] : [] }), !canCreate() && can('stock.docs') ? h('p', { class: 'hint' }, 'برای ثبت امانی جدید، دسترسی دیدن مشتریان یا تأمین‌کنندگان هم لازم است.') : '', bar, table);
}

function giveBack(r, done) {
  const requestId = newRequestId(), f = form([{ name: 'qty', label: 'تعداد برگشتی', type: 'qty', required: true, value: r.remaining, hint: `مانده: ${fmt.qty(r.remaining)} ${r.unit_name}`, validate: v => v <= 0 || v > r.remaining ? `بین صفر تا ${fmt.qty(r.remaining)} بنویسید.` : null },
    { name: 'doc_date', label: 'تاریخ برگشت', type: 'date', required: true, value: jalali.today() }, { name: 'note', label: 'توضیح', span: 'full' }]);
  modal({ title: `برگشت «${r.name}»`, width: 480, body: [h('p', r.direction === 'out' ? `از ${r.party_name} پس گرفته شد.` : `به ${r.party_name} پس داده شد.`), f], actions: [{ label: 'ثبت برگشت', primary: true, run: async close => {
    if (!f.validate()) return;
    await api.post(`/api/consignments/${r.id}/return`, f.values(), { requestId });
    close(); toast('برگشت ثبت شد.'); done();
  } }, { label: 'انصراف' }] });
}

async function create(el, query) {
  if (!canCreate()) return go('#/consignments');
  const direction = query.direction === 'in' ? 'in' : 'out', requestId = newRequestId(), warehouses = await lookup('warehouses');
  const f = form([...partyFields({ party_type: direction === 'in' && can('suppliers.view') || !can('customers.view') ? 'supplier' : 'customer' }), { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: warehouses, value: warehouses[0]?.id }, { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: jalali.today() },
    { name: 'due_date', label: 'مهلت برگشت', type: 'date', validate: dueCheck }, { name: 'note', label: 'توضیح', span: 2 }], { columns: 4, onsubmit: () => grid.focus() });
  const grid = goodsGrid({ mode: direction === 'in' ? 'plain' : 'lend', warehouse: () => f.input('warehouse_id').value });
  f.input('warehouse_id').addEventListener('change', () => grid.refresh().catch(e => toast(e.message, 'error')));
  el.append(pageHead(direction === 'in' ? 'امانی گرفتن کالا' : 'امانی دادن کالا', { sub: direction === 'in' ? 'این کالا مال شما نیست و به موجودی و ارزش انبار اضافه نمی‌شود.' : 'کالا مال شما می‌ماند، ولی تا برگشت آن موجودی در دسترس کمتر است.', actions: [button('انصراف', { onclick: () => go('#/consignments') }), button('ثبت امانی', { primary: true, icon: 'check', run: async () => {
    if (!f.validate() || !grid.validate()) return;
    const body = { ...party(f.values()), direction, items: grid.items().map(({ product_id, qty }) => ({ product_id, qty })) };
    const r = await api.post('/api/consignments', body, { requestId });
    toast('کالای امانی ثبت شد.'); go(r.ids.length === 1 ? `#/consignments/${r.ids[0]}` : '#/consignments');
  } })] }), card(null, f), card('کالاها', grid));
  f.input(f.values().party_type).focus();
  return grid.stop;
}

async function editBox(k, done) {
  const f = form([...partyFields(k), { name: 'product_id', label: 'کالا', type: 'picker', required: true, search: searchProducts, value: { id: k.product_id, label: k.name } }, { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: await lookup('warehouses'), value: k.warehouse_id },
    { name: 'qty', label: 'تعداد', type: 'qty', required: true, value: k.qty }, { name: 'returned_qty', label: 'تعداد برگشته تا امروز', type: 'qty', required: true, value: k.returned_qty, validate: (v, a) => v > a.qty ? 'بیشتر از تعداد امانی است.' : null }, { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: k.doc_date }, { name: 'due_date', label: 'مهلت برگشت', type: 'date', value: k.due_date, validate: dueCheck },
    { name: 'note', label: 'توضیح', value: k.note }, { name: 'reason', label: 'دلیل ویرایش' }]);
  modal({ title: `ویرایش امانی شماره ${k.number}`, width: 640, body: f, actions: [{ label: 'ذخیرهٔ تغییرات', primary: true, run: async close => {
    if (!f.validate()) return;
    const v = party(f.values());
    await api.put(`/api/consignments/${k.id}`, { ...v, version: k.version });
    close(); toast('تغییرات ذخیره شد.'); done();
  } }, { label: 'انصراف' }] });
}

const EVENT = { return: 'برگشت', edit: 'ویرایش', void: 'ابطال' };
async function view(el, id) {
  const k = await api.get(`/api/consignments/${id}`), write = can('stock.docs') && k.status !== 'void', again = () => go(`#/consignments/${id}`), title = `کالای امانی شماره ${k.number}`;
  el.append(pageHead(title, { sub: DIRECTION[k.direction], actions: [
    { label: 'بازگشت به فهرست', icon: 'arrow-right', run: () => go('#/consignments') },
    { label: 'چاپ رسید', icon: 'print', run: () => printDocument({ branch: k.branch_id, title: k.direction === 'out' ? `رسید تحویل امانی شماره ${k.number}` : `رسید دریافت امانی شماره ${k.number}`, info: [['تاریخ', fmt.date(k.doc_date)], ['مهلت برگشت', fmt.date(k.due_date)], ['طرف حساب', k.party_name], ['تلفن', k.party_phone]],
      columns: [{ label: 'کد' }, { label: 'کالا' }, { label: 'تعداد', type: 'qty' }, { label: 'برگشته', type: 'qty' }, { label: 'واحد' }], rows: [[k.code, k.name, k.qty, k.returned_qty, k.unit_name]], note: k.note, signs: ['تحویل‌دهنده', 'تحویل‌گیرنده'] }) },
    write && k.status === 'open' && { label: 'ثبت برگشت', icon: 'undo', primary: true, run: () => giveBack(k, again) }, write && { label: 'ویرایش', icon: 'edit', run: () => editBox(k, again) },
    write && { label: 'ابطال', icon: 'ban', danger: true, run: async () => {
      const ok = await confirmBox(`${title} باطل شود؟`, { danger: true, reason: true, okLabel: 'ابطال' });
      if (ok) { await api.post(`/api/consignments/${id}/void`, ok); toast('سند باطل شد.'); again(); }
    } }].filter(Boolean) }),
  h('div', { class: 'cols' }, card(null, kv([['وضعیت', state(k)], ['کالا', k.name], ['تعداد', `${fmt.qty(k.qty)} ${k.unit_name}`], ['برگشته', `${fmt.qty(k.returned_qty)} ${k.unit_name}`], ['مانده', `${fmt.qty(k.remaining)} ${k.unit_name}`], ['طرف حساب', k.party_name], ['تلفن', k.party_phone && h('span', { class: 'ltr' }, k.party_phone)], ['انبار', k.warehouse_name], ['تاریخ', fmt.date(k.doc_date)], ['مهلت برگشت', fmt.date(k.due_date)], ['توضیح', k.note], ['ثبت‌کننده', `${k.user_name}، ${fmt.dateTime(k.created_at)}`]])),
    card('رویدادها', k.events.length ? h('ol', k.events.map(e => h('li', `${e.event === 'return' ? fmt.date(e.doc_date) : fmt.dateTime(e.created_at)} · ${EVENT[e.event]}${e.event === 'return' ? ` ${fmt.qty(e.qty)} ${k.unit_name}` : ''}${e.reason ? ` · ${e.reason}` : ''} · ${e.user_name}`))) : h('p', { class: 'muted' }, 'هنوز چیزی برنگشته است.'),
      k.status === 'open' && k.direction === 'out' && h('p', { class: 'hint', style: { marginBlockStart: '10px' } }, 'اگر طرف حساب این کالا را خرید، اول برگشت آن را ثبت کنید و بعد فاکتور فروش بزنید.'))));
}

export default { title: 'کالای امانی', render: (el, { id, query }) => !id ? list(el) : id === 'new' ? create(el, query) : view(el, id) };
