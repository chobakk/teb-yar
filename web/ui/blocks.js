// Attachments, history and payment rows.
import { fmt, moneyUnit } from './format.js';
import { h, icon, button, modal, confirmBox, toast, busy, badge, emptyState, errorPanel } from './dom.js';
import { api, lookup } from './api.js';
import { field, textInput, moneyInput, dateInput, select } from './fields.js';

const size = b => b >= 1048576 ? `${fmt.num(Math.round(b / 104857.6) / 10)} مگابایت` : `${fmt.num(Math.max(1, Math.round(b / 1024)))} کیلوبایت`;

/** Files of one record. Without an ownerId (record not saved yet) it only says so. */
export function attachmentsBox(ownerType, ownerId, { readonly = false } = {}) {
  if (!ownerId) return h('p', { class: 'hint' }, 'بعد از ذخیره می‌توانید فایل پیوست کنید.');
  const list = h('ul', { class: 'files' }), input = h('input', { type: 'file', accept: 'image/*,application/pdf', multiple: true, hidden: true, onchange: () => send([...input.files]) });
  const add = button('افزودن فایل', { icon: 'paperclip', onclick: () => input.click() });
  const el = h('div', { class: 'attachments' }, list, !readonly && h('div', { class: 'file-drop' }, add, input, h('span', { class: 'hint' }, 'یا فایل را اینجا رها کنید')));
  const send = files => busy(add, async () => {
    try { for (const f of files) await api.upload('/api/attachments', f, { owner_type: ownerType, owner_id: ownerId }); } finally { input.value = ''; await load(); }
    if (files.length) toast('پیوست ذخیره شد.');
  });
  async function open(f) {
    const path = `/api/attachments/${f.id}`, src = await api.blobUrl(path);
    const image = /^image\//.test(f.mime), pdf = f.mime === 'application/pdf';
    const save = () => api.download(path, null, f.name);
    if (!image && !pdf) return save(); // other types are never opened inside the program
    const blocked = () => { box.close(); save(); }; // a PDF needs frame-src blob: in the server's policy; without it the file is saved instead
    const box = modal({ title: f.name, width: 900, onclose: () => document.removeEventListener('securitypolicyviolation', blocked), body: image ? h('img', { class: 'preview', src, alt: f.name }) : h('iframe', { class: 'preview', src, title: f.name }), actions: [{ label: 'ذخیره در رایانه', icon: 'download', run: save }] });
    if (pdf) document.addEventListener('securitypolicyviolation', blocked);
  }
  async function load() {
    try {
      const files = await api.get('/api/attachments', { owner_type: ownerType, owner_id: ownerId }) ?? [];
      list.replaceChildren(...files.map(f => {
        const view = h('button', { type: 'button', class: 'file-name', onclick: () => busy(view, () => open(f)) }, icon(/^image\//.test(f.mime) ? 'image' : 'file', 16), h('span', f.name));
        const del = !readonly && button('', { icon: 'trash', ghost: true, danger: true, title: `حذف ${f.name}`, run: async () => {
          if (!await confirmBox(`فایل «${f.name}» حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
          await api.del(`/api/attachments/${f.id}`); await load(); toast('فایل حذف شد.');
        } });
        return h('li', view, h('small', `${size(f.size)} · ${fmt.dateTime(f.created_at)}`), del);
      }));
      if (!files.length) list.append(h('li', { class: 'hint' }, 'فایلی پیوست نشده است.'));
    } catch (e) { list.replaceChildren(h('li', errorPanel(e.message, load))); }
  }
  if (!readonly) {
    el.addEventListener('dragover', e => { e.preventDefault(); el.classList.add('drag'); });
    el.addEventListener('dragleave', e => { if (!el.contains(e.relatedTarget)) el.classList.remove('drag'); });
    el.addEventListener('drop', e => { e.preventDefault(); el.classList.remove('drag'); if (e.dataTransfer.files.length) send([...e.dataTransfer.files]); });
  }
  load();
  return el;
}

// Snapshot fields a shop owner understands; the others (ids, internal flags) are not shown.
const SNAPSHOT = {
  number: ['شماره'], doc_date: ['تاریخ', 'date'], doc_time: ['ساعت'], customer_name: ['مشتری'], supplier_name: ['تأمین‌کننده'], party_name: ['طرف حساب'], supplier_invoice_no: ['شماره فاکتور تأمین‌کننده'], warehouse_name: ['انبار'],
  code: ['کد'], product_code: ['کد کالا'], product_name: ['کالا'], name: ['نام'], unit_name: ['واحد'], unit_qty: ['تعداد', 'qty'], qty: ['تعداد پایه', 'qty'], price: ['قیمت', 'money'], unit_cost: ['بهای واحد', 'money'], gross: ['مبلغ', 'money'], discount: ['تخفیف', 'money'],
  item_discount: ['تخفیف ردیف‌ها', 'money'], invoice_discount: ['تخفیف فاکتور', 'money'], tax_rate: ['نرخ مالیات', 'percent'], tax: ['مالیات', 'money'], extra: ['هزینه اضافه', 'money'], freight: ['کرایه', 'money'], other_cost: ['هزینه‌های دیگر', 'money'],
  net: ['خالص', 'money'], total: ['جمع کل', 'money'], amount: ['مبلغ', 'money'], fee: ['کارمزد', 'money'], refund: ['بازپرداخت', 'money'], method: ['روش'], tracking_no: ['شماره پیگیری'], due_date: ['سررسید', 'date'], expiry_date: ['تاریخ انقضا', 'date'], lot_no: ['سری ساخت'],
  category_name: ['دسته'], account_name: ['حساب'], debit: ['بدهکار', 'money'], credit: ['بستانکار', 'money'], reason: ['دلیل'], description: ['شرح'], note: ['توضیح'], void_reason: ['دلیل ابطال'],
};
const METHODS = { cash: 'نقد', card: 'کارت‌خوان', transfer: 'انتقال بانکی', check: 'چک' };
const snapText = (k, v) => k === 'method' ? METHODS[v] ?? v : SNAPSHOT[k][1] ? fmt[SNAPSHOT[k][1]](v) : String(v);
const filled = v => v !== null && v !== '' && v !== undefined && typeof v !== 'object';
function snapshotView(data) {
  const pairs = [], tables = [];
  (function walk(o) {
    for (const [k, v] of Object.entries(o ?? {})) {
      if (Array.isArray(v)) { if (v.some(x => x && typeof x === 'object')) tables.push(v); }
      else if (v && typeof v === 'object') walk(v);
      else if (SNAPSHOT[k] && filled(v)) pairs.push([k, v]);
    }
  })(data);
  return h('div', { class: 'snapshot' }, h('dl', pairs.map(([k, v]) => h('div', h('dt', SNAPSHOT[k][0]), h('dd', snapText(k, v))))),
    tables.map(rows => {
      const keys = Object.keys(SNAPSHOT).filter(k => rows.some(r => filled(r[k]) && r[k] !== 0));
      return keys.length ? h('div', { class: 'table-wrap' }, h('table', { class: 'data' }, h('thead', h('tr', keys.map(k => h('th', SNAPSHOT[k][0])))), h('tbody', rows.map(r => h('tr', keys.map(k => h('td', filled(r[k]) ? snapText(k, r[k]) : ''))))))) : null;
    }));
}
/** Earlier versions of a document (state before each edit) and who did what. */
export function historyBox(docType, docId) {
  const el = h('div', { class: 'history' }, h('div', { class: 'loading' }, 'در حال بارگذاری…'));
  (async function load() {
    try {
      const { versions = [], audit = [] } = await api.get('/api/history', { doc_type: docType, doc_id: docId }) ?? {};
      if (!versions?.length && !audit?.length) { el.replaceChildren(emptyState('هنوز تغییری روی این سند ثبت نشده است.')); return; }
      el.replaceChildren(
        versions?.length ? h('section', h('h3', 'نسخه‌های قبلی'), versions.map(v => {
          const snap = typeof v.snapshot === 'string' ? JSON.parse(v.snapshot || '{}') : v.snapshot;
          const head = [badge(`نسخه ${v.version}`, 'info'), h('span', fmt.dateTime(v.created_at)), h('span', v.username), v.reason && h('span', { class: 'hint' }, `دلیل: ${v.reason}`)];
          return snap ? h('details', h('summary', head), snapshotView(snap)) : h('p', head); // without cost permission the server sends no snapshot
        })) : '',
        audit?.length ? h('section', h('h3', 'کارهای انجام‌شده'), h('ol', audit.map(a => h('li', h('time', fmt.dateTime(a.at)), h('strong', a.username), h('span', a.summary || a.action))))) : '');
    } catch (e) { el.replaceChildren(errorPanel(e.message, load)); }
  })();
  return el;
}

const FUND_OF = { cash: 'cashbox', card: 'bank', transfer: 'bank', check: '' };
/** Payment rows of a document. .value = [{method, fund_type, fund_id, amount, tracking_no, check}] without empty rows; check = {number, sayad_id, due_date, issue_date, bank_name, bank_branch, owner_name, bank_account_id} or null.
 *  A single row that was not touched follows .total (settable). .remaining = total − paid. .validate() marks problems and returns a bool.
 *  allowCredit lets part of the total stay on the party's account. Extra: value (rows to edit), onchange(rows). Fires 'change'. */
export function paymentEditor({ total = 0, partyType = 'customer', direction = 'in', allowCredit = false, value, onchange } = {}) {
  let rows = [], touched = !!value?.length, loaded = false, methods = [], cashboxes = [], banks = [];
  const box = h('div', { class: 'pay-rows' }), left = h('div', { class: 'pay-left', role: 'status' });
  const addBtn = button('روش پرداخت دیگر', { icon: 'plus', ghost: true, onclick: () => { touched = true; addRow({ amount: Math.max(0, el.remaining) || null }); tell(); rows.at(-1).amount.focus(); } });
  const el = h('div', { class: 'payments' }, box, h('div', { class: 'pay-foot' }, addBtn, left));
  const paid = () => rows.reduce((s, r) => s + (r.amount.value ?? 0), 0);

  function addRow(v = {}) {
    const c = v.check ?? {}, r = {};
    r.method = select(methods.map(m => ({ value: m.key ?? m.id, label: m.name })), { value: v.method, onchange: () => { r.fundId = undefined; layout(); } });
    r.amount = moneyInput({ value: v.amount });
    r.tracking = textInput({ value: v.tracking_no ?? '', dir: 'ltr' });
    r.fund = select([]);
    r.check = { number: textInput({ value: c.number ?? '', dir: 'ltr', inputmode: 'numeric' }), due_date: dateInput({ value: c.due_date }), issue_date: dateInput({ value: c.issue_date }), bank_name: textInput({ value: c.bank_name ?? '' }), bank_branch: textInput({ value: c.bank_branch ?? '' }),
      owner_name: textInput({ value: c.owner_name ?? '' }), sayad_id: textInput({ value: c.sayad_id ?? '', dir: 'ltr', inputmode: 'numeric', maxlength: 16 }), bank_account_id: select(banks.map(b => ({ value: b.id, label: b.name })), { value: c.bank_account_id }) };
    r.fundId = v.fund_id;
    const main = h('div', { class: 'pay-main' }), extra = h('div', { class: 'pay-check' });
    const drop = button('', { icon: 'trash', ghost: true, title: 'حذف این ردیف', onclick: () => { touched = true; rows = rows.filter(x => x !== r); r.box.remove(); tell(); } });
    r.box = h('div', { class: 'pay-row', role: 'group', 'aria-label': 'ردیف پرداخت' }, main, extra);
    r.fields = {};
    function layout() {
      const method = r.method.value, kind = methods.find(m => (m.key ?? m.id) === method);
      r.fundType = ['cashbox', 'bank'].includes(kind?.fund_type) ? kind.fund_type : FUND_OF[method] ?? '';
      let funds = r.fundType === 'cashbox' ? cashboxes : r.fundType === 'bank' ? banks : [];
      if (method === 'card' && direction === 'in' && funds.some(f => f.has_pos)) funds = funds.filter(f => f.has_pos || f.id === r.fundId);
      r.fund.setOptions(funds.map(f => ({ value: f.id, label: f.name })));
      r.fund.value = r.fundId ?? funds[0]?.id;
      const F = r.fields = { method: field('روش', r.method), amount: field('مبلغ', r.amount) };
      if (r.fundType) F.fund = field(r.fundType === 'cashbox' ? 'صندوق' : 'حساب بانکی', r.fund);
      if (method !== 'cash' && method !== 'check') F.tracking = field('شماره پیگیری', r.tracking);
      main.replaceChildren(...Object.values(F), drop);
      const k = r.check;
      extra.hidden = method !== 'check';
      extra.replaceChildren(...(extra.hidden ? [] : [F.number = field('شماره چک', k.number, { required: true }), F.due = field('سررسید', k.due_date, { required: true }), field('تاریخ صدور', k.issue_date), field('شناسه صیاد', k.sayad_id),
        ...(direction === 'out' ? [F.account = field('از حساب', k.bank_account_id, { required: true })] : [field('بانک', k.bank_name), field('شعبه', k.bank_branch), field('صاحب چک', k.owner_name)])]));
    }
    r.amount.addEventListener('input', () => { touched = true; tell(); });
    rows.push(r); layout(); box.append(r.box);
  }
  function paint() {
    const rest = el.remaining;
    left.className = `pay-left ${rest < 0 || (rest > 0 && !allowCredit) ? 'bad' : rest > 0 ? 'warn' : 'ok'}`;
    left.textContent = rest === 0 ? (total ? 'مبلغ کامل است' : '') : rest < 0 ? `${fmt.money(-rest, { unit: true })} بیشتر از مبلغ سند` : `${fmt.money(rest, { unit: true })} ${allowCredit ? `به حساب ${partyType === 'supplier' ? 'تأمین‌کننده' : 'مشتری'} می‌ماند` : 'مانده است'}`;
  }
  const tell = () => el.dispatchEvent(new Event('change', { bubbles: true }));
  el.addEventListener('change', () => { paint(); onchange?.(el.value); });
  Object.defineProperties(el, {
    value: {
      get: () => rows.filter(r => r.amount.value > 0).map(r => {
        const check = r.method.value === 'check' ? Object.fromEntries(Object.entries(r.check).map(([k, i]) => [k, typeof i.value === 'string' ? i.value.trim() : i.value])) : null;
        if (check && direction === 'in') check.bank_account_id = null;
        return { method: r.method.value, fund_type: r.fundType, fund_id: r.fundType ? r.fund.value : null, amount: r.amount.value, tracking_no: r.fields.tracking ? r.tracking.value.trim() : '', check };
      }),
      set: list => { touched = !!list?.length; value = list; if (loaded) start(); },
    },
    total: { get: () => total, set: v => { total = v ?? 0; if (!touched && rows.length === 1) rows[0].amount.value = total; paint(); } },
    remaining: { get: () => total - paid() },
  });
  el.validate = () => {
    let good = true, first;
    const need = (f, bad, text) => { f?.error(bad ? text : null); if (bad) { good = false; first ??= f; } };
    for (const r of rows) {
      if (!r.amount.value) continue;
      need(r.fields.fund, r.fundType && !r.fund.value, 'یک مورد را انتخاب کنید.');
      if (r.method.value !== 'check') continue;
      need(r.fields.number, !r.check.number.value.trim(), 'شماره چک را بنویسید.');
      need(r.fields.due, !r.check.due_date.value, 'سررسید را درست وارد کنید.');
      need(r.fields.account, !r.check.bank_account_id.value, 'حساب بانکی را انتخاب کنید.');
    }
    const rest = el.remaining;
    if (rest < 0 || (rest > 0 && !allowCredit)) { good = false; if (rows[0]) need(rows.at(-1).fields.amount, true, rest < 0 ? 'جمع پرداخت از مبلغ سند بیشتر است.' : 'جمع پرداخت با مبلغ سند برابر نیست.'); }
    else rows.forEach(r => r.fields.amount.error(null));
    first?.querySelector('input,select').focus();
    return good;
  };
  function start() { rows = []; box.replaceChildren(); for (const v of value?.length ? value : [{ amount: total || null }]) addRow(v); paint(); }
  /** Resolves when the lists of funds are loaded. */
  el.ready = Promise.all([lookup('payment_methods'), lookup('cashboxes'), lookup('banks')]).then(([m, c, b]) => {
    methods = m.length ? m : Object.entries(METHODS).map(([key, name]) => ({ key, name })); cashboxes = c; banks = b;
    loaded = true;
    start();
  }).catch(e => { box.replaceChildren(errorPanel(e.message)); });
  return el;
}
