// Cheques, received and issued.
import { h, api, can, fmt, jalali, go, button, badge, card, menu, modal, toast, confirmBox, newRequestId, lookup, form, filterBar, dataTable, pageHead, statTile, tabs, attachmentsBox, historyBox } from '../ui.js';
import { CHECK_STATE, kv, link, fundOptions, splitFund } from '../print/treasury.js';

const state = c => badge(...CHECK_STATE[c.direction][c.state]);
const EVENTS = { create: 'ثبت چک', endorse: 'خرج چک', cancel: 'ابطال سند', undo: 'برگرداندن آخرین تغییر', deposit: 'سپردن به بانک', clear: 'وصول', bounce: 'برگشت خوردن', reopen: 'به جریان انداختن دوباره', return: 'پس دادن', revoke: 'ابطال چک' };
// action → what the dialog says. `when` gives the statuses in which the action is offered.
const ACTIONS = {
  in: [
    { action: 'deposit', label: 'سپردن به بانک', icon: 'bank', when: ['open'], fund: 'bank', text: 'چک برای وصول به کدام حساب سپرده می‌شود؟' },
    { action: 'clear', label: 'وصول شد', icon: 'check', when: ['deposited'], text: 'مبلغ چک به حساب بانکی اضافه می‌شود.' },
    { action: 'clear', label: 'وصول نقدی یا مستقیم', icon: 'money', when: ['open'], fund: 'any', text: 'پول چک به کدام صندوق یا حساب رسید؟' },
    { action: 'endorse', label: 'خرج چک', icon: 'swap', when: ['open'], needs: 'treasury.create' },
    { action: 'bounce', label: 'برگشت خورد', icon: 'alert', danger: true, when: ['deposited', 'endorsed', 'open'], text: 'مبلغ چک دوباره به بدهی مشتری اضافه می‌شود و فاکتورش مانده می‌گیرد. اگر چک خرج شده باشد، بدهی به تأمین‌کننده هم برمی‌گردد.' },
    { action: 'reopen', label: 'دوباره به جریان انداختن', icon: 'refresh', when: ['bounced'], text: 'چک دوباره نزد صندوق می‌آید و بدهی مشتری کم می‌شود.' },
    { action: 'return', label: 'پس دادن به مشتری', icon: 'undo', when: ['bounced'], text: 'لاشهٔ چک به مشتری داده می‌شود. بدهی مشتری سر جای خود می‌ماند.' },
  ],
  out: [
    { action: 'clear', label: 'پاس شد', icon: 'check', when: ['open'], text: 'مبلغ چک از حساب بانکی آن کم می‌شود.' },
    { action: 'bounce', label: 'برگشت خورد', icon: 'alert', danger: true, when: ['open'], text: 'بدهی به طرف حساب برمی‌گردد و فاکتورش مانده می‌گیرد.' },
    { action: 'revoke', label: 'ابطال چک', icon: 'ban', danger: true, when: ['open'], text: 'چک پس گرفته و باطل می‌شود و بدهی به طرف حساب برمی‌گردد.' },
    { action: 'reopen', label: 'دوباره به جریان انداختن', icon: 'refresh', when: ['bounced'], text: 'چک دوباره در انتظار پاس شدن قرار می‌گیرد و بدهی کم می‌شود.' },
    { action: 'return', label: 'پس گرفتن چک', icon: 'undo', when: ['bounced'], text: 'لاشهٔ چک پس گرفته می‌شود. بدهی سر جای خود می‌ماند.' },
  ],
};
const actionsFor = c => can('checks.manage') ? ACTIONS[c.direction].filter(a => a.when.includes(c.status) && can(a.needs)) : [];

async function runAction(c, a, done) {
  if (a.action === 'endorse') return go(`#/payments/new?endorse_check_id=${c.id}`);
  const requestId = newRequestId();
  const options = a.fund === 'bank' ? (await fundOptions()).filter(o => o.value.startsWith('bank')) : a.fund ? await fundOptions() : null;
  if (options && !options.length) return toast('اول یک حساب بانکی تعریف کنید.', 'error');
  const f = form([options && { name: 'fund', label: a.fund === 'bank' ? 'حساب بانکی' : 'صندوق یا حساب', type: 'select', required: true, options }, { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: jalali.today(), validate: v => v > jalali.today() ? 'تاریخ آینده پذیرفته نیست.' : null }, { name: 'note', label: 'توضیح', span: 'full' }]);
  modal({ title: `${a.label}، چک ${c.number}`, width: 480, body: [h('p', { class: 'confirm-text' }, `${fmt.money(c.amount, { unit: true })} ${c.direction === 'in' ? 'از' : 'به'} ${c.party_name || 'مشتری متفرقه'}. ${a.text}`), f], actions: [{ label: a.label, primary: !a.danger, danger: a.danger, run: async close => {
    if (!f.validate()) return;
    const { fund, ...v } = f.values();
    await api.post(`/api/checks/${c.id}/event`, { action: a.action, ...v, ...splitFund(fund) }, { requestId });
    close(); toast('وضعیت چک عوض شد.'); done();
  } }, { label: 'انصراف' }] });
}

async function undoLast(c, done) {
  const ok = await confirmBox(`آخرین تغییر چک ${c.number} برگردانده شود؟ سند حسابداری آن هم برمی‌گردد.`, { danger: true, reason: true, okLabel: 'برگرداندن' });
  if (!ok) return;
  await api.post(`/api/checks/${c.id}/undo`, ok); toast('آخرین تغییر برگردانده شد.'); done();
}

function editCheck(c, done) {
  const requestId = newRequestId();
  const f = form([{ name: 'number', label: 'شماره چک', required: true, value: c.number, dir: 'ltr' }, { name: 'sayad_id', label: 'شناسه صیاد', value: c.sayad_id, dir: 'ltr', maxlength: 16 }, { name: 'due_date', label: 'سررسید', type: 'date', required: true, value: c.due_date }, { name: 'issue_date', label: 'تاریخ صدور', type: 'date', value: c.issue_date },
    { name: 'bank_name', label: 'بانک', value: c.bank_name }, { name: 'bank_branch', label: 'شعبه', value: c.bank_branch }, { name: 'owner_name', label: 'صاحب چک', value: c.owner_name }, { name: 'note', label: 'توضیح', value: c.note }, { name: 'reason', label: 'دلیل ویرایش', required: true, span: 'full' }]);
  modal({ title: `ویرایش چک ${c.number}`, width: 600, body: [f, h('p', { class: 'hint' }, 'برای تغییر مبلغ یا طرف حساب، سند دریافت یا پرداخت چک را ویرایش کنید.')], actions: [{ label: 'ذخیره', primary: true, run: async close => {
    if (!f.validate()) return;
    const v = f.values();
    await api.put(`/api/checks/${c.id}`, { ...v, issue_date: v.issue_date ?? '' }, { requestId }); close(); toast('چک ویرایش شد.'); done();
  } }, { label: 'انصراف' }] });
}

const dueTone = c => ['open', 'deposited'].includes(c.status) && c.due_date < jalali.today() ? 'neg' : '';
function checkTable(direction, params, { title, empty, changed, pageSize } = {}) {
  const table = dataTable({
    title, exportName: title ?? 'چک‌ها', empty, pageSize, onrow: r => go(`#/checks/${r.id}`),
    columns: [{ key: 'due_date', label: 'سررسید', type: 'date', sortable: true, render: r => h('span', { class: dueTone(r) }, fmt.date(r.due_date)), exportValue: r => r.due_date }, { key: 'number', label: 'شماره', sortable: true }, !direction && { key: 'direction', label: 'نوع', render: r => r.direction === 'in' ? 'دریافتی' : 'پرداختی' },
      { key: 'party_name', label: direction === 'out' ? 'در وجه' : direction ? 'از' : 'طرف حساب', render: r => r.party_name || 'مشتری متفرقه' }, { key: 'bank', label: 'بانک', render: r => r.direction === 'out' ? r.bank_account_name : [r.bank_name, r.owner_name && `به نام ${r.owner_name}`].filter(Boolean).join('، ') },
      { key: 'where', label: 'نزد', render: r => r.direction === 'out' ? '' : r.status === 'endorsed' ? r.endorsed_name : r.status === 'deposited' || r.status === 'cleared' ? r.bank_account_name : '' }, { key: 'state', label: 'وضعیت', type: 'badge', render: state }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true, sortable: true }].filter(c => c && !(direction === 'out' && c.key === 'where')),
    load: p => api.get('/api/checks', { ...p, direction, ...params() }),
    actions: ['in', 'out'].filter(d => !direction || d === direction).flatMap(d => can('checks.manage') ? ACTIONS[d].filter(a => can(a.needs)).map(a => ({ label: a.label, icon: a.icon, danger: a.danger, show: r => r.direction === d && a.when.includes(r.status), run: r => runAction(r, a, () => { table.reload({ keepPage: true }); changed?.(); }) })) : []),
  });
  return table;
}

async function overview(el, query) {
  const stats = h('div', { class: 'stats' });
  const loadStats = async () => {
    const today = jalali.today(), r = await api.get('/api/checks/calendar', { from: today, to: today }), by = Object.fromEntries(r.totals.map(t => [t.direction, t]));
    const tile = (t, dir, label) => statTile({ label, value: fmt.money(t?.amount ?? 0, { unit: true }), sub: t ? `${fmt.num(t.n)} چک` : 'چکی نیست' });
    const soon = (t, label, tone) => statTile({ label, value: fmt.money(t?.soon ?? 0, { unit: true }), sub: t?.overdue_n ? `${fmt.num(t.overdue_n)} چک از سررسید گذشته` : `${fmt.num(t?.soon_n ?? 0)} چک`, tone: t?.overdue_n ? tone : '' });
    stats.replaceChildren(tile(by.in, 'in', 'چک‌های دریافتی باز'), soon(by.in, `دریافتی تا ${fmt.num(r.soon_days)} روز آینده`, 'warn'), tile(by.out, 'out', 'چک‌های پرداختی باز'), soon(by.out, `پرداختی تا ${fmt.num(r.soon_days)} روز آینده`, 'bad'));
  };
  await loadStats();
  const side = direction => box => {
    const read = ({ range, ...v }) => ({ ...v, ...range });
    let filter = {};
    const bar = filterBar([{ name: 'status', label: 'وضعیت', type: 'select', value: query.status ?? 'active', placeholder: 'همه به جز باطل', options: [{ value: 'active', label: 'باز (تسویه‌نشده)' }, ...Object.entries(CHECK_STATE[direction]).map(([value, [label]]) => ({ value, label }))] },
      { name: 'range', label: 'سررسید', type: 'daterange', value: 'all' }, { name: 'q', label: 'جستجو', placeholder: 'شماره، صیاد، نام، بانک' }, direction === 'out' && { name: 'bank_account_id', label: 'حساب', type: 'select', options: lookup('banks') }].filter(Boolean), v => { filter = read(v); table.reload(); });
    filter = read(bar.values());
    const table = checkTable(direction, () => ({ ...filter, party_type: query.party_type, party_id: query.party_id, supplier_id: query.supplier_id }), { title: direction === 'in' ? 'چک‌های دریافتی' : 'چک‌های پرداختی', empty: 'چکی با این مشخصات نیست.', changed: loadStats });
    box.append(bar, table);
  };
  el.append(pageHead('چک‌ها', { actions: can('treasury.create') && can('treasury.view') ? [{ label: 'چک پرداختی', icon: 'plus', run: () => go('#/payments/new?method=check') }, { label: 'چک دریافتی', icon: 'plus', primary: true, run: () => go('#/receipts/new?method=check') }] : [] }), stats,
    tabs([{ key: 'in', label: 'دریافتی', render: side('in') }, { key: 'out', label: 'پرداختی', render: side('out') }, { key: 'calendar', label: 'تقویم سررسید', render: box => calendar(box, loadStats) }], { value: query.tab ?? query.direction ?? 'in' }));
}

/** One Jalali month with the cheques due on each day, and the list of the chosen day (or the whole month) under it. */
function calendar(box, changed) {
  let cursor = jalali.today(), day = null, table;
  const grid = h('div', { style: { overflowX: 'auto' } }), listBox = h('div'), narrow = innerWidth < 700;
  const range = () => { const { jy, jm } = jalali.fromISO(cursor); return jalali.monthRange(jy, jm); };
  const showList = () => {
    const [from, to] = day ? [day, day] : range();
    table = checkTable(null, () => ({ from, to, status: 'active' }), { title: day ? `سررسید ${fmt.dateLong(day)}` : `سررسیدهای ${jalali.monthName(jalali.fromISO(cursor).jm)}`, empty: 'چک بازی با این سررسید نیست.', changed: () => { draw(); changed(); } });
    listBox.replaceChildren(table);
  };
  async function draw() {
    const [from, to] = range(), { jy, jm } = jalali.fromISO(from), r = await api.get('/api/checks/calendar', { from, to }), on = {};
    for (const x of r.days) (on[x.due_date] ??= {})[x.direction] = x;
    const move = n => { cursor = jalali.addMonths(from, n); day = null; draw(); showList(); };
    const cell = iso => {
      const x = on[iso] ?? {}, text = (d, sign) => x[d] && h('div', { style: { color: `var(--${d === 'in' ? 'ok' : 'bad'})`, fontSize: '12px', whiteSpace: 'nowrap' }, title: `${fmt.num(x[d].n)} چک ${d === 'in' ? 'دریافتی' : 'پرداختی'}: ${fmt.money(x[d].amount, { unit: true })}` }, narrow ? `${sign}${x[d].n}` : `${sign}${fmt.money(x[d].amount)}`);
      return h('button', { type: 'button', 'aria-pressed': iso === day ? 'true' : 'false', 'aria-label': fmt.dateLong(iso), onclick: () => { day = day === iso ? null : iso; draw(); showList(); }, style: { minHeight: narrow ? '58px' : '74px', padding: '4px 6px', textAlign: 'start', verticalAlign: 'top', display: 'flex', flexDirection: 'column', border: `1px solid var(--${iso === day ? 'primary' : 'line'})`, borderRadius: '6px', background: iso === jalali.today() ? 'var(--primary-soft)' : 'var(--paper)', overflow: 'hidden' } },
        h('span', { class: iso === jalali.today() ? 'strong' : 'muted' }, jalali.fromISO(iso).jd), text('in', '+ '), text('out', '− '));
    };
    grid.replaceChildren(h('div', { class: 'toolbar' }, button('', { icon: 'chevron-right', title: 'ماه قبل', onclick: () => move(-1) }), h('strong', `${jalali.monthName(jm)} ${jy}`), button('', { icon: 'chevron-left', title: 'ماه بعد', onclick: () => move(1) }), button('امروز', { ghost: true, onclick: () => { cursor = jalali.today(); day = null; draw(); showList(); } }), h('span', { class: 'hint' }, narrow ? 'سبز: تعداد دریافتی، قرمز: تعداد پرداختی' : 'سبز: دریافتی، قرمز: پرداختی')),
      h('div', { style: { display: 'grid', gridTemplateColumns: 'repeat(7, minmax(0, 1fr))', gap: '4px', marginBlock: '10px 16px' } }, ['شنبه', 'یکشنبه', 'دوشنبه', 'سه‌شنبه', 'چهارشنبه', 'پنجشنبه', 'جمعه'].map(d => h('div', { class: 'hint', style: { textAlign: 'center' } }, narrow ? d[0] : d)),
        Array.from({ length: jalali.weekday(from) }, () => h('span')), Array.from({ length: jalali.monthLength(jy, jm) }, (_, i) => cell(jalali.addDays(from, i)))));
  }
  draw(); showList();
  box.append(grid, listBox);
}

async function detail(el, id) {
  const c = await api.get(`/api/checks/${id}`), reload = () => go(location.hash), acts = actionsFor(c), docName = c.doc_type === 'receipt' ? 'دریافت' : 'پرداخت';
  const more = button('تغییر وضعیت', { icon: 'chevron-down', primary: true, 'aria-haspopup': 'menu', onclick: () => menu(more, acts.map(a => ({ label: a.label, icon: a.icon, danger: a.danger, run: () => runAction(c, a, reload) }))) });
  const mayUndo = c.can_undo && can('checks.manage');
  el.append(pageHead(`چک ${c.direction === 'in' ? 'دریافتی' : 'پرداختی'} ${c.number}`, { actions: [state(c), c.status !== 'void' && can('checks.manage') && { label: 'ویرایش', icon: 'edit', run: () => editCheck(c, reload) }, mayUndo && { label: 'برگرداندن آخرین تغییر', icon: 'undo', run: () => undoLast(c, reload) }, acts.length > 0 && more].filter(Boolean) }),
    h('div', { class: 'split' }, h('div', { class: 'stack' },
      card(null, kv([['مبلغ', h('strong', fmt.money(c.amount, { unit: true }))], ['سررسید', h('span', { class: dueTone(c) }, fmt.dateLong(c.due_date))], [c.direction === 'in' ? 'از' : 'در وجه', c.party_id && can(`${c.party_type}s.view`) ? link(`#/${c.party_type}s/${c.party_id}`, c.party_name) : c.party_name || 'مشتری متفرقه'], ['شناسه صیاد', c.sayad_id && h('span', { class: 'ltr' }, c.sayad_id)], ['بانک', [c.bank_name, c.bank_branch].filter(Boolean).join('، ')], ['صاحب چک', c.owner_name],
        [c.direction === 'in' ? 'حساب وصول' : 'از حساب', c.bank_account_name], ['واگذار شده به', c.endorsed_name], ['تاریخ صدور', fmt.date(c.issue_date)], ['توضیح', c.note], [`سند ${docName}`, c.doc_id && (can('treasury.view') ? link(`#/${c.doc_type}s/${c.doc_id}`, `${docName} شماره ${c.doc_number}`) : `شماره ${c.doc_number}`)],
        ['پرداخت با این چک', c.endorsements.length ? c.endorsements.map((p, i) => [i ? '، ' : '', link(`#/payments/${p.id}`, `شماره ${p.number}`), p.status === 'void' ? ' (باطل)' : ` به ${p.party_name}`]) : null]])),
      card('سابقهٔ چک', h('div', { class: 'table-wrap' }, h('table', { class: 'data' }, h('thead', h('tr', ['تاریخ', 'کار', 'صندوق یا بانک', 'توضیح', 'کاربر', 'سند'].map(x => h('th', x)))), h('tbody', c.events.map(e => h('tr', h('td', { class: 'n' }, fmt.date(e.doc_date)), h('td', e.event === 'clear' && c.direction === 'out' ? 'پاس شد' : EVENTS[e.event] ?? e.event), h('td', e.fund_name), h('td', e.note), h('td', e.user_name), h('td', e.journal_id && can('accounting.view') ? link(`#/journal/${e.journal_id}`, 'سند') : ''))))))) ),
    h('div', { class: 'stack' }, card('تصویر چک', attachmentsBox('check', id, { readonly: !can('checks.manage') })), card('تاریخچه', historyBox('check', id)))));
}

export default {
  title: 'چک‌ها',
  async render(el, { id, query }) { await (id ? detail(el, Number(id)) : overview(el, query)); },
};
