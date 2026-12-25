// One customer or supplier: balance on top, everything about them in tabs.
import { h, api, can, fmt, state, jalali, pageHead, button, tabs, dataTable, statTile, badge, card, toast, confirmBox, menu, go, checkbox, dateRange, textArea, field, attachmentsBox, historyBox, emptyState, busy, modal } from '../../ui.js';
import { link, posLink, showTab, side, sideBadge, abs, editParty, editAdjustment, voidAdjustment, adjustmentTitle, toggleActive, removeParty, shareMenu } from './common.js';
import { correctPoints } from './list.js';
import { printStatement } from '../../print/parties.js';

const DOC_STATUS = { posted: ['ثبت‌شده', 'ok'], void: ['باطل', 'bad'], draft: ['پیش‌نویس', 'muted'] };
const CHECK_STATUS = { open: ['نزد ما', 'info'], deposited: ['در جریان وصول', 'warn'], endorsed: ['خرج‌شده', 'info'], cleared: ['وصول شد', 'ok'], bounced: ['برگشتی', 'bad'], void: ['باطل', 'muted'] };
const PURPOSE = { deposit: 'بیعانه / پیش‌پرداخت', other: 'متفرقه' };

export async function renderDetail(el, k, id, query) {
  const isCustomer = k.key === 'customer', edit = can(k.edit), adjust = can('parties.adjust');
  let d = await api.get(`/api/${k.page}/${id}`), view;
  const top = h('div'), body = h('div');
  el.append(top, body);

  async function reload() {
    d = await api.get(`/api/${k.page}/${id}`);
    draw(view.value);
  }
  function draw(tab) {
    const p = d;
    document.title = `${p.name} | ${state.settings.shop_name || 'طب یار'}`;
    drawTop(p);
    const items = [
      { key: 'summary', label: 'خلاصه', render: summaryTab },
      { key: 'statement', label: 'صورت‌حساب', render: statementTab },
      d.invoices && { key: 'invoices', label: isCustomer ? 'فاکتورها' : 'خریدها', render: invoicesTab },
      { key: 'money', label: 'دریافت و پرداخت', render: moneyTab },
      d.checks && { key: 'checks', label: 'چک‌ها', render: checksTab },
      d.installments && { key: 'installments', label: 'اقساط', render: installmentsTab },
      { key: 'notes', label: `یادداشت‌ها${d.notes.length ? ` (${fmt.num(d.notes.length)})` : ''}`, render: notesTab },
      d.points_history && { key: 'points', label: 'امتیاز', render: pointsTab },
      { key: 'history', label: 'تاریخچه', render: () => historyBox(k.key, p.id) },
    ].filter(Boolean);
    view = tabs(items, { value: items.some(t => t.key === tab) ? tab : 'summary', onchange: t => history.replaceState(null, '', `${link(k, id)}${t === 'summary' ? '' : `?tab=${t}`}`) });
    body.replaceChildren(view);
    showTab(view);
  }

  function drawTop(p) {
    const hasOpening = d.adjustments.some(a => a.kind === 'opening' && a.status === 'posted');
    const receive = can('treasury.create') && button('دریافت پول', { icon: 'money', onclick: () => go(`#/receipts/new?party_type=${k.key}&party_id=${p.id}`) });
    const pay = can('treasury.create') && button('پرداخت پول', { icon: 'money', primary: !isCustomer, onclick: () => go(`#/payments/new?party_type=${k.key}&party_id=${p.id}`) });
    const share = button('فرستادن مانده', { icon: 'phone', 'aria-haspopup': 'menu', onclick: () => shareMenu(share, p) });
    const more = button('', { icon: 'more', title: 'کارهای بیشتر', 'aria-haspopup': 'menu', onclick: () => menu(more, [
      isCustomer ? can('treasury.create') && { label: 'پرداخت پول به مشتری', icon: 'money', run: () => go(`#/payments/new?party_type=customer&party_id=${p.id}`) } : can('treasury.create') && { label: 'دریافت پول از او', icon: 'money', run: () => go(`#/receipts/new?party_type=supplier&party_id=${p.id}`) },
      adjust && { label: 'سند بدهکار/بستانکار', icon: 'receipt', run: () => editAdjustment(k, p, {}, reload) },
      adjust && !hasOpening && { label: 'ثبت مانده اول', icon: 'plus', run: () => editAdjustment(k, p, { kind: 'opening' }, reload) },
      edit && isCustomer && { label: 'تغییر امتیاز', icon: 'star', run: () => correctPoints(p, reload) },
      edit && { label: p.active ? 'غیرفعال کردن' : 'فعال کردن', icon: p.active ? 'ban' : 'check', run: () => toggleActive(k, p, reload) },
      edit && { label: 'حذف', icon: 'trash', danger: true, run: () => removeParty(k, p, () => go(`#/${k.page}`)) },
    ]) });
    const t = d.totals, room = p.credit_limit ? p.credit_limit - p.balance : null;
    top.replaceChildren(
      pageHead([p.name, p.is_vip ? [' ', badge('ویژه', 'info')] : null, p.active ? null : [' ', badge('غیرفعال', 'bad')]], {
        sub: [`کد ${p.code}`, p.phone && h('span', { class: 'ltr' }, p.phone), p.group_name ?? p.contact_name].filter(Boolean).flatMap((x, i) => i ? ['، ', x] : [x]),
        actions: [
          isCustomer && can('sales.create') && p.active && button('فروش جدید', { icon: 'cart', primary: true, onclick: () => go(posLink(p.id)) }),
          !isCustomer && can('purchases.create') && p.active && button('خرید جدید', { icon: 'truck', onclick: () => go(`#/purchases/new?supplier_id=${p.id}`) }),
          isCustomer ? receive : pay,
          button('چاپ صورت‌حساب', { icon: 'print', run: async () => { const s = await api.get(`/api/${k.page}/${p.id}/statement`); await printStatement(k, s, s.rows.filter(r => !r.reversed), 'balance'); } }),
          share, edit && button('ویرایش', { icon: 'edit', run: () => editParty(k, p, reload) }), more,
        ].filter(Boolean),
      }),
      h('div', { class: 'stats', style: { marginBlockEnd: '16px' } },
        statTile({ label: 'مانده حساب', value: [abs(p.balance), ' ', sideBadge(p.balance)], sub: p.balance > 0 ? 'باید به فروشگاه بدهد' : p.balance < 0 ? 'از فروشگاه طلب دارد' : 'حسابی باز نیست' }),
        t && statTile({ label: isCustomer ? 'جمع خرید از ما' : 'جمع خرید از او', value: fmt.money(t.net), sub: `${fmt.num(t.count)} فاکتور${t.returned ? `، برگشتی ${fmt.money(t.returned)}` : ''}` }),
        t && statTile({ label: isCustomer ? 'پول دریافت‌شده' : 'پول پرداخت‌شده', value: fmt.money(t.paid) }),
        t && statTile({ label: 'فاکتور تسویه‌نشده', value: fmt.money(t.open), sub: t.overdue ? `سررسید گذشته: ${fmt.money(t.overdue)}` : 'سررسید گذشته ندارد', tone: t.overdue ? 'bad' : null }),
        room !== null && statTile({ label: 'اعتبار باقی‌مانده', value: fmt.money(Math.max(room, 0)), sub: `سقف ${fmt.money(p.credit_limit)}`, tone: room <= 0 ? 'bad' : null }),
        isCustomer && state.settings.loyalty_enabled === '1' && statTile({ label: 'امتیاز', value: fmt.num(p.points), sub: `ارزش ${fmt.money(p.points * Number(state.settings.loyalty_point_value || 0), { unit: true })}` })));
  }

  const docLink = (href, text, allowed = true) => allowed ? h('a', { href }, text) : text;
  const invoiceColumns = [
    { key: 'number', label: 'شماره', render: r => docLink(k.docs + r.id, r.number) }, { key: 'doc_date', label: 'تاریخ', type: 'date' },
    { key: 'next_due', label: 'سررسید', type: 'date', render: r => h('span', { class: r.overdue ? 'neg' : null }, fmt.date(r.next_due)) },
    { key: 'total', label: 'مبلغ', type: 'money', sum: true }, { key: 'remaining', label: 'مانده', type: 'money', sum: true, render: r => r.remaining ? fmt.money(r.remaining) : '' },
  ];

  function summaryTab() {
    const p = d, last = d.last_invoice;
    const facts = [['تلفن', p.phone && h('a', { class: 'ltr', href: `tel:${p.phone}` }, p.phone)], ['تلفن دوم', p.phone2 && h('a', { class: 'ltr', href: `tel:${p.phone2}` }, p.phone2)], ['رابط', p.contact_name], ['نشانی', p.address],
      ['کد/شناسه ملی', p.national_id && h('span', p.national_id, p.national_id_problem && [' ', badge('نادرست به نظر می‌رسد', 'warn')])], ['کد اقتصادی', p.economic_code], ['تاریخ تولد', fmt.date(p.birth_date)], ['گروه', p.group_name],
      ['سطح قیمت', p.price_level_name], ['تخفیف', p.discount_rate ? fmt.percent(p.discount_rate) : p.group_discount_rate ? `${fmt.percent(p.group_discount_rate)} (از گروه)` : ''], ['سقف اعتبار', isCustomer && (p.credit_limit ? fmt.money(p.credit_limit, { unit: true }) : 'بدون سقف')],
      ['مهلت پرداخت', p.payment_days ? `${fmt.num(p.payment_days)} روز` : ''], ['کارت/شبا', p.bank_info && h('span', { class: 'ltr' }, p.bank_info)], ['آخرین خرید', last && h('span', docLink(k.docs + last.id, `فاکتور ${last.number}`), ` در ${fmt.date(last.doc_date)}، ${fmt.money(last.total, { unit: true })}`)],
      ['توضیحات', p.info], ['ثبت در', fmt.date(p.created_at.slice(0, 10))]].filter(x => x[1]);
    return h('div', { class: 'split' },
      h('div', { class: 'stack' },
        d.open_invoices && dataTable({ title: 'فاکتورهای تسویه‌نشده', columns: invoiceColumns, rows: d.open_invoices, pageSize: 10, onrow: r => go(k.docs + r.id), empty: 'فاکتور تسویه‌نشده‌ای نیست.' }),
        d.top_products && dataTable({ title: isCustomer ? 'بیشترین خریدها' : 'کالاهایی که از او خریده‌ایم', rows: d.top_products, pageSize: 10, onrow: can('products.view') ? r => go(`#/products/${r.id}`) : null, empty: 'هنوز خریدی ثبت نشده است.',
          columns: [{ key: 'name', label: 'کالا' }, { key: 'qty', label: 'تعداد', type: 'qty', render: r => `${fmt.qty(r.qty)} ${r.unit_name}` }, { key: 'amount', label: 'مبلغ', type: 'money' }, { key: 'last_date', label: 'آخرین بار', type: 'date' }] })),
      h('div', { class: 'stack' }, card('مشخصات', h('dl', { class: 'kv' }, facts.map(([label, value]) => [h('dt', label), h('dd', value)]))), card('پیوست‌ها', attachmentsBox(k.key, p.id, { readonly: !edit }))));
  }

  function statementTab(box) {
    const range = dateRange({ value: 'all', onchange: () => load() }), all = checkbox('نمایش سندهای برگشت‌خورده', { onchange: () => show() });
    const area = h('div');
    let s;
    const visible = () => all.value ? s.rows : s.rows.filter(r => !r.reversed);
    const balanceKey = () => all.value ? 'balance_all' : 'balance';
    async function load() { s = await api.get(`/api/${k.page}/${id}/statement`, range.value); show(); }
    function show() {
      const key = balanceKey(), rows = [{ first: true, doc_title: 'مانده قبل', doc_date: s.from, [key]: s.opening }, ...visible()];
      const table = dataTable({
        title: 'صورت‌حساب', exportName: `صورت‌حساب ${d.name}`, rows, pageSize: 200, rowClass: r => r.reversed ? 'muted' : null, empty: 'سندی در این بازه نیست.',
        onrow: r => r.link ? go(r.link) : r.source_type === 'party_adjustment' && openAdjustment(r.source_id),
        columns: [
          { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'doc_title', label: 'سند', render: r => { const t = r.first ? r.doc_title : `${r.doc_title} ${r.doc_number}`; return h('span', r.link ? h('a', { href: r.link }, t) : t, r.reversed ? [' ', badge('برگشت‌خورده')] : null); }, exportValue: r => r.first ? r.doc_title : `${r.doc_title} ${r.doc_number}` },
          { key: 'description', label: 'شرح' }, { key: 'debit', label: 'بدهکار', type: 'money', sum: true, render: r => r.debit ? fmt.money(r.debit) : '' }, { key: 'credit', label: 'بستانکار', type: 'money', sum: true, render: r => r.credit ? fmt.money(r.credit) : '' },
          { key, label: 'مانده', type: 'money', render: r => abs(r[key]), exportValue: r => Math.abs(r[key]) }, { key: 'side', label: 'تشخیص', render: r => side(r[key]) },
        ].map(c => ({ ...c, sortable: false })),
      });
      const checks = s.checks?.length > 0 && card('چک‌های وصول‌نشده', h('ul', { class: 'stack', style: { gap: '6px' } }, s.checks.map(c => h('li', h('a', { href: `#/checks/${c.id}` }, `چک ${c.number}`), `، سررسید ${fmt.date(c.due_date)}، `, h('strong', fmt.money(c.amount))))), h('p', { class: 'hint' }, 'اگر چکی برگشت بخورد، مبلغش به حساب برمی‌گردد.'));
      const installments = s.installments?.length > 0 && card('قسط‌های پرداخت‌نشده', h('ul', { class: 'stack', style: { gap: '6px' } }, s.installments.map(i => h('li', { class: i.due_date < jalali.today() ? 'neg' : null }, `قسط ${fmt.num(i.seq)} فاکتور ${i.sale_number}، ${fmt.date(i.due_date)}، `, h('strong', fmt.money(i.remaining))))));
      const closing = card('مانده پایان دوره', h('p', { class: 'stat-value' }, abs(s.closing), ' ', sideBadge(s.closing)));
      area.replaceChildren(h('div', { class: 'split' }, table, h('div', { class: 'stack' }, closing, checks || '', installments || '')));
    }
    const print = button('چاپ همین بازه', { icon: 'print', run: () => printStatement(k, s, visible(), balanceKey()) });
    box.append(h('div', { class: 'toolbar', style: { marginBlockEnd: '12px' } }, range, all, print), area);
    return load();
  }

  async function openAdjustment(docId) {
    if (!adjust) return;
    const doc = await api.get(`/api/party-adjustments/${docId}`);
    if (doc.status === 'posted') editAdjustment(k, d, { doc }, reload); else toast('این سند باطل شده است.', 'info');
  }

  function invoicesTab() {
    const status = { key: 'status', label: 'وضعیت', type: 'badge', tones: DOC_STATUS };
    return h('div', { class: 'stack' },
      dataTable({ title: isCustomer ? 'فاکتورهای فروش' : 'فاکتورهای خرید', rows: d.invoices, onrow: r => go(k.docs + r.id), rowClass: r => r.status === 'void' ? 'muted' : null, empty: 'فاکتوری ثبت نشده است.',
        columns: [...invoiceColumns.map(c => ({ ...c, sum: false })), !isCustomer && { key: 'supplier_invoice_no', label: 'شماره فاکتور او' }, status, { key: 'note', label: 'توضیح' }] }),
      d.returns.length > 0 && dataTable({ title: 'برگشتی‌ها', rows: d.returns, onrow: can(isCustomer ? 'sales.return' : 'purchases.return') ? r => go(k.returns + r.id) : null,
        columns: [{ key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'total', label: 'مبلغ', type: 'money' }, { key: 'reason', label: 'دلیل' }, status] }));
  }

  function moneyTab() {
    return h('div', { class: 'stack' },
      d.money && dataTable({ title: 'دریافت‌ها و پرداخت‌ها', rows: d.money, onrow: r => go(`#/${r.direction}s/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : null, empty: 'دریافت یا پرداختی ثبت نشده است.',
        columns: [{ key: 'direction', label: 'نوع', type: 'badge', tones: { receipt: ['دریافت', 'ok'], payment: ['پرداخت', 'warn'] } }, { key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'amount', label: 'مبلغ', type: 'money' }, { key: 'method_name', label: 'روش' }, { key: 'tracking_no', label: 'پیگیری' }, { key: 'description', label: 'شرح', render: r => [PURPOSE[r.purpose], r.description].filter(Boolean).join('، ') }, { key: 'status', label: 'وضعیت', type: 'badge', tones: DOC_STATUS }] }),
      dataTable({ title: 'مانده اول و سندهای بدهکار/بستانکار', rows: d.adjustments, rowClass: r => r.status === 'void' ? 'muted' : null, empty: 'سندی ثبت نشده است.',
        toolbar: adjust ? [button('سند جدید', { icon: 'plus', run: () => editAdjustment(k, d, {}, reload) })] : [],
        columns: [{ key: 'kind', label: 'نوع', render: r => adjustmentTitle(r.kind) }, { key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'amount', label: 'مبلغ', type: 'money', render: r => r.kind === 'opening' ? `${abs(r.amount)} ${side(r.amount)}` : fmt.money(r.amount) }, { key: 'account_name', label: 'حساب مقابل' }, { key: 'note', label: 'شرح' }, { key: 'status', label: 'وضعیت', type: 'badge', tones: DOC_STATUS }],
        actions: adjust ? [{ label: 'ویرایش', icon: 'edit', show: r => r.status === 'posted', run: r => openAdjustment(r.id) }, { label: 'ابطال', icon: 'ban', danger: true, show: r => r.status === 'posted', run: r => voidAdjustment(r, reload) }, can('audit.view') && { label: 'نسخه‌های قبلی', icon: 'history', show: r => r.version > 1, run: r => { modal({ title: `${adjustmentTitle(r.kind)} شماره ${r.number}`, body: historyBox('party_adjustment', r.id) }); } }] : [] }));
  }

  const checksTab = () => dataTable({ title: 'چک‌ها', rows: d.checks, onrow: r => go(`#/checks/${r.id}`), empty: 'چکی ثبت نشده است.',
    columns: [{ key: 'direction', label: 'نوع', type: 'badge', tones: { in: ['دریافتی', 'ok'], out: ['پرداختی', 'warn'] } }, { key: 'number', label: 'شماره' }, { key: 'due_date', label: 'سررسید', type: 'date' }, { key: 'amount', label: 'مبلغ', type: 'money' }, { key: 'bank_name', label: 'بانک' }, { key: 'owner_name', label: 'صاحب چک' },
      { key: 'status', label: 'وضعیت', type: 'badge', render: r => badge(...(r.direction === 'out' && r.status === 'open' ? ['پاس‌نشده', 'info'] : r.direction === 'out' && r.status === 'cleared' ? ['پاس‌شده', 'ok'] : CHECK_STATUS[r.status])) }] });

  const installmentsTab = () => dataTable({ title: 'اقساط', rows: d.installments, onrow: () => go(`#/installments?q=${encodeURIComponent(d.name)}`), empty: 'فروش قسطی ندارد.',
    columns: [{ key: 'sale_number', label: 'فاکتور', render: r => docLink(k.docs + r.sale_id, r.sale_number, can('sales.view')) }, { key: 'seq', label: 'قسط', type: 'num' }, { key: 'due_date', label: 'سررسید', type: 'date' }, { key: 'amount', label: 'مبلغ', type: 'money', sum: true }, { key: 'paid', label: 'پرداخت‌شده', type: 'money', sum: true }, { key: 'late_fee', label: 'جریمه', type: 'money', render: r => r.late_fee ? fmt.money(r.late_fee) : '' }, { key: 'remaining', label: 'مانده', type: 'money', sum: true },
      { key: 'status', label: 'وضعیت', type: 'badge', render: r => r.status === 'paid' ? badge('پرداخت‌شده', 'ok') : r.due_date < jalali.today() ? badge('سررسید گذشته', 'bad') : badge('در انتظار', 'info') }] });

  function notesTab() {
    const text = textArea({ rows: 2, placeholder: 'مثلاً: قرار شد هفته بعد تسویه کند.' });
    const add = button('افزودن یادداشت', { icon: 'plus', run: async () => { await api.post(`/api/${k.page}/${id}/notes`, { note: text.value }); await reload(); } });
    return h('div', { class: 'stack' }, edit && h('div', { class: 'stack', style: { gap: '8px' } }, field('یادداشت جدید', text), h('div', add)),
      d.notes.length ? h('ul', { class: 'stack', style: { gap: '10px' } }, d.notes.map(n => {
        const del = edit && button('', { icon: 'trash', ghost: true, danger: true, title: 'حذف یادداشت', onclick: () => busy(del, async () => {
          if (!await confirmBox('این یادداشت حذف شود؟', { danger: true, okLabel: 'حذف' })) return;
          await api.del(`/api/party-notes/${n.id}`); await reload();
        }) });
        return h('li', { class: 'card', style: { display: 'flex', gap: '12px', justifyContent: 'space-between', alignItems: 'start' } }, h('div', h('p', { style: { whiteSpace: 'pre-line' } }, n.note), h('p', { class: 'hint' }, `${n.username}، ${fmt.dateTime(n.created_at)}`)), del);
      })) : emptyState('یادداشتی ثبت نشده است.'));
  }

  const pointsTab = () => dataTable({ title: `تاریخچه امتیاز (اکنون ${fmt.num(d.points)})`, rows: d.points_history, empty: 'هنوز امتیازی ثبت نشده است.', toolbar: edit ? [button('تغییر امتیاز', { icon: 'star', run: () => correctPoints(d, reload) })] : [],
    columns: [{ key: 'at', label: 'زمان', type: 'datetime' }, { key: 'points', label: 'امتیاز', type: 'num' }, { key: 'reason', label: 'دلیل' }] });

  draw(query.tab);
}
