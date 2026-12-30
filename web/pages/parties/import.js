// Customers or suppliers from an Excel file: choose the file, check the columns, see what will happen, save.
import { h, api, can, fmt, state, jalali, pageHead, button, card, form, field, select, dataTable, statTile, toast, go, clearLookups, newRequestId, busy, errorPanel } from '../../ui.js';
import { side, abs } from './common.js';

const ORDER = ['name', 'last_name', 'contact_name', 'phone', 'phone2', 'code', 'opening', 'side', 'debit', 'credit', 'national_id', 'economic_code'];
const STATUS = { ok: ['ثبت می‌شود', 'ok'], duplicate: ['تکراری', 'warn'], error: ['خطا', 'bad'] };

/** from: one sheet of a workbook that is brought in on the page #/start: {file, sheet, back(), done(text)}. */
export async function renderImport(el, k, from) {
  if (!can(k.edit)) return void el.append(errorPanel('شما به این بخش دسترسی ندارید.'));
  const url = `/api/party-import/${k.key}`, step = h('div', { class: 'stack' });
  const input = h('input', { type: 'file', accept: '.xlsx', hidden: true, onchange: () => busy(choose, async () => {
    const file = input.files[0];
    input.value = '';
    if (file) mapping(file.name, await api.upload(`${url}/read`, file));
  }) });
  const choose = button('انتخاب فایل اکسل', { icon: 'excel', primary: true, onclick: () => input.click() });
  if (from) { el.append(step); return mapping(from.sheet, await api.upload(`${url}/read`, from.file, { sheet: from.sheet })); }
  el.append(pageHead(`ورود ${k.many} از اکسل`, { sub: 'فایل باید سطر عنوان ستون‌ها داشته باشد. ترتیب ستون‌ها مهم نیست.', actions: [button('بازگشت', { ghost: true, onclick: () => go(`#/${k.page}`) })] }),
    h('div', { class: 'stack' }, card(null, h('div', { class: 'toolbar' }, choose, input, h('span', { class: 'hint' }, 'فقط فایل xlsx. فایل‌های قدیمی xls را در اکسل با «Save As» به xlsx تبدیل کنید.'))), step));

  function mapping(fileName, data) {
    const columns = data.header.map((t, i) => ({ value: i, label: t || `ستون ${i + 1}` })).filter(c => c.label);
    const fields = data.fields.filter(f => can('parties.adjust') || !['opening', 'debit', 'credit', 'side'].includes(f.key));
    const place = f => (ORDER.indexOf(f.key) + 1) || 99;
    fields.sort((a, b) => place(a) - place(b));
    const pick = Object.fromEntries(fields.map(f => [f.key, select(columns, { value: data.guess[f.key] ?? null, placeholder: '—' })]));
    const chosen = () => Object.fromEntries(fields.map(f => [f.key, pick[f.key].value]).filter(([, v]) => v !== null));
    const hasOpening = () => ['opening', 'debit', 'credit'].some(key => key in chosen());
    const options = form([
      { name: 'unit', label: 'مبلغ‌های فایل به', type: 'select', required: true, value: state.settings.currency === 'rial' ? 'rial' : 'toman', options: [{ value: 'toman', label: 'تومان' }, { value: 'rial', label: 'ریال' }] },
      { name: 'positive_is', label: 'عدد مثبت در ستون مانده یعنی', type: 'select', required: true, value: k.key === 'customer' ? 'debtor' : 'creditor', options: [{ value: 'debtor', label: 'بدهکار است' }, { value: 'creditor', label: 'بستانکار است' }], visible: () => 'opening' in chosen() },
      { name: 'opening_date', label: 'تاریخ مانده', type: 'date', required: true, value: jalali.today(), visible: hasOpening },
      { name: 'add_duplicates', label: 'تکراری‌ها هم ثبت شوند', type: 'checkbox' },
    ], { columns: 4 });
    const result = h('div', { class: 'stack' });
    const send = (dry, requestId) => api.post(url, { map: chosen(), rows: data.rows, first_row: data.first_row, ...options.values(), dry }, { requestId });

    async function check() {
      if (!options.validate()) return;
      const requestId = newRequestId();
      const r = await send(true), n = r.counts;
      const save = button(`ثبت ${fmt.num(n.ok)} ${k.one}`, { primary: true, icon: 'check', disabled: !n.ok, run: async () => {
        const done = await send(false, requestId);
        clearLookups();
        toast(`${fmt.num(done.counts.ok)} ${k.one} ثبت شد.`);
        if (from) return from.done(`${fmt.num(done.counts.ok)} ${k.one} ثبت شد${n.duplicate + n.error ? `، ${fmt.num(n.duplicate + n.error)} سطر کنار گذاشته شد` : ''}`);
        go(`#/${k.page}`);
      } });
      result.replaceChildren(
        h('div', { class: 'stats' }, statTile({ label: 'ثبت می‌شود', value: fmt.num(n.ok), tone: 'ok' }), statTile({ label: 'تکراری، رد می‌شود', value: fmt.num(n.duplicate), tone: n.duplicate ? 'warn' : null }), statTile({ label: 'خطادار، رد می‌شود', value: fmt.num(n.error), tone: n.error ? 'bad' : null })),
        h('div', { class: 'toolbar' }, save, h('span', { class: 'hint' }, 'هنوز چیزی ذخیره نشده است.')),
        dataTable({ title: 'پیش‌نمایش', rows: [...r.rows].sort((a, b) => (a.status === 'ok') - (b.status === 'ok') || a.row - b.row), pageSize: 100, columns: [{ key: 'row', label: 'سطر', type: 'num' }, { key: 'status', label: 'نتیجه', type: 'badge', tones: STATUS }, { key: 'name', label: 'نام' }, { key: 'phone', label: 'تلفن' }, hasOpening() && { key: 'opening', label: 'مانده اول', type: 'money', render: x => x.opening ? `${abs(x.opening)} ${side(x.opening)}` : '' }, { key: 'message', label: 'توضیح' }] }));
      save.scrollIntoView({ block: 'nearest' }); save.focus();
    }
    const change = () => { options.dispatchEvent(new Event('change')); result.replaceChildren(); };
    options.addEventListener('input', () => result.replaceChildren());
    step.replaceChildren(
      card(`ستون‌های ${fileName}`, h('p', { class: 'hint', style: { marginBlockEnd: '10px' } }, `${fmt.num(data.rows.length)} سطر خوانده شد. ستون‌ها حدس زده شده‌اند؛ درست بودنشان را ببینید.`),
        h('div', { class: 'cols', style: { '--min': '170px', gap: '10px 16px' }, onchange: change }, fields.map(f => field(f.label, pick[f.key], { required: f.key === 'name' }))),
        h('hr', { style: { border: 0, borderTop: '1px solid var(--line)', margin: '14px 0' } }), options,
        h('div', { class: 'toolbar', style: { marginBlockStart: '14px' } }, button('بررسی و پیش‌نمایش', { icon: 'eye', primary: true, run: check }), from && button('بازگشت به برگه‌ها', { onclick: from.back }))),
      result);
  }
}
