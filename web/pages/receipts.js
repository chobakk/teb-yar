// Receipts. payments.js is the same page with the other direction.
import { h, api, can, fmt, jalali, go, button, badge, card, field, menu, modal, toast, lookup, newRequestId, select, picker, moneyInput, dateInput, textInput, textArea, filterBar, dataTable, pageHead, emptyState, errorPanel, enterNext, paymentEditor, attachmentsBox, historyBox, searchCustomers, searchSuppliers } from '../ui.js';
import { METHOD, PURPOSE, CHECK_STATE, kv, link, fundOptions, splitFund, voidDoc, printMoney } from '../print/treasury.js';

const WORDS = {
  receipt: { name: 'دریافت', list: 'دریافت‌ها', add: 'ثبت دریافت', from: 'دریافت از', dir: 'in', settles: 'sale', party: 'customer' },
  payment: { name: 'پرداخت', list: 'پرداخت‌ها', add: 'ثبت پرداخت', from: 'پرداخت به', dir: 'out', settles: 'purchase', party: 'supplier' },
};
// What the money is for: party type and purpose of the document.
const KINDS = {
  receipt: [
    { value: 'customer', label: 'از مشتری، بابت حساب یا فاکتور', party: 'customer', purpose: 'party' },
    { value: 'deposit', label: 'بیعانه / پیش‌دریافت از مشتری', party: 'customer', purpose: 'deposit' },
    { value: 'refund', label: 'برگشت پول از تأمین‌کننده', party: 'supplier', purpose: 'party' },
    { value: 'refund_deposit', label: 'برگشت پیش‌پرداخت از تأمین‌کننده', party: 'supplier', purpose: 'deposit' },
    { value: 'other', label: 'سایر (سرمایه، وام و …)', party: '', purpose: 'other' },
  ],
  payment: [
    { value: 'supplier', label: 'به تأمین‌کننده، بابت حساب یا فاکتور', party: 'supplier', purpose: 'party' },
    { value: 'deposit', label: 'پیش‌پرداخت به تأمین‌کننده', party: 'supplier', purpose: 'deposit' },
    { value: 'refund', label: 'برگشت پول به مشتری', party: 'customer', purpose: 'party' },
    { value: 'refund_deposit', label: 'برگشت بیعانه به مشتری', party: 'customer', purpose: 'deposit' },
    { value: 'other', label: 'سایر (برداشت مالک، حقوق و …)', party: '', purpose: 'other' },
  ],
};
const LOCKED = ['cash', 'bank', 'ar', 'ap', 'notes_rec', 'notes_collect', 'notes_pay', 'customer_deposit', 'supplier_deposit', 'inventory'];
const searchAccounts = async q => (await lookup('accounts')).filter(a => a.level === 3 && !LOCKED.includes(a.sys_key) && `${a.code} ${a.name}`.includes(q)).slice(0, 40).map(a => ({ id: a.id, label: a.name, sub: a.code }));
const partyLink = d => d.party_id ? can(`${d.party_type}s.view`) ? link(`#/${d.party_type}s/${d.party_id}`, d.party_name) : d.party_name : d.account_name || (d.source_type === 'sale' ? 'مشتری متفرقه' : '');
const invoiceLink = (type, id, number) => can(`${type}s.view`) ? link(`#/${type}s/${id}`, `فاکتور ${number}`) : `فاکتور ${number}`;

function statusBadge(d, dir) {
  if (d.status === 'void') return badge('باطل', 'bad');
  if (!d.check_status || d.check_status === 'void') return d.method === 'check' ? badge('بدون چک', 'muted') : badge('ثبت‌شده', 'ok');
  const passedOn = dir === 'out' && d.check_direction === 'in'; // a customer's cheque: if the supplier no longer has it, it came back
  return badge(...CHECK_STATE[d.check_direction][passedOn && d.check_status !== 'endorsed' ? 'bounced' : d.check_status]);
}

export function moneyPage(kind) {
  const w = WORDS[kind], path = `/api/${kind}s`, page = `#/${kind}s`;

  // ---------- list ----------
  async function list(el, query) {
    const onParty = query.party_id ? { party_type: query.party_type, party_id: query.party_id } : {};
    let filter = {};
    const read = ({ range, fund, ...v }) => ({ ...v, from: range.from, to: range.to, ...splitFund(fund) });
    const bar = filterBar([
      { name: 'range', label: 'تاریخ', type: 'daterange', value: query.party_id ? 'all' : 'month' },
      { name: 'q', label: 'جستجو', placeholder: 'نام، شماره، پیگیری، چک' },
      { name: 'method', label: 'روش', type: 'select', options: Object.entries(METHOD).map(([value, label]) => ({ value, label })) },
      { name: 'fund', label: 'صندوق یا بانک', type: 'select', options: await fundOptions() },
      { name: 'purpose', label: 'بابت', type: 'select', options: Object.entries(PURPOSE).map(([value, label]) => ({ value, label })) },
      { name: 'status', label: 'وضعیت', type: 'select', placeholder: 'ثبت‌شده', options: [{ value: 'void', label: 'باطل‌شده' }, { value: 'all', label: 'همه' }] },
    ], v => { filter = read(v); table.reload(); });
    filter = read(bar.values());
    const table = dataTable({
      title: w.list, onrow: r => go(`${page}/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '',
      columns: [
        { key: 'number', label: 'شماره', type: 'num', sortable: true }, { key: 'doc_date', label: 'تاریخ', type: 'date', sortable: true },
        { key: 'party_name', label: w.from, render: r => r.party_name || r.account_name || 'مشتری متفرقه' },
        { key: 'method', label: 'روش', render: r => METHOD[r.method] },
        { key: 'fund_name', label: 'صندوق، بانک یا چک', render: r => r.check_number ? `چک ${r.check_number}` : r.fund_name },
        { key: 'tracking_no', label: 'پیگیری' }, { key: 'description', label: 'شرح' },
        { key: 'amount', label: 'مبلغ', type: 'money', sum: true, sortable: true },
        { key: 'status', label: 'وضعیت', type: 'badge', render: r => statusBadge(r, w.dir) },
      ],
      load: p => api.get(path, { ...p, ...filter, ...onParty }),
      empty: emptyState(`در این بازه ${w.name}ی ثبت نشده است.`, can('treasury.create') && { label: w.add, icon: 'plus', run: () => go(`${page}/new`) }),
      actions: [
        { label: 'چاپ رسید', icon: 'print', show: r => r.status === 'posted', run: async r => printMoney(kind, [await api.get(`${path}/${r.id}`)]) },
        can('treasury.edit') && { label: 'ویرایش', icon: 'edit', show: r => r.status === 'posted', run: r => go(`${page}/${r.id}/edit`) },
        can('treasury.edit') && { label: 'ابطال', icon: 'ban', danger: true, show: r => r.status === 'posted', run: async r => { if (await voidDoc(`${path}/${r.id}`, `${w.name} شماره ${r.number} به مبلغ ${fmt.money(r.amount, { unit: true })} باطل شود؟`)) table.reload({ keepPage: true }); } },
      ],
    });
    el.append(pageHead(w.list, { actions: [can('treasury.create') && { label: w.add, icon: 'plus', primary: true, run: () => go(`${page}/new`) }] }),
      query.party_id ? h('p', 'فقط سندهای یک طرف حساب نشان داده می‌شود. ', link(page, 'نمایش همه')) : '', bar, table);
  }

  // ---------- one document ----------
  async function detail(el, id, query) {
    const d = await api.get(`${path}/${id}`), posted = d.status === 'posted', title = `${w.name} شماره ${fmt.num(d.number)}`;
    // Documents saved together (several methods in one form) print on one receipt.
    const together = async () => Promise.all((query.ids?.split(',') ?? [id]).map(i => String(i) === String(id) ? d : api.get(`${path}/${i}`)));
    const reload = () => go(location.hash);
    const free = d.amount - d.allocations.reduce((s, a) => s + a.amount, 0) - (d.installments ?? []).reduce((s, i) => s + i.late_fee, 0);
    const fromReturn = /_return$/.test(d.source_type), alive = !d.check || !['bounced', 'void'].includes(d.check.status);
    const used = d.purpose === 'deposit' && d.allocations.length > 0; // the invoice holds it; the server refuses changes too
    const canSettle = posted && alive && !used && can('treasury.edit') && d.party_id && d.purpose !== 'other' && d.party_type === w.party && !d.source_type && !d.installments?.length;
    const printBtn = button('چاپ رسید', { icon: 'print', onclick: () => menu(printBtn, [['a5', 'کاغذ A5'], ['thermal80', 'فیش 80 میلی‌متری'], ['thermal58', 'فیش 58 میلی‌متری']].map(([p, label]) => ({ label, icon: 'print', run: async () => printMoney(kind, await together(), p) }))) });
    const others = (query.ids?.split(',') ?? []).filter(i => String(i) !== String(id));
    el.append(pageHead(title, { sub: PURPOSE[d.purpose], actions: [
      statusBadge({ ...d, check_status: d.check?.status, check_direction: d.check?.direction }, w.dir), posted && printBtn,
      posted && can('treasury.edit') && { label: 'ویرایش', icon: 'edit', run: () => go(`${page}/${id}/edit`) },
      posted && can('treasury.edit') && !fromReturn && !used && { label: 'ابطال', icon: 'ban', danger: true, run: async () => { if (await voidDoc(`${path}/${id}`, `${title} به مبلغ ${fmt.money(d.amount, { unit: true })} باطل شود؟ فاکتورهایی که با آن تسویه شده‌اند دوباره مانده می‌گیرند.`)) reload(); } },
    ].filter(Boolean) }));
    const settle = posted && d.purpose !== 'other' && d.party_id ? card('تسویهٔ فاکتورها', h('div', { class: 'stack' },
      d.allocations.length ? h('div', { class: 'table-wrap' }, h('table', { class: 'data' }, h('thead', h('tr', h('th', 'فاکتور'), h('th', 'تاریخ'), h('th', { class: 'n' }, 'تسویه‌شده'))),
        h('tbody', d.allocations.map(a => h('tr', h('td', invoiceLink(a.doc_type, a.doc_id, a.number)), h('td', { class: 'n' }, fmt.date(a.doc_date)), h('td', { class: 'n' }, fmt.money(a.amount))))))) : null,
      (d.installments ?? []).length ? h('p', 'اقساط: ', d.installments.map((i, n) => [n ? '، ' : '', link(`#/installments/sale/${i.sale_id}`, `قسط ${i.seq} فاکتور ${i.sale_number}`), i.late_fee ? ` (با ${fmt.money(i.late_fee, { unit: true })} جریمه)` : ''])) : null,
      posted && alive && free > 0 ? h('p', { class: 'muted' }, `${fmt.money(free, { unit: true })} از این مبلغ به فاکتوری وصل نیست و روی حساب مانده است.`) : null,
      posted && used && h('p', { class: 'hint' }, 'این مبلغ در فاکتور بالا مصرف شده است. برای ابطال یا تغییر مبلغ، اول آن را از فاکتور بردارید: فاکتور را ویرایش یا باطل کنید.'),
      canSettle && h('div', button('تغییر فاکتور', { icon: 'swap', onclick: () => chooseInvoice(d, reload) })))) : null;
    el.append(h('div', { class: 'split' },
      h('div', { class: 'stack' },
        card(null, kv([['مبلغ', h('strong', fmt.money(d.amount, { unit: true }))], ['تاریخ', fmt.dateLong(d.doc_date)], [w.from, partyLink(d)], ['حساب مقابل', d.party_id && d.account_name], ['روش', METHOD[d.method]], ['صندوق یا بانک', d.fund_name],
          ['شماره پیگیری', d.tracking_no && h('span', { class: 'ltr' }, d.tracking_no)], ['چک', d.check && h('span', can('checks.view') ? link(`#/checks/${d.check.id}`, `شماره ${d.check.number}`) : `شماره ${d.check.number}`, `، سررسید ${fmt.date(d.check.due_date)}${d.check.bank_name ? '، ' + d.check.bank_name : ''}`)],
          ['شرح', d.description], ['از روی', d.source_number && invoiceLink(d.source_type, d.source_id, d.source_number)], ['سندهای همراه', others.length ? others.map((i, n) => [n ? '، ' : '', link(`${page}/${i}?ids=${query.ids}`, 'روش پرداخت دیگر')]) : null], ['شعبه', d.branch_name], ['ثبت‌کننده', `${d.user_name}، ${fmt.dateTime(d.created_at)}`],
          ['سند حسابداری', d.journals.length && can('accounting.view') ? d.journals.map((j, n) => [n ? '، ' : '', link(`#/journal/${j.id}`, `سند ${j.number}`)]) : null]])),
        settle),
      h('div', { class: 'stack' }, card('تصویر رسید و پیوست‌ها', attachmentsBox(kind, id, { readonly: !can('treasury.create') })), card('تاریخچه', historyBox(kind, id)))));
  }

  async function chooseInvoice(d, done) {
    const open = await api.get('/api/treasury/open-invoices', { party_type: d.party_type, party_id: d.party_id });
    const seen = new Set(open.rows.map(r => r.id));
    const options = [{ value: 0, label: 'هیچ‌کدام (بماند روی حساب)' }, ...d.allocations.filter(a => !seen.has(a.doc_id)).map(a => ({ value: a.doc_id, label: `فاکتور ${a.number}` })), ...open.rows.map(invoiceOption)];
    const pick = select(options, { value: d.allocations[0]?.doc_id ?? 0 });
    modal({ title: 'این مبلغ کدام فاکتور را تسویه کند؟', width: 460, body: [field('فاکتور', pick), d.purpose === 'deposit' && h('p', { class: 'hint' }, 'با انتخاب فاکتور، بیعانه به حساب جاری منتقل می‌شود.')],
      actions: [{ label: 'ذخیره', primary: true, run: async close => { await api.post(`${path}/${d.id}/allocate`, { alloc_type: w.settles, alloc_id: pick.value }); close(); toast('تسویه عوض شد.'); done(); } }, { label: 'انصراف' }] });
  }
  const invoiceOption = r => ({ value: r.id, label: `فاکتور ${r.number}، ${fmt.date(r.doc_date)}، مانده ${fmt.money(r.remaining, { unit: true })}`, row: r });

  // ---------- form ----------
  async function edit(el, d, query) {
    const kinds = KINDS[kind], requestId = newRequestId();
    const locked = !!d?.source_type; // party and purpose come from the invoice or return
    const invoice = Number(query.sale_id ?? query.purchase_id ?? query.alloc_id) || null;
    const start = d ? kinds.find(k => k.purpose === d.purpose && (k.purpose === 'other' || k.party === d.party_type)) ?? kinds[0] : kinds.find(k => k.party === query.party_type && k.purpose === (query.purpose ?? 'party')) ?? kinds.find(k => k.value === query.type) ?? kinds[0];
    const type = select(kinds, { value: start.value, disabled: locked, onchange: () => { const k = now(); if (k.party && party.item && party.item.type !== k.party) party.value = null; layout(); loadParty(); } });
    const now = () => kinds.find(k => k.value === type.value);
    const partyType = () => now().party || party.item?.type || '';
    const search = async q => { // «other» may name either kind of party, or nobody
      const t = now().party, tag = (type, rows) => rows.map(r => ({ ...r, type, id: t ? r.id : `${type}:${r.id}`, party_id: r.id }));
      const [c, s] = await Promise.all([t !== 'supplier' ? searchCustomers(q) : [], t !== 'customer' ? searchSuppliers(q) : []]);
      return [...tag('customer', c), ...tag('supplier', s)];
    };
    const party = picker({ search, placeholder: 'نام، کد یا تلفن', disabled: locked, onpick: () => loadParty() });
    const account = picker({ search: searchAccounts, placeholder: 'نام یا کد حساب' });
    const date = dateInput({ value: d?.doc_date ?? jalali.today() }), total = moneyInput({ value: d?.amount }), note = textArea({ value: d?.description ?? '', rows: 2 }), reason = textInput();
    const settle = select([], { onchange: () => { const row = settle.option?.row; if (row && !d && !total.value) { total.value = row.remaining; share(); } } });
    const F = { type: field('نوع', type), party: field(w.from, party, { required: true }), account: field('حساب مقابل', account, { required: true, hint: 'مثل سرمایه، برداشت مالک یا وام' }), date: field('تاریخ', date, { required: true }), settle: field('تسویه با', settle), total: field('مبلغ کل', total, { required: true }), note: field('شرح', note, { span: 'full' }), reason: field('دلیل ویرایش', reason, { required: true, span: 'full' }) };
    const side = h('div', { class: 'stack' }), warn = h('p', { class: 'form-error', role: 'status', hidden: true });

    // ways of paying: the rows of the editor plus customers' cheques passed on to a supplier
    let passed = d?.check && kind === 'payment' && d.check.direction === 'in' ? [d.check] : [];
    const one = d && !passed.length ? [{ method: d.method, fund_id: d.fund_id, amount: d.amount, tracking_no: d.tracking_no, check: d.check ?? undefined }] : undefined;
    const pay = paymentEditor({ total: one ? d.amount : 0, partyType: w.party, direction: w.dir, value: one });
    const passedBox = h('div'), passBtn = button('خرج چک مشتری', { icon: 'swap', onclick: () => chooseCheques() });
    const share = () => { pay.total = Math.max(0, (total.value ?? 0) - passed.reduce((s, c) => s + c.amount, 0)); };
    const drawPassed = () => {
      passedBox.replaceChildren(...passed.map(c => h('p', badge('چک مشتری', 'info'), ` شماره ${c.number}، سررسید ${fmt.date(c.due_date)}، ${fmt.money(c.amount, { unit: true })} `, button('', { icon: 'trash', ghost: true, title: 'برداشتن این چک', onclick: () => { passed = passed.filter(x => x !== c); total.value = Math.max(0, (total.value ?? 0) - c.amount) || null; drawPassed(); share(); } }))));
      pay.hidden = passed.length > 0 && passed.reduce((s, c) => s + c.amount, 0) >= (total.value ?? 0);
    };
    async function chooseCheques() {
      const box = modal({ title: 'چک‌های نزد صندوق', width: 720, body: dataTable({ columns: [{ key: 'number', label: 'شماره' }, { key: 'party_name', label: 'از' }, { key: 'bank_name', label: 'بانک' }, { key: 'due_date', label: 'سررسید', type: 'date' }, { key: 'amount', label: 'مبلغ', type: 'money' }],
        load: p => api.get('/api/checks', { ...p, direction: 'in', status: 'open' }), empty: 'چکی نزد صندوق نیست.', onrow: c => { if (!passed.some(x => x.id === c.id)) { const own = pay.value.reduce((s, x) => s + x.amount, 0); passed.push(c); total.value = own + passed.reduce((s, x) => s + x.amount, 0); } drawPassed(); share(); box.close(); } }) });
    }
    total.addEventListener('input', () => {
      share(); drawPassed();
      const only = d && pay.querySelector('.pay-main .field:nth-child(2) input'); // a saved document has one method, so its amount is the total
      if (only) { only.value = total.value; only.dispatchEvent(new Event('input', { bubbles: true })); }
    });
    if (d) pay.ready.then(() => { pay.querySelector('.pay-foot .btn')?.remove(); });
    else if (query.method === 'check') pay.ready.then(() => { const m = pay.querySelector('select'); m.value = 'check'; m.dispatchEvent(new Event('change', { bubbles: true })); });

    let asked = '';
    pay.addEventListener('change', async () => { // the same tracking number twice is usually the same money twice
      const nos = pay.value.map(p => p.tracking_no).filter(Boolean), key = nos.join();
      if (key === asked) return;
      asked = key;
      const found = (await Promise.all(nos.map(n => api.get('/api/treasury/tracking', { tracking_no: n, kind: d && kind, id: d?.id }).catch(() => [])))).flat();
      if (key !== asked) return;
      const names = { receipt: 'دریافت', payment: 'پرداخت', expense: 'هزینه', income: 'درآمد' };
      warn.hidden = !found.length;
      warn.textContent = found.length ? `این شماره پیگیری قبلاً ثبت شده است: ${found.map(f => `${names[f.kind]} ${f.number}، ${fmt.date(f.doc_date)}، ${fmt.money(f.amount, { unit: true })}`).join(' و ')}. اگر سند تکراری نیست ادامه دهید.` : '';
    });

    const settles = () => now().purpose === 'party' && now().party === w.party && !locked;
    function layout() {
      const k = now();
      F.account.hidden = k.purpose !== 'other'; F.settle.hidden = !settles() || !partyId(); F.party.hidden = false;
      F.party.querySelector('label').firstChild.textContent = k.purpose === 'other' ? 'شخص (اختیاری)' : w.from; F.party.querySelector('.req').hidden = k.purpose === 'other';
      passBtn.hidden = !(kind === 'payment' && k.party === 'supplier' && can('checks.view'));
    }
    const partyId = () => party.item?.party_id ?? null;
    let turn = 0;
    async function loadParty() {
      const me = ++turn, id = partyId(), t = partyType();
      layout(); side.replaceChildren();
      if (!id) return;
      let r;
      try { r = await api.get('/api/treasury/open-invoices', { party_type: t, party_id: id }); } catch (e) { side.replaceChildren(errorPanel(e.message, loadParty)); return; }
      if (me !== turn) return;
      const same = d && id === d.party_id && t === d.party_type && d.purpose === 'party';
      const had = same ? d.allocations.map(a => a.number).join('، ') : '';
      settle.setOptions([...(same ? [{ value: 'keep', label: had ? `همان فاکتور قبلی (${had})` : 'مثل قبل، بدون فاکتور' }] : []), { value: 'auto', label: r.rows.length ? 'قدیمی‌ترین فاکتورهای باز' : 'فاکتور بازی نیست؛ به حساب می‌رود' }, { value: 'none', label: 'علی‌الحساب، بدون فاکتور' }, ...r.rows.map(invoiceOption)]);
      settle.value = same ? 'keep' : invoice && r.rows.some(x => x.id === invoice) ? invoice : 'auto';
      if (!d && invoice && settle.value === invoice && !total.value) { total.value = r.rows.find(x => x.id === invoice).remaining; share(); }
      side.replaceChildren(card('حساب ' + party.item.label, kv([['مانده', h('strong', { class: r.balance < 0 ? 'neg' : '' }, r.balance ? `${fmt.money(Math.abs(r.balance), { unit: true })} ${r.balance > 0 ? 'بدهکار' : 'بستانکار'}` : 'تسویه')], ['فاکتور باز', r.rows.length ? fmt.num(r.rows.length) : 'ندارد']]),
        r.rows.length ? h('ul', r.rows.slice(0, 8).map(x => h('li', invoiceLink(r.doc_type, x.id, x.number), h('span', { class: 'muted' }, `، ${fmt.date(x.doc_date)}، مانده ${fmt.money(x.remaining)}`)))) : null));
    }

    function body() {
      const k = now(), s = settle.value, own = settles();
      return {
        doc_date: date.value, party_type: partyId() ? partyType() : '', party_id: partyId(), purpose: k.purpose, account_id: k.purpose === 'other' ? account.value : null, description: note.value.trim(),
        auto_allocate: own && s === 'auto', keep_alloc: !own || s === 'keep', alloc_type: own && typeof s === 'number' ? w.settles : '', alloc_id: own && typeof s === 'number' ? s : null,
        // an issued cheque is drawn on the account chosen in its row
        parts: [...passed.map(c => ({ method: 'check', amount: c.amount, endorse_check_id: c.id })), ...(pay.hidden ? [] : pay.value).map(p => p.method === 'check' && w.dir === 'out' ? { ...p, fund_type: 'bank', fund_id: p.check.bank_account_id } : p)],
        ...(d ? { reason: reason.value.trim(), version: d.version } : {}),
      };
    }
    function valid() {
      const k = now(), bad = [];
      const need = (f, wrong, text) => { f.error(wrong ? text : null); if (wrong) bad.push(f); };
      need(F.party, !locked && k.purpose !== 'other' && !partyId(), 'طرف حساب را انتخاب کنید.');
      need(F.account, k.purpose === 'other' && !account.value, 'حساب مقابل را انتخاب کنید.');
      need(F.date, !date.value || date.value > jalali.today(), 'تاریخ را درست وارد کنید؛ تاریخ آینده پذیرفته نیست.');
      need(F.total, !total.value, 'مبلغ را وارد کنید.');
      if (d) need(F.reason, !reason.value.trim(), 'دلیل ویرایش را بنویسید.');
      if (!pay.hidden && !pay.validate()) bad.push(pay);
      (bad[0]?.querySelector('input,select'))?.focus();
      return !bad.length;
    }
    const save = async print => {
      if (!valid()) return;
      const r = d ? await api.put(`${path}/${d.id}`, body(), { requestId }) : await api.post(path, body(), { requestId });
      toast(d ? 'تغییرات ذخیره شد.' : `${w.name} ثبت شد.`);
      const ids = r.ids ?? [r.id];
      if (print) await printMoney(kind, await Promise.all(ids.map(i => api.get(`${path}/${i}`))));
      go(`${page}/${ids[0]}${ids.length > 1 ? `?ids=${ids.join(',')}` : ''}`);
    };
    const saveBtn = button('ذخیره', { primary: true, icon: 'check', run: () => save(false) });
    const form = h('div', { class: 'stack' },
      card(null, locked && h('p', { class: 'hint' }, 'این سند از روی فاکتور یا برگشت ساخته شده است؛ طرف حساب و فاکتور آن عوض نمی‌شود.'), h('div', { class: 'form' }, F.type, F.date, F.party, F.account, F.settle, F.total)),
      card('روش پرداخت', passedBox, pay, passBtn, warn),
      card(null, h('div', { class: 'form' }, F.note, d && F.reason)),
      h('div', { class: 'toolbar' }, saveBtn, button('ذخیره و چاپ', { icon: 'print', run: () => save(true) }), button('انصراف', { ghost: true, onclick: () => go(d ? `${page}/${d.id}` : page) })));
    enterNext(form, () => saveBtn.focus());
    el.append(pageHead(d ? `ویرایش ${w.name} شماره ${d.number}` : w.add), h('div', { class: 'split' }, form, side));

    // starting values
    const pid = d?.party_id ?? (Number(query.party_id) || null), ptype = d?.party_type || start.party || query.party_type;
    if (pid) {
      const label = d?.party_name ?? (await api.get('/api/treasury/open-invoices', { party_type: ptype, party_id: pid })).party_name;
      party.value = { id: start.party ? pid : `${ptype}:${pid}`, party_id: pid, type: ptype, label };
    }
    if (d?.account_id) account.value = { id: d.account_id, label: d.account_name };
    if (!d && query.endorse_check_id && kind === 'payment') { passed = [await api.get(`/api/checks/${query.endorse_check_id}`)]; total.value = passed[0].amount; }
    share(); drawPassed();
    await loadParty();
    (pid ? total : party).focus();
  }

  return {
    title: w.list,
    async render(el, { id, path: p, query }) {
      if (!id) return void await list(el, query);
      if (id === 'new') return void await edit(el, null, query);
      if (p[1] === 'edit') return void await edit(el, await api.get(`${path}/${id}`), query);
      await detail(el, Number(id), query);
    },
  };
}

export default moneyPage('receipt');
