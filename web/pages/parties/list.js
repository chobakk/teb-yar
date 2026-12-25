// The list page: all parties, reports, customer club and groups as tabs.
import { h, api, can, fmt, state, jalali, pageHead, button, tabs, dataTable, filterBar, statTile, badge, card, form, modal, toast, confirmBox, go, lookup, clearLookups, numberInput, select, applySettings } from '../../ui.js';
import { link, posLink, showTab, sideBadge, abs, editParty, toggleActive, removeParty, shareMenu } from './common.js';

const NAME = { key: 'name', label: 'نام', sortable: true, exportValue: r => r.name, render: r => h('span', { class: 'strong', style: { display: 'inline-block', minWidth: '130px' } }, r.name, r.is_vip ? [' ', badge('ویژه', 'info')] : null, r.active === 0 ? [' ', badge('غیرفعال')] : null) };
const PHONE = { key: 'phone', label: 'تلفن', sortable: true, exportValue: r => r.phone, render: r => h('span', { class: 'ltr n' }, r.phone) };
const summed = { type: 'money', sum: true };
const blankZero = key => r => r[key] ? fmt.money(r[key]) : '';

export function renderList(el, k, query, openNew) {
  const isCustomer = k.key === 'customer', edit = can(k.edit);
  const create = () => editParty(k, null, () => all.refresh('all'));
  const report = (name, params) => api.get(`/api/party-reports/${k.key}/${name}`, params);
  const onrow = r => go(link(k, r.id));
  const reportTable = (title, name, columns) => dataTable({ title, columns: [NAME, PHONE, ...columns], load: () => report(name), onrow, pageSize: 100, empty: 'کسی در این گزارش نیست.' });

  const items = [
    { key: 'all', label: `همه ${k.many}`, render: allTab },
    { key: 'debtors', label: 'بدهکاران', render: () => balanceTab(true) },
    { key: 'creditors', label: 'بستانکاران', render: () => balanceTab(false) },
    { key: 'aging', label: isCustomer ? 'سن بدهی' : 'سن بدهی ما', render: agingTab },
    isCustomer && { key: 'payers', label: 'خوش‌حساب‌ها', render: payersTab },
    { key: 'inactive', label: 'بدون خرید', render: inactiveTab },
    isCustomer && { key: 'birthdays', label: 'تولدها', render: birthdaysTab },
    isCustomer && { key: 'club', label: 'باشگاه مشتریان', render: clubTab },
    isCustomer && { key: 'groups', label: 'گروه‌ها', render: groupsTab },
  ].filter(Boolean);
  const all = tabs(items, { value: items.some(t => t.key === query.tab) ? query.tab : 'all', onchange: tab => history.replaceState(null, '', `#/${k.page}${tab === 'all' ? '' : `?tab=${tab}`}`) });

  el.append(pageHead(k.many, { actions: edit ? [
    { label: 'ورود از اکسل', icon: 'upload', run: () => go(`#/${k.page}/import`) },
    { label: `${k.one} جدید`, icon: 'plus', primary: true, run: create },
  ] : [] }), all);
  showTab(all);
  if (openNew && edit) create();

  async function allTab(box) {
    const groups = isCustomer ? await lookup('customer_groups') : [];
    const stats = h('div', { class: 'stats', style: { marginBlockEnd: '12px' } });
    const filters = filterBar([
      { name: 'q', label: 'جستجو', placeholder: 'نام، کد، تلفن، کد ملی', value: query.q },
      { name: 'status', label: 'وضعیت حساب', type: 'select', options: [{ value: 'debtor', label: 'بدهکار' }, { value: 'creditor', label: 'بستانکار' }, { value: 'settled', label: 'تسویه' }], value: query.status ?? null },
      isCustomer && { name: 'group_id', label: 'گروه', type: 'select', options: groups, value: query.group_id ?? null },
      { name: 'active', label: 'نمایش', type: 'select', options: [{ value: '1', label: 'فعال' }, { value: '0', label: 'غیرفعال' }], value: '1' },
      isCustomer && { name: 'vip', label: 'فقط ویژه', type: 'checkbox' },
    ].filter(Boolean), () => table.reload());
    const again = () => table.reload({ keepPage: true });
    const table = dataTable({
      title: `فهرست ${k.many}`,
      columns: [
        { key: 'code', label: 'کد', sortable: true, width: 70 }, NAME, PHONE,
        isCustomer ? { key: 'group_name', label: 'گروه' } : { key: 'contact_name', label: 'رابط' },
        { key: 'debtor', label: 'بدهکار', ...summed, sortable: true, render: blankZero('debtor') },
        { key: 'creditor', label: 'بستانکار', ...summed, sortable: true, render: blankZero('creditor') },
        isCustomer ? state.settings.loyalty_enabled === '1' && { key: 'points', label: 'امتیاز', type: 'num', sortable: true } : { key: 'payment_days', label: 'مهلت (روز)', type: 'num', sortable: true, render: r => r.payment_days ? fmt.num(r.payment_days) : '' },
        { key: 'last_date', label: 'آخرین خرید', type: 'date', sortable: true },
      ],
      load: async p => {
        const v = filters.values(), r = await api.get(`/api/${k.page}`, { ...p, ...v, active: v.active ?? 'all', vip: v.vip ? 1 : null });
        const { debtor, creditor, balance } = r.sums;
        stats.replaceChildren(statTile({ label: 'تعداد', value: fmt.num(r.total) }), statTile({ label: 'جمع بدهکاران', value: fmt.money(debtor), sub: 'باید به فروشگاه بدهند' }),
          statTile({ label: 'جمع بستانکاران', value: fmt.money(creditor), sub: 'از فروشگاه طلب دارند' }), statTile({ label: 'خالص', value: [abs(balance), ' ', sideBadge(balance)] }));
        return r;
      },
      onrow, empty: `${k.one}ی با این مشخصات نیست.`,
      actions: [
        isCustomer ? can('sales.create') && { label: 'فروش جدید', icon: 'cart', show: r => r.active, run: r => go(posLink(r.id)) } : can('treasury.create') && { label: 'پرداخت پول', icon: 'money', run: r => go(`#/payments/new?party_type=supplier&party_id=${r.id}`) },
        isCustomer && can('treasury.create') && { label: 'دریافت پول', icon: 'money', run: r => go(`#/receipts/new?party_type=customer&party_id=${r.id}`) },
        { label: 'صورت‌حساب', icon: 'file', run: r => go(`${link(k, r.id)}?tab=statement`) },
        edit && { label: 'ویرایش', icon: 'edit', run: async r => editParty(k, await api.get(`/api/${k.page}/${r.id}`), again) },
        edit && { label: 'غیرفعال کردن', icon: 'ban', show: r => r.active, run: r => toggleActive(k, r, again) },
        edit && { label: 'فعال کردن', icon: 'check', show: r => !r.active, run: r => toggleActive(k, r, again) },
        edit && { label: 'حذف', icon: 'trash', danger: true, run: r => removeParty(k, r, again) },
      ].filter(Boolean),
    });
    box.append(stats, filters, table);
  }

  function balanceTab(owesUs) {
    return reportTable(`${k.many} ${owesUs ? 'بدهکار' : 'بستانکار'}`, owesUs ? 'debtors' : 'creditors', [
      { key: 'amount', label: owesUs ? 'بدهی' : 'طلب', ...summed },
      owesUs === isCustomer && { key: 'overdue', label: 'سررسید گذشته', ...summed, render: r => r.overdue ? h('span', { class: 'neg' }, fmt.money(r.overdue)) : '' },
      owesUs === isCustomer && { key: 'oldest_due', label: 'قدیمی‌ترین سررسید', type: 'date' },
      { key: 'last_date', label: 'آخرین خرید', type: 'date' }, { key: 'last_paid', label: isCustomer ? 'آخرین دریافت' : 'آخرین پرداخت', type: 'date' },
      { label: '', type: 'node', sortable: false, render: r => { const b = button('', { icon: 'phone', ghost: true, title: `فرستادن مانده حساب ${r.name}`, onclick: () => shareMenu(b, { ...r, balance: owesUs ? r.amount : -r.amount }) }); return b; } },
    ].filter(Boolean));
  }

  function agingTab() {
    return h('div', { class: 'stack' }, h('p', { class: 'hint' }, `فاکتورهای پرداخت‌نشده، بر پایه روزهایی که از سررسید گذشته است. ستون «بدون فاکتور» مانده اول، سندهای دستی و پول‌هایی است که به فاکتوری وصل نشده‌اند؛ عدد منفی یعنی ${isCustomer ? 'مشتری پیشاپیش پول داده' : 'پیشاپیش پول داده‌ایم'}.`),
      reportTable(isCustomer ? 'سن بدهی مشتریان' : 'سن بدهی به تأمین‌کنندگان', 'aging', [
        ['current', 'سررسید نشده'], ['d30', '1 تا 30 روز'], ['d60', '31 تا 60 روز'], ['d90', '61 تا 90 روز'], ['d90p', 'بیش از 90 روز'], ['other', 'بدون فاکتور'], ['balance', isCustomer ? 'مانده بدهی' : 'مانده بدهی ما'],
      ].map(([key, label]) => ({ key, label, ...summed, render: r => r[key] ? h('span', { class: key === 'balance' ? 'strong' : key === 'd90p' ? 'neg' : null }, fmt.money(r[key])) : '' }))));
  }

  function payersTab() {
    return h('div', { class: 'stack' }, h('p', { class: 'hint' }, 'سهم فاکتورها و قسط‌هایی که تا روز سررسید تسویه شده‌اند. بدهی‌ای که هنوز سررسید نشده به حساب نمی‌آید.'), reportTable('مشتریان خوش‌حساب', 'payers', [
      { key: 'rate', label: 'پرداخت به‌موقع', type: 'percent', render: r => badge(fmt.percent(r.rate), r.rate >= 9000 ? 'ok' : r.rate >= 6000 ? 'warn' : 'bad') },
      { key: 'on_time', label: 'به‌موقع', type: 'num' }, { key: 'late', label: 'دیرکرد', type: 'num' }, { key: 'bounced', label: 'چک برگشتی', type: 'num', render: r => r.bounced ? h('span', { class: 'neg' }, fmt.num(r.bounced)) : '' }, { key: 'total', label: 'جمع خرید', type: 'money' },
    ]));
  }

  function inactiveTab() {
    const days = numberInput({ value: Number(state.settings.stagnant_days) || 90, 'aria-label': 'تعداد روز', style: { width: '84px' }, onchange: () => table.reload() });
    const table = dataTable({ title: `${k.many} بدون خرید اخیر`, toolbar: [h('span', 'بیش از'), days, h('span', 'روز')], load: () => report('inactive', { days: days.value }), onrow, pageSize: 100, empty: 'همه در این مدت خرید داشته‌اند.',
      columns: [NAME, PHONE, { key: 'last_date', label: 'آخرین خرید', type: 'date', render: r => fmt.date(r.last_date) || 'هنوز خریدی نداشته' }, { key: 'days', label: 'روز گذشته', type: 'num' }, { key: 'total', label: 'جمع خرید تا امروز', type: 'money' },
        { key: 'balance', label: 'مانده', type: 'money', render: r => r.balance ? h('span', abs(r.balance), ' ', sideBadge(r.balance)) : '' }] });
    return table;
  }

  function birthdaysTab() {
    const month = select(Array.from({ length: 12 }, (_, i) => ({ value: i + 1, label: jalali.monthName(i + 1) })), { value: jalali.fromISO(jalali.today()).jm, 'aria-label': 'ماه', style: { width: '130px' }, onchange: () => table.reload() });
    const table = dataTable({ title: 'تولد مشتریان', toolbar: [month], load: () => report('birthdays', { month: month.value }), onrow, pageSize: 100, empty: 'در این ماه تولدی ثبت نشده است.',
      columns: [{ key: 'day', label: 'روز', type: 'num', render: r => h('span', fmt.num(r.day), r.is_today ? [' ', badge('امروز', 'ok')] : null) }, NAME, PHONE, { key: 'age', label: 'سن', type: 'num' }, { key: 'last_date', label: 'آخرین خرید', type: 'date' }] });
    return table;
  }

  function clubTab(box) {
    const settings = h('div');
    const table = dataTable({ title: 'رتبه‌بندی اعضا', load: async p => { const r = await api.get('/api/loyalty', p); if (!settings.firstChild) settings.append(clubSettings(r.settings)); return r; }, onrow, pageSize: 100, empty: 'هنوز کسی امتیازی نگرفته است.',
      columns: [NAME, PHONE, { key: 'points', label: 'امتیاز', type: 'num', sum: true }, { key: 'value', label: 'ارزش امتیاز', ...summed }, { key: 'earned', label: 'کل امتیاز گرفته‌شده', type: 'num' }, { key: 'total', label: 'جمع خرید', type: 'money' }, { key: 'last_at', label: 'آخرین تغییر', type: 'datetime' }],
      actions: edit ? [{ label: 'تغییر امتیاز', icon: 'star', run: r => correctPoints(r, () => table.reload({ keepPage: true })) }] : [] });
    function clubSettings(s) {
      if (!can('settings.manage')) return h('p', { class: 'hint' }, s.loyalty_enabled ? `هر ${fmt.money(s.loyalty_rial_per_point, { unit: true })} خرید یک امتیاز دارد و هر امتیاز ${fmt.money(s.loyalty_point_value, { unit: true })} می‌ارزد.` : 'باشگاه مشتریان خاموش است.');
      const f = form([
        { name: 'loyalty_rial_per_point', label: 'مبلغ خرید برای هر امتیاز', type: 'money', required: true, value: s.loyalty_rial_per_point },
        { name: 'loyalty_point_value', label: 'ارزش هر امتیاز', type: 'money', required: true, value: s.loyalty_point_value },
        { name: 'loyalty_enabled', label: 'باشگاه روشن باشد', type: 'checkbox', value: !!s.loyalty_enabled },
      ], { columns: 3 });
      return card('تنظیم باشگاه', f, h('div', { class: 'toolbar', style: { marginBlockStart: '12px' } }, button('ذخیره تنظیم', { run: async () => {
        if (!f.validate()) return;
        applySettings(await api.put('/api/loyalty/settings', f.values()));
        toast('تنظیم باشگاه ذخیره شد.'); table.reload({ keepPage: true });
      } })));
    }
    box.append(h('div', { class: 'stack' }, settings, table));
  }

  function groupsTab() {
    const done = text => { clearLookups('customer_groups'); toast(text); table.reload(); };
    const table = dataTable({ title: 'گروه‌های مشتریان', load: () => api.get('/api/customer-groups'), toolbar: edit ? [button('گروه جدید', { icon: 'plus', run: () => editGroup(null) })] : [], empty: 'هنوز گروهی ثبت نشده است.',
      columns: [{ key: 'name', label: 'نام گروه' }, { key: 'discount_rate', label: 'تخفیف گروه', type: 'percent' }, { key: 'price_level_name', label: 'سطح قیمت', render: r => r.price_level_name ?? 'خرده (معمول)' }, { key: 'members', label: 'تعداد مشتری', type: 'num' }],
      actions: edit ? [{ label: 'ویرایش', icon: 'edit', run: editGroup }, { label: 'حذف', icon: 'trash', danger: true, run: async r => {
        if (!await confirmBox(`گروه «${r.name}» حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
        await api.del(`/api/customer-groups/${r.id}`); done('گروه حذف شد.');
      } }] : [] });
    async function editGroup(r) {
      const f = form([
        { name: 'name', label: 'نام گروه', required: true, value: r?.name },
        { name: 'discount_rate', label: 'تخفیف گروه', type: 'percent', value: r?.discount_rate || null },
        { name: 'price_level_id', label: 'سطح قیمت', type: 'select', options: await lookup('price_levels'), value: r?.price_level_id ?? null, placeholder: 'خرده (معمول)' },
      ], { columns: 1 });
      modal({ title: r ? `ویرایش گروه ${r.name}` : 'گروه جدید', width: 400, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
        if (!f.validate()) return;
        await (r ? api.put(`/api/customer-groups/${r.id}`, f.values()) : api.post('/api/customer-groups', f.values()));
        close(); done('گروه ذخیره شد.');
      } }, { label: 'انصراف' }] });
    }
    return table;
  }
}

/** Adds or takes away club points by hand. */
export function correctPoints(party, onsaved) {
  const f = form([
    { name: 'way', label: 'کار', type: 'select', required: true, options: [{ value: 1, label: 'افزودن امتیاز' }, { value: -1, label: 'کم کردن امتیاز' }] },
    { name: 'points', label: 'تعداد امتیاز', type: 'number', required: true, validate: v => v > 0 ? null : 'عدد باید بیشتر از صفر باشد.' },
    { name: 'reason', label: 'دلیل', required: true, span: 'full' },
  ]);
  modal({ title: `امتیاز ${party.name} (اکنون ${fmt.num(party.points)})`, width: 440, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
    if (!f.validate()) return;
    const v = f.values();
    await api.post(`/api/customers/${party.id}/points`, { points: v.way * v.points, reason: v.reason });
    close(); toast('امتیاز تغییر کرد.'); onsaved();
  } }, { label: 'انصراف' }] });
}
