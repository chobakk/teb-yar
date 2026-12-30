// #/start: fills the program from one Excel workbook. Each sheet goes through the import of what it holds.
import { h, api, state, can, fmt, pageHead, card, button, busy, select, badge, icon, go, errorPanel } from '../ui.js';
import { KINDS } from './parties/common.js';

const IMPORTS = [
  { value: 'products', label: 'کالاها و موجودی', edit: 'products.edit', render: async (el, from) => (await import('./products/import.js')).renderImport(el, from) },
  ...Object.values(KINDS).map(k => ({ value: k.key, label: k.many, edit: k.edit, render: async (el, from) => (await import('./parties/import.js')).renderImport(el, k, from) })),
];

export default {
  title: 'شروع با فایل اکسل',
  async render(el) {
    const kinds = IMPORTS.filter(k => can(k.edit));
    if (!kinds.length) return void el.append(errorPanel('شما به این بخش دسترسی ندارید.'));
    const box = h('div', { class: 'stack' });
    let file, sheets;

    async function open(f) {
      if (!/\.xlsx$/i.test(f.name)) throw Object.assign(new Error('فقط فایل xlsx پذیرفته می‌شود. فایل را در اکسل باز کنید و با «Save As» از نوع Excel Workbook ذخیره کنید.'), { name: 'ApiError' });
      const list = await api.upload('/api/import/sheets', f);
      file = f; sheets = list.map(s => ({ ...s, kind: kinds.some(k => k.value === s.kind) ? s.kind : null }));
      showSheets();
    }

    function showFile(error) {
      const input = h('input', { type: 'file', accept: '.xlsx', hidden: true, onchange: () => { const f = input.files[0]; input.value = ''; if (f) busy(choose, () => open(f)); } });
      const choose = button('انتخاب فایل اکسل', { primary: true, icon: 'upload', onclick: () => input.click() });
      box.replaceChildren(...[error && h('p', { class: 'form-error', role: 'alert' }, error),
        h('div', { class: 'empty' }, icon('excel', 32), h('p', 'فایلی را انتخاب کنید که کالاها، مشتریان یا تأمین‌کنندگان شما در آن است.'), h('p', { class: 'hint' }, 'هر کدام می‌تواند در یک برگه جدا باشد. ترتیب ستون‌ها مهم نیست.'), choose, input)].filter(Boolean));
    }

    function showSheets() {
      const next = () => sheets.find(s => s.kind && !s.result), left = sheets.filter(s => s.kind && !s.result).length, saved = sheets.some(s => s.result);
      const start = button(left ? `بررسی «${next().name}»` : 'رفتن به برنامه', { primary: true, run: () => left ? showImport(next()) : go('#/') });
      box.replaceChildren(card(`برگه‌های ${file.name}`,
        h('p', { class: 'hint', style: { marginBlockEnd: '10px' } }, 'ببینید هر برگه درست شناخته شده است. برگه‌ها یکی‌یکی بررسی می‌شوند و هر کدام با دکمه «ثبت» خودش ذخیره می‌شود.'),
        h('div', { class: 'stack' }, sheets.map(s => h('div', { class: 'toolbar', style: { justifyContent: 'space-between' } }, h('div', h('span', { class: 'strong' }, s.name), h('div', { class: 'hint' }, `${fmt.num(s.rows)} سطر`)),
          s.result ? badge(s.result, 'ok') : select(kinds, { value: s.kind, placeholder: 'وارد نشود', 'aria-label': `در برگه ${s.name} چیست؟`, style: { maxWidth: '220px' }, onchange: e => { s.kind = e.target.value; showSheets(); } })))),
        !left && !saved && h('p', { class: 'hint', style: { marginBlockStart: '10px' } }, 'برای هیچ برگه‌ای چیزی انتخاب نشده است. فقط کالا، مشتری و تأمین‌کننده را می‌شود از اکسل وارد کرد؛ فاکتورها و هزینه‌های قبلی وارد نمی‌شوند.'),
        h('div', { class: 'toolbar', style: { marginBlockStart: '14px' } }, start, button('فایل دیگر', { onclick: () => showFile() }))));
    }

    async function showImport(s) {
      const part = h('div', { class: 'stack' });
      await kinds.find(k => k.value === s.kind).render(part, { file, sheet: s.name, back: showSheets, done: text => { s.result = text; showSheets(); } });
      box.replaceChildren(h('h2', `برگه «${s.name}»: ${kinds.find(k => k.value === s.kind).label}`), part);
    }

    el.append(pageHead('شروع با فایل اکسل', { sub: 'اطلاعات فروشگاه را از فایل اکسل خودتان وارد کنید.' }), box);
    const given = state.startFile;
    delete state.startFile;
    if (!given) return showFile();
    try { await open(given); } catch (e) { showFile(e.message); }
  },
};
