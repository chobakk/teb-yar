// Cash box shifts: open with a count, close with a count, see the difference.
import { h, api, can, fmt, go, button, badge, card, modal, toast, confirmBox, newRequestId, form, filterBar, dataTable, pageHead, statTile, lookup } from '../ui.js';
import { kv, sourceLink } from '../print/treasury.js';

const diffText = d => d ? `${fmt.money(Math.abs(d), { unit: true })} ${d > 0 ? 'اضافه' : 'کسری'}` : 'بدون اختلاف';
const diffTone = d => d > 0 ? 'warn' : d < 0 ? 'bad' : 'ok';

/** Count dialog: shows at once how far the counted money is from the books. */
function countDialog({ title, name, expected, expectedLabel, ok, send }) {
  const requestId = newRequestId(), diff = h('p', { role: 'status' });
  const f = form([{ name: 'counted', label: 'پول شمرده‌شده در صندوق', type: 'money', required: true, hint: 'همهٔ پول نقد داخل صندوق را بشمارید.' }, { name: 'note', label: 'توضیح' }], { columns: 1 });
  const paint = () => { const v = f.input('counted').value; diff.replaceChildren(v === null ? '' : badge(diffText(v - expected), diffTone(v - expected)), v !== null && v !== expected ? ' این اختلاف در حسابداری ثبت می‌شود.' : ''); };
  f.addEventListener('input', paint);
  modal({ title, width: 440, body: [kv([['صندوق', name], [expectedLabel, h('strong', fmt.money(expected, { unit: true }))]]), f, diff], actions: [{ label: ok, primary: true, run: async close => {
    if (!f.validate()) return;
    const v = f.values();
    await send({ amount: v.counted, note: v.note }, { requestId }); close();
  } }, { label: 'انصراف' }] });
}

const openDialog = (box, done) => countDialog({ title: 'باز کردن شیفت', name: box.name, expected: box.balance, expectedLabel: 'موجودی صندوق در برنامه', ok: 'باز کردن شیفت', send: async (v, o) => {
  await api.post('/api/shifts', { cashbox_id: box.id, opening_amount: v.amount, note: v.note }, o); toast('شیفت باز شد.'); done();
} });
const closeDialog = (s, done) => countDialog({ title: 'بستن شیفت', name: s.cashbox_name, expected: s.expected_amount, expectedLabel: 'باید در صندوق باشد', ok: 'بستن شیفت', send: async (v, o) => {
  const r = await api.post(`/api/shifts/${s.id}/close`, { counted_amount: v.amount, note: v.note }, o); toast(`شیفت بسته شد، ${diffText(r.difference)}.`); done();
} });

async function overview(el) {
  const boxes = h('div', { class: 'cols', style: { '--min': '280px' } });
  const load = async () => {
    const r = await api.get('/api/shifts/current');
    boxes.replaceChildren(...r.cashboxes.map(b => {
      const mine = b.mine || can('shifts.manage'), shift = b.shift_id;
      return card(b.name, h('p', shift ? badge('شیفت باز', 'info') : badge('شیفت بسته', 'muted'), ' ', shift ? `${b.user_name}، از ${fmt.dateTime(b.opened_at)}` : 'برای شروع کار، پول صندوق را بشمارید و شیفت را باز کنید.'),
        kv([['موجودی در برنامه', mine || !shift ? h('strong', fmt.money(b.balance, { unit: true })) : null]]),
        h('div', { class: 'toolbar' }, shift ? mine && [button('بستن شیفت', { primary: true, icon: 'lock', run: async () => closeDialog(await api.get(`/api/shifts/${shift}`), reload) }), button('جزئیات', { ghost: true, onclick: () => go(`#/shifts/${shift}`) })] : button('باز کردن شیفت', { primary: true, icon: 'play', onclick: () => openDialog(b, reload) })));
    }));
    if (!r.cashboxes.length) boxes.append(card(null, h('p', 'صندوق فعالی برای شما تعریف نشده است.')));
  };
  const reload = () => { load(); table.reload(); };
  let filter = {};
  const bar = filterBar([{ name: 'range', label: 'تاریخ', type: 'daterange', value: 'month' }, { name: 'cashbox_id', label: 'صندوق', type: 'select', options: lookup('cashboxes') }, can('shifts.manage') && { name: 'user_id', label: 'کاربر', type: 'select', options: lookup('users') }, { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'open', label: 'باز' }, { value: 'closed', label: 'بسته' }, { value: 'diff', label: 'دارای اختلاف' }] }].filter(Boolean), v => { const { range, ...x } = v; filter = { ...x, ...range }; table.reload(); });
  filter = { ...bar.values().range };
  const sums = h('div', { class: 'stats' });
  const table = dataTable({
    title: can('shifts.manage') ? 'گزارش شیفت‌ها' : 'شیفت‌های من', onrow: r => go(`#/shifts/${r.id}`), empty: 'در این بازه شیفتی نیست.',
    columns: [{ key: 'id', label: 'شماره', type: 'num' }, { key: 'cashbox_name', label: 'صندوق' }, { key: 'user_name', label: 'کاربر' }, { key: 'opened_at', label: 'شروع', type: 'datetime', sortable: true }, { key: 'closed_at', label: 'پایان', type: 'datetime' }, { key: 'opening_amount', label: 'اول شیفت', type: 'money' }, { key: 'cash_in', label: 'ورود', type: 'money' }, { key: 'cash_out', label: 'خروج', type: 'money' }, { key: 'expected_amount', label: 'باید باشد', type: 'money' }, { key: 'counted_amount', label: 'شمرده‌شده', type: 'money' }, { key: 'difference', label: 'اختلاف', type: 'money', sum: true, sortable: true }],
    load: async p => {
      const r = await api.get('/api/shifts', { ...p, ...filter });
      sums.replaceChildren(...(r.total ? [statTile({ label: 'جمع کسری', value: fmt.money(r.sums.shortage, { unit: true }), tone: r.sums.shortage ? 'bad' : '' }), statTile({ label: 'جمع اضافه', value: fmt.money(r.sums.surplus, { unit: true }), tone: r.sums.surplus ? 'warn' : '' })] : []));
      return r;
    },
  });
  await load();
  el.append(pageHead('شیفت صندوق'), boxes, bar, sums, table);
}

async function detail(el, id) {
  const s = await api.get(`/api/shifts/${id}`), open = !s.closed_at, reload = () => go(`#/shifts/${id}`);
  const reopen = async () => {
    const ok = await confirmBox('شیفت دوباره باز شود؟ شمارش آخر و سند اختلاف آن برمی‌گردد.', { reason: true, danger: true, okLabel: 'باز کردن دوباره' });
    if (ok) { await api.post(`/api/shifts/${id}/reopen`, ok); toast('شیفت دوباره باز شد.'); reload(); }
  };
  el.append(pageHead(`شیفت ${fmt.num(s.id)}، ${s.cashbox_name}`, { sub: s.user_name, actions: [badge(open ? 'باز' : 'بسته', open ? 'info' : 'muted'), open ? { label: 'بستن شیفت', icon: 'lock', primary: true, run: () => closeDialog(s, reload) } : can('shifts.manage') && { label: 'باز کردن دوباره', icon: 'undo', run: reopen }].filter(Boolean) }),
    h('div', { class: 'stats' }, statTile({ label: 'پول اول شیفت', value: fmt.money(s.opening_amount, { unit: true }) }), statTile({ label: 'ورود نقد', value: fmt.money(s.cash_in, { unit: true }) }), statTile({ label: 'خروج نقد', value: fmt.money(s.cash_out, { unit: true }) }), statTile({ label: 'باید در صندوق باشد', value: fmt.money(s.expected_amount, { unit: true }) }), !open && statTile({ label: 'شمرده‌شده', value: fmt.money(s.counted_amount, { unit: true }), sub: diffText(s.difference), tone: s.difference ? diffTone(s.difference) : 'ok' })),
    card(null, kv([['شروع', fmt.dateTime(s.opened_at)], ['پایان', fmt.dateTime(s.closed_at)], ['بسته‌شده به دست', s.closed_by_name], ['توضیح', s.note], ...s.other_methods.map(m => [`دریافت ${m.name}`, `${fmt.money(m.amount, { unit: true })} در ${fmt.num(m.n)} سند`])])),
    dataTable({ title: 'گردش نقدی شیفت', rows: s.rows, empty: 'در این شیفت پول نقدی جابه‌جا نشده است.', columns: [{ key: 'created_at', label: 'زمان', type: 'datetime' }, { key: 'source_type', label: 'سند', render: sourceLink, sortable: false }, { key: 'description', label: 'شرح' }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true }] }));
}

export default {
  title: 'شیفت صندوق',
  async render(el, { id }) { await (id ? detail(el, Number(id)) : overview(el)); },
};
