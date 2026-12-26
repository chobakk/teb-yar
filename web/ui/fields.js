// Inputs, form(), filterBar(), dateRange().
// Money, quantity, percent and date inputs show formatted text while their .value (also e.target.value in handlers) is the wire value.
import { fmt, jalali, cleanNumber, parseScaled, scaledText, moneyUnit, wireDigits } from './format.js';
import { h, icon, uid, popover, rawValue, enterNext } from './dom.js';

const defValue = (el, get, set) => Object.defineProperty(el, 'value', { get, set, configurable: true });
const changed = el => el.dispatchEvent(new Event('change', { bubbles: true }));
/** Chromium drops the native change event when a script reformats the text while typing, so these inputs fire their own on leaving. */
function ownChange(el, before = () => {}) {
  let was = '';
  el.addEventListener('focus', () => { was = rawValue(el); });
  el.addEventListener('change', e => { if (e.isTrusted) e.stopImmediatePropagation(); else was = rawValue(el); }, true);
  el.addEventListener('blur', () => { const typed = rawValue(el) !== was; before(); if (typed) changed(el); });
}
const cls = (base, o) => [base, o?.class].filter(Boolean).join(' ');
/** The focusable element inside a field element. */
export const controlOf = el => el.control ?? (el.matches('input,select,textarea') ? el : el.querySelector('input,select,textarea') ?? el);

// ---------- plain ----------
export const textInput = (o = {}) => h('input', { type: 'text', autocomplete: 'off', ...o, class: cls('input', o) });
export const textArea = (o = {}) => h('textarea', { rows: 3, ...o, class: cls('input', o) });

// ---------- numbers ----------
function numeric(o, digits, unit) {
  const { value, signed, class: _, ...rest } = o;
  const el = h('input', { type: 'text', inputmode: 'decimal', autocomplete: 'off', dir: 'ltr', ...rest, class: cls('input number', o) });
  if (unit) el.dataset.unit = unit;
  el.addEventListener('beforeinput', e => { // backspace and delete step over a separator instead of getting stuck on it
    const p = el.selectionStart, t = rawValue(el);
    if (p !== el.selectionEnd) return;
    if (e.inputType === 'deleteContentBackward' && t[p - 1] === ',') el.setSelectionRange(p - 1, p - 1);
    if (e.inputType === 'deleteContentForward' && t[p] === ',') el.setSelectionRange(p + 1, p + 1);
  });
  el.addEventListener('input', () => {
    const t = rawValue(el), caret = el.selectionStart;
    const tidy = s => {
      s = cleanNumber(s);
      const neg = signed && s.startsWith('-') ? '-' : '';
      const [int, ...frac] = s.replaceAll('-', '').split('.');
      return neg + int.slice(0, 15 - digits) + (digits && frac.length ? '.' + frac.join('').slice(0, digits) : '');
    };
    const whole = tidy(t), before = tidy(t.slice(0, caret)).length;
    const [int, frac] = whole.split('.'), text = int.replace(/^(-?)0+(?=\d)/, '$1').replace(/\B(?=(\d{3})+$)/g, ',') + (frac === undefined ? '' : '.' + frac);
    const dropped = int.length - int.replace(/^(-?)0+(?=\d)/, '$1').length;
    rawValue(el, text);
    let pos = 0, left = Math.max(0, before - dropped);
    while (left > 0 && pos < text.length) if (text[pos++] !== ',') left--;
    el.setSelectionRange(pos, pos);
  });
  ownChange(el);
  defValue(el, () => parseScaled(rawValue(el), digits), v => rawValue(el, scaledText(v, digits)));
  el.value = value;
  return el;
}
/** .value = rial or null. o.signed allows a minus. */
export const moneyInput = (o = {}) => numeric(o, wireDigits('money'), moneyUnit());
/** .value = thousandths or null. */
export const qtyInput = (o = {}) => numeric(o, 3);
/** .value = basis points or null. */
export const percentInput = (o = {}) => numeric(o, 2, '٪');
/** .value = plain number or null. o.digits: decimal places kept (default 0). */
export function numberInput({ digits = 0, ...o } = {}) {
  const el = numeric({ ...o, value: o.value === null || o.value === undefined || o.value === '' ? null : Math.round(o.value * 10 ** digits) }, digits);
  const scaled = Object.getOwnPropertyDescriptor(el, 'value');
  defValue(el, () => { const v = scaled.get(); return v === null ? null : v / 10 ** digits; }, v => scaled.set(v === null || v === undefined || v === '' ? null : Math.round(v * 10 ** digits)));
  return el;
}

// ---------- choice ----------
/** options: [{value,label}] or rows with {id,name}, or plain strings, or a promise of such a list: select(lookup('warehouses'), {value: 2}).
 *  .value gives the option's own value (a number stays a number). o.placeholder adds an empty first choice whose value is null.
 *  .setOptions(list) replaces the choices, .option is the chosen row. */
export function select(options, { value, placeholder, class: _, ...o } = {}) {
  const el = h('select', { ...o, class: cls('input', { class: _ }) });
  let list = [], wanted = value;
  const show = () => {
    const i = list.findIndex(x => String(x.value ?? '') === String(wanted ?? ''));
    el.selectedIndex = i < 0 && wanted === undefined && list.length ? 0 : i;
  };
  el.setOptions = rows => {
    list = (rows ?? []).map(r => typeof r === 'object' ? { row: r, value: r.value !== undefined ? r.value : r.id ?? r.key ?? null, label: r.label ?? r.name } : { row: r, value: r, label: r });
    if (placeholder !== undefined) list.unshift({ value: null, label: placeholder, row: null });
    el.replaceChildren(...list.map(x => h('option', x.label)));
    show();
  };
  defValue(el, () => { const x = list[el.selectedIndex]; return x ? x.value : wanted ?? null; }, v => { wanted = v ?? null; show(); }); // a value missing from the list is kept, not lost
  Object.defineProperty(el, 'option', { get: () => list[el.selectedIndex]?.row ?? null });
  el.addEventListener('change', () => { wanted = el.value; });
  if (typeof options?.then === 'function') {
    el.setOptions([]);
    el.ready = options.then(el.setOptions, e => { el.setOptions([]); el.setCustomValidity(e.message); });
  } else el.setOptions(options);
  return el;
}

/** .value and .checked are booleans. */
export function checkbox(label, { value, checked = value, class: _, ...o } = {}) {
  const box = h('input', { type: 'checkbox', ...o, checked: !!checked });
  const el = h('label', { class: cls('check', { class: _ }) }, box, h('span', label));
  for (const x of [box, el]) defValue(x, () => box.checked, v => { box.checked = !!v; });
  Object.defineProperty(el, 'checked', { get: () => box.checked, set: v => { box.checked = !!v; } });
  return el;
}

// ---------- date ----------
/** .value = ISO date or null. Accepts 1405/10/05, 05/10/05, 10/05, 05 and Persian digits; the button or ↓ opens the calendar. */
export function dateInput({ value, class: _, ...o } = {}) {
  const input = h('input', { type: 'text', inputmode: 'numeric', autocomplete: 'off', placeholder: '1405/01/01', dir: 'ltr', ...o, class: 'input number' });
  const btn = h('button', { type: 'button', class: 'in-field', tabindex: -1, 'aria-label': 'باز کردن تقویم', disabled: o.disabled, onclick: () => closeCal ? closeCal() : open() }, icon('calendar', 16));
  const el = h('div', { class: cls('date-input', { class: _ }) }, input, btn);
  let closeCal = null;
  const check = () => input.setCustomValidity(rawValue(input).trim() && !jalali.parse(rawValue(input)) ? 'تاریخ درست نیست. نمونه: 1405/10/05' : '');
  const settle = () => { check(); const iso = jalali.parse(rawValue(input)); if (iso) rawValue(input, jalali.text(iso)); };
  input.addEventListener('input', () => { check(); });
  ownChange(input, settle);
  for (const x of [input, el]) defValue(x, () => jalali.parse(rawValue(input)), v => { rawValue(input, jalali.text(v)); check(); });
  input.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); if (!closeCal) open(); }
    if (e.key === 'Enter') settle();
  });
  Object.defineProperty(el, 'disabled', { get: () => input.disabled, set: v => { input.disabled = btn.disabled = v; } });
  el.control = input;
  el.focus = () => input.focus();

  function open() {
    if (input.disabled || input.readOnly) return;
    const today = jalali.today();
    let cursor = input.value ?? today;
    const pickDay = iso => { input.value = iso; closeCal(); input.focus(); changed(input); };
    const cal = h('div', { class: 'calendar', role: 'dialog', 'aria-label': 'تقویم' });
    const draw = focus => {
      const { jy, jm } = jalali.fromISO(cursor), first = jalali.toISO(jy, jm, 1), chosen = input.value;
      const move = n => { cursor = jalali.addMonths(cursor, n); draw(); };
      const monthSel = select(Array.from({ length: 12 }, (_, i) => ({ value: i + 1, label: jalali.monthName(i + 1) })), { value: jm, 'aria-label': 'ماه', onchange: e => move(e.target.value - jm) });
      const yearSel = select(Array.from({ length: 151 }, (_, i) => ({ value: 1300 + i, label: 1300 + i })), { value: jy, 'aria-label': 'سال', onchange: e => move((e.target.value - jy) * 12) });
      const nav = (label, name, n) => h('button', { type: 'button', 'aria-label': label, onclick: () => move(n) }, icon(name, 16));
      cal.replaceChildren(
        h('div', { class: 'cal-head' }, nav('ماه قبل', 'chevron-right', -1), monthSel, yearSel, nav('ماه بعد', 'chevron-left', 1)),
        h('div', { class: 'cal-grid', onkeydown: keys }, ['ش', 'ی', 'د', 'س', 'چ', 'پ', 'ج'].map(d => h('span', { class: 'cal-dow' }, d)),
          Array.from({ length: jalali.weekday(first) }, () => h('span')),
          Array.from({ length: jalali.monthLength(jy, jm) }, (_, i) => {
            const iso = jalali.addDays(first, i);
            return h('button', { type: 'button', 'data-iso': iso, tabindex: iso === cursor ? 0 : -1, 'aria-label': fmt.dateLong(iso), 'aria-current': iso === today ? 'date' : null, 'aria-pressed': iso === chosen ? 'true' : null,
              class: jalali.weekday(iso) === 6 ? 'friday' : '', onclick: () => pickDay(iso) }, i + 1);
          })),
        h('div', { class: 'cal-foot' }, h('button', { type: 'button', onclick: () => pickDay(today) }, 'امروز'), h('button', { type: 'button', onclick: () => pickDay(null) }, 'پاک کردن')));
      if (focus) cal.querySelector(`[data-iso="${cursor}"]`).focus();
    };
    const keys = e => {
      const step = { ArrowLeft: 1, ArrowRight: -1, ArrowUp: -7, ArrowDown: 7 }[e.key], months = { PageUp: -1, PageDown: 1 }[e.key];
      if (!step && !months) return;
      e.preventDefault();
      cursor = step ? jalali.addDays(cursor, step) : jalali.addMonths(cursor, months);
      draw(true);
    };
    cal.addEventListener('keydown', e => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeCal(); input.focus(); }
      if (e.key === 'Tab') { // keep Tab inside the calendar
        const all = [...cal.querySelectorAll('button,select')].filter(x => x.tabIndex >= 0), i = all.indexOf(e.target) + (e.shiftKey ? -1 : 1);
        e.preventDefault(); all.at(i % all.length).focus();
      }
    });
    closeCal = popover(el, cal, { onclose: () => { closeCal = null; } });
    draw(true);
  }
  input.value = value;
  return el;
}

// ---------- picker ----------
/** Type-ahead choice. o: {search: async q => [{id,label,sub,…}], onpick(item|null), placeholder, value, clearOnPick, …input attributes}.
 *  value may be an item {id,label} or a bare id (its label is then looked up with search('')). .value = id or null, .item = the whole row.
 *  clearOnPick empties the box after each pick, for adding lines. A result with exact:true, or a single one, is taken directly by Enter (scanner). */
export function picker({ search, onpick, value, clearOnPick = false, class: _, ...o }) {
  const listId = uid();
  const input = h('input', { type: 'text', autocomplete: 'off', role: 'combobox', 'aria-expanded': 'false', 'aria-autocomplete': 'list', 'aria-controls': listId, placeholder: 'جستجو…', ...o, class: 'input' });
  const clear = h('button', { type: 'button', class: 'in-field', tabindex: -1, 'aria-label': 'پاک کردن انتخاب', hidden: true, onclick: () => { choose(null); input.focus(); } }, icon('close', 14));
  const el = h('div', { class: cls('picker', { class: _ }) }, input, clear);
  let item = null, rows = [], active = 0, close = null, timer = 0, seq = 0, listedFor = null;

  const list = h('div', { class: 'picker-list', role: 'listbox', id: listId, onpointerdown: e => e.preventDefault() });
  const paint = () => { rawValue(input, item?.label ?? ''); clear.hidden = !item || input.disabled; };
  const hide = () => { clearTimeout(timer); seq++; listedFor = null; close?.(); };
  function choose(x) {
    const same = (x?.id ?? null) === (item?.id ?? null);
    item = clearOnPick ? null : x;
    hide(); paint();
    onpick?.(x);
    if (!same || clearOnPick) changed(input);
  }
  function show(content) {
    list.replaceChildren(...content);
    if (!close) {
      close = popover(el, list, { matchWidth: true, onclose: () => { close = null; input.setAttribute('aria-expanded', 'false'); input.removeAttribute('aria-activedescendant'); } });
      input.setAttribute('aria-expanded', 'true');
    }
  }
  function mark(i) {
    active = i;
    [...list.children].forEach((c, k) => c.setAttribute('aria-selected', k === i));
    const at = list.children[i];
    if (at?.id) { input.setAttribute('aria-activedescendant', at.id); at.scrollIntoView({ block: 'nearest' }); }
  }
  async function run() {
    clearTimeout(timer);
    const q = rawValue(input).trim(), me = ++seq;
    let found;
    try { found = await search(q); } catch (e) { if (me === seq) show([h('div', { class: 'picker-note error' }, e.message)]); return false; }
    if (me !== seq) return false; // an older answer arriving late
    rows = found ?? []; listedFor = q;
    if (document.activeElement !== input) return true;
    show(rows.length ? rows.map((r, i) => h('div', { role: 'option', id: `${listId}-${i}`, onclick: () => choose(r) }, h('span', { class: 'picker-label' }, r.label), r.sub && h('small', r.sub)))
      : [h('div', { class: 'picker-note' }, 'موردی پیدا نشد')]);
    mark(0);
    return true;
  }
  input.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(run, 180); });
  input.addEventListener('change', e => { if (e.isTrusted) e.stopImmediatePropagation(); }, true); // typing alone is not a choice
  input.addEventListener('click', () => { if (!close) run(); });
  input.addEventListener('blur', () => {
    const cleared = item && !rawValue(input).trim();
    hide();
    if (cleared) choose(null); else paint();
  });
  input.addEventListener('keydown', async e => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!close) run(); else if (rows.length) mark((active + (e.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length);
    } else if (e.key === 'Escape' && close) { e.preventDefault(); e.stopPropagation(); hide(); paint(); }
    else if (e.key === 'Enter') {
      const q = rawValue(input).trim();
      if (!q || (item && q === item.label && !close)) return; // nothing new typed: Enter moves on
      e.preventDefault(); e.stopPropagation();
      if (listedFor === q) { if (rows[active]) choose(rows[active]); }
      else if (await run() && (rows.length === 1 || rows[0]?.exact)) choose(rows[0]);
    }
  });
  async function set(v) {
    item = v === null || v === undefined || v === '' ? null : typeof v === 'object' ? v : { id: v, label: '' };
    if (item && item.label === undefined) item.label = item.name ?? '';
    paint();
    if (item && !item.label) {
      const mine = item, found = (await Promise.resolve(search('')).catch(() => []))?.find(r => String(r.id) === String(mine.id));
      if (item === mine) { item = found ?? { ...mine, label: `شماره ${mine.id}` }; paint(); }
    }
  }
  for (const x of [input, el]) defValue(x, () => item?.id ?? null, set);
  Object.defineProperty(el, 'item', { get: () => item });
  Object.defineProperty(el, 'disabled', { get: () => input.disabled, set: v => { input.disabled = v; paint(); } });
  el.control = input;
  el.focus = () => input.focus();
  set(value);
  return el;
}

// ---------- field and form ----------
/** Label + input + hint + error line. The element has .error(text|null). span: grid columns, or 'full'. */
export function field(label, input, { hint, required, span } = {}) {
  const control = controlOf(input), err = h('p', { class: 'field-error', hidden: true, id: uid() }), tip = hint && h('p', { class: 'hint', id: uid() }, hint);
  control.id ||= uid();
  control.setAttribute('aria-describedby', [tip?.id, err.id].filter(Boolean).join(' '));
  if (required) control.setAttribute('aria-required', 'true');
  const unit = control.dataset?.unit;
  const el = h('div', { class: 'field', style: span ? { gridColumn: span === 'full' ? '1 / -1' : `span ${span}` } : null },
    input.matches('label.check') && !label ? null : h('label', { for: control.id }, label, required && h('span', { class: 'req', 'aria-hidden': 'true' }, ' *')),
    unit ? h('div', { class: 'with-unit' }, input, h('span', { class: 'unit' }, unit)) : input, tip, err);
  el.error = text => {
    err.textContent = text ?? ''; err.hidden = !text;
    text ? control.setAttribute('aria-invalid', 'true') : control.removeAttribute('aria-invalid');
  };
  for (const ev of ['input', 'change']) el.addEventListener(ev, () => el.error(null));
  return el;
}

function makeInput({ type = 'text', name, label, options, value, input, required, span, hint, visible, validate, ...o }) {
  switch (type) {
    case 'textarea': return textArea({ value, ...o });
    case 'money': return moneyInput({ value, ...o });
    case 'qty': return qtyInput({ value, ...o });
    case 'percent': return percentInput({ value, ...o });
    case 'number': return numberInput({ value, ...o });
    case 'date': return dateInput({ value, ...o });
    case 'select': return select(options, { value, placeholder: required ? undefined : '—', ...o });
    case 'checkbox': return checkbox(label, { value, ...o });
    case 'picker': return picker({ value, ...o });
    case 'daterange': return dateRange({ value, ...o });
    case 'password': return textInput({ type: 'password', autocomplete: 'new-password', value, ...o });
    case 'custom': {
      const el = typeof input === 'function' ? input() : input;
      if (value !== undefined) el.value = value;
      return el;
    }
    default: return textInput({ type, value, ...o });
  }
}
/** fields: [{name, label, type, required, options, span, hint, value, visible(values), validate(value, values) → text|null, …input options}].
 *  Types: text textarea money qty percent number date select checkbox picker daterange password custom ({input: element with .value}).
 *  Picker needs search; select takes options like select(): an optional one starts empty («—»), a required one starts on its first choice unless placeholder is given. Hidden fields are left out of values().
 *  .values(), .set(obj), .validate(), .input(name), .error(name, text). Enter goes to the next input; on the last one the form fires
 *  'formsubmit' (o.onsubmit(values) if given), which presses the primary button of the modal around it. */
export function form(fields, { columns = 2, onsubmit } = {}) {
  const items = fields.filter(Boolean).map(f => {
    const input = makeInput(f);
    const box = field(f.type === 'checkbox' ? null : f.label, input, f);
    if (f.type === 'checkbox') box.classList.add('check-field');
    return { f, input, box };
  });
  const el = h('div', { class: 'form', role: 'group', style: { '--cols': columns } }, items.map(i => i.box));
  const read = i => { const v = i.input.value; return typeof v === 'string' && i.f.type !== 'password' ? v.trim() : v ?? null; };
  const byName = name => items.find(i => i.f.name === name);
  const refresh = () => { if (items.some(i => i.f.visible)) { const all = Object.fromEntries(items.map(i => [i.f.name, read(i)])); for (const i of items) if (i.f.visible) i.box.hidden = !i.f.visible(all); } };
  el.values = () => Object.fromEntries(items.filter(i => !i.box.hidden && i.f.name).map(i => [i.f.name, read(i)]));
  el.set = obj => { for (const i of items) if (i.f.name in obj) { i.input.value = obj[i.f.name]; i.box.error(null); } refresh(); };
  el.input = name => byName(name)?.input;
  el.error = (name, text) => { byName(name)?.box.error(text); if (text) controlOf(byName(name).input).focus(); };
  el.validate = () => {
    const all = el.values();
    let first;
    for (const i of items) {
      if (i.box.hidden) continue;
      const v = read(i), control = controlOf(i.input), empty = v === null || v === '' || (i.f.type === 'checkbox' && !v);
      const text = control.validationMessage || (i.f.required && empty ? (i.f.type === 'select' || i.f.type === 'picker' ? 'یک مورد را انتخاب کنید.' : 'این قسمت را پر کنید.') : i.f.validate?.(v, all));
      i.box.error(text || null);
      if (text) first ??= control;
    }
    first?.focus();
    return !first;
  };
  el.addEventListener('input', refresh);
  el.addEventListener('change', refresh);
  enterNext(el, () => { el.dispatchEvent(new CustomEvent('formsubmit', { bubbles: true })); onsubmit?.(el.values()); });
  refresh();
  return el;
}

/** One row of filters above a list; fields as in form(). onchange(values) fires at once for choices and 300 ms after typing stops. .values(), .set(obj). */
export function filterBar(fields, onchange) {
  const el = form(fields.map(f => ({ ...f, placeholder: f.type === 'select' ? f.placeholder ?? 'همه' : f.placeholder })), {});
  el.className = 'filters'; el.setAttribute('role', 'search');
  let timer, last = JSON.stringify(el.values());
  const tell = () => { clearTimeout(timer); const v = el.values(), s = JSON.stringify(v); if (s !== last) { last = s; onchange?.(v); } };
  el.addEventListener('change', tell);
  el.addEventListener('formsubmit', e => { e.stopPropagation(); tell(); });
  el.addEventListener('input', e => { if (e.target.closest('.date-input')) return; clearTimeout(timer); timer = setTimeout(tell, 300); }); // half a date is not a filter
  return el;
}

const presetRange = key => {
  const today = jalali.today(), { jy, jm } = jalali.fromISO(today);
  if (key === 'today') return [today, today];
  if (key === 'week') { const from = jalali.addDays(today, -jalali.weekday(today)); return [from, jalali.addDays(from, 6)]; }
  if (key === 'month') return jalali.monthRange(jy, jm);
  if (key === 'lastmonth') return jm > 1 ? jalali.monthRange(jy, jm - 1) : jalali.monthRange(jy - 1, 12);
  if (key === 'year') return jalali.yearRange(jy);
  return ['', ''];
};
/** Period choice. o.value: 'today|week|month|lastmonth|year|custom|all' or {from,to}. .value = {from,to} (ISO, or '' when open); .preset = the chosen key. */
export function dateRange({ value = 'month', onchange } = {}) {
  const preset = select([['today', 'امروز'], ['week', 'این هفته'], ['month', 'این ماه'], ['lastmonth', 'ماه قبل'], ['year', 'امسال'], ['all', 'همه تاریخ‌ها'], ['custom', 'بازه دلخواه']].map(([v, label]) => ({ value: v, label })), { 'aria-label': 'بازه زمانی' });
  const from = dateInput({ 'aria-label': 'از تاریخ' }), to = dateInput({ 'aria-label': 'تا تاریخ' });
  const span = h('span', { class: 'range-custom' }, 'از', from, 'تا', to), el = h('div', { class: 'date-range' }, preset, span);
  const apply = () => { span.hidden = preset.value !== 'custom'; if (span.hidden) [from.value, to.value] = presetRange(preset.value); };
  defValue(el, () => ({ from: from.value ?? '', to: to.value ?? '' }), v => {
    if (typeof v === 'object' && v) { preset.value = 'custom'; from.value = v.from; to.value = v.to; } else preset.value = v ?? 'month';
    apply();
  });
  Object.defineProperty(el, 'preset', { get: () => preset.value });
  el.control = preset;
  el.value = value;
  el.addEventListener('change', e => {
    if (e.target === preset) apply();
    onchange?.(el.value);
  });
  return el;
}
