// Shared by the product pages.
import { h, api, icon, button, picker, lookup, norm, fmt, state } from '../../ui.js';
import { rawValue } from '../../ui/dom.js';

/** Categories in tree order: {id, name, parent_id, depth, path}. */
export function categoryTree(list) {
  const out = [], seen = new Set();
  const walk = (parent, depth, path) => {
    for (const c of list) {
      if ((c.parent_id ?? null) !== parent || seen.has(c.id)) continue;
      seen.add(c.id);
      const full = path ? `${path} / ${c.name}` : c.name;
      out.push({ ...c, depth, path: full });
      walk(c.id, depth + 1, full);
    }
  };
  walk(null, 0, '');
  return out;
}
/** Options for a category select or filter; choosing a category covers its sub-categories. */
export const categoryOptions = async () => categoryTree(await lookup('categories')).map(c => ({ value: c.id, label: c.path }));

/** Picker over a reference list that can also take a new name. Read it with refValue. */
export function refPicker(name, { value, placeholder = 'جستجو یا نام تازه' } = {}) {
  const rows = async () => {
    const list = await lookup(name);
    return name === 'categories' ? categoryTree(list).map(c => ({ id: c.id, label: c.path, name: c.name })) : list.map(x => ({ id: x.id, label: x.name, name: x.name }));
  };
  const el = picker({
    value, placeholder,
    search: async q => {
      const all = await rows(), n = norm(q).toLowerCase(), found = all.filter(r => norm(r.label).toLowerCase().includes(n));
      if (n && !all.some(r => norm(r.name).toLowerCase() === n)) found.push({ id: 'new', label: q, sub: 'ثبت به عنوان مورد تازه' });
      return found;
    },
  });
  // Typing a new name and moving on is enough: the picker alone would drop the text.
  el.control.addEventListener('blur', () => {
    const typed = rawValue(el.control).trim();
    if (!typed || typed === el.item?.label || document.activeElement === el.control) return; // still active: only the window lost focus
    const same = (state.lookups[name] ?? []).find(x => norm(x.name).toLowerCase() === norm(typed).toLowerCase());
    queueMicrotask(() => { el.value = same ? { id: same.id, label: same.name } : { id: 'new', label: typed }; });
  }, true);
  return el;
}
/** {key_id} for a listed choice, {key_name} for a new name. */
export const refValue = (key, el) => el.item?.id === 'new' ? { [`${key}_id`]: null, [`${key}_name`]: el.item.label } : { [`${key}_id`]: el.value };

/** Small square picture of a product, or a grey box. */
export function thumb(imageId, size = 36) {
  const box = h('span', { class: 'thumb', style: { width: `${size}px`, height: `${size}px`, display: 'inline-grid', placeItems: 'center', background: 'var(--soft)', borderRadius: '6px', overflow: 'hidden', color: 'var(--line-strong)', flex: 'none', verticalAlign: 'middle' } }, icon('box', Math.round(size / 2)));
  if (imageId) api.blobUrl(`/api/attachments/${imageId}`).then(src => box.replaceChildren(h('img', { src, alt: '', style: { width: '100%', height: '100%', objectFit: 'contain' } })), () => {});
  return box;
}

/** Repeated input rows with add and remove. make(value) → {el, value()} ; value() null leaves the row out. .values(), .rows(). */
export function lines(make, initial, addLabel, { max = 100 } = {}) {
  const box = h('div', { class: 'stack', style: { gap: '8px' } }), all = [];
  function add(v, focus) {
    if (all.length >= max) return;
    const row = make(v);
    const wrap = h('div', { style: { display: 'flex', gap: '8px', alignItems: 'end', flexWrap: 'wrap' } }, row.el,
      button('', { icon: 'trash', ghost: true, title: 'حذف این ردیف', onclick: () => { all.splice(all.indexOf(row), 1); wrap.remove(); el.dispatchEvent(new Event('change', { bubbles: true })); } }));
    all.push(row); box.append(wrap);
    if (focus) wrap.querySelector('input,select')?.focus();
  }
  const el = h('div', { class: 'stack', style: { gap: '8px' } }, box, h('div', button(addLabel, { icon: 'plus', ghost: true, onclick: () => add(undefined, true) })));
  for (const v of initial) add(v);
  el.values = () => all.map(r => r.value()).filter(v => v !== null);
  el.rows = () => all;
  el.add = add;
  return el;
}

export const stockText = r => r.is_service ? 'خدمات' : `${fmt.qty(r.stock)} ${r.unit_name}`;
export const stockTone = r => r.is_service ? 'muted' : r.stock <= 0 ? 'bad' : r.min_stock > 0 && r.stock <= r.min_stock ? 'warn' : 'ok';

/** Pictures are stored at most 1000 px wide, so that lists stay fast and the data file small. */
export async function shrinkImage(file) {
  const bmp = await createImageBitmap(file).catch(() => { throw Object.assign(new Error('این فایل تصویر نیست یا خراب است.'), { user: true }); });
  const k = Math.min(1, 1000 / Math.max(bmp.width, bmp.height)), c = h('canvas', { width: Math.max(1, Math.round(bmp.width * k)), height: Math.max(1, Math.round(bmp.height * k)) });
  const g = c.getContext('2d');
  g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); g.drawImage(bmp, 0, 0, c.width, c.height);
  const blob = await new Promise(done => c.toBlob(done, 'image/jpeg', 0.85));
  return new File([blob], file.name.replace(/\.\w+$/, '') + '.jpg', { type: 'image/jpeg' });
}
